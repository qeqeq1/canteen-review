package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"canteen/internal/db"
	"canteen/internal/model"
)

// ListDishes 返回窗口下全部在售与售罄菜品。
// 下架菜品不返回，避免学生看到已停售的菜去点单。
func (s *Store) ListDishes(ctx context.Context, stallID int64) ([]model.Dish, error) {
	rows, err := s.conn.QueryContext(ctx,
		`SELECT id, stall_id, name, price, recommend_count, avoid_count,
		        rating_score, review_count, top_tags, image_url, status
		 FROM dishes
		 WHERE stall_id = ? AND status <> 'discontinued'
		 ORDER BY (recommend_count - avoid_count) DESC, rating_score DESC, id ASC`, stallID)
	if err != nil {
		return nil, fmt.Errorf("查询菜品失败: %w", err)
	}
	defer rows.Close()

	out := []model.Dish{}
	for rows.Next() {
		var d model.Dish
		var tags string
		if err := rows.Scan(&d.ID, &d.StallID, &d.Name, &d.Price,
			&d.RecommendCount, &d.AvoidCount,
			&d.RatingScore, &d.ReviewCount, &tags, &d.ImageURL, &d.Status); err != nil {
			return nil, err
		}
		d.TopTags = jsonStrings(tags)
		out = append(out, d)
	}
	return out, rows.Err()
}

// VoteDish 记一次推荐或避雷。
// 同一用户改票时翻转两个计数，新增票时只加一边。
func (s *Store) VoteDish(ctx context.Context, dishID int64, userID, vote string) error {
	if userID == "" {
		return fmt.Errorf("%w: 缺少用户身份", ErrInvalid)
	}
	if vote != "up" && vote != "down" {
		return fmt.Errorf("%w: vote 只能是 up 或 down", ErrInvalid)
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM dishes WHERE id = ?`, dishID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	var prev string
	err = tx.QueryRowContext(ctx,
		`SELECT vote FROM dish_votes WHERE dish_id = ? AND user_id = ?`, dishID, userID).Scan(&prev)

	now := db.Now()
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO dish_votes (dish_id, user_id, vote, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?)`, dishID, userID, vote, now, now); err != nil {
			return fmt.Errorf("记录投票失败: %w", err)
		}
		if err := bumpDishCount(ctx, tx, dishID, vote, +1); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if prev == vote {
			// 重复投同一票视为无操作
			return tx.Commit()
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE dish_votes SET vote = ?, updated_at = ? WHERE dish_id = ? AND user_id = ?`,
			vote, now, dishID, userID); err != nil {
			return err
		}
		if err := bumpDishCount(ctx, tx, dishID, prev, -1); err != nil {
			return err
		}
		if err := bumpDishCount(ctx, tx, dishID, vote, +1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func bumpDishCount(ctx context.Context, tx *sql.Tx, dishID int64, vote string, delta int) error {
	column := "recommend_count"
	if vote == "down" {
		column = "avoid_count"
	}
	// MAX(0, ...) 防止计数被减成负数
	query := fmt.Sprintf(
		`UPDATE dishes SET %s = MAX(0, %s + ?), updated_at = ? WHERE id = ?`,
		column, column)
	if _, err := tx.ExecContext(ctx, query, delta, db.Now(), dishID); err != nil {
		return fmt.Errorf("更新菜品计数失败: %w", err)
	}
	return nil
}

// MyDishVotes 返回该用户在本窗口各菜品的投票，供前端高亮已投状态。
func (s *Store) MyDishVotes(ctx context.Context, stallID int64, userID string) (map[int64]string, error) {
	out := map[int64]string{}
	if userID == "" {
		return out, nil
	}
	rows, err := s.conn.QueryContext(ctx,
		`SELECT dv.dish_id, dv.vote
		 FROM dish_votes dv JOIN dishes d ON d.id = dv.dish_id
		 WHERE d.stall_id = ? AND dv.user_id = ?`, stallID, userID)
	if err != nil {
		return nil, fmt.Errorf("查询我的投票失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// CreateDish 建档。
func (s *Store) CreateDish(ctx context.Context, d *model.Dish) (int64, error) {
	now := db.Now()
	res, err := s.conn.ExecContext(ctx,
		`INSERT INTO dishes (stall_id, name, price, recommend_count, avoid_count,
		                     image_url, status, created_at, updated_at)
		 VALUES (?, ?, ?, 0, 0, ?, ?, ?, ?)`,
		d.StallID, d.Name, d.Price, d.ImageURL, defaultStr(d.Status, "available"), now, now)
	if err != nil {
		return 0, fmt.Errorf("创建菜品失败: %w", err)
	}
	return res.LastInsertId()
}

// UpdateDishPrice 修改菜品价格（单位：分）。
func (s *Store) UpdateDishPrice(ctx context.Context, dishID int64, price int) error {
	if price < 0 {
		return fmt.Errorf("%w: 价格不能为负", ErrInvalid)
	}
	res, err := s.conn.ExecContext(ctx,
		`UPDATE dishes SET price = ?, updated_at = ? WHERE id = ?`, price, db.Now(), dishID)
	if err != nil {
		return fmt.Errorf("更新菜品价格失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DishContext 返回菜品所属的食堂名、窗口名与窗口 ID，供论坛卡片构造标题。
func (s *Store) DishContext(ctx context.Context, dishID int64) (canteenName, stallName string, stallID int64, err error) {
	err = s.conn.QueryRowContext(ctx,
		`SELECT c.name, s.name, s.id
		 FROM dishes d
		 JOIN stalls s ON s.id = d.stall_id
		 JOIN canteens c ON c.id = s.canteen_id
		 WHERE d.id = ?`, dishID,
	).Scan(&canteenName, &stallName, &stallID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", 0, ErrNotFound
	}
	return canteenName, stallName, stallID, err
}
