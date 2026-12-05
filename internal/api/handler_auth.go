package api

import (
	"log"
	"net/http"
	"net/url"

	"canteen/internal/auth"
)

// handleLogin 发起 OAuth2 授权码流程。
// 前端整页跳转到本接口，不在前端拼授权 URL，保证 state 只在服务端生成。
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.OAuthEnabled() {
		writeError(w, http.StatusServiceUnavailable, "登录服务未配置")
		return
	}
	_, authorizeURL, err := s.oauth.BeginLogin()
	if err != nil {
		log.Printf("生成授权地址失败: %v", err)
		writeError(w, http.StatusInternalServerError, "登录服务暂时不可用")
		return
	}
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

// handleCallback 处理授权回调：换 token、取身份、签本系统 JWT。
func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.OAuthEnabled() {
		writeError(w, http.StatusServiceUnavailable, "登录服务未配置")
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		s.redirectAuthError(w, r, "授权未完成")
		return
	}
	state := q.Get("state")
	code := q.Get("code")
	if state == "" || code == "" {
		s.redirectAuthError(w, r, "回调参数缺失")
		return
	}

	verifier, err := s.oauth.ConsumeState(state)
	if err != nil {
		log.Printf("state 校验失败: %v", err)
		s.redirectAuthError(w, r, "登录状态已失效，请重试")
		return
	}

	ctx := r.Context()
	accessToken, err := s.oauth.Exchange(ctx, code, verifier)
	if err != nil {
		log.Printf("换取 access_token 失败: %v", err)
		s.redirectAuthError(w, r, "登录校验失败，请重试")
		return
	}
	info, err := s.oauth.FetchUserInfo(ctx, accessToken)
	if err != nil {
		log.Printf("读取用户信息失败: %v", err)
		s.redirectAuthError(w, r, "读取身份失败，请重试")
		return
	}
	s.issueSession(w, r, info, true)
}

// handleWebviewTicket 是 App 内嵌场景的免登入口。
//
// App 在打开 WebView 前向 Auth 服务申请一次性 ticket，
// 拼在 URL 上。前端加载后立即调用本接口，换取本系统 JWT。
func (s *Server) handleWebviewTicket(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.OAuthEnabled() {
		writeError(w, http.StatusServiceUnavailable, "登录服务未配置")
		return
	}
	var req struct {
		Ticket string `json:"ticket"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.Ticket == "" {
		writeError(w, http.StatusBadRequest, "缺少 ticket")
		return
	}

	ctx := r.Context()
	info, err := s.oauth.VerifyTicket(ctx, req.Ticket)
	if err != nil {
		log.Printf("ticket 核验失败: %v", err)
		writeCodedError(w, http.StatusUnauthorized, "ticket_invalid", "免登凭证无效或已过期")
		return
	}

	// 先核验通过再登记，避免无效 ticket 污染去重表。
	// 唯一索引冲突即代表重放。
	fresh, err := s.store.ConsumeTicket(ctx, auth.TicketDigest(req.Ticket), info.UserID)
	if err != nil {
		log.Printf("登记 ticket 失败: %v", err)
		writeError(w, http.StatusInternalServerError, "免登失败，请重试")
		return
	}
	if !fresh {
		writeCodedError(w, http.StatusConflict, "ticket_reused", "免登凭证已被使用")
		return
	}

	s.issueSession(w, r, info, false)
}

// issueSession 是两条登录路径的公共出口。
func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, info *auth.UserInfo, redirect bool) {
	nick := auth.MaskNickname(info.Nickname, info.UserID)
	if err := s.store.UpsertUser(r.Context(), info.UserID, nick); err != nil {
		// 记录失败不阻断登录，但会被记录以便排查
		log.Printf("刷新用户失败: %v", err)
	}
	token, err := s.jwt.Sign(info.UserID, nick)
	if err != nil {
		log.Printf("签发 JWT 失败: %v", err)
		writeError(w, http.StatusInternalServerError, "登录失败，请重试")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     auth.TokenCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   len(s.cfg.FrontendURL) >= 8 && s.cfg.FrontendURL[:8] == "https://",
		MaxAge:   int(s.jwt.TTL().Seconds()),
	})

	if redirect {
		// 走哈希路由，token 不进服务端日志
		target := s.cfg.FrontendURL + "/#/auth?token=" + token
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_in": int(s.jwt.TTL().Seconds()),
		"user": map[string]any{
			"nickname": nick,
		},
	})
}

func (s *Server) redirectAuthError(w http.ResponseWriter, r *http.Request, msg string) {
	target := s.cfg.FrontendURL + "/#/auth?error=" + url.QueryEscape(msg)
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeJSON(w, http.StatusOK, map[string]any{"logged_in": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logged_in": true,
		"user": map[string]any{
			"nickname": claims.Nick,
		},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.TokenCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
