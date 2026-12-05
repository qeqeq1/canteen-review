package db

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// Open 打开 SQLite 并完成启动配置。
//
// 并发策略：SetMaxOpenConns(1) 让整个进程只持有一条物理连接。
// journal_mode=WAL 持久化在数据库文件里，而 synchronous、
// foreign_keys、busy_timeout 都是连接级设置，只有连接唯一时
// 才能保证每条语句都落在设置了这些 PRAGMA 的连接上。
// 代价是读操作会与写操作串行，但本场景数据量在万级以内，
// 单连接换来的确定性远高于并发收益。
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	// DSN 里的 _pragma 会在每次建立连接时执行，与下面的 Exec 形成双保险。
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(ON)")
	dsn := "file:" + path + "?" + q.Encode()

	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	conn.SetConnMaxLifetime(0)
	conn.SetConnMaxIdleTime(0)

	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	for _, p := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA temp_store=MEMORY;",
		"PRAGMA cache_size=-16000;",
	} {
		if _, err := conn.Exec(p); err != nil {
			conn.Close()
			return nil, fmt.Errorf("执行 %s 失败: %w", p, err)
		}
	}

	var mode string
	if err := conn.QueryRow("PRAGMA journal_mode;").Scan(&mode); err != nil {
		conn.Close()
		return nil, fmt.Errorf("读取 journal_mode 失败: %w", err)
	}
	if mode != "wal" && mode != "memory" {
		conn.Close()
		return nil, fmt.Errorf("journal_mode 未生效，当前为 %q", mode)
	}

	var fk int
	if err := conn.QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil {
		conn.Close()
		return nil, fmt.Errorf("读取 foreign_keys 失败: %w", err)
	}
	if fk != 1 {
		conn.Close()
		return nil, errors.New("foreign_keys 未生效")
	}

	return conn, nil
}

// Migrate 建表。schema.sql 全部使用 IF NOT EXISTS，可重复执行。
//
// 早期版本的 reviews 表只有 stall_id 一个主体，本函数会在检测到旧结构时
// 把数据读入内存、删除旧表、按新结构重建后写回。评价数据是核心资产，
// 不做丢弃式重建。
func Migrate(conn *sql.DB) error {
	legacy, err := detachLegacyReviews(conn)
	if err != nil {
		return err
	}
	if _, err := conn.Exec(schemaSQL); err != nil {
		return fmt.Errorf("执行 schema.sql 失败: %w", err)
	}
	// 已存在的表不会被 CREATE TABLE IF NOT EXISTS 改动，缺的列单独补
	if err := ensureColumns(conn); err != nil {
		return err
	}
	if len(legacy) > 0 {
		if err := restoreLegacyReviews(conn, legacy); err != nil {
			return err
		}
	}
	if err := backfillUserSeq(conn); err != nil {
		return err
	}
	return nil
}

// backfillUserSeq 为旧数据补算「第几次评价」。
//
// 新增 user_seq 列时默认值为 1，历史记录全部落在 1 上。
// 只要还存在「同一用户同一主体有多条、且序号都是 1」的分组，就说明没补过。
// 已补过的库不会再进入 UPDATE，避免每次启动全表重写。
func backfillUserSeq(conn *sql.DB) error {
	var pending int
	if err := conn.QueryRow(
		`SELECT COUNT(*) FROM (
		     SELECT 1 FROM reviews
		     GROUP BY user_id, target_type, target_id
		     HAVING COUNT(*) > 1 AND MAX(user_seq) = 1)`).Scan(&pending); err != nil {
		return fmt.Errorf("检查评价序号失败: %w", err)
	}
	if pending == 0 {
		return nil
	}
	if _, err := conn.Exec(
		`UPDATE reviews SET user_seq = (
		     SELECT COUNT(*) FROM reviews AS p
		     WHERE p.user_id = reviews.user_id
		       AND p.target_type = reviews.target_type
		       AND p.target_id = reviews.target_id
		       AND (p.created_at < reviews.created_at
		            OR (p.created_at = reviews.created_at AND p.id <= reviews.id))
		 )`); err != nil {
		return fmt.Errorf("补算评价序号失败: %w", err)
	}
	return nil
}

// columnsOf 返回表的列名集合。表名为内部常量，不存在注入风险。
func columnsOf(conn *sql.DB, table string) (map[string]bool, error) {
	rows, err := conn.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, fmt.Errorf("读取 %s 结构失败: %w", table, err)
	}
	defer rows.Close()

	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func tableExists(conn *sql.DB, name string) (bool, error) {
	var n int
	err := conn.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ensureColumns 为已存在的旧表补充新增列。
func ensureColumns(conn *sql.DB) error {
	needed := []struct {
		table  string
		column string
		ddl    string
	}{
		{"canteens", "rating_score", "rating_score REAL NOT NULL DEFAULT 0"},
		{"canteens", "review_count", "review_count INTEGER NOT NULL DEFAULT 0"},
		{"canteens", "top_tags", "top_tags TEXT NOT NULL DEFAULT '[]'"},
		{"dishes", "rating_score", "rating_score REAL NOT NULL DEFAULT 0"},
		{"dishes", "review_count", "review_count INTEGER NOT NULL DEFAULT 0"},
		{"dishes", "top_tags", "top_tags TEXT NOT NULL DEFAULT '[]'"},
		{"reviews", "amount", "amount INTEGER NOT NULL DEFAULT 0"},
		{"stalls", "avg_price_sample", "avg_price_sample INTEGER NOT NULL DEFAULT 0"},
		{"reviews", "user_seq", "user_seq INTEGER NOT NULL DEFAULT 1"},
		{"reviews", "like_count", "like_count INTEGER NOT NULL DEFAULT 0"},
	}
	for _, item := range needed {
		cols, err := columnsOf(conn, item.table)
		if err != nil {
			return err
		}
		if cols[item.column] {
			continue
		}
		if _, err := conn.Exec("ALTER TABLE " + item.table + " ADD COLUMN " + item.ddl); err != nil {
			return fmt.Errorf("为 %s 增加 %s 失败: %w", item.table, item.column, err)
		}
	}
	return nil
}

type legacyReview struct {
	ID        int64
	StallID   int64
	DishID    sql.NullInt64
	UserID    string
	Nickname  string
	Rating    int
	Tags      string
	Content   string
	Images    string
	SyncID    string
	Status    string
	IsCurrent int
	CreatedAt string
}

// detachLegacyReviews 在检测到旧结构时读出全部评价并删除旧表。
// 返回的数据在 schema 执行后由 restoreLegacyReviews 写回。
func detachLegacyReviews(conn *sql.DB) ([]legacyReview, error) {
	exists, err := tableExists(conn, "reviews")
	if err != nil || !exists {
		return nil, err
	}
	cols, err := columnsOf(conn, "reviews")
	if err != nil {
		return nil, err
	}
	if cols["target_type"] {
		return nil, nil
	}

	rows, err := conn.Query(
		`SELECT id, stall_id, dish_id, user_id, user_nickname, rating,
		        tags, content, images, sync_forum_post_id, status, is_current, created_at
		 FROM reviews`)
	if err != nil {
		return nil, fmt.Errorf("读取旧评价失败: %w", err)
	}
	var out []legacyReview
	for rows.Next() {
		var r legacyReview
		if err := rows.Scan(&r.ID, &r.StallID, &r.DishID, &r.UserID, &r.Nickname, &r.Rating,
			&r.Tags, &r.Content, &r.Images, &r.SyncID, &r.Status, &r.IsCurrent, &r.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// 旧表上的索引名与新表冲突，必须整表删除
	if _, err := conn.Exec(`DROP TABLE reviews`); err != nil {
		return nil, fmt.Errorf("删除旧评价表失败: %w", err)
	}
	return out, nil
}

// restoreLegacyReviews 把旧数据按「全部为窗口级评价」写回新表。
// 所属窗口已不存在的记录直接跳过，避免违反外键。
func restoreLegacyReviews(conn *sql.DB, list []legacyReview) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	skipped := 0
	for _, r := range list {
		var canteenID int64
		err := tx.QueryRow(`SELECT canteen_id FROM stalls WHERE id = ?`, r.StallID).Scan(&canteenID)
		if errors.Is(err, sql.ErrNoRows) {
			skipped++
			continue
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(
			`INSERT INTO reviews (id, target_type, target_id, canteen_id, stall_id, dish_id,
			                      user_id, user_nickname, rating, tags, content, images,
			                      sync_forum_post_id, status, is_current, created_at)
			 VALUES (?, 'stall', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.StallID, canteenID, r.StallID, nullableDish(r.DishID),
			r.UserID, r.Nickname, r.Rating, r.Tags, r.Content, r.Images,
			r.SyncID, r.Status, r.IsCurrent, r.CreatedAt)
		if err != nil {
			return fmt.Errorf("迁移评价 %d 失败: %w", r.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if skipped > 0 {
		fmt.Printf("[migrate] reviews moved: %d ok, %d skipped", len(list)-skipped, skipped)
	}
	return nil
}

func nullableDish(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// Now 返回统一的时间字符串格式（UTC，秒级）。
// 所有写入都经过它，避免 SQLite strftime 与 Go 格式混用。
func Now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

// ParseTime 解析库内时间字符串，失败返回零值。
func ParseTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02T15:04:05Z",
		time.RFC3339Nano,
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
