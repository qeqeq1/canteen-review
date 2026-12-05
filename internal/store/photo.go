package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"canteen/internal/db"
	"canteen/internal/model"
)

// 每个主体允许的照片分类。
// 食堂独有平面图，窗口独有菜单，菜品只有实拍。
var kindByTarget = map[string]map[string]bool{
	"canteen": {"floorplan": true, "env": true, "location": true, "dish": true},
	"stall":   {"menu": true, "location": true, "env": true, "dish": true},
	"dish":    {"dish": true},
}

const photoColumns = `id, target_type, target_id, canteen_id, stall_id, kind,
	url, width, height, uploader_id, source, status, created_at`

func scanPhoto(sc scanner) (model.Photo, error) {
	var p model.Photo
	var stallID sql.NullInt64
	err := sc.Scan(&p.ID, &p.TargetType, &p.TargetID, &p.CanteenID, &stallID,
		&p.Kind, &p.URL, &p.Width, &p.Height, &p.UploaderID,
		&p.Source, &p.Status, &p.CreatedAt)
	if stallID.Valid {
		v := stallID.Int64
		p.StallID = &v
	}
	return p, err
}

// ListPhotos 返回某主体的相册。kind 为空表示全部。
func (s *Store) ListPhotos(ctx context.Context, targetType string, targetID int64, kind string) ([]model.Photo, error) {
	kinds, ok := kindByTarget[targetType]
	if !ok {
		return nil, fmt.Errorf("%w: 未知主体 %s", ErrInvalid, targetType)
	}
	if kind != "" && !kinds[kind] {
		return nil, fmt.Errorf("%w: 主体 %s 不支持分类 %s", ErrInvalid, targetType, kind)
	}

	query := `SELECT ` + photoColumns + ` FROM photos
	          WHERE target_type = ? AND target_id = ? AND status = 'published'`
	args := []any{targetType, targetID}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	// 运营上传的排在前面，同一来源内按新到旧
	query += ` ORDER BY CASE source WHEN 'admin' THEN 0 ELSE 1 END, id DESC LIMIT 60`

	rows, err := s.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询相册失败: %w", err)
	}
	defer rows.Close()

	out := []model.Photo{}
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CountPhotos 按分类统计数量，用于页签上的角标。
func (s *Store) CountPhotos(ctx context.Context, targetType string, targetID int64) (map[string]int, error) {
	rows, err := s.conn.QueryContext(ctx,
		`SELECT kind, COUNT(*) FROM photos
		 WHERE target_type = ? AND target_id = ? AND status = 'published'
		 GROUP BY kind`, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("统计相册失败: %w", err)
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, err
		}
		out[kind] = n
	}
	return out, rows.Err()
}

// CreatePhoto 登记一张已直传到对象存储的图片。
// 只存 URL，不存二进制，应用服务器不参与图片流量。
func (s *Store) CreatePhoto(ctx context.Context, p *model.Photo) (int64, error) {
	kinds, ok := kindByTarget[p.TargetType]
	if !ok {
		return 0, fmt.Errorf("%w: 未知主体 %s", ErrInvalid, p.TargetType)
	}
	if !kinds[p.Kind] {
		return 0, fmt.Errorf("%w: 主体 %s 不支持分类 %s", ErrInvalid, p.TargetType, p.Kind)
	}
	if strings.TrimSpace(p.URL) == "" {
		return 0, fmt.Errorf("%w: 图片地址为空", ErrInvalid)
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	canteenID, stallID, _, err := targetExists(tx, p.TargetType, p.TargetID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO photos (target_type, target_id, canteen_id, stall_id, kind,
		                     url, width, height, uploader_id, source, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'published', ?)`,
		p.TargetType, p.TargetID, canteenID, nullableID(stallID), p.Kind,
		p.URL, p.Width, p.Height, p.UploaderID,
		defaultStr(p.Source, "user"), db.Now())
	if err != nil {
		return 0, fmt.Errorf("保存照片失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	// 菜品没有独立主图时，用第一张实拍补上封面
	if p.TargetType == "dish" && p.Kind == "dish" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE dishes SET image_url = ?, updated_at = ?
			 WHERE id = ? AND image_url = ''`, p.URL, db.Now(), p.TargetID); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// DeletePhoto 删除照片。上传者本人或管理员可删。
func (s *Store) DeletePhoto(ctx context.Context, id int64, userID string, isAdmin bool) error {
	var uploader string
	if err := s.conn.QueryRowContext(ctx,
		`SELECT uploader_id FROM photos WHERE id = ?`, id).Scan(&uploader); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !isAdmin && uploader != userID {
		return fmt.Errorf("%w: 只能删除自己上传的图片", ErrInvalid)
	}
	// 软删除：保留记录，便于追溯上传者
	_, err := s.conn.ExecContext(ctx, `UPDATE photos SET status = 'hidden' WHERE id = ?`, id)
	return err
}

// SetPhotoStatus 供后台审核。
func (s *Store) SetPhotoStatus(ctx context.Context, id int64, status string) error {
	if status != "published" && status != "hidden" {
		return fmt.Errorf("%w: 状态只能是 published 或 hidden", ErrInvalid)
	}
	res, err := s.conn.ExecContext(ctx, `UPDATE photos SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountPhotosSince 统计某用户在时间点之后上传的数量，用于限流。
func (s *Store) CountPhotosSince(ctx context.Context, userID, since string) (int, error) {
	var n int
	err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM photos WHERE uploader_id = ? AND created_at > ?`,
		userID, since).Scan(&n)
	return n, err
}

// ReviewImage 是评价图片的聚合视图，用于「全部实拍」入口。
type ReviewImage struct {
	URL       string `json:"url"`
	ReviewID  int64  `json:"review_id"`
	Rating    int    `json:"rating"`
	Nickname  string `json:"nickname"`
	CreatedAt string `json:"created_at"`
}

// ListReviewImages 把某主体下所有评价图片展开成一条时间线。
// 不复制数据，评价隐藏或删除后自动消失。
func (s *Store) ListReviewImages(ctx context.Context, targetType string, targetID int64, limit int) ([]ReviewImage, error) {
	if limit <= 0 || limit > 120 {
		limit = 60
	}
	rows, err := s.conn.QueryContext(ctx,
		`SELECT j.value, r.id, r.rating, r.user_nickname, r.created_at
		 FROM reviews r, json_each(r.images) j
		 WHERE r.target_type = ? AND r.target_id = ?
		   AND r.status = 'published' AND r.is_current = 1
		   AND json_valid(r.images) AND json_array_length(r.images) > 0
		 ORDER BY r.created_at DESC
		 LIMIT ?`, targetType, targetID, limit)
	if err != nil {
		return nil, fmt.Errorf("查询评价图片失败: %w", err)
	}
	defer rows.Close()

	out := []ReviewImage{}
	for rows.Next() {
		var img ReviewImage
		if err := rows.Scan(&img.URL, &img.ReviewID, &img.Rating, &img.Nickname, &img.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, rows.Err()
}

// RatingDistribution 返回各星级条数，索引 1 到 5。
func (s *Store) RatingDistribution(ctx context.Context, targetType string, targetID int64) ([6]int, error) {
	var out [6]int
	rows, err := s.conn.QueryContext(ctx,
		`SELECT rating, COUNT(*) FROM reviews
		 WHERE target_type = ? AND target_id = ?
		   AND status = 'published' AND is_current = 1
		 GROUP BY rating`, targetType, targetID)
	if err != nil {
		return out, fmt.Errorf("统计评分分布失败: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var rating, n int
		if err := rows.Scan(&rating, &n); err != nil {
			return out, err
		}
		if rating >= 1 && rating <= 5 {
			out[rating] = n
		}
	}
	return out, rows.Err()
}

// StallGalleryCover 取窗口相册里最适合做封面的图：
// 出品优先，其次环境，最后菜单。没有则返回空串。
func (s *Store) StallGalleryCover(ctx context.Context, stallID int64) (string, error) {
	var url string
	err := s.conn.QueryRowContext(ctx,
		`SELECT url FROM photos
		 WHERE stall_id = ? AND status = 'published'
		   AND kind IN ('dish', 'env', 'menu', 'location')
		 ORDER BY CASE kind WHEN 'dish' THEN 0 WHEN 'env' THEN 1 WHEN 'menu' THEN 2 ELSE 3 END,
		          id DESC
		 LIMIT 1`, stallID).Scan(&url)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return url, err
}
