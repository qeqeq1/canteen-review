package api

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"canteen/internal/auth"
	"canteen/internal/model"
	"canteen/internal/store"
)

// 联系方式检测：命中则进人工审核，不进公开时间线。
// 只匹配强特征，避免误伤正常吐槽。
var (
	phonePattern = regexp.MustCompile(`1[3-9]\d{9}`)
	contactWords = []string{"加微信", "加qq", "加 QQ", "vx", "VX", "微信号", "私聊拉群"}
)

// listReviewsFor 按评价主体生成列表 handler。
func (s *Server) listReviewsFor(targetType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r)
		if !ok {
			writeError(w, http.StatusBadRequest, "评价对象 ID 无效")
			return
		}
		q := model.ReviewQuery{
			TargetType: targetType,
			TargetID:   id,
			Filter:     r.URL.Query().Get("filter"),
			Page:       queryInt(r, "page", 1),
			PageSize:   queryInt(r, "page_size", 10),
		}
		var viewerID string
		if claims := auth.ClaimsFrom(r.Context()); claims != nil {
			viewerID = claims.Sub
		}
		items, people, records, err := s.store.ListReviews(r.Context(), q, viewerID)
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			log.Printf("查询评价失败: %v", err)
			writeError(w, http.StatusInternalServerError, "读取评价失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"items": items,
			// total 是参与评价的人数，review_total 是评价条数。
			// 一个人可能留下多条追评，两个数不相等。
			"total":        people,
			"review_total": records,
			"page":         q.Page,
			"page_size":    q.PageSize,
		})
	}
}

// createReviewFor 按评价主体生成提交 handler。
func (s *Server) createReviewFor(targetType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r)
		if !ok {
			writeError(w, http.StatusBadRequest, "评价对象 ID 无效")
			return
		}
		claims := auth.ClaimsFrom(r.Context())
		if claims == nil {
			writeError(w, http.StatusUnauthorized, "请先登录")
			return
		}
		// 每小时评价条数上限，防止脚本刷时间线
		if !s.allowHourly("review:create", claims.Sub, reviewCreateLimit) {
			writeCodedError(w, http.StatusTooManyRequests, "review_limited",
				"评价太频繁了，休息一会再来")
			return
		}

		var in model.ReviewInput
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式错误")
			return
		}
		if in.Rating < 1 || in.Rating > 5 {
			writeError(w, http.StatusBadRequest, "请先选择星级")
			return
		}
		in.Content = strings.TrimSpace(in.Content)
		if utf8.RuneCountInString(in.Content) > s.cfg.MaxContentRunes {
			writeError(w, http.StatusBadRequest,
				"评价不能超过 "+strconv.Itoa(s.cfg.MaxContentRunes)+" 字")
			return
		}
		if len(in.Tags) > 6 {
			in.Tags = in.Tags[:6]
		}
		if len(in.Images) > s.cfg.MaxImages {
			writeError(w, http.StatusBadRequest,
				"最多上传 "+strconv.Itoa(s.cfg.MaxImages)+" 张图片")
			return
		}
		if !s.validImageURLs(in.Images) {
			writeError(w, http.StatusBadRequest, "图片地址无效")
			return
		}
		// amount 为 0 表示不填；填了就必须落在 1 元到 500 元之间
		if in.Amount != 0 && (in.Amount < 100 || in.Amount > 50000) {
			writeError(w, http.StatusBadRequest, "花费需在 1 元到 500 元之间")
			return
		}

		status := "published"
		reason := ""
		if needsManualReview(in.Content) {
			status = "pending_review"
			reason = "content"
		}

		target := model.ReviewTarget{Type: targetType, ID: id}

		// 追评频率超限时仍然保存，转人工核实，不直接拒绝。
		// 拒绝会丢掉用户刚写完的内容，误伤的代价比放过更高；
		// 真正的硬上限是上面的小时级限流。
		dayUsed, weekUsed, err := s.store.ReviewQuota(r.Context(), claims.Sub, target)
		if err != nil {
			log.Printf("统计评价频率失败: %v", err)
		} else if dayUsed >= store.ReviewDailyLimit || weekUsed >= store.ReviewWeeklyLimit {
			if status != "pending_review" {
				status = "pending_review"
				reason = "quota"
			}
		}

		reviewID, seq, err := s.store.CreateReview(r.Context(), claims.Sub, claims.Nick, status, target, in)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "评价对象不存在")
			return
		}
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			log.Printf("写入评价失败: %v", err)
			writeError(w, http.StatusInternalServerError, "提交失败，请重试")
			return
		}
		review, err := s.store.GetReview(r.Context(), reviewID)
		if err != nil {
			log.Printf("读取刚写入的评价失败: %v", err)
			writeError(w, http.StatusInternalServerError, "提交成功但读取失败")
			return
		}
		review.IsMine = true

		// 论坛同步走后台任务，任何失败都不影响主评价
		if in.SyncToForum && s.cfg.ForumEnabled() && status == "published" {
			go s.syncForumFor(review)
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"review":         review,
			"pending":        status == "pending_review",
			"pending_reason": reason,
			"seq":            seq,
		})
	}
}

// myReviewFor 返回当前用户对指定主体的评价。
func (s *Server) myReviewFor(targetType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r)
		if !ok {
			writeError(w, http.StatusBadRequest, "评价对象 ID 无效")
			return
		}
		claims := auth.ClaimsFrom(r.Context())
		if claims == nil {
			writeError(w, http.StatusUnauthorized, "请先登录")
			return
		}
		target := model.ReviewTarget{Type: targetType, ID: id}
		review, err := s.store.MyReview(r.Context(), target, claims.Sub)
		if err != nil {
			log.Printf("查询我的评价失败: %v", err)
			writeError(w, http.StatusInternalServerError, "读取失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"review": review})
	}
}

// handleReviewLike 处理点赞与取消点赞。
// 用途是让被折叠的历史追评有机会重新露出，因此不限制总量。
func (s *Server) handleReviewLike(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "评价 ID 无效")
		return
	}
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}

	var (
		count int
		err   error
		liked = r.Method == http.MethodPost
	)
	if liked {
		count, err = s.store.LikeReview(r.Context(), id, claims.Sub)
	} else {
		count, err = s.store.UnlikeReview(r.Context(), id, claims.Sub)
	}

	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "评价不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("点赞操作失败: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"like_count": count,
		"liked":      liked,
	})
}

func (s *Server) handleVoteDish(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "菜品 ID 无效")
		return
	}
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var req struct {
		Vote string `json:"vote"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	err := s.store.VoteDish(r.Context(), id, claims.Sub, req.Vote)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "菜品不存在")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		log.Printf("投票失败: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMyDishVotes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "窗口 ID 无效")
		return
	}
	claims := auth.ClaimsFrom(r.Context())
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "请先登录")
		return
	}
	votes, err := s.store.MyDishVotes(r.Context(), id, claims.Sub)
	if err != nil {
		log.Printf("查询投票失败: %v", err)
		writeError(w, http.StatusInternalServerError, "读取失败")
		return
	}
	out := make(map[string]string, len(votes))
	for dishID, v := range votes {
		out[strconv.FormatInt(dishID, 10)] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{"votes": out})
}

// validImageURLs 只接受本系统上传服务签发的地址，
// 防止把外部图床链接当评价图片写入。
func (s *Server) validImageURLs(urls []string) bool {
	if len(urls) == 0 {
		return true
	}
	if !s.cfg.UploadEnabled() {
		return false
	}
	prefix := s.cfg.S3.PublicBase + "/"
	for _, u := range urls {
		if !strings.HasPrefix(u, prefix) {
			return false
		}
	}
	return true
}

func needsManualReview(content string) bool {
	if phonePattern.MatchString(content) {
		return true
	}
	lower := strings.ToLower(content)
	for _, w := range contactWords {
		if strings.Contains(lower, strings.ToLower(w)) {
			return true
		}
	}
	return false
}
