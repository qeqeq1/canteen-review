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

// CreateCorrection 写入一条待审核的纠错记录。
// 学生提交不直接改数据，必须经审核，避免恶意篡改价格或状态。
func (s *Store) CreateCorrection(ctx context.Context, reporterID string, in model.CorrectionInput) (int64, error) {
	if reporterID == "" {
		return 0, fmt.Errorf("%w: 缺少用户身份", ErrInvalid)
	}
	switch in.TargetType {
	case "stall", "dish":
	default:
		return 0, fmt.Errorf("%w: target_type 只能是 stall 或 dish", ErrInvalid)
	}
	switch in.ActionType {
	case "create":
		if in.TargetType != "stall" {
			return 0, fmt.Errorf("%w: 新建只支持 target_type=stall", ErrInvalid)
		}
	case "price_change", "closed", "boss_changed":
		if in.TargetID <= 0 {
			return 0, fmt.Errorf("%w: 该操作必须指定 target_id", ErrInvalid)
		}
	default:
		return 0, fmt.Errorf("%w: 未知 action_type", ErrInvalid)
	}

	// 同一用户对同一目标同类操作，24 小时内只保留一条待审记录，
	// 避免误触重复提交堆积。
	var dup int
	if err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM corrections
		 WHERE reporter_user_id = ? AND target_type = ? AND target_id = ?
		   AND action_type = ? AND status = 'pending'
		   AND created_at > ?`,
		reporterID, in.TargetType, in.TargetID, in.ActionType,
		time.Now().UTC().Add(-24*time.Hour).Format("2006-01-02T15:04:05Z"),
	).Scan(&dup); err != nil {
		return 0, fmt.Errorf("检查重复提交失败: %w", err)
	}
	if dup > 0 {
		return 0, fmt.Errorf("%w: 同类纠错已在审核中", ErrInvalid)
	}

	payload, err := json.Marshal(in.Payload)
	if err != nil {
		return 0, fmt.Errorf("%w: payload 无法序列化", ErrInvalid)
	}
	if in.Payload == nil {
		payload = []byte("{}")
	}

	res, err := s.conn.ExecContext(ctx,
		`INSERT INTO corrections (target_type, target_id, action_type, payload,
		                          reporter_user_id, status, created_at)
		 VALUES (?, ?, ?, ?, ?, 'pending', ?)`,
		in.TargetType, in.TargetID, in.ActionType, string(payload), reporterID, db.Now())
	if err != nil {
		return 0, fmt.Errorf("提交纠错失败: %w", err)
	}
	return res.LastInsertId()
}

// ListCorrections 供后台审核列表使用。
func (s *Store) ListCorrections(ctx context.Context, status string, page, size int) ([]model.Correction, int, error) {
	where := " WHERE 1 = 1"
	args := []any{}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}

	var total int
	if err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM corrections`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit, offset := normalizePage(page, size)
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.conn.QueryContext(ctx,
		`SELECT id, target_type, target_id, action_type, payload, status, reporter_user_id,
		        review_note, created_at
		 FROM corrections`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("查询纠错失败: %w", err)
	}
	defer rows.Close()

	out := []model.Correction{}
	for rows.Next() {
		var c model.Correction
		var payload string
		if err := rows.Scan(&c.ID, &c.TargetType, &c.TargetID, &c.ActionType,
			&payload, &c.Status, &c.Reporter, &c.ReviewNote, &c.CreatedAt); err != nil {
			return nil, 0, err
		}
		c.Payload = map[string]any{}
		if err := json.Unmarshal([]byte(payload), &c.Payload); err != nil {
			c.Payload = map[string]any{"_raw": payload}
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ListMyCorrections 返回当前用户提交的纠错记录及处理结果。
// 学生需要在页面上看到「审核中 / 已采纳 / 未采纳」。
func (s *Store) ListMyCorrections(ctx context.Context, userID string, page, size int) ([]model.Correction, int, error) {
	if userID == "" {
		return []model.Correction{}, 0, nil
	}
	var total int
	if err := s.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM corrections WHERE reporter_user_id = ?`, userID,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计我的纠错失败: %w", err)
	}

	limit, offset := normalizePage(page, size)
	rows, err := s.conn.QueryContext(ctx,
		`SELECT id, target_type, target_id, action_type, payload, status, reporter_user_id,
		        review_note, created_at
		 FROM corrections WHERE reporter_user_id = ?
		 ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("查询我的纠错失败: %w", err)
	}
	defer rows.Close()

	out := []model.Correction{}
	for rows.Next() {
		var c model.Correction
		var payload string
		if err := rows.Scan(&c.ID, &c.TargetType, &c.TargetID, &c.ActionType,
			&payload, &c.Status, &c.Reporter, &c.ReviewNote, &c.CreatedAt); err != nil {
			return nil, 0, err
		}
		c.Payload = map[string]any{}
		if err := json.Unmarshal([]byte(payload), &c.Payload); err != nil {
			c.Payload = map[string]any{"_raw": payload}
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ReviewCorrection 审核通过或驳回。
// 通过时在同一事务内应用变更，保证「改状态」与「改业务数据」原子完成。
func (s *Store) ReviewCorrection(ctx context.Context, id int64, approve bool, reviewer, note string) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var targetType, actionType, status, payloadRaw string
	var targetID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT target_type, target_id, action_type, status, payload
		 FROM corrections WHERE id = ?`, id,
	).Scan(&targetType, &targetID, &actionType, &status, &payloadRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if status != "pending" {
		return fmt.Errorf("%w: 该纠错已处理", ErrInvalid)
	}

	if approve {
		var payload map[string]any
		if err := json.Unmarshal([]byte(payloadRaw), &payload); err != nil {
			return fmt.Errorf("%w: payload 不是合法 JSON", ErrInvalid)
		}
		if err := applyCorrection(ctx, tx, targetType, targetID, actionType, payload); err != nil {
			return err
		}
	}

	newStatus := "rejected"
	if approve {
		newStatus = "approved"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE corrections SET status = ?, reviewer = ?, review_note = ?, reviewed_at = ?
		 WHERE id = ?`, newStatus, reviewer, note, db.Now(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func applyCorrection(ctx context.Context, tx *sql.Tx, targetType string, targetID int64,
	actionType string, payload map[string]any) error {
	now := db.Now()

	switch actionType {
	case "create":
		canteenID := payloadInt(payload, "canteen_id")
		name := payloadStr(payload, "name")
		if canteenID <= 0 || name == "" {
			return fmt.Errorf("%w: 新建窗口缺少 canteen_id 或 name", ErrInvalid)
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO stalls (canteen_id, floor, window_no, name, avg_price,
			                     rating_score, review_count, top_tags, status,
			                     status_note, status_changed_at, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, 0, 0, '[]', 'active', '', '', ?, ?)`,
			canteenID, payloadStr(payload, "floor"), payloadStr(payload, "window_no"),
			name, payloadInt(payload, "avg_price"), now, now)
		if err != nil {
			return fmt.Errorf("新建窗口失败: %w", err)
		}

	case "price_change":
		price := payloadInt(payload, "price")
		if price < 0 {
			return fmt.Errorf("%w: 价格不能为负", ErrInvalid)
		}
		var err error
		if targetType == "dish" {
			_, err = tx.ExecContext(ctx,
				`UPDATE dishes SET price = ?, updated_at = ? WHERE id = ?`, price, now, targetID)
		} else {
			_, err = tx.ExecContext(ctx,
				`UPDATE stalls SET avg_price = ?, updated_at = ? WHERE id = ?`, price, now, targetID)
		}
		if err != nil {
			return fmt.Errorf("更新价格失败: %w", err)
		}

	case "closed":
		_, err := tx.ExecContext(ctx,
			`UPDATE stalls SET status = 'closed', status_note = ?, status_changed_at = ?, updated_at = ?
			 WHERE id = ?`, payloadStr(payload, "note"), now, now, targetID)
		if err != nil {
			return fmt.Errorf("关闭窗口失败: %w", err)
		}

	case "boss_changed":
		note := payloadStr(payload, "note")
		if note == "" {
			note = "已换老板，历史评价仅供参考"
		}
		_, err := tx.ExecContext(ctx,
			`UPDATE stalls SET status_note = ?, status_changed_at = ?, updated_at = ?
			 WHERE id = ?`, note, now, now, targetID)
		if err != nil {
			return fmt.Errorf("更新换老板提示失败: %w", err)
		}

	default:
		return fmt.Errorf("%w: 未知 action_type %s", ErrInvalid, actionType)
	}
	return nil
}

func payloadStr(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func payloadInt(m map[string]any, key string) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}
