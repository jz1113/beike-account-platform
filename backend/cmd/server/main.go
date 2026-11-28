package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

const legacyDefaultJWTSecret = "meituan-novel-admin-hmac-secret-2026"

func resolveJWTSecret(dbPath string) string {
	envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
	if envMode == "" {
		envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	}
	secret := strings.TrimSpace(os.Getenv("NOVEL_JWT_SECRET"))
	if envMode == "production" {
		if len(secret) < 32 || secret == legacyDefaultJWTSecret {
			log.Fatalf("生产环境启动拒绝：必须通过环境变量 NOVEL_JWT_SECRET 配置至少 32 字符的强随机密钥")
		}
		return secret
	}
	if secret != "" {
		return secret
	}
	secretFile := filepath.Join(filepath.Dir(dbPath), ".jwt_secret")
	if b, err := os.ReadFile(secretFile); err == nil {
		if existing := strings.TrimSpace(string(b)); len(existing) >= 32 {
			return existing
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Fatalf("生成本地随机 JWT 密钥失败: %v", err)
	}
	generated := hex.EncodeToString(buf)
	_ = os.MkdirAll(filepath.Dir(secretFile), 0o755)
	_ = os.WriteFile(secretFile, []byte(generated+"\n"), 0o600)
	return generated
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP 服务监听地址")
	dbPath := flag.String("db", "", "SQLite 数据库文件路径（未设置 DATABASE_URL 时生效，默认自动沿用已有库）")
	databaseURLFlag := flag.String("database-url", "", "PostgreSQL 连接串（也可通过环境变量 DATABASE_URL 配置）")
	staticDir := flag.String("static", "../dist", "前端打包产物目录（可选）")
	flag.Parse()

	dbURL := strings.TrimSpace(*databaseURLFlag)
	if dbURL == "" {
		dbURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	dataDir := strings.TrimSpace(os.Getenv("BEIKE_DATA_DIR"))
	resolvedDBPath := strings.TrimSpace(*dbPath)
	if dataDir == "" && resolvedDBPath == "" {
		envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
		if envMode == "" {
			envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
		}
		if envMode == "production" {
			if stInfo, stErr := os.Stat("/var/lib/beike-aigc"); stErr == nil && stInfo.IsDir() {
				dataDir = "/var/lib/beike-aigc"
			}
		}
	}
	if resolvedDBPath == "" {
		if dataDir != "" {
			resolvedDBPath = store.ResolveDefaultSQLitePath(dataDir)
		} else {
			resolvedDBPath = store.ResolveDefaultSQLitePath("./data")
		}
	}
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

	st, err := store.NewWithConfig(store.Config{
		DBPath:       resolvedDBPath,
		DatabaseURL:  dbURL,
		DataDir:      dataDir,
		MaxOpenConns: maxOpenConns,
	})
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer st.Close()
	if st.Dialect() == store.DialectPostgres {
		log.Printf("数据存储引擎已启用 PostgreSQL 云数据库（支持高并发连接池与行级锁）")
	} else if strings.EqualFold(strings.TrimSpace(os.Getenv("BEIKE_ENV")), "production") {
		log.Printf("提示：当前使用 SQLite 本地库；若遇数百人以上高并发写入，建议配置 DATABASE_URL 切换至 PostgreSQL")
	}

	srv := server.New(st, jwtSecret, *staticDir)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      180 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv.StartBackgroundServices(ctx)

	go func() {
		log.Printf("贝壳AIGC内容管理平台 Go 后端已启动，监听地址: http://127.0.0.1%s", *addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("收到退出信号，正在优雅关闭 HTTP 服务与数据库连接...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP 服务关闭超时: %v", err)
	}
}
