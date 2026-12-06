package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

func main() {
	loadOptionalDotEnvFiles("../creator/.env", "./creator/.env", "../yuntu/.env", "./yuntu/.env", "../.env", "./.env")
	addr := flag.String("addr", envDefault("SERVER_ADDR", ":8080"), "HTTP 服务监听地址")
	dbPath := flag.String("db", envDefault("DB_PATH", ""), "SQLite 数据库文件路径（未设置 DATABASE_URL 时生效，默认自动沿用已有库）")
	databaseURLFlag := flag.String("database-url", "", "PostgreSQL 连接串（也可通过环境变量 DATABASE_URL 配置）")
	staticDir := flag.String("static", envDefault("STATIC_DIR", ""), "前端打包产物目录（可选）")
	syncJdAssetsDir := flag.String("sync-jd-assets", "", "一次性导入指定本机目录中的京东多模态视觉资产包并退出")
	syncJdReplace := flag.Bool("sync-jd-replace", false, "执行 -sync-jd-assets 前是否清空旧视觉资产")
	generateJdSkusFlag := flag.String("generate-jd-skus", "", "按逗号分隔的 jd_sku_pool ID 列表执行完整种草图文自动生成并退出")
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
	if _, snapErr := st.RefreshJdVisualAssetsSnapshot(); snapErr != nil {
		log.Printf("启动刷新京东视觉资产索引快照失败: %v", snapErr)
	}

	if dir := strings.TrimSpace(*syncJdAssetsDir); dir != "" {
		cleanDir := filepath.Clean(dir)
		res, _, syncErr := srv.ImportVisualAssetsFromDir(cleanDir, filepath.Base(cleanDir), *syncJdReplace)
		if syncErr != nil {
			log.Fatalf("同步京东多模态视觉资产库失败: %v", syncErr)
		}
		log.Printf(
			"京东多模态视觉资产库同步完成: purged=%v imported=%v updated=%v skipped=%v total=%v poseCount=%v envCount=%v cardCount=%v snapshot=%v",
			res["purged"], res["imported"], res["updated"], res["skipped"], res["total"], res["poseCount"], res["envCount"], res["cardCount"], res["snapshotPath"],
		)
		return
	}

	if rawIDs := strings.TrimSpace(*generateJdSkusFlag); rawIDs != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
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
			log.Fatalf("批量生成初始化创作引擎失败: %v", yErr)
		}
		yuntuBridge.SetRuntime(yuntuRT)
		srv.SetYuntuHook(yuntuBridge)
		srv.BackfillHistoricalAiTaskLogs(ctx)
		srv.InstallAiTaskBillingObserver()
		shutdownYuntu := func() {
			shutdownCtx, sCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer sCancel()
			if err := yuntuRT.Shutdown(shutdownCtx); err != nil {
				log.Printf("批量模式云图引擎关闭异常: %v", err)
			}
		}
		sem := make(chan struct{}, 8)
		skuSem := make(chan struct{}, 3)
		parts := strings.Split(rawIDs, ",")
		targetIDs := make([]int64, 0, len(parts))
		summaries := make([]map[string]any, 0, len(parts))
		var mu sync.Mutex
		hasFailure := false
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			id, pErr := strconv.ParseInt(p, 10, 64)
			if pErr != nil || id <= 0 {
				log.Printf("无效 SKU ID: %q", p)
				hasFailure = true
				continue
			}
			targetIDs = append(targetIDs, id)
		}
		var wg sync.WaitGroup
		for _, skuID := range targetIDs {
			wg.Add(1)
			go func(id int64) {
				defer wg.Done()
				skuSem <- struct{}{}
				defer func() { <-skuSem }()

				sku, gErr := st.GetJdSkuPoolItem(id)
				if gErr != nil || sku == nil {
					log.Printf("读取 SKU 失败 id=%d err=%v", id, gErr)
					mu.Lock()
					hasFailure = true
					summaries = append(summaries, map[string]any{"skuId": id, "error": "SKU不存在"})
					mu.Unlock()
					return
				}
				res, code, genErr := srv.GenerateOneJdSkuPost(
					ctx,
					*sku,
					server.JdAutoGeneratePostReq{
						SlotIndex: 1,
						Mode:      "single",
						ImageSem:  sem,
					},
					1,
					sku.OrgID,
					sku.OrgName,
					"系统实测",
					"127.0.0.1",
					false,
				)
				itemSummary := map[string]any{
					"skuId": id,
					"code":  code,
				}
				if genErr != nil {
					itemSummary["error"] = genErr.Error()
					mu.Lock()
					hasFailure = true
					mu.Unlock()
				} else if res != nil {
					if contentObj, ok := res["content"].(*model.JdContentItem); ok && contentObj != nil {
						itemSummary["contentId"] = contentObj.ID
						itemSummary["title"] = contentObj.Title
					} else if recipeMap, ok := res["recipe"].(map[string]any); ok {
						itemSummary["contentId"] = recipeMap["contentId"]
					}
					itemSummary["assetRouteMode"] = res["assetRouteMode"]
					itemSummary["imageModel"] = res["imageModel"]
					itemSummary["copywritingModel"] = res["copywritingModel"]
					itemSummary["skipped"] = res["skipped"]
				}
				mu.Lock()
				summaries = append(summaries, itemSummary)
				mu.Unlock()
				log.Printf("SKU %d 生成结果: %+v", id, itemSummary)
			}(skuID)
		}
		wg.Wait()
		if b, mErr := json.MarshalIndent(summaries, "", "  "); mErr == nil {
			log.Printf("批量实测摘要:\n%s", string(b))
		}
		shutdownYuntu()
		if hasFailure {
			os.Exit(1)
		}
		return
	}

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
	rootHandler := withSSEWriteDeadlineExtension(server.HostSwitchHandler(srv.Handler(), yuntuRT.Handler))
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
		listenURL := "http://" + *addr
		if strings.HasPrefix(*addr, ":") {
			listenURL = "http://127.0.0.1" + *addr
		}
		log.Printf("贝壳AGI（双域融合后端）已启动，监听地址: %s", listenURL)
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

const sseWriteDeadlineExtension = 2 * time.Hour

type sseDeadlineResponseWriter struct {
	http.ResponseWriter
	extended bool
}

func (w *sseDeadlineResponseWriter) extendDeadlineIfSSE() {
	if w.extended {
		return
	}
	if strings.Contains(strings.ToLower(w.Header().Get("Content-Type")), "text/event-stream") {
		w.extended = true
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(sseWriteDeadlineExtension))
	}
}

func (w *sseDeadlineResponseWriter) WriteHeader(statusCode int) {
	w.extendDeadlineIfSSE()
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *sseDeadlineResponseWriter) Write(p []byte) (int, error) {
	w.extendDeadlineIfSSE()
	return w.ResponseWriter.Write(p)
}

func (w *sseDeadlineResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *sseDeadlineResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// withSSEWriteDeadlineExtension 为长连接 SSE 流动态放宽 http.Server.WriteTimeout，同时保留普通接口与重定向的 300s 保护。
func withSSEWriteDeadlineExtension(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream") {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(sseWriteDeadlineExtension))
		}
		next.ServeHTTP(&sseDeadlineResponseWriter{ResponseWriter: w}, r)
	})
}
