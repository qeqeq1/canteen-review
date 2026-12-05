# ---------- 前端构建 ----------
FROM node:22-alpine AS web
WORKDIR /app/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---------- Go 编译 ----------
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /app/web/dist ./web/dist
# CGO_ENABLED=0 配合 modernc.org/sqlite 得到纯静态二进制
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/canteen ./cmd/server

# ---------- 运行镜像 ----------
# 用 alpine 而不是 distroless：备份需要 sqlite3 命令行
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata sqlite
RUN adduser -D -u 10001 app \
    && mkdir -p /data /backup \
    && chown -R app:app /data /backup

WORKDIR /app
COPY --from=build /out/canteen /app/canteen

USER app
ENV APP_ADDR=:8080 \
    DB_PATH=/data/canteen.db

VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1

ENTRYPOINT ["/app/canteen"]
