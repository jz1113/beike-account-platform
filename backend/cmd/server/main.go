package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	loadOptionalDotEnvFiles("../creator/.env", "./creator/.env", "../yuntu/.env", "./yuntu/.env", "../.env", "./.env")
	addr := flag.String("addr", envDefault("SERVER_ADDR", ":8080"), "HTTP 服务监听地址")
	dbPath := flag.String("db", envDefault("DB_PATH", ""), "SQLite 数据库文件路径（未设置 DATABASE_URL 时生效，默认自动沿用已有库）")
	databaseURLFlag := flag.String("database-url", "", "PostgreSQL 连接串（也可通过环境变量 DATABASE_URL 配置）")
	staticDir := flag.String("static", envDefault("STATIC_DIR", ""), "前端打包产物目录（可选）")
	flag.Parse()

	cfg := store.RuntimeConfig(*dbPath, *databaseURLFlag)
	resolvedDBPath, dataDir := cfg.DBPath, cfg.DataDir
	maxOpenConns := 0
	if raw := strings.TrimSpace(os.Getenv("DB_MAX_OPEN_CONNS")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			maxOpenConns = n
		}
	}

	jwtBaseDir := resolvedDBPath
	if dataDir != "" {
		jwtBaseDir = filepath.Join(dataDir, "beike_aigc.db")
	}
	jwtSecret := resolveJWTSecret(jwtBaseDir)

	cfg.MaxOpenConns = maxOpenConns
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()
	if st.Dialect() == store.DialectPostgres {
		log.Printf("数据存储引擎已启用 PostgreSQL 云数据库（支持高并发连接池与行级锁）")
	} else if strings.EqualFold(strings.TrimSpace(os.Getenv("BEIKE_ENV")), "production") {
		log.Printf("提示：当前使用 SQLite 本地库；若遇数百人以上高并发写入，建议配置 DATABASE_URL 切换至 PostgreSQL")
	}

	resolvedStaticDir := strings.TrimSpace(*staticDir)
	if resolvedStaticDir == "" {
		resolvedStaticDir = firstExistingDir("../admin-web/dist", "./admin-web/dist", "../dist", "./dist")
	}
	srv := server.New(st, jwtSecret, resolvedStaticDir)
	srv.EnsureBuiltinCenterSkills()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 创作引擎数据目录仍固定沿用 yuntu 子目录，保障既有本地与线上数据零迁移丢失
	yuntuDataDir := filepath.Join(filepath.Dir(resolvedDBPath), "yuntu")
	if dataDir != "" {
		yuntuDataDir = filepath.Join(dataDir, "yuntu")
	}
	yuntuStaticDir := strings.TrimSpace(os.Getenv("CREATOR_STATIC_DIR"))
	if yuntuStaticDir == "" {
		yuntuStaticDir = strings.TrimSpace(os.Getenv("YUNTU_STATIC_DIR"))
	}
	if yuntuStaticDir == "" {
		yuntuStaticDir = firstExistingDir(
			"../creator/tools/build/ui",
			"./creator/tools/build/ui",
			"../yuntu/tools/build/ui",
			"./yuntu/tools/build/ui",
		)
	}
	envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
	if envMode == "" {
		envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	}
	yuntuBridge := server.NewYuntuBridge(srv)
	yuntuRT, yErr := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
		DataDir:        yuntuDataDir,
		StaticDir:      yuntuStaticDir,
		RelaySecretKey: jwtSecret,
		Enterprise:     yuntuBridge,
		Production:     envMode == "production",
	})
	if yErr != nil {
		log.Fatalf("统一平台启动失败，创作引擎未就绪: %v", yErr)
	}
	yuntuBridge.SetRuntime(yuntuRT)
	srv.SetYuntuHook(yuntuBridge)
	rootHandler := server.HostSwitchHandler(srv.Handler(), yuntuRT.Handler)
	log.Printf("贝壳AGI 创作引擎嵌入式运行时已就绪（数据目录: %s）", yuntuDataDir)

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           rootHandler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       300 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	srv.StartBackgroundServices(ctx)

	go func() {
		log.Printf("贝壳AGI（双域融合后端）已启动，监听地址: http://127.0.0.1%s", *addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("收到退出信号，正在优雅关闭 HTTP 服务、云图引擎与数据库连接...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP 服务关闭超时: %v", err)
	}
	if yuntuRT != nil {
		if err := yuntuRT.Shutdown(shutdownCtx); err != nil {
			log.Printf("云图引擎关闭异常: %v", err)
		}
	}
}
