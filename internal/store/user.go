package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"canteen/internal/db"
)

// UpsertUser 在登录成功后刷新用户缓存。
// user_id 由 Auth 服务提供，这里不存学号明文。
func (s *Store) UpsertUser(ctx context.Context, userID, nickname string) error {
	if userID == "" {
		return fmt.Errorf("%w: userID 为空", ErrInvalid)
	}
	now := db.Now()
	_, err := s.conn.ExecContext(ctx,
		`INSERT INTO users (id, nickname, created_at, last_login_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET
		   nickname = excluded.nickname,
		   last_login_at = excluded.last_login_at`,
		userID, nickname, now, now)
	if err != nil {
		return fmt.Errorf("写入用户失败: %w", err)
	}
	return nil
}

// BannedReason 返回封禁原因，未封禁返回空串。
func (s *Store) BannedReason(ctx context.Context, userID string) (string, error) {
	var reason string
	err := s.conn.QueryRowContext(ctx,
		`SELECT banned_reason FROM users WHERE id = ?`, userID).Scan(&reason)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("查询封禁状态失败: %w", err)
	}
	return reason, nil
}

// ConsumeTicket 原子消费一个 ticket 指纹。
//
// 返回 true 表示首次使用，false 表示重放。
// 依赖 PRIMARY KEY 冲突实现，不需要额外加锁。
func (s *Store) ConsumeTicket(ctx context.Context, digest, userID string) (bool, error) {
	res, err := s.conn.ExecContext(ctx,
		`INSERT INTO consumed_tickets (ticket_hash, user_id, consumed_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT (ticket_hash) DO NOTHING`,
		digest, userID, db.Now())
	if err != nil {
		return false, fmt.Errorf("记录 ticket 失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// PurgeExpiredTickets 清理超过 7 天的 ticket 记录，避免表无限增长。
// 由后台定时任务调用。
func (s *Store) PurgeExpiredTickets(ctx context.Context) (int64, error) {
	// 时间统一为 ISO8601 UTC，字符串比较等价于时间比较
	cutoff := time.Now().UTC().Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05Z")
	res, err := s.conn.ExecContext(ctx,
		`DELETE FROM consumed_tickets WHERE consumed_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UserCount 供健康检查与运营看板使用。
func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// EnsureCanteenSeed 在库为空时写入一份最小示例数据，
// 便于首次启动就能看到完整界面。已有数据时不做任何修改。
func (s *Store) EnsureCanteenSeed(ctx context.Context) error {
	var n int
	if err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM canteens`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	now := db.Now()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	seed := []struct {
		campus string
		name   string
		floors string
		order  int
	}{
		{"主校区", "第一食堂", `["1F","2F"]`, 1},
		{"主校区", "第二食堂", `["1F","2F","3F"]`, 2},
		{"主校区", "清真食堂", `["1F"]`, 3},
	}
	ids := make([]int64, 0, len(seed))
	for _, c := range seed {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO canteens (campus, name, floors, sort_order, status, created_at)
			 VALUES (?, ?, ?, ?, 'active', ?)`, c.campus, c.name, c.floors, c.order, now)
		if err != nil {
			return fmt.Errorf("写入示例食堂失败: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}

	stalls := []struct {
		canteenIdx int
		floor      string
		windowNo   string
		name       string
		avgPrice   int
	}{
		{0, "1F", "A01", "川味小炒", 1400},
		{0, "1F", "A02", "兰州牛肉面", 1200},
		{0, "2F", "B01", "石锅拌饭", 1600},
		{1, "1F", "C01", "肉夹馍与凉皮", 900},
		{1, "2F", "C02", "港式烧腊", 1800},
		{2, "1F", "D01", "清真牛肉拉面", 1300},
	}
	for _, st := range stalls {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO stalls (canteen_id, floor, window_no, name, avg_price,
			                     rating_score, review_count, top_tags, status,
			                     status_note, status_changed_at, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, 0, 0, '[]', 'active', '', '', ?, ?)`,
			ids[st.canteenIdx], st.floor, st.windowNo, st.name, st.avgPrice, now, now,
		); err != nil {
			return fmt.Errorf("写入示例窗口失败: %w", err)
		}
	}
	return tx.Commit()
}
