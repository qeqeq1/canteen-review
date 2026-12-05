package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigrateLegacyReviews 验证旧结构（只有 stall_id）能被迁移为三级主体，
// 且历史评价不丢。
func TestMigrateLegacyReviews(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	conn, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer conn.Close()

	legacy := []string{
		`CREATE TABLE canteens (
			id INTEGER PRIMARY KEY AUTOINCREMENT, campus TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL, floors TEXT NOT NULL DEFAULT '[]',
			sort_order INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'active',
			created_at TEXT NOT NULL)`,
		`CREATE TABLE stalls (
			id INTEGER PRIMARY KEY AUTOINCREMENT, canteen_id INTEGER NOT NULL,
			floor TEXT NOT NULL DEFAULT '', window_no TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL, avg_price INTEGER NOT NULL DEFAULT 0,
			rating_score REAL NOT NULL DEFAULT 0, review_count INTEGER NOT NULL DEFAULT 0,
			top_tags TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL DEFAULT 'active',
			status_note TEXT NOT NULL DEFAULT '', status_changed_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE reviews (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			stall_id INTEGER NOT NULL, dish_id INTEGER NULL,
			user_id TEXT NOT NULL, user_nickname TEXT NOT NULL DEFAULT '',
			rating INTEGER NOT NULL, tags TEXT NOT NULL DEFAULT '[]',
			content TEXT NOT NULL DEFAULT '', images TEXT NOT NULL DEFAULT '[]',
			sync_forum_post_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'published', is_current INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL)`,
		`CREATE INDEX idx_reviews_stall ON reviews (stall_id, status, created_at DESC)`,
		`INSERT INTO canteens (id, campus, name, floors, created_at)
		 VALUES (1, '主校区', '第一食堂', '["1F"]', '2026-01-01T00:00:00Z')`,
		`INSERT INTO stalls (id, canteen_id, floor, window_no, name, avg_price, created_at, updated_at)
		 VALUES (7, 1, '1F', 'A01', '川味小炒', 1400, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO reviews (id, stall_id, dish_id, user_id, user_nickname, rating, tags, status, is_current, created_at)
		 VALUES (100, 7, NULL, 'u1', '同01', 5, '["分量足"]', 'published', 1, '2026-01-02T00:00:00Z')`,
		// 指向已删除窗口的记录应在迁移时跳过
		`INSERT INTO reviews (id, stall_id, dish_id, user_id, user_nickname, rating, tags, status, is_current, created_at)
		 VALUES (101, 999, NULL, 'u2', '同02', 1, '[]', 'published', 1, '2026-01-03T00:00:00Z')`,
	}
	for _, stmt := range legacy {
		if _, err := conn.Exec(stmt); err != nil {
			t.Fatalf("构造旧结构失败: %v\nSQL: %s", err, stmt)
		}
	}

	if err := Migrate(conn); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}

	var targetType string
	var targetID, stallID, canteenID int64
	err = conn.QueryRow(
		`SELECT target_type, target_id, stall_id, canteen_id FROM reviews WHERE id = 100`,
	).Scan(&targetType, &targetID, &stallID, &canteenID)
	if err != nil {
		t.Fatalf("读取迁移结果失败: %v", err)
	}
	if targetType != "stall" || targetID != 7 || stallID != 7 || canteenID != 1 {
		t.Fatalf("迁移结果不正确: type=%s target=%d stall=%d canteen=%d",
			targetType, targetID, stallID, canteenID)
	}

	var survivors int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM reviews`).Scan(&survivors); err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if survivors != 1 {
		t.Fatalf("应保留 1 条有效评价，实际 %d", survivors)
	}

	// 新列应已补齐
	for _, col := range []string{"canteens.rating_score", "canteens.top_tags", "dishes.rating_score"} {
		var n int
		if err := conn.QueryRow(
			`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`,
			splitTable(col), splitColumn(col),
		).Scan(&n); err != nil {
			t.Fatalf("检查列 %s 失败: %v", col, err)
		}
		if n == 0 {
			t.Fatalf("列 %s 未创建", col)
		}
	}
}

func splitTable(s string) string  { return s[:indexByte(s, '.')] }
func splitColumn(s string) string { return s[indexByte(s, '.')+1:] }

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
