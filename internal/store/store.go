package store

import (
	"database/sql"
	"encoding/json"
)

// Store 封装所有 SQL。业务规则集中在这一层，
// HTTP 层只做参数校验与序列化。
type Store struct {
	conn *sql.DB
}

func New(conn *sql.DB) *Store {
	return &Store{conn: conn}
}

// Conn 暴露底层连接，供迁移与备份使用。
func (s *Store) Conn() *sql.DB { return s.conn }

// jsonStrings 把 TEXT 列的 JSON 数组解成 []string。
// 解析失败时返回空切片而不是报错，避免单条脏数据打断整个列表。
func jsonStrings(raw string) []string {
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}
