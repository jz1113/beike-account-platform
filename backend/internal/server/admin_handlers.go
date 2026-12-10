package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

	"meituan-novel-backend/internal/aigateway"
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

type downloadTicketEntry struct {
	userID       int64
	tokenVersion int
	expiresAt    time.Time
}

type Server struct {
	store                 *store.Store
	jwtSecret             string
	staticDir             string
	startedAt             time.Time
	limiter               *loginLimiter
	guard                 *securityGuard
	allowedOrigins        map[string]bool
	downloadTicketsMu     sync.Mutex
	downloadTickets       map[string]downloadTicketEntry
	custJobsMu            sync.RWMutex
	custJobs              map[int64]*quarkCustomerJob
	skillProvisionLocks   sync.Map
	dailyReportMu         sync.Mutex
	dailyReportHTTPClient *http.Client
	storageProbeClient    *http.Client
	yuntuHook             YuntuSyncHook
	jdPrewarmActive       atomic.Bool
	jdPrewarmHighCh       chan jdProxyPrewarmReq
	jdPrewarmLowCh        chan jdProxyPrewarmReq
	jdPrewarmOnce         sync.Once
	lifecycleMu           sync.RWMutex
	lifecycleCtx          context.Context
	jdAutoProduceActive        atomic.Bool
	jdAutoProduceMu            sync.Mutex
	jdAutoProduceGraphicCtx    context.Context
	jdAutoProduceGraphicCancel context.CancelFunc
	jdAutoProduceVideoCtx      context.Context
	jdAutoProduceVideoCancel   context.CancelFunc
	jdAutoProduceGraphic       chan jdAutoProduceReq
	jdAutoProduceVideo         chan jdAutoProduceReq
	jdAutoProduceQueued        sync.Map
	jdAutoProduceOnce          sync.Once
	jdCache               *jdLocalAssetCacheManager
	jdCacheOnce           sync.Once
	hostUserResolverMu    sync.RWMutex
	hostUserResolverCache *hostUserResolver
	hostUserResolverExp   time.Time
	pendingQuotaUserLocks [pendingQuotaShardCount]sync.Mutex
	pendingQuotaMu        sync.Mutex
	pendingQuotas         map[int64]map[string]pendingQuotaEntry
	pendingQuotaOpMap     map[string]pendingQuotaOpEntry
	pendingQuotaSeq       atomic.Uint64
	pendingQuotaTTL       time.Duration
	estimateQuotaFn       func(modelID string) int64
}

func New(st *store.Store, jwtSecret, staticDir string) *Server {
	origins := map[string]bool{}
	for _, raw := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if v := strings.TrimSpace(raw); v != "" {
			origins[v] = true
		}
	}
	srv := &Server{
		store:           st,
		jwtSecret:       jwtSecret,
		staticDir:       staticDir,
		startedAt:       time.Now(),
		limiter:         newLoginLimiter(),
		guard:           newSecurityGuard(),
		allowedOrigins:  origins,
		downloadTickets: make(map[string]downloadTicketEntry),
		custJobs:        make(map[int64]*quarkCustomerJob),
	}
	aigateway.SetObjectOutputUploader(srv.uploadAiGatewayOutputToObjectStore)
	return srv
}

func (s *Server) setLifecycleContext(ctx context.Context) {
	if s == nil || ctx == nil {
		return
	}
	s.lifecycleMu.Lock()
	s.lifecycleCtx = ctx
	s.lifecycleMu.Unlock()
}

func (s *Server) setLifecycleContextIfEmpty(ctx context.Context) {
	if s == nil || ctx == nil {
		return
	}
	s.lifecycleMu.Lock()
	if s.lifecycleCtx == nil {
		s.lifecycleCtx = ctx
	}
	s.lifecycleMu.Unlock()
}

func (s *Server) baseLifecycleContext() context.Context {
	if s != nil {
		s.lifecycleMu.RLock()
		ctx := s.lifecycleCtx
		s.lifecycleMu.RUnlock()
		if ctx != nil {
			return ctx
		}
	}
	return context.Background()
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

// writeInternalErr 在服务端日志记录请求方法、路径与底层错误详情，向客户端仅返回脱敏后的安全提示文案，
// 避免泄露底层 SQL 报错、表名/列名、宿主机路径或上游敏感信息（日志不记录请求头与查询串密钥）。
func writeInternalErr(w http.ResponseWriter, r *http.Request, status int, publicMsg string, err error) {
	if status < 400 {
		status = http.StatusInternalServerError
	}
	msg := strings.TrimSpace(publicMsg)
	if msg == "" {
		msg = "服务内部错误，请稍后重试"
	}
	if err != nil {
		method, path := "-", "-"
		if r != nil {
			if r.Method != "" {
				method = r.Method
			}
			if r.URL != nil && r.URL.Path != "" {
				path = r.URL.Path
			}
		}
		log.Printf("[internal-error] method=%s path=%s status=%d msg=%s err=%v", method, path, status, msg, err)
	}
	writeErr(w, status, msg)
}

// isInternalErrorDetail 判断错误是否疑似包含底层 SQL/存储驱动、文件系统路径或底层网络细节，
// 用于在返回 4xx 业务提示的接口上兜底拦截意外穿透的内部异常。
func isInternalErrorDetail(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, sql.ErrTxDone) ||
		errors.Is(err, driver.ErrBadConn) || errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pgErr *pgconn.PgError
	var pathErr *os.PathError
	var netOpErr *net.OpError
	var urlErr *url.Error
	if errors.As(err, &pgErr) || errors.As(err, &pathErr) || errors.As(err, &netOpErr) || errors.As(err, &urlErr) {
		return true
	}
	low := strings.ToLower(err.Error())
	for _, marker := range []string{
		"sql:", "sqlstate", "sqlite", "pq:", "pgx", "postgres", "no such table", "no such column",
		"does not exist", "violates ", "driver:", "syntax error", "database is locked", "database is closed", "constraint failed",
		"cannot open", "open /", "stat /", "mkdir /", "permission denied",
		"/var/", "/etc/", "/usr/", "/opt/", "/home/", "/users/", "/private/", "/tmp/", "/app/", "/data/",
		"connection refused", "dial tcp", "i/o timeout", "unexpected eof",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// writeClientOrInternalErr 若错误疑似底层内部异常则按 500 脱敏记录返回；否则返回业务校验提示。
func writeClientOrInternalErr(w http.ResponseWriter, r *http.Request, clientStatus int, fallbackPublicMsg string, err error) {
	if err == nil {
		msg := strings.TrimSpace(fallbackPublicMsg)
		if msg == "" {
			msg = "请求处理失败"
		}
		writeErr(w, clientStatus, msg)
		return
	}
	if isInternalErrorDetail(err) {
		writeInternalErr(w, r, http.StatusInternalServerError, fallbackPublicMsg, err)
		return
	}
	writeErr(w, clientStatus, err.Error())
}

// truncateLogBody 压平换行并按 UTF-8 字符边界截断过长文本，避免截断多字节中文字符导致乱码或大文本污染日志。
func truncateLogBody(raw []byte, maxBytes int) string {
	s := strings.TrimSpace(string(raw))
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "...(truncated)"
}

// sanitizeLogBody 先将所有敏感密钥替换为 [REDACTED]，再压平换行并按 UTF-8 边界截断，
// 防止跨截断边界的密钥残留泄露至服务端日志。
func sanitizeLogBody(raw []byte, maxBytes int, secrets ...string) string {
	s := string(raw)
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "[REDACTED]")
		}
	}
	return truncateLogBody([]byte(s), maxBytes)
}

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func isUnusableClientIP(ip net.IP) bool {
	return ip == nil || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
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
	if r == nil {
		return ""
	}
	remoteHost := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(remoteHost); err == nil && host != "" {
		remoteHost = host
	}
	remoteHost = strings.Trim(remoteHost, "[]")
	remoteIP := net.ParseIP(remoteHost)
	// 仅当直连来源为本机回环或私网可信反代时，才读取反代头，防止公网直连伪造请求头绕过限流或白名单
	if !isTrustedProxyIP(remoteIP) {
		return remoteHost
	}
	// 优先从右向左解析 X-Forwarded-For：由最近一层可信代理（$proxy_add_x_forwarded_for）追加，
	// 跳过未指定/链路本地/组播与内网/回环反代节点取最右侧公网合法 IP；若全为私网/回环合法 IP 则取最右侧合法 IP，防止伪造 X-Real-IP。
	if xffValues := r.Header.Values("X-Forwarded-For"); len(xffValues) > 0 {
		xff := strings.Join(xffValues, ",")
		parts := strings.Split(xff, ",")
		rightmostValid := ""
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			ip := net.ParseIP(cand)
			if isUnusableClientIP(ip) {
				continue
			}
			ipStr := ip.String()
			if rightmostValid == "" {
				rightmostValid = ipStr
			}
			if !isTrustedProxyIP(ip) {
				return ipStr
			}
		}
		if rightmostValid != "" {
			return rightmostValid
		}
	}
	// 仅当 X-Forwarded-For 为空或不含合法可用 IP 时，回退读取合法可用的 X-Real-IP
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if ip := net.ParseIP(xri); !isUnusableClientIP(ip) {
			return ip.String()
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
		writeInternalErr(w, r, http.StatusInternalServerError, "签发登录令牌失败", err)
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
	res["yuntuEnabled"] = userHasCreativeStudio(u, regs)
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
	user.YuntuEnabled = s.isUserYuntuEffective(user)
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
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "更新个人资料失败", err)
		return
	}
	updated.YuntuEnabled = s.isUserYuntuEffective(updated)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "修改密码失败", err)
		return
	}
	writeOK(w, nil)
}

// ==================== 部门与账号管理 ====================

func (s *Server) handleAdminSuppliersOverview(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("view") {
	case "organizations":
		orgs, groups, err := s.store.GetAdminSupplierDirectory()
		if err != nil {
			writeInternalErr(w, r, http.StatusInternalServerError, "读取供应商机构和小组失败", err)
			return
		}
		writeOK(w, map[string]any{"organizations": orgs, "groups": groups})
		return
	case "summary":
		rows, err := s.store.GetAdminSupplierBusinessSummary()
		if err != nil {
			writeInternalErr(w, r, http.StatusInternalServerError, "汇总供应商业务指标失败", err)
			return
		}
		writeOK(w, map[string]any{"byBiz": rows})
		return
	}
	overview, err := s.store.GetAdminSuppliersOverview()
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "汇总全平台供应商统计失败", err)
		return
	}
	for i := range overview.Users {
		s.enrichUserQuota(r.Context(), &overview.Users[i].User)
	}
	writeOK(w, overview)
}

func (s *Server) handleAdminSystemStatus(w http.ResponseWriter, r *http.Request) {
	uptime := int64(time.Since(s.startedAt).Seconds())
	status, err := s.store.GetAdminSystemStatus(uptime)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "采集系统状态失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "查询全平台操作日志失败", err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "查询账号列表失败", err)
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
		defaultEnabled := !req.User.IsExternalSupplier() && !model.OnlyQuarkProject(req.User.AllowedProjects)
		enabled, micros, qErr := req.Quota.resolveRequestedQuota(defaultEnabled, req.User.DefaultInitialQuotaMicros())
		if qErr != nil {
			writeErr(w, http.StatusBadRequest, qErr.Error())
			return
		}
		req.User.YuntuEnabled = enabled
		req.User.AiQuotaMicros = micros
	}
	created, err := s.store.CreateUser(req.User, req.Password)
	if err != nil {
		if errors.Is(err, model.ErrQuarkCreativeStudioLocked) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "创建账号失败", err)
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
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "用户不存在")
			return
		}
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "更新账号信息失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "重置密码失败", err)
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
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "用户不存在")
			return
		}
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "删除账号失败", err)
		return
	}
	writeOK(w, nil)
}

// ==================== 工作台与美团小说业务 ====================

func (s *Server) handleDashboardStats(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	if r.URL.Query().Get("view") == "summary" {
		if claims.Role != "admin" {
			writeErr(w, http.StatusForbidden, "仅平台管理员有权查看全平台业务汇总")
			return
		}
		metrics, err := s.store.GetWorkplaceBusinessStats()
		if err != nil {
			writeInternalErr(w, r, http.StatusInternalServerError, "加载业务指标失败", err)
			return
		}
		writeOK(w, metrics)
		return
	}
	stats, err := s.store.GetScopedDashboardStats(claims.Role, claims.BizLine, claims.AllowedProjects, claims.OrgID)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "加载统计指标失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "加载书籍列表失败", err)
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
		if strings.Contains(err.Error(), "同名同作者") {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, "书号或书籍信息已存在，请勿重复创建")
			return
		}
		writeInternalErr(w, r, http.StatusInternalServerError, "保存书籍失败", err)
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
		if strings.Contains(err.Error(), "同名同作者") {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, "书籍信息与现有记录冲突，请检查书名或作者")
			return
		}
		writeInternalErr(w, r, http.StatusInternalServerError, "更新书籍失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "切换上架状态失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "审核书籍失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "删除书籍失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "加载卷列表失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "保存卷信息失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "删除卷失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "加载章节列表失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "保存章节失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "批量导入章节失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "删除章节失败", err)
		return
	}
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "删除章节", existing.BookName, "bookId="+bookID+", chapterId="+chapterID)
	writeOK(w, nil)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetConfig()
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "读取配置失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "更新配置失败", err)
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
		writeInternalErr(w, r, http.StatusInternalServerError, "读取密钥失败", err)
		return
	}
	steps := sign.Compute(req.Params, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	writeOK(w, steps)
}

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.store.ListPullLogs(100)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "读取日志失败", err)
		return
	}
	writeOK(w, logs)
}

func (s *Server) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearPullLogs(); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "清空日志失败", err)
		return
	}
	writeOK(w, nil)
}
