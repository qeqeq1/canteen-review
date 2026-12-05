package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"canteen/internal/auth"
	"canteen/internal/model"
	"canteen/internal/store"
)

func (s *Server) handleListCanteens(w http.ResponseWriter, r *http.Request) {
	campus := r.URL.Query().Get("campus")
	list, err := s.store.ListCanteens(r.Context(), campus)
	if err != nil {
		log.Printf("查询食堂失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取食堂失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleListStalls(w http.ResponseWriter, r *http.Request) {
	q := model.StallQuery{
		CanteenID: queryInt64(r, "canteen_id"),
		Campus:    r.URL.Query().Get("campus"),
		Keyword:   r.URL.Query().Get("q"),
		Status:    r.URL.Query().Get("status"),
		Sort:      r.URL.Query().Get("sort"),
		Page:      queryInt(r, "page", 1),
		PageSize:  queryInt(r, "page_size", 20),
	}
	items, total, err := s.store.ListStalls(r.Context(), q)
	if err != nil {
		log.Printf("查询窗口失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取窗口失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     items,
		"total":     total,
		"page":      q.Page,
		"page_size": q.PageSize,
	})
}

// handleStallsBatch 供论坛解析 [canteen_stall:1042] 短代码。
// 结果做 30 秒内存缓存，论坛列表页并发渲染时不会打到数据库。
func (s *Server) handleStallsBatch(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("ids"))
	if raw == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []model.Stall{}})
		return
	}

	ids := parseIDList(raw, 100)
	if len(ids) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []model.Stall{}})
		return
	}
	// 规范化 key：去重并排序，同一批 id 顺序不同也命中同一缓存
	cacheKey := "batch:" + joinIDList(ids)
	if v, ok := s.cache.Get(cacheKey); ok {
		w.Header().Set("Cache-Control", "public, max-age=30")
		writeJSON(w, http.StatusOK, v)
		return
	}

	items, err := s.store.StallsBatch(r.Context(), ids)
	if err != nil {
		log.Printf("批量查询窗口失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取窗口失败")
		return
	}
	payload := map[string]any{"items": items}
	s.cache.Set(cacheKey, payload)
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, payload)
}

// handleGetStall 详情页一次返回窗口、菜品与我的评价，减少往返次数。
// 未登录时 my_review 为 null。
func (s *Server) handleGetStall(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "窗口 ID 无效")
		return
	}
	st, err := s.store.GetStall(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "窗口不存在")
		return
	}
	if err != nil {
		log.Printf("查询窗口详情失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取窗口失败")
		return
	}

	dishes, err := s.store.ListDishes(r.Context(), id)
	if err != nil {
		log.Printf("查询菜品失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取菜品失败")
		return
	}

	var mine *model.Review
	var myVotes map[int64]string
	if claims := auth.ClaimsFrom(r.Context()); claims != nil {
		mine, err = s.store.MyReview(r.Context(), model.ReviewTarget{Type: "stall", ID: id}, claims.Sub)
		if err != nil {
			log.Printf("查询我的评价失败: %v", err)
		}
		myVotes, err = s.store.MyDishVotes(r.Context(), id, claims.Sub)
		if err != nil {
			log.Printf("查询我的投票失败: %v", err)
		}
	}
	if myVotes == nil {
		myVotes = map[int64]string{}
	}

	// 各星级条数，前端画分布直方图
	dist, err := s.store.RatingDistribution(r.Context(), "stall", id)
	if err != nil {
		log.Printf("统计评分分布失败: %v", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stall":        st,
		"dishes":       dishes,
		"my_review":    mine,
		"my_votes":     myVotes,
		"distribution": dist,
	})
}

func (s *Server) handleListDishes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "窗口 ID 无效")
		return
	}
	dishes, err := s.store.ListDishes(r.Context(), id)
	if err != nil {
		log.Printf("查询菜品失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取菜品失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": dishes})
}

func (s *Server) handleRandomStall(w http.ResponseWriter, r *http.Request) {
	canteenID := queryInt64(r, "canteen_id")
	st, err := s.store.RandomStall(r.Context(), canteenID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"stall": nil})
		return
	}
	if err != nil {
		log.Printf("随机窗口失败: %v", err)
		writeError(w, http.StatusInternalServerError, "抽取失败")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"stall": st})
}

// parseIDList 解析 "101,102,103"，丢弃非法值与重复项。
func parseIDList(raw string, max int) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, max)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= max {
			break
		}
	}
	// 排序，保证同一集合的缓存 key 稳定
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func joinIDList(ids []int64) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	return b.String()
}
