package api

import (
	"log"
	"net"
	"net/http"

	"canteen/internal/auth"
)

// handleDevLogin 是本地开发专用的登录旁路。
//
// 生效条件：APP_ENV=dev 且 DEV_LOGIN_SECRET 非空，并且请求头
// X-Dev-Secret 与配置一致。生产环境不设置这两个变量则本接口
// 直接返回 404，不可用。
func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.DevLoginEnabled() {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	// 只接受来自本机的请求：即使误在生产开启，也无法从外部调用
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	if r.Header.Get("X-Dev-Secret") != s.cfg.DevLoginSecret {
		writeError(w, http.StatusUnauthorized, "开发密钥无效")
		return
	}
	var req struct {
		UserID   string `json:"user_id"`
		Nickname string `json:"nickname"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.UserID == "" {
		writeError(w, http.StatusBadRequest, "缺少 user_id")
		return
	}
	nick := auth.MaskNickname(req.Nickname, req.UserID)
	if err := s.store.UpsertUser(r.Context(), req.UserID, nick); err != nil {
		log.Printf("开发登录写入用户失败: %v", err)
	}
	s.issueSession(w, r, &auth.UserInfo{UserID: req.UserID, Nickname: req.Nickname}, false)
}
