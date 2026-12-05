package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"canteen/internal/db"
)

// Client 是一个允许访问 API 的客户端身份。
type Client struct {
	ID             string
	Name           string
	Kind           string
	Secret         string
	AllowedOrigins []string
	RatePerMin     int
	Status         string
	CreatedAt      string
	LastSeenAt     string
}

// ClientCount 用于判断是否需要开启强校验。
func (s *Store) ClientCount(ctx context.Context) (int, error) {
	var n int
	err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM clients`).Scan(&n)
	return n, err
}

// GetClient 按 id 读取客户端。不存在返回 ErrNotFound。
func (s *Store) GetClient(ctx context.Context, id string) (*Client, error) {
	var c Client
	var origins string
	err := s.conn.QueryRowContext(ctx,
		`SELECT id, name, kind, secret, allowed_origins, rate_per_min,
		        status, created_at, last_seen_at
		 FROM clients WHERE id = ?`, id,
	).Scan(&c.ID, &c.Name, &c.Kind, &c.Secret, &origins,
		&c.RatePerMin, &c.Status, &c.CreatedAt, &c.LastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询客户端失败: %w", err)
	}
	if err := json.Unmarshal([]byte(origins), &c.AllowedOrigins); err != nil {
		c.AllowedOrigins = []string{}
	}
	return &c, nil
}

// ListClients 返回全部客户端。secret 不返回给调用方展示，
// 由调用方自行决定是否脱敏。
func (s *Store) ListClients(ctx context.Context) ([]Client, error) {
	rows, err := s.conn.QueryContext(ctx,
		`SELECT id, name, kind, secret, allowed_origins, rate_per_min,
		        status, created_at, last_seen_at
		 FROM clients ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("查询客户端列表失败: %w", err)
	}
	defer rows.Close()

	out := []Client{}
	for rows.Next() {
		var c Client
		var origins string
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Secret, &origins,
			&c.RatePerMin, &c.Status, &c.CreatedAt, &c.LastSeenAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(origins), &c.AllowedOrigins); err != nil {
			c.AllowedOrigins = []string{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateClient 写入客户端。id 已存在时返回 ErrInvalid。
func (s *Store) CreateClient(ctx context.Context, c *Client) error {
	origins, err := json.Marshal(nonNilStrings(c.AllowedOrigins))
	if err != nil {
		return err
	}
	switch c.Kind {
	case "web", "app", "forum":
	default:
		return fmt.Errorf("%w: kind 只能是 web、app 或 forum", ErrInvalid)
	}
	if c.Kind != "web" && len(c.Secret) < 32 {
		return fmt.Errorf("%w: app 与 forum 客户端的 secret 不得短于 32 字节", ErrInvalid)
	}
	if c.RatePerMin <= 0 {
		c.RatePerMin = 120
	}
	if c.Status == "" {
		c.Status = "active"
	}

	_, err = s.conn.ExecContext(ctx,
		`INSERT INTO clients (id, name, kind, secret, allowed_origins,
		                      rate_per_min, status, created_at, last_seen_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '')`,
		c.ID, c.Name, c.Kind, c.Secret, string(origins),
		c.RatePerMin, c.Status, db.Now())
	if isUniqueErr(err) {
		return fmt.Errorf("%w: 客户端 %s 已存在", ErrInvalid, c.ID)
	}
	if err != nil {
		return fmt.Errorf("创建客户端失败: %w", err)
	}
	return nil
}

// SetClientStatus 启用或停用客户端。停用立即生效。
func (s *Store) SetClientStatus(ctx context.Context, id, status string) error {
	if status != "active" && status != "disabled" {
		return fmt.Errorf("%w: status 只能是 active 或 disabled", ErrInvalid)
	}
	res, err := s.conn.ExecContext(ctx,
		`UPDATE clients SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return fmt.Errorf("更新客户端状态失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RotateClientSecret 更换密钥。旧的签名立即失效。
func (s *Store) RotateClientSecret(ctx context.Context, id, secret string) error {
	if len(secret) < 32 {
		return fmt.Errorf("%w: secret 不得短于 32 字节", ErrInvalid)
	}
	res, err := s.conn.ExecContext(ctx,
		`UPDATE clients SET secret = ? WHERE id = ?`, secret, id)
	if err != nil {
		return fmt.Errorf("更换密钥失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchClient 记录最近访问时间。调用方应按分钟节流，避免每次请求都写库。
func (s *Store) TouchClient(ctx context.Context, id string) {
	_, _ = s.conn.ExecContext(ctx,
		`UPDATE clients SET last_seen_at = ? WHERE id = ?`, db.Now(), id)
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}
