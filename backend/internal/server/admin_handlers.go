package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
	"meituan-novel-backend/internal/store"
)

type ctxKey string

const (
	claimsKey ctxKey = "auth_claims"
	userKey   ctxKey = "auth_user"
)

var hashedStaticAssetPattern = regexp.MustCompile(`\.[0-9a-f]{8}\.(async\.)?(js|css)$`)

type loginAttemptRecord struct {
	failures    int
	firstFailAt time.Time
	lockedUntil time.Time
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginAttemptRecord
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: make(map[string]*loginAttemptRecord)}
}

func (l *loginLimiter) check(username, ip string) (bool, int) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	keys := []string{"ip:" + ip}
	if uname := strings.ToLower(strings.TrimSpace(username)); uname != "" {
		keys = append(keys, "u:"+uname+"|"+ip)
	}
	for _, k := range keys {
		rec, ok := l.entries[k]
		if !ok {
			continue
		}
		if now.Before(rec.lockedUntil) {
			mins := int(time.Until(rec.lockedUntil).Minutes()) + 1
			if mins < 1 {
				mins = 1
			}
			return false, mins
		}
		if now.Sub(rec.firstFailAt) > 15*time.Minute && rec.lockedUntil.IsZero() {
			delete(l.entries, k)
		}
	}
	return true, 0
}

func (l *loginLimiter) recordFailure(username, ip string) (lockedNow bool) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= 10000 {
		for k, r := range l.entries {
			if now.Sub(r.firstFailAt) > 15*time.Minute && !now.Before(r.lockedUntil) {
				delete(l.entries, k)
			}
		}
		if len(l.entries) >= 10000 {
			for k := range l.entries {
				delete(l.entries, k)
				if len(l.entries) < 8000 {
					break
				}
			}
		}
	}
	bump := func(key string, threshold int) bool {
		rec, ok := l.entries[key]
		if !ok || now.Sub(rec.firstFailAt) > 15*time.Minute {
			rec = &loginAttemptRecord{firstFailAt: now}
			l.entries[key] = rec
		}
		wasLocked := now.Before(rec.lockedUntil)
		rec.failures++
		if rec.failures >= threshold {
			rec.lockedUntil = now.Add(15 * time.Minute)
			return !wasLocked
		}
		return false
	}
	if bump("ip:"+ip, 30) {
		lockedNow = true
	}
	if uname := strings.ToLower(strings.TrimSpace(username)); uname != "" {
		if bump("u:"+uname+"|"+ip, 6) {
			lockedNow = true
		}
	}
	return lockedNow
}

func (l *loginLimiter) clear(username, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if uname := strings.ToLower(strings.TrimSpace(username)); uname != "" {
		delete(l.entries, "u:"+uname+"|"+ip)
	}
}

func (l *loginLimiter) clearUsername(username string) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return
	}
	prefix := "u:" + uname + "|"
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.entries {
		if strings.HasPrefix(k, prefix) {
			delete(l.entries, k)
		}
	}
}

type Server struct {
	store                 *store.Store
	jwtSecret             string
	staticDir             string
	startedAt             time.Time
	limiter               *loginLimiter
	guard                 *securityGuard
	allowedOrigins        map[string]bool
	custJobsMu            sync.RWMutex
	custJobs              map[int64]*quarkCustomerJob
	skillProvisionLocks   sync.Map
	dailyReportMu         sync.Mutex
	dailyReportHTTPClient *http.Client
	yuntuHook             YuntuSyncHook
}

func New(st *store.Store, jwtSecret, staticDir string) *Server {
	origins := map[string]bool{}
	for _, raw := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if v := strings.TrimSpace(raw); v != "" {
			origins[v] = true
		}
	}
	return &Server{
		store:          st,
		jwtSecret:      jwtSecret,
		staticDir:      staticDir,
		startedAt:      time.Now(),
		limiter:        newLoginLimiter(),
		guard:          newSecurityGuard(),
		allowedOrigins: origins,
		custJobs:       make(map[int64]*quarkCustomerJob),
	}
}

type apiReply struct {
	Success      bool        `json:"success"`
	Code         int         `json:"code"`
	Msg          string      `json:"msg"`
	ErrorMessage string      `json:"errorMessage,omitempty"`
	Data         interface{} `json:"data,omitempty"`
}

func writeJSON(w http.ResponseWriter, httpCode int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(httpCode)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOK(w http.ResponseWriter, data interface{}) {
	writeJSON(w, http.StatusOK, apiReply{Success: true, Code: 0, Msg: "ok", Data: data})
}

func writeErr(w http.ResponseWriter, httpCode int, msg string) {
	writeJSON(w, httpCode, apiReply{Success: false, Code: httpCode, Msg: msg, ErrorMessage: msg})
}

func decodeJSON(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(dst)
}

func getClaims(r *http.Request) *auth.Claims {
	if v, ok := r.Context().Value(claimsKey).(*auth.Claims); ok {
		return v
	}
	return nil
}

func getCurrentUser(r *http.Request) *model.User {
	if v, ok := r.Context().Value(userKey).(*model.User); ok {
		return v
	}
	return nil
}

func extractClientIP(r *http.Request) string {
	remoteHost := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(remoteHost); err == nil && host != "" {
		remoteHost = host
	}
	// 仅当直连来源为本机回环或内网可信反代时，才读取反代透传的真实客户端 IP，防止公网直连伪造请求头绕过限流
	if ip := net.ParseIP(remoteHost); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" && net.ParseIP(xri) != nil {
			return xri
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.TrimSpace(parts[i])
				if cand != "" && net.ParseIP(cand) != nil {
					return cand
				}
			}
		}
	}
	return remoteHost
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if strings.ContainsRune(r.URL.Path, 0) || strings.ContainsRune(r.URL.RawQuery, 0) || len(r.URL.RawQuery) > 4096 {
			writeErr(w, http.StatusBadRequest, "请求路径或参数异常，已被安全网关拒绝")
			return
		}

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if len(s.allowedOrigins) > 0 {
			if origin != "" && s.allowedOrigins[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
		} else if origin != "" && !isProductionEnv() {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else if !isProductionEnv() {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		clientIP := extractClientIP(r)
		if !s.checkRequestRateLimits(w, r, clientIP) {
			return
		}

		next.ServeHTTP(w, r)
	})
}

// requireAuth 校验登录状态并实时同步数据库中的最新角色、令牌版本与业务线归属
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, user, errCode, errMsg := s.verifyAnyRequestUser(r)
		if errCode != 0 || claims == nil || user == nil {
			if errCode == 0 {
				errCode = http.StatusUnauthorized
			}
			writeErr(w, errCode, errMsg)
			return
		}
		if user.Role == "c_user" {
			writeErr(w, http.StatusForbidden, "公众创作者账号无权访问管理后台接口")
			return
		}
		claims.Role = user.Role
		claims.BizLine = user.BizLine
		claims.DeptCode = user.DeptCode
		claims.AllowedProjects = user.AllowedProjects
		claims.OrgID = user.OrgID
		claims.GroupID = user.GroupID
		ctx := context.WithValue(r.Context(), claimsKey, claims)
		ctx = context.WithValue(ctx, userKey, user)
		next(w, r.WithContext(ctx))
	}
}

// requirePlatformAdmin 仅允许平台管理部（admin）访问（严格隔离技术中心与系统管理）
func (s *Server) requirePlatformAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		claims := getClaims(r)
		if claims == nil || claims.Role != "admin" {
			writeErr(w, http.StatusForbidden, "仅平台管理部管理员有权访问技术中心或系统管理")
			return
		}
		next(w, r)
	})
}

// userHasAnyAiEnabledProject 判断业务负责人名下是否至少有一个已开启 AI 效能服务的项目
func (s *Server) userHasAnyAiEnabledProject(claims *auth.Claims) bool {
	if claims == nil {
		return false
	}
	if claims.Role == "admin" {
		return true
	}
	regs, err := s.store.ListProjectRegistry()
	if err != nil {
		return false
	}
	for _, reg := range regs {
		if reg.AiEnabled && claims.HasProject(reg.ProjectKey) {
			return true
		}
	}
	return false
}

// requireAiCenterAccess 允许平台管理部（admin）及内部业务线负责人（非供应商 biz_lead）访问 AGI中心
func (s *Server) requireAiCenterAccess(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		claims := getClaims(r)
		if claims == nil {
			writeErr(w, http.StatusUnauthorized, "未登录")
			return
		}
		if claims.Role == "admin" {
			next(w, r)
			return
		}
		isSupplier := getCurrentUser(r).IsExternalSupplier()
		if isSupplier || claims.Role != "biz_lead" {
			writeErr(w, http.StatusForbidden, "仅平台管理部管理员或内部业务线负责人有权访问 AGI中心")
			return
		}
		if !(r.Method == http.MethodGet && r.URL.Path == "/api/datacenter/projects") && !s.userHasAnyAiEnabledProject(claims) {
			writeErr(w, http.StatusForbidden, "您所负责的业务项目暂未开通 AGI 中心服务，请联系平台管理部开启")
			return
		}
		next(w, r)
	})
}

// requireBiz 按业务部严格水平隔离：仅平台管理部（admin）或归属本业务线且岗位允许的成员可访问
func (s *Server) requireBiz(bizLine string, allowedBizRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleSet := make(map[string]bool, len(allowedBizRoles))
	for _, r := range allowedBizRoles {
		roleSet[r] = true
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			claims := getClaims(r)
			if claims == nil {
				writeErr(w, http.StatusUnauthorized, "未登录")
				return
			}
			if claims.Role == "admin" {
				next(w, r)
				return
			}
			if !claims.HasProject(bizLine) {
				writeErr(w, http.StatusForbidden, "无权跨业务部访问其他业务板块数据")
				return
			}
			if len(roleSet) > 0 && !roleSet[claims.Role] {
				writeErr(w, http.StatusForbidden, "当前运营岗位无此审核或管理权限")
				return
			}
			next(w, r)
		})
	}
}

// requireInternalBiz 仅允许平台管理部（admin）或内部业务线团队访问（严格拦截外部合作供应商越权审核/上架/物理删除）
func (s *Server) requireInternalBiz(bizLine string, allowedBizRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleSet := make(map[string]bool, len(allowedBizRoles))
	for _, r := range allowedBizRoles {
		roleSet[r] = true
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			claims := getClaims(r)
			if claims == nil {
				writeErr(w, http.StatusUnauthorized, "未登录")
				return
			}
			if claims.Role == "admin" {
				next(w, r)
				return
			}
			isSupplier := getCurrentUser(r).IsExternalSupplier()
			if isSupplier {
				writeErr(w, http.StatusForbidden, "外部合作供应商无此审核、发布或删除权限")
				return
			}
			if !claims.HasProject(bizLine) {
				writeErr(w, http.StatusForbidden, "无权跨业务部访问其他业务板块数据")
				return
			}
			if len(roleSet) > 0 && !roleSet[claims.Role] {
				writeErr(w, http.StatusForbidden, "当前运营岗位无此审核或管理权限")
				return
			}
			next(w, r)
		})
	}
}

func (s *Server) demoteBookOnLowPrivEdit(claims *auth.Claims, isSupplier bool, existing *model.Book) {
	if existing == nil {
		return
	}
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		if existing.PublishedToMeituan || existing.AuditStatus == "approved" {
			_ = s.store.DemoteBookToPending(existing.BookID)
		}
	}
}

// requireQuarkAccess 夸克引入与外部供应商部门权限守卫
func (s *Server) requireQuarkAccess(internalOnly bool, orgManage bool, internalRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleSet := make(map[string]bool, len(internalRoles))
	for _, r := range internalRoles {
		roleSet[r] = true
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			claims := getClaims(r)
			if claims == nil {
				writeErr(w, http.StatusUnauthorized, "未登录")
				return
			}
			if claims.Role == "admin" {
				next(w, r)
				return
			}
			if !claims.HasProject("quark_account") && claims.BizLine != "quark_supplier" {
				writeErr(w, http.StatusForbidden, "无权访问夸克引入业务板块")
				return
			}
			isSupplier := getCurrentUser(r).IsExternalSupplier()
			if internalOnly && isSupplier {
				writeErr(w, http.StatusForbidden, "外部供应商无权访问贝壳内部终审、数据库与规则管理接口")
				return
			}
			if orgManage {
				if isSupplier {
					if claims.Role != "biz_lead" || claims.OrgID <= 1 {
						writeErr(w, http.StatusForbidden, "仅供应商机构管理员可维护本机构小组与成员")
						return
					}
				} else if claims.Role != "biz_lead" && claims.Role != "biz_auditor" {
					writeErr(w, http.StatusForbidden, "当前岗位无机构管理权限")
					return
				}
				next(w, r)
				return
			}
			if len(roleSet) > 0 && !roleSet[claims.Role] {
				writeErr(w, http.StatusForbidden, "当前运营岗位无此审核或管理权限")
				return
			}
			next(w, r)
		})
	}
}

// Handler 注册全平台路由
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// 1. 美团主动拉取的 5 大公开标准 GET 接口
	mux.HandleFunc("GET /sign/book/list", s.withMeituanSign("/sign/book/list", s.handleMeituanBookList))
	mux.HandleFunc("GET /book/info", s.withMeituanSign("/book/info", s.handleMeituanBookInfo))
	mux.HandleFunc("GET /volume/list", s.withMeituanSign("/volume/list", s.handleMeituanVolumeList))
	mux.HandleFunc("GET /chapter/list", s.withMeituanSign("/chapter/list", s.handleMeituanChapterList))
	mux.HandleFunc("GET /chapter/content", s.withMeituanSign("/chapter/content", s.handleMeituanChapterContent))

	// 2. 认证与个人中心（全员通用）
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/ready", func(w http.ResponseWriter, _ *http.Request) {
		if err := s.store.Ping(); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "数据库未就绪")
			return
		}
		writeOK(w, map[string]any{"status": "ready", "uptimeSec": int64(time.Since(s.startedAt).Seconds())})
	})
	mux.HandleFunc("POST /api/login/account", s.handleProLogin)
	mux.HandleFunc("POST /api/login/outLogin", s.handleOutLogin)
	mux.HandleFunc("GET /api/currentUser", s.requireAuth(s.handleProCurrentUser))
	mux.HandleFunc("GET /api/accountSettingCurrentUser", s.requireAuth(s.handleProCurrentUser))
	mux.HandleFunc("GET /api/notices", s.requireAuth(func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, []interface{}{})
	}))
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleGetMe))
	mux.HandleFunc("GET /api/auth/profile", s.requireAuth(s.handleGetMe))
	mux.HandleFunc("GET /api/auth/sso-status", s.handleGetSSOStatus)
	mux.HandleFunc("POST /api/auth/sso-ticket", s.requireAuth(s.handleCreateSSOTicket))
	mux.HandleFunc("PUT /api/auth/profile", s.requireAuth(s.handleUpdateProfile))
	mux.HandleFunc("PUT /api/auth/password", s.requireAuth(s.handleChangePassword))

	// 3. 工作台统计（按登录者业务线自动隔离输出）
	mux.HandleFunc("GET /api/dashboard/stats", s.requireAuth(s.handleDashboardStats))

	// 4. 美团-小说业务（仅平台管理部 或 meituan_novel 业务部）
	mtAll := s.requireBiz("meituan_novel", "biz_lead", "biz_auditor", "biz_uploader")
	mtAudit := s.requireInternalBiz("meituan_novel", "biz_lead", "biz_auditor")
	mtLead := s.requireInternalBiz("meituan_novel", "biz_lead")

	mux.HandleFunc("GET /api/books", mtAll(s.handleListBooks))
	mux.HandleFunc("POST /api/books", mtAll(s.handleSaveBook))
	mux.HandleFunc("POST /api/books/import-excel", mtAll(s.handleImportBooksExcel))
	mux.HandleFunc("POST /api/books/scrape-url", mtAll(s.handleScrapeBookURL))
	mux.HandleFunc("POST /api/books/batch-action", mtAudit(s.handleBatchBooksAction))
	mux.HandleFunc("POST /api/books/batch-pricing", mtAudit(s.handleBatchBookPricing))
	mux.HandleFunc("GET /api/books/export.xlsx", mtAudit(s.handleExportBooksXlsx))
	mux.HandleFunc("GET /api/books/export-txt.zip", mtAll(s.handleExportBooksTxtZip))
	mux.HandleFunc("PUT /api/books/{bookId}", mtAll(s.handleUpdateBook))
	mux.HandleFunc("POST /api/books/{bookId}/rescrape", mtAll(s.handleRescrapeBook))
	mux.HandleFunc("POST /api/books/{bookId}/import-txt", mtAll(s.handleImportBookTxt))
	mux.HandleFunc("POST /api/books/{bookId}/pricing-node", mtAll(s.handleSetBookPricingNode))
	mux.HandleFunc("GET /api/books/{bookId}/meituan-check", mtAll(s.handleCheckBookMeituan))
	mux.HandleFunc("GET /api/books/{bookId}/export.txt", mtAll(s.handleExportBookTxt))
	mux.HandleFunc("PATCH /api/books/{bookId}/publish", mtAudit(s.handlePublishBook))
	mux.HandleFunc("PATCH /api/books/{bookId}/audit", mtAudit(s.handleAuditBook))
	mux.HandleFunc("DELETE /api/books/{bookId}", mtLead(s.handleDeleteBook))
	mux.HandleFunc("GET /api/covers/{name}", s.requireAuth(s.handleServeCoverFile))

	mux.HandleFunc("GET /api/books/{bookId}/volumes", mtAll(s.handleListVolumes))
	mux.HandleFunc("POST /api/books/{bookId}/volumes", mtAll(s.handleSaveVolume))
	mux.HandleFunc("PUT /api/books/{bookId}/volumes/{volumeId}", mtAll(s.handleSaveVolume))
	mux.HandleFunc("DELETE /api/books/{bookId}/volumes/{volumeId}", mtLead(s.handleDeleteVolume))

	mux.HandleFunc("GET /api/books/{bookId}/chapters", mtAll(s.handleListChapters))
	mux.HandleFunc("POST /api/books/{bookId}/chapters", mtAll(s.handleSaveChapter))
	mux.HandleFunc("POST /api/books/{bookId}/chapters/batch", mtAll(s.handleBatchChapters))
	mux.HandleFunc("PUT /api/books/{bookId}/chapters/{chapterId}", mtAll(s.handleSaveChapter))
	mux.HandleFunc("DELETE /api/books/{bookId}/chapters/{chapterId}", mtLead(s.handleDeleteChapter))

	// 5. 夸克-账号引入业务（贝壳内部 quark_account + 外部合作供应商部门 quark_supplier 协同与严格隔离）
	qkAll := s.requireQuarkAccess(false, false)
	qkOrgManage := s.requireQuarkAccess(false, true)
	qkAudit := s.requireQuarkAccess(true, false, "biz_lead", "biz_auditor")
	qkLead := s.requireQuarkAccess(true, false, "biz_lead")

	// 5.1 机构、群组、成员、准入门槛与 6 套导入模板管理
	mux.HandleFunc("GET /api/quark/orgs", qkAll(s.handleListQuarkOrgs))
	mux.HandleFunc("POST /api/quark/orgs", qkAudit(s.handleSaveQuarkOrg))
	mux.HandleFunc("PUT /api/quark/orgs/{id}", qkAudit(s.handleSaveQuarkOrg))
	mux.HandleFunc("DELETE /api/quark/orgs/{id}", qkLead(s.handleDeleteQuarkOrg))
	mux.HandleFunc("GET /api/quark/groups", qkAll(s.handleListQuarkGroups))
	mux.HandleFunc("POST /api/quark/groups", qkOrgManage(s.handleSaveQuarkGroup))
	mux.HandleFunc("PUT /api/quark/groups/{id}", qkOrgManage(s.handleSaveQuarkGroup))
	mux.HandleFunc("DELETE /api/quark/groups/{id}", qkOrgManage(s.handleDeleteQuarkGroup))
	mux.HandleFunc("GET /api/quark/org-users", qkOrgManage(s.handleListQuarkOrgUsers))
	mux.HandleFunc("POST /api/quark/org-users", qkOrgManage(s.handleSaveQuarkOrgUser))
	mux.HandleFunc("PUT /api/quark/org-users/{id}", qkOrgManage(s.handleSaveQuarkOrgUser))
	mux.HandleFunc("PUT /api/quark/org-users/{id}/reset-password", qkOrgManage(s.handleResetQuarkOrgUserPassword))
	mux.HandleFunc("DELETE /api/quark/org-users/{id}", qkOrgManage(s.handleDeleteQuarkOrgUser))
	mux.HandleFunc("GET /api/quark/settings", qkAll(s.handleGetQuarkSettings))
	mux.HandleFunc("PUT /api/quark/settings", qkAudit(s.handleSaveQuarkSettings))

	mux.HandleFunc("GET /api/quark/import-templates", qkAll(s.handleListImportTemplates))
	mux.HandleFunc("GET /api/quark/import-templates/{kind}/download", qkAll(s.handleDownloadImportTemplate))
	mux.HandleFunc("POST /api/quark/import-templates/{kind}/inspect", qkAudit(s.handleInspectImportTemplate))
	mux.HandleFunc("PUT /api/quark/import-templates/{kind}", qkAudit(s.handlePublishImportTemplate))

	// 5.2 账号提报、历史查重库、只读查重、终审与 4 列交付导出
	mux.HandleFunc("POST /api/quark/dedup-check.xlsx", qkAudit(s.handleDedupCheckXlsx))
	mux.HandleFunc("GET /api/quark/history-records", qkAudit(s.handleListQuarkHistoryRecords))
	mux.HandleFunc("GET /api/quark/history-valid.xlsx", qkAudit(s.handleExportQuarkHistoryValidXlsx))
	mux.HandleFunc("POST /api/quark/imports", qkAll(s.handleUploadQuarkAccounts))
	mux.HandleFunc("POST /api/quark/imports/single", qkAll(s.handleSingleSubmitQuarkAccount))
	mux.HandleFunc("GET /api/quark/imports", qkAll(s.handleListQuarkImports))
	mux.HandleFunc("GET /api/quark/imports/{id}/rows", qkAll(s.handleListQuarkImportRows))
	mux.HandleFunc("GET /api/quark/rejections.xlsx", qkAll(s.handleExportQuarkRejectionsXlsx))

	mux.HandleFunc("GET /api/quark/dashboard-analytics", qkAll(s.handleQuarkDashboardAnalytics))
	mux.HandleFunc("GET /api/quark/accounts/summary", qkAll(s.handleQuarkAccountSummary))
	mux.HandleFunc("GET /api/quark/accounts", qkAll(s.handleListQuarkAccounts))
	mux.HandleFunc("GET /api/quark/accounts.xlsx", qkAll(s.handleExportQuarkAccountsXlsx))

	mux.HandleFunc("GET /api/quark/reviews/filters", qkAudit(s.handleQuarkReviewFilterOptions))
	mux.HandleFunc("POST /api/quark/reviews/preview", qkAudit(s.handlePreviewBatchReview))
	mux.HandleFunc("POST /api/quark/reviews/batch", qkAudit(s.handleBatchReviewAccounts))
	mux.HandleFunc("POST /api/quark/accounts/{id}/review", qkAudit(s.handleSingleReviewAccount))
	mux.HandleFunc("POST /api/quark/accounts/{id}/review-revert", qkAudit(s.handleRevertReviewAccount))
	mux.HandleFunc("GET /api/quark/review-logs", qkAll(s.handleListQuarkReviewLogs))
	mux.HandleFunc("GET /api/quark/review-logs.xlsx", qkAll(s.handleExportQuarkReviewLogsXlsx))

	mux.HandleFunc("POST /api/quark/exports", qkAudit(s.handleCreateQuarkDeliveryExport))
	mux.HandleFunc("GET /api/quark/exports", qkAudit(s.handleListQuarkDeliveryExports))
	mux.HandleFunc("GET /api/quark/exports/{id}/file", qkAudit(s.handleDownloadQuarkDeliveryExport))
	mux.HandleFunc("POST /api/quark/exports/{id}/confirm", qkAudit(s.handleConfirmQuarkDeliveryExport))

	// 5.3 16 列客户评级分发对准、冲突确认、标黄导出与人工修正
	mux.HandleFunc("POST /api/quark/distribution/match", qkAudit(s.handleMatchDistribution))
	mux.HandleFunc("POST /api/quark/distribution/confirm", qkAudit(s.handleConfirmDistribution))
	mux.HandleFunc("GET /api/quark/distribution/batches", qkAudit(s.handleListDistributionBatches))
	mux.HandleFunc("POST /api/quark/distribution/export", qkAudit(s.handleExportDistributionXlsx))
	mux.HandleFunc("PUT /api/quark/accounts/{id}/customer-rating", qkAudit(s.handleSaveCustomerRatingManual))
	mux.HandleFunc("GET /api/quark/accounts/{id}/customer-rating/history", qkAudit(s.handleCustomerRatingHistory))

	// 5.4 夸克授权、官方授权库与高价值池
	mux.HandleFunc("GET /api/quark/summary", qkAll(s.handleQuarkSummary))
	mux.HandleFunc("GET /api/quark/authorizations", qkAll(s.handleListQuarkAuths))
	mux.HandleFunc("POST /api/quark/authorizations", qkAll(s.handleCreateQuarkAuth))
	mux.HandleFunc("PUT /api/quark/authorizations/{id}", qkAudit(s.handleUpdateQuarkAuth))
	mux.HandleFunc("PATCH /api/quark/authorizations/{id}/audit", qkAudit(s.handleAuditQuarkAuth))
	mux.HandleFunc("GET /api/quark/authorizations/{id}/events", qkAll(s.handleListQuarkAuthEvents))
	mux.HandleFunc("DELETE /api/quark/authorizations/{id}", qkLead(s.handleDeleteQuarkAuth))

	mux.HandleFunc("GET /api/quark/template.xlsx", qkAll(s.handleQuarkSupplierTemplate))
	mux.HandleFunc("GET /api/quark/customer-template.xlsx", qkAudit(s.handleQuarkCustomerTemplate))
	mux.HandleFunc("POST /api/quark/import/supplier", qkAll(s.handleQuarkImportSupplier))
	mux.HandleFunc("POST /api/quark/import/customer", qkAudit(s.handleQuarkImportCustomer))
	mux.HandleFunc("GET /api/quark/customer/jobs/{id}", qkAudit(s.handleGetQuarkCustomerJob))
	mux.HandleFunc("GET /api/quark/export.xlsx", qkAll(s.handleQuarkExportXlsx))
	mux.HandleFunc("POST /api/quark/calibrate-high-value", qkAudit(s.handleQuarkCalibrateHV))
	mux.HandleFunc("POST /api/quark/calibrate-account-level", qkAudit(s.handleQuarkCalibrateLevel))

	mux.HandleFunc("GET /api/quark/library", qkAudit(s.handleListQuarkLibrary))
	mux.HandleFunc("GET /api/quark/library.xlsx", qkAudit(s.handleExportQuarkLibraryXlsx))

	mux.HandleFunc("GET /api/quark/high-value/template.xlsx", qkAll(s.handleHighValueTemplate))
	mux.HandleFunc("GET /api/quark/high-value", qkAll(s.handleListQuarkHV))
	mux.HandleFunc("GET /api/quark/high-value.xlsx", qkAll(s.handleExportQuarkHVXlsx))
	mux.HandleFunc("POST /api/quark/high-value", qkAudit(s.handleSaveQuarkHV))
	mux.HandleFunc("POST /api/quark/high-value/assign", qkAudit(s.handleAssignQuarkHV))
	mux.HandleFunc("GET /api/quark/high-value/{id}/events", qkAudit(s.handleListQuarkHVEvents))
	mux.HandleFunc("DELETE /api/quark/high-value/{id}", qkLead(s.handleDeleteQuarkHV))

	mux.HandleFunc("GET /api/quark/batches", qkAll(s.handleListQuarkBatches))
	mux.HandleFunc("GET /api/quark/batches/{id}/exceptions.xlsx", qkAll(s.handleDownloadQuarkBatchExceptionsXlsx))

	// 5B. 京东-图文业务 & 京东-视频业务（严格按 jd_graphic / jd_video 部门水平隔离，真实媒体文件上传与流式预览）
	jdAll := s.requireJdBiz("biz_lead", "biz_auditor", "biz_uploader")
	jdAudit := s.requireJdBiz("biz_lead", "biz_auditor")
	jdLead := s.requireJdBiz("biz_lead")

	mux.HandleFunc("GET /api/jd/{bizType}/summary", jdAll(s.handleJdSummary))
	mux.HandleFunc("GET /api/jd/{bizType}/items", jdAll(s.handleListJdItems))
	mux.HandleFunc("POST /api/jd/{bizType}/items", jdAll(s.handleSaveJdItem))
	mux.HandleFunc("PUT /api/jd/{bizType}/items/{id}", jdAll(s.handleSaveJdItem))
	mux.HandleFunc("PATCH /api/jd/{bizType}/items/{id}/audit", jdAudit(s.handleAuditJdItem))
	mux.HandleFunc("POST /api/jd/{bizType}/audit-batch", jdAudit(s.handleBatchAuditJdItems))
	mux.HandleFunc("PATCH /api/jd/{bizType}/items/{id}/online", jdAudit(s.handleSetJdItemOnline))
	mux.HandleFunc("DELETE /api/jd/{bizType}/items/{id}", jdLead(s.handleDeleteJdItem))
	mux.HandleFunc("GET /api/jd/{bizType}/template.xlsx", jdAll(s.handleJdTemplateXlsx))
	mux.HandleFunc("POST /api/jd/{bizType}/import.xlsx", jdAll(s.handleJdImportXlsx))
	mux.HandleFunc("GET /api/jd/{bizType}/export.xlsx", jdAll(s.handleJdExportXlsx))
	mux.HandleFunc("GET /api/jd/files/{id}/{name}", s.requireAuth(s.handleServeJdMediaFile))

	// 5B-2. B2B 批量工单（主管批量派发 → 创作空间领取 → 投递回填 → 质检闭环；权限在处理器内按业务线与机构校验）
	mux.HandleFunc("GET /api/biz/work-orders", s.requireAuth(s.handleListBizWorkOrders))
	mux.HandleFunc("POST /api/biz/work-orders/batch", s.requireAuth(s.handleBatchCreateWorkOrders))

	// 5C. 通用子业务治理（美团小说 / 京东图文 / 京东视频 各自的供应商管理、作业日志、业务规则与看板）
	bizRead := s.requireBizGov(false, false)
	bizManageSup := s.requireBizGov(false, true)
	bizInternalAudit := s.requireBizGov(true, false)

	mux.HandleFunc("GET /api/biz/{bizLine}/suppliers", bizRead(s.handleListBizSuppliers))
	mux.HandleFunc("POST /api/biz/{bizLine}/suppliers", bizInternalAudit(s.handleSaveBizSupplier))
	mux.HandleFunc("PUT /api/biz/{bizLine}/suppliers/{id}", bizInternalAudit(s.handleSaveBizSupplier))
	mux.HandleFunc("DELETE /api/biz/{bizLine}/suppliers/{id}", bizInternalAudit(s.handleDeleteBizSupplier))
	mux.HandleFunc("GET /api/biz/{bizLine}/groups", bizManageSup(s.handleListBizGroups))
	mux.HandleFunc("POST /api/biz/{bizLine}/groups", bizManageSup(s.handleSaveBizGroup))
	mux.HandleFunc("PUT /api/biz/{bizLine}/groups/{id}", bizManageSup(s.handleSaveBizGroup))
	mux.HandleFunc("DELETE /api/biz/{bizLine}/groups/{id}", bizManageSup(s.handleDeleteBizGroup))
	mux.HandleFunc("GET /api/biz/{bizLine}/supplier-users", bizManageSup(s.handleListBizSupplierUsers))
	mux.HandleFunc("POST /api/biz/{bizLine}/supplier-users", bizManageSup(s.handleSaveBizSupplierUser))
	mux.HandleFunc("PUT /api/biz/{bizLine}/supplier-users/{id}", bizManageSup(s.handleSaveBizSupplierUser))
	mux.HandleFunc("PUT /api/biz/{bizLine}/supplier-users/{id}/reset-password", bizManageSup(s.handleResetBizSupplierUserPassword))
	mux.HandleFunc("DELETE /api/biz/{bizLine}/supplier-users/{id}", bizManageSup(s.handleDeleteBizSupplierUser))
	mux.HandleFunc("GET /api/biz/{bizLine}/logs", bizRead(s.handleListBizLogs))
	mux.HandleFunc("GET /api/biz/{bizLine}/rules", bizRead(s.handleGetBizRules))
	mux.HandleFunc("PUT /api/biz/{bizLine}/rules", bizInternalAudit(s.handleSaveBizRules))
	mux.HandleFunc("GET /api/biz/{bizLine}/dashboard", bizRead(s.handleGetBizDashboard))

	// 5D. 统一跨业务供应商治理接口（支持一机构签约多子项目 & 成员多子项目授权）
	mux.HandleFunc("POST /api/governance/orgs", s.requireAuth(s.handleSaveGovernanceOrg))
	mux.HandleFunc("PUT /api/governance/orgs/{id}/ai-budget", s.requirePlatformAdmin(s.handleSetOrgAiBudget))
	mux.HandleFunc("GET /api/admin/quota-approvals", s.requirePlatformAdmin(s.handleListQuotaApprovals))
	mux.HandleFunc("POST /api/admin/quota-approvals/{id}/review", s.requirePlatformAdmin(s.handleReviewQuotaApproval))
	mux.HandleFunc("PUT /api/governance/orgs/{id}", s.requireAuth(s.handleSaveGovernanceOrg))
	mux.HandleFunc("DELETE /api/governance/orgs/{id}", s.requireAuth(s.handleDeleteGovernanceOrg))
	mux.HandleFunc("POST /api/governance/supplier-users", s.requireAuth(s.handleSaveGovernanceSupplierUser))
	mux.HandleFunc("PUT /api/governance/supplier-users/{id}", s.requireAuth(s.handleSaveGovernanceSupplierUser))
	mux.HandleFunc("PUT /api/governance/supplier-users/{id}/reset-password", s.requireAuth(s.handleResetGovernanceSupplierPassword))
	mux.HandleFunc("PUT /api/governance/supplier-users/{id}/ai-quota", s.requireAuth(s.handleUpdateSupplierUserAiQuota))
	mux.HandleFunc("DELETE /api/governance/supplier-users/{id}", s.requireAuth(s.handleDeleteGovernanceSupplierUser))

	// 5E. 全平台统一业务规则、多业务动态导入模板与多业务数据底库治理接口
	mux.HandleFunc("GET /api/governance/rules-overview", s.requireAuth(s.handleGovernanceRulesOverview))
	mux.HandleFunc("GET /api/governance/templates/{bizLine}/{kind}/download", s.requireAuth(s.handleDownloadBizTemplate))
	mux.HandleFunc("POST /api/governance/templates/{bizLine}/{kind}/inspect", s.requireAuth(s.handleInspectBizTemplate))
	mux.HandleFunc("PUT /api/governance/templates/{bizLine}/{kind}", s.requireAuth(s.handlePublishBizTemplate))
	mux.HandleFunc("GET /api/governance/databank/summary", s.requireAuth(s.handleGovernanceDatabankSummary))
	mux.HandleFunc("GET /api/governance/databank/items", s.requireAuth(s.handleListGovernanceDatabankItems))
	mux.HandleFunc("POST /api/governance/databank/{bizLine}/import", s.requireAuth(s.handleImportGovernanceDatabank))
	mux.HandleFunc("POST /api/governance/databank/{bizLine}/dedup-check.xlsx", s.requireAuth(s.handleGovernanceDedupCheckXlsx))
	mux.HandleFunc("GET /api/governance/databank/export.xlsx", s.requireAuth(s.handleExportGovernanceDatabankXlsx))
	mux.HandleFunc("DELETE /api/governance/databank/{bizLine}/items/{id}", s.requireAuth(s.handleDeleteGovernanceDatabankItem))

	// 6. AI效能中心（Skill技能、AI数据库、Tools自动装配与内部小Agent —— 平台管理员 + 内部业务线负责人按项目隔离访问）
	mux.HandleFunc("GET /api/datacenter/projects", s.requireAiCenterAccess(s.handleListAiProjects))
	mux.HandleFunc("PUT /api/datacenter/projects/{projectKey}", s.requirePlatformAdmin(s.handleUpdateAiProject))
	mux.HandleFunc("GET /api/datacenter/skills", s.requireAiCenterAccess(s.handleListSkills))
	mux.HandleFunc("POST /api/datacenter/skills", s.requireAiCenterAccess(s.handleSaveSkill))
	mux.HandleFunc("PUT /api/datacenter/skills/{id}", s.requireAiCenterAccess(s.handleSaveSkill))
	mux.HandleFunc("GET /api/datacenter/skills/{id}/file", s.requireAiCenterAccess(s.handleReadSkillFile))
	mux.HandleFunc("GET /api/datacenter/skills/{id}/download", s.requireAiCenterAccess(s.handleDownloadSkillZip))
	mux.HandleFunc("POST /api/datacenter/skills/{id}/provision", s.requireAiCenterAccess(s.handleProvisionSkill))
	mux.HandleFunc("DELETE /api/datacenter/skills/{id}", s.requireAiCenterAccess(s.handleDeleteSkill))
	mux.HandleFunc("GET /api/datacenter/builtin-skills", s.requireAiCenterAccess(s.handleListBuiltinSkills))
	mux.HandleFunc("PUT /api/datacenter/builtin-skills/{id}/enabled", s.requirePlatformAdmin(s.handleToggleBuiltinSkill))

	mux.HandleFunc("GET /api/datacenter/materials", s.requireAiCenterAccess(s.handleListMaterials))
	mux.HandleFunc("POST /api/datacenter/materials", s.requireAiCenterAccess(s.handleSaveMaterial))
	mux.HandleFunc("PUT /api/datacenter/materials/{id}", s.requireAiCenterAccess(s.handleSaveMaterial))
	mux.HandleFunc("GET /api/datacenter/materials/{id}/download", s.requireAiCenterAccess(s.handleDownloadMaterial))
	mux.HandleFunc("DELETE /api/datacenter/materials/{id}", s.requireAiCenterAccess(s.handleDeleteMaterial))

	mux.HandleFunc("GET /api/datacenter/runtime-info", s.requireAiCenterAccess(s.handleGetAiRuntimeInfo))
	mux.HandleFunc("POST /api/datacenter/agent/run", s.requireAiCenterAccess(s.handleRunInternalAgent))

	// 8. API 中心（外部模型站点池、核心模型目录、异步任务、开放接口凭证与审计日志）
	mux.HandleFunc("GET /api/tech/keys", s.requirePlatformAdmin(s.handleListTechKeys))
	mux.HandleFunc("POST /api/tech/keys", s.requirePlatformAdmin(s.handleSaveTechKey))
	mux.HandleFunc("PUT /api/tech/keys/{id}", s.requirePlatformAdmin(s.handleSaveTechKey))
	mux.HandleFunc("DELETE /api/tech/keys/{id}", s.requirePlatformAdmin(s.handleDeleteTechKey))
	mux.HandleFunc("POST /api/tech/keys/generate-openapi", s.requirePlatformAdmin(s.handleGenerateOpenApiToken))

	mux.HandleFunc("GET /api/tech/ai/sites", s.requirePlatformAdmin(s.handleListAiSites))
	mux.HandleFunc("POST /api/tech/ai/sites", s.requirePlatformAdmin(s.handleSaveAiSite))
	mux.HandleFunc("PUT /api/tech/ai/sites/{id}", s.requirePlatformAdmin(s.handleSaveAiSite))
	mux.HandleFunc("DELETE /api/tech/ai/sites/{id}", s.requirePlatformAdmin(s.handleDeleteAiSite))
	mux.HandleFunc("POST /api/tech/ai/sites/{id}/probe", s.requirePlatformAdmin(s.handleProbeAiSite))
	mux.HandleFunc("POST /api/tech/ai/sites/sync-yuntu", s.requirePlatformAdmin(s.handleSyncYuntuSites))

	mux.HandleFunc("GET /api/tech/ai/models", s.requirePlatformAdmin(s.handleListAiModels))
	mux.HandleFunc("POST /api/tech/ai/models", s.requirePlatformAdmin(s.handleSaveAiModel))
	mux.HandleFunc("PUT /api/tech/ai/models/{id}", s.requirePlatformAdmin(s.handleSaveAiModel))
	mux.HandleFunc("DELETE /api/tech/ai/models/{id}", s.requirePlatformAdmin(s.handleDeleteAiModel))

	mux.HandleFunc("POST /api/tech/ai/invoke", s.requirePlatformAdmin(s.handleTechAiInvoke))
	mux.HandleFunc("GET /api/tech/ai/tasks", s.requirePlatformAdmin(s.handleListAiTasks))
	mux.HandleFunc("GET /api/tech/ai/tasks/{taskId}", s.requirePlatformAdmin(s.handleGetAiTask))

	// 8B. 本平台对外/内部通用开放接口 (/api/open/v1/*)
	mux.HandleFunc("GET /api/open/v1/models", s.requireOpenAPIAccess(s.handleOpenListModels))
	mux.HandleFunc("POST /api/open/v1/chat/completions", s.requireOpenAPIAccess(s.handleOpenChatCompletions))
	mux.HandleFunc("POST /api/open/v1/images/generations", s.requireOpenAPIAccess(s.handleOpenImageGenerations))
	mux.HandleFunc("POST /api/open/v1/videos/generations", s.requireOpenAPIAccess(s.handleOpenVideoGenerations))
	mux.HandleFunc("GET /api/open/v1/tasks/{taskId}", s.requireOpenAPIAccess(s.handleOpenGetTask))
	mux.HandleFunc("GET /api/open/v1/files/{name}", s.handleServeOpenAiFile)

	mux.HandleFunc("GET /api/config", s.requirePlatformAdmin(s.handleGetConfig))
	mux.HandleFunc("PUT /api/config", s.requirePlatformAdmin(s.handleUpdateConfig))
	mux.HandleFunc("POST /api/debug/sign", s.requirePlatformAdmin(s.handleDebugSign))
	mux.HandleFunc("GET /api/logs", s.requirePlatformAdmin(s.handleListLogs))
	mux.HandleFunc("DELETE /api/logs", s.requirePlatformAdmin(s.handleClearLogs))

	// 8C. 平台拉取网关配置与美团标准 Markdown 对接文档预览/下载（仅平台管理部可见）
	mux.HandleFunc("GET /api/tech/platform/configs", s.requirePlatformAdmin(s.handleListPlatformPullConfigs))
	mux.HandleFunc("PUT /api/tech/platform/configs/{bizLine}", s.requirePlatformAdmin(s.handleSavePlatformPullConfig))
	mux.HandleFunc("GET /api/tech/platform/configs/{bizLine}/doc", s.requirePlatformAdmin(s.handleGetPlatformPullDoc))
	mux.HandleFunc("GET /api/tech/platform/configs/{bizLine}/doc.md", s.requirePlatformAdmin(s.handleDownloadPlatformPullDoc))

	// 8D. 分业务每日日报群机器人推送配置与手动测试/补发（仅平台管理部可见）
	mux.HandleFunc("GET /api/tech/daily-reports", s.requirePlatformAdmin(s.handleListDailyReports))
	mux.HandleFunc("PUT /api/tech/daily-reports/{bizLine}", s.requirePlatformAdmin(s.handleSaveDailyReportConfig))
	mux.HandleFunc("GET /api/tech/daily-reports/{bizLine}/preview", s.requirePlatformAdmin(s.handlePreviewDailyReport))
	mux.HandleFunc("POST /api/tech/daily-reports/{bizLine}/send", s.requirePlatformAdmin(s.handleSendDailyReport))

	// 9. 系统管理（部门与账号权限管理 + 全平台供应商统计 + 服务器监控 + 全平台操作日志 —— 严格仅平台管理部 admin 可见！）
	mux.HandleFunc("GET /api/admin/suppliers-overview", s.requirePlatformAdmin(s.handleAdminSuppliersOverview))
	mux.HandleFunc("GET /api/admin/system-status", s.requirePlatformAdmin(s.handleAdminSystemStatus))
	mux.HandleFunc("GET /api/admin/operation-logs", s.requirePlatformAdmin(s.handleAdminOperationLogs))
	mux.HandleFunc("GET /api/users", s.requirePlatformAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.requirePlatformAdmin(s.handleCreateUser))
	mux.HandleFunc("PUT /api/users/{id}", s.requirePlatformAdmin(s.handleAdminUpdateUser))
	mux.HandleFunc("PUT /api/users/{id}/reset-password", s.requirePlatformAdmin(s.handleAdminResetPassword))
	mux.HandleFunc("DELETE /api/users/{id}", s.requirePlatformAdmin(s.handleDeleteUser))

	// 10. 生产静态前端回退（内容哈希分包长缓存，SPA index.html 不缓存，支持 /manage/* 同源挂载）
	if s.staticDir != "" {
		if info, err := os.Stat(s.staticDir); err == nil && info.IsDir() {
			fs := http.FileServer(http.Dir(s.staticDir))
			indexFile := filepath.Join(s.staticDir, "index.html")
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				reqPath := r.URL.Path
				if reqPath == "/manage" {
					http.Redirect(w, r, "/manage/", http.StatusFound)
					return
				}
				trimmed := reqPath
				if strings.HasPrefix(trimmed, "/manage/") {
					trimmed = "/" + strings.TrimPrefix(trimmed, "/manage/")
				}
				cleanPath := filepath.Clean(trimmed)
				if cleanPath == "." {
					cleanPath = "/"
				}
				full := filepath.Join(s.staticDir, cleanPath)
				if st, err := os.Stat(full); err == nil && !st.IsDir() {
					switch {
					case cleanPath == "/index.html":
						w.Header().Set("Cache-Control", "no-cache")
					case hashedStaticAssetPattern.MatchString(cleanPath):
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					default:
						w.Header().Set("Cache-Control", "public, max-age=3600")
					}
					r2 := r.Clone(r.Context())
					r2.URL.Path = cleanPath
					fs.ServeHTTP(w, r2)
					return
				}
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeFile(w, r, indexFile)
			})
		}
	}

	return hostGateway(s.securityMiddleware(mux))
}

// ==================== 认证与个人中心 ====================

func toProCurrentUser(u *model.User, supplierName string) map[string]interface{} {
	avatar := "/manage/logo.png"
	if strings.HasPrefix(u.AvatarColor, "http://") || strings.HasPrefix(u.AvatarColor, "https://") || strings.HasPrefix(u.AvatarColor, "data:image/") || strings.HasPrefix(u.AvatarColor, "/") {
		avatar = u.AvatarColor
	}

	group := u.Department
	if u.OrgName != "" {
		group = u.Department + " · " + u.OrgName
	} else if supplierName != "" && group != "" {
		group = supplierName + " － " + group
	} else if group == "" {
		group = supplierName
	}

	return map[string]interface{}{
		"name":              u.Nickname,
		"username":          u.Username,
		"avatar":            avatar,
		"avatarColor":       u.AvatarColor,
		"userid":            strconv.FormatInt(u.ID, 10),
		"email":             u.Email,
		"signature":         u.Bio,
		"profile":           u.Bio,
		"title":             u.Title,
		"department":        u.Department,
		"group":             group,
		"access":            u.Role,
		"role":              u.Role,
		"bizLine":           u.BizLine,
		"deptCode":          u.DeptCode,
		"projectScopes":     u.ProjectScopes,
		"deptAllProjects":   u.DeptAllProjects,
		"allowedProjects":   u.AllowedProjects,
		"orgId":             u.OrgID,
		"orgName":           u.OrgName,
		"groupId":           u.GroupID,
		"groupName":         u.GroupName,
		"mustChangePwd":     u.MustChangePwd,
		"yuntuEnabled":      u.YuntuEnabled,
		"aiQuotaMicros":     u.AiQuotaMicros,
		"aiQuotaPoints":     u.AiQuotaPoints,
		"aiUsedPoints":      u.AiUsedPoints,
		"aiReservedPoints":  u.AiReservedPoints,
		"aiAvailablePoints": u.AiAvailablePoints,
		"country":           "China",
		"phone":             u.Phone,
		"lastLoginAt":       u.LastLoginAt,
		"tags": []map[string]string{
			{"key": "0", "label": u.Department},
			{"key": "1", "label": u.Title},
		},
	}
}

func (s *Server) handleOutLogin(w http.ResponseWriter, r *http.Request) {
	for _, token := range s.extractAuthTokens(r) {
		if claims, err := auth.ParseToken(s.jwtSecret, token); err == nil && claims != nil {
			s.store.BumpUserTokenVersion(claims.UserID)
		}
	}
	ClearSSOCookie(w, r)
	writeOK(w, map[string]interface{}{})
}

func (s *Server) handleProLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		AutoLogin bool   `json:"autoLogin"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":           "error",
			"type":             "account",
			"currentAuthority": "guest",
			"success":          true,
		})
		return
	}

	uname := strings.TrimSpace(req.Username)
	clientIP := extractClientIP(r)
	if allowed, waitMins := s.limiter.check(uname, clientIP); !allowed {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":           "error",
			"type":             "account",
			"currentAuthority": "guest",
			"errorMessage":     fmt.Sprintf("登录失败次数过多，请 %d 分钟后再试", waitMins),
			"success":          true,
		})
		return
	}

	var user *model.User
	u, err := s.store.GetUserByUsername(uname)
	if (err != nil || u == nil) && uname != "" {
		u, err = s.store.GetUserByPhone(uname)
	}
	if err == nil && u != nil && auth.VerifyPassword(req.Password, u.Salt, u.Password) {
		user = u
	}

	if user == nil || user.Status != 1 {
		if s.limiter.recordFailure(uname, clientIP) && s.store != nil {
			s.store.RecordBizLog("platform_api", 1, "安全防护中心", 0, uname, "security", "登录暴力破解触发临时锁定", "IP="+clientIP)
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":           "error",
			"type":             "account",
			"currentAuthority": "guest",
			"success":          true,
		})
		return
	}

	s.limiter.clear(uname, clientIP)
	if !auth.IsBcryptHash(user.Password) {
		s.store.UpgradeUserPasswordHash(user.ID, req.Password)
	}
	s.store.TouchUserLogin(user.ID)
	token, err := auth.SignTokenWithVer(s.jwtSecret, user.ID, user.Username, user.Role, user.BizLine, user.TokenVersion)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发登录令牌失败")
		return
	}
	SetSSOCookie(w, r, token)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":           "ok",
		"type":             "account",
		"currentAuthority": user.Role,
		"bizLine":          user.BizLine,
		"mustChangePwd":    user.MustChangePwd,
		"yuntuEnabled":     s.isUserYuntuEffective(user),
		"token":            token,
		"success":          true,
	})
}

func (s *Server) handleProCurrentUser(w http.ResponseWriter, r *http.Request) {
	user := getCurrentUser(r)
	if user == nil {
		claims := getClaims(r)
		var err error
		user, err = s.store.GetUserByID(claims.UserID)
		if err != nil || user == nil {
			writeErr(w, http.StatusUnauthorized, "用户不存在")
			return
		}
	}
	s.enrichUserQuota(r.Context(), user)
	cfg, _ := s.store.GetConfig()
	res := toProCurrentUser(user, cfg.SupplierName)
	s.attachUserAiContext(user, res)
	writeOK(w, res)
}

func (s *Server) attachUserAiContext(u *model.User, res map[string]interface{}) {
	if u == nil || res == nil {
		return
	}
	regs, err := s.store.ListProjectRegistry()
	if err != nil {
		return
	}
	enabledProjects := make([]string, 0, len(regs))
	capsMap := make(map[string][]string, len(regs))
	for _, reg := range regs {
		if u.Role != "admin" && !u.HasProject(reg.ProjectKey) {
			continue
		}
		if reg.AiEnabled {
			enabledProjects = append(enabledProjects, reg.ProjectKey)
			capsMap[reg.ProjectKey] = reg.AiCapabilities
		}
	}
	res["aiEnabledProjects"] = enabledProjects
	res["projectAiCapabilities"] = capsMap
	res["yuntuEnabled"] = s.isUserYuntuEffective(u)
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	user := getCurrentUser(r)
	if user == nil {
		claims := getClaims(r)
		var err error
		user, err = s.store.GetUserByID(claims.UserID)
		if err != nil || user == nil {
			writeErr(w, http.StatusNotFound, "用户不存在")
			return
		}
	}
	s.enrichUserQuota(r.Context(), user)
	writeOK(w, user)
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	var req model.User
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if strings.TrimSpace(req.Nickname) == "" {
		writeErr(w, http.StatusBadRequest, "姓名/昵称不能为空")
		return
	}
	updated, err := s.store.UpdateUserProfile(claims.UserID, req, claims.Role == "admin")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, updated)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码长度不能少于 6 位")
		return
	}
	user, err := s.store.GetUserByID(claims.UserID)
	if err != nil || user == nil {
		writeErr(w, http.StatusNotFound, "用户不存在")
		return
	}
	if !auth.VerifyPassword(req.OldPassword, user.Salt, user.Password) {
		writeErr(w, http.StatusBadRequest, "原密码校验不正确")
		return
	}
	if err := s.store.UpdateUserPassword(claims.UserID, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "修改密码失败")
		return
	}
	writeOK(w, nil)
}

// ==================== 部门与账号管理 ====================

func (s *Server) handleAdminSuppliersOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := s.store.GetAdminSuppliersOverview()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "汇总全平台供应商统计失败: "+err.Error())
		return
	}
	for i := range overview.Users {
		s.enrichUserQuota(r.Context(), &overview.Users[i].User)
	}
	writeOK(w, overview)
}

func (s *Server) handleAdminSystemStatus(w http.ResponseWriter, _ *http.Request) {
	uptime := int64(time.Since(s.startedAt).Seconds())
	status, err := s.store.GetAdminSystemStatus(uptime)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "采集系统状态失败: "+err.Error())
		return
	}
	writeOK(w, status)
}

func (s *Server) handleAdminOperationLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	res, err := s.store.ListAdminOperationLogs(
		q.Get("dept"),
		q.Get("bizLine"),
		q.Get("category"),
		q.Get("keyword"),
		page,
		pageSize,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询全平台操作日志失败: "+err.Error())
		return
	}
	writeOK(w, res)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询账号列表失败")
		return
	}
	s.enrichUsersQuota(r.Context(), users)
	writeOK(w, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	req, err := decodeUserMutationRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	if req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "登录账号必填，且初始密码不少于 6 位")
		return
	}
	if req.Quota.hasAny() {
		req.User.HasExplicitYuntu = true
		req.User.HydrateDeptAndScopes()
		enabled, micros, qErr := req.Quota.resolveRequestedQuota(!req.User.IsExternalSupplier(), req.User.DefaultInitialQuotaMicros())
		if qErr != nil {
			writeErr(w, http.StatusBadRequest, qErr.Error())
			return
		}
		req.User.YuntuEnabled = enabled
		req.User.AiQuotaMicros = micros
	}
	created, err := s.store.CreateUser(req.User, req.Password)
	if err != nil {
		if store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "创建账号失败: "+err.Error())
		return
	}
	s.syncUserQuotaToYuntu(r.Context(), created)
	s.enrichUserQuota(r.Context(), created)
	writeOK(w, created)
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的用户 ID")
		return
	}
	claims := getClaims(r)
	req, err := decodeUserMutationRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if id == claims.UserID && req.Status == 0 {
		writeErr(w, http.StatusBadRequest, "不能停用当前正在登录的自身账号")
		return
	}
	if id == claims.UserID && req.Role != "" && req.Role != "admin" {
		writeErr(w, http.StatusBadRequest, "不能取消当前正在登录超管自身的管理员角色")
		return
	}
	updated, err := s.store.AdminUpdateUser(id, req.User)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := getCurrentUser(r)
	if actor == nil {
		actor, _ = s.store.GetUserByID(claims.UserID)
	}
	finalUser, ok := s.applyQuotaOnUserSave(w, r, actor, updated, req.Quota, false)
	if !ok {
		return
	}
	writeOK(w, finalUser)
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的用户 ID")
		return
	}
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "重置密码长度不能少于 6 位")
		return
	}
	if err := s.store.UpdateUserPassword(id, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	if target, err := s.store.GetUserByID(id); err == nil && target != nil {
		s.limiter.clearUsername(target.Username)
	}
	writeOK(w, nil)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的用户 ID")
		return
	}
	claims := getClaims(r)
	if id == claims.UserID {
		writeErr(w, http.StatusBadRequest, "不能删除当前正在登录的自身账号")
		return
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

// ==================== 工作台与美团小说业务 ====================

func (s *Server) handleDashboardStats(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	stats, err := s.store.GetScopedDashboardStats(claims.Role, claims.BizLine, claims.AllowedProjects, claims.OrgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "加载统计指标失败")
		return
	}
	writeOK(w, stats)
}

// actorOrgScope 返回当前请求用户的姓名与外部机构 ID/名称（若为内部员工则 orgID=0）
func (s *Server) actorOrgScope(r *http.Request) (userID, orgID int64, orgName, actorName string, isSupplier bool) {
	u := getCurrentUser(r)
	if u == nil {
		return 0, -1, "", "", true
	}
	actorName = firstNonEmptyStr(u.Nickname, u.Username)
	if u.IsExternalSupplier() {
		return u.ID, u.OrgID, u.OrgName, actorName, true
	}
	return u.ID, 0, "", actorName, false
}

func (s *Server) handleListBooks(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, _ := s.actorOrgScope(r)
	books, err := s.store.ListBooksScoped(false, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "加载书籍列表失败")
		return
	}
	writeOK(w, books)
}

func (s *Server) handleSaveBook(w http.ResponseWriter, r *http.Request) {
	var b model.Book
	if err := decodeJSON(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	b.BookID = strings.TrimSpace(b.BookID)
	b.BookName = strings.TrimSpace(b.BookName)
	if b.BookID == "" || b.BookName == "" {
		writeErr(w, http.StatusBadRequest, "bookId 与 bookName 不能为空")
		return
	}
	if existing, _ := s.store.GetBook(b.BookID); existing != nil {
		writeErr(w, http.StatusConflict, "书号 "+b.BookID+" 已存在，请更换书号或在书籍列表中编辑")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, b.BookName, b.Introduction, b.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "书籍名称或简介命中业务违禁词规则：「"+hit+"」，请修改后提交")
			return
		}
		if rules.EnableDatabankDedup {
			if dup, detail := s.store.CheckBizDatabankSubmission("meituan_novel", b.BookID, b.BookName, b.AuthorName, "", ""); dup {
				writeErr(w, http.StatusBadRequest, "该书目命中美团小说历史查重底库（「"+detail+"」），已自动拦截重复立项")
				return
			}
		}
	}
	b.OrgID = orgID
	b.OrgName = orgName
	b.UploaderName = actorName
	// 供应商或上传运营新建书籍时默认待审核且不直接上架
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		b.PublishedToMeituan = false
		b.AuditStatus = "pending"
	}
	if err := s.store.SaveBook(b); err != nil {
		if strings.Contains(err.Error(), "同名同作者") || store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "保存书籍失败: "+err.Error())
		return
	}
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "新建书籍", b.BookName, fmt.Sprintf("bookId=%s, 频道=%s", b.BookID, b.Cate1Name))
	saved, _ := s.store.GetBook(b.BookID)
	writeOK(w, saved)
}

func (s *Server) handleUpdateBook(w http.ResponseWriter, r *http.Request) {
	var b model.Book
	if err := decodeJSON(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	b.BookID = r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(b.BookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权修改其他供应商机构名下的书籍")
		return
	}
	b.OrgID = existing.OrgID
	b.OrgName = existing.OrgName
	b.UploaderName = existing.UploaderName
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		b.PublishedToMeituan = false
		b.AuditStatus = "pending"
	} else {
		b.PublishedToMeituan = existing.PublishedToMeituan
		b.AuditStatus = existing.AuditStatus
	}
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, b.BookName, b.Introduction, b.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "书籍内容命中业务违禁词规则：「"+hit+"」，请修改后保存")
			return
		}
		if rules.EnableDatabankDedup && (!strings.EqualFold(existing.BookName, b.BookName) || !strings.EqualFold(existing.AuthorName, b.AuthorName)) {
			if dup, detail := s.store.CheckBizDatabankSubmission("meituan_novel", b.BookID, b.BookName, b.AuthorName, "", ""); dup {
				writeErr(w, http.StatusBadRequest, "该书目命中美团小说历史查重底库（「"+detail+"」），已自动拦截")
				return
			}
		}
	}
	if err := s.store.SaveBook(b); err != nil {
		if strings.Contains(err.Error(), "同名同作者") || store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "更新书籍失败: "+err.Error())
		return
	}
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "更新书籍", b.BookName, "bookId="+b.BookID)
	saved, _ := s.store.GetBook(b.BookID)
	writeOK(w, saved)
}

func (s *Server) handlePublishBook(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	var req struct {
		Published bool `json:"published"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "供应商无权操作美团上架开关")
		return
	}
	existing, _ := s.store.GetBook(bookID)
	if req.Published && existing != nil {
		if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
			if rules.RequireCoverOnPublish && strings.TrimSpace(existing.CoverImageURL) == "" {
				writeErr(w, http.StatusBadRequest, "业务规则要求上架书籍必须配置封面图链接")
				return
			}
			if rules.MinPublishChapters > 0 && existing.ChapterCount < rules.MinPublishChapters {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("业务规则要求至少 %d 章方可上架美团（当前 %d 章）", rules.MinPublishChapters, existing.ChapterCount))
				return
			}
		}
		chs, _ := s.store.ListChapters(bookID)
		if issues := ValidateBookForMeituan(*existing, chs); len(issues) > 0 {
			writeErr(w, http.StatusBadRequest, "书籍尚不符合美团接口发布规范："+strings.Join(issues, "；"))
			return
		}
	}
	if err := s.store.SetBookPublish(bookID, req.Published); err != nil {
		writeErr(w, http.StatusInternalServerError, "切换上架状态失败")
		return
	}
	title := bookID
	var targetOrgID int64
	var targetOrgName string
	if existing != nil {
		title = existing.BookName
		targetOrgID = existing.OrgID
		targetOrgName = existing.OrgName
	}
	action := "下架书籍"
	if req.Published {
		action = "上架美团"
	}
	if targetOrgID == 0 {
		targetOrgID = orgID
		targetOrgName = orgName
	}
	s.store.RecordBizLog("meituan_novel", targetOrgID, targetOrgName, uid, actorName, action, title, "bookId="+bookID)
	writeOK(w, nil)
}

func (s *Server) handleAuditBook(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	uid, _, _, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "供应商无权执行小说内容审核")
		return
	}
	existing, _ := s.store.GetBook(bookID)
	if err := s.store.AuditBook(bookID, req.Status); err != nil {
		writeErr(w, http.StatusInternalServerError, "审核书籍失败")
		return
	}
	title := bookID
	var targetOrgID int64
	var targetOrgName string
	if existing != nil {
		title = existing.BookName
		targetOrgID = existing.OrgID
		targetOrgName = existing.OrgName
	}
	s.store.RecordBizLog("meituan_novel", targetOrgID, targetOrgName, uid, actorName, "审核书籍", title, "审核状态改为 "+req.Status)
	writeOK(w, nil)
}

func (s *Server) handleDeleteBook(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, _ := s.store.GetBook(bookID)
	if existing != nil && isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权删除其他供应商名下的书籍")
		return
	}
	if err := s.store.DeleteBook(bookID); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除书籍失败")
		return
	}
	title := bookID
	if existing != nil {
		title = existing.BookName
	}
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "删除书籍", title, "bookId="+bookID)
	writeOK(w, nil)
}

func (s *Server) handleListVolumes(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		if existing, _ := s.store.GetBook(bookID); existing != nil && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权查看其他供应商书籍目录")
			return
		}
	}
	vols, err := s.store.ListVolumes(bookID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "加载卷列表失败")
		return
	}
	writeOK(w, vols)
}

func (s *Server) handleSaveVolume(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他供应商书籍分卷")
		return
	}
	var v model.Volume
	if err := decodeJSON(r, &v); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	v.BookID = bookID
	if pathVolID := r.PathValue("volumeId"); pathVolID != "" {
		v.VolumeID = pathVolID
	}
	if err := s.store.SaveVolume(v); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存卷信息失败")
		return
	}
	s.demoteBookOnLowPrivEdit(claims, isSupplier, existing)
	writeOK(w, v)
}

func (s *Server) handleDeleteVolume(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	volumeID := r.PathValue("volumeId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		if existing, _ := s.store.GetBook(bookID); existing != nil && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权删除其他供应商书籍分卷")
			return
		}
	}
	if err := s.store.DeleteVolume(bookID, volumeID); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除卷失败")
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleListChapters(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		if existing, _ := s.store.GetBook(bookID); existing != nil && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权查看其他供应商书籍章节")
			return
		}
	}
	chapters, err := s.store.ListChapters(bookID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "加载章节列表失败")
		return
	}
	writeOK(w, chapters)
}

func (s *Server) handleSaveChapter(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权编辑其他供应商书籍章节")
		return
	}
	var c model.Chapter
	if err := decodeJSON(r, &c); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	c.BookID = bookID
	if pathChID := r.PathValue("chapterId"); pathChID != "" {
		c.ChapterID = pathChID
	}
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		if rules.MinChapterWords > 0 && sign.CountWords(sign.NormalizeContent(c.Content)) < int64(rules.MinChapterWords) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("业务规则要求单章不少于 %d 字", rules.MinChapterWords))
			return
		}
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, c.ChapterName, c.Content); hit != "" {
			writeErr(w, http.StatusBadRequest, "章节内容命中业务违禁词规则：「"+hit+"」")
			return
		}
	}
	if err := s.store.SaveChapter(c); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存章节失败: "+err.Error())
		return
	}
	s.demoteBookOnLowPrivEdit(claims, isSupplier, existing)
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "保存章节", c.ChapterName, "bookId="+bookID)
	saved, _ := s.store.GetChapter(c.BookID, c.ChapterID)
	writeOK(w, saved)
}

func (s *Server) handleBatchChapters(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权向其他供应商书籍导入章节")
		return
	}
	var req struct {
		VolumeID string `json:"volumeId"`
		Chapters []struct {
			ChapterName string `json:"chapterName"`
			Content     string `json:"content"`
		} `json:"chapters"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		for _, ch := range req.Chapters {
			if rules.MinChapterWords > 0 && sign.CountWords(sign.NormalizeContent(ch.Content)) < int64(rules.MinChapterWords) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("章节「%s」正文字数未达到最低要求 %d 字", ch.ChapterName, rules.MinChapterWords))
				return
			}
			if hit := store.CheckForbiddenWords(rules.ForbiddenWords, ch.ChapterName, ch.Content); hit != "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("章节「%s」命中违禁词规则：「%s」", ch.ChapterName, hit))
				return
			}
		}
	}
	count, err := s.store.BatchImportChapters(bookID, req.VolumeID, req.Chapters)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "批量导入章节失败: "+err.Error())
		return
	}
	s.demoteBookOnLowPrivEdit(claims, isSupplier, existing)
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "批量拆章导入", bookID, fmt.Sprintf("成功导入 %d 章", count))
	writeOK(w, map[string]int{"imported": count})
}

func (s *Server) handleDeleteChapter(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	chapterID := r.PathValue("chapterId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权删除其他供应商名下的书籍章节")
		return
	}
	if err := s.store.DeleteChapter(bookID, chapterID); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除章节失败")
		return
	}
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "删除章节", existing.BookName, "bookId="+bookID+", chapterId="+chapterID)
	writeOK(w, nil)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.store.GetConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取配置失败")
		return
	}
	writeOK(w, cfg)
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var cfg model.SystemConfig
	if err := decodeJSON(r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := s.store.UpdateConfig(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新配置失败")
		return
	}
	s.store.RecordBizLog("meituan_novel", 1, "平台管理部", 0, s.actorNameForLog(r), "config", "美团小说供稿接口配置", fmt.Sprintf("更新网关 %s://%s（严格验签=%v）", cfg.Protocol, cfg.Host, cfg.StrictSignCheck))
	writeOK(w, cfg)
}

func (s *Server) handleDebugSign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Params map[string]string `json:"params"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	cfg, err := s.store.GetConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取密钥失败")
		return
	}
	steps := sign.Compute(req.Params, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	writeOK(w, steps)
}

func (s *Server) handleListLogs(w http.ResponseWriter, _ *http.Request) {
	logs, err := s.store.ListPullLogs(100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取日志失败")
		return
	}
	writeOK(w, logs)
}

func (s *Server) handleClearLogs(w http.ResponseWriter, _ *http.Request) {
	if err := s.store.ClearPullLogs(); err != nil {
		writeErr(w, http.StatusInternalServerError, "清空日志失败")
		return
	}
	writeOK(w, nil)
}
