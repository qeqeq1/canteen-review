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

// ErrInvalid 表示入参不满足业务约束。
// HTTP 层据此返回 400 而不是 500。
var ErrInvalid = errors.New("参数不合法")

const reviewColumns = `r.id, r.target_type, r.target_id, r.canteen_id, r.stall_id, r.dish_id,
	COALESCE(d.name, ''), r.user_nickname, r.rating, r.tags, r.content, r.images,
	r.amount, r.status, r.is_current, r.user_id, r.created_at`

func scanReview(sc scanner) (model.Review, string, error) {
	var rv model.Review
	var stallID, dishID sql.NullInt64
	var tags, images, userID string
	var isCurrent int

	err := sc.Scan(
		&rv.ID, &rv.TargetType, &rv.TargetID, &rv.CanteenID, &stallID, &dishID,
		&rv.DishName, &rv.Nickname, &rv.Rating, &tags, &rv.Content, &images,
		&rv.Amount, &rv.Status, &isCurrent, &userID, &rv.CreatedAt,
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

// ListReviews 返回某个主体下的分页评价。
// viewerID 为空表示匿名访问。
func (s *Store) ListReviews(ctx context.Context, q model.ReviewQuery, viewerID string) ([]model.Review, int, error) {
	if _, ok := targetTable[q.TargetType]; !ok {
		return nil, 0, fmt.Errorf("%w: 未知评价主体 %s", ErrInvalid, q.TargetType)
	}

	// 只返回当前版本的评价：被追评折叠的旧记录仍留在库里，
	// 但不进时间线，否则标题的条数会和评分用的有效条数对不上。
	where := []string{
		"r.target_type = ?", "r.target_id = ?",
		"r.status = 'published'", "r.is_current = 1",
	}
	args := []any{q.TargetType, q.TargetID}

	if q.Filter == "with_image" {
		where = append(where, `json_valid(r.images) AND json_array_length(r.images) > 0`)
	}

	cond := " WHERE " + strings.Join(where, " AND ")

	var total int
	if err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM reviews r`+cond, args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计评价失败: %w", err)
	}

	order := ` ORDER BY r.created_at DESC, r.id DESC`
	switch q.Filter {
	case "best":
		order = ` ORDER BY r.rating DESC, r.created_at DESC`
	case "worst":
		order = ` ORDER BY r.rating ASC, r.created_at DESC`
	}

	limit, offset := normalizePage(q.Page, q.PageSize)
	pageArgs := make([]any, len(args), len(args)+2)
	copy(pageArgs, args)
	pageArgs = append(pageArgs, limit, offset)

	query := `SELECT ` + reviewColumns + `
		FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id` + cond + order + ` LIMIT ? OFFSET ?`

	rows, err := s.conn.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("查询评价失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Review, 0, limit)
	for rows.Next() {
		rv, userID, err := scanReview(rows)
		if err != nil {
			return nil, 0, err
		}
		rv.IsMine = viewerID != "" && userID == viewerID
		out = append(out, rv)
	}
	return out, total, rows.Err()
}

// CreateReview 写入一条评价，并在同一事务内完成四件事：
//  1. 解析主体在层级中的位置
//  2. 把该用户对同一主体的旧评价 is_current 置 0（追评折叠）
//  3. 插入新评价
//  4. 重算该主体的评分、评价数、高频标签
func (s *Store) CreateReview(ctx context.Context, userID, nickname, status string,
	target model.ReviewTarget, in model.ReviewInput) (int64, error) {

	if userID == "" {
		return 0, fmt.Errorf("%w: 缺少用户身份", ErrInvalid)
	}
	if in.Rating < 1 || in.Rating > 5 {
		return 0, fmt.Errorf("%w: 评分必须在 1 到 5 之间", ErrInvalid)
	}

	tagsJSON, err := json.Marshal(nonNilStrings(in.Tags))
	if err != nil {
		return 0, err
	}
	imagesJSON, err := json.Marshal(nonNilStrings(in.Images))
	if err != nil {
		return 0, err
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer tx.Rollback()

	canteenID, stallID, dishID, err := targetExists(tx, target.Type, target.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	// 先折叠旧评价，再插入新评价，保证新记录一定是当前版本
	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET is_current = 0
		 WHERE user_id = ? AND target_type = ? AND target_id = ? AND is_current = 1`,
		userID, target.Type, target.ID,
	); err != nil {
		return 0, fmt.Errorf("折叠旧评价失败: %w", err)
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO reviews (target_type, target_id, canteen_id, stall_id, dish_id,
		                      user_id, user_nickname, rating, tags, content, images,
		                      amount, sync_forum_post_id, status, is_current, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 1, ?)`,
		target.Type, target.ID, canteenID, nullableID(stallID), nullableID(dishID),
		userID, nickname, in.Rating, string(tagsJSON),
		strings.TrimSpace(in.Content), string(imagesJSON), in.Amount,
		defaultStr(status, "published"), db.Now(),
	)
	if err != nil {
		return 0, fmt.Errorf("写入评价失败: %w", err)
	}
	reviewID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if err := recalcTarget(tx, target.Type, target.ID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交评价失败: %w", err)
	}
	return reviewID, nil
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

// MyReview 返回该用户对指定主体的当前有效评价，没有则 nil。
func (s *Store) MyReview(ctx context.Context, target model.ReviewTarget, userID string) (*model.Review, error) {
	if userID == "" {
		return nil, nil
	}
	query := `SELECT ` + reviewColumns + `
		FROM reviews r LEFT JOIN dishes d ON d.id = r.dish_id
		WHERE r.target_type = ? AND r.target_id = ? AND r.user_id = ?
		  AND r.is_current = 1 AND r.status <> 'hidden'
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

// SetReviewStatus 供后台审核：published / hidden / pending_review。
// 状态变化会触发所属主体重算，hidden 的评价不再计入均分。
func (s *Store) SetReviewStatus(ctx context.Context, reviewID int64, status string) error {
	if status != "published" && status != "hidden" && status != "pending_review" {
		return fmt.Errorf("%w: 未知状态 %s", ErrInvalid, status)
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var targetType string
	var targetID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT target_type, target_id FROM reviews WHERE id = ?`, reviewID,
	).Scan(&targetType, &targetID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE reviews SET status = ? WHERE id = ?`, status, reviewID); err != nil {
		return err
	}
	if err := recalcTarget(tx, targetType, targetID); err != nil {
		return err
	}
	return tx.Commit()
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
