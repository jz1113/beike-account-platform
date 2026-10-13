// 贝壳供应商协作平台后端入口：只负责装配路由与启动服务。
package main

import (
	"context"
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
	"beike/internal/importjob"
	"beike/internal/org"
	"beike/internal/platform"
	"beike/internal/review"
	"beike/internal/wecom"
)

func routes() *http.ServeMux {
	m := http.NewServeMux()
	secured := platform.Secured
	get := func(w http.ResponseWriter, r *http.Request, u platform.User) error {
		platform.Respond(w, 200, u)
		return nil
	}
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		platform.Respond(w, 200, map[string]string{"status": "ok", "version": "1.0.0"})
	})

	// 登录与个人资料
	m.HandleFunc("POST /api/login", auth.Login)
	m.HandleFunc("GET /api/me", secured(get))
	m.HandleFunc("POST /api/logout", secured(auth.Logout))
	m.HandleFunc("PUT /api/password", secured(auth.Password))
	m.HandleFunc("PUT /api/profile", secured(auth.SaveProfile))
	m.HandleFunc("GET /api/wecom/digest", secured(wecom.Config))
	m.HandleFunc("PUT /api/wecom/digest", secured(wecom.SaveConfig))
	m.HandleFunc("POST /api/wecom/digest/send", secured(wecom.Send))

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

	// 导入任务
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

	// 终审
	m.HandleFunc("GET /api/reviews", secured(review.Queue))
	m.HandleFunc("GET /api/reviews/filters", secured(review.FilterOptions))
	m.HandleFunc("POST /api/reviews/batch", secured(review.Batch))
	m.HandleFunc("POST /api/accounts/{id}/review", secured(review.Account))
	m.HandleFunc("GET /api/review-logs", secured(review.Logs))
	m.HandleFunc("GET /api/review-logs.xlsx", secured(review.LogsDownload))

	// 客户评级分发与人工修正
	m.HandleFunc("GET /api/distribution-template.xlsx", secured(distribution.Template))
	m.HandleFunc("POST /api/distribution/match", secured(distribution.Match))
	m.HandleFunc("POST /api/distribution/confirm", secured(distribution.Confirm))
	m.HandleFunc("GET /api/distribution/batches", secured(distribution.Batches))
	m.HandleFunc("GET /api/distribution/batches/{id}", secured(distribution.BatchDetail))
	m.HandleFunc("POST /api/distribution/export", secured(distribution.Export))
	m.HandleFunc("PUT /api/accounts/{id}/customer-rating", secured(distribution.SaveCustomerRating))
	m.HandleFunc("GET /api/accounts/{id}/customer-rating/history", secured(distribution.CustomerRatingHistory))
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
		if r.URL.Path == "/api/imports" || strings.HasPrefix(r.URL.Path, "/api/distribution") {
			limit = 64 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		log.Fatal("DATA_DIR required")
	}
	importjob.SetDataDir(dir)
	if e := platform.Initialize(ctx); e != nil {
		log.Fatal(e)
	}
	if e := platform.OpenPool(ctx, os.Getenv("DATABASE_URL")); e != nil {
		log.Fatal(e)
	}
	defer platform.DB.Close()
	go purgeAuth(ctx)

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
