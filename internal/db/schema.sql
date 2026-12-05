-- =============================================================
-- 高校食堂点评与避雷系统 (canteen-review)
-- SQLite3 schema
--
-- 约定
--   1. 所有主键为无意义自增整数，业务标识（窗口号、菜品名）只作展示字段。
--   2. 所有时间字段为 TEXT，格式 %Y-%m-%dT%H:%M:%SZ（UTC）。
--   3. 价格统一单位：分。避免浮点误差。
--   4. JSON 字段以 TEXT 存储，写入前由服务端序列化，读取时 json.Unmarshal。
-- =============================================================

-- -------------------------------------------------------------
-- users：只缓存统一 Auth 服务返回的最小身份信息
--   id 是 Auth 服务的全局用户 ID（不是学号明文），
--   后台可追溯，前台只暴露 nickname 快照。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    nickname      TEXT    NOT NULL DEFAULT '',
    created_at    TEXT    NOT NULL,
    last_login_at TEXT    NOT NULL,
    -- 非空即封禁，值为封禁原因
    banned_reason TEXT    NOT NULL DEFAULT ''
);

-- -------------------------------------------------------------
-- canteens：食堂
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS canteens (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    campus     TEXT    NOT NULL DEFAULT '',
    name       TEXT    NOT NULL,
    -- JSON 数组，例如 ["1F","2F","3F"]
    floors     TEXT    NOT NULL DEFAULT '[]',
    sort_order INTEGER NOT NULL DEFAULT 0,
    status     TEXT    NOT NULL DEFAULT 'active'
                       CHECK (status IN ('active', 'closed')),
    -- 食堂级评价的物化聚合，由服务端在同一事务内重算
    rating_score REAL    NOT NULL DEFAULT 0
                 CHECK (rating_score >= 0 AND rating_score <= 5),
    review_count INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    top_tags     TEXT    NOT NULL DEFAULT '[]',
    created_at   TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_canteens_campus
    ON canteens (campus, sort_order, id);

-- -------------------------------------------------------------
-- stalls：窗口 / 档口
--
-- status_note 与 status_changed_at 是需求「详情页顶部状态横幅
-- 提示装修期或换老板」所必需的字段，不属于冗余。
-- rating_score / review_count / top_tags 是物化聚合，由服务端
-- 在每次评价写入的同一事务内重算，禁止手工写入。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS stalls (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    canteen_id        INTEGER NOT NULL
                      REFERENCES canteens (id) ON DELETE CASCADE,
    floor             TEXT    NOT NULL DEFAULT '',
    window_no         TEXT    NOT NULL DEFAULT '',
    name              TEXT    NOT NULL,
    -- 人均价格，单位：分。有足够评价时由用户上报金额的中位数覆盖
    avg_price         INTEGER NOT NULL DEFAULT 0 CHECK (avg_price >= 0),
    -- 参与人均计算的评价条数，0 表示仍为人工设定值
    avg_price_sample  INTEGER NOT NULL DEFAULT 0 CHECK (avg_price_sample >= 0),
    -- 加权综合分 0.0 ~ 5.0
    rating_score      REAL    NOT NULL DEFAULT 0
                      CHECK (rating_score >= 0 AND rating_score <= 5),
    review_count      INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    -- JSON 数组，聚合后高频标签，最多 3 个
    top_tags          TEXT    NOT NULL DEFAULT '[]',
    -- active 营业中 / renovating 装修中 / closed 已撤档或换老板
    status            TEXT    NOT NULL DEFAULT 'active'
                      CHECK (status IN ('active', 'renovating', 'closed')),
    status_note       TEXT    NOT NULL DEFAULT '',
    status_changed_at TEXT    NOT NULL DEFAULT '',
    created_at        TEXT    NOT NULL,
    updated_at        TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_stalls_canteen
    ON stalls (canteen_id, status, id);
CREATE INDEX IF NOT EXISTS idx_stalls_rating
    ON stalls (rating_score DESC, review_count DESC);
-- 同一食堂下窗口号唯一（窗口号为空时允许多条并存，
-- 部分档口挂牌只有名称没有编号）
CREATE UNIQUE INDEX IF NOT EXISTS uq_stalls_window
    ON stalls (canteen_id, window_no) WHERE window_no <> '';

-- -------------------------------------------------------------
-- dishes：菜品
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS dishes (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    stall_id       INTEGER NOT NULL
                   REFERENCES stalls (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    -- 单位：分
    price          INTEGER NOT NULL DEFAULT 0 CHECK (price >= 0),
    recommend_count INTEGER NOT NULL DEFAULT 0 CHECK (recommend_count >= 0),
    avoid_count    INTEGER NOT NULL DEFAULT 0 CHECK (avoid_count >= 0),
    image_url      TEXT    NOT NULL DEFAULT '',
    -- 菜品级评价的物化聚合
    rating_score   REAL    NOT NULL DEFAULT 0
                   CHECK (rating_score >= 0 AND rating_score <= 5),
    review_count   INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    top_tags       TEXT    NOT NULL DEFAULT '[]',
    -- available 在售 / sold_out 售罄 / discontinued 已下架
    status         TEXT    NOT NULL DEFAULT 'available'
                   CHECK (status IN ('available', 'sold_out', 'discontinued')),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dishes_stall
    ON dishes (stall_id, status, id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_dishes_name
    ON dishes (stall_id, name);

-- -------------------------------------------------------------
-- dish_votes：菜品推荐 / 避雷票
--   主键是 (dish_id, user_id)，保证一人一菜一票。
--   改票时翻转计数，不额外插入记录。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS dish_votes (
    dish_id    INTEGER NOT NULL
               REFERENCES dishes (id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL,
    -- up 推荐 / down 避雷
    vote       TEXT    NOT NULL CHECK (vote IN ('up', 'down')),
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    PRIMARY KEY (dish_id, user_id)
);

-- -------------------------------------------------------------
-- photos：现场相册
--
-- 与评价图片是两套东西：
--   评价图片跟着评价走，评价隐藏后一起消失，属于个人表达的上下文。
--   本表是场所的公共图库，回答「在哪、卖什么、多少钱、长什么样」。
--
-- kind 按主体区分：
--   canteen  平面图 floorplan、环境 env、位置 location、出品 dish
--   stall    菜单 menu、位置 location、环境 env、出品 dish
--   dish     菜品实拍 dish
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS photos (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    target_type TEXT    NOT NULL CHECK (target_type IN ('canteen', 'stall', 'dish')),
    target_id   INTEGER NOT NULL,
    -- 冗余层级，便于按食堂或窗口一次性取图，也保证级联删除
    canteen_id  INTEGER NOT NULL REFERENCES canteens (id) ON DELETE CASCADE,
    stall_id    INTEGER NULL REFERENCES stalls (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL
                CHECK (kind IN ('floorplan', 'menu', 'location', 'env', 'dish')),
    url         TEXT    NOT NULL,
    width       INTEGER NOT NULL DEFAULT 0,
    height      INTEGER NOT NULL DEFAULT 0,
    uploader_id TEXT    NOT NULL DEFAULT '',
    -- admin 为运营上传，user 为学生上传
    source      TEXT    NOT NULL DEFAULT 'user'
                CHECK (source IN ('admin', 'user')),
    status      TEXT    NOT NULL DEFAULT 'published'
                CHECK (status IN ('published', 'hidden')),
    created_at  TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_photos_target
    ON photos (target_type, target_id, kind, status, id DESC);
CREATE INDEX IF NOT EXISTS idx_photos_canteen
    ON photos (canteen_id, status, id DESC);
CREATE INDEX IF NOT EXISTS idx_photos_stall
    ON photos (stall_id, status, id DESC);

-- -------------------------------------------------------------
-- reviews：三级评价
--
-- 一条评价只针对一个主体：食堂、窗口或菜品。
-- target_type 与 target_id 声明主体，canteen_id / stall_id / dish_id
-- 记录该主体在层级中的位置，用于级联删除与按层过滤：
--
--   target_type=canteen  target_id=canteens.id  stall_id=NULL dish_id=NULL
--   target_type=stall    target_id=stalls.id    dish_id=NULL
--   target_type=dish     target_id=dishes.id
--
-- 冗余层级列让「查某食堂下全部评价（含窗口与菜品）」变成一次索引扫描，
-- 不必逐级 join，也让 ON DELETE CASCADE 能正确清理。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS reviews (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    target_type        TEXT    NOT NULL
                       CHECK (target_type IN ('canteen', 'stall', 'dish')),
    target_id          INTEGER NOT NULL,
    canteen_id         INTEGER NOT NULL
                       REFERENCES canteens (id) ON DELETE CASCADE,
    stall_id           INTEGER NULL
                       REFERENCES stalls (id) ON DELETE CASCADE,
    dish_id            INTEGER NULL
                       REFERENCES dishes (id) ON DELETE CASCADE,
    user_id            TEXT    NOT NULL,
    user_nickname      TEXT    NOT NULL DEFAULT '',
    rating             INTEGER NOT NULL CHECK (rating BETWEEN 1 AND 5),
    tags               TEXT    NOT NULL DEFAULT '[]',
    content            TEXT    NOT NULL DEFAULT '',
    images             TEXT    NOT NULL DEFAULT '[]',
    -- 这顿实际花费，单位：分。0 表示未填写，不计入人均
    amount             INTEGER NOT NULL DEFAULT 0 CHECK (amount >= 0),
    sync_forum_post_id TEXT    NOT NULL DEFAULT '',
    status             TEXT    NOT NULL DEFAULT 'published'
                       CHECK (status IN ('published', 'hidden', 'pending_review')),
    -- 1 表示该用户对此主体的最新有效评价，只有它计入评分。
    -- 旧评价保留为 0，仍然展示，标为「第 N 次评价」。
    is_current         INTEGER NOT NULL DEFAULT 1
                       CHECK (is_current IN (0, 1)),
    -- 该用户对此主体的第几次评价，写入时确定，不随折叠变化
    user_seq           INTEGER NOT NULL DEFAULT 1 CHECK (user_seq >= 1),
    -- 点赞数，冗余自 review_likes，避免每次列表都聚合
    like_count         INTEGER NOT NULL DEFAULT 0 CHECK (like_count >= 0),
    created_at         TEXT    NOT NULL
);

-- 聚合与主体时间线的主索引
CREATE INDEX IF NOT EXISTS idx_reviews_target
    ON reviews (target_type, target_id, status, is_current, created_at DESC);
-- 按层过滤：某食堂、某窗口、某菜品下的全部评价
CREATE INDEX IF NOT EXISTS idx_reviews_canteen
    ON reviews (canteen_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_reviews_stall
    ON reviews (stall_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_reviews_dish
    ON reviews (dish_id, status, created_at DESC);
-- 追评折叠：按用户与主体定位旧评价
CREATE INDEX IF NOT EXISTS idx_reviews_user_target
    ON reviews (user_id, target_type, target_id, created_at DESC);

CREATE VIEW IF NOT EXISTS v_effective_reviews AS
SELECT *
FROM reviews
WHERE status = 'published'
  AND is_current = 1;

-- -------------------------------------------------------------
-- review_likes：评价点赞
--
-- 用途是让被折叠的历史评价有机会重新露出：
-- 同一作者对该主体的旧评价默认折叠，但点赞数够高时展开。
-- 一人一条评价只能点一次，取消即删除。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS review_likes (
    review_id  INTEGER NOT NULL REFERENCES reviews (id) ON DELETE CASCADE,
    user_id    TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    PRIMARY KEY (review_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_review_likes_user
    ON review_likes (user_id, review_id);

-- -------------------------------------------------------------
-- corrections：学生众包建档与纠错
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS corrections (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    -- stall / dish
    target_type      TEXT    NOT NULL
                     CHECK (target_type IN ('stall', 'dish')),
    -- 新建申请时为 0
    target_id        INTEGER NOT NULL DEFAULT 0,
    -- create / price_change / closed / boss_changed
    action_type      TEXT    NOT NULL
                     CHECK (action_type IN ('create', 'price_change', 'closed', 'boss_changed')),
    -- 差异化字段，按 action_type 解析
    payload          TEXT    NOT NULL DEFAULT '{}',
    reporter_user_id TEXT    NOT NULL,
    -- pending / approved / rejected
    status           TEXT    NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'approved', 'rejected')),
    -- 审核人（后台管理员标识），无需注册为用户
    reviewer         TEXT    NOT NULL DEFAULT '',
    review_note      TEXT    NOT NULL DEFAULT '',
    reviewed_at      TEXT    NOT NULL DEFAULT '',
    created_at       TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_corrections_status
    ON corrections (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_corrections_target
    ON corrections (target_type, target_id, created_at DESC);

-- -------------------------------------------------------------
-- clients：允许访问本 API 的客户端身份
--
-- kind 决定校验方式：
--   web        浏览器客户端。secret 无法保密，因此只校验 origin，
--              由 IP 限流与来源白名单兜底。secret 留空。
--   app/forum  非浏览器客户端。必须用 secret 对请求签名，
--              签名覆盖 method、path、时间戳、nonce 与请求体摘要。
--
-- secret 明文存储：HMAC 校验需要原始密钥，哈希后无法验签。
-- 数据库文件本身需要按凭据对待，不要提交到版本库。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS clients (
    id              TEXT PRIMARY KEY,
    name            TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('web', 'app', 'forum')),
    secret          TEXT    NOT NULL DEFAULT '',
    -- JSON 数组，web 客户端允许的来源，空表示不校验来源
    allowed_origins TEXT    NOT NULL DEFAULT '[]',
    rate_per_min    INTEGER NOT NULL DEFAULT 120 CHECK (rate_per_min > 0),
    status          TEXT    NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'disabled')),
    created_at      TEXT    NOT NULL,
    last_seen_at    TEXT    NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_clients_status ON clients (status);

-- -------------------------------------------------------------
-- 一次性票据（WebView 免登）去重表
--   票据本身由 Auth 服务签发并校验，这里只记录已消费的
--   ticket 摘要，防止网络重放。
-- -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS consumed_tickets (
    ticket_hash TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL,
    consumed_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_consumed_tickets_time
    ON consumed_tickets (consumed_at);
