package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"canteen/internal/db"
	"canteen/internal/model"
)

// ErrInvalid 表示入参不满足业务约束。
// HTTP 层据此返回 400 而不是 500。
var ErrInvalid = errors.New("参数不合法")

// 追评频率上限，按「用户 + 主体」统计。
//
// 超出不直接拒绝，转人工核实：误伤正常用户的代价比放过刷屏更高，
// 且被拒的评价内容会丢失，用户还得重写一遍。
// 这两个阈值只在业务层生效，真正的硬上限仍是 HTTP 层的小时限流。
const (
	ReviewDailyLimit  = 2
	ReviewWeeklyLimit = 10
)

const reviewColumns = `r.id, r.target_type, r.target_id, r.canteen_id, r.stall_id, r.dish_id,
	COALESCE(d.name, ''), r.user_nickname, r.rating, r.tags, r.content, r.images,
	r.amount, r.status, r.is_current, r.user_seq, r.like_count, r.user_id, r.created_at`

func scanReview(sc scanner) (model.Review, string, error) {
	var rv model.Review
	var stallID, dishID sql.NullInt64
	var tags, images, userID string
	var isCurrent int

	err := sc.Scan(
		&rv.ID, &rv.TargetType, &rv.TargetID, &rv.CanteenID, &stallID, &dishID,
		&rv.DishName, &rv.Nickname, &rv.Rating, &tags, &rv.Content, &images,
		&rv.Amount, &rv.Status, &isCurrent, &rv.UserSeq, &rv.LikeCount, &userID, &rv.CreatedAt,
	)
	if err != nil {
		return rv, "", err
	}
	if stallID.Valid {
		v := stallID.Int64
		rv.StallID = &v
	}
	if dishID.Valid {
		v := dishID.Int64
		rv.DishID = &v
	}
	rv.Tags = jsonStrings(tags)
	rv.Images = jsonStrings(images)
	rv.IsCurrent = isCurrent == 1
	return rv, userID, nil
}

// ListReviews 返回某个主体下的评价，按作者分组。
//
// 分页单位是作者而不是单条记录：同一个人可能有多次追评，
// 若按记录分页，一次追评可能被切到两页，前端就拼不出完整的链。
//
// 返回值为：分组后的评价链、参与评价的人数、评价总条数。
// 两个计数用途不同，人数用于「N 人评价」，条数用于判断是否还有更多。
func (s *Store) ListReviews(ctx context.Context, q model.ReviewQuery,
	viewerID string) ([]model.ReviewThread, int, int, error) {

	if _, ok := targetTable[q.TargetType]; !ok {
		return nil, 0, 0, fmt.Errorf("%w: 未知评价主体 %s", ErrInvalid, q.TargetType)
	}

	// 不再过滤 is_current：历史评价要展示，只是默认折叠。
	where := []string{
		"r.target_type = ?", "r.target_id = ?", "r.status = 'published'",
	}
	args := []any{q.TargetType, q.TargetID}

	if q.Filter == "with_image" {
		where = append(where, `json_valid(r.images) AND json_array_length(r.images) > 0`)
	}
	cond := " WHERE " + strings.Join(where, " AND ")

	var people, records int
	if err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*), COUNT(DISTINCT r.user_id) FROM reviews r`+cond, args...,
	).Scan(&records, &people); err != nil {
		return nil, 0, 0, fmt.Errorf("统计评价失败: %w", err)
	}
	if people == 0 {
		return []model.ReviewThread{}, 0, 0, nil
	}

	limit, offset := normalizePage(q.Page, q.PageSize)

	authorOrder := ` ORDER BY last_at DESC`
	switch q.Filter {
	case "best":
		authorOrder = ` ORDER BY max_rating DESC, last_at DESC`
	case "worst":
		authorOrder = ` ORDER BY min_rating ASC, last_at DESC`
	}
	authorArgs := append(append([]any{}, args...), limit, offset)
	authorRows, err := s.conn.QueryContext(ctx,
		`SELECT r.user_id, MAX(r.created_at) AS last_at,
		        MAX(r.rating) AS max_rating, MIN(r.rating) AS min_rating
		 FROM reviews r`+cond+` GROUP BY r.user_id`+authorOrder+` LIMIT ? OFFSET ?`,
		authorArgs...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("查询评价作者失败: %w", err)
	}
	defer authorRows.Close()

	var authors []string
	for authorRows.Next() {
		var uid, lastAt string
		var maxRating, minRating int
		if err := authorRows.Scan(&uid, &lastAt, &maxRating, &minRating); err != nil {
			return nil, 0, 0, err
		}
		authors = append(authors, uid)
	}
	if err := authorRows.Err(); err != nil {
		return nil, 0, 0, err
	}
	if len(authors) == 0 {
		return []model.ReviewThread{}, people, records, nil
	}

	// 取这些作者在该主体下的全部评价，一次查询取回，避免逐人往返
	placeholder := strings.TrimSuffix(strings.Repeat("?,", len(authors)), ",")
	fetchArgs := make([]any, 0, len(args)+len(authors))
	fetchArgs = append(fetchArgs, args...)
	for _, a := range authors {
		fetchArgs = append(fetchArgs, a)
	}
	query := `SELECT ` + reviewColumns + `
		FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id` + cond +
		` AND r.user_id IN (` + placeholder + `)
		ORDER BY r.created_at DESC, r.id DESC`

	rows, err := s.conn.QueryContext(ctx, query, fetchArgs...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("查询评价失败: %w", err)
	}
	defer rows.Close()

	grouped := make(map[string][]model.Review, len(authors))
	for rows.Next() {
		rv, userID, err := scanReview(rows)
		if err != nil {
			return nil, 0, 0, err
		}
		rv.IsMine = viewerID != "" && userID == viewerID
		grouped[userID] = append(grouped[userID], rv)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, err
	}

	out := make([]model.ReviewThread, 0, len(authors))
	for _, uid := range authors {
		items := grouped[uid]
		if len(items) == 0 {
			continue
		}
		out = append(out, model.ReviewThread{
			Nickname: items[0].Nickname,
			IsMine:   items[0].IsMine,
			Items:    items,
		})
	}

	if viewerID != "" {
		if err := s.markLikedByMe(ctx, out, viewerID); err != nil {
			return nil, 0, 0, err
		}
	}
	return out, people, records, nil
}

// markLikedByMe 标出当前用户点过赞的评价。
// 一次查询覆盖整页，避免逐条 EXISTS 子查询。
func (s *Store) markLikedByMe(ctx context.Context, threads []model.ReviewThread, viewerID string) error {
	var ids []any
	for _, t := range threads {
		for _, it := range t.Items {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	placeholder := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := append([]any{viewerID}, ids...)
	rows, err := s.conn.QueryContext(ctx,
		`SELECT review_id FROM review_likes
		 WHERE user_id = ? AND review_id IN (`+placeholder+`)`, args...)
	if err != nil {
		return fmt.Errorf("查询点赞状态失败: %w", err)
	}
	defer rows.Close()

	liked := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		liked[id] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range threads {
		for j := range threads[i].Items {
			threads[i].Items[j].LikedByMe = liked[threads[i].Items[j].ID]
		}
	}
	return nil
}

// CreateReview 写入一条评价，并在同一事务内完成四件事：
//  1. 解析主体在层级中的位置
//  2. 确定这是该用户对此主体的第几次评价
//  3. 插入新评价，并按状态决定它是否成为当前版本
//  4. 重算该主体的评分、评价数、高频标签
//
// 返回值第二个是该评价的序号，供前端立刻显示「第 N 次评价」。
func (s *Store) CreateReview(ctx context.Context, userID, nickname, status string,
	target model.ReviewTarget, in model.ReviewInput) (int64, int, error) {

	if userID == "" {
		return 0, 0, fmt.Errorf("%w: 缺少用户身份", ErrInvalid)
	}
	if in.Rating < 1 || in.Rating > 5 {
		return 0, 0, fmt.Errorf("%w: 评分必须在 1 到 5 之间", ErrInvalid)
	}

	tagsJSON, err := json.Marshal(nonNilStrings(in.Tags))
	if err != nil {
		return 0, 0, err
	}
	imagesJSON, err := json.Marshal(nonNilStrings(in.Images))
	if err != nil {
		return 0, 0, err
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer tx.Rollback()

	canteenID, stallID, dishID, err := targetExists(tx, target.Type, target.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}

	// 序号在事务内取，写入只做一次，之后不再变化。
	// 即使评价被隐藏，序号也不回收，否则「第 3 次评价」会变成「第 2 次」。
	var existing int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM reviews
		 WHERE user_id = ? AND target_type = ? AND target_id = ?`,
		userID, target.Type, target.ID,
	).Scan(&existing); err != nil {
		return 0, 0, fmt.Errorf("统计历史评价失败: %w", err)
	}
	seq := existing + 1

	status = defaultStr(status, "published")
	res, err := tx.ExecContext(ctx,
		`INSERT INTO reviews (target_type, target_id, canteen_id, stall_id, dish_id,
		                      user_id, user_nickname, rating, tags, content, images,
		                      amount, sync_forum_post_id, status, is_current,
		                      user_seq, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 0, ?, ?)`,
		target.Type, target.ID, canteenID, nullableID(stallID), nullableID(dishID),
		userID, nickname, in.Rating, string(tagsJSON),
		strings.TrimSpace(in.Content), string(imagesJSON), in.Amount,
		status, seq, db.Now(),
	)
	if err != nil {
		return 0, 0, fmt.Errorf("写入评价失败: %w", err)
	}
	reviewID, err := res.LastInsertId()
	if err != nil {
		return 0, 0, err
	}

	// 当前版本的判定统一走 syncCurrent：只有最新一条已发布评价计入评分，
	// 待审核与被隐藏的评价不会顶掉用户已有的公开评价。
	if err := syncCurrent(ctx, tx, userID, target.Type, target.ID); err != nil {
		return 0, 0, err
	}

	if status == "published" {
		if err := recalcTarget(tx, target.Type, target.ID); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("提交评价失败: %w", err)
	}
	return reviewID, seq, nil
}

// ReviewQuota 返回该用户对指定主体在最近 24 小时与 7 天内的评价条数。
// 统计包含待审核记录：被转人工的内容同样占用额度，否则刷屏者可以靠 REVIEW_PENDING 绕过。
func (s *Store) ReviewQuota(ctx context.Context, userID string,
	target model.ReviewTarget) (day int, week int, err error) {

	now := time.Now().UTC()
	dayCut := now.Add(-24 * time.Hour).Format("2006-01-02T15:04:05Z")
	weekCut := now.Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")

	err = s.conn.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0),
		        COUNT(*)
		 FROM reviews
		 WHERE user_id = ? AND target_type = ? AND target_id = ? AND created_at >= ?`,
		dayCut, userID, target.Type, target.ID, weekCut,
	).Scan(&day, &week)
	if err != nil {
		return 0, 0, fmt.Errorf("统计评价频率失败: %w", err)
	}
	return day, week, nil
}

// syncCurrent 重建「同一用户在同一主体下只有一条当前评价」的约束。
//
// 先把该用户对此主体的标记全部清零，再把最新一条已发布评价置为当前。
// 这样隐藏、恢复、审核通过都不需要各自处理，状态一变调用一次即可。
func syncCurrent(ctx context.Context, tx *sql.Tx, userID, targetType string, targetID int64) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET is_current = 0
		 WHERE user_id = ? AND target_type = ? AND target_id = ? AND is_current = 1`,
		userID, targetType, targetID,
	); err != nil {
		return fmt.Errorf("折叠旧评价失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET is_current = 1
		 WHERE id = (SELECT id FROM reviews
		             WHERE user_id = ? AND target_type = ? AND target_id = ?
		               AND status = 'published'
		             ORDER BY created_at DESC, id DESC LIMIT 1)`,
		userID, targetType, targetID,
	); err != nil {
		return fmt.Errorf("标记当前评价失败: %w", err)
	}
	return nil
}

// GetReview 读取单条评价，用于提交后回显。
func (s *Store) GetReview(ctx context.Context, id int64) (*model.Review, error) {
	query := `SELECT ` + reviewColumns + `
		FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id WHERE r.id = ?`
	rv, _, err := scanReview(s.conn.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询评价失败: %w", err)
	}
	return &rv, nil
}

// MyReview 返回该用户对指定主体的当前评价，没有则 nil。
// 只取已发布的那一条：待审核内容不该出现在「我的评价」里伪装成已发布。
func (s *Store) MyReview(ctx context.Context, target model.ReviewTarget, userID string) (*model.Review, error) {
	if userID == "" {
		return nil, nil
	}
	query := `SELECT ` + reviewColumns + `
		FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id
		WHERE r.target_type = ? AND r.target_id = ? AND r.user_id = ?
		  AND r.is_current = 1 AND r.status = 'published'
		ORDER BY r.created_at DESC LIMIT 1`
	rv, _, err := scanReview(s.conn.QueryRowContext(ctx, query, target.Type, target.ID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询我的评价失败: %w", err)
	}
	return &rv, nil
}

// ReviewHistory 返回该用户对指定主体的全部评价，按时间倒序。
// 供「我的评价」展示追评链，也用于提示还能写几条。
func (s *Store) ReviewHistory(ctx context.Context, target model.ReviewTarget,
	userID string) ([]model.Review, error) {

	if userID == "" {
		return nil, nil
	}
	rows, err := s.conn.QueryContext(ctx,
		`SELECT `+reviewColumns+`
		 FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id
		 WHERE r.target_type = ? AND r.target_id = ? AND r.user_id = ?
		   AND r.status <> 'hidden'
		 ORDER BY r.created_at DESC, r.id DESC`,
		target.Type, target.ID, userID)
	if err != nil {
		return nil, fmt.Errorf("查询我的评价历史失败: %w", err)
	}
	defer rows.Close()

	var out []model.Review
	for rows.Next() {
		rv, _, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		rv.IsMine = true
		out = append(out, rv)
	}
	return out, rows.Err()
}

// SetReviewStatus 供后台审核：published / hidden / pending_review。
// 状态变化会重建当前版本标记，并触发所属主体重算。
func (s *Store) SetReviewStatus(ctx context.Context, reviewID int64, status string) error {
	if status != "published" && status != "hidden" && status != "pending_review" {
		return fmt.Errorf("%w: 未知状态 %s", ErrInvalid, status)
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var targetType, userID string
	var targetID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT target_type, target_id, user_id FROM reviews WHERE id = ?`, reviewID,
	).Scan(&targetType, &targetID, &userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET status = ? WHERE id = ?`, status, reviewID); err != nil {
		return err
	}
	// 审核通过要顶掉旧评价，隐藏或退回则要让上一条接替，
	// 两种方向都由 syncCurrent 统一处理。
	if err := syncCurrent(ctx, tx, userID, targetType, targetID); err != nil {
		return err
	}
	if err := recalcTarget(tx, targetType, targetID); err != nil {
		return err
	}
	return tx.Commit()
}

// LikeReview 点赞一条评价，返回最新点赞数。
// 同一用户重复调用结果不叠加；不允许给自己点赞。
func (s *Store) LikeReview(ctx context.Context, reviewID int64, userID string) (int, error) {
	return s.setLike(ctx, reviewID, userID, true)
}

// UnlikeReview 取消点赞，返回最新点赞数。
func (s *Store) UnlikeReview(ctx context.Context, reviewID int64, userID string) (int, error) {
	return s.setLike(ctx, reviewID, userID, false)
}

func (s *Store) setLike(ctx context.Context, reviewID int64, userID string, like bool) (int, error) {
	if userID == "" {
		return 0, fmt.Errorf("%w: 缺少用户身份", ErrInvalid)
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var ownerID string
	if err := tx.QueryRowContext(ctx,
		`SELECT user_id FROM reviews WHERE id = ? AND status = 'published'`, reviewID,
	).Scan(&ownerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if ownerID == userID {
		return 0, fmt.Errorf("%w: 不能给自己的评价点赞", ErrInvalid)
	}

	if like {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO review_likes (review_id, user_id, created_at)
			 VALUES (?, ?, ?)`, reviewID, userID, db.Now(),
		); err != nil {
			return 0, fmt.Errorf("写入点赞失败: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM review_likes WHERE review_id = ? AND user_id = ?`,
			reviewID, userID,
		); err != nil {
			return 0, fmt.Errorf("取消点赞失败: %w", err)
		}
	}

	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM review_likes WHERE review_id = ?`, reviewID,
	).Scan(&count); err != nil {
		return 0, err
	}
	// 计数以明细表为准回写，避免并发下累加漂移
	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET like_count = ? WHERE id = ?`, count, reviewID,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

// SetForumPostID 记录同步到论坛后的帖子 ID。
func (s *Store) SetForumPostID(ctx context.Context, reviewID int64, postID string) error {
	_, err := s.conn.ExecContext(ctx,
		`UPDATE reviews SET sync_forum_post_id = ? WHERE id = ?`, postID, reviewID)
	return err
}

func nullableID(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nonNilStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
