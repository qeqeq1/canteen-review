package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrTokenMalformed = errors.New("token 格式错误")
	ErrTokenSignature = errors.New("token 签名校验失败")
	ErrTokenExpired   = errors.New("token 已过期")
)

// Claims 是写入 JWT 的全部内容。
// 只放内部 user_id 与脱敏昵称，不放学号、姓名、手机号。
type Claims struct {
	Sub  string `json:"sub"`  // 内部 user_id
	Nick string `json:"nick"` // 脱敏昵称
	Iss  string `json:"iss"`
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
}

// JWT 是最小实现的 HS256 签发与校验。
// 只依赖标准库，避免为单一算法引入第三方包。
type JWT struct {
	secret []byte
	ttl    time.Duration
	issuer string
}

func NewJWT(secret string, ttl time.Duration, issuer string) *JWT {
	return &JWT{secret: []byte(secret), ttl: ttl, issuer: issuer}
}

var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

func (j *JWT) Sign(userID, nickname string) (string, error) {
	if userID == "" {
		return "", errors.New("userID 为空")
	}
	now := time.Now()
	claims := Claims{
		Sub:  userID,
		Nick: nickname,
		Iss:  j.issuer,
		Iat:  now.Unix(),
		Exp:  now.Add(j.ttl).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("序列化 claims 失败: %w", err)
	}
	signingInput := jwtHeader + "." + base64.RawURLEncoding.EncodeToString(payload)
	return signingInput + "." + j.sign(signingInput), nil
}

func (j *JWT) Parse(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrTokenMalformed
	}
	signingInput := parts[0] + "." + parts[1]
	expected := j.sign(signingInput)
	// 使用固定时间比较，避免签名被逐字节爆破
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return nil, ErrTokenSignature
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrTokenMalformed
	}
	var claims Claims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, ErrTokenMalformed
	}
	if claims.Sub == "" {
		return nil, ErrTokenMalformed
	}
	if time.Now().Unix() >= claims.Exp {
		return nil, ErrTokenExpired
	}
	if j.issuer != "" && claims.Iss != j.issuer {
		return nil, ErrTokenSignature
	}
	return &claims, nil
}

func (j *JWT) TTL() time.Duration { return j.ttl }

func (j *JWT) sign(input string) string {
	mac := hmac.New(sha256.New, j.secret)
	mac.Write([]byte(input))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// MaskNickname 把 Auth 服务返回的昵称做脱敏。
//
// 规则：
//   - 空昵称 → "同学"
//   - 纯数字或长度超过 10 的（大概率是学号）→ 保留前 2 后 2，中间用 *
//   - 其余保留首字符 + **
//
// 目标：前台无法从昵称反推学号，但同一用户的多次评价仍可被识别为同一人。
func MaskNickname(nick, userID string) string {
	nick = strings.TrimSpace(nick)
	if nick == "" {
		return "同学" + shortHash(userID)
	}
	if isDigits(nick) || len([]rune(nick)) > 10 {
		r := []rune(nick)
		if len(r) <= 4 {
			return "同学" + shortHash(userID)
		}
		return string(r[:2]) + strings.Repeat("*", 2) + string(r[len(r)-2:])
	}
	r := []rune(nick)
	if len(r) == 1 {
		return string(r) + "同学"
	}
	return string(r[:1]) + "**"
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// shortHash 取 userID 的稳定短指纹，保证同一用户昵称固定。
func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	const alphabet = "0123456789"
	var b strings.Builder
	for i := 0; i < 4; i++ {
		b.WriteByte(alphabet[int(sum[i])%len(alphabet)])
	}
	return b.String()
}
