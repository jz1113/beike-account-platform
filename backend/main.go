package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

//go:embed schema.sql
var schema embed.FS
var db *pgxpool.Pool
var dataDir string
var wake = make(chan struct{}, 1)

type User struct {
	ID        int64  `json:"id"`
	OrgID     int64  `json:"org_id"`
	GroupID   *int64 `json:"group_id"`
	Username  string `json:"username"`
	Nickname  string `json:"nickname"`
	Role      string `json:"role"`
	CanImport bool   `json:"can_import"`
	Active    bool   `json:"active"`
	OrgName   string `json:"org_name"`
	OrgKind   string `json:"org_kind"`
	CSRF      string `json:"csrf,omitempty"`
}

// global 表示贝壳端高级管理员，可跨机构访问。
func (u User) global() bool { return u.Role == RoleSuperAdmin }

// manage 表示可管理用户的角色。
func (u User) manage() bool { return u.Role == RoleSuperAdmin || u.Role == RoleOrgAdmin }
func token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func hash(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e error) {
	code := 500
	msg := "操作失败，请重试"
	switch {
	case errors.Is(e, pgx.ErrNoRows):
		code = 404
		msg = "记录不存在或无权访问"
	case errors.Is(e, errForbidden):
		code = 403
		msg = "没有执行此操作的权限"
	default:
		var b *businessError
		if errors.As(e, &b) {
			code = b.code
			msg = b.message
		} else {
			log.Printf("request failed: %v", e)
		}
	}
	respond(w, code, map[string]any{"error": msg})
}

var errForbidden = errors.New("forbidden")

type businessError struct {
	code    int
	message string
}

func (b *businessError) Error() string { return b.message }
func invalid(s string) error           { return &businessError{422, s} }
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return invalid("请求内容格式错误")
	}
	return nil
}
func transaction(ctx context.Context, u User, fn func(pgx.Tx) error) error {
	tx, e := db.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `SELECT set_config('app.org',$1,true),set_config('app.global',$2,true)`, fmt.Sprint(u.OrgID), fmt.Sprint(u.global()))
	if e != nil {
		return e
	}
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func audit(ctx context.Context, tx pgx.Tx, u User, action string, detail any) error {
	_, e := tx.Exec(ctx, `INSERT INTO audit_logs(org_id,actor_id,action,detail) VALUES($1,$2,$3,$4)`, u.OrgID, u.ID, action, detail)
	return e
}

type handler func(http.ResponseWriter, *http.Request, User) error

func secured(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, e := r.Cookie(sessionCookieName())
		if e != nil {
			respond(w, 401, map[string]string{"error": "请先登录"})
			return
		}
		var u User
		e = db.QueryRow(r.Context(), `SELECT u.id,u.org_id,u.group_id,u.username,u.nickname,u.role,u.can_import,u.active,o.name,o.kind,s.csrf FROM sessions s JOIN users u ON u.id=s.user_id JOIN organizations o ON o.id=u.org_id WHERE token_hash=$1 AND s.expires_at>now() AND u.active AND o.active`, hash(cookie.Value)).Scan(&u.ID, &u.OrgID, &u.GroupID, &u.Username, &u.Nickname, &u.Role, &u.CanImport, &u.Active, &u.OrgName, &u.OrgKind, &u.CSRF)
		if e != nil {
			respond(w, 401, map[string]string{"error": "登录已失效，请重新登录"})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CSRF-Token") != u.CSRF {
			fail(w, errForbidden)
			return
		}
		if e = h(w, r, u); e != nil {
			fail(w, e)
		}
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dataDir = os.Getenv("DATA_DIR")
	if dataDir == "" {
		log.Fatal("DATA_DIR required")
	}
	if e := initialize(ctx); e != nil {
		log.Fatal(e)
	}
	cfg, e := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal("database configuration invalid")
	}
	cfg.MaxConns = 12
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "120000"
	db, e = pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		log.Fatal("database unavailable")
	}
	defer db.Close()
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"status": "ok", "version": "1.0.0"})
	})
	m.HandleFunc("POST /api/login", login)
	m.HandleFunc("GET /api/me", secured(func(w http.ResponseWriter, r *http.Request, u User) error { respond(w, 200, u); return nil }))
	m.HandleFunc("POST /api/logout", secured(logout))
	m.HandleFunc("PUT /api/password", secured(password))
	m.HandleFunc("PUT /api/profile", secured(saveProfile))
	m.HandleFunc("GET /api/history-accounts", secured(historyAccounts))
	m.HandleFunc("GET /api/history-valid.xlsx", secured(historyValidDownload))
	m.HandleFunc("GET /api/history-template.xlsx", secured(historyTemplate))
	m.HandleFunc("GET /api/organizations", secured(organizations))
	m.HandleFunc("POST /api/organizations", secured(saveOrganization))
	m.HandleFunc("PUT /api/organizations/{id}", secured(saveOrganization))
	m.HandleFunc("GET /api/groups", secured(groups))
	m.HandleFunc("POST /api/groups", secured(saveGroup))
	m.HandleFunc("PUT /api/groups/{id}", secured(saveGroup))
	m.HandleFunc("DELETE /api/groups/{id}", secured(deleteGroup))
	m.HandleFunc("DELETE /api/organizations/{id}", secured(deleteOrganization))
	m.HandleFunc("GET /api/users", secured(users))
	m.HandleFunc("POST /api/users", secured(saveUser))
	m.HandleFunc("PUT /api/users/{id}", secured(saveUser))
	m.HandleFunc("GET /api/settings", secured(settings))
	m.HandleFunc("PUT /api/settings", secured(saveSettings))
	m.HandleFunc("POST /api/imports", secured(upload))
	m.HandleFunc("GET /api/imports", secured(imports))
	m.HandleFunc("GET /api/imports/{id}", secured(importStatus))
	m.HandleFunc("POST /api/imports/{id}/retry", secured(retryImport))
	m.HandleFunc("GET /api/imports/{id}/rows", secured(importRows))
	m.HandleFunc("GET /api/accounts", secured(accounts))
	m.HandleFunc("GET /api/accounts.xlsx", secured(accountsDownload))
	m.HandleFunc("PUT /api/accounts/{id}/customer-rating", secured(saveCustomerRating))
	m.HandleFunc("GET /api/accounts/{id}/customer-rating/history", secured(customerRatingHistory))
	m.HandleFunc("GET /api/reviews", secured(reviewQueue))
	m.HandleFunc("GET /api/reviews/filters", secured(reviewFilterOptions))
	m.HandleFunc("POST /api/reviews/batch", secured(batchReview))
	m.HandleFunc("POST /api/accounts/{id}/review", secured(reviewAccount))
	m.HandleFunc("GET /api/review-logs", secured(reviewLogs))
	m.HandleFunc("GET /api/review-logs.xlsx", secured(reviewLogsDownload))
	m.HandleFunc("GET /api/dashboard", secured(dashboard))
	m.HandleFunc("POST /api/exports", secured(createExport))
	m.HandleFunc("GET /api/exports", secured(exports))
	m.HandleFunc("GET /api/exports/{id}/file", secured(exportFile))
	m.HandleFunc("POST /api/exports/{id}/confirm", secured(confirmExport))
	m.HandleFunc("GET /api/rejections.xlsx", secured(rejections))
	m.HandleFunc("GET /api/audit", secured(logs))
	m.HandleFunc("POST /api/admin/reset", secured(adminReset))
	m.HandleFunc("GET /api/distribution-template.xlsx", secured(distributionTemplate))
	m.HandleFunc("POST /api/distribution/match", secured(distributionMatch))
	m.HandleFunc("POST /api/distribution/confirm", secured(distributionConfirm))
	m.HandleFunc("GET /api/distribution/batches", secured(distributionBatches))
	m.HandleFunc("GET /api/distribution/batches/{id}", secured(distributionBatchDetail))
	m.HandleFunc("POST /api/distribution/export", secured(distributionExport))
	go worker(ctx)
	server := &http.Server{Addr: os.Getenv("ADDR"), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" && r.Method != "HEAD" {
			origin := r.Header.Get("Origin")
			if !allowedOrigin(origin) {
				fail(w, errForbidden)
				return
			}
		}
		limit := int64(1 << 20)
		if r.URL.Path == "/api/imports" || strings.HasPrefix(r.URL.Path, "/api/distribution") {
			limit = 64 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		m.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		server.Shutdown(c)
	}()
	log.Println("Fresh Beike API listening on", server.Addr)
	if e = server.ListenAndServe(); e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
func initialize(ctx context.Context) error {
	dsn := os.Getenv("OWNER_DATABASE_URL")
	parsed, e := url.Parse(dsn)
	if e != nil {
		return e
	}
	databaseName := strings.TrimPrefix(parsed.Path, "/")
	if databaseName == "" {
		return errors.New("database name required")
	}
	parsed.Path = "/postgres"
	conn, e := pgx.Connect(ctx, parsed.String())
	if e != nil {
		return errors.New("new database is not running; run scripts/setup.py")
	}
	var exists bool
	conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, databaseName).Scan(&exists)
	if !exists {
		if _, e = conn.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{databaseName}.Sanitize()); e != nil {
			return e
		}
	}
	conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='beike_app')`).Scan(&exists)
	if !exists {
		pw := os.Getenv("APP_PASSWORD")
		if len(pw) != 48 || strings.Trim(pw, "0123456789abcdef") != "" {
			return errors.New("APP_PASSWORD must be 48 hex chars")
		}
		if _, e = conn.Exec(ctx, `CREATE ROLE beike_app LOGIN PASSWORD '`+pw+`'`); e != nil {
			return e
		}
	}
	conn.Close(ctx)
	conn, e = pgx.Connect(ctx, dsn)
	if e != nil {
		return e
	}
	defer conn.Close(ctx)
	sql, _ := schema.ReadFile("schema.sql")
	if _, e = conn.Exec(ctx, string(sql)); e != nil {
		return e
	}
	var n int
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); e != nil {
		return e
	}
	if n == 0 {
		tx, e := conn.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(ctx)
		var id int64
		if e = tx.QueryRow(ctx, `INSERT INTO organizations(name,kind) VALUES('贝壳','BEIKE') RETURNING id`).Scan(&id); e != nil {
			return e
		}
		pw := os.Getenv("ADMIN_PASSWORD")
		if pw == "" {
			pw = "123456"
		}
		if len(pw) < 6 {
			return errors.New("ADMIN_PASSWORD must be at least 6 characters")
		}
		h, e := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO users(org_id,username,nickname,password_hash,role,can_import) VALUES($1,'admin','系统管理员',$2,'SUPER_ADMIN',true)`, id, string(h)); e != nil {
			return e
		}
		if os.Getenv("SEED_SAMPLE_ORGS") == "true" {
			for _, name := range []string{"供应商机构一", "供应商机构二"} {
				if _, e = tx.Exec(ctx, `INSERT INTO organizations(name,kind) VALUES($1,'SUPPLIER')`, name); e != nil {
					return e
				}
			}
		}
		if e = tx.Commit(ctx); e != nil {
			return e
		}
	}
	return nil
}
