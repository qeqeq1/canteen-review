package api

import (
	"errors"
	"log"
	"net/http"

	"canteen/internal/auth"
	"canteen/internal/model"
	"canteen/internal/store"
)

func (s *Server) handleCreateCorrection(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var in model.CorrectionInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id, err := s.store.CreateCorrection(r.Context(), claims.Sub, in)
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("提交纠错失败: %v", err)
		writeError(w, http.StatusInternalServerError, "提交失败，请重试")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":      id,
		"message": "已提交，审核通过后生效",
	})
}

func (s *Server) handleMyCorrections(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	items, total, err := s.store.ListMyCorrections(r.Context(), claims.Sub,
		queryInt(r, "page", 1), queryInt(r, "page_size", 20))
	if err != nil {
		log.Printf("查询我的纠错失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}
