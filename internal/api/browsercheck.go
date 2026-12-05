package api

import (
	"net/http"
	"strings"

	"canteen/internal/store"
)

// scriptUAMarkers 是命令行与脚本运行时的典型标识。
//
// 之所以能按 UA 判断：web 类型客户端只服务于浏览器页面，
// 浏览器发出的 User-Agent 一定包含 Mozilla 前缀。
// 移动端原生请求走 app 类型客户端，用签名校验，不经过这里。
var scriptUAMarkers = []string{
	"curl/", "wget/", "python-requests", "python-urllib", "aiohttp/",
	"go-http-client", "httpie/", "postmanruntime/", "insomnia/",
	"axios/", "node-fetch", "undici/", "java/", "okhttp/", "scrapy/",
}

// webClientAllowed 判定一个浏览器类客户端是否被允许。
//
// 三道检查：
//  1. User-Agent 不能是脚本运行时。
//  2. 携带 Origin 或 Referer 时，必须命中来源白名单。
//  3. 开启严格模式时，必须带 Sec-Fetch-Site，且不能是 cross-site。
//
// 第 3 条的依据：Chrome 76 之后与 Firefox 90 之后，浏览器发出同源请求
// 一定会附带 Sec-Fetch-Site；直接输入地址访问时为 none。
// 该头无法通过 JavaScript 设置，因此命令行工具要么不带、要么只能伪造
// 成 cross-site，两种都会被拒绝。
func (s *Server) webClientAllowed(cl *store.Client, r *http.Request) bool {
	if isScriptUA(r.UserAgent()) {
		return false
	}

	if len(cl.AllowedOrigins) > 0 {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			origin = refererOrigin(r)
		}
		if origin != "" && !originInList(cl.AllowedOrigins, origin) {
			return false
		}
	}

	if !s.cfg.WebStrictBrowserCheck {
		return true
	}

	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))) {
	case "same-origin", "same-site", "none":
		return true
	default:
		return false
	}
}

func isScriptUA(ua string) bool {
	if ua == "" {
		return true
	}
	lower := strings.ToLower(ua)
	for _, marker := range scriptUAMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	// 浏览器 UA 一律含 Mozilla，缺这一点基本可以判定不是浏览器
	return !strings.Contains(lower, "mozilla")
}

func originInList(list []string, origin string) bool {
	target := strings.TrimRight(origin, "/")
	for _, allowed := range list {
		if strings.EqualFold(strings.TrimRight(allowed, "/"), target) {
			return true
		}
	}
	return false
}

// securityHeaders 补齐基础安全响应头。
// 不设置 X-Frame-Options，避免影响校内门户以 iframe 方式嵌入的场景。
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		next.ServeHTTP(w, r)
	})
}
