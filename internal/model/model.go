package model

// Canteen 食堂
type Canteen struct {
	ID          int64    `json:"id"`
	Campus      string   `json:"campus"`
	Name        string   `json:"name"`
	Floors      []string `json:"floors"`
	SortOrder   int      `json:"sort_order"`
	Status      string   `json:"status"`
	StallCount  int      `json:"stall_count"`
	RatingScore float64  `json:"rating_score"`
	ReviewCount int      `json:"review_count"`
	TopTags     []string `json:"top_tags"`
	CreatedAt   string   `json:"created_at"`
}

// Stall 窗口。批量卡片接口直接复用该结构，字段保持一致，
// 前端解析短代码时不需要第二套字段名。
type Stall struct {
	ID          int64  `json:"id"`
	CanteenID   int64  `json:"canteen_id"`
	CanteenName string `json:"canteen_name"`
	Campus      string `json:"campus"`
	Floor       string `json:"floor"`
	WindowNo    string `json:"window_no"`
	Name        string `json:"name"`
	AvgPrice    int    `json:"avg_price"`
	// 参与人均计算的评价条数，0 表示仍是人工设定值
	AvgPriceSample  int      `json:"avg_price_sample"`
	RatingScore     float64  `json:"rating_score"`
	ReviewCount     int      `json:"review_count"`
	TopTags         []string `json:"top_tags"`
	Status          string   `json:"status"`
	StatusNote      string   `json:"status_note"`
	StatusChangedAt string   `json:"status_changed_at"`
	CoverImage      string   `json:"cover_image"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}

// Dish 菜品。RatingScore 来自菜品级评价，与窗口评分独立。
type Dish struct {
	ID             int64    `json:"id"`
	StallID        int64    `json:"stall_id"`
	Name           string   `json:"name"`
	Price          int      `json:"price"`
	RecommendCount int      `json:"recommend_count"`
	AvoidCount     int      `json:"avoid_count"`
	RatingScore    float64  `json:"rating_score"`
	ReviewCount    int      `json:"review_count"`
	TopTags        []string `json:"top_tags"`
	ImageURL       string   `json:"image_url"`
	Status         string   `json:"status"`
}

// ReviewTarget 是评价主体。
// Type 取 canteen、stall 或 dish，ID 为主体主键。
type ReviewTarget struct {
	Type string `json:"target_type"`
	ID   int64  `json:"target_id"`
}

// Review 评价。UserID 不对外暴露，改为 IsMine 标记。
type Review struct {
	ID         int64    `json:"id"`
	TargetType string   `json:"target_type"`
	TargetID   int64    `json:"target_id"`
	CanteenID  int64    `json:"canteen_id"`
	StallID    *int64   `json:"stall_id"`
	DishID     *int64   `json:"dish_id"`
	DishName   string   `json:"dish_name"`
	Nickname   string   `json:"nickname"`
	Rating     int      `json:"rating"`
	Tags       []string `json:"tags"`
	Content    string   `json:"content"`
	Images     []string `json:"images"`
	// 这顿实际花费，单位分，0 表示未填
	Amount    int    `json:"amount"`
	Status    string `json:"status"`
	IsCurrent bool   `json:"is_current"`
	IsMine    bool   `json:"is_mine"`
	// 该用户对此主体的第几次评价，从 1 开始
	UserSeq int `json:"user_seq"`
	// 点赞数，旧评价点赞达到阈值时会重新展开
	LikeCount int    `json:"like_count"`
	LikedByMe bool   `json:"liked_by_me"`
	CreatedAt string `json:"created_at"`
}

// ReviewThread 是同一作者对同一主体的评价集合。
// Items 按时间倒序，第一条为当前评价，其余为追评前的记录。
// 服务端分组而不是下发用户 ID，避免前台匿名被跨主体串联。
type ReviewThread struct {
	Nickname string   `json:"nickname"`
	IsMine   bool     `json:"is_mine"`
	Items    []Review `json:"items"`
}

// ReviewInput 提交评价的入参。主体由请求路径决定，不在请求体中传。
type ReviewInput struct {
	Rating  int      `json:"rating"`
	Tags    []string `json:"tags"`
	Content string   `json:"content"`
	Images  []string `json:"images"`
	// 这顿实际花费，单位分，0 表示不填
	Amount      int  `json:"amount"`
	SyncToForum bool `json:"sync_to_forum"`
}

// Correction 众包纠错
type Correction struct {
	ID         int64          `json:"id"`
	TargetType string         `json:"target_type"`
	TargetID   int64          `json:"target_id"`
	ActionType string         `json:"action_type"`
	Payload    map[string]any `json:"payload"`
	Status     string         `json:"status"`
	Reporter   string         `json:"reporter"`
	ReviewNote string         `json:"review_note"`
	CreatedAt  string         `json:"created_at"`
}

// CorrectionInput 提交纠错入参。
type CorrectionInput struct {
	TargetType string         `json:"target_type"`
	TargetID   int64          `json:"target_id"`
	ActionType string         `json:"action_type"`
	Payload    map[string]any `json:"payload"`
}

// StallQuery 列表筛选条件。
type StallQuery struct {
	CanteenID int64
	Campus    string
	Keyword   string
	Status    string
	Sort      string
	Page      int
	PageSize  int
}

// ReviewQuery 评价筛选条件。
// Filter 取值：latest / best / worst / with_image
type ReviewQuery struct {
	TargetType string
	TargetID   int64
	Filter     string
	Page       int
	PageSize   int
}

// Photo 是场所相册里的一张图。
// Kind 按主体取值：食堂 floorplan/env/location/dish，窗口 menu/location/env/dish，菜品 dish。
type Photo struct {
	ID         int64  `json:"id"`
	TargetType string `json:"target_type"`
	TargetID   int64  `json:"target_id"`
	CanteenID  int64  `json:"canteen_id"`
	StallID    *int64 `json:"stall_id"`
	Kind       string `json:"kind"`
	URL        string `json:"url"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	UploaderID string `json:"-"`
	Source     string `json:"source"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
}
