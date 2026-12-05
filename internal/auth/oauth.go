package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"canteen/internal/config"
)

// UserInfo 是 Auth 服务返回的最小身份信息。
// UserID 必须是 Auth 侧的全局唯一标识，不得是学号明文。
type UserInfo struct {
	UserID   string
	Nickname string
}

type pendingFlow struct {
	Verifier string
	Expires  time.Time
}

// Client 封装 Authorization Code + PKCE 流程与 ticket 核验。
type Client struct {
	cfg  config.OAuthConfig
	http *http.Client

	mu      sync.Mutex
	pending map[string]pendingFlow
}

func NewClient(cfg config.OAuthConfig) *Client {
	return &Client{
		cfg:     cfg,
		http:    &http.Client{Timeout: 10 * time.Second},
		pending: make(map[string]pendingFlow),
	}
}

func (c *Client) Enabled() bool { return c.cfg.ClientID != "" }

// BeginLogin 生成 state 与 PKCE 参数，返回需要跳转的授权地址。
func (c *Client) BeginLogin() (state, authorizeURL string, err error) {
	state, err = randomToken(24)
	if err != nil {
		return "", "", err
	}
	verifier, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	challenge := pkceChallenge(verifier)

	c.mu.Lock()
	// 顺带清理过期流程，避免 map 长期增长
	now := time.Now()
	for k, v := range c.pending {
		if now.After(v.Expires) {
			delete(c.pending, k)
		}
	}
	c.pending[state] = pendingFlow{Verifier: verifier, Expires: now.Add(10 * time.Minute)}
	c.mu.Unlock()

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURL)
	q.Set("scope", c.cfg.Scope)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")

	sep := "?"
	if strings.Contains(c.cfg.AuthorizeURL, "?") {
		sep = "&"
	}
	return state, c.cfg.AuthorizeURL + sep + q.Encode(), nil
}

// ConsumeState 取出并删除 state 对应的 verifier。
// state 一次性，取过即失效。
func (c *Client) ConsumeState(state string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.pending[state]
	if !ok {
		return "", errors.New("state 不存在或已被使用")
	}
	delete(c.pending, state)
	if time.Now().After(f.Expires) {
		return "", errors.New("state 已过期")
	}
	return f.Verifier, nil
}

// Exchange 用授权码换 access_token，携带 PKCE verifier。
func (c *Client) Exchange(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.RedirectURL)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	body, err := c.do(req)
	if err != nil {
		return "", err
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("token 响应不是合法 JSON: %w", err)
	}
	payload = unwrap(payload)
	token, _ := stringField(payload, "access_token", "accessToken", "token")
	if token == "" {
		return "", fmt.Errorf("token 响应缺少 access_token: %s", truncate(body, 300))
	}
	return token, nil
}

// FetchUserInfo 读取用户身份。
func (c *Client) FetchUserInfo(ctx context.Context, accessToken string) (*UserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.UserInfoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	body, err := c.do(req)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("userinfo 响应不是合法 JSON: %w", err)
	}
	return parseIdentity(unwrap(payload))
}

// VerifyTicket 核验 App 传入的一次性 ticket。
//
// 与 Auth 服务的约定（POST application/json）：
//
//	请求  {"ticket":"...","client_id":"...","client_secret":"..."}
//	成功  {"user_id":"...","nickname":"..."}   或包在 data 内
//	失败  HTTP 4xx，body 任意
//
// 本函数只负责核验，防重放由调用方的 consumed_tickets 表完成。
func (c *Client) VerifyTicket(ctx context.Context, ticket string) (*UserInfo, error) {
	if c.cfg.TicketURL == "" {
		return nil, errors.New("Auth 服务未提供 ticket 核验端点，webview 免登不可用")
	}
	body, err := json.Marshal(map[string]string{
		"ticket":        ticket,
		"client_id":     c.cfg.ClientID,
		"client_secret": c.cfg.ClientSecret,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TicketURL,
		strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	respBody, err := c.do(req)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(respBody, &payload); err != nil {
		return nil, fmt.Errorf("ticket 核验响应不是合法 JSON: %w", err)
	}
	info, err := parseIdentity(unwrap(payload))
	if err != nil {
		return nil, fmt.Errorf("ticket 核验失败: %w", err)
	}
	return info, nil
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 Auth 服务失败: %w", err)
	}
	defer resp.Body.Close()
	// 限制读取体积，防止异常上游打爆内存
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 Auth 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Auth 服务返回 %d: %s", resp.StatusCode, truncate(body, 300))
	}
	return body, nil
}

// unwrap 兼容 {"data": {...}} 包裹与平铺两种响应格式。
func unwrap(m map[string]any) map[string]any {
	if d, ok := m["data"].(map[string]any); ok {
		// 平铺字段优先，data 内字段作为补充
		out := make(map[string]any, len(d)+len(m))
		for k, v := range d {
			out[k] = v
		}
		for k, v := range m {
			if k != "data" {
				out[k] = v
			}
		}
		return out
	}
	return m
}

func parseIdentity(m map[string]any) (*UserInfo, error) {
	id, _ := stringField(m,
		"user_id", "userId", "sub", "uid", "id", "student_id", "studentId")
	if id == "" {
		return nil, errors.New("响应缺少 user_id / sub")
	}
	nick, _ := stringField(m,
		"nickname", "nick", "name", "display_name", "displayName", "preferred_username")
	return &UserInfo{UserID: id, Nickname: nick}, nil
}

func stringField(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if t != "" {
				return t, true
			}
		case float64:
			return fmt.Sprintf("%.0f", t), true
		case json.Number:
			return t.String(), true
		}
	}
	return "", false
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// TicketDigest 是 ticket 的存储指纹，避免明文票据落库。
func TicketDigest(ticket string) string {
	sum := sha256.Sum256([]byte("canteen-ticket:" + ticket))
	return hex.EncodeToString(sum[:])
}

func truncate(b []byte, n int) string {
	s := string(b)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
