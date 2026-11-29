package main

import (
	"bufio"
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

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

const legacyDefaultJWTSecret = "meituan-novel-admin-hmac-secret-2026"

// loadOptionalDotEnvFiles 按优先级静默加载本地非冲突扩展配置（例如万邦采集、模型绘图兜底配置），绝不在日志打印任何配置值。
func loadOptionalDotEnvFiles(paths ...string) {
	blockedKeys := map[string]struct{}{
		"PORT":                      {},
		"HOSTNAME":                  {},
		"NODE_ENV":                  {},
		"DATABASE_URL":              {},
		"LOCAL_ACCESS_TOKEN":        {},
		"ADMIN_ACCESS_TOKEN":        {},
		"BEIKE_ADMIN_USERNAME":      {},
		"BEIKE_ADMIN_PASSWORD_HASH": {},
		"BEIKE_RELAY_SECRET":        {},
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		loadedCount := 0
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			key, rawVal, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			if _, blocked := blockedKeys[key]; blocked {
				continue
			}
			val := strings.TrimSpace(rawVal)
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			}
			if val == "" || strings.TrimSpace(os.Getenv(key)) != "" {
				continue
			}
			if setErr := os.Setenv(key, val); setErr == nil {
				loadedCount++
			}
		}
		_ = f.Close()
		if loadedCount > 0 {
			log.Printf("已从 %s 载入 %d 项非冲突扩展环境配置", p, loadedCount)
		}
	}
}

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

func firstExistingDir(candidates ...string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return ""
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP 服务监听地址")
	dbPath := flag.String("db", "", "SQLite 数据库文件路径（未设置 DATABASE_URL 时生效，默认自动沿用已有库）")
	databaseURLFlag := flag.String("database-url", "", "PostgreSQL 连接串（也可通过环境变量 DATABASE_URL 配置）")
	staticDir := flag.String("static", "", "前端打包产物目录（可选）")
	flag.Parse()

	loadOptionalDotEnvFiles("../creator/.env", "./creator/.env", "../yuntu/.env", "./yuntu/.env", "../.env", "./.env")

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

	resolvedStaticDir := strings.TrimSpace(*staticDir)
	if resolvedStaticDir == "" {
		resolvedStaticDir = firstExistingDir("../admin-web/dist", "./admin-web/dist", "../dist", "./dist")
	}
	srv := server.New(st, jwtSecret, resolvedStaticDir)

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
	var rootHandler http.Handler = srv.Handler()
	if yErr != nil {
		log.Printf("警告：创作引擎嵌入式运行时初始化失败（管理平台主服务将继续运行）: %v", yErr)
	} else {
		yuntuBridge.SetRuntime(yuntuRT)
		srv.SetYuntuHook(yuntuBridge)
		// 分流入口先执行共享网关，管理端内层通过请求上下文跳过同一层限流。
		rootHandler = server.HostSwitchHandler(rootHandler, yuntuRT.Handler)
		log.Printf("贝壳AGI 创作引擎嵌入式运行时已就绪（数据目录: %s）", yuntuDataDir)
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           rootHandler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      180 * time.Second,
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
