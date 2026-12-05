package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"canteen/internal/store"
)

type clientCtxKey struct{}

// ClientFrom 取当前请求的客户端身份。未启用校验时返回 nil。
func ClientFrom(ctx context.Context) *store.Client {
	c, _ := ctx.Value(clientCtxKey{}).(*store.Client)
	return c
}

const (
	maxSkewSeconds = 300
	maxSignBody    = 2 << 20
)

// clientAuth 校验请求来源的客户端身份。
//
// mode 取值：
//
//	off     不校验（clients 表为空，或显式关闭）
//	auto    启动时 clients 表为空则退回 off，否则等同于 strict
//	strict  强制校验，缺少合法身份一律拒绝
//
// 校验方式按客户端类型区分：
//
//	web        浏览器无法保管密钥，只校验来源白名单
//	app/forum  必须对请求签名，密钥不下发给浏览器
func (s *Server) clientAuth(next http.Handler) http.Handler {
	if s.clientMode == "off" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 静态资源、健康检查、浏览器整页跳转的登录端点不要求客户端身份
		if !strings.HasPrefix(r.URL.Path, "/api/") || bypassClientAuth(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		id := strings.TrimSpace(r.Header.Get("X-Client-Id"))
		if id == "" {
			writeCodedError(w, http.StatusUnauthorized, "client_required",
				"缺少客户端标识")
			return
		}

		cl := s.lookupClient(r.Context(), id)
		if cl == nil {
			writeCodedError(w, http.StatusUnauthorized, "client_unknown",
				"客户端标识无效")
			return
		}
		if cl.Status != "active" {
			writeCodedError(w, http.StatusForbidden, "client_disabled",
				"该客户端已被停用")
			return
		}

		if cl.Kind == "web" {
			if !s.webClientAllowed(cl, r) {
				writeCodedError(w, http.StatusForbidden, "client_rejected",
					"请求来源未通过校验")
				return
			}
		} else if !verifySignature(cl, r, s) {
			writeCodedError(w, http.StatusUnauthorized, "signature_invalid",
				"请求签名校验失败")
			return
		}

		s.touchClient(cl.ID)
		next.ServeHTTP(w, r.WithContext(
			context.WithValue(r.Context(), clientCtxKey{}, cl)))
	})
}

// bypassClientAuth 列出不参与客户端校验的路径。
//
//	/api/auth/login 与 /api/auth/callback 由浏览器整页跳转访问，
//	无法携带自定义请求头，强行校验会导致登录流程中断。
//	/api/admin/* 由后台令牌独立保护，运维工具不应被迫注入客户端标识。
func bypassClientAuth(p string) bool {
	if strings.HasPrefix(p, "/api/admin/") {
		return true
	}
	switch p {
	case "/api/health", "/api/auth/login", "/api/auth/callback":
		return true
	}
	return false
}

// lookupClient 带 30 秒缓存。停用客户端时后台接口会主动清缓存。
func (s *Server) lookupClient(ctx context.Context, id string) *store.Client {
	key := "client:" + id
	if v, ok := s.cache.Get(key); ok {
		cl, _ := v.(*store.Client)
		return cl
	}
	cl, err := s.store.GetClient(ctx, id)
	if err != nil {
		// 缓存否定结果，避免用不存在的 id 反复打数据库
		s.cache.Set(key, (*store.Client)(nil))
		return nil
	}
	s.cache.Set(key, cl)
	return cl
}

// touchClient 每分钟最多写一次库，避免每个请求都产生写操作。
func (s *Server) touchClient(id string) {
	key := "touch:" + id
	if _, ok := s.rate.Get(key); ok {
		return
	}
	s.rate.Set(key, true)
	s.store.TouchClient(context.Background(), id)
}

func refererOrigin(r *http.Request) string {
	ref := r.Header.Get("Referer")
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// verifySignature 校验 HMAC-SHA256 签名。
//
// 待签串（换行分隔）：
//
//	METHOD
//	RequestURI（含查询串，保持客户端原始顺序）
//	X-Timestamp（Unix 秒）
//	X-Nonce
//	hex(sha256(body))
//
// 时间窗正负 300 秒，nonce 在窗口内不可重复。
func verifySignature(cl *store.Client, r *http.Request, s *Server) bool {
	if cl.Secret == "" {
		return false
	}
	ts := r.Header.Get("X-Timestamp")
	nonce := r.Header.Get("X-Nonce")
	sig := r.Header.Get("X-Signature")
	if ts == "" || nonce == "" || sig == "" {
		return false
	}

	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	skew := time.Since(time.Unix(sec, 0))
	if skew < -maxSkewSeconds*time.Second || skew > maxSkewSeconds*time.Second {
		return false
	}

	// nonce 一次性：在时间窗内重复出现即判定为重放
	nonceKey := "nonce:" + cl.ID + ":" + nonce
	if _, seen := s.rate.Get(nonceKey); seen {
		return false
	}
	s.rate.Set(nonceKey, true)

	bodyHash, ok := readBodyHash(r)
	if !ok {
		return false
	}

	canonical := strings.Join([]string{
		r.Method,
		r.URL.RequestURI(),
		ts,
		nonce,
		bodyHash,
	}, "\n")

	mac := hmac.New(sha256.New, []byte(cl.Secret))
	mac.Write([]byte(canonical))
	expected := hex.EncodeToString(mac.Sum(nil))

	// 常量时间比较，避免逐字节探测
	return hmac.Equal([]byte(expected), []byte(strings.ToLower(sig)))
}

// readBodyHash 计算请求体摘要，并把请求体复原给后续 handler 读取。
func readBodyHash(r *http.Request) (string, bool) {
	if r.Body == nil {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:]), true
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSignBody+1))
	if err != nil {
		return "", false
	}
	if len(body) > maxSignBody {
		return "", false
	}
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), true
}
