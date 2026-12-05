# 高校食堂点评与避雷系统

面向校内的食堂窗口点评服务。后端为单个 Go 静态二进制，数据库为单文件 SQLite，前端构建产物通过 `embed` 打进同一二进制。前端优先适配手机，桌面端居中限宽 600 像素。

支持的三种访问形态：

1. 独立 Web 访问。
2. 校园 App 内嵌 WebView，通过一次性 `ticket` 静默登录。
3. RESTful API，供 App 原生首页卡片与校园论坛短代码渲染。

## 目录结构

```
canteen-review/
├── assets.go                    前端资源 embed（必须位于项目根）
├── cmd/server/main.go           进程入口：配置、迁移、HTTP 服务、优雅退出
├── internal/
│   ├── api/                     HTTP 层
│   │   ├── router.go            路由与全局中间件
│   │   ├── response.go          统一响应格式
│   │   ├── handler_auth.go      OAuth 登录、回调、ticket 免登
│   │   ├── handler_stall.go     食堂与窗口查询、批量卡片、随机推荐
│   │   ├── handler_review.go    评价读写、菜品投票
│   │   ├── handler_correction.go 众包纠错
│   │   ├── handler_admin.go     后台审核接口
│   │   ├── handler_upload.go    预签名签发
│   │   ├── handler_dev.go       仅开发环境的登录旁路
│   │   ├── presign.go           S3 SigV4 查询参数签名
│   │   └── forum.go             论坛 webhook 异步同步
│   ├── auth/
│   │   ├── jwt.go               HS256 签发与校验、昵称脱敏
│   │   ├── oauth.go             Authorization Code + PKCE、ticket 核验
│   │   └── middleware.go        鉴权中间件
│   ├── cache/ttl.go             批量卡片短缓存
│   ├── config/config.go         环境变量
│   ├── db/
│   │   ├── db.go                连接、PRAGMA、迁移
│   │   └── schema.sql           建表语句（唯一真源）
│   ├── model/model.go           对外数据结构
│   └── store/                   数据访问与业务规则
│       ├── rating.go            加权评分、标签聚合
│       ├── review.go            评价写入、追评折叠
│       ├── stall.go             窗口查询与批量读取
│       ├── dish.go              菜品与投票
│       ├── correction.go        纠错与审核
│       └── user.go              用户缓存、ticket 去重、示例数据
├── web/                         Vue 3 + Vite + Tailwind
│   └── src/
│       ├── views/               首页、食堂页、窗口详情、登录过渡
│       ├── components/          卡片、相册、灯箱、评分分布、评价抽屉、各类浮层
│       ├── stores/              鉴权与元数据状态
│       └── utils/               格式化、图片压缩、上传
├── deploy/backup.sh             SQLite 热备份
├── Dockerfile
└── Makefile
```

## 快速开始

前置条件：Go 1.23、Node.js 20 或以上。

```bash
make web            # 安装前端依赖并构建到 web/dist
make run            # 启动，监听 :8080
```

首次启动会建表，并在库为空时写入 3 个示例食堂与 6 个示例窗口。示例数据只在 `canteens` 表为空时写入。

打开 `http://localhost:8080` 查看页面。开发模式下可以用 `POST /api/auth/dev-login` 获取测试令牌：

```bash
curl -X POST http://localhost:8080/api/auth/dev-login \
  -H 'X-Client-Id: web' \
  -H 'Content-Type: application/json' \
  -H 'X-Dev-Secret: devpass' \
  -d '{"user_id":"test-001","nickname":"2023210101"}'
```

该接口只在 `APP_ENV=dev` 且 `DEV_LOGIN_SECRET` 非空、且请求来自本机时存在，其他情况下返回 404。

### 启用访问控制

默认 `CLIENT_AUTH_MODE=auto`，`clients` 表为空时接口对所有人开放。建好客户端后重启服务，会自动转为严格校验：

```bash
./canteen client add -id web -kind web -name "网页版" -origins "http://localhost:8080"
```

之后所有接口调用都需要带客户端标识。命令行调用还需要模拟浏览器上下文，否则会被浏览器校验拦下：

```bash
curl http://localhost:8080/api/stalls \
  -H 'X-Client-Id: web' \
  -H 'User-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64)' \
  -H 'Sec-Fetch-Site: same-origin'
```

前端在构建时通过 `VITE_CLIENT_ID` 注入这个标识，默认值为 `web`。浏览器发出的请求会自动携带 `Sec-Fetch-Site` 与完整的 User-Agent，不需要额外处理。

## 配置

全部配置来自环境变量，完整清单见 `.env.example`。以下为影响启动行为的项：

| 变量 | 必需 | 说明 |
| --- | --- | --- |
| `JWT_SECRET` | 是 | 本系统 JWT 签名密钥，长度不小于 32 字节 |
| `DB_PATH` | 否 | 默认 `data/canteen.db`，目录不存在时自动创建 |
| `FRONTEND_URL` | 否 | 登录回调后的跳转前缀，以 `https://` 开头时 cookie 自动加 `Secure` |
| `OAUTH_CLIENT_ID` | 否 | 非空时启用登录与免登，缺少配套地址会导致启动失败 |
| `S3_BUCKET` | 否 | 非空时启用图片上传，缺少配套密钥会导致启动失败 |
| `FORUM_WEBHOOK_URL` | 否 | 与 `FORUM_INTERNAL_SECRET` 同时存在时才启用论坛同步 |
| `ADMIN_TOKEN` | 否 | 后台审核接口令牌，留空时后台接口返回 503 |
| `CLIENT_AUTH_MODE` | 否 | `off` `auto` `strict`，默认 `auto`。见“客户端身份校验” |
| `TRUST_PROXY` | 否 | 部署在反向代理之后时设为 `true`，限流才按真实来源 IP 统计 |

`OAUTH_CLIENT_ID` 与 `S3_BUCKET` 留空时服务仍可启动，对应能力在调用时返回 503，前端会自动隐藏入口。这是为了让只读页面可以先行部署。

## 与统一认证服务的契约

本服务作为 OAuth2 客户端接入自建认证服务，使用 Authorization Code 加 PKCE。

### 授权码流程

1. 浏览器访问 `GET /api/auth/login`，服务端生成 `state` 与 `code_verifier`，跳转到认证服务的授权端点，携带 `code_challenge` 与 `code_challenge_method=S256`。
2. 认证服务回调 `GET /api/auth/callback?code=...&state=...`。
3. 服务端校验 `state`（一次性，10 分钟有效），用 `code` 与 `code_verifier` 向 `OAUTH_TOKEN_URL` 换取 `access_token`。
4. 服务端携带 `access_token` 请求 `OAUTH_USERINFO_URL`，读取用户标识。
5. 签发本系统 JWT，重定向到 `FRONTEND_URL/#/auth?token=...`，同时写入 `HttpOnly` cookie。

### 用户信息响应格式

服务端兼容平铺与 `{"data": {...}}` 两种包裹。字段按以下顺序取第一个非空值：

| 用途 | 候选字段 |
| --- | --- |
| 用户标识 | `user_id` `userId` `sub` `uid` `id` `student_id` `studentId` |
| 昵称 | `nickname` `nick` `name` `display_name` `displayName` `preferred_username` |

用户标识必须全局唯一，且不得是学号明文。昵称会在入库前脱敏：纯数字或长度超过 10 的按学号处理，保留前 2 位与后 2 位；其他保留首字符。前台不出现学号，后台可以通过用户标识追溯。

### WebView 免登

App 在打开 WebView 之前向认证服务申请一次性票据，然后把页面地址拼成 `https://<站点>/?ticket=<票据>#/`。前端加载后立即调用：

```
POST /api/auth/webview-ticket
Content-Type: application/json

{"ticket": "..."}
```

服务端向 `OAUTH_TICKET_URL` 发送以下请求核验票据：

```
POST <OAUTH_TICKET_URL>
Content-Type: application/json

{"ticket":"...","client_id":"...","client_secret":"..."}
```

成功响应为 `{"user_id":"...","nickname":"..."}`，允许包在 `data` 内。核验通过后，服务端把票据的 SHA-256 指纹写入 `consumed_tickets` 表，主键冲突即判定为重放并返回 409。票据本身不落库。

返回格式：

```json
{
  "token": "...",
  "expires_in": 604800,
  "user": { "nickname": "20**01" }
}
```

前端把 `token` 写入 `localStorage`，随后从地址栏移除 `ticket` 参数，避免刷新页面时重复消费。

## API

所有接口返回 JSON。需要登录的接口接受 `Authorization: Bearer <token>` 或 cookie `canteen_token`。

| 方法 | 路径 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/health` | 否 | 健康检查，含数据库连通性 |
| GET | `/api/meta` | 否 | 校区、食堂、标签分组、功能开关 |
| GET | `/api/canteens` | 否 | 食堂列表，可选 `campus` |
| GET | `/api/canteens/{id}` | 否 | 食堂详情与它的窗口列表 |
| GET | `/api/canteens/{id}/reviews` | 可选 | 食堂评价列表 |
| POST | `/api/canteens/{id}/reviews` | 是 | 提交食堂评价 |
| GET | `/api/canteens/{id}/my-review` | 是 | 我对该食堂的评价 |
| GET | `/api/stalls` | 否 | 窗口分页列表，支持 `canteen_id` `campus` `q` `status` `sort` `page` `page_size` |
| GET | `/api/stalls/batch` | 否 | 批量卡片，`ids=101,102`，响应带 30 秒缓存 |
| GET | `/api/stalls/{id}` | 可选 | 窗口详情，同时返回菜品与我的评价 |
| GET | `/api/stalls/{id}/dishes` | 否 | 菜品列表 |
| GET | `/api/stalls/{id}/reviews` | 可选 | 窗口评价列表，`filter` 取 `latest` `best` `worst` `with_image` |
| POST | `/api/dishes/{id}/reviews` | 是 | 提交菜品评价 |
| GET | `/api/dishes/{id}/reviews` | 可选 | 菜品评价列表 |
| GET | `/api/dishes/{id}/my-review` | 是 | 我对该菜品的评价 |
| GET | `/api/photos` | 否 | 场所相册，`target_type` `target_id` `kind` |
| GET | `/api/photos/review-images` | 否 | 评价图片聚合，不复制数据 |
| POST | `/api/photos` | 是 | 登记一张已直传的图片 |
| DELETE | `/api/photos/{id}` | 是 | 删除自己上传的图片 |
| GET | `/api/stalls/{id}/my-review` | 是 | 我在该窗口的当前评价 |
| POST | `/api/stalls/{id}/dishes` | 是 | 补录菜品，用于红黑榜 |
| POST | `/api/dishes/{id}/vote` | 是 | 菜品推荐或避雷，`{"vote":"up"}` |
| GET | `/api/random` | 否 | 随机窗口，可选 `canteen_id` |
| POST | `/api/corrections` | 是 | 提交纠错或新建窗口申请 |
| GET | `/api/corrections/mine` | 是 | 我提交的纠错及处理结果 |
| POST | `/api/upload/presign` | 是 | 获取直传地址 |
| GET | `/api/auth/me` | 是 | 当前登录状态 |
| POST | `/api/auth/logout` | 否 | 清除 cookie |
| GET | `/api/admin/corrections` | 后台令牌 | 纠错列表 |
| POST | `/api/admin/corrections/{id}/review` | 后台令牌 | 审核，`{"approve":true,"note":""}` |
| POST | `/api/reviews/{id}/like` | 是 | 点赞评价，重复调用不叠加 |
| DELETE | `/api/reviews/{id}/like` | 是 | 取消点赞 |
| POST | `/api/admin/reviews/{id}/status` | 后台令牌 | 修改评价状态 |

后台接口使用 `X-Admin-Token` 头，不走学生账号体系。

| 方法 | 路径 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| GET | `/api/admin/clients` | 后台令牌 | 客户端列表，不返回密钥明文 |
| POST | `/api/admin/clients` | 后台令牌 | 创建客户端，密钥仅返回一次 |
| POST | `/api/admin/clients/{id}/status` | 后台令牌 | 启用或停用，立即生效 |

## 客户端身份校验

用于限制“哪些客户端有权调用本 API”。它不是完整的反盗用方案，能力边界见本节末尾。

### 三种模式

| 模式 | 行为 |
| --- | --- |
| `off` | 不校验，任何请求都可访问 |
| `auto` | 启动时若 `clients` 表为空则按 `off` 运行，否则按 `strict` |
| `strict` | 强制校验，缺少合法身份一律拒绝 |

默认 `auto`，目的是让首次部署不至于因为没建客户端而整体不可用。启动日志会打印当前生效模式。

### 两类客户端

| 类型 | 校验方式 | 适用场景 |
| --- | --- | --- |
| `web` | 只校验 `Origin` / `Referer` 是否在白名单 | 自家网页、论坛前端 |
| `app` `forum` | 必须对请求签名 | 移动端、服务端到服务端调用 |

`web` 类型不校验签名的原因：浏览器无法保管密钥，密钥写在前端代码里等同于公开。因此 `web` 类型只能阻止其他站点在浏览器里跨站调用，无法阻止 `curl` 或自建客户端。

真正需要保密的是 `app` 与 `forum` 类型的 `secret`，它们不下发给浏览器。

### 浏览器上下文校验

`web` 类型在来源白名单之外，再做两道检查，由 `WEB_STRICT_BROWSER_CHECK` 控制（默认开启）：

| 检查 | 规则 | 挡住什么 |
| --- | --- | --- |
| User-Agent | 必须含 `Mozilla`，且不含 `curl/`、`python-requests`、`Go-http-client`、`node-fetch`、`axios/`、`scrapy/` 等脚本标识 | 命令行与脚本客户端 |
| `Sec-Fetch-Site` | 必须是 `same-origin`、`same-site` 或 `none`，缺失或 `cross-site` 一律拒绝 | 伪造请求头的非浏览器客户端 |

`Sec-Fetch-Site` 由浏览器自己添加，JavaScript 无法设置或伪造。命令行工具不带这个头，也只能写成 `cross-site`，两种都会被拒绝。这是当前对 Web 端最有效的一道门槛。

关闭 `WEB_STRICT_BROWSER_CHECK` 后只保留 User-Agent 检查，适用于内嵌 WebView 版本过旧、不发送 `Sec-Fetch-*` 的场景。Chromium 76 与 Safari 16.4 之后均支持该头。

命令行测试接口时，请使用 `app` 类型客户端加签名，或临时关闭该开关：

```bash
WEB_STRICT_BROWSER_CHECK=false ./canteen
```

### 创建客户端

```bash
# 自家网页：限定来源域名
./canteen client add -id web -kind web -name "网页版" \
  -origins "https://canteen.example.edu.cn"

# 移动端：生成密钥，只显示一次
./canteen client add -id app-android -kind app -name "安卓客户端"

# 校园论坛前端：仍属浏览器环境，用 web 类型并限定论坛域名
./canteen client add -id forum -kind web -name "论坛美食版" \
  -origins "https://bbs.example.edu.cn"

# 查看、停用、恢复、换密钥
./canteen client list
./canteen client disable app-android
./canteen client enable app-android
./canteen client rotate app-android
```

子命令直接操作 `DB_PATH` 指向的数据库，不需要 `JWT_SECRET`。多实例部署时，停用操作只影响当前数据库所在的实例，各实例共享同一个库文件时立即一致。

### 签名算法

`app` 与 `forum` 类型必须携带四个请求头：

```
X-Client-Id: app-android
X-Timestamp: 1796425812
X-Nonce: 9f2c...（每次请求唯一）
X-Signature: <hex>
```

待签字符串，各部分以换行分隔：

```
METHOD
RequestURI（含查询串，保持原始顺序）
X-Timestamp（Unix 秒）
X-Nonce
hex(sha256(body))
```

签名值为 `hex(HMAC-SHA256(secret, 待签字符串))`。

校验规则：

1. `X-Timestamp` 与服务器时间相差不得超过 300 秒。
2. `X-Nonce` 在 300 秒窗口内不可重复，重复即判定为重放。
3. 签名用常量时间比较，避免逐字节探测。

请求体参与签名，签名校验过程会把请求体读入内存（上限 2 MB）后再复原，业务处理不受影响。

### 放行名单

以下路径不参与客户端校验：

- `/api/health`：监控探活。
- `/api/auth/login` 与 `/api/auth/callback`：浏览器整页跳转，无法携带自定义请求头。
- `/api/admin/*`：由 `X-Admin-Token` 独立保护。
- 非 `/api/` 路径：前端静态资源。

### 限流

| 维度 | 额度 | 范围 |
| --- | --- | --- |
| 来源 IP 读请求 | 240 次/分钟 | 所有 `/api/*`，`/api/health` 除外 |
| 来源 IP 写请求 | 30 次/分钟 | 所有 `POST` 且需要登录的接口 |
| 单用户评价 | 10 条/小时 | 提交评价 |
| 单用户菜品补录 | 10 条/小时 | 补录菜品 |

超限返回 429，并带 `Retry-After` 头。计数保存在内存，进程重启后清零。

`TRUST_PROXY` 未开启时，来源地址取 TCP 连接对端地址。开启后读取 `X-Real-IP`，其次取 `X-Forwarded-For` 的最后一段。只有在反向代理确实会覆盖这两个头时才能开启，否则可以被伪造。

### 能力边界

必须明确：只要 Web 版是公开的，API 就一定能被第三方模拟。浏览器的开发者工具能看到全部请求地址、参数与返回结构，`web` 客户端的标识与来源白名单都是公开信息。

当前的校验能做到：

1. 阻止其他站点在你的用户浏览器里跨站调用接口。
2. 拒绝命令行工具与脚本运行时直接调用 `web` 客户端：它们不带 `Sec-Fetch-Site`，User-Agent 也不含 `Mozilla`。
3. 让 `app` 与 `forum` 客户端必须持有密钥才能调用，密钥泄露后可以单点撤销与轮换。
4. 按来源限流，降低被高频拉取的影响。
5. 记录每个客户端最近访问时间，便于排查异常。

做不到：

1. 阻止他人用无头浏览器完整模拟。Puppeteer、Playwright 这类工具会发送正确的 `Sec-Fetch-Site` 与浏览器 User-Agent，检查全部通过。区别只在于成本：需要启动浏览器进程、维持会话、遵守每分钟 240 次的读限额，无法用几十行脚本完成。
2. 防止前端代码被逆向。签名逻辑、接口参数都在打包后的 JavaScript 里。
3. 阻止已完整模拟的客户端复用公开可读的数据。

因此这套机制的作用是提高成本与可追溯性，不是封闭。要实现真正的客户端封闭，需要设备完整性证明，例如 Android 的 Play Integrity 与 iOS 的 App Attest，或把 Web 端改为服务端渲染从而不暴露 JSON 接口。这些属于后续阶段。

### 提交评价请求体

```json
{
  "rating": 5,
  "tags": ["分量足", "好吃"],
  "content": "水煮肉片给得挺多",
  "images": ["https://img.example.edu.cn/reviews/2026/12/05/ab12.jpg"],
  "amount": 1500,
  "sync_to_forum": true
}
```

`amount` 是这顿实际花费，单位为分，`0` 表示不填。填了就必须落在 100 到 50000 之间（1 元到 500 元）。该字段只参与窗口人均的计算，不影响评分。

主体不在请求体里传，由路径决定：`/api/canteens/{id}/reviews`、`/api/stalls/{id}/reviews`、`/api/dishes/{id}/reviews`。

约束：`rating` 为 1 到 5；`tags` 最多 6 个；`content` 不超过 `MAX_CONTENT_RUNES`；`images` 不超过 `MAX_IMAGES` 且必须以 `S3_PUBLIC_BASE` 开头，防止写入外部图床链接。

正文命中手机号或引流关键词时，状态写为 `pending_review`，不进入公开时间线。

### 菜品补录

红黑榜依赖菜品数据，因此允许登录用户在评价时顺手补录，不经过人工审核。风险由三点控制：

1. 同一窗口下菜名唯一（`uq_dishes_name`），重复提交返回 409。
2. 每人每小时最多 10 条，超出返回 429。计数在内存中，进程重启后归零。
3. 后台可以把菜品状态改为 `discontinued` 下架，下架菜品不进入红黑榜与搜索结果。

```json
{"name": "水煮肉片", "price": 1500}
```

`name` 为 1 到 20 字，`price` 单位为分，取值 0 到 10000。返回 `{"dish": {...}}`。

菜品创建与评价是两个独立动作：先建菜品，再通过 `POST /api/dishes/{id}/reviews` 给它打分。窗口页的“补充一道菜”负责前者，菜品卡片上的“评这道菜”负责后者。

## 三级评价模型

评价主体分三级，各自独立统计，互不折算：

| 层级 | 评价对象 | 评价维度 | 页面上评的是 |
| --- | --- | --- | --- |
| `canteen` | 食堂 | 环境、拥挤、价格水平、管理 | 座位够不够、卫生怎么样、吵不吵 |
| `stall` | 窗口 | 口味、分量、价格、服务 | 这个档口整体值不值得来 |
| `dish` | 菜品 | 味道、值不值、复购 | 这道菜本身好不好吃 |

三级分开而不是合并，原因是维度不重叠：食堂的环境分无法从窗口评价推导，菜品的口味分也无法从窗口整体分还原。如果只做窗口一级，用户能看到的只有“这家窗口 4.2 分”，却无法知道是哪道菜拖低了分数。

实现上是一张多态表加冗余层级列：

```
target_type  target_id          canteen_id  stall_id  dish_id
canteen      canteens.id        同 target   NULL      NULL
stall        stalls.id          所属食堂    同 target NULL
dish         dishes.id          所属窗口的食堂 所属窗口 同 target
```

冗余列的用途是让“查某食堂下全部评价（含窗口与菜品）”变成一次索引扫描，同时保住 `ON DELETE CASCADE`。

写入时先解析主体在层级中的位置，校验主键存在，再折叠旧评价、插入新记录、重算该主体聚合，全部在同一事务内完成。

## 评分算法

三个层级都用贝叶斯平均，权重上加时间衰减：

```
score = (Σ w_i · r_i + m · C) / (Σ w_i + m)
w_i   = 0.5 ^ (ageDays_i / 180)
```

先验票数 `m` 按层级递减：

| 层级 | m | 单条 1 星的得分 | 说明 |
| --- | --- | --- | --- |
| 食堂 | 8 | 约 3.67 | 样本多，需要更强压制 |
| 窗口 | 5 | 约 3.50 | 常规样本量 |
| 菜品 | 2 | 约 3.00 | 天然稀疏，先验必须轻 |

菜品用 2 的原因：一个菜品一学期可能只有三五条评价，如果沿用 5，新菜会长期显示接近全局均值的分数，用户无法区分好坏，红黑榜失去意义。

其余规则：

- `C` 取同层级其他主体的平均分，计算时排除自身，避免第一条评价把自己的分数当先验。该层级没有其他评价时取 4.0。
- 半衰期 180 天。换老板或菜品调整后，历史高分不会长期支撑排名。
- 无有效评价时 `rating_score` 为 0，前端显示“暂无评分”。
- `review_count` 统计有效评价的人数，即 `is_current = 1` 的记录数。同一用户多次追评只算一人，不参与衰减。`top_tags` 取出现次数最多的 3 个标签，同频按字典序，保证结果可复现。
- 聚合字段在每次评价写入或状态变更的同一事务内重算，不接受手工写入。

## 现场相册

与评价图片是两套数据，职责不同：

| | 归属 | 生命周期 | 回答的问题 |
| --- | --- | --- | --- |
| 场所相册 `photos` | 食堂、窗口、菜品 | 独立，管理员可维护 | 在哪、卖什么、多少钱、长什么样 |
| 评价图片 `reviews.images` | 单条评价 | 评价隐藏或删除后一并消失 | 这顿饭实际什么样 |

评价图片不会被抽出来汇进相册。窗口页的“全部实拍”只是查询聚合（`/api/photos/review-images`），点开能回到原评价，数据不复制。

### 分类

| 主体 | 允许的分类 |
| --- | --- |
| 食堂 | `floorplan` 平面图、`env` 环境、`location` 位置、`dish` 出品 |
| 窗口 | `menu` 菜单、`location` 位置、`env` 环境、`dish` 出品 |
| 菜品 | `dish` 实拍 |

平面图只有食堂有，菜单只有窗口有，这两类是这个场景最刚需的信息：几楼几号、价格多少。

### 上传流程

前端压缩 → `POST /api/upload/presign` 取直传地址 → 浏览器 `PUT` 到对象存储 → `POST /api/photos` 登记。应用服务器只处理 URL，不接触图片字节。

约束：

1. 每人每小时最多 30 张，超出返回 429。
2. URL 必须以 `S3_PUBLIC_BASE` 开头，防止外部图床链接。
3. 默认先发后审，`status` 为 `published`，后台可置 `hidden`。
4. 删除为软删除，保留上传者信息便于追溯。

### 封面优先级

窗口封面依次取：相册里的出品图、环境图、菜单图、位置图，都没有才回退到最新一条带图评价的首图。

菜品没有独立上传主图时，第一张实拍会自动写入 `dishes.image_url`。

## 人均价格

窗口的 `avg_price` 由用户上报的金额计算，不再是静态值：

1. 评价时可选填 `amount`（这顿花多少，单位分），`0` 表示不填。
2. 同一窗口下带金额的有效评价至少 3 条时，`avg_price` 更新为这些金额的中位数，`avg_price_sample` 记录参与计算的条数。
3. 不足 3 条时保留建档时填写的价格，`avg_price_sample` 为 0。

用中位数而不用平均值：一个人点一份 90 元的菜就能把平均值拉高，中位数对极端值不敏感。样本阈值设为 3 同理，两三个人不足以代表整个窗口的价格水平。

前端在价格旁显示“12 人上报”，只有 `avg_price_sample` 大于 0 时出现，用户能区分这是人工填的还是大家报的。

菜品单价仍由纠错审核修改，评价里的 `amount` 不会直接改 `dishes.price`，避免单条评价篡改价格。

## 追评链

同一用户对同一主体可以多次评价。旧评价不删除、不覆盖，而是保留在同一条链上，
按时间倒序排列，只有最新一条计入评分。

一条链的结构：

| 字段 | 含义 |
| --- | --- |
| `user_seq` | 该用户对此主体的第几次评价，写入时确定，隐藏后也不回收 |
| `is_current` | 是否为当前计入评分的那一条，同一用户同一主体恒为 1 条 |
| `like_count` | 点赞数，用于决定旧评价是否折叠 |
| `liked_by_me` | 当前登录用户是否已点赞 |

折叠以「用户 + 主体」为单位，跨层级互不影响。给窗口打分不会折叠同一用户对食堂或菜品的评价。

### 当前版本与折叠

`is_current` 不存在多处写入口，统一由 `syncCurrent` 重建：先把该用户对该主体的标记清零，
再把最新一条 `status = 'published'` 的记录置为 1。因此三种情况共用同一套逻辑：

1. 写入已发布评价：新评价接替。
2. 写入待审核评价：不影响已有评价，用户的评分不会因为一条待审内容消失。
3. 隐藏或恢复：隐藏当前评价后，上一条已发布评价自动接替；没有可接替的则退出统计。

### 展示规则

- 当前评价始终展开，标注「第 N 次评价」，`N` 为 `user_seq`。
- 历史评价默认折叠，显示为「展开 N 条先前记录」。
- 点赞达到 3 条的历史评价不再折叠，标「点赞较多」。
  这个门槛只在前端 `ReviewThread.vue`，不影响接口返回。

### 频率上限

按「用户 + 主体」统计，不跨主体共享额度：

| 窗口 | 上限 | 超出后 |
| --- | --- | --- |
| 24 小时 | 2 条 | 保存为 `pending_review`，转人工核实 |
| 7 天 | 10 条 | 同上 |

超出不直接拒绝，原因是拒绝会丢掉用户刚写完的内容，误伤的代价高于放过。
真正的硬上限仍是 HTTP 层的每小时 10 条，那层返回 429。

待审核记录同样占用额度，否则可以靠反复触发审核绕过限制。

### 点赞

点赞只影响展示，不参与评分：

```
POST   /api/reviews/{id}/like
DELETE /api/reviews/{id}/like
```

`(review_id, user_id)` 为主键，重复点赞不叠加；不允许给自己的评价点赞。
计数以明细表实时回写 `reviews.like_count`，不做累加，避免并发漂移。

## 评价列表的返回结构

`GET /api/stalls/{id}/reviews` 与另外两个主体的同类接口按作者分组返回，
分页单位是作者而不是单条记录。按记录分页会把同一个人的追评切到两页，前端拼不出完整的链。

```json
{
  "items": [
    {
      "nickname": "20**01",
      "is_mine": false,
      "items": [
        { "user_seq": 2, "rating": 5, "is_current": true, "like_count": 0 },
        { "user_seq": 1, "rating": 3, "is_current": false, "like_count": 3 }
      ]
    }
  ],
  "total": 12,
  "review_total": 19,
  "page": 1,
  "page_size": 10
}
```

`total` 是参与评价的人数，`review_total` 是评价条数。前端展示用人数，判断是否还有更多用组数。

服务端分组而不是下发用户 ID，避免前台匿名被跨主体串联。

## 论坛联动

### 短代码渲染

论坛前端遇到 `[canteen_stall:1042]` 时调用 `GET /api/stalls/batch?ids=1042`，用返回的 `rating_score` `review_count` `avg_price` `status` `top_tags` 渲染卡片。该接口允许匿名访问，响应头 `Cache-Control: public, max-age=30`，并在进程内做 30 秒缓存。

### 评价同步

用户在评价抽屉中勾选同步后，服务端在主评价保存成功之后再发起同步，超时 2 秒：

```
POST <FORUM_WEBHOOK_URL>
Content-Type: application/json
X-Internal-Secret: <FORUM_INTERNAL_SECRET>

{
  "title": "【食堂点评】第一食堂 1F 川味小炒",
  "content": "评分：5 星\n标签：分量足 好吃\n\n水煮肉片给得挺多\n\n[canteen_stall:1]",
  "stall_id": 1,
  "review_id": 12,
  "rating": 5,
  "tags": ["分量足", "好吃"],
  "images": [],
  "author_nickname": "20**01",
  "source_url": "https://.../#/stall/1"
}
```

论坛返回 `{"post_id": 123}`（允许包在 `data` 内），服务端把帖子 ID 写回 `sync_forum_post_id`。超时、非 2xx、响应缺少 `post_id` 都只记录日志，不影响评价本身。

## 设计令牌

颜色与字号都收敛成了令牌，定义在 `web/src/style.css` 的 `:root` 与 `web/tailwind.config.js`。

### 颜色

颜色以 RGB 三元组存放，Tailwind 用 `rgb(var(--x) / <alpha-value>)` 引用，因此 `bg-card/95` 这类透明度修饰符照常可用。

| 变量 | 用途 |
| --- | --- |
| `--canvas` `--card` `--line` | 页面底色、卡片底色、描边 |
| `--brand` `--brand-light` `--brand-dark` | 主品牌色及其浅深变体 |
| `--warn` `--warn-light` | 警示与避雷标签 |
| `--star` | 评分星 |
| `--inverse` `--on-inverse` | 反色块与其上文字，用于选中态胶囊、浮层按钮、轻提示 |
| `--slate-50` 到 `--slate-950` | 接管 Tailwind 默认中性色阶 |

`--inverse` 这一组是必需的。此前选中态写成 `bg-slate-800 text-white`，浅色下是深底白字，深色下 `slate-800` 变浅、`white` 不变，直接变成白底白字。

### 字号

九档刻度，覆盖 Tailwind 默认值：

| 类名 | 字号 | 典型用途 |
| --- | --- | --- |
| `text-2xs` | 10px | 角标、计数 |
| `text-xs` | 11px | 时间、次要说明 |
| `text-sm` | 12px | 标签、辅助信息 |
| `text-base` | 13px | 正文默认 |
| `text-md` | 14px | 卡片标题、输入框 |
| `text-lg` | 16px | 区块标题 |
| `text-xl` | 20px | 页面标题 |
| `text-2xl` | 22px | 大标题 |
| `text-3xl` | 26px | 评分数字 |

改造前有 11 种字号，全部写成 `text-[12px]` 这类任意值，共 140 处。现在全部走语义类，不再新增任意值。

### 换主题与深色模式

只覆盖 `:root` 变量即可，不需要改组件：

```css
:root {
  --canvas: 17 24 39;
  --card: 30 41 59;
  --line: 51 65 85;
  --slate-700: 226 232 240;   /* 深色下反转中性色阶 */
  --slate-800: 241 245 249;
  --inverse: 226 232 240;
  --on-inverse: 15 23 42;
}
```

中性色阶在深色下需要反向映射，因为 `text-slate-700` 的语义是"主要文字"，不是"第 700 号灰"。

已知遗留：品牌色按钮上的 `text-white` 未改成 `text-on-brand`，深色下亮绿底配白字对比度偏低，功能上可读但不够理想。

## 并发与数据库

启动时执行以下配置：

```
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA busy_timeout=5000;
PRAGMA foreign_keys=ON;
```

连接池上限设为 1。原因是 `synchronous`、`foreign_keys`、`busy_timeout` 都是连接级设置，只有连接唯一时才能保证每条语句都运行在已配置的连接上。代价是读写串行，收益是不出现 `SQLITE_BUSY`，且事务内的聚合重算与写入必然一致。

迁移只使用 `IF NOT EXISTS` 语句，可重复执行。`internal/db/schema.sql` 是建表语句的唯一真源，通过 `embed` 打进二进制。

## 部署

### 单二进制

```bash
make build
export JWT_SECRET="$(openssl rand -base64 48)"
export DB_PATH=/var/lib/canteen/canteen.db
./bin/canteen
```

`bin/canteen` 包含前端资源，部署时不需要额外的静态文件目录。

### systemd

```ini
[Unit]
Description=Canteen Review
After=network.target

[Service]
User=canteen
WorkingDirectory=/opt/canteen
EnvironmentFile=/etc/canteen/env
ExecStart=/opt/canteen/canteen
Restart=on-failure
RestartSec=3
# 数据库目录需要可写
ReadWritePaths=/var/lib/canteen

[Install]
WantedBy=multi-user.target
```

### 容器

```bash
docker build -t canteen-review:latest .

docker run -d --name canteen \
  -p 8080:8080 \
  -v /var/lib/canteen:/data \
  --env-file /etc/canteen/env \
  canteen-review:latest
```

容器内数据库路径固定为 `/data/canteen.db`，必须挂载卷。

### 备份

`VACUUM INTO` 在 WAL 模式下产生一致性快照，无需停服：

```bash
sqlite3 /data/canteen.db "PRAGMA wal_checkpoint(TRUNCATE); VACUUM INTO '/backup/canteen-$(date -u +%Y%m%dT%H%M%SZ).db';"
```

仓库内脚本封装了压缩与保留策略：

```bash
DB_PATH=/var/lib/canteen/canteen.db BACKUP_DIR=/var/backups/canteen ./deploy/backup.sh
```

定时执行，每天凌晨 3 点，保留 14 天：

```
0 3 * * * DB_PATH=/var/lib/canteen/canteen.db BACKUP_DIR=/var/backups/canteen KEEP_DAYS=14 /opt/canteen/deploy/backup.sh >> /var/log/canteen-backup.log 2>&1
```

容器部署时从宿主机执行：

```bash
docker exec canteen sh -c \
  "sqlite3 /data/canteen.db \"PRAGMA wal_checkpoint(TRUNCATE); VACUUM INTO '/backup/canteen-\$(date -u +%Y%m%dT%H%M%SZ).db';\"" \
  && docker cp canteen:/backup/. /var/backups/canteen/
```

恢复时停止服务，把备份文件放回 `DB_PATH`，并删除同目录下的 `-wal` 与 `-shm` 文件。

## 已知边界

1. 单连接池意味着写操作会与读操作串行。评价量达到每日万级时，需要改为读连接池加写连接单例。
2. 批量卡片缓存在进程内，多实例部署时各实例独立过期，最多出现 30 秒不一致。
3. 图片删除不做回收。对象存储需要配置生命周期规则，或用后台任务比对 `reviews.images` 清理孤儿对象。
4. 后台审核接口只有单一静态令牌，没有操作日志。多人协作审核前需要补审计表。
