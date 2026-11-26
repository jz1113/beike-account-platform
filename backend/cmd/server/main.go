// 贝壳供应商协作平台后端入口：只负责装配路由与启动服务。
package main

import (
	"beike/migrations"
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"beike/internal/auth"
	"beike/internal/delivery"
	"beike/internal/distribution"
	"beike/internal/highvalue"
	"beike/internal/importjob"
	"beike/internal/importtemplate"
	"beike/internal/org"
	"beike/internal/platform"
	"beike/internal/quarkauth"
	"beike/internal/review"
	"beike/internal/wecom"
)

var buildVersion = "development"
var buildCommit = "local"

func readiness() http.HandlerFunc {
	required, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(required) == 0 {
		panic("missing embedded migrations")
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var schema, worker bool
		err := platform.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM schema_migrations WHERE version=ANY($1::text[])) = cardinality($1::text[]),
			EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid
			WHERE a.datname=current_database() AND a.application_name=$2 AND l.locktype='advisory'
			AND l.database=a.datid AND l.classid=0 AND l.objid=$3 AND l.objsubid=1 AND l.granted)`, required, importjob.WorkerName, importjob.WorkerLockID).Scan(&schema, &worker)
		code := http.StatusOK
		if err != nil || !schema || !worker {
			code = http.StatusServiceUnavailable
		}
		platform.Respond(w, code, map[string]any{"ready": code == http.StatusOK, "database": err == nil, "migrations": schema, "import_worker": worker, "version": buildVersion, "commit": buildCommit})
	}
}

func routes() *http.ServeMux {
	m := http.NewServeMux()
	secured := platform.Secured
	get := func(w http.ResponseWriter, r *http.Request, u platform.User) error {
		platform.Respond(w, 200, u)
		return nil
	}
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		platform.Respond(w, 200, map[string]string{"status": "ok", "version": buildVersion, "commit": buildCommit})
	})

	m.HandleFunc("GET /api/ready", readiness())

	// 登录与个人资料
	m.HandleFunc("POST /api/login", auth.Login)
	m.HandleFunc("GET /api/me", secured(get))
	m.HandleFunc("POST /api/logout", secured(auth.Logout))
	m.HandleFunc("PUT /api/password", secured(auth.Password))
	m.HandleFunc("PUT /api/profile", secured(auth.SaveProfile))
	m.HandleFunc("GET /api/wecom/digest", secured(wecom.Config))
	m.HandleFunc("PUT /api/wecom/digest", secured(wecom.SaveConfig))

	// 机构、群组、用户、设置、日志
	m.HandleFunc("GET /api/organizations", secured(org.Organizations))
	m.HandleFunc("POST /api/organizations", secured(org.SaveOrganization))
	m.HandleFunc("PUT /api/organizations/{id}", secured(org.SaveOrganization))
	m.HandleFunc("DELETE /api/organizations/{id}", secured(org.DeleteOrganization))
	m.HandleFunc("GET /api/groups", secured(org.Groups))
	m.HandleFunc("POST /api/groups", secured(org.SaveGroup))
	m.HandleFunc("PUT /api/groups/{id}", secured(org.SaveGroup))
	m.HandleFunc("DELETE /api/groups/{id}", secured(org.DeleteGroup))
	m.HandleFunc("GET /api/users", secured(org.Users))
	m.HandleFunc("POST /api/users", secured(org.SaveUser))
	m.HandleFunc("PUT /api/users/{id}", secured(org.SaveUser))
	m.HandleFunc("DELETE /api/users/{id}", secured(org.DeleteUser))
	m.HandleFunc("GET /api/settings", secured(org.Settings))
	m.HandleFunc("PUT /api/settings", secured(org.SaveSettings))
	m.HandleFunc("GET /api/audit", secured(org.Logs))
	m.HandleFunc("GET /api/history-accounts", secured(org.HistoryAccounts))

	// 只读查重与导入任务
	m.HandleFunc("POST /api/dedup-check.xlsx", platform.SecuredReadOnly(importjob.CheckDuplicates))
	m.HandleFunc("POST /api/imports/single", secured(importjob.Single))
	m.HandleFunc("POST /api/imports", secured(importjob.Upload))
	m.HandleFunc("GET /api/imports", secured(importjob.List))
	m.HandleFunc("GET /api/imports/{id}", secured(importjob.Status))
	m.HandleFunc("POST /api/imports/{id}/retry", secured(importjob.Retry))
	m.HandleFunc("GET /api/imports/{id}/rows", secured(importjob.Rows))

	// 账号、看板、导出
	m.HandleFunc("GET /api/accounts", secured(delivery.Accounts))
	m.HandleFunc("GET /api/accounts.xlsx", secured(delivery.AccountsDownload))
	m.HandleFunc("GET /api/dashboard", secured(delivery.Dashboard))
	m.HandleFunc("POST /api/exports", secured(delivery.CreateExport))
	m.HandleFunc("GET /api/exports", secured(delivery.Exports))
	m.HandleFunc("GET /api/exports/{id}/file", secured(delivery.ExportFile))
	m.HandleFunc("POST /api/exports/{id}/confirm", secured(delivery.ConfirmExport))
	m.HandleFunc("GET /api/rejections.xlsx", secured(delivery.Rejections))
	m.HandleFunc("GET /api/history-valid.xlsx", secured(delivery.HistoryValidDownload))
	m.HandleFunc("GET /api/history-template.xlsx", secured(delivery.HistoryTemplate))
	m.HandleFunc("GET /api/supplier-template.xlsx", secured(importjob.SupplierTemplate))
	m.HandleFunc("GET /api/import-templates", secured(importtemplate.List))
	m.HandleFunc("GET /api/import-templates/{kind}/download", secured(importtemplate.AdminDownload))
	m.HandleFunc("POST /api/import-templates/{kind}/inspect", secured(importtemplate.Inspect))
	m.HandleFunc("PUT /api/import-templates/{kind}", secured(importtemplate.Publish))

	// 终审
	m.HandleFunc("GET /api/reviews", secured(review.Queue))
	m.HandleFunc("GET /api/reviews/filters", secured(review.FilterOptions))
	m.HandleFunc("POST /api/reviews/batch", secured(review.Batch))
	m.HandleFunc("POST /api/reviews/batch/preview", secured(review.BatchPreview))
	m.HandleFunc("POST /api/accounts/{id}/review", secured(review.Account))
	m.HandleFunc("GET /api/review-logs", secured(review.Logs))
	m.HandleFunc("GET /api/review-logs.xlsx", secured(review.LogsDownload))

	// 客户评级分发与人工修正
	m.HandleFunc("GET /api/distribution-template.xlsx", secured(distribution.Template))
	m.HandleFunc("POST /api/distribution/match", secured(distribution.Match))
	m.HandleFunc("POST /api/distribution/confirm", secured(distribution.Confirm))
	m.HandleFunc("GET /api/distribution/batches", secured(distribution.Batches))
	m.HandleFunc("POST /api/distribution/export", secured(distribution.Export))
	m.HandleFunc("PUT /api/accounts/{id}/customer-rating", secured(distribution.SaveCustomerRating))
	m.HandleFunc("GET /api/accounts/{id}/customer-rating/history", secured(distribution.CustomerRatingHistory))

	// 夸克授权。与提报、客户评级分开发送，避免混用同一套账号状态。
	m.HandleFunc("GET /api/quark/template.xlsx", secured(quarkauth.Template))
	m.HandleFunc("GET /api/quark/customer-template.xlsx", secured(quarkauth.CustomerTemplate))
	m.HandleFunc("POST /api/quark/supplier", secured(quarkauth.SupplierBatch))
	m.HandleFunc("POST /api/quark/supplier/single", secured(quarkauth.SupplierSingle))
	m.HandleFunc("POST /api/quark/customer", secured(quarkauth.CustomerImport))
	m.HandleFunc("GET /api/quark/customer/jobs", secured(quarkauth.CustomerJobs))
	m.HandleFunc("GET /api/quark/customer/jobs/{id}", secured(quarkauth.CustomerJob))
	m.HandleFunc("POST /api/quark/customer/jobs/{id}/retry", secured(quarkauth.RetryCustomerJob))
	m.HandleFunc("GET /api/quark/authorizations", secured(quarkauth.List))
	m.HandleFunc("GET /api/quark/authorizations.xlsx", secured(quarkauth.ExportAuthorizations))
	m.HandleFunc("PUT /api/quark/authorizations/{id}", secured(quarkauth.UpdateAuthorization))
	m.HandleFunc("GET /api/quark/summary", secured(quarkauth.Summary))
	m.HandleFunc("GET /api/quark/authorizations/{id}/events", secured(quarkauth.Events))
	m.HandleFunc("GET /api/quark/authorizations/{id}/screenshot", secured(quarkauth.Screenshot))
	m.HandleFunc("GET /api/quark/confirmations", secured(quarkauth.Confirmations))
	m.HandleFunc("POST /api/quark/confirmations/batch", secured(quarkauth.BatchResolveConfirmations))
	m.HandleFunc("POST /api/quark/confirmations/{id}", secured(quarkauth.ResolveConfirmation))
	m.HandleFunc("GET /api/quark/batches", secured(quarkauth.Batches))
	m.HandleFunc("GET /api/quark/batches/{id}/exceptions.xlsx", secured(quarkauth.Exceptions))
	m.HandleFunc("POST /api/quark/calibrate-high-value", secured(quarkauth.CalibrateHighValue))
	m.HandleFunc("POST /api/quark/calibrate-account-level", secured(quarkauth.CalibrateAccountLevel))
	m.HandleFunc("GET /api/quark/library", secured(quarkauth.LibraryList))
	m.HandleFunc("GET /api/quark/library.xlsx", secured(quarkauth.ExportLibrary))

	// 高价值账号管理（独立专用数据库，支撑导入、下发、收回改派及夸克校准读取）
	m.HandleFunc("GET /api/high-value/template.xlsx", secured(highvalue.Template))
	m.HandleFunc("POST /api/high-value/import", secured(highvalue.Import))
	m.HandleFunc("GET /api/high-value/accounts", secured(highvalue.List))
	m.HandleFunc("GET /api/high-value/accounts.xlsx", secured(highvalue.Export))
	m.HandleFunc("DELETE /api/high-value/accounts/{id}", secured(highvalue.Delete))
	m.HandleFunc("GET /api/high-value/accounts/{id}/events", secured(highvalue.Events))
	m.HandleFunc("POST /api/high-value/assign", secured(highvalue.Assign))
	m.HandleFunc("POST /api/high-value/reclaim", secured(highvalue.Reclaim))
	m.HandleFunc("GET /api/high-value/batches", secured(highvalue.Batches))
	m.HandleFunc("GET /api/high-value/batches/{id}/exceptions.xlsx", secured(highvalue.BatchExceptions))
	return m
}

// withGuards 给所有请求加安全响应头、写请求的 Origin 校验与请求体大小上限。
func withGuards(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" && r.Method != "HEAD" && !platform.AllowedOrigin(r.Header.Get("Origin")) {
			platform.Fail(w, platform.ErrForbidden)
			return
		}
		limit := int64(1 << 20)
		if strings.HasPrefix(r.URL.Path, "/api/import-templates/") {
			limit = 3 << 20
		}
		if r.URL.Path == "/api/imports" || r.URL.Path == "/api/dedup-check.xlsx" || strings.HasPrefix(r.URL.Path, "/api/distribution") || strings.HasPrefix(r.URL.Path, "/api/quark") || strings.HasPrefix(r.URL.Path, "/api/high-value") {
			limit = 64 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "reissue-admin-activation" {
		if err := reissueAdminActivation(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "oss-sign-v4" {
		if err := quarkauth.SignBackupRequest(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		log.Fatal("DATA_DIR required")
	}
	importjob.SetDataDir(dir)
	quarkauth.SetDataDir(dir)
	if e := platform.Initialize(ctx); e != nil {
		log.Fatal(e)
	}
	if e := platform.OpenPool(ctx, os.Getenv("DATABASE_URL")); e != nil {
		log.Fatal(e)
	}
	defer platform.Close()
	go purgeAuth(ctx)

	go quarkauth.CustomerWorker(ctx)
	go importjob.Worker(ctx)
	go wecom.Worker(ctx)
	server := &http.Server{
		Addr:              os.Getenv("ADDR"),
		Handler:           withGuards(routes()),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		c, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		server.Shutdown(c)
	}()
	log.Println("Fresh Beike API listening on", server.Addr)
	if e := server.ListenAndServe(); e != http.ErrServerClosed {
		log.Fatal(e)
	}
}

func purgeAuth(ctx context.Context) {
	run := func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		auth.PurgeExpired(c)
	}
	run()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
