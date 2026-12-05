package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"

	"canteen/internal/store"
)

// handleAdminListClients 列出客户端。secret 只返回是否存在，不回显明文。
func (s *Server) handleAdminListClients(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListClients(r.Context())
	if err != nil {
		log.Printf("查询客户端失败: %v", err)
		writeError(w, http.StatusInternalServerError, "查询失败")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, map[string]any{
			"id":              c.ID,
			"name":            c.Name,
			"kind":            c.Kind,
			"allowed_origins": c.AllowedOrigins,
			"rate_per_min":    c.RatePerMin,
			"status":          c.Status,
			"has_secret":      c.Secret != "",
			"created_at":      c.CreatedAt,
			"last_seen_at":    c.LastSeenAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "mode": s.clientMode})
}

// handleAdminCreateClient 创建一个客户端身份。
// secret 只在响应里出现一次，之后无法再取回。
func (s *Server) handleAdminCreateClient(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID             string   `json:"id"`
		Name           string   `json:"name"`
		Kind           string   `json:"kind"`
		AllowedOrigins []string `json:"allowed_origins"`
		RatePerMin     int      `json:"rate_per_min"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" || len(req.ID) > 32 {
		writeError(w, http.StatusBadRequest, "id 必填且不超过 32 字符")
		return
	}

	secret := ""
	if req.Kind != "web" {
		var err error
		secret, err = randomSecret()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "生成密钥失败")
			return
		}
	}

	err := s.store.CreateClient(r.Context(), &store.Client{
		ID:             req.ID,
		Name:           req.Name,
		Kind:           req.Kind,
		Secret:         secret,
		AllowedOrigins: req.AllowedOrigins,
		RatePerMin:     req.RatePerMin,
	})
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("创建客户端失败: %v", err)
		writeError(w, http.StatusInternalServerError, "创建失败")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":     req.ID,
		"secret": secret,
		"notice": "secret 只显示这一次，请立即保存",
	})
}

// handleAdminClientStatus 启用或停用客户端。停用后下一次请求即被拒绝。
func (s *Server) handleAdminClientStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "客户端 ID 无效")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	err := s.store.SetClientStatus(r.Context(), id, req.Status)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "客户端不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("更新客户端状态失败: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败")
		return
	}
	// 立即失效，不等缓存过期
	s.cache.Delete("client:" + id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func randomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
