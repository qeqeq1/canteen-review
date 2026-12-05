package api

import (
	"net/http"
	"time"
)

// TagGroup 是评价抽屉的快捷标签分组。
type TagGroup struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Tags  []string `json:"tags"`
}

// tagGroups 按评价主体分组下发。
//
// 三级主体的评价维度不重叠，因此不能共用一套标签：
//
//	食堂  评环境、拥挤程度、管理与整体价格水平
//	窗口  评口味、分量、出餐速度
//	菜品  只评这道菜本身，维度最窄
//
// 放在服务端返回，运营调整标签不需要重新发版。
var tagGroups = map[string][]TagGroup{
	"canteen": {
		{
			Key:   "env",
			Label: "环境",
			Tags:  []string{"干净", "桌面油腻", "有点吵", "通风差"},
		},
		{
			Key:   "crowd",
			Label: "拥挤",
			Tags:  []string{"不用排队", "排队久", "找不到座", "座位充足"},
		},
		{
			Key:   "price",
			Label: "价格",
			Tags:  []string{"便宜", "偏贵", "性价比高"},
		},
		{
			Key:   "manage",
			Label: "管理",
			Tags:  []string{"收餐及时", "餐具不够", "阿姨态度好"},
		},
	},
	"stall": {
		{
			Key:   "taste",
			Label: "口味",
			Tags:  []string{"好吃", "够味", "偏咸", "偏辣", "偏油", "太清淡"},
		},
		{
			Key:   "portion",
			Label: "分量",
			Tags:  []string{"分量足", "分量少", "阿姨手不抖", "肉给得多"},
		},
		{
			Key:   "price",
			Label: "价格",
			Tags:  []string{"性价比高", "实惠", "偏贵"},
		},
		{
			Key:   "service",
			Label: "服务",
			Tags:  []string{"出餐快", "排队久", "态度好"},
		},
	},
	"dish": {
		{
			Key:   "taste",
			Label: "味道",
			Tags:  []string{"好吃", "一般", "难吃", "偏咸", "偏辣"},
		},
		{
			Key:   "value",
			Label: "值不值",
			Tags:  []string{"分量足", "分量少", "太贵", "划算"},
		},
		{
			Key:   "repeat",
			Label: "复购",
			Tags:  []string{"还会再点", "不会再来"},
		},
	},
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	if err := s.store.Conn().PingContext(r.Context()); err != nil {
		dbStatus = "error"
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "degraded",
			"db":     dbStatus,
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"db":       dbStatus,
		"uptime_s": int(time.Since(s.started).Seconds()),
	})
}

// handleMeta 一次性下发前端启动所需的配置，
// 避免前端为这些常量再发多次请求。
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	campuses, err := s.store.Campuses(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取校区失败")
		return
	}
	canteens, err := s.store.ListCanteens(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取食堂失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"campuses":          campuses,
		"canteens":          canteens,
		"oauth_enabled":     s.cfg.OAuthEnabled(),
		"upload_enabled":    s.cfg.UploadEnabled(),
		"forum_enabled":     s.cfg.ForumEnabled(),
		"max_content_runes": s.cfg.MaxContentRunes,
		"max_images":        s.cfg.MaxImages,
		"tag_groups":        tagGroups,
		"target_types":      []string{"canteen", "stall", "dish"},
	})
}
