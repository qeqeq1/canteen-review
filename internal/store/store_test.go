package store

import (
	"context"
	"testing"
	"time"

	"canteen/internal/db"
	"canteen/internal/model"
)

// newTestStore 每个用例用独立的临时数据库文件，避免相互影响。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/test.db"
	conn, err := db.Open(path)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := db.Migrate(conn); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
	})
	return New(conn)
}

func seed(t *testing.T, s *Store) (canteenID, stallID int64) {
	t.Helper()
	ctx := context.Background()
	cid, err := s.CreateCanteen(ctx, &model.Canteen{
		Campus: "主校区",
		Name:   "第一食堂",
		Floors: []string{"1F"},
	})
	if err != nil {
		t.Fatalf("创建食堂失败: %v", err)
	}
	sid, err := s.CreateStall(ctx, &model.Stall{
		CanteenID: cid,
		Floor:     "1F",
		WindowNo:  "A01",
		Name:      "川味小炒",
		AvgPrice:  1400,
	})
	if err != nil {
		t.Fatalf("创建窗口失败: %v", err)
	}
	return cid, sid
}

func review(t *testing.T, s *Store, userID, targetType string, targetID int64,
	rating int, tags ...string) int64 {
	t.Helper()
	id, err := s.CreateReview(context.Background(), userID, "同01", "published",
		model.ReviewTarget{Type: targetType, ID: targetID},
		model.ReviewInput{Rating: rating, Tags: tags})
	if err != nil {
		t.Fatalf("写入 %s 评价失败: %v", targetType, err)
	}
	return id
}

func TestCreateReviewUpdatesAggregates(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)

	review(t, s, "u1", "stall", stallID, 5, "分量足", "好吃")

	st, err := s.GetStall(ctx, stallID)
	if err != nil {
		t.Fatalf("读取窗口失败: %v", err)
	}
	if st.ReviewCount != 1 {
		t.Fatalf("有效评价数应为 1，实际 %d", st.ReviewCount)
	}
	// 单条 5 星受先验压制，应落在 4.0 到 5.0 之间
	if st.RatingScore <= 4.0 || st.RatingScore >= 5.0 {
		t.Fatalf("加权分应在 (4.0, 5.0) 区间，实际 %.2f", st.RatingScore)
	}
	if len(st.TopTags) != 2 {
		t.Fatalf("应聚合出 2 个标签，实际 %v", st.TopTags)
	}
}

func TestSameUserReviewFoldsOldOne(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)

	review(t, s, "u1", "stall", stallID, 5, "好吃")
	review(t, s, "u1", "stall", stallID, 1, "偏咸")

	st, err := s.GetStall(ctx, stallID)
	if err != nil {
		t.Fatalf("读取窗口失败: %v", err)
	}
	if st.ReviewCount != 1 {
		t.Fatalf("同一用户只能计入 1 条，实际 %d", st.ReviewCount)
	}

	// 时间线只给当前版本，条数与评分用的有效条数一致
	items, total, err := s.ListReviews(ctx,
		model.ReviewQuery{TargetType: "stall", TargetID: stallID}, "u1")
	if err != nil {
		t.Fatalf("查询评价失败: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("时间线应只有 1 条当前评价，实际 total=%d len=%d", total, len(items))
	}
	if items[0].Rating != 1 || !items[0].IsCurrent {
		t.Fatalf("应返回最新的 1 星评价，实际 %+v", items[0])
	}

	// 旧记录仍保留在库里，只是标记为折叠
	var folded int
	if err := s.Conn().QueryRow(
		`SELECT COUNT(*) FROM reviews WHERE is_current = 0`).Scan(&folded); err != nil {
		t.Fatalf("统计折叠记录失败: %v", err)
	}
	if folded != 1 {
		t.Fatalf("应有 1 条折叠记录，实际 %d", folded)
	}
}

func TestHiddenReviewExcludedFromAggregate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)

	id := review(t, s, "u1", "stall", stallID, 5)
	if err := s.SetReviewStatus(ctx, id, "hidden"); err != nil {
		t.Fatalf("隐藏评价失败: %v", err)
	}

	st, err := s.GetStall(ctx, stallID)
	if err != nil {
		t.Fatalf("读取窗口失败: %v", err)
	}
	if st.ReviewCount != 0 || st.RatingScore != 0 {
		t.Fatalf("隐藏后应无有效评价，实际 count=%d score=%.2f",
			st.ReviewCount, st.RatingScore)
	}
}

// 三级主体的聚合互相独立：给菜品打低分不应拉低窗口分。
func TestThreeTargetsAreIndependent(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	canteenID, stallID := seed(t, s)

	dishID, err := s.CreateDish(ctx, &model.Dish{
		StallID: stallID, Name: "水煮肉片", Price: 1500,
	})
	if err != nil {
		t.Fatalf("创建菜品失败: %v", err)
	}

	review(t, s, "u1", "canteen", canteenID, 5)
	review(t, s, "u2", "stall", stallID, 5)
	review(t, s, "u3", "dish", dishID, 1)

	c, err := s.GetCanteen(ctx, canteenID)
	if err != nil {
		t.Fatalf("读取食堂失败: %v", err)
	}
	if c.ReviewCount != 1 {
		t.Fatalf("食堂评价数应为 1，实际 %d", c.ReviewCount)
	}
	if c.RatingScore <= 4.0 {
		t.Fatalf("食堂 5 星评价后分数应高于 4.0，实际 %.2f", c.RatingScore)
	}

	st, err := s.GetStall(ctx, stallID)
	if err != nil {
		t.Fatalf("读取窗口失败: %v", err)
	}
	if st.ReviewCount != 1 {
		t.Fatalf("窗口评价数应为 1，实际 %d", st.ReviewCount)
	}

	dishes, err := s.ListDishes(ctx, stallID)
	if err != nil {
		t.Fatalf("读取菜品失败: %v", err)
	}
	if len(dishes) != 1 || dishes[0].ReviewCount != 1 {
		t.Fatalf("菜品应计入 1 条评价，实际 %+v", dishes)
	}
	// 菜品先验为 2，一条 1 星得 (1 + 2*4) / 3 = 3.0，
	// 比窗口级先验 5 得到的 3.5 更敏感
	if dishes[0].RatingScore > 3.05 {
		t.Fatalf("菜品先验应较轻，1 星后分数应约为 3.0，实际 %.2f", dishes[0].RatingScore)
	}
}

func TestDishReviewRequiresValidDish(t *testing.T) {
	s := newTestStore(t)
	_, stallID := seed(t, s)

	_, err := s.CreateReview(context.Background(), "u1", "同01", "published",
		model.ReviewTarget{Type: "dish", ID: stallID},
		model.ReviewInput{Rating: 4})
	if err == nil {
		t.Fatal("对不存在的菜品提交评价应被拒绝")
	}
}

func TestReviewOnUnknownTargetType(t *testing.T) {
	s := newTestStore(t)
	_, stallID := seed(t, s)

	_, err := s.CreateReview(context.Background(), "u1", "同01", "published",
		model.ReviewTarget{Type: "shop", ID: stallID},
		model.ReviewInput{Rating: 4})
	if err == nil {
		t.Fatal("未知主体类型应被拒绝")
	}
}

func TestVoteDishFlipsCounts(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)

	dishID, err := s.CreateDish(ctx, &model.Dish{
		StallID: stallID, Name: "水煮肉片", Price: 1500,
	})
	if err != nil {
		t.Fatalf("创建菜品失败: %v", err)
	}

	if err := s.VoteDish(ctx, dishID, "u1", "up"); err != nil {
		t.Fatalf("投推荐票失败: %v", err)
	}
	dishes, _ := s.ListDishes(ctx, stallID)
	if dishes[0].RecommendCount != 1 {
		t.Fatalf("推荐数应为 1，实际 %+v", dishes)
	}

	if err := s.VoteDish(ctx, dishID, "u1", "down"); err != nil {
		t.Fatalf("改投票失败: %v", err)
	}
	dishes, _ = s.ListDishes(ctx, stallID)
	if dishes[0].RecommendCount != 0 || dishes[0].AvoidCount != 1 {
		t.Fatalf("改票后应为 0 推荐 1 避雷，实际 %d/%d",
			dishes[0].RecommendCount, dishes[0].AvoidCount)
	}

	if err := s.VoteDish(ctx, dishID, "u1", "down"); err != nil {
		t.Fatalf("重复投票失败: %v", err)
	}
	dishes, _ = s.ListDishes(ctx, stallID)
	if dishes[0].AvoidCount != 1 {
		t.Fatalf("重复投票不应累加，实际 %d", dishes[0].AvoidCount)
	}
}

func TestDecayWeightPrefersRecent(t *testing.T) {
	now := time.Now().UTC()
	recent := decayWeight(now.AddDate(0, 0, -1), now)
	old := decayWeight(now.AddDate(0, 0, -360), now)
	if recent <= old {
		t.Fatalf("近期评价权重应更高，recent=%.3f old=%.3f", recent, old)
	}
	if recent > 1.0 || old < 0 {
		t.Fatalf("权重应在 (0,1] 区间，recent=%.3f old=%.3f", recent, old)
	}
}

func TestConsumeTicketRejectsReplay(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	ok, err := s.ConsumeTicket(ctx, "digest-1", "u1")
	if err != nil || !ok {
		t.Fatalf("首次消费应成功，ok=%v err=%v", ok, err)
	}
	ok, err = s.ConsumeTicket(ctx, "digest-1", "u1")
	if err != nil {
		t.Fatalf("重复消费报错: %v", err)
	}
	if ok {
		t.Fatal("重复消费应被拒绝")
	}
}

func TestAvgPriceUsesMedianWhenEnoughSamples(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s) // 建档人均 1400

	// 两条时不足以覆盖，保留建档值
	for _, amt := range []int{1200, 1500} {
		if _, err := s.CreateReview(ctx, "u"+itoa(amt), "同01", "published",
			model.ReviewTarget{Type: "stall", ID: stallID},
			model.ReviewInput{Rating: 4, Amount: amt}); err != nil {
			t.Fatalf("写入评价失败: %v", err)
		}
	}
	st, _ := s.GetStall(ctx, stallID)
	if st.AvgPrice != 1400 || st.AvgPriceSample != 0 {
		t.Fatalf("样本不足时应保留建档值，实际 price=%d sample=%d",
			st.AvgPrice, st.AvgPriceSample)
	}

	// 第三条加入一个离谱高价，中位数应不被拉偏
	if _, err := s.CreateReview(ctx, "u3", "同03", "published",
		model.ReviewTarget{Type: "stall", ID: stallID},
		model.ReviewInput{Rating: 4, Amount: 9000}); err != nil {
		t.Fatalf("写入评价失败: %v", err)
	}
	st, _ = s.GetStall(ctx, stallID)
	if st.AvgPrice != 1500 {
		t.Fatalf("中位数应为 1500，实际 %d", st.AvgPrice)
	}
	if st.AvgPriceSample != 3 {
		t.Fatalf("样本数应为 3，实际 %d", st.AvgPriceSample)
	}
}

func TestAmountZeroIgnoredInPrice(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)

	// 5 条评价，其中 2 条未填金额。有效样本应为 3，中位数为 2000。
	// 如果 0 被计入，中位数会变成 1000。
	for i, amt := range []int{1000, 0, 2000, 0, 3000} {
		if _, err := s.CreateReview(ctx, "u"+itoa(i), "同0"+itoa(i), "published",
			model.ReviewTarget{Type: "stall", ID: stallID},
			model.ReviewInput{Rating: 4, Amount: amt}); err != nil {
			t.Fatalf("写入评价失败: %v", err)
		}
	}
	st, _ := s.GetStall(ctx, stallID)
	if st.AvgPriceSample != 3 {
		t.Fatalf("未填金额的评价不应计入样本，实际 %d", st.AvgPriceSample)
	}
	if st.AvgPrice != 2000 {
		t.Fatalf("中位数应为 2000，实际 %d", st.AvgPrice)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
