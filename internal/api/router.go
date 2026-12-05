package api

import (
	"context"
	"crypto/subtle"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"canteen/internal/auth"
	"canteen/internal/cache"
	"canteen/internal/config"
	"canteen/internal/store"
)

// Server 持有全部依赖，handler 为方法，避免全局状态。
type Server struct {
	cfg    *config.Config
	store  *store.Store
	jwt    *auth.JWT
	oauth  *auth.Client
	static fs.FS
	cache  *cache.TTL
	// rate 是小时级计数窗口，用于写操作与 nonce 去重
	rate    *cache.TTL
	limiter *ipLimiter
	client  *http.Client
	started time.Time
	// clientMode 为 off、auto 或 strict，启动时定稿
	clientMode string
}

func New(cfg *config.Config, st *store.Store, static fs.FS) *Server {
	mode := cfg.ClientAuthMode
	if mode == "auto" {
		// 没有任何客户端记录时退回关闭状态，避免首次部署全部 401
		n, err := st.ClientCount(context.Background())
		if err != nil {
			log.Printf("读取客户端数量失败，暂时关闭客户端校验: %v", err)
			mode = "off"
		} else if n == 0 {
			mode = "off"
		} else {
			mode = "strict"
		}
	}
	return &Server{
		cfg:        cfg,
		store:      st,
		jwt:        auth.NewJWT(cfg.JWTSecret, cfg.JWTTTL, cfg.JWTIssuer),
		oauth:      auth.NewClient(cfg.OAuth),
		static:     static,
		cache:      cache.New(30*time.Second, 1024),
		rate:       cache.New(time.Hour, 8192),
		limiter:    newIPLimiter(time.Minute, 20000),
		client:     &http.Client{Timeout: 5 * time.Second},
		started:    time.Now(),
		clientMode: mode,
	}
}

// ClientMode 返回启动时确定的客户端校验模式，供启动日志打印。
func (s *Server) ClientMode() string { return s.clientMode }

// Handler 组装路由与全局中间件。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// ---- 公开 ----
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/canteens", s.handleListCanteens)
	mux.HandleFunc("GET /api/canteens/{id}", s.handleGetCanteen)
	mux.Handle("GET /api/canteens/{id}/reviews", s.optionalAuth(s.listReviewsFor("canteen")))
	mux.HandleFunc("GET /api/stalls", s.handleListStalls)
	mux.HandleFunc("GET /api/stalls/batch", s.handleStallsBatch)
	mux.Handle("GET /api/stalls/{id}", s.optionalAuth(s.handleGetStall))
	mux.HandleFunc("GET /api/stalls/{id}/dishes", s.handleListDishes)
	mux.Handle("GET /api/stalls/{id}/reviews", s.optionalAuth(s.listReviewsFor("stall")))
	mux.Handle("GET /api/stalls/{id}/my-review", s.requireAuth(s.myReviewFor("stall")))
	mux.Handle("GET /api/dishes/{id}/reviews", s.optionalAuth(s.listReviewsFor("dish")))
	mux.Handle("GET /api/dishes/{id}/my-review", s.requireAuth(s.myReviewFor("dish")))
	mux.Handle("GET /api/dishes/{id}/votes", s.requireAuth(s.handleMyDishVotes))
	mux.HandleFunc("GET /api/random", s.handleRandomStall)

	// ---- 相册 ----
	mux.HandleFunc("GET /api/photos", s.handleListPhotos)
	mux.HandleFunc("GET /api/photos/review-images", s.handleReviewImages)
	mux.Handle("POST /api/photos", s.requireAuth(s.handleCreatePhoto))
	mux.Handle("DELETE /api/photos/{id}", s.requireAuth(s.handleDeletePhoto))

	// ---- 需要登录 ----
	mux.Handle("POST /api/stalls/{id}/reviews", s.requireAuth(s.createReviewFor("stall")))
	mux.Handle("POST /api/canteens/{id}/reviews", s.requireAuth(s.createReviewFor("canteen")))
	mux.Handle("POST /api/dishes/{id}/reviews", s.requireAuth(s.createReviewFor("dish")))
	// 追评点赞：旧评价点赞够多会重新展开
	mux.Handle("POST /api/reviews/{id}/like", s.requireAuth(s.handleReviewLike))
	mux.Handle("DELETE /api/reviews/{id}/like", s.requireAuth(s.handleReviewLike))
	mux.Handle("GET /api/canteens/{id}/my-review", s.requireAuth(s.myReviewFor("canteen")))
	mux.Handle("POST /api/stalls/{id}/dishes", s.requireAuth(s.handleCreateDish))
	mux.Handle("POST /api/dishes/{id}/vote", s.requireAuth(s.handleVoteDish))
	mux.Handle("POST /api/corrections", s.requireAuth(s.handleCreateCorrection))
	mux.Handle("GET /api/corrections/mine", s.requireAuth(s.handleMyCorrections))
	mux.Handle("POST /api/upload/presign", s.requireAuth(s.handlePresign))
	mux.Handle("GET /api/auth/me", s.requireAuth(s.handleMe))

	// ---- 认证流程 ----
	mux.HandleFunc("GET /api/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/auth/callback", s.handleCallback)
	mux.HandleFunc("POST /api/auth/webview-ticket", s.handleWebviewTicket)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	// 仅本地开发：APP_ENV=dev 且 DEV_LOGIN_SECRET 非空时可用，否则 404
	mux.HandleFunc("POST /api/auth/dev-login", s.handleDevLogin)

	// ---- 后台审核 ----
	mux.Handle("GET /api/admin/corrections", s.adminOnly(s.handleAdminCorrections))
	mux.Handle("POST /api/admin/corrections/{id}/review", s.adminOnly(s.handleAdminReviewCorrection))
	mux.Handle("POST /api/admin/reviews/{id}/status", s.adminOnly(s.handleAdminReviewStatus))
	mux.Handle("GET /api/admin/clients", s.adminOnly(s.handleAdminListClients))
	mux.Handle("POST /api/admin/clients", s.adminOnly(s.handleAdminCreateClient))
	mux.Handle("POST /api/admin/clients/{id}/status", s.adminOnly(s.handleAdminClientStatus))
	mux.Handle("POST /api/admin/photos/{id}/status", s.adminOnly(s.handleAdminPhotoStatus))

	// ---- 单页应用 ----
	mux.Handle("/", s.spaHandler())

	return s.recoverer(s.logger(securityHeaders(s.cors(s.clientAuth(s.limitRead(mux))))))
}

// requireAuth 在 JWT 校验之后追加封禁检查。
func (s *Server) requireAuth(h http.HandlerFunc) http.Handler {
	return s.jwt.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims := auth.ClaimsFrom(r.Context())
		if claims == nil {
			writeError(w, http.StatusUnauthorized, "请先登录")
			return
		}
		// 写操作单独限额，读操作由 limitRead 统一处理
		if r.Method == http.MethodPost && !s.limitWrite(w, r) {
			return
		}
		reason, err := s.store.BannedReason(r.Context(), claims.Sub)
		if err != nil {
			log.Printf("查询封禁状态失败: %v", err)
			writeError(w, http.StatusInternalServerError, "服务暂时不可用")
			return
		}
		if reason != "" {
			writeCodedError(w, http.StatusForbidden, "banned", "账号已被限制："+reason)
			return
		}
		h(w, r)
	}))
}

func (s *Server) optionalAuth(h http.HandlerFunc) http.Handler {
	return s.jwt.Optional(http.HandlerFunc(h))
}

// adminOnly 用静态令牌保护后台接口。
// 后台是运维角色，不进入学生账号体系。
func (s *Server) adminOnly(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AdminToken == "" {
			writeError(w, http.StatusServiceUnavailable, "后台接口未启用")
			return
		}
		// 常量时间比较，避免逐字节探测令牌
		given := []byte(r.Header.Get("X-Admin-Token"))
		want := []byte(s.cfg.AdminToken)
		if len(given) != len(want) || subtle.ConstantTimeCompare(given, want) != 1 {
			writeError(w, http.StatusUnauthorized, "后台令牌无效")
			return
		}
		h(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.cfg.CORSOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers",
				"Authorization, Content-Type, X-Requested-With, X-Admin-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		// 静态资源不打印，避免刷屏
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v %s %s", rec, r.Method, r.URL.Path)
				writeError(w, http.StatusInternalServerError, "服务内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// spaHandler 托管前端构建产物。
// 命中真实文件则直接返回，否则回落到 index.html 交给前端路由。
func (s *Server) spaHandler() http.Handler {
	fileServer := http.FileServerFS(s.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 未注册的 API 路径不应回落到单页应用
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "接口不存在")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "不支持的方法")
			return
		}
		clean := path.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "." || clean == "/" {
			clean = "index.html"
		}
		if _, err := fs.Stat(s.static, clean); err == nil {
			if strings.HasPrefix(clean, "assets/") {
				// 带内容哈希的文件名，可长期缓存
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		// 缺失的静态资源直接 404，不要用 HTML 顶替
		if strings.HasPrefix(clean, "assets/") {
			writeError(w, http.StatusNotFound, "资源不存在")
			return
		}
		data, err := fs.ReadFile(s.static, "index.html")
		if err != nil {
			writeError(w, http.StatusNotFound, "页面不存在")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	})
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func queryInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func queryInt64(r *http.Request, key string) int64 {
	n, err := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
