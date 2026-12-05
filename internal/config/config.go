package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 全部来自环境变量，不读配置文件，便于容器注入。
type Config struct {
	Addr        string
	DBPath      string
	FrontendURL string

	// 本系统签发 JWT 的密钥，与 Auth 服务的 client_secret 无关。
	JWTSecret string
	JWTTTL    time.Duration
	JWTIssuer string

	OAuth OAuthConfig
	S3    S3Config
	Forum ForumConfig

	// 单条评价正文上限（字符数）与图片数量上限。
	MaxContentRunes int
	MaxImages       int

	// 允许跨域调用 API 的来源，逗号分隔。
	// 空表示只允许同源（由本服务托管前端时的默认情形）。
	CORSOrigins []string
	// 后台审核接口的静态令牌，Header: X-Admin-Token。
	AdminToken string

	// 仅本地开发使用的登录旁路。APP_ENV=dev 且 DEV_LOGIN_SECRET 非空时才生效。
	AppEnv         string
	DevLoginSecret string

	// 客户端身份校验模式：off / auto / strict。
	// auto 会在 clients 表为空时退回 off，避免首次部署整体不可用。
	ClientAuthMode string
	// 部署在反向代理之后时置为 true，限流才会按真实来源 IP 统计。
	TrustProxy bool
	// 要求 web 客户端请求带浏览器上下文标记（Sec-Fetch-Site）且 UA 不是脚本。
	// 会挡住 curl 等命令行工具，线上默认开启；本地调试可关闭。
	WebStrictBrowserCheck bool
}

type OAuthConfig struct {
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
	// WebView 一次性 ticket 的核验端点，由 Auth 服务提供。
	TicketURL    string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scope        string
}

type S3Config struct {
	Endpoint  string // 例如 https://<accountid>.r2.cloudflarestorage.com
	Region    string // R2 固定 auto
	Bucket    string
	AccessKey string
	SecretKey string
	// 直传 URL 的有效期
	PresignTTL time.Duration
	// 对象对外访问前缀，例如 https://img.example.com
	PublicBase string
}

type ForumConfig struct {
	WebhookURL     string
	InternalSecret string
}

func Load() (*Config, error) {
	c := &Config{
		Addr:            env("APP_ADDR", ":8080"),
		DBPath:          env("DB_PATH", "data/canteen.db"),
		FrontendURL:     strings.TrimRight(env("FRONTEND_URL", "http://localhost:5173"), "/"),
		JWTSecret:       env("JWT_SECRET", ""),
		JWTIssuer:       env("JWT_ISSUER", "canteen-review"),
		MaxContentRunes: envInt("MAX_CONTENT_RUNES", 200),
		MaxImages:       envInt("MAX_IMAGES", 3),
		OAuth: OAuthConfig{
			AuthorizeURL: env("OAUTH_AUTHORIZE_URL", ""),
			TokenURL:     env("OAUTH_TOKEN_URL", ""),
			UserInfoURL:  env("OAUTH_USERINFO_URL", ""),
			TicketURL:    env("OAUTH_TICKET_URL", ""),
			ClientID:     env("OAUTH_CLIENT_ID", ""),
			ClientSecret: env("OAUTH_CLIENT_SECRET", ""),
			RedirectURL:  env("OAUTH_REDIRECT_URL", ""),
			Scope:        env("OAUTH_SCOPE", "openid profile"),
		},
		S3: S3Config{
			Endpoint:   strings.TrimRight(env("S3_ENDPOINT", ""), "/"),
			Region:     env("S3_REGION", "auto"),
			Bucket:     env("S3_BUCKET", ""),
			AccessKey:  env("S3_ACCESS_KEY", ""),
			SecretKey:  env("S3_SECRET_KEY", ""),
			PublicBase: strings.TrimRight(env("S3_PUBLIC_BASE", ""), "/"),
		},
		Forum: ForumConfig{
			WebhookURL:     env("FORUM_WEBHOOK_URL", ""),
			InternalSecret: env("FORUM_INTERNAL_SECRET", ""),
		},
		AdminToken:            env("ADMIN_TOKEN", ""),
		AppEnv:                env("APP_ENV", "prod"),
		DevLoginSecret:        env("DEV_LOGIN_SECRET", ""),
		ClientAuthMode:        env("CLIENT_AUTH_MODE", "auto"),
		TrustProxy:            env("TRUST_PROXY", "false") == "true",
		WebStrictBrowserCheck: envBool("WEB_STRICT_BROWSER_CHECK", true),
	}

	for _, o := range strings.Split(env("CORS_ORIGINS", ""), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}

	ttl, err := time.ParseDuration(env("JWT_TTL", "168h"))
	if err != nil {
		return nil, fmt.Errorf("JWT_TTL 解析失败: %w", err)
	}
	c.JWTTTL = ttl

	pTTL, err := time.ParseDuration(env("S3_PRESIGN_TTL", "10m"))
	if err != nil {
		return nil, fmt.Errorf("S3_PRESIGN_TTL 解析失败: %w", err)
	}
	c.S3.PresignTTL = pTTL

	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// validate 只强制校验启动必需项。OAuth 与 S3 缺失时服务仍可启动，
// 但对应能力会在调用时返回 503，便于本地先跑通只读页面。
func (c *Config) validate() error {
	if len(c.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET 长度不得小于 32 字节，当前 %d", len(c.JWTSecret))
	}
	if c.OAuth.ClientID != "" {
		missing := []string{}
		for name, v := range map[string]string{
			"OAUTH_AUTHORIZE_URL": c.OAuth.AuthorizeURL,
			"OAUTH_TOKEN_URL":     c.OAuth.TokenURL,
			"OAUTH_USERINFO_URL":  c.OAuth.UserInfoURL,
			"OAUTH_REDIRECT_URL":  c.OAuth.RedirectURL,
		} {
			if v == "" {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("已配置 OAUTH_CLIENT_ID，但缺少: %s", strings.Join(missing, ", "))
		}
	}
	if c.S3.Bucket != "" {
		if c.S3.Endpoint == "" || c.S3.AccessKey == "" || c.S3.SecretKey == "" {
			return fmt.Errorf("已配置 S3_BUCKET，但 S3_ENDPOINT / S3_ACCESS_KEY / S3_SECRET_KEY 不完整")
		}
	}
	return nil
}

func (c *Config) OAuthEnabled() bool { return c.OAuth.ClientID != "" }

// ValidClientAuthMode 校验模式取值。
func (c *Config) ValidClientAuthMode() bool {
	switch c.ClientAuthMode {
	case "off", "auto", "strict":
		return true
	}
	return false
}

// DevLoginEnabled 只在显式声明开发环境且设置了独立密钥时返回 true。
func (c *Config) DevLoginEnabled() bool {
	return c.AppEnv == "dev" && c.DevLoginSecret != ""
}

func (c *Config) UploadEnabled() bool { return c.S3.Bucket != "" }
func (c *Config) ForumEnabled() bool {
	return c.Forum.WebhookURL != "" && c.Forum.InternalSecret != ""
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}
