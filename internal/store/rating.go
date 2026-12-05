package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"canteen/internal/db"
)

// 三级评价主体的先验票数。
//
// 采用贝叶斯平均（IMDb weighted rating），避免「一条五星即 5.0」：
//
//	score = (Σ w_i·r_i + m·C) / (Σ w_i + m)
//
//	w_i = 0.5 ^ (ageDays / 180)   时间衰减，半衰期 180 天
//	m   = 按主体分级的先验票数
//	C   = 同层级其他主体的平均分（无数据时取 4.0）
//
// m 按层级递减的原因：样本越稀疏，先验越轻。
// 食堂有大量评价，用 8 压制早期噪声；窗口是常规样本量，用 5；
// 单个菜品天然只有几条评价，用 2，否则新菜会永远显示接近全局均值，
// 用户看到的全是「4.0 分」而无法区分好坏。
var priorByTarget = map[string]float64{
	"canteen": 8,
	"stall":   5,
	"dish":    2,
}

const (
	halflifeDays = 180.0
	fallbackMean = 4.0

	// 人均价格至少要有这么多条带金额的评价才覆盖人工设定值。
	// 样本过少时中位数波动大，不如保留建档时填的价格。
	minPriceSamples = 3
)

// targetTable 把主体类型映射到承载聚合字段的表。
var targetTable = map[string]string{
	"canteen": "canteens",
	"stall":   "stalls",
	"dish":    "dishes",
}

func decayWeight(t time.Time, now time.Time) float64 {
	age := now.Sub(t).Hours() / 24
	if math.IsNaN(age) || age < 0 {
		age = 0
	}
	return math.Pow(0.5, age/halflifeDays)
}

// recalcTarget 重算指定主体的评分、评价数、高频标签与人均价格。
//
// 必须在事务内调用。数据库连接池上限为 1，事务持有一条连接，
// 因此每次 Query 结束后必须先关闭 Rows 才能发起下一条查询，
// 否则会等待自己释放连接而永久阻塞。
func recalcTarget(tx *sql.Tx, targetType string, targetID int64) error {
	table, ok := targetTable[targetType]
	if !ok {
		return fmt.Errorf("%w: 未知评价主体 %s", ErrInvalid, targetType)
	}

	type row struct {
		rating int
		amount int
		ts     string
	}

	rows, err := tx.Query(
		`SELECT rating, amount, created_at FROM reviews
		 WHERE target_type = ? AND target_id = ?
		   AND status = 'published' AND is_current = 1`,
		targetType, targetID,
	)
	if err != nil {
		return fmt.Errorf("查询评价失败: %w", err)
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.rating, &r.amount, &r.ts); err != nil {
			rows.Close()
			return fmt.Errorf("扫描评价失败: %w", err)
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	now := time.Now().UTC()
	var sumW, sumWR float64
	amounts := make([]int, 0, len(list))
	for _, r := range list {
		w := decayWeight(db.ParseTime(r.ts), now)
		sumW += w
		sumWR += w * float64(r.rating)
		if r.amount > 0 {
			amounts = append(amounts, r.amount)
		}
	}

	// 先验均值只取同层级、排除自身的评价
	var mean sql.NullFloat64
	if err := tx.QueryRow(
		`SELECT AVG(rating) FROM reviews
		 WHERE target_type = ? AND status = 'published' AND is_current = 1
		   AND target_id <> ?`,
		targetType, targetID,
	).Scan(&mean); err != nil {
		return fmt.Errorf("查询层级均分失败: %w", err)
	}
	c := fallbackMean
	if mean.Valid && mean.Float64 > 0 {
		c = mean.Float64
	}

	score := 0.0
	if len(list) > 0 {
		prior := priorByTarget[targetType]
		score = (sumWR + prior*c) / (sumW + prior)
	}
	score = math.Round(score*100) / 100

	tags, err := topTagsFor(tx, targetType, targetID)
	if err != nil {
		return err
	}
	tagsJSON, err := marshalStrings(tags)
	if err != nil {
		return err
	}

	var update string
	var args []any

	switch targetType {
	case "canteen":
		// canteens 没有 updated_at 列
		update = `UPDATE canteens SET rating_score = ?, review_count = ?, top_tags = ? WHERE id = ?`
		args = []any{score, len(list), tagsJSON, targetID}

	case "stall":
		price, sample, err := resolveAvgPrice(tx, targetID, amounts)
		if err != nil {
			return err
		}
		update = `UPDATE stalls SET rating_score = ?, review_count = ?, top_tags = ?,
		          avg_price = ?, avg_price_sample = ?, updated_at = ? WHERE id = ?`
		args = []any{score, len(list), tagsJSON, price, sample, db.Now(), targetID}

	default: // dish
		update = `UPDATE dishes SET rating_score = ?, review_count = ?, top_tags = ?, updated_at = ? WHERE id = ?`
		args = []any{score, len(list), tagsJSON, db.Now(), targetID}
	}

	if _, err := tx.Exec(update, args...); err != nil {
		return fmt.Errorf("更新 %s 聚合失败: %w", table, err)
	}
	return nil
}

// resolveAvgPrice 用用户上报金额的中位数更新人均。
//
// 用中位数而不是平均值，是因为单人点一份贵菜就能把平均值拉高，
// 而中位数对极端值不敏感。样本不足 minPriceSamples 时保留建档值，
// 避免两三个人就把价格带偏。
func resolveAvgPrice(tx *sql.Tx, stallID int64, amounts []int) (int, int, error) {
	var current, currentSample int
	if err := tx.QueryRow(
		`SELECT avg_price, avg_price_sample FROM stalls WHERE id = ?`, stallID,
	).Scan(&current, &currentSample); err != nil {
		return 0, 0, fmt.Errorf("读取人均失败: %w", err)
	}

	if len(amounts) < minPriceSamples {
		// 样本回落到阈值以下时，退回人工设定值
		return current, currentSample, nil
	}
	return medianInt(amounts), len(amounts), nil
}

func medianInt(values []int) int {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]int, len(values))
	copy(sorted, values)
	sort.Ints(sorted)

	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	// 偶数个取中间两个的平均，结果仍是分，向下取整
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// topTagsFor 取主体出现次数最多的 3 个标签。
// 同频时按标签字典序，保证结果稳定可复现。
func topTagsFor(tx *sql.Tx, targetType string, targetID int64) ([]string, error) {
	rows, err := tx.Query(
		`SELECT j.value AS tag, COUNT(*) AS n
		 FROM reviews r, json_each(r.tags) j
		 WHERE r.target_type = ? AND r.target_id = ?
		   AND r.status = 'published' AND r.is_current = 1
		 GROUP BY j.value
		 ORDER BY n DESC, j.value ASC
		 LIMIT 3`,
		targetType, targetID,
	)
	if err != nil {
		return nil, fmt.Errorf("聚合标签失败: %w", err)
	}
	defer rows.Close()

	tags := make([]string, 0, 3)
	for rows.Next() {
		var tag string
		var n int
		if err := rows.Scan(&tag, &n); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

// targetExists 校验主体存在，并返回它在层级中的位置。
//
// 返回值 canteenID 必填，stallID 与 dishID 按层级可能为 nil。
func targetExists(tx *sql.Tx, targetType string, targetID int64) (int64, *int64, *int64, error) {
	switch targetType {
	case "canteen":
		var canteenID int64
		err := tx.QueryRow(`SELECT id FROM canteens WHERE id = ?`, targetID).Scan(&canteenID)
		if err != nil {
			return 0, nil, nil, err
		}
		return canteenID, nil, nil, nil

	case "stall":
		var canteenID int64
		err := tx.QueryRow(`SELECT canteen_id FROM stalls WHERE id = ?`, targetID).Scan(&canteenID)
		if err != nil {
			return 0, nil, nil, err
		}
		stallID := targetID
		return canteenID, &stallID, nil, nil

	case "dish":
		var canteenID, stallID int64
		err := tx.QueryRow(
			`SELECT s.canteen_id, d.stall_id
			 FROM dishes d JOIN stalls s ON s.id = d.stall_id
			 WHERE d.id = ?`, targetID,
		).Scan(&canteenID, &stallID)
		if err != nil {
			return 0, nil, nil, err
		}
		dishID := targetID
		return canteenID, &stallID, &dishID, nil
	}
	return 0, nil, nil, fmt.Errorf("%w: 未知评价主体 %s", ErrInvalid, targetType)
}

func marshalStrings(v []string) (string, error) {
	if len(v) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
