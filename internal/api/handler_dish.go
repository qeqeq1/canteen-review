package api

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"canteen/internal/auth"
	"canteen/internal/model"
	"canteen/internal/store"
)

const (
	maxDishNameRunes = 20
	maxDishPriceCent = 10000 // 100 元
	// 每人每小时最多新增的菜品数，防止刷数据
	dishCreateLimit = 10
	// 每人每小时最多提交的评价数
	reviewCreateLimit = 10
)

// handleCreateDish 由登录用户在评价过程中顺手补录菜品。
//
// 之所以允许直接创建而不走审核：红黑榜依赖菜品数据，
// 如果新增菜品也要等人工审核，页面会长期空白。
// 风险通过三点控制：
//  1. 同一窗口下菜名唯一，重复提交直接拒绝
//  2. 每人每小时最多 10 条
//  3. 后台可以把菜品置为 discontinued 下架
func (s *Server) handleCreateDish(w http.ResponseWriter, r *http.Request) {
	stallID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "窗口 ID 无效")
		return
	}
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}

	var req struct {
		Name  string `json:"name"`
		Price int    `json:"price"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	name := strings.TrimSpace(req.Name)
	switch {
	case name == "":
		writeError(w, http.StatusBadRequest, "请填写菜品名")
		return
	case utf8.RuneCountInString(name) > maxDishNameRunes:
		writeError(w, http.StatusBadRequest, "菜品名不能超过 20 字")
		return
	case req.Price < 0 || req.Price > maxDishPriceCent:
		writeError(w, http.StatusBadRequest, "价格必须在 0 到 100 元之间")
		return
	}

	if !s.allowHourly("dish:create", claims.Sub, dishCreateLimit) {
		writeError(w, http.StatusTooManyRequests, "今天加得有点多了，明天再来")
		return
	}

	// 先确认窗口存在，避免产生指向不存在窗口的菜品
	if _, err := s.store.GetStall(r.Context(), stallID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "窗口不存在")
			return
		}
		log.Printf("校验窗口失败: %v", err)
		writeError(w, http.StatusInternalServerError, "服务暂时不可用")
		return
	}

	dishID, err := s.store.CreateDish(r.Context(), &model.Dish{
		StallID: stallID,
		Name:    name,
		Price:   req.Price,
	})
	if isUniqueViolation(err) {
		writeCodedError(w, http.StatusConflict, "dish_exists", "这个窗口已经有同名菜品")
		return
	}
	if err != nil {
		log.Printf("创建菜品失败: %v", err)
		writeError(w, http.StatusInternalServerError, "添加失败，请重试")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"dish": model.Dish{
			ID:      dishID,
			StallID: stallID,
			Name:    name,
			Price:   req.Price,
			Status:  "available",
		},
	})
}

// allowHourly 是小时级计数限流，不落库。
// bucket 区分不同业务，避免互相占用额度。
func (s *Server) allowHourly(bucket, userID string, limit int) bool {
	key := bucket + ":" + userID
	count := 0
	if v, ok := s.rate.Get(key); ok {
		count, _ = v.(int)
	}
	if count >= limit {
		return false
	}
	s.rate.Set(key, count+1)
	return true
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}
