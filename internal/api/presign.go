package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"canteen/internal/config"
)

// presignPut 生成 S3 兼容（Cloudflare R2 / MinIO / AWS S3）的
// SigV4 查询参数预签名地址，供浏览器直接 PUT 上传。
//
// 只签 host 头，不签 Content-Type，因此前端可以在 PUT 时
// 自由设置 Content-Type，不会因头不一致导致 403。
func presignPut(cfg config.S3Config, key string, ttl time.Duration) (string, error) {
	base, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return "", fmt.Errorf("S3_ENDPOINT 不合法: %w", err)
	}
	if base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("S3_ENDPOINT 必须包含协议与主机名")
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := dateStamp + "/" + cfg.Region + "/s3/aws4_request"

	host := base.Host
	canonicalURI := "/" + cfg.Bucket + "/" + awsEncodePath(key)

	params := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    cfg.AccessKey + "/" + scope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       strconv.Itoa(int(ttl.Seconds())),
		"X-Amz-SignedHeaders": "host",
	}
	canonicalQuery := canonicalQueryString(params)

	canonicalRequest := strings.Join([]string{
		"PUT",
		canonicalURI,
		canonicalQuery,
		"host:" + host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	hashedRequest := sha256Hex([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hashedRequest,
	}, "\n")

	signingKey := hmacSHA256(
		hmacSHA256(
			hmacSHA256(
				hmacSHA256([]byte("AWS4"+cfg.SecretKey), dateStamp),
				cfg.Region),
			"s3"),
		"aws4_request")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	return base.Scheme + "://" + host + canonicalURI +
		"?" + canonicalQuery + "&X-Amz-Signature=" + signature, nil
}

// canonicalQueryString 按参数名升序拼接并做 RFC3986 编码。
// url.Values.Encode 已按 key 排序，且不编码 -_.~，满足 SigV4 要求。
func canonicalQueryString(params map[string]string) string {
	v := url.Values{}
	for k, val := range params {
		v.Set(k, val)
	}
	return v.Encode()
}

// awsEncodePath 保留路径分隔符，逐段编码。
func awsEncodePath(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = awsEncode(seg)
	}
	return strings.Join(parts, "/")
}

// awsEncode 是 RFC3986 编码：仅保留 A-Z a-z 0-9 - _ . ~
func awsEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		const hexDigits = "0123456789ABCDEF"
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0F])
	}
	return b.String()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
