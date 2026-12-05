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
	id, _, err := s.CreateReview(context.Background(), userID, "同01", "published",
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

	// 追评链：同一作者的多条评价并成一组，只有最新一条计入评分。
	threads, people, records, err := s.ListReviews(ctx,
		model.ReviewQuery{TargetType: "stall", TargetID: stallID}, "u1")
	if err != nil {
		t.Fatalf("查询评价失败: %v", err)
	}
	if people != 1 || records != 2 || len(threads) != 1 {
		t.Fatalf("应得到 1 人 2 条 1 组，实际 people=%d records=%d threads=%d",
			people, records, len(threads))
	}
	items := threads[0].Items
	if len(items) != 2 {
		t.Fatalf("一组应含 2 条评价，实际 %d", len(items))
	}
	if items[0].Rating != 1 || !items[0].IsCurrent || items[0].UserSeq != 2 {
		t.Fatalf("首条应为最新的 1 星且为第 2 次评价，实际 %+v", items[0])
	}
	if items[1].Rating != 5 || items[1].IsCurrent || items[1].UserSeq != 1 {
		t.Fatalf("次条应为被折叠的 5 星且为第 1 次评价，实际 %+v", items[1])
	}

	// 旧记录仍在库里，只是标记为折叠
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

	_, _, err := s.CreateReview(context.Background(), "u1", "同01", "published",
		model.ReviewTarget{Type: "dish", ID: stallID},
		model.ReviewInput{Rating: 4})
	if err == nil {
		t.Fatal("对不存在的菜品提交评价应被拒绝")
	}
}

func TestReviewOnUnknownTargetType(t *testing.T) {
	s := newTestStore(t)
	_, stallID := seed(t, s)

	_, _, err := s.CreateReview(context.Background(), "u1", "同01", "published",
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
		if _, _, err := s.CreateReview(ctx, "u"+itoa(amt), "同01", "published",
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
	if _, _, err := s.CreateReview(ctx, "u3", "同03", "published",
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
		if _, _, err := s.CreateReview(ctx, "u"+itoa(i), "同0"+itoa(i), "published",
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

func TestPendingReviewDoesNotFoldPublished(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)
	target := model.ReviewTarget{Type: "stall", ID: stallID}

	first, _, err := s.CreateReview(ctx, "u1", "同01", "published", target,
		model.ReviewInput{Rating: 4, Content: "正常评价"})
	if err != nil {
		t.Fatalf("写入评价失败: %v", err)
	}

	// 命中联系方式或超出频率时写入的是待审核记录
	pending, _, err := s.CreateReview(ctx, "u1", "同01", "pending_review", target,
		model.ReviewInput{Rating: 1, Content: "待核实内容"})
	if err != nil {
		t.Fatalf("写入待审核评价失败: %v", err)
	}

	st, err := s.GetStall(ctx, stallID)
	if err != nil {
		t.Fatalf("读取窗口失败: %v", err)
	}
	if st.ReviewCount != 1 {
		t.Fatalf("待审核评价不应计入条数，实际 %d", st.ReviewCount)
	}

	mine, err := s.MyReview(ctx, target, "u1")
	if err != nil {
		t.Fatalf("读取我的评价失败: %v", err)
	}
	if mine == nil || mine.ID != first {
		t.Fatalf("已发布评价不应被待审核记录顶掉，实际 %+v", mine)
	}

	// 审核通过后才接替成为当前评价
	if err := s.SetReviewStatus(ctx, pending, "published"); err != nil {
		t.Fatalf("审核通过失败: %v", err)
	}
	mine, err = s.MyReview(ctx, target, "u1")
	if err != nil {
		t.Fatalf("读取我的评价失败: %v", err)
	}
	if mine == nil || mine.ID != pending {
		t.Fatalf("审核通过后应由新评价接替，实际 %+v", mine)
	}
	st, _ = s.GetStall(ctx, stallID)
	if st.ReviewCount != 1 {
		t.Fatalf("同一用户仍只计 1 条，实际 %d", st.ReviewCount)
	}
}

func TestHidingCurrentPromotesPrevious(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)
	target := model.ReviewTarget{Type: "stall", ID: stallID}

	old, _, err := s.CreateReview(ctx, "u1", "同01", "published", target,
		model.ReviewInput{Rating: 5, Content: "第一次"})
	if err != nil {
		t.Fatalf("写入评价失败: %v", err)
	}
	current, _, err := s.CreateReview(ctx, "u1", "同01", "published", target,
		model.ReviewInput{Rating: 2, Content: "第二次"})
	if err != nil {
		t.Fatalf("写入评价失败: %v", err)
	}

	// 隐藏当前评价后，上一条已发布评价应自动接替，而不是让用户从统计里消失
	if err := s.SetReviewStatus(ctx, current, "hidden"); err != nil {
		t.Fatalf("隐藏失败: %v", err)
	}
	mine, err := s.MyReview(ctx, target, "u1")
	if err != nil {
		t.Fatalf("读取我的评价失败: %v", err)
	}
	if mine == nil || mine.ID != old {
		t.Fatalf("应由上一条评价接替，实际 %+v", mine)
	}
}

func TestReviewQuotaCountsBothWindows(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)
	target := model.ReviewTarget{Type: "stall", ID: stallID}

	for i := 0; i < 3; i++ {
		if _, _, err := s.CreateReview(ctx, "u1", "同01", "published", target,
			model.ReviewInput{Rating: 4}); err != nil {
			t.Fatalf("写入评价失败: %v", err)
		}
	}
	day, week, err := s.ReviewQuota(ctx, "u1", target)
	if err != nil {
		t.Fatalf("统计频率失败: %v", err)
	}
	if day != 3 || week != 3 {
		t.Fatalf("应为 3/3，实际 %d/%d", day, week)
	}

	// 另一个主体不共享额度
	other, _, err := s.CreateReview(ctx, "u1", "同01", "published",
		model.ReviewTarget{Type: "canteen", ID: 1}, model.ReviewInput{Rating: 4})
	if err != nil {
		t.Fatalf("写入食堂评价失败: %v", err)
	}
	_ = other
	day, _, err = s.ReviewQuota(ctx, "u1", model.ReviewTarget{Type: "canteen", ID: 1})
	if err != nil {
		t.Fatalf("统计频率失败: %v", err)
	}
	if day != 1 {
		t.Fatalf("食堂级额度应独立计数，实际 %d", day)
	}
}

func TestReviewLikeToggle(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)
	id := review(t, s, "u1", "stall", stallID, 5, "好吃")

	count, err := s.LikeReview(ctx, id, "u2")
	if err != nil {
		t.Fatalf("点赞失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("点赞数应为 1，实际 %d", count)
	}

	// 重复点赞不叠加
	count, err = s.LikeReview(ctx, id, "u2")
	if err != nil {
		t.Fatalf("重复点赞失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("重复点赞不应叠加，实际 %d", count)
	}

	// 不能给自己点赞
	if _, err = s.LikeReview(ctx, id, "u1"); err == nil {
		t.Fatal("给自己点赞应被拒绝")
	}

	count, err = s.UnlikeReview(ctx, id, "u2")
	if err != nil {
		t.Fatalf("取消点赞失败: %v", err)
	}
	if count != 0 {
		t.Fatalf("取消后应为 0，实际 %d", count)
	}
}

func TestLikedByMeInList(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, stallID := seed(t, s)
	id := review(t, s, "u1", "stall", stallID, 5, "好吃")
	if _, err := s.LikeReview(ctx, id, "u2"); err != nil {
		t.Fatalf("点赞失败: %v", err)
	}

	threads, _, _, err := s.ListReviews(ctx,
		model.ReviewQuery{TargetType: "stall", TargetID: stallID}, "u2")
	if err != nil {
		t.Fatalf("查询评价失败: %v", err)
	}
	if len(threads) != 1 || len(threads[0].Items) != 1 {
		t.Fatalf("应得到 1 组 1 条，实际 %+v", threads)
	}
	it := threads[0].Items[0]
	if !it.LikedByMe || it.LikeCount != 1 {
		t.Fatalf("应标记为已点赞且计数为 1，实际 %+v", it)
	}

	// 换个视角看，不应带自己点过的痕迹
	threads, _, _, err = s.ListReviews(ctx,
		model.ReviewQuery{TargetType: "stall", TargetID: stallID}, "u3")
	if err != nil {
		t.Fatalf("查询评价失败: %v", err)
	}
	if threads[0].Items[0].LikedByMe {
		t.Fatal("他人视角不应显示已点赞")
	}
}
