package server

import (
	"net/http"
	"time"
)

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
	mux.HandleFunc("POST /api/quark/dedup-check", qkAudit(s.handleDedupCheckXlsx))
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
	mux.HandleFunc("GET /api/jd/proxy-image", s.requireAuth(s.handleJdProxyImage))

	// 5B-1. 京东图文 SKU 商品采集池、画廊聚合与 AI 协同接口（严格按 jd_graphic 隔离）
	jdGraphicAll := s.requireBiz("jd_graphic", "biz_lead", "biz_auditor", "biz_uploader")
	jdGraphicAudit := s.requireInternalBiz("jd_graphic", "biz_lead", "biz_auditor")
	jdGraphicLead := s.requireBiz("jd_graphic", "biz_lead")
	mux.HandleFunc("GET /api/jd/graphic/skus", jdGraphicAll(s.handleListJdSkus))
	mux.HandleFunc("POST /api/jd/graphic/skus", jdGraphicAll(s.handleSaveJdSku))
	mux.HandleFunc("POST /api/jd/graphic/skus/import", jdGraphicAll(s.handleImportJdSkus))
	mux.HandleFunc("GET /api/jd/graphic/skus/template.xlsx", jdGraphicAll(s.handleJdSkuTemplateXlsx))
	mux.HandleFunc("GET /api/jd/graphic/skus/export.xlsx", jdGraphicAll(s.handleExportJdSkusXlsx))
	mux.HandleFunc("POST /api/jd/graphic/skus/collect-batch", jdGraphicAll(s.handleCollectJdSkusBatch))
	mux.HandleFunc("POST /api/jd/graphic/skus/shuffle-max-count", jdGraphicAll(s.handleShuffleJdSkuMaxCount))
	mux.HandleFunc("POST /api/jd/graphic/skus/prune-demo", jdGraphicLead(s.handlePruneJdDemoSkus))
	mux.HandleFunc("GET /api/jd/graphic/skus/collect-job", jdGraphicAll(s.handleGetJdCollectJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/collect-job", jdGraphicAll(s.handleStartJdCollectJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/collect-job/stop", jdGraphicAll(s.handleStopJdCollectJob))
	mux.HandleFunc("GET /api/jd/graphic/skus/{id}", jdGraphicAll(s.handleGetJdSkuDetail))
	mux.HandleFunc("PUT /api/jd/graphic/skus/{id}", jdGraphicAll(s.handleSaveJdSku))
	mux.HandleFunc("DELETE /api/jd/graphic/skus/{id}", jdGraphicLead(s.handleDeleteJdSku))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/collect", jdGraphicAll(s.handleCollectJdSku))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/manual-collect", jdGraphicAll(s.handleManualCollectJdSku))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/reference-images", jdGraphicAll(s.handleUploadJdSkuRefImages))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/filter-images", jdGraphicAll(s.handleFilterJdSkuImages))
	mux.HandleFunc("PUT /api/jd/graphic/skus/{id}/image-filter", jdGraphicAll(s.handleUpdateJdSkuImageFilter))
	mux.HandleFunc("GET /api/jd/graphic/skus/filter-job", jdGraphicAll(s.handleGetJdFilterJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/filter-job", jdGraphicAll(s.handleStartJdFilterJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/filter-job/stop", jdGraphicAll(s.handleStopJdFilterJob))
	mux.HandleFunc("GET /api/jd/graphic/skus/multiview-plan", jdGraphicAll(s.handlePlanJdSkuMultiview))
	mux.HandleFunc("GET /api/jd/graphic/skus/multiview-job", jdGraphicAll(s.handleGetJdMultiviewJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/multiview-job", jdGraphicAll(s.handleStartJdMultiviewJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/multiview-job/stop", jdGraphicAll(s.handleStopJdMultiviewJob))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/multiview", jdGraphicAll(s.handleGenerateJdSkuMultiview))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/generate-post", jdGraphicAll(s.handleGenerateJdSkuPost))
	mux.HandleFunc("GET /api/jd/graphic/sku-files/{id}/{name}", s.requireAuth(s.handleServeJdSkuRefImage))
	mux.HandleFunc("GET /api/jd/graphic/wanbang-config", jdGraphicAll(s.handleGetJdWanbangConfig))
	mux.HandleFunc("PUT /api/jd/graphic/wanbang-config", jdGraphicAudit(s.handleSaveJdWanbangConfig))
	mux.HandleFunc("POST /api/jd/graphic/wanbang-config/test", jdGraphicAll(s.handleTestJdWanbangConfig))
	mux.HandleFunc("GET /api/jd/graphic/schedule-config", jdGraphicAll(s.handleGetJdScheduleConfig))
	mux.HandleFunc("PUT /api/jd/graphic/schedule-config", jdGraphicAll(s.handleSaveJdScheduleConfig))
	mux.HandleFunc("GET /api/jd/graphic/ai-status", jdGraphicAll(s.handleGetJdGraphicAiStatus))
	mux.HandleFunc("POST /api/jd/graphic/skus/{id}/ai-plan", jdGraphicAll(s.handlePlanJdSkuDirections))
	mux.HandleFunc("POST /api/jd/graphic/ai-assist", jdGraphicAll(s.handleJdGraphicAiAssist))
	mux.HandleFunc("GET /api/jd/graphic/ai-tasks/{taskId}", jdGraphicAll(s.handleGetJdGraphicAiTask))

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
	mux.HandleFunc("POST /api/governance/databank/{bizLine}/dedup-check", s.requireAuth(s.handleGovernanceDedupCheckXlsx))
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
	mux.HandleFunc("GET /api/datacenter/builtin-skills/{id}/download", s.requireAiCenterAccess(s.handleDownloadBuiltinSkillZip))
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
	mux.HandleFunc("GET /api/tech/ai/h3-loras", s.requirePlatformAdmin(s.handleListMiniMaxH3Loras))
	mux.HandleFunc("GET /api/tech/ai/tasks", s.requirePlatformAdmin(s.handleListAiTasks))
	mux.HandleFunc("GET /api/tech/ai/tasks/{taskId}", s.requirePlatformAdmin(s.handleGetAiTask))

	// 8B. 本平台对外/内部通用开放接口 (/api/open/v1/*)
	mux.HandleFunc("GET /api/open/v1/models", s.requireOpenAPIAccess(s.handleOpenListModels))
	mux.HandleFunc("POST /api/open/v1/chat/completions", s.requireOpenAPIAccess(s.handleOpenChatCompletions))
	mux.HandleFunc("POST /api/open/v1/images/generations", s.requireOpenAPIAccess(s.handleOpenImageGenerations))
	mux.HandleFunc("GET /api/open/v1/images/loras", s.requireOpenAPIAccess(s.handleOpenListImageLoras))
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

	s.registerStaticRoutes(mux)

	return hostGateway(s.securityMiddleware(mux))
}
