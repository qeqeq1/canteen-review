package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"canteen/internal/model"
)

// forumSyncTimeout 是论坛 webhook 的硬超时。
// 超过 2 秒即放弃，主评价早已保存成功，不受影响。
const forumSyncTimeout = 2 * time.Second

// syncForumFor 异步把评价同步为论坛帖子。
//
// 请求头携带 X-Internal-Secret，论坛侧校验后建帖，
// 帖子里带 [canteen_stall:ID] 短代码，渲染时回调
// GET /api/stalls/batch 取最新评分。
//
// 评价挂在菜品或食堂上时，短代码仍然指向所属窗口：
// 论坛卡片只能渲染窗口，指向菜品或食堂没有对应的展示形态。
func (s *Server) syncForumFor(rv *model.Review) {
	ctx, cancel := context.WithTimeout(context.Background(), forumSyncTimeout)
	defer cancel()

	title, shortCode := s.forumCardFor(ctx, rv)

	var builder strings.Builder
	builder.WriteString("评分：")
	builder.WriteString(strconv.Itoa(rv.Rating))
	builder.WriteString(" 星\n")
	if len(rv.Tags) > 0 {
		builder.WriteString("标签：")
		builder.WriteString(strings.Join(rv.Tags, " "))
		builder.WriteString("\n")
	}
	if strings.TrimSpace(rv.Content) != "" {
		builder.WriteString("\n")
		builder.WriteString(rv.Content)
		builder.WriteString("\n")
	}
	if shortCode != "" {
		builder.WriteString("\n")
		builder.WriteString(shortCode)
	}

	payload := map[string]any{
		"title":           title,
		"content":         builder.String(),
		"target_type":     rv.TargetType,
		"target_id":       rv.TargetID,
		"stall_id":        rv.StallID,
		"dish_id":         rv.DishID,
		"review_id":       rv.ID,
		"rating":          rv.Rating,
		"tags":            rv.Tags,
		"images":          rv.Images,
		"author_nickname": rv.Nickname,
		"source_url":      fmt.Sprintf("%s/#/stall/%d", s.cfg.FrontendURL, derefID(rv.StallID)),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("序列化论坛同步内容失败: %v", err)
		return
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		s.cfg.Forum.WebhookURL, bytes.NewReader(body))
	if err != nil {
		log.Printf("构造论坛同步请求失败: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Secret", s.cfg.Forum.InternalSecret)

	resp, err := s.client.Do(req)
	if err != nil {
		log.Printf("论坛同步失败 review=%d: %v", rv.ID, err)
		return
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("论坛同步返回 %d review=%d: %s", resp.StatusCode, rv.ID, truncateStr(string(raw), 200))
		return
	}

	postID := extractPostID(raw)
	if postID == "" {
		log.Printf("论坛同步成功但缺少 post_id review=%d", rv.ID)
		return
	}
	if err := s.store.SetForumPostID(context.Background(), rv.ID, postID); err != nil {
		log.Printf("记录论坛帖子 ID 失败 review=%d: %v", rv.ID, err)
	}
}

// forumCardFor 根据评价主体生成帖子标题与短代码。
func (s *Server) forumCardFor(ctx context.Context, rv *model.Review) (title, shortCode string) {
	switch rv.TargetType {
	case "stall":
		if st, err := s.store.GetStall(ctx, rv.TargetID); err == nil {
			return fmt.Sprintf("【食堂窗口】%s %s %s", st.CanteenName, st.Floor, st.Name),
				fmt.Sprintf("[canteen_stall:%d]", st.ID)
		}
	case "dish":
		canteenName, stallName, stallID, err := s.store.DishContext(ctx, rv.TargetID)
		if err == nil {
			name := rv.DishName
			if name == "" {
				name = "菜品"
			}
			return fmt.Sprintf("【菜品点评】%s %s %s", canteenName, stallName, name),
				fmt.Sprintf("[canteen_stall:%d]", stallID)
		}
	case "canteen":
		if c, err := s.store.GetCanteen(ctx, rv.TargetID); err == nil {
			return fmt.Sprintf("【食堂环境】%s", c.Name), ""
		}
	}
	return "【食堂点评】", ""
}

func derefID(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// extractPostID 兼容 {"post_id":1} 与 {"data":{"post_id":1}} 两种响应。
func extractPostID(raw []byte) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if d, ok := m["data"].(map[string]any); ok {
		if id := idToString(d["post_id"]); id != "" {
			return id
		}
	}
	return idToString(m["post_id"])
}

func idToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case json.Number:
		return t.String()
	}
	return ""
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
