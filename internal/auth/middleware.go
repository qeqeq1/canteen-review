package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type ctxKey int

const claimsKey ctxKey = iota

// TokenCookie 是浏览器侧使用的 cookie 名。
// App WebView 与原生客户端走 Authorization: Bearer。
const TokenCookie = "canteen_token"

// Require 是强制鉴权中间件。
// 先看 Authorization 头，再看 cookie，两者都没有则 401。
func (j *JWT) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := j.claimsFromRequest(r)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey, claims)))
	})
}

// Optional 不阻断匿名访问，仅在存在有效 token 时注入 claims。
// 用于「看列表时顺带知道自己是否已登录」这类场景。
func (j *JWT) Optional(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if claims, err := j.claimsFromRequest(r); err == nil {
			r = r.WithContext(context.WithValue(r.Context(), claimsKey, claims))
		}
		next.ServeHTTP(w, r)
	})
}

func (j *JWT) claimsFromRequest(r *http.Request) (*Claims, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		if after, ok := strings.CutPrefix(h, "Bearer "); ok {
			return j.Parse(strings.TrimSpace(after))
		}
		return nil, ErrTokenMalformed
	}
	if c, err := r.Cookie(TokenCookie); err == nil && c.Value != "" {
		return j.Parse(c.Value)
	}
	return nil, ErrTokenMalformed
}

// ClaimsFrom 从请求上下文取当前用户，未登录返回 nil。
func ClaimsFrom(ctx context.Context) *Claims {
	c, _ := ctx.Value(claimsKey).(*Claims)
	return c
}

func writeAuthError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	msg := "请先登录"
	switch err {
	case ErrTokenExpired:
		msg = "登录已过期，请重新登录"
	case ErrTokenSignature:
		msg = "登录凭证无效"
	}
	json.NewEncoder(w).Encode(map[string]any{"error": msg, "code": "unauthorized"})
}
