package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"canteen/internal/model"
)

var ErrNotFound = errors.New("记录不存在")

// ListCanteens 按校区分组返回食堂。campus 为空表示全部。
func (s *Store) ListCanteens(ctx context.Context, campus string) ([]model.Canteen, error) {
	query := `SELECT c.id, c.campus, c.name, c.floors, c.sort_order, c.status,
	                 c.rating_score, c.review_count, c.top_tags, c.created_at,
	                 (SELECT COUNT(*) FROM stalls st WHERE st.canteen_id = c.id AND st.status <> 'closed')
	          FROM canteens c
	          WHERE c.status = 'active'`
	args := []any{}
	if campus != "" {
		query += ` AND c.campus = ?`
		args = append(args, campus)
	}
	query += ` ORDER BY c.campus ASC, c.sort_order ASC, c.id ASC`

	rows, err := s.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询食堂失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Canteen, 0, 16)
	for rows.Next() {
		var c model.Canteen
		var floors, tags string
		if err := rows.Scan(&c.ID, &c.Campus, &c.Name, &floors,
			&c.SortOrder, &c.Status, &c.RatingScore, &c.ReviewCount, &tags,
			&c.CreatedAt, &c.StallCount); err != nil {
			return nil, err
		}
		c.Floors = jsonStrings(floors)
		c.TopTags = jsonStrings(tags)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Campuses 返回去重后的校区列表，供前端切换胶囊使用。
func (s *Store) Campuses(ctx context.Context) ([]string, error) {
	rows, err := s.conn.QueryContext(ctx,
		`SELECT DISTINCT campus FROM canteens WHERE status = 'active' AND campus <> '' ORDER BY campus`)
	if err != nil {
		return nil, fmt.Errorf("查询校区失败: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCanteen 按 ID 读取单个食堂。
func (s *Store) GetCanteen(ctx context.Context, id int64) (*model.Canteen, error) {
	var c model.Canteen
	var floors, tags string
	err := s.conn.QueryRowContext(ctx,
		`SELECT id, campus, name, floors, sort_order, status,
		        rating_score, review_count, top_tags, created_at
		 FROM canteens WHERE id = ?`, id,
	).Scan(&c.ID, &c.Campus, &c.Name, &floors, &c.SortOrder, &c.Status,
		&c.RatingScore, &c.ReviewCount, &tags, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询食堂失败: %w", err)
	}
	c.Floors = jsonStrings(floors)
	c.TopTags = jsonStrings(tags)
	return &c, nil
}

// CreateCanteen 供初始化脚本或后台建档使用。
func (s *Store) CreateCanteen(ctx context.Context, c *model.Canteen) (int64, error) {
	floors, err := json.Marshal(c.Floors)
	if err != nil {
		return 0, err
	}
	if c.Floors == nil {
		floors = []byte("[]")
	}
	res, err := s.conn.ExecContext(ctx,
		`INSERT INTO canteens (campus, name, floors, sort_order, status, created_at)
		 VALUES (?, ?, ?, ?, 'active', datetime('now'))`,
		c.Campus, c.Name, string(floors), c.SortOrder)
	if err != nil {
		return 0, fmt.Errorf("创建食堂失败: %w", err)
	}
	return res.LastInsertId()
}
