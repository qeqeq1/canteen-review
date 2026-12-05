package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"canteen/internal/auth"
	"canteen/internal/model"
	"canteen/internal/store"
)

// 每人每小时最多上传的相册图片数
const photoUploadLimit = 30

// handleListPhotos 返回某主体的相册，并附带各分类数量用于页签角标。
func (s *Server) handleListPhotos(w http.ResponseWriter, r *http.Request) {
	targetType := r.URL.Query().Get("target_type")
	targetID := queryInt64(r, "target_id")
	kind := r.URL.Query().Get("kind")

	if targetType == "" || targetID <= 0 {
		writeError(w, http.StatusBadRequest, "缺少 target_type 或 target_id")
		return
	}

	ctx := r.Context()
	items, err := s.store.ListPhotos(ctx, targetType, targetID, kind)
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("查询相册失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取相册失败")
		return
	}

	counts, err := s.store.CountPhotos(ctx, targetType, targetID)
	if err != nil {
		log.Printf("统计相册失败: %v", err)
		counts = map[string]int{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"counts": counts,
	})
}

// handleCreatePhoto 登记一张已经直传到对象存储的图片。
//
// 流程：前端压缩 → presign 取直传地址 → PUT 到对象存储 → 调本接口登记。
// 应用服务器只处理 URL，不接触图片字节。
func (s *Server) handleCreatePhoto(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	if !s.allowHourly("photo:create", claims.Sub, photoUploadLimit) {
		writeCodedError(w, http.StatusTooManyRequests, "photo_limited",
			"上传太频繁了，稍后再试")
		return
	}

	var req struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
		Kind       string `json:"kind"`
		URL        string `json:"url"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !s.validImageURLs([]string{req.URL}) {
		writeError(w, http.StatusBadRequest, "图片地址无效")
		return
	}

	id, err := s.store.CreatePhoto(r.Context(), &model.Photo{
		TargetType: req.TargetType,
		TargetID:   req.TargetID,
		Kind:       req.Kind,
		URL:        req.URL,
		Width:      req.Width,
		Height:     req.Height,
		UploaderID: claims.Sub,
		Source:     "user",
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "上传对象不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("登记照片失败: %v", err)
		writeError(w, http.StatusInternalServerError, "保存失败")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// handleDeletePhoto 删除自己上传的图片。
func (s *Server) handleDeletePhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "图片 ID 无效")
		return
	}
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	err := s.store.DeletePhoto(r.Context(), id, claims.Sub, false)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		log.Printf("删除照片失败: %v", err)
		writeError(w, http.StatusInternalServerError, "删除失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleReviewImages 把某主体下所有评价图片聚合成一条时间线，
// 供「全部实拍」入口使用。数据不复制，评价隐藏后自动消失。
func (s *Server) handleReviewImages(w http.ResponseWriter, r *http.Request) {
	targetType := r.URL.Query().Get("target_type")
	targetID := queryInt64(r, "target_id")
	if targetType == "" || targetID <= 0 {
		writeError(w, http.StatusBadRequest, "缺少 target_type 或 target_id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	items, err := s.store.ListReviewImages(r.Context(), targetType, targetID, limit)
	if err != nil {
		log.Printf("查询评价图片失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminPhotoStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "图片 ID 无效")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	err := s.store.SetPhotoStatus(r.Context(), id, req.Status)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("修改图片状态失败: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
