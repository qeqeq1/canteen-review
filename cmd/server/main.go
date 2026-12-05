package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	assets "canteen"
	"canteen/internal/api"
	"canteen/internal/config"
	"canteen/internal/db"
	"canteen/internal/store"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	// 客户端管理子命令，不启动 HTTP 服务
	if len(os.Args) > 1 && os.Args[1] == "client" {
		runClientCommand(os.Args[2:])
		return
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}

	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("数据库初始化失败: %v", err)
	}
	defer conn.Close()

	if err := db.Migrate(conn); err != nil {
		log.Fatalf("建表失败: %v", err)
	}

	st := store.New(conn)
	if err := st.EnsureCanteenSeed(context.Background()); err != nil {
		log.Printf("写入示例数据失败: %v", err)
	}

	static, err := fs.Sub(assets.FS, "web/dist")
	if err != nil {
		log.Fatalf("加载前端资源失败: %v", err)
	}

	srv := api.New(cfg, st, static)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// 每小时清理过期的免登票据
	stopJanitor := startJanitor(st)
	defer stopJanitor()

	go func() {
		log.Printf("服务已启动 %s，数据库 %s", cfg.Addr, cfg.DBPath)
		log.Printf("客户端校验模式: %s", srv.ClientMode())
		if !cfg.OAuthEnabled() {
			log.Printf("警告: 未配置 OAUTH_CLIENT_ID，登录与免登接口不可用")
		}
		if !cfg.UploadEnabled() {
			log.Printf("警告: 未配置 S3_BUCKET，图片上传不可用")
		}
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("监听失败: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("收到退出信号，开始优雅关闭")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("关闭超时: %v", err)
	}
	log.Println("已退出")
}

func startJanitor(st *store.Store) func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if n, err := st.PurgeExpiredTickets(ctx); err != nil {
					log.Printf("清理票据失败: %v", err)
				} else if n > 0 {
					log.Printf("清理过期票据 %d 条", n)
				}
			}
		}
	}()
	return cancel
}

// ---------- 客户端管理子命令 ----------

func runClientCommand(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法: canteen client <add|list|enable|disable|rotate> [参数]")
		os.Exit(2)
	}

	// 子命令只操作数据库，不读取 JWT_SECRET 等运行期配置
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "data/canteen.db"
	}
	conn, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		log.Fatalf("建表失败: %v", err)
	}
	st := store.New(conn)
	ctx := context.Background()

	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("client add", flag.ExitOnError)
		id := fs.String("id", "", "客户端标识，例如 app-android")
		name := fs.String("name", "", "显示名称")
		kind := fs.String("kind", "app", "类型：web、app 或 forum")
		origins := fs.String("origins", "", "web 类型允许的来源，逗号分隔")
		rate := fs.Int("rate", 120, "每分钟请求上限")
		fs.Parse(args[1:])

		if strings.TrimSpace(*id) == "" {
			fmt.Fprintln(os.Stderr, "缺少 -id")
			os.Exit(2)
		}

		var originList []string
		for _, o := range strings.Split(*origins, ",") {
			if o = strings.TrimSpace(o); o != "" {
				originList = append(originList, o)
			}
		}

		secret := ""
		if *kind != "web" {
			b := make([]byte, 32)
			if _, err := rand.Read(b); err != nil {
				log.Fatalf("生成密钥失败: %v", err)
			}
			secret = hex.EncodeToString(b)
		}

		err := st.CreateClient(ctx, &store.Client{
			ID:             *id,
			Name:           *name,
			Kind:           *kind,
			Secret:         secret,
			AllowedOrigins: originList,
			RatePerMin:     *rate,
		})
		if err != nil {
			log.Fatalf("创建失败: %v", err)
		}

		fmt.Printf("已创建客户端\n  id:   %s\n  kind: %s\n", *id, *kind)
		if secret != "" {
			fmt.Printf("  secret: %s\n\n请立即保存，之后无法再次查看。\n", secret)
		} else {
			fmt.Println("\nweb 类型不校验签名，请用 -origins 限定来源。")
		}

	case "list":
		list, err := st.ListClients(ctx)
		if err != nil {
			log.Fatalf("查询失败: %v", err)
		}
		if len(list) == 0 {
			fmt.Println("还没有客户端记录，当前 API 对所有请求开放。")
			return
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\t类型\t状态\t每分钟\t最近访问")
		for _, c := range list {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n",
				c.ID, c.Kind, c.Status, c.RatePerMin, orDash(c.LastSeenAt))
		}
		tw.Flush()

	case "enable", "disable":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "缺少客户端 ID")
			os.Exit(2)
		}
		status := "active"
		if args[0] == "disable" {
			status = "disabled"
		}
		if err := st.SetClientStatus(ctx, args[1], status); err != nil {
			log.Fatalf("更新失败: %v", err)
		}
		fmt.Printf("客户端 %s 状态已设为 %s\n", args[1], status)

	case "rotate":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "缺少客户端 ID")
			os.Exit(2)
		}
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			log.Fatalf("生成密钥失败: %v", err)
		}
		secret := hex.EncodeToString(b)
		if err := st.RotateClientSecret(ctx, args[1], secret); err != nil {
			log.Fatalf("更换失败: %v", err)
		}
		fmt.Printf("已更换 %s 的密钥\n  secret: %s\n\n旧密钥立即失效，请更新客户端配置。\n",
			args[1], secret)

	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n", args[0])
		os.Exit(2)
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
