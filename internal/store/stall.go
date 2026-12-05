package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"canteen/internal/db"
	"canteen/internal/model"
)

// stallColumns 是窗口列表与详情共用的投影。
// CoverImage 取该窗口最新一条带图评价的首图，没有则空串。
const stallColumns = `s.id, s.canteen_id, c.name, c.campus, s.floor, s.window_no, s.name,
	s.avg_price, s.avg_price_sample, s.rating_score, s.review_count, s.top_tags,
	s.status, s.status_note,
	s.status_changed_at,
	COALESCE(
	  (SELECT p.url FROM photos p
	   WHERE p.stall_id = s.id AND p.status = 'published'
	   ORDER BY CASE p.kind WHEN 'dish' THEN 0 WHEN 'env' THEN 1 WHEN 'menu' THEN 2 ELSE 3 END,
	            p.id DESC LIMIT 1),
	  (SELECT json_extract(r.images, '$[0]') FROM reviews r
	   WHERE r.stall_id = s.id AND r.status = 'published' AND r.is_current = 1
	     AND json_valid(r.images) AND json_array_length(r.images) > 0
	   ORDER BY r.created_at DESC LIMIT 1), '') AS cover_image,
	s.created_at, s.updated_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanStall(sc scanner) (model.Stall, error) {
	var st model.Stall
	var tags string
	err := sc.Scan(
		&st.ID, &st.CanteenID, &st.CanteenName, &st.Campus, &st.Floor, &st.WindowNo,
		&st.Name, &st.AvgPrice, &st.AvgPriceSample, &st.RatingScore, &st.ReviewCount, &tags,
		&st.Status, &st.StatusNote, &st.StatusChangedAt, &st.CoverImage,
		&st.CreatedAt, &st.UpdatedAt,
	)
	st.TopTags = jsonStrings(tags)
	return st, err
}

// likeArg 转义 LIKE 通配符，避免用户输入 % 或 _ 时全表匹配。
func likeArg(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

func normalizePage(page, size int) (limit, offset int) {
	if page < 1 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 50 {
		size = 50
	}
	return size, (page - 1) * size
}

// ListStalls 分页查询窗口。
// 默认隐藏 closed（已撤档），renovating 仍然返回，由前端画状态横幅。
func (s *Store) ListStalls(ctx context.Context, q model.StallQuery) ([]model.Stall, int, error) {
	var where []string
	var args []any

	if q.CanteenID > 0 {
		where = append(where, "s.canteen_id = ?")
		args = append(args, q.CanteenID)
	}
	if q.Campus != "" {
		where = append(where, "c.campus = ?")
		args = append(args, q.Campus)
	}
	if q.Status != "" {
		where = append(where, "s.status = ?")
		args = append(args, q.Status)
	} else {
		where = append(where, "s.status <> 'closed'")
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		// 同时匹配菜品名：搜索结果仍然是窗口，但输入菜名也能找到
		where = append(where,
			`(s.name LIKE ? ESCAPE '\'
			  OR s.window_no LIKE ? ESCAPE '\'
			  OR c.name LIKE ? ESCAPE '\'
			  OR EXISTS (SELECT 1 FROM dishes d
			             WHERE d.stall_id = s.id
			               AND d.name LIKE ? ESCAPE '\'
			               AND d.status <> 'discontinued'))`)
		k := likeArg(kw)
		args = append(args, k, k, k, k)
	}

	cond := " WHERE " + strings.Join(where, " AND ")

	var total int
	if err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stalls s JOIN canteens c ON c.id = s.canteen_id`+cond, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计窗口失败: %w", err)
	}

	order := ` ORDER BY s.rating_score DESC, s.review_count DESC, s.id ASC`
	switch q.Sort {
	case "price_asc":
		order = ` ORDER BY s.avg_price ASC, s.id ASC`
	case "price_desc":
		order = ` ORDER BY s.avg_price DESC, s.id ASC`
	case "newest":
		order = ` ORDER BY s.created_at DESC, s.id DESC`
	case "reviews":
		order = ` ORDER BY s.review_count DESC, s.id ASC`
	}

	limit, offset := normalizePage(q.Page, q.PageSize)
	query := `SELECT ` + stallColumns +
		` FROM stalls s JOIN canteens c ON c.id = s.canteen_id` + cond + order + ` LIMIT ? OFFSET ?`

	pageArgs := make([]any, len(args), len(args)+2)
	copy(pageArgs, args)
	pageArgs = append(pageArgs, limit, offset)

	rows, err := s.conn.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("查询窗口失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Stall, 0, limit)
	for rows.Next() {
		st, err := scanStall(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, st)
	}
	return out, total, rows.Err()
}

// GetStall 按 ID 读取窗口详情。
func (s *Store) GetStall(ctx context.Context, id int64) (*model.Stall, error) {
	row := s.conn.QueryRowContext(ctx,
		`SELECT `+stallColumns+` FROM stalls s JOIN canteens c ON c.id = s.canteen_id WHERE s.id = ?`, id)
	st, err := scanStall(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询窗口失败: %w", err)
	}
	return &st, nil
}

// StallsBatch 批量读取，供论坛短代码渲染。
// 不保证返回顺序，调用方按 id 建索引。
func (s *Store) StallsBatch(ctx context.Context, ids []int64) ([]model.Stall, error) {
	if len(ids) == 0 {
		return []model.Stall{}, nil
	}
	// 上限保护，避免构造超长 IN
	if len(ids) > 100 {
		ids = ids[:100]
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	query := `SELECT ` + stallColumns + ` FROM stalls s JOIN canteens c ON c.id = s.canteen_id
	          WHERE s.id IN (` + placeholders + `)`
	rows, err := s.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("批量查询窗口失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Stall, 0, len(ids))
	for rows.Next() {
		st, err := scanStall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// RandomStall 抽一个营业中的窗口，用于「今日吃什么」。
// 优先在已有评价的窗口里抽，避免推荐到没人去过的空档口。
func (s *Store) RandomStall(ctx context.Context, canteenID int64) (*model.Stall, error) {
	cond := `WHERE s.status = 'active'`
	args := []any{}
	if canteenID > 0 {
		cond += ` AND s.canteen_id = ?`
		args = append(args, canteenID)
	}

	query := `SELECT ` + stallColumns + ` FROM stalls s JOIN canteens c ON c.id = s.canteen_id` +
		cond + ` AND s.review_count > 0 ORDER BY RANDOM() LIMIT 1`
	row := s.conn.QueryRowContext(ctx, query, args...)
	st, err := scanStall(row)
	if err == nil {
		return &st, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("随机窗口失败: %w", err)
	}

	// 没有任何评价时退回全量随机
	query = `SELECT ` + stallColumns + ` FROM stalls s JOIN canteens c ON c.id = s.canteen_id` +
		cond + ` ORDER BY RANDOM() LIMIT 1`
	row = s.conn.QueryRowContext(ctx, query, args...)
	st, err = scanStall(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("随机窗口失败: %w", err)
	}
	return &st, nil
}

// CreateStall 建档。供初始化数据与纠错审核通过时调用。
func (s *Store) CreateStall(ctx context.Context, st *model.Stall) (int64, error) {
	tags, err := json.Marshal(st.TopTags)
	if err != nil {
		return 0, err
	}
	if st.TopTags == nil {
		tags = []byte("[]")
	}
	now := db.Now()
	res, err := s.conn.ExecContext(ctx,
		`INSERT INTO stalls (canteen_id, floor, window_no, name, avg_price,
		                     rating_score, review_count, top_tags, status,
		                     status_note, status_changed_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		st.CanteenID, st.Floor, st.WindowNo, st.Name, st.AvgPrice,
		0, 0, string(tags), defaultStr(st.Status, "active"),
		st.StatusNote, now, now, now)
	if err != nil {
		return 0, fmt.Errorf("创建窗口失败: %w", err)
	}
	return res.LastInsertId()
}

// UpdateStallStatus 修改营业状态。换上 status_note 时同时刷新时间戳，
// 前端据此判断「近期换老板」是否仍在提示窗口内。
func (s *Store) UpdateStallStatus(ctx context.Context, id int64, status, note string) error {
	res, err := s.conn.ExecContext(ctx,
		`UPDATE stalls SET status = ?, status_note = ?, status_changed_at = ?, updated_at = ?
		 WHERE id = ?`,
		status, note, db.Now(), db.Now(), id)
	if err != nil {
		return fmt.Errorf("更新窗口状态失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
