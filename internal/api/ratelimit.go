package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

// ipLimiter 是固定窗口限流器，按 key 计数。
// 不落库，进程重启后清零，适合单实例部署。
type ipLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	buckets map[string]*rateBucket
	maxKeys int
}

func newIPLimiter(window time.Duration, maxKeys int) *ipLimiter {
	return &ipLimiter{
		window:  window,
		buckets: make(map[string]*rateBucket),
		maxKeys: maxKeys,
	}
}

// Allow 返回是否放行，以及距离窗口重置的剩余时间。
func (l *ipLimiter) Allow(key string, limit int) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	// 超过容量时清理过期项，避免被随机 key 撑爆内存
	if len(l.buckets) > l.maxKeys {
		for k, b := range l.buckets {
			if now.After(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}

	b, ok := l.buckets[key]
	if !ok || now.After(b.resetAt) {
		l.buckets[key] = &rateBucket{count: 1, resetAt: now.Add(l.window)}
		return true, 0
	}
	if b.count >= limit {
		return false, time.Until(b.resetAt)
	}
	b.count++
	return true, 0
}

const (
	readLimitPerMin  = 240
	writeLimitPerMin = 30
)

// limitRead 限制所有 API 读请求的来源频率。
// health 不参与限流，否则监控探活会被自己挡掉。
func (s *Server) limitRead(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		if ok, retry := s.limiter.Allow("r:"+s.clientIP(r), readLimitPerMin); !ok {
			rejectTooMany(w, retry)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// limitWrite 用于写操作，额度更低。
func (s *Server) limitWrite(w http.ResponseWriter, r *http.Request) bool {
	ok, retry := s.limiter.Allow("w:"+s.clientIP(r), writeLimitPerMin)
	if !ok {
		rejectTooMany(w, retry)
		return false
	}
	return true
}

func rejectTooMany(w http.ResponseWriter, retry time.Duration) {
	secs := int(retry.Seconds())
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeCodedError(w, http.StatusTooManyRequests, "rate_limited",
		"操作过于频繁，请稍后再试")
}

// clientIP 取请求来源地址。
// 默认使用 TCP 连接的对端地址，X-Forwarded-For 可被伪造。
// 只有显式开启 TRUST_PROXY 时才读取代理头，且取最后一段。
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			return v
		}
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
