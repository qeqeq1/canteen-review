.PHONY: help web build run test fmt docker backup clean

help:
	@echo "make web     安装前端依赖并构建到 web/dist"
	@echo "make build   构建单二进制到 bin/canteen"
	@echo "make run     本地启动（开发模式，需先 make web）"
	@echo "make test    运行全部单元测试"
	@echo "make docker  构建容器镜像"
	@echo "make backup  立即执行一次数据库热备份"

web:
	cd web && npm ci --no-audit --no-fund && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/canteen ./cmd/server

# 开发启动：暴露 dev-login 方便本地调页面
run:
	APP_ENV=dev \
	DEV_LOGIN_SECRET=devpass \
	JWT_SECRET=dev-secret-key-for-local-testing-0123456789 \
	FRONTEND_URL=http://localhost:8080 \
	go run ./cmd/server

test:
	go test ./... -count=1

fmt:
	gofmt -w cmd internal *.go

docker:
	docker build -t canteen-review:latest .

backup:
	./deploy/backup.sh

clean:
	rm -rf bin web/dist/assets
