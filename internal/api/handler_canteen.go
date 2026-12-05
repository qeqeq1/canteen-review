package api

import (
	"errors"
	"log"
	"net/http"

	"canteen/internal/model"
	"canteen/internal/store"
)

// handleGetCanteen 返回食堂详情与它下面的窗口列表。
// 食堂页一次拉全，避免先查食堂再查窗口的两次往返。
func (s *Server) handleGetCanteen(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "食堂 ID 无效")
		return
	}

	canteen, err := s.store.GetCanteen(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "食堂不存在")
		return
	}
	if err != nil {
		log.Printf("查询食堂详情失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取食堂失败")
		return
	}

	// 食堂窗口数量在几十的量级，一次取满即可
	stalls, total, err := s.store.ListStalls(r.Context(), model.StallQuery{
		CanteenID: id,
		PageSize:  50,
	})
	if err != nil {
		log.Printf("查询食堂窗口失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取窗口失败")
		return
	}

	// 表里的 stall_count 只在列表接口由子查询算出，
	// 详情接口用窗口列表的真实条数填充，避免显示 0
	canteen.StallCount = total

	dist, err := s.store.RatingDistribution(r.Context(), "canteen", id)
	if err != nil {
		log.Printf("统计评分分布失败: %v", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"canteen":      canteen,
		"stalls":       stalls,
		"stall_total":  total,
		"distribution": dist,
	})
}
