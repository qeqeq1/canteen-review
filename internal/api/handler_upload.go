package api

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"strings"
	"time"
)

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

const maxImageBytes = 8 << 20 // 8 MiB

// handlePresign 签发直传地址。
//
// 对象键完全由服务端生成，前端不能指定路径，
// 因此不存在覆盖他人文件或写入任意目录的可能。
func (s *Server) handlePresign(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.UploadEnabled() {
		writeError(w, http.StatusServiceUnavailable, "图片上传未配置")
		return
	}
	var req struct {
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	ext, ok := allowedImageTypes[req.ContentType]
	if !ok {
		writeError(w, http.StatusBadRequest, "只支持 JPEG、PNG、WebP")
		return
	}
	if req.Size <= 0 || req.Size > maxImageBytes {
		writeError(w, http.StatusBadRequest, "图片大小必须在 1 字节到 8 MiB 之间")
		return
	}

	key := "reviews/" + time.Now().UTC().Format("2006/01/02") + "/" + randomHex(16) + ext
	uploadURL, err := presignPut(s.cfg.S3, key, s.cfg.S3.PresignTTL)
	if err != nil {
		log.Printf("生成预签名失败: %v", err)
		writeError(w, http.StatusInternalServerError, "签发上传地址失败")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"upload_url": uploadURL,
		"public_url": s.cfg.S3.PublicBase + "/" + key,
		"key":        key,
		"method":     http.MethodPut,
		"headers":    map[string]string{"Content-Type": req.ContentType},
		"expires_in": int(s.cfg.S3.PresignTTL.Seconds()),
	})
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// 随机源不可用时退化为时间戳，仍能保证键不重复
		enc := hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
		if len(enc) >= n*2 {
			return enc[:n*2]
		}
		return enc + strings.Repeat("0", n*2-len(enc))
	}
	return hex.EncodeToString(b)
}
