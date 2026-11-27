package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
	"meituan-novel-backend/internal/store"
)

type ctxKey string

const claimsKey ctxKey = "auth_claims"

type Server struct {
	store     *store.Store
	jwtSecret string
	staticDir string
	startedAt time.Time
}

func New(st *store.Store, jwtSecret, staticDir string) *Server {
	return &Server{
		store:     st,
		jwtSecret: jwtSecret,
		staticDir: staticDir,
		startedAt: time.Now(),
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
	return json.NewDecoder(r.Body).Decode(dst)
}

func getClaims(r *http.Request) *auth.Claims {
	if v, ok := r.Context().Value(claimsKey).(*auth.Claims); ok {
		return v
	}
	return nil
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAuth 校验登录状态并实时同步数据库中的最新角色与业务线归属
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hdr := r.Header.Get("Authorization")
		token := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer"))
		if token == "" {
			token = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if token == "" {
			writeErr(w, http.StatusUnauthorized, "请先登录系统")
			return
		}
		claims, err := auth.ParseToken(s.jwtSecret, token)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, err.Error())
			return
		}
		user, err := s.store.GetUserByID(claims.UserID)
		if err != nil || user == nil || user.Status != 1 {
			writeErr(w, http.StatusUnauthorized, "账号不存在或已被停用")
			return
		}
		claims.Role = user.Role
		claims.BizLine = user.BizLine
		claims.DeptCode = user.DeptCode
		claims.AllowedProjects = user.AllowedProjects
		claims.OrgID = user.OrgID
		claims.GroupID = user.GroupID
		ctx := context.WithValue(r.Context(), claimsKey, claims)
		next(w, r.WithContext(ctx))
	}
}

// requirePlatformAdmin 仅允许平台管理部（admin）访问（严格隔离数据中心、技术中心与系统管理）
func (s *Server) requirePlatformAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		claims := getClaims(r)
		if claims == nil || claims.Role != "admin" {
			writeErr(w, http.StatusForbidden, "仅平台管理部管理员有权访问数据中心、技术中心或系统管理")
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
			isSupplier := claims.BizLine == "quark_supplier" || claims.OrgID > 1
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
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/login/account", s.handleProLogin)
	mux.HandleFunc("POST /api/login/outLogin", func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, map[string]interface{}{})
	})
	mux.HandleFunc("GET /api/currentUser", s.requireAuth(s.handleProCurrentUser))
	mux.HandleFunc("GET /api/accountSettingCurrentUser", s.requireAuth(s.handleProCurrentUser))
	mux.HandleFunc("GET /api/notices", s.requireAuth(func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, []interface{}{})
	}))
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleGetMe))
	mux.HandleFunc("PUT /api/auth/profile", s.requireAuth(s.handleUpdateProfile))
	mux.HandleFunc("PUT /api/auth/password", s.requireAuth(s.handleChangePassword))

	// 3. 工作台统计（按登录者业务线自动隔离输出）
	mux.HandleFunc("GET /api/dashboard/stats", s.requireAuth(s.handleDashboardStats))

	// 4. 美团-小说业务（仅平台管理部 或 meituan_novel 业务部）
	mtAll := s.requireBiz("meituan_novel", "biz_lead", "biz_auditor", "biz_uploader")
	mtAudit := s.requireBiz("meituan_novel", "biz_lead", "biz_auditor")
	mtLead := s.requireBiz("meituan_novel", "biz_lead")

	mux.HandleFunc("GET /api/books", mtAll(s.handleListBooks))
	mux.HandleFunc("POST /api/books", mtAll(s.handleSaveBook))
	mux.HandleFunc("PUT /api/books/{bookId}", mtAll(s.handleUpdateBook))
	mux.HandleFunc("PATCH /api/books/{bookId}/publish", mtAudit(s.handlePublishBook))
	mux.HandleFunc("PATCH /api/books/{bookId}/audit", mtAudit(s.handleAuditBook))
	mux.HandleFunc("DELETE /api/books/{bookId}", mtLead(s.handleDeleteBook))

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
	mux.HandleFunc("GET /api/quark/screenshots/{name}", qkAll(s.handleServeQuarkScreenshot))

	mux.HandleFunc("GET /api/quark/template.xlsx", qkAll(s.handleQuarkSupplierTemplate))
	mux.HandleFunc("GET /api/quark/customer-template.xlsx", qkAudit(s.handleQuarkCustomerTemplate))
	mux.HandleFunc("POST /api/quark/import/supplier", qkAll(s.handleQuarkImportSupplier))
	mux.HandleFunc("POST /api/quark/import/customer", qkAudit(s.handleQuarkImportCustomer))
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

	// 6. 数据中心（中台：真实文件上传与技能包管理 —— 严格仅平台管理部 admin 可见可操作）
	mux.HandleFunc("GET /api/datacenter/skills", s.requirePlatformAdmin(s.handleListSkills))
	mux.HandleFunc("POST /api/datacenter/skills", s.requirePlatformAdmin(s.handleSaveSkill))
	mux.HandleFunc("PUT /api/datacenter/skills/{id}", s.requirePlatformAdmin(s.handleSaveSkill))
	mux.HandleFunc("GET /api/datacenter/skills/{id}/file", s.requirePlatformAdmin(s.handleReadSkillFile))
	mux.HandleFunc("GET /api/datacenter/skills/{id}/download", s.requirePlatformAdmin(s.handleDownloadSkillZip))
	mux.HandleFunc("DELETE /api/datacenter/skills/{id}", s.requirePlatformAdmin(s.handleDeleteSkill))

	mux.HandleFunc("GET /api/datacenter/materials", s.requirePlatformAdmin(s.handleListMaterials))
	mux.HandleFunc("POST /api/datacenter/materials", s.requirePlatformAdmin(s.handleSaveMaterial))
	mux.HandleFunc("PUT /api/datacenter/materials/{id}", s.requirePlatformAdmin(s.handleSaveMaterial))
	mux.HandleFunc("GET /api/datacenter/materials/{id}/download", s.requirePlatformAdmin(s.handleDownloadMaterial))
	mux.HandleFunc("DELETE /api/datacenter/materials/{id}", s.requirePlatformAdmin(s.handleDeleteMaterial))

	// 8. 技术中心（API 密钥仓、网关配置与接口联调日志 —— 严格仅平台管理部 admin 可见可操作！）
	mux.HandleFunc("GET /api/tech/keys", s.requirePlatformAdmin(s.handleListTechKeys))
	mux.HandleFunc("POST /api/tech/keys", s.requirePlatformAdmin(s.handleSaveTechKey))
	mux.HandleFunc("PUT /api/tech/keys/{id}", s.requirePlatformAdmin(s.handleSaveTechKey))
	mux.HandleFunc("DELETE /api/tech/keys/{id}", s.requirePlatformAdmin(s.handleDeleteTechKey))

	mux.HandleFunc("GET /api/config", s.requirePlatformAdmin(s.handleGetConfig))
	mux.HandleFunc("PUT /api/config", s.requirePlatformAdmin(s.handleUpdateConfig))
	mux.HandleFunc("POST /api/debug/sign", s.requirePlatformAdmin(s.handleDebugSign))
	mux.HandleFunc("GET /api/logs", s.requirePlatformAdmin(s.handleListLogs))
	mux.HandleFunc("DELETE /api/logs", s.requirePlatformAdmin(s.handleClearLogs))

	// 9. 系统管理（部门与账号权限管理 + 全平台供应商统计 + 服务器监控 + 全平台操作日志 —— 严格仅平台管理部 admin 可见！）
	mux.HandleFunc("GET /api/admin/suppliers-overview", s.requirePlatformAdmin(s.handleAdminSuppliersOverview))
	mux.HandleFunc("GET /api/admin/system-status", s.requirePlatformAdmin(s.handleAdminSystemStatus))
	mux.HandleFunc("GET /api/admin/operation-logs", s.requirePlatformAdmin(s.handleAdminOperationLogs))
	mux.HandleFunc("GET /api/users", s.requirePlatformAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.requirePlatformAdmin(s.handleCreateUser))
	mux.HandleFunc("PUT /api/users/{id}", s.requirePlatformAdmin(s.handleAdminUpdateUser))
	mux.HandleFunc("PUT /api/users/{id}/reset-password", s.requirePlatformAdmin(s.handleAdminResetPassword))
	mux.HandleFunc("DELETE /api/users/{id}", s.requirePlatformAdmin(s.handleDeleteUser))

	// 10. 生产静态前端回退
	if s.staticDir != "" {
		if info, err := os.Stat(s.staticDir); err == nil && info.IsDir() {
			fs := http.FileServer(http.Dir(s.staticDir))
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				cleanPath := filepath.Clean(r.URL.Path)
				full := filepath.Join(s.staticDir, cleanPath)
				if st, err := os.Stat(full); err == nil && !st.IsDir() {
					fs.ServeHTTP(w, r)
					return
				}
				http.ServeFile(w, r, filepath.Join(s.staticDir, "index.html"))
			})
		}
	}

	return corsMiddleware(mux)
}

// ==================== 认证与个人中心 ====================

func toProCurrentUser(u *model.User, supplierName string) map[string]interface{} {
	avatar := "/logo.png"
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
		"name":        u.Nickname,
		"username":    u.Username,
		"avatar":      avatar,
		"avatarColor": u.AvatarColor,
		"userid":      strconv.FormatInt(u.ID, 10),
		"email":       u.Email,
		"signature":   u.Bio,
		"profile":     u.Bio,
		"title":       u.Title,
		"department":  u.Department,
		"group":       group,
		"access":      u.Role,
		"role":            u.Role,
		"bizLine":         u.BizLine,
		"deptCode":        u.DeptCode,
		"projectScopes":   u.ProjectScopes,
		"deptAllProjects": u.DeptAllProjects,
		"allowedProjects": u.AllowedProjects,
		"orgId":           u.OrgID,
		"orgName":     u.OrgName,
		"groupId":     u.GroupID,
		"groupName":   u.GroupName,
		"country":     "China",
		"phone":       u.Phone,
		"lastLoginAt": u.LastLoginAt,
		"tags": []map[string]string{
			{"key": "0", "label": u.Department},
			{"key": "1", "label": u.Title},
		},
	}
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
	var user *model.User
	u, err := s.store.GetUserByUsername(uname)
	if (err != nil || u == nil) && uname != "" {
		u, err = s.store.GetUserByPhone(uname)
	}
	if err == nil && u != nil && auth.VerifyPassword(req.Password, u.Salt, u.Password) {
		user = u
	}

	if user == nil || user.Status != 1 {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":           "error",
			"type":             "account",
			"currentAuthority": "guest",
			"success":          true,
		})
		return
	}

	s.store.TouchUserLogin(user.ID)
	token, err := auth.SignToken(s.jwtSecret, user.ID, user.Username, user.Role, user.BizLine)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发登录令牌失败")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":           "ok",
		"type":             "account",
		"currentAuthority": user.Role,
		"bizLine":          user.BizLine,
		"token":            token,
		"success":          true,
	})
}

func (s *Server) handleProCurrentUser(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	user, err := s.store.GetUserByID(claims.UserID)
	if err != nil || user == nil {
		writeErr(w, http.StatusUnauthorized, "用户不存在")
		return
	}
	cfg, _ := s.store.GetConfig()
	writeOK(w, toProCurrentUser(user, cfg.SupplierName))
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	user, err := s.store.GetUserByID(claims.UserID)
	if err != nil || user == nil {
		writeErr(w, http.StatusNotFound, "用户不存在")
		return
	}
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
	updated, err := s.store.UpdateUserProfile(claims.UserID, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新个人资料失败")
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

func (s *Server) handleListUsers(w http.ResponseWriter, _ *http.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询账号列表失败")
		return
	}
	writeOK(w, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		model.User
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	if req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "账号名称必填，且初始密码不少于 6 位")
		return
	}
	created, err := s.store.CreateUser(req.User, req.Password)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "创建账号失败: "+err.Error())
		return
	}
	writeOK(w, created)
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的用户 ID")
		return
	}
	claims := getClaims(r)
	var req model.User
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if id == claims.UserID && req.Status == 0 {
		writeErr(w, http.StatusBadRequest, "不能停用当前正在登录的自身账号")
		return
	}
	updated, err := s.store.AdminUpdateUser(id, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新账号失败")
		return
	}
	writeOK(w, updated)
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
	claims := getClaims(r)
	if claims == nil {
		return 0, 0, "", "", false
	}
	u, err := s.store.GetUserByID(claims.UserID)
	if err == nil && u != nil {
		actorName = u.Nickname
		if actorName == "" {
			actorName = u.Username
		}
		if u.Role != "admin" && u.OrgID > 1 {
			return u.ID, u.OrgID, u.OrgName, actorName, true
		}
		return u.ID, 0, "", actorName, false
	}
	return claims.UserID, 0, "", claims.Username, false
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
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, b.BookName, b.Introduction, b.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "书籍名称或简介命中业务违禁词规则：「"+hit+"」，请修改后提交")
			return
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
	existing, _ := s.store.GetBook(b.BookID)
	if existing != nil && isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权修改其他供应商机构名下的书籍")
		return
	}
	if rules, err := s.store.GetBizRuleConfig("meituan_novel"); err == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, b.BookName, b.Introduction, b.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "书籍内容命中业务违禁词规则：「"+hit+"」，请修改后保存")
			return
		}
	}
	if err := s.store.SaveBook(b); err != nil {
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
	if isSupplier {
		if existing, _ := s.store.GetBook(bookID); existing != nil && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权操作其他供应商书籍分卷")
			return
		}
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
	existing, _ := s.store.GetBook(bookID)
	if existing != nil && isSupplier && existing.OrgID != orgID {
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
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "保存章节", c.ChapterName, "bookId="+bookID)
	saved, _ := s.store.GetChapter(c.BookID, c.ChapterID)
	writeOK(w, saved)
}

func (s *Server) handleBatchChapters(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, _ := s.store.GetBook(bookID)
	if existing != nil && isSupplier && existing.OrgID != orgID {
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
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "批量拆章导入", bookID, fmt.Sprintf("成功导入 %d 章", count))
	writeOK(w, map[string]int{"imported": count})
}

func (s *Server) handleDeleteChapter(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	chapterID := r.PathValue("chapterId")
	if err := s.store.DeleteChapter(bookID, chapterID); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除章节失败")
		return
	}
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
