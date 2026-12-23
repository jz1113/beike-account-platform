package model

import (
	"errors"
	"strings"
)

// ==================== 组织、部门与账号权限模型 ====================
// 一级内部部门 (DeptCode):
// - platform: 平台管理部（admin，全平台总控，唯一可访问「技术中心」「系统管理」，并管理全平台「AI效能中心」）
// - ali:      阿里业务部（子项目：quark_account = 夸克引入）
// - meituan:  美团业务部（子项目：meituan_novel = 美团小说）
// - jd:       京东业务部（子项目：jd_graphic = 京东图文、jd_video = 京东视频）
// - supplier: 各子项目专属合作供应商（orgId > 1，严格隔离于所属单个子项目及自身机构）
//
// Role:
// - admin:        平台超级管理员
// - biz_lead:     部门/项目主管（所授权子项目下上传、终审、导出分发、规则与供应商管理、删除）
// - biz_auditor:  业务审核运营（所授权子项目下上传、终审、导出与分发）
// - biz_uploader: 数据上传运营（所授权子项目下录入导入提审）

const MicrosPerAiPoint int64 = 1_000_000

const QuarkProjectKey = "quark_account"

var ErrQuarkCreativeStudioLocked = errors.New("夸克引入项目不开放创作工具")

// OnlyQuarkProject 判断已规范化的项目列表是否仅包含夸克引入。
func OnlyQuarkProject(projects []string) bool {
	return len(projects) == 1 && projects[0] == QuarkProjectKey
}

type User struct {
	ID                int64    `json:"id"`
	Username          string   `json:"username"`
	Password          string   `json:"-"`
	Salt              string   `json:"-"`
	Nickname          string   `json:"nickname"`
	Email             string   `json:"email"`
	Phone             string   `json:"phone"`
	Department        string   `json:"department"`
	Title             string   `json:"title"`
	AvatarColor       string   `json:"avatarColor"`
	Bio               string   `json:"bio"`
	Role              string   `json:"role"`
	BizLine           string   `json:"bizLine"`
	DeptCode          string   `json:"deptCode"`
	ProjectScopes     string   `json:"projectScopes"`
	DeptAllProjects   bool     `json:"deptAllProjects"`
	AllowedProjects   []string `json:"allowedProjects"`
	OrgID             int64    `json:"orgId"`
	OrgName           string   `json:"orgName"`
	GroupID           int64    `json:"groupId"`
	GroupName         string   `json:"groupName"`
	Status            int      `json:"status"`
	TokenVersion      int      `json:"-"`
	MustChangePwd     bool     `json:"mustChangePwd"`
	YuntuEnabled      bool     `json:"yuntuEnabled"`
	HasExplicitYuntu  bool     `json:"-"`
	AiQuotaMicros     int64    `json:"aiQuotaMicros"`
	AiQuotaPoints     float64  `json:"aiQuotaPoints"`
	AiUsedPoints      float64  `json:"aiUsedPoints"`
	AiReservedPoints  float64  `json:"aiReservedPoints"`
	AiAvailablePoints float64  `json:"aiAvailablePoints"`
	LastLoginAt       int64    `json:"lastLoginAt"`
	CreatedAt         int64    `json:"createdAt"`
}

// IsExternalSupplier 判断账号是否为外部合作供应商成员
func (u *User) IsExternalSupplier() bool {
	if u == nil || u.Role == "admin" {
		return false
	}
	return u.DeptCode == "supplier" || u.BizLine == "quark_supplier" || u.OrgID > 1
}

// DefaultInitialQuotaMicros 返回各角色默认的有限 AI 算力总额度（微积分）
func (u *User) DefaultInitialQuotaMicros() int64 {
	if u == nil {
		return 0
	}
	if u.IsExternalSupplier() {
		return 0
	}
	switch u.Role {
	case "admin":
		return 10000 * MicrosPerAiPoint
	case "biz_lead":
		return 2000 * MicrosPerAiPoint
	default:
		return 500 * MicrosPerAiPoint
	}
}

// HydrateQuotaFromRaw 根据数据库原始字段（-1 表示按角色默认规则）计算并填充用户配额展示字段
func (u *User) HydrateQuotaFromRaw(rawEnabled int, rawMicros int64) {
	if u == nil {
		return
	}
	if OnlyQuarkProject(u.AllowedProjects) {
		u.YuntuEnabled = false
	} else if rawEnabled < 0 {
		u.YuntuEnabled = !u.IsExternalSupplier()
	} else {
		u.YuntuEnabled = rawEnabled == 1
	}
	if rawMicros < 0 {
		u.AiQuotaMicros = u.DefaultInitialQuotaMicros()
	} else {
		u.AiQuotaMicros = rawMicros
	}
	u.AiQuotaPoints = float64(u.AiQuotaMicros) / float64(MicrosPerAiPoint)
	u.AiAvailablePoints = u.AiQuotaPoints
}

func DeptProjects(deptCode string) []string {
	switch deptCode {
	case "ali":
		return []string{"quark_account"}
	case "meituan":
		return []string{"meituan_novel"}
	case "jd":
		return []string{"jd_graphic", "jd_video"}
	case "platform":
		return []string{"quark_account", "meituan_novel", "jd_graphic", "jd_video"}
	default:
		return nil
	}
}

func DeptDefaultName(deptCode string) string {
	switch deptCode {
	case "platform":
		return "平台管理部"
	case "ali":
		return "阿里业务部"
	case "meituan":
		return "美团业务部"
	case "jd":
		return "京东业务部"
	default:
		return "业务部"
	}
}

func InferDeptFromProject(bizLine string) string {
	switch strings.TrimSpace(bizLine) {
	case "quark_account", "quark_supplier":
		return "ali"
	case "jd_graphic", "jd_video":
		return "jd"
	case "meituan_novel":
		return "meituan"
	default:
		return "meituan"
	}
}

// HydrateDeptAndScopes 规范化一级大厂部门、子项目授权范围及兼容字段 BizLine/OrgID
func (u *User) HydrateDeptAndScopes() {
	if u.Role == "admin" {
		if strings.TrimSpace(u.Nickname) == "" {
			u.Nickname = strings.TrimSpace(u.Username)
		}
		u.DeptCode = "platform"
		u.ProjectScopes = "*"
		u.DeptAllProjects = true
		u.AllowedProjects = DeptProjects("platform")
		u.BizLine = "ALL"
		u.OrgID = 0
		u.GroupID = 0
		trimmedDept := strings.TrimSpace(u.Department)
		if trimmedDept == "" || trimmedDept == "业务部" || strings.Contains(trimmedDept, "业务部") {
			u.Department = "平台管理部"
		}
		trimmedAdminTitle := strings.TrimSpace(u.Title)
		if trimmedAdminTitle == "" || trimmedAdminTitle == "业务运营" || trimmedAdminTitle == "业务主管" || trimmedAdminTitle == "审核运营" || trimmedAdminTitle == "上传运营" {
			u.Title = "超级管理员"
		}
		return
	}

	if strings.TrimSpace(u.Nickname) == "" {
		u.Nickname = strings.TrimSpace(u.Username)
	}

	if u.Role == "c_user" {
		u.DeptCode, u.BizLine, u.ProjectScopes = "", "", ""
		u.DeptAllProjects, u.AllowedProjects = false, nil
		u.OrgID, u.GroupID = 0, 0
		return
	}

	// 外部合作供应商：支持单子项目或多子项目授权（如京东图文+京东视频或跨业务签约）
	if u.IsExternalSupplier() {
		u.DeptCode = "supplier"
		u.DeptAllProjects = false
		projs := NormalizeSupplierProjects(u.ProjectScopes, u.BizLine)
		u.AllowedProjects = projs
		u.ProjectScopes = strings.Join(projs, ",")
		if len(projs) == 1 && projs[0] == "quark_account" {
			u.BizLine = "quark_supplier"
		} else if len(projs) > 0 {
			u.BizLine = projs[0]
		}
		trimmedSupTitle := strings.TrimSpace(u.Title)
		if trimmedSupTitle == "" || trimmedSupTitle == "机构管理员" || trimmedSupTitle == "审核" || trimmedSupTitle == "提报人" || trimmedSupTitle == "提报专员" {
			switch u.Role {
			case "biz_lead":
				u.Title = "机构管理员"
			case "biz_auditor":
				u.Title = "审核"
			default:
				u.Title = "提报人"
			}
		}
		return
	}

	// 内部业务部门员工（支持跨阿里/美团/京东多子项目勾选授权，同时向下兼容历史 "*" 写法）
	if u.Role != "biz_lead" && u.Role != "biz_auditor" && u.Role != "biz_uploader" {
		u.Role = "biz_uploader"
	}

	allProjects := []string{"quark_account", "meituan_novel", "jd_graphic", "jd_video"}
	validSet := map[string]bool{
		"quark_account": true,
		"meituan_novel": true,
		"jd_graphic":    true,
		"jd_video":      true,
	}

	rawScopes := strings.TrimSpace(u.ProjectScopes)
	var picked []string
	if rawScopes == "*" {
		dept := strings.TrimSpace(u.DeptCode)
		if dept != "ali" && dept != "meituan" && dept != "jd" {
			dept = InferDeptFromProject(u.BizLine)
		}
		picked = append([]string(nil), DeptProjects(dept)...)
	} else {
		source := rawScopes
		if source == "" {
			source = strings.TrimSpace(u.BizLine)
		}
		seen := map[string]bool{}
		for _, part := range strings.Split(source, ",") {
			p := strings.TrimSpace(part)
			if p != "" && validSet[p] && !seen[p] {
				seen[p] = true
			}
		}
		for _, p := range allProjects {
			if seen[p] {
				picked = append(picked, p)
			}
		}
		if len(picked) == 0 {
			dept := strings.TrimSpace(u.DeptCode)
			if dept != "ali" && dept != "meituan" && dept != "jd" {
				dept = InferDeptFromProject(u.BizLine)
			}
			if deptProjs := DeptProjects(dept); len(deptProjs) > 0 {
				picked = append(picked, deptProjs[0])
			} else {
				picked = append(picked, InferDeptFromProject("meituan_novel"))
			}
		}
	}

	u.AllowedProjects = picked
	u.ProjectScopes = strings.Join(picked, ",")

	deptOrder := []string{"ali", "meituan", "jd"}
	deptSeen := map[string]bool{}
	for _, p := range picked {
		deptSeen[InferDeptFromProject(p)] = true
	}
	coveredDepts := make([]string, 0, len(deptOrder))
	for _, d := range deptOrder {
		if deptSeen[d] {
			coveredDepts = append(coveredDepts, d)
		}
	}

	trimmedDeptCode := strings.TrimSpace(u.DeptCode)
	if !deptSeen[trimmedDeptCode] {
		u.DeptCode = InferDeptFromProject(picked[0])
	} else {
		u.DeptCode = trimmedDeptCode
	}

	u.DeptAllProjects = len(coveredDepts) == 1 && len(u.AllowedProjects) == len(DeptProjects(coveredDepts[0]))
	if len(coveredDepts) == 1 {
		u.Department = DeptDefaultName(coveredDepts[0])
	} else {
		deptNames := make([]string, 0, len(coveredDepts))
		for _, d := range coveredDepts {
			deptNames = append(deptNames, DeptDefaultName(d))
		}
		u.Department = strings.Join(deptNames, " / ")
	}

	if len(u.AllowedProjects) > 0 {
		u.BizLine = u.AllowedProjects[0]
	}
	if u.HasProject("quark_account") {
		u.OrgID = 1
	} else {
		u.OrgID = 0
	}
	u.GroupID = 0

	trimmedTitle := strings.TrimSpace(u.Title)
	if trimmedTitle == "" || trimmedTitle == "超级管理员" || trimmedTitle == "业务运营" || trimmedTitle == "业务主管" || trimmedTitle == "审核运营" || trimmedTitle == "上传运营" {
		switch u.Role {
		case "biz_lead":
			u.Title = "业务主管"
		case "biz_auditor":
			u.Title = "审核运营"
		default:
			u.Title = "上传运营"
		}
	}
}

func (u *User) HasProject(projectKey string) bool {
	if u == nil || u.Role == "c_user" {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	for _, p := range u.AllowedProjects {
		if p == projectKey {
			return true
		}
	}
	return u.BizLine == projectKey || (projectKey == "quark_account" && u.BizLine == "quark_supplier")
}

// ==================== 1. 美团-小说业务 ====================

type Book struct {
	BookID                string `json:"bookId"`
	BookName              string `json:"bookName"`
	AuthorName            string `json:"authorName"`
	CoverImageURL         string `json:"coverImageUrl"`
	Introduction          string `json:"introduction"`
	Cate1Name             string `json:"cate1Name"`
	Cate2Name             string `json:"cate2Name"`
	Cate3Name             string `json:"cate3Name,omitempty"`
	WordCount             int64  `json:"wordCount"`
	Keyword               string `json:"keyword"`
	BookTag               string `json:"bookTag"`
	BookStatus            int    `json:"bookStatus"`
	Rank                  int    `json:"rank"`
	Grade                 string `json:"grade"`
	IsShort               bool   `json:"isShort"`
	IsPaid                bool   `json:"isPaid"`
	PriceType             *int   `json:"priceType,omitempty"`
	Price                 *int   `json:"price,omitempty"`
	LastChapterUpdateTime int64  `json:"lastChapterUpdateTime"`
	PublishedToMeituan    bool   `json:"publishedToMeituan"`
	AuditStatus           string `json:"auditStatus"`
	ChapterCount          int    `json:"chapterCount"`
	OrgID                 int64  `json:"orgId"`
	OrgName               string `json:"orgName"`
	UploaderName          string `json:"uploaderName"`
	SourceURL             string `json:"sourceUrl"`
	SourceBookID          string `json:"sourceBookId"`
	RecommendTitle        string `json:"recommendTitle"`
	TargetWordCount       int64  `json:"targetWordCount"`
	ContentStatus         string `json:"contentStatus"`
	TxtFilePath           string `json:"txtFilePath"`
}

type Volume struct {
	BookID      string `json:"bookId"`
	VolumeID    string `json:"volumeId"`
	VolumeName  string `json:"volumeName"`
	VolumeIndex int    `json:"volumeIndex"`
}

type Chapter struct {
	BookID       string `json:"bookId"`
	ChapterID    string `json:"chapterId"`
	VolumeID     string `json:"volumeId"`
	ChapterName  string `json:"chapterName"`
	ChapterIndex int    `json:"chapterIndex"`
	WordCount    int64  `json:"wordCount"`
	UpdateTime   int64  `json:"updateTime"`
	IsPaid       bool   `json:"isPaid"`
	Price        *int   `json:"price,omitempty"`
	FreeViewRate *int   `json:"freeViewRate,omitempty"`
	Content      string `json:"content"`
}

// ==================== 2. 夸克-账号引入业务（全量迁移自本地夸克引入项目） ====================

// NormalizeSupplierProjects 规范化供应商机构或成员的多子项目授权列表（保留合法项目且去重保序）
func NormalizeSupplierProjects(projectScopes, fallbackBizLine string) []string {
	validProjects := map[string]bool{
		"quark_account": true,
		"meituan_novel": true,
		"jd_graphic":    true,
		"jd_video":      true,
	}
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	addProj := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "quark_supplier" || p == "" {
			p = "quark_account"
		}
		if validProjects[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if strings.TrimSpace(projectScopes) != "" && strings.TrimSpace(projectScopes) != "*" {
		for _, part := range strings.Split(projectScopes, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				addProj(p)
			}
		}
	}
	if len(out) == 0 {
		fb := strings.TrimSpace(fallbackBizLine)
		if fb == "" || fb == "quark_supplier" || fb == "ALL" {
			fb = "quark_account"
		}
		addProj(fb)
	}
	if len(out) == 0 {
		out = append(out, "quark_account")
	}
	return out
}

// 2.1 供应商机构、群组与准入设置
type QuarkOrg struct {
	AiAllocatedMicros int64    `json:"aiAllocatedMicros"`
	AiBudgetMicros    int64    `json:"aiBudgetMicros"`
	AiBudgetPoints    float64  `json:"aiBudgetPoints"`
	AiAllocatedPoints float64  `json:"aiAllocatedPoints"`
	AiRemainingPoints float64  `json:"aiRemainingPoints"`
	ID                int64    `json:"id"`
	Name              string   `json:"name"`
	Kind              string   `json:"kind"` // BEIKE | SUPPLIER
	BizLine           string   `json:"bizLine"`
	ProjectScopes     string   `json:"projectScopes"`
	AllowedProjects   []string `json:"allowedProjects"`
	Active            bool     `json:"active"`
	GroupCount        int      `json:"groupCount"`
	UserCount         int      `json:"userCount"`
	AccountCount      int      `json:"accountCount"`
	CreatedAt         int64    `json:"createdAt"`
}

func (o *QuarkOrg) HydrateOrgScopes() {
	if o == nil {
		return
	}
	projs := NormalizeSupplierProjects(o.ProjectScopes, o.BizLine)
	o.AllowedProjects = projs
	o.ProjectScopes = strings.Join(projs, ",")
	if len(projs) > 0 {
		o.BizLine = projs[0]
	}
}

func (o *QuarkOrg) HasProject(proj string) bool {
	if o == nil {
		return false
	}
	for _, p := range o.AllowedProjects {
		if p == proj {
			return true
		}
	}
	return o.BizLine == proj
}

type QuarkGroup struct {
	ID        int64  `json:"id"`
	OrgID     int64  `json:"orgId"`
	OrgName   string `json:"orgName"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
}

type QuarkAdmissionSettings struct {
	MinFollowersDouyin      int64 `json:"minFollowersDouyin"`
	MinFollowersXiaohongshu int64 `json:"minFollowersXiaohongshu"`
	MinFollowersBilibili    int64 `json:"minFollowersBilibili"`
	MinWorks                int64 `json:"minWorks"`
}

// 2.2 在线可配置 Excel 导入模板（6 大类模板，支持自定义列名、列序及保留历史版本表头兼容）
type ImportTemplateColumn struct {
	Field  string `json:"field"`
	Header string `json:"header"`
}

type ImportTemplateInfo struct {
	Kind           string                 `json:"kind"`
	BizLine        string                 `json:"bizLine"`
	Category       string                 `json:"category"` // SUBMISSION | DATABANK | CALIBRATION
	Title          string                 `json:"title"`
	Filename       string                 `json:"filename"`
	Version        int                    `json:"version"`
	SystemFields   []string               `json:"systemFields"`
	RequiredFields []string               `json:"requiredFields"`
	Columns        []ImportTemplateColumn `json:"columns"`
	HasCustomFile  bool                   `json:"hasCustomFile"`
	UpdatedAt      int64                  `json:"updatedAt"`
}

// 2.3 账号提报、历史查重库导入与原始行对账
type QuarkImportBatch struct {
	ID                      int64  `json:"id"`
	OrgID                   int64  `json:"orgId"`
	OrgName                 string `json:"orgName"`
	GroupID                 int64  `json:"groupId"`
	GroupName               string `json:"groupName"`
	ActorID                 int64  `json:"actorId"`
	ActorName               string `json:"actorName"`
	Kind                    string `json:"kind"` // SUPPLIER | HISTORY
	Filename                string `json:"filename"`
	FileHash                string `json:"fileHash"`
	State                   string `json:"state"` // COMPLETED | FAILED
	Total                   int    `json:"total"`
	Accepted                int    `json:"accepted"`
	Rejected                int    `json:"rejected"`
	Duplicates              int    `json:"duplicates"`
	KeysAdded               int    `json:"keysAdded"`
	MinFollowersDouyin      int64  `json:"minFollowersDouyin"`
	MinFollowersXiaohongshu int64  `json:"minFollowersXiaohongshu"`
	MinFollowersBilibili    int64  `json:"minFollowersBilibili"`
	MinWorks                int64  `json:"minWorks"`
	Error                   string `json:"error"`
	CreatedAt               int64  `json:"createdAt"`
}

type QuarkHistoryRecord struct {
	ID        int64  `json:"id"`
	BatchID   int64  `json:"batchId"`
	Filename  string `json:"filename"`
	Platform  string `json:"platform"`
	Nickname  string `json:"nickname"`
	AccountID string `json:"accountId"`
	Homepage  string `json:"homepage"`
	CreatedAt int64  `json:"createdAt"`
}

type QuarkDashboardOrgStat struct {
	OrgID            int64  `json:"orgId"`
	OrgName          string `json:"orgName"`
	Total            int    `json:"total"`
	PendingReview    int    `json:"pendingReview"`
	Approved         int    `json:"approved"`
	Rejected         int    `json:"rejected"`
	Exported         int    `json:"exported"`
	Distributed      int    `json:"distributed"`
	CustomerApproved int    `json:"customerApproved"`
	CustomerRejected int    `json:"customerRejected"`
	CustomerSA       int    `json:"customerSA"`
}

type QuarkDashboardMakerStat struct {
	OrgID            int64  `json:"orgId"`
	OrgName          string `json:"orgName"`
	GroupName        string `json:"groupName"`
	Reporter         string `json:"reporter"`
	Total            int    `json:"total"`
	Approved         int    `json:"approved"`
	Rejected         int    `json:"rejected"`
	Distributed      int    `json:"distributed"`
	CustomerApproved int    `json:"customerApproved"`
}

type QuarkDashboardAnalytics struct {
	Summary       QuarkAccountSummary       `json:"summary"`
	LevelStats    map[string]int            `json:"levelStats"`
	Organizations []QuarkDashboardOrgStat   `json:"organizations"`
	Makers        []QuarkDashboardMakerStat `json:"makers"`
}

type QuarkReviewFilterOptions struct {
	Total int `json:"total"`
	Users []struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `json:"users"`
	Dates []struct {
		Date  string `json:"date"`
		Count int    `json:"count"`
	} `json:"dates"`
}

type QuarkReviewReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type QuarkReviewDailyOrgStat struct {
	OrgID        int64                    `json:"orgId"`
	OrgName      string                   `json:"orgName"`
	Approved     int                      `json:"approved"`
	Rejected     int                      `json:"rejected"`
	Total        int                      `json:"total"`
	ApproveRate  float64                  `json:"approveRate"`
	RejectRate   float64                  `json:"rejectRate"`
	RejectShare  float64                  `json:"rejectShare"`
	ApproveShare float64                  `json:"approveShare"`
	TopReasons   []QuarkReviewReasonCount `json:"topReasons"`
}

type QuarkReviewDailyStats struct {
	Date           string                    `json:"date"`
	ApprovedCount  int                       `json:"approvedCount"`
	RejectedCount  int                       `json:"rejectedCount"`
	ReviewedCount  int                       `json:"reviewedCount"`
	TopRejectedOrg *QuarkReviewDailyOrgStat  `json:"topRejectedOrg"`
	TopApprovedOrg *QuarkReviewDailyOrgStat  `json:"topApprovedOrg"`
	Orgs           []QuarkReviewDailyOrgStat `json:"orgs"`
}

type QuarkSourceRow struct {
	ID        int64    `json:"id"`
	BatchID   int64    `json:"batchId"`
	OrgID     int64    `json:"orgId"`
	OrgName   string   `json:"orgName"`
	RowNo     int      `json:"rowNo"`
	Raw       []string `json:"raw"`
	Platform  string   `json:"platform"`
	Nickname  string   `json:"nickname"`
	AccountID string   `json:"accountId"`
	Homepage  string   `json:"homepage"`
	URLKey    string   `json:"urlKey"`
	Followers *int64   `json:"followers"`
	Works     string   `json:"works"`
	Category  string   `json:"category"`
	Reporter  string   `json:"reporter"`
	Outcome   string   `json:"outcome"` // ACCEPTED | REJECTED | DUPLICATE
	Reason    string   `json:"reason"`
}

// 2.4 提报账号主表、终审与交付导出
type QuarkAccount struct {
	ID                   int64  `json:"id"`
	OrgID                int64  `json:"orgId"`
	OrgName              string `json:"orgName"`
	GroupID              int64  `json:"groupId"`
	GroupName            string `json:"groupName"`
	ActorID              int64  `json:"actorId"`
	CreatorName          string `json:"creatorName"`
	SourceRowID          int64  `json:"sourceRowId"`
	Platform             string `json:"platform"`
	Nickname             string `json:"nickname"`
	AccountID            string `json:"accountId"`
	Homepage             string `json:"homepage"`
	URLKey               string `json:"urlKey"`
	Followers            *int64 `json:"followers"`
	Works                string `json:"works"`
	Category             string `json:"category"`
	Reporter             string `json:"reporter"`
	Status               string `json:"status"`      // READY | REJECTED | EXPORTED
	ReviewState          string `json:"reviewState"` // PENDING | APPROVED | REJECTED
	Reason               string `json:"reason"`
	CustomerLevel        string `json:"customerLevel"`
	CustomerAuditStatus  string `json:"customerAuditStatus"`
	DistributeTime       string `json:"distributeTime"`
	CustomerRejectReason string `json:"customerRejectReason"`
	CustomerNote         string `json:"customerNote"`
	CustomerManual       bool   `json:"customerManual"`
	CustomerManualAt     int64  `json:"customerManualAt"`
	DistributedAt        int64  `json:"distributedAt"`
	ImportedAt           int64  `json:"importedAt"`
	CreatedAt            int64  `json:"createdAt"`
}

type QuarkAccountSummary struct {
	Total            int `json:"total"`
	PendingReview    int `json:"pendingReview"`
	ReadyExport      int `json:"readyExport"`
	Exported         int `json:"exported"`
	Rejected         int `json:"rejected"`
	Distributed      int `json:"distributed"`
	CustomerApproved int `json:"customerApproved"`
	CustomerRejected int `json:"customerRejected"`
	CustomerPending  int `json:"customerPending"`
	DedupKeyCount    int `json:"dedupKeyCount"`
	HistoryRowCount  int `json:"historyRowCount"`
}

type QuarkReviewLog struct {
	ID            int64  `json:"id"`
	AccountID     int64  `json:"accountId"`
	Platform      string `json:"platform"`
	Nickname      string `json:"nickname"`
	ExtID         string `json:"extId"`
	Homepage      string `json:"homepage"`
	OrgName       string `json:"orgName"`
	Reviewer      string `json:"reviewer"`
	Decision      string `json:"decision"`
	Note          string `json:"note"`
	AccountStatus string `json:"accountStatus"`
	ReviewState   string `json:"reviewState"`
	CreatedAt     int64  `json:"createdAt"`
}

type QuarkExportBatch struct {
	ID          int64  `json:"id"`
	ActorID     int64  `json:"actorId"`
	ActorName   string `json:"actorName"`
	RequestKey  string `json:"requestKey"`
	AutoConfirm bool   `json:"autoConfirm"`
	Note        string `json:"note"`
	Accepted    int    `json:"accepted"`
	Rejected    int    `json:"rejected"`
	OrgName     string `json:"orgName"`
	BatchDay    string `json:"batchDay"`
	CreatedAt   int64  `json:"createdAt"`
}

// 2.5 16 列客户评级分发与人工修正
type CustomerRatingState struct {
	Level        string `json:"level"`
	AuditStatus  string `json:"auditStatus"`
	RejectReason string `json:"rejectReason"`
	Note         string `json:"note"`
}

type DistributionRow struct {
	DistributionMatch
	SheetName         string `json:"sheetName,omitempty"`
	RowNo             int    `json:"rowNo"`
	Platform          string `json:"platform"`
	InvalidStatus     string `json:"invalidStatus"`
	Nickname          string `json:"nickname"`
	Homepage          string `json:"homepage"`
	DupAcrossPlatform string `json:"dupAcrossPlatform"`
	AccountID         string `json:"accountId"`
	Level             string `json:"level"`
	Followers         string `json:"followers"`
	Works             string `json:"works"`
	AuditStatus       string `json:"auditStatus"`
	DupStatus         string `json:"dupStatus"`
	SubmitTime        string `json:"submitTime"`
	UploadStatus      string `json:"uploadStatus"`
	RejectReason      string `json:"rejectReason"`
	Note              string `json:"note"`
	DistributeTime    string `json:"distributeTime"`
}

// DistributionMatch 由服务端按当前账号库生成，每次匹配重新计算。
type DistributionMatch struct {
	URLKey              string               `json:"-"`
	PreviousDay         string               `json:"-"`
	Matched             bool                 `json:"matched"`
	MatchedOrgID        int64                `json:"matchedOrgId"`
	MatchedOrgName      string               `json:"matchedOrgName"`
	MatchedReporter     string               `json:"matchedReporter"`
	MatchedCategory     string               `json:"matchedCategory"`
	MatchedInternalID   int64                `json:"matchedInternalId"`
	MatchedFromAccounts bool                 `json:"matchedFromAccounts"`
	MatchedExported     bool                 `json:"matchedExported"`
	Conflict            bool                 `json:"conflict"`
	CurrentRating       *CustomerRatingState `json:"currentRating,omitempty"`
}

type OrgDistributeStat struct {
	OrgID    int64  `json:"orgId"`
	OrgName  string `json:"orgName"`
	Total    int    `json:"total"`
	Approved int    `json:"approved"`
	Rejected int    `json:"rejected"`
	Pending  int    `json:"pending"`
}

type DistributionSummary struct {
	HistoryMatchedRows int                 `json:"historyMatchedRows"`
	TotalRows          int                 `json:"totalRows"`
	MatchedRows        int                 `json:"matchedRows"`
	UnmatchedRows      int                 `json:"unmatchedRows"`
	ApprovedRows       int                 `json:"approvedRows"`
	RejectedRows       int                 `json:"rejectedRows"`
	PendingRows        int                 `json:"pendingRows"`
	ConflictRows       int                 `json:"conflictRows"`
	SkippedUnexported  int                 `json:"skippedUnexported"`
	LevelStats         map[string]int      `json:"levelStats"`
	OrgStats           []OrgDistributeStat `json:"orgStats"`
	HighlightColumns   []string            `json:"highlightColumns"`
	CurrentBeijingDay  string              `json:"currentBeijingDay"`
}

type DistributionBatch struct {
	ID                int64  `json:"id"`
	ActorName         string `json:"actorName"`
	Filename          string `json:"filename"`
	Total             int    `json:"total"`
	Matched           int    `json:"matched"`
	Synced            int    `json:"synced"`
	SkippedUnexported int    `json:"skippedUnexported"`
	Approved          int    `json:"approved"`
	Rejected          int    `json:"rejected"`
	CreatedAt         int64  `json:"createdAt"`
}

type CustomerRatingEdit struct {
	ID        int64               `json:"id"`
	AccountID int64               `json:"accountId"`
	Source    string              `json:"source"` // MANUAL | SHEET_OVERRIDE
	Before    CustomerRatingState `json:"before"`
	After     CustomerRatingState `json:"after"`
	Reason    string              `json:"reason"`
	ActorName string              `json:"actorName"`
	CreatedAt int64               `json:"createdAt"`
}

// 2.6 夸克授权、官方授权库与高价值账号池
type QuarkAuthItem struct {
	ID                 int64  `json:"id"`
	OrgID              int64  `json:"orgId"`
	SupplierName       string `json:"supplierName"`
	Nature             string `json:"nature"`
	Reporter           string `json:"reporter"`
	QuarkNickname      string `json:"quarkNickname"`
	QuarkID            string `json:"quarkId"`
	Domain             string `json:"domain"`
	Platform           string `json:"platform"`
	ExternalNickname   string `json:"externalNickname"`
	ExternalID         string `json:"externalId"`
	Homepage           string `json:"homepage"`
	URLKey             string `json:"urlKey"`
	SupplierLevel      string `json:"supplierLevel"`
	SubmitAuthAt       string `json:"submitAuthAt"`
	LinkedAt           string `json:"linkedAt"`
	AuthDouyin         string `json:"authDouyin"`
	AuthXiaohongshu    string `json:"authXiaohongshu"`
	AuthDianping       string `json:"authDianping"`
	AuthCtrip          string `json:"authCtrip"`
	PlatformAuth       string `json:"platformAuth"`
	CustomerLevel      string `json:"customerLevel"`
	AccountLevel       string `json:"accountLevel"`
	AccountLevelManual bool   `json:"accountLevelManual"`
	AuditStatus        string `json:"auditStatus"`
	AuditNote          string `json:"auditNote"`
	Source             string `json:"source"`
	CreatedAt          int64  `json:"createdAt"`
	UpdatedAt          int64  `json:"updatedAt"`
}

type QuarkAuthLibraryItem struct {
	ID              int64  `json:"id"`
	Platform        string `json:"platform"`
	URLKey          string `json:"urlKey"`
	Homepage        string `json:"homepage"`
	ExternalID      string `json:"externalId"`
	AccountName     string `json:"accountName"`
	AuthorName      string `json:"authorName"`
	Domain          string `json:"domain"`
	CustomerLevel   string `json:"customerLevel"`
	SubmitAuthAt    string `json:"submitAuthAt"`
	LinkedAt        string `json:"linkedAt"`
	PlatformAuth    string `json:"platformAuth"`
	AuthDouyin      string `json:"authDouyin"`
	AuthXiaohongshu string `json:"authXiaohongshu"`
	AuthDianping    string `json:"authDianping"`
	AuthCtrip       string `json:"authCtrip"`
	BatchID         int64  `json:"batchId"`
	Filename        string `json:"filename"`
	UpdatedAt       int64  `json:"updatedAt"`
}

type QuarkAuthEvent struct {
	ID              int64  `json:"id"`
	AuthorizationID int64  `json:"authorizationId"`
	ActorName       string `json:"actorName"`
	Action          string `json:"action"`
	Detail          string `json:"detail"`
	CreatedAt       int64  `json:"createdAt"`
}

type QuarkBatchException struct {
	Sheet    string `json:"sheet"`
	RowNo    int    `json:"rowNo"`
	Platform string `json:"platform"`
	Homepage string `json:"homepage"`
	Reason   string `json:"reason"`
}

type QuarkBatchItem struct {
	ID           int64                 `json:"id"`
	OrgID        int64                 `json:"orgId"`
	Kind         string                `json:"kind"` // SUPPLIER | CUSTOMER | HIGH_VALUE
	Filename     string                `json:"filename"`
	SupplierName string                `json:"supplierName"`
	OperatorName string                `json:"operatorName"`
	Total        int                   `json:"total"`
	Matched      int                   `json:"matched"`
	CreatedCount int                   `json:"createdCount"`
	Rejected     int                   `json:"rejected"`
	SheetIssues  int                   `json:"sheetIssues"`
	Exceptions   []QuarkBatchException `json:"exceptions"`
	CreatedAt    int64                 `json:"createdAt"`
}

type QuarkSummary struct {
	Total             int `json:"total"`
	PendingLink       int `json:"pendingLink"`
	LinkedCount       int `json:"linkedCount"`
	AuthSuccess       int `json:"authSuccess"`
	AuthPending       int `json:"authPending"`
	AuthFailed        int `json:"authFailed"`
	AuthRevoked       int `json:"authRevoked"`
	Year2025Count     int `json:"year2025Count"`
	HighValueCount    int `json:"highValueCount"`
	DouyinTotal       int `json:"douyinTotal"`
	DouyinSuccess     int `json:"douyinSuccess"`
	DouyinFailed      int `json:"douyinFailed"`
	XhsTotal          int `json:"xhsTotal"`
	XhsSuccess        int `json:"xhsSuccess"`
	XhsFailed         int `json:"xhsFailed"`
	PendingAuditCount int `json:"pendingAuditCount"`
	LibraryTotal      int `json:"libraryTotal"`
}

type QuarkHighValueItem struct {
	ID               int64  `json:"id"`
	Platform         string `json:"platform"`
	Nickname         string `json:"nickname"`
	Homepage         string `json:"homepage"`
	URLKey           string `json:"urlKey"`
	ExternalID       string `json:"externalId"`
	AccountLevel     string `json:"accountLevel"`
	AssignedOrgID    int64  `json:"assignedOrgId"`
	AssignedSupplier string `json:"assignedSupplier"`
	AssignedAt       int64  `json:"assignedAt"`
	Note             string `json:"note"`
	UpdatedAt        int64  `json:"updatedAt"`
}

type QuarkHighValueEvent struct {
	ID        int64  `json:"id"`
	AccountID int64  `json:"accountId"`
	ActorName string `json:"actorName"`
	Action    string `json:"action"`
	FromOrg   string `json:"fromOrg"`
	ToOrg     string `json:"toOrg"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"createdAt"`
}

type QuarkHighValueLinkMatch struct {
	Input         string `json:"input"`
	Matched       bool   `json:"matched"`
	NormalizedURL string `json:"normalizedUrl,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

type QuarkHighValueNoteOption struct {
	Note  string `json:"note"`
	Count int    `json:"count"`
}

// QuarkPublicPoolItem 公共账号池账号记录，字段顺序对应公共账号池 16 列导入模板。
type QuarkPublicPoolItem struct {
	ID                  int64  `json:"id"`
	SerialNo            string `json:"serialNo"`
	Platform            string `json:"platform"`
	InvalidData         string `json:"invalidData"`
	Nickname            string `json:"nickname"`
	Homepage            string `json:"homepage"`
	URLKey              string `json:"urlKey"`
	CrossPlatformDup    string `json:"crossPlatformDup"`
	ExternalID          string `json:"externalId"`
	AccountLevel        string `json:"accountLevel"`
	FollowersTotal      string `json:"followersTotal"`
	WorksTotal          string `json:"worksTotal"`
	AuditStatus         string `json:"auditStatus"`
	DuplicateStatus     string `json:"duplicateStatus"`
	SubmitTime          string `json:"submitTime"`
	UploadStatus        string `json:"uploadStatus"`
	MachineRejectReason string `json:"machineRejectReason"`
	Note                string `json:"note"`
	DistributionStatus  string `json:"distributionStatus"` // AVAILABLE | ALLOCATED | OFFLINE
	AssignedOrgID       int64  `json:"assignedOrgId,omitempty"`
	AssignedSupplier    string `json:"assignedSupplier,omitempty"`
	AssignedAt          int64  `json:"assignedAt,omitempty"`
	LastReviewNote      string `json:"lastReviewNote,omitempty"`
	OffshelfNote        string `json:"offshelfNote,omitempty"`
	OffshelfAt          int64  `json:"offshelfAt,omitempty"`
	SourceBatchID       int64  `json:"sourceBatchId,omitempty"`
	UpdatedAt           int64  `json:"updatedAt"`
	AssignedToMe        bool   `json:"assignedToMe,omitempty"`
	MyRequestID         int64  `json:"myRequestId,omitempty"`
	MyRequestStatus     string `json:"myRequestStatus,omitempty"`
	MyRequestReviewNote string `json:"myRequestReviewNote,omitempty"`
	PendingRequestCount int    `json:"pendingRequestCount,omitempty"`
}

type QuarkPublicPoolRequest struct {
	ID               int64  `json:"id"`
	ItemID           int64  `json:"itemId"`
	ApplicantOrgID   int64  `json:"applicantOrgId"`
	ApplicantOrgName string `json:"applicantOrgName"`
	ApplicantUserID  int64  `json:"applicantUserId"`
	ApplicantUser    string `json:"applicantUserName"`
	RequestNote      string `json:"requestNote"`
	Status           string `json:"status"`
	ReviewNote       string `json:"reviewNote"`
	ReviewerID       int64  `json:"reviewerId,omitempty"`
	ReviewerName     string `json:"reviewerName,omitempty"`
	ReviewedAt       int64  `json:"reviewedAt,omitempty"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
	Platform         string `json:"platform"`
	Nickname         string `json:"nickname"`
	ExternalID       string `json:"externalId"`
	Homepage         string `json:"homepage"`
	AccountLevel     string `json:"accountLevel"`
	Note             string `json:"note"`
}

type QuarkPublicPoolStats struct {
	Available       int `json:"available"`
	Allocated       int `json:"allocated"`
	Offline         int `json:"offline"`
	PendingRequests int `json:"pendingRequests"`
}

type QuarkPublicPoolListResult struct {
	Items []QuarkPublicPoolItem `json:"items"`
	Total int                   `json:"total"`
	Stats QuarkPublicPoolStats  `json:"stats"`
}

// ==================== 2B. 京东-图文业务 & 京东-视频业务（真实图片/视频文件存储与质检流转） ====================

type JdMediaFile struct {
	Name       string `json:"name"`
	StoredName string `json:"storedName"`
	URL        string `json:"url"`
	MimeType   string `json:"mimeType"`
	Size       int64  `json:"size"`
}

type JdContentItem struct {
	ID              int64         `json:"id"`
	BizType         string        `json:"bizType"` // graphic | video
	ItemCode        string        `json:"itemCode"`
	SkuID           string        `json:"skuId"`
	ProductName     string        `json:"productName"`
	ProductURL      string        `json:"productUrl"`
	Category        string        `json:"category"`
	Channel         string        `json:"channel"`
	Title           string        `json:"title"`
	BodyText        string        `json:"bodyText"`
	CoverURL        string        `json:"coverUrl"`
	MediaFiles      []JdMediaFile `json:"mediaFiles"`
	MediaCount      int           `json:"mediaCount"`
	TotalSize       int64         `json:"totalSize"`
	DurationSec     int           `json:"durationSec"`
	AspectRatio     string        `json:"aspectRatio"`
	SlotIndex       int           `json:"slotIndex"`    // 1..5，同 SKU 成片画廊槽位序号
	DirectionTag    string        `json:"directionTag"` // 差异化创作方向短标签
	QualityGrade    string        `json:"qualityGrade"` // excellent | normal | low_quality | rejected
	CatL1           string        `json:"catL1"`
	CatL2           string        `json:"catL2"`
	CatL3           string        `json:"catL3"`
	SkuPoolID       int64         `json:"skuPoolId"`  // 精确关联 jd_sku_pool 主键，隔离不同日期同 SKU 成片
	AssignDate      string        `json:"assignDate"` // YYYY-MM-DD 归属日期表
	UploaderID      int64         `json:"uploaderId"`
	UploaderName    string        `json:"uploaderName"`
	OrgID           int64         `json:"orgId"`
	OrgName         string        `json:"orgName"`
	AuditStatus     string        `json:"auditStatus"` // pending | approved | rejected
	AuditNote       string        `json:"auditNote"`
	AuditorName     string        `json:"auditorName"`
	AuditedAt       int64         `json:"auditedAt"`
	PublishedOnline bool          `json:"publishedOnline"`
	OnlineContentID string        `json:"onlineContentId"`
	CreatedAt       int64         `json:"createdAt"`
	UpdatedAt       int64         `json:"updatedAt"`
}

// JdDirectionSlot 单条 SKU 最多 5 条差异化选题方向规划（遵循 SOP 防雷同原则）
type JdDirectionSlot struct {
	SlotIndex       int    `json:"slotIndex"`       // 1..5
	DirectionTag    string `json:"directionTag"`    // 短标签（4~8字）
	TitleSuggestion string `json:"titleSuggestion"` // 推荐合规标题（12~20字）
	ScenePlan       string `json:"scenePlan"`       // 场景光影与出镜构图方案
	SellingPoints   string `json:"sellingPoints"`   // 核心实测卖点与锚点参数提示
	ComplianceTip   string `json:"complianceTip"`   // 类目/品牌避坑提示
}

// JdSkuPoolItem 京东图文 SKU 商品采集池与画廊聚合视图
type JdFilteredImageEntry struct {
	URL    string `json:"url"`
	Status string `json:"status"`           // "kept" | "rejected"
	Role   string `json:"role,omitempty"`   // "primary" | "detail"
	Source string `json:"source,omitempty"` // "sku" | "main"
	Reason string `json:"reason,omitempty"` // 保留或剔除原因
}

type JdSkuImageFilter struct {
	Status    string                 `json:"status"` // "none" | "rule_cleaned" | "ai_filtered" | "manual_verified"
	Model     string                 `json:"model,omitempty"`
	Summary   string                 `json:"summary,omitempty"`
	UpdatedAt int64                  `json:"updatedAt,omitempty"`
	UpdatedBy string                 `json:"updatedBy,omitempty"`
	Entries   []JdFilteredImageEntry `json:"entries,omitempty"`
}

// JdSkuMultiview 记录商品 16:9 多视图档案板生成状态与视觉核实事实。
type JdSkuMultiview struct {
	Status        string   `json:"status"` // "none" | "generating" | "ready" | "failed"
	URL           string   `json:"url,omitempty"`
	Model         string   `json:"model,omitempty"`
	PromptModel   string   `json:"promptModel,omitempty"`
	Resolution    string   `json:"resolution,omitempty"`
	LabelMode     string   `json:"labelMode,omitempty"` // "none" | "zh"
	VerifiedViews  []string `json:"verifiedViews,omitempty"`
	HasSide        bool     `json:"hasSide"`
	HasBack        bool     `json:"hasBack"`
	HasVisibleLogo *bool    `json:"hasVisibleLogo,omitempty"`
	LogoFact       string   `json:"logoFact,omitempty"`
	RefCount       int      `json:"refCount,omitempty"`
	Prompt         string   `json:"prompt,omitempty"`
	Summary        string   `json:"summary,omitempty"`
	TaskID        string   `json:"taskId,omitempty"`
	Error         string   `json:"error,omitempty"`
	UpdatedAt     int64    `json:"updatedAt,omitempty"`
	UpdatedBy     string   `json:"updatedBy,omitempty"`
}

type JdSkuPoolItem struct {
	ID                 int64                        `json:"id"`
	BizType            string                       `json:"bizType"` // graphic | video（京东图文与京东视频商品池彻底隔离）
	SkuID              string                       `json:"skuId"`
	SkuName            string                       `json:"skuName"`
	CatL1              string                       `json:"catL1"`
	CatL2              string                       `json:"catL2"`
	CatL3              string                       `json:"catL3"`
	SkillCluster       string                       `json:"skillCluster,omitempty"`
	SkillClusterLabel  string                       `json:"skillClusterLabel,omitempty"`
	MaxCount           int                          `json:"maxCount"`   // 1..5
	AssignDate         string                       `json:"assignDate"` // YYYY-MM-DD（每个表属于一天）
	SourceSheet        string                       `json:"sourceSheet"`
	NodeKey            string                       `json:"nodeKey"`   // 如 2026-11-30_2026-12-02
	NodeIndex          int                          `json:"nodeIndex"` // 第 N 个三天节点（从 1 开始）
	NodeLabel          string                       `json:"nodeLabel"` // 如 第 1 节点
	NodeRange          string                       `json:"nodeRange"` // 如 11.30 - 12.02
	DayInNode          int                          `json:"dayInNode"` // 1 | 2 | 3（节点内第几天 D1/D2/D3）
	CollectedTitle     string                       `json:"collectedTitle"`
	ProductURL         string                       `json:"productUrl"`
	CoverURL           string                       `json:"coverUrl"`
	Price              float64                      `json:"price"`
	Brand              string                       `json:"brand"`
	ShopName           string                       `json:"shopName"`
	MainImages         []string                     `json:"mainImages"`
	SkuImages          []string                     `json:"skuImages"`
	DetailImages       []string                     `json:"detailImages"`
	Props              map[string]string            `json:"props"`
	SkuSpecs           map[string]map[string]string `json:"skuSpecs,omitempty"`
	Directions         []JdDirectionSlot            `json:"directions"`
	ImageFilter        *JdSkuImageFilter            `json:"imageFilter,omitempty"`
	Multiview          *JdSkuMultiview              `json:"multiview,omitempty"`
	SiblingExcludeURLs []string                     `json:"-"`
	CollectStatus      string                       `json:"collectStatus"` // pending | success | failed | manual
	CollectAttempts    int                          `json:"collectAttempts"`
	CollectSource      string                       `json:"collectSource"`
	CollectError       string                       `json:"collectError"`
	CollectedAt        int64                        `json:"collectedAt"`
	OrgID              int64                        `json:"orgId"`
	OrgName            string                       `json:"orgName"`
	CreatorID          int64                        `json:"creatorId"`
	CreatorName        string                       `json:"creatorName"`
	CreatedAt          int64                        `json:"createdAt"`
	UpdatedAt          int64                        `json:"updatedAt"`
	// 聚合统计字段（查询列表时填充）
	AutoProducing  bool            `json:"autoProducing,omitempty"`
	ProducedCount  int             `json:"producedCount"`
	ApprovedCount  int             `json:"approvedCount"`
	ExcellentCount int             `json:"excellentCount"`
	PendingCount   int             `json:"pendingCount"`
	RejectedCount  int             `json:"rejectedCount"`
	ForbiddenRisk  string          `json:"forbiddenRisk,omitempty"`
	Items          []JdContentItem `json:"items"`
}

// JdSkillClusterOption 京东图文技能训练簇筛选与统计项
type JdSkillClusterOption struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Total   int    `json:"total"`
	Pending int    `json:"pending"`
}

// JdDailySheetStat 三天节点内单天分配表进度汇总（每个表属于一天）
type JdDailySheetStat struct {
	Date           string `json:"date"`
	DayInNode      int    `json:"dayInNode"` // 1 | 2 | 3
	HasSheet       bool   `json:"hasSheet"`
	SourceSheet    string `json:"sourceSheet,omitempty"`
	TotalSkus      int    `json:"totalSkus"`
	CollectedSkus  int    `json:"collectedSkus"`
	TotalSlots     int    `json:"totalSlots"`
	ProducedPosts  int    `json:"producedPosts"`
	ApprovedPosts  int    `json:"approvedPosts"`
	ExcellentPosts int    `json:"excellentPosts"`
}

// JdCycleNodeSummary 每三天一个交付节点汇总
type JdCycleNodeSummary struct {
	NodeKey        string             `json:"nodeKey"`
	NodeIndex      int                `json:"nodeIndex"`
	Label          string             `json:"label"`
	StartDate      string             `json:"startDate"`
	EndDate        string             `json:"endDate"`
	ImportedDays   int                `json:"importedDays"`
	TotalSkus      int                `json:"totalSkus"`
	CollectedSkus  int                `json:"collectedSkus"`
	TotalSlots     int                `json:"totalSlots"`
	ProducedPosts  int                `json:"producedPosts"`
	ApprovedPosts  int                `json:"approvedPosts"`
	ExcellentPosts int                `json:"excellentPosts"`
	Days           []JdDailySheetStat `json:"days"`
}

type JdSummary struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Approved  int `json:"approved"`
	Rejected  int `json:"rejected"`
	Online    int `json:"online"`
	WithMedia int `json:"withMedia"`
}

// ==================== 3. AI效能中心（Skill技能 & AI数据库 & 内部小Agent） ====================

type SkillFileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Sha256 string `json:"sha256"`
}

type SkillToolSpec struct {
	Kind   string `json:"kind"`   // "builtin" | "pip" | "npm" | "bin"
	Name   string `json:"name"`   // 工具或依赖包名
	Source string `json:"source"` // "manual" | "requirements.txt" | "package.json" | "frontmatter"
	Status string `json:"status"` // "ready" | "installing" | "missing" | "failed"
	Detail string `json:"detail,omitempty"`
}

type CenterSkill struct {
	ID                int64            `json:"id"`
	SkillCode         string           `json:"skillCode"`
	Name              string           `json:"name"`
	ScopeType         string           `json:"scopeType"`
	ProjectKeys       []string         `json:"projectKeys"`
	BizScope          string           `json:"bizScope"`
	Version           string           `json:"version"`
	Description       string           `json:"description"`
	TriggerDesc       string           `json:"triggerDesc"`
	AutoInvoke        bool             `json:"autoInvoke"`
	PromptContent     string           `json:"promptContent"`
	LinkedMaterialIDs []int64          `json:"linkedMaterialIds"`
	BuiltinTools      []string         `json:"builtinTools"`
	Capabilities      []string         `json:"capabilities"`
	RequiredTools     []SkillToolSpec  `json:"requiredTools"`
	EnvStatus         string           `json:"envStatus"`
	EnvDir            string           `json:"-"`
	EnvLog            string           `json:"envLog"`
	EnvUpdatedAt      int64            `json:"envUpdatedAt"`
	StorageDir        string           `json:"-"`
	Files             []SkillFileEntry `json:"files"`
	FileCount         int              `json:"fileCount"`
	TotalSize         int64            `json:"totalSize"`
	Enabled           bool             `json:"enabled"`
	UpdatedBy         string           `json:"updatedBy"`
	UpdatedAt         int64            `json:"updatedAt"`
}

type CenterMaterial struct {
	ID               int64    `json:"id"`
	AssetCode        string   `json:"assetCode"`
	Title            string   `json:"title"`
	ScopeType        string   `json:"scopeType"`
	ProjectKeys      []string `json:"projectKeys"`
	BizScope         string   `json:"bizScope"`
	Category         string   `json:"category"`
	Tags             string   `json:"tags"`
	Summary          string   `json:"summary"`
	Content          string   `json:"content"`
	FullText         string   `json:"-"`
	IndexedChars     int      `json:"indexedChars"`
	LinkedSkillCount int      `json:"linkedSkillCount"`
	LinkedSkillNames []string `json:"linkedSkillNames"`
	FileName         string   `json:"fileName"`
	FilePath         string   `json:"-"`
	MimeType         string   `json:"mimeType"`
	FileSize         int64    `json:"fileSize"`
	FileSha256       string   `json:"fileSha256"`
	UpdatedBy        string   `json:"updatedBy"`
	UpdatedAt        int64    `json:"updatedAt"`
}

type MaterialSearchHit struct {
	ID        int64  `json:"id"`
	AssetCode string `json:"assetCode"`
	Title     string `json:"title"`
	ScopeType string `json:"scopeType"`
	BizScope  string `json:"bizScope"`
	Category  string `json:"category"`
	Summary   string `json:"summary"`
	Snippet   string `json:"snippet"`
	Score     int    `json:"score"`
	MatchedBy string `json:"matchedBy"`
}

// ==================== 4. API 中心（外部模型站点、开放接口凭证与调用日志：仅平台管理部可见） ====================

type SystemConfig struct {
	SupplierName          string `json:"supplierName"`
	Protocol              string `json:"protocol"`
	Host                  string `json:"host"`
	AppSecret             string `json:"appSecret"`
	AppSeverAuthStaticKey string `json:"appSeverAuthStaticKey"`
	StrictSignCheck       bool   `json:"strictSignCheck"`
	RequiredDateParam     string `json:"requiredDateParam"`
}

// PlatformPullConfig 分业务三方拉取网关与交付凭证配置
type PlatformPullConfig struct {
	BizLine               string `json:"bizLine"`               // meituan_novel | quark_account | jd_graphic | jd_video
	Enabled               bool   `json:"enabled"`               // 拉取网关总开关
	SupplierName          string `json:"supplierName"`          // 我方签约主体名称
	SupplierCode          string `json:"supplierCode"`          // 供应商编码/合作方标识（选填）
	Protocol              string `json:"protocol"`              // https | http
	Host                  string `json:"host"`                  // 公网网关域名（不含协议头与斜杠）
	AuthMode              string `json:"authMode"`              // meituan_hmac_md5 | hmac_sha256
	AppKey                string `json:"appKey"`                // 平台拉取 AppKey（夸克/京东必填，美团选填备注）
	AppSecret             string `json:"appSecret"`             // 核心签名密钥（32位 hex）
	AppSeverAuthStaticKey string `json:"appSeverAuthStaticKey"` // 美团专属静态盐（8位）
	StrictSignCheck       bool   `json:"strictSignCheck"`       // 开启严格 sign 验签校验
	RequiredDateParam     string `json:"requiredDateParam"`     // 强制要求参与签名的日期/时间戳参数名（选填）
	IPWhitelist           string `json:"ipWhitelist"`           // 允许拉取的出口 IP/CIDR 白名单（选填）
	RateLimitQps          int    `json:"rateLimitQps"`          // 建议并发阈值 QPS（默认 50）
	ContactNote           string `json:"contactNote"`           // 技术对接备注（写入导出文档，选填）
	UpdatedAt             int64  `json:"updatedAt"`
	ReadyCount            int    `json:"readyCount"` // 实时查询：当前可被拉取的合规/上架内容数量
}

// DailyReportConfig 分业务每日群机器人日报推送配置
type DailyReportConfig struct {
	BizLine              string `json:"bizLine"`              // quark_account | meituan_novel | jd_graphic | jd_video
	Enabled              bool   `json:"enabled"`              // 是否启用每日定时自动推送
	ChannelType          string `json:"channelType"`          // wecom | feishu | dingtalk
	WebhookURL           string `json:"webhookUrl"`           // 完整 Webhook 地址（仅平台管理部可见）
	WebhookMasked        string `json:"webhookMasked"`        // 脱敏展示地址
	HasWebhook           bool   `json:"hasWebhook"`           // 是否已配置 Webhook
	Deadline             string `json:"deadline"`             // 每日统计截止与推送时间（北京时间 HH:MM）
	SkipWeekend          bool   `json:"skipWeekend"`          // 周末免打扰（周六日跳过自动推送）
	LastSentDate         string `json:"lastSentDate"`         // 最近推送日期 YYYY-MM-DD
	LastOfficialSentDate string `json:"lastOfficialSentDate"` // 最近一次正式日报成功的北京时间日期
	LastSentAt           int64  `json:"lastSentAt"`           // 最近推送毫秒时间戳
	LastStatus           string `json:"lastStatus"`           // ok | error | ""
	LastError            string `json:"lastError"`            // 最近一次失败原因
	UpdatedBy            string `json:"updatedBy"`
	UpdatedAt            int64  `json:"updatedAt"`
}

// DailyReportSendLog 每日日报推送历史记录
type DailyReportSendLog struct {
	ID             int64  `json:"id"`
	BizLine        string `json:"bizLine"`
	ReportDate     string `json:"reportDate"`
	TriggerType    string `json:"triggerType"` // auto | test | manual
	Deadline       string `json:"deadline"`
	Status         string `json:"status"` // ok | error
	ContentPreview string `json:"contentPreview"`
	ErrorMsg       string `json:"errorMsg"`
	DurationMs     int64  `json:"durationMs"`
	ActorName      string `json:"actorName"`
	CreatedAt      int64  `json:"createdAt"`
}

// DailyReportPreview 日报实时内容预览结构
type DailyReportPreview struct {
	BizLine     string   `json:"bizLine"`
	ReportDate  string   `json:"reportDate"`
	WindowLabel string   `json:"windowLabel"`
	Content     string   `json:"content"`
	Chunks      []string `json:"chunks"`
}

// DailyReportsOverview 日报配置与最近推送记录聚合视图
type DailyReportsOverview struct {
	Configs []DailyReportConfig  `json:"configs"`
	Sends   []DailyReportSendLog `json:"sends"`
}

type TechApiKey struct {
	ID          int64    `json:"id"`
	Direction   string   `json:"direction"`   // outbound | inbound
	ScopeType   string   `json:"scopeType"`   // global | project
	ProjectKeys []string `json:"projectKeys"` // 归属项目列表
	Channel     string   `json:"channel"`
	Name        string   `json:"name"`
	Endpoint    string   `json:"endpoint"`
	AppKey      string   `json:"appKey"`
	AppSecret   string   `json:"appSecret"`
	HasSecret   bool     `json:"hasSecret"`
	ExtraConfig string   `json:"extraConfig"`
	Enabled     bool     `json:"enabled"`
	Remark      string   `json:"remark"`
	UpdatedAt   int64    `json:"updatedAt"`
}

type PullLog struct {
	ID         int64  `json:"id"`
	Direction  string `json:"direction"` // inbound | outbound
	ScopeType  string `json:"scopeType"` // global | project
	Channel    string `json:"channel"`
	Endpoint   string `json:"endpoint"`
	ModelName  string `json:"modelName"`
	TaskID     string `json:"taskId"`
	Query      string `json:"query"`
	ClientIP   string `json:"clientIp"`
	SignValid  bool   `json:"signValid"`
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	DurationMs int64  `json:"durationMs"`
	CreatedAt  int64  `json:"createdAt"`
}

type AiProviderSite struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	BaseURL         string            `json:"baseUrl"`
	APIKey          string            `json:"apiKey,omitempty"`
	ClearAPIKey     bool              `json:"clearApiKey,omitempty"`
	APIKeyMasked    string            `json:"apiKeyMasked"`
	HasAPIKey       bool              `json:"hasApiKey"`
	ProtocolMode    string            `json:"protocolMode"` // auto | openai_relay | volc_ark | dashscope | sandai_cn | minimax_cn | anthropic | gemini
	Region          string            `json:"region"`       // cn | global | relay
	SupportedModels []string           `json:"supportedModels"`
	ModelMapping    map[string]string  `json:"modelMapping"`
	ModelPrices     map[string]float64 `json:"modelPrices,omitempty"` // 按模型 ID 记录真实渠道单次成本价（RMB/次）
	AllowAnyModel   bool               `json:"allowAnyModel"`
	Priority        int               `json:"priority"`
	Enabled         bool              `json:"enabled"`
	Source          string            `json:"source"`      // manual | beike_yuntu
	ScopeType       string            `json:"scopeType"`   // global | project
	ProjectKeys     []string          `json:"projectKeys"` // 当 scopeType == "project" 时允许调用的项目 key 列表
	GroupName       string            `json:"groupName"`   // 上游置顶分组标签，如 "GPT图像置顶组"
	LockModels      bool              `json:"lockModels"`  // 锁定分组模型白名单（禁止自动校准覆盖与通配放行）
	LastCheckStatus string            `json:"lastCheckStatus"`
	LastCheckMsg    string            `json:"lastCheckMsg"`
	LastCheckAt     int64             `json:"lastCheckAt"`
	Remark          string            `json:"remark"`
	UpdatedAt       int64             `json:"updatedAt"`
}

type AiModelSiteOption struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
	Healthy  bool   `json:"healthy"`
}

type AiModelCatalogItem struct {
	ID               int64               `json:"id"`
	ModelID          string              `json:"modelId"`
	DisplayName      string              `json:"displayName"`
	Modality         string              `json:"modality"` // multimodal | image | video
	Vendor           string              `json:"vendor"`
	ScopeType        string              `json:"scopeType"` // global | project
	ProjectKeys      []string            `json:"projectKeys"`
	FixedResolution  string              `json:"fixedResolution"`
	FixedQuality     string              `json:"fixedQuality"`
	RegionNote       string              `json:"regionNote"`
	PEEnabled        bool                `json:"peEnabled"`
	Aliases          []string            `json:"aliases"`
	Spec             map[string]any      `json:"spec"`
	Enabled          bool                `json:"enabled"`
	SortOrder        int                 `json:"sortOrder"`
	UpdatedAt        int64               `json:"updatedAt"`
	PreferredSiteID  int64               `json:"preferredSiteId,omitempty"`
	PreferredSiteIDs []int64             `json:"preferredSiteIds,omitempty"`
	AvailableSites   []AiModelSiteOption `json:"availableSites,omitempty"`
	MatchedSiteID    int64               `json:"matchedSiteId,omitempty"`
	MatchedSiteName  string              `json:"matchedSiteName,omitempty"`
	RouteReady       bool                `json:"routeReady"`
}

type AiTask struct {
	TaskID         string   `json:"taskId"`
	Modality       string   `json:"modality"`
	ScopeType      string   `json:"scopeType"`
	ProjectKey     string   `json:"projectKey"`
	ModelID        string   `json:"modelId"`
	WireModel      string   `json:"wireModel"`
	SiteID         int64    `json:"siteId"`
	SiteName       string   `json:"siteName"`
	SiteBaseURL    string   `json:"siteBaseUrl"`
	UpstreamTaskID string   `json:"upstreamTaskId"`
	SubmitURL      string   `json:"submitUrl"`
	PollURL        string   `json:"pollUrl"`
	Status         string   `json:"status"` // PENDING | RUNNING | SUCCEEDED | FAILED
	Progress       string   `json:"progress"`
	PEEnabled      bool     `json:"peEnabled"`
	PEMode         string   `json:"peMode"`
	RawPrompt      string   `json:"rawPrompt"`
	FinalPrompt    string   `json:"finalPrompt"`
	RequestJSON    string   `json:"requestJson"`
	ResultURLs     []string `json:"resultUrls"`
	ResultText     string   `json:"resultText"`
	RawResponse    string   `json:"rawResponse"`
	ErrorMsg       string   `json:"errorMsg"`
	DurationMs       int64    `json:"durationMs"`
	EstimatedCostRMB float64  `json:"estimatedCostRmb,omitempty"`
	PollCount        int      `json:"pollCount"`
	LastPolledAt   int64    `json:"lastPolledAt"`
	CreatedBy      string   `json:"createdBy"`
	CreatedAt      int64    `json:"createdAt"`
	UpdatedAt      int64    `json:"updatedAt"`
	OwnerSubject   string   `json:"-"`
}

// ==================== 5. 工作台分部门实时统计 ====================

type WorkplaceBusinessStats struct {
	TotalBooks            int `json:"totalBooks"`
	PublishedBooks        int `json:"publishedBooks"`
	MeituanPendingAudit   int `json:"meituanPendingAudit"`
	QuarkAccountTotal     int `json:"quarkAccountTotal"`
	QuarkAccountPending   int `json:"quarkAccountPending"`
	QuarkAccountExported  int `json:"quarkAccountExported"`
	QuarkAuthSuccess      int `json:"quarkAuthSuccess"`
	JdGraphicTotal        int `json:"jdGraphicTotal"`
	JdGraphicPendingAudit int `json:"jdGraphicPendingAudit"`
	JdGraphicOnline       int `json:"jdGraphicOnline"`
	JdGraphicSkuImported  int `json:"jdGraphicSkuImported"`
	JdGraphicSkuSucceeded int `json:"jdGraphicSkuSucceeded"`
	JdGraphicSkuFailed    int `json:"jdGraphicSkuFailed"`
	JdGraphicSkuPending   int `json:"jdGraphicSkuPending"`
	JdVideoTotal          int `json:"jdVideoTotal"`
	JdVideoPendingAudit   int `json:"jdVideoPendingAudit"`
	JdVideoOnline         int `json:"jdVideoOnline"`
}

type DashboardStats struct {
	WorkplaceBusinessStats
	ViewerBizLine       string          `json:"viewerBizLine"`
	PaidBooks           int             `json:"paidBooks"`
	SerialBooks         int             `json:"serialBooks"`
	FinishedBooks       int             `json:"finishedBooks"`
	TotalChapters       int             `json:"totalChapters"`
	TotalWords          int64           `json:"totalWords"`
	Cate1Counts         map[string]int  `json:"cate1Counts"`
	QuarkTotal          int             `json:"quarkTotal"`
	QuarkHighValue      int             `json:"quarkHighValue"`
	QuarkPendingAudit   int             `json:"quarkPendingAudit"`
	JdGraphicApproved   int             `json:"jdGraphicApproved"`
	JdVideoApproved     int             `json:"jdVideoApproved"`
	SkillCount          int             `json:"skillCount"`
	MaterialCount       int             `json:"materialCount"`
	TechKeyCount        int             `json:"techKeyCount"`
	UserCount           int             `json:"userCount"`
	TotalPullCount      int             `json:"totalPullCount"`
	SuccessPullRate     float64         `json:"successPullRate"`
	AvgLatencyMs        float64         `json:"avgLatencyMs"`
	RecentLogs          []PullLog       `json:"recentLogs"`
	RecentBooks         []Book          `json:"recentBooks"`
	RecentQuarkAccounts []QuarkAccount  `json:"recentQuarkAccounts"`
	RecentQuark         []QuarkAuthItem `json:"recentQuark"`
	RecentJdGraphic     []JdContentItem `json:"recentJdGraphic"`
	RecentJdVideo       []JdContentItem `json:"recentJdVideo"`
}

type MeituanResponse struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data interface{} `json:"data"`
}

// ==================== 6. 通用子业务治理（供应商、作业日志、准入规则、业务看板） ====================

type BizOperationLog struct {
	ID          int64  `json:"id"`
	BizLine     string `json:"bizLine"`
	OrgID       int64  `json:"orgId"`
	OrgName     string `json:"orgName"`
	ActorID     int64  `json:"actorId"`
	ActorName   string `json:"actorName"`
	ActionType  string `json:"actionType"`
	TargetTitle string `json:"targetTitle"`
	Detail      string `json:"detail"`
	CreatedAt   int64  `json:"createdAt"`
}

type BizRuleConfig struct {
	BizLine                string `json:"bizLine"`
	MinChapterWords        int    `json:"minChapterWords"`
	MinPublishChapters     int    `json:"minPublishChapters"`
	RequireCoverOnPublish  bool   `json:"requireCoverOnPublish"`
	MinImageCount          int    `json:"minImageCount"`
	MaxImageCount          int    `json:"maxImageCount"`
	MinTitleWords          int    `json:"minTitleWords"`
	MaxTitleWords          int    `json:"maxTitleWords"`
	MinBodyWords           int    `json:"minBodyWords"`
	MaxBodyWords           int    `json:"maxBodyWords"`
	MaxPostsPerSku         int    `json:"maxPostsPerSku"`
	ForbidTitleSpaceBreak  bool   `json:"forbidTitleSpaceBreak"`
	RequireBodyPunctuation bool   `json:"requireBodyPunctuation"`
	EnableCrossWordScan    bool   `json:"enableCrossWordScan"`
	MinDurationSec         int    `json:"minDurationSec"`
	MaxDurationSec         int    `json:"maxDurationSec"`
	RequireSkuId           bool   `json:"requireSkuId"`
	EnableDatabankDedup    bool   `json:"enableDatabankDedup"`
	ForbiddenWords         string `json:"forbiddenWords"`
	UpdatedBy              string `json:"updatedBy"`
	UpdatedAt              int64  `json:"updatedAt"`
}

// ProjectAiMediaConfig 单个业务子项目默认绑定的 AI 模型与图像/视频输出规格
type ProjectAiMediaConfig struct {
	ChatModel             string `json:"chatModel,omitempty"`
	ImageFilterModel      string `json:"imageFilterModel,omitempty"` // 京东图文：多模态-视觉选图模型
	CopywritingModel      string `json:"copywritingModel,omitempty"` // 京东图文：多模态-标题文案模型
	PromptGenModel        string `json:"promptGenModel,omitempty"`   // 京东图文：多模态-提示词生成模型
	MultiviewModel        string `json:"multiviewModel,omitempty"`   // 京东图文/视频：16:9 商品多视图锚点生成模型（默认 gpt-image-2）
	ImageModel            string `json:"imageModel,omitempty"`
	ImageResolution       string `json:"imageResolution,omitempty"`  // 1K | 2K | 4K
	ImageAspectRatio      string `json:"imageAspectRatio,omitempty"` // 1:1 | 3:4 | 4:3 | 9:16 | 16:9 | 2:3 | 3:2 | 21:9
	ImageCustomSize       string `json:"imageCustomSize,omitempty"`  // 可选自定义像素 WxH
	ImageQuality          string `json:"imageQuality,omitempty"`     // high | medium | low
	VideoModel            string `json:"videoModel,omitempty"`
	VideoResolution       string `json:"videoResolution,omitempty"`       // 480P | 720P | 1080P | 4K（magi-2 仅 1080P）
	VideoAspectRatio      string `json:"videoAspectRatio,omitempty"`      // 9:16 | 16:9 | 1:1 | 4:3 | 3:4 | 21:9 | adaptive
	VideoDuration         int    `json:"videoDuration,omitempty"`         // 默认生成时长（秒）
	VideoAudio            *bool  `json:"videoAudio,omitempty"`            // 是否生成原生音频
	CreativeStudioEnabled *bool  `json:"creativeStudioEnabled,omitempty"` // 是否向该项目成员开放贝壳AGI创作工具（nil 默认开放）
	TokenIsolationMode    string `json:"tokenIsolationMode,omitempty"`    // "" (默认兼容) | "strict" (严格仅用本项目令牌) | "fallback_same_group" (未覆盖模型仅回退全局显式同组令牌)
	ChatSiteID            int64  `json:"chatSiteId,omitempty"`
	ImageFilterSiteID     int64  `json:"imageFilterSiteId,omitempty"`
	CopywritingSiteID     int64  `json:"copywritingSiteId,omitempty"`
	PromptGenSiteID       int64  `json:"promptGenSiteId,omitempty"`
	MultiviewSiteID       int64  `json:"multiviewSiteId,omitempty"`
	ImageSiteID           int64    `json:"imageSiteId,omitempty"`
	VideoSiteID           int64    `json:"videoSiteId,omitempty"`
	GraphicPipelineMode     string   `json:"graphicPipelineMode,omitempty"`     // "" / "hybrid_scene_grid" (默认实拍空镜四宫格+人物池，无空镜自动回退recipe_grid) | "hybrid_single" | "recipe_grid" | "legacy_asset_grid" | "legacy_single"
	CostRoutingMode         string   `json:"costRoutingMode,omitempty"`         // "" / "fixed_model" | "cheapest_ready" (按渠道真实单价动态选最优模型)
	CandidateImageModels    []string `json:"candidateImageModels,omitempty"`    // 按单价路由的候选四宫格模型白名单
	EnableSensorSoften      *bool    `json:"enableSensorSoften,omitempty"`      // 是否启用本地 0 元手机传感器微柔化/肤色保护微胶片（nil 默认开启）
	EnableClientQA          *bool    `json:"enableClientQa,omitempty"`          // 是否启用 glm-5.3-flash 甲方 7 项自动终检（nil 默认开启）
	QARetryLimit            int      `json:"qaRetryLimit,omitempty"`            // 甲方终检 FAIL 自动换剧本重抽次数上限（默认 1，上限 2）
	EnableSinglePanelRepair *bool    `json:"enableSinglePanelRepair,omitempty"` // 实拍空镜四宫格 QA 仅 1~2 格局部微瑕时是否启用单格精准补绘（nil 默认开启）
	MaxPanelRepairsPerPost  int      `json:"maxPanelRepairsPerPost,omitempty"`  // 单篇允许 QA 单格精准补绘上限（默认 1，最高 2）
}

// IsCreativeStudioOpen 返回该项目是否向业务成员开放创作工具（未显式配置时默认 true）。
func (c ProjectAiMediaConfig) IsCreativeStudioOpen() bool {
	return c.CreativeStudioEnabled == nil || *c.CreativeStudioEnabled
}

type BizProjectRegistryItem struct {
	ProjectKey           string               `json:"projectKey"`
	DeptCode             string               `json:"deptCode"`
	DeptLabel            string               `json:"deptLabel"`
	ProjectLabel         string               `json:"projectLabel"`
	UnitLabel            string               `json:"unitLabel"`
	DatabankEnabled      bool                 `json:"databankEnabled"`
	SortOrder            int                  `json:"sortOrder"`
	Enabled              bool                 `json:"enabled"`
	AiEnabled            bool                 `json:"aiEnabled"`
	AiCapabilities       []string             `json:"aiCapabilities"`
	AiConfig             ProjectAiMediaConfig `json:"aiConfig"`
	CreativeStudioLocked bool                 `json:"creativeStudioLocked,omitempty"`
	AiRemark             string               `json:"aiRemark"`
	AiUpdatedBy          string               `json:"aiUpdatedBy"`
	AiUpdatedAt          int64                `json:"aiUpdatedAt"`
}

type AiProjectConfigSummary struct {
	BizProjectRegistryItem
	SkillCount    int `json:"skillCount"`
	MaterialCount int `json:"materialCount"`
}

type GovernanceRuleProjectSummary struct {
	BizLine                string                  `json:"bizLine"`
	DeptCode               string                  `json:"deptCode"`
	DeptLabel              string                  `json:"deptLabel"`
	ProjectLabel           string                  `json:"projectLabel"`
	UnitLabel              string                  `json:"unitLabel"`
	QuarkSettings          *QuarkAdmissionSettings `json:"quarkSettings,omitempty"`
	BizRule                *BizRuleConfig          `json:"bizRule,omitempty"`
	TemplateCount          int                     `json:"templateCount"`
	CustomTemplateCount    int                     `json:"customTemplateCount"`
	DatabankHistoryCount   int                     `json:"databankHistoryCount"`
	DatabankWhitelistCount int                     `json:"databankWhitelistCount"`
	DedupKeyCount          int                     `json:"dedupKeyCount"`
	UpdatedBy              string                  `json:"updatedBy"`
	UpdatedAt              int64                   `json:"updatedAt"`
}

type GovernanceRulesOverview struct {
	Projects  []GovernanceRuleProjectSummary `json:"projects"`
	Templates []ImportTemplateInfo           `json:"templates"`
}

type BizDatabankBatch struct {
	ID           int64  `json:"id"`
	BizLine      string `json:"bizLine"`
	DatabankKind string `json:"databankKind"` // HISTORY | WHITELIST
	Filename     string `json:"filename"`
	FileHash     string `json:"fileHash"`
	Total        int    `json:"total"`
	Accepted     int    `json:"accepted"`
	Duplicates   int    `json:"duplicates"`
	Rejected     int    `json:"rejected"`
	KeysAdded    int    `json:"keysAdded"`
	ActorID      int64  `json:"actorId"`
	ActorName    string `json:"actorName"`
	CreatedAt    int64  `json:"createdAt"`
}

type UnifiedDatabankItem struct {
	UID             string `json:"uid"`
	ID              int64  `json:"id"`
	BizLine         string `json:"bizLine"`
	DatabankKind    string `json:"databankKind"` // HISTORY | WHITELIST
	Channel         string `json:"channel"`
	PrimaryCode     string `json:"primaryCode"`
	Title           string `json:"title"`
	SubTitle        string `json:"subTitle"`
	URL             string `json:"url"`
	OnlineID        string `json:"onlineId"`
	CopyrightHolder string `json:"copyrightHolder"`
	Note            string `json:"note"`
	AuthorName      string `json:"authorName"`
	Domain          string `json:"domain"`
	CustomerLevel   string `json:"customerLevel"`
	SubmitAuthAt    string `json:"submitAuthAt"`
	LinkedAt        string `json:"linkedAt"`
	AuthDouyin      string `json:"authDouyin"`
	AuthXiaohongshu string `json:"authXiaohongshu"`
	AuthDianping    string `json:"authDianping"`
	AuthCtrip       string `json:"authCtrip"`
	StatusTag       string `json:"statusTag"`
	ExtraNote       string `json:"extraNote"`
	Filename        string `json:"filename"`
	ActorName       string `json:"actorName"`
	Deletable       bool   `json:"deletable"`
	CreatedAt       int64  `json:"createdAt"`
}

type DatabankProjectStat struct {
	BizLine        string   `json:"bizLine"`
	DeptCode       string   `json:"deptCode"`
	DeptLabel      string   `json:"deptLabel"`
	ProjectLabel   string   `json:"projectLabel"`
	HistoryCount   int      `json:"historyCount"`
	WhitelistCount int      `json:"whitelistCount"`
	DedupKeyCount  int      `json:"dedupKeyCount"`
	Channels       []string `json:"channels"`
}

type GovernanceDatabankSummary struct {
	TotalHistory   int                   `json:"totalHistory"`
	TotalWhitelist int                   `json:"totalWhitelist"`
	TotalDedupKeys int                   `json:"totalDedupKeys"`
	ByBiz          []DatabankProjectStat `json:"byBiz"`
}

type BizSupplierStat struct {
	OrgID    int64  `json:"orgId"`
	OrgName  string `json:"orgName"`
	Total    int    `json:"total"`
	Pending  int    `json:"pending"`
	Approved int    `json:"approved"`
	Rejected int    `json:"rejected"`
	Online   int    `json:"online"`
}

type BizCreatorStat struct {
	CreatorName string `json:"creatorName"`
	OrgName     string `json:"orgName"`
	Total       int    `json:"total"`
	Approved    int    `json:"approved"`
	Online      int    `json:"online"`
}

type BizBucketStat struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type JdSkuDailyStat struct {
	AssignDate  string  `json:"assignDate"`
	SourceSheet string  `json:"sourceSheet"`
	Imported    int     `json:"imported"`
	Succeeded   int     `json:"succeeded"`
	Failed      int     `json:"failed"`
	Pending     int     `json:"pending"`
	SuccessRate float64 `json:"successRate"`
}

type JdSkuAbandonedItem struct {
	ID              int64  `json:"id"`
	SkuID           string `json:"skuId"`
	SkuName         string `json:"skuName"`
	CatL1           string `json:"catL1"`
	CatL3           string `json:"catL3"`
	AssignDate      string `json:"assignDate"`
	SourceSheet     string `json:"sourceSheet"`
	CollectAttempts int    `json:"collectAttempts"`
	CollectError    string `json:"collectError"`
	UpdatedAt       int64  `json:"updatedAt"`
}

type BizDashboardAnalytics struct {
	BizLine           string               `json:"bizLine"`
	Total             int                  `json:"total"`
	Pending           int                  `json:"pending"`
	Approved          int                  `json:"approved"`
	Rejected          int                  `json:"rejected"`
	Online            int                  `json:"online"`
	ExtraCount        int                  `json:"extraCount"` // 小说章节总数 / 京东含素材内容数
	PassRate          float64              `json:"passRate"`
	SupplierCount     int                  `json:"supplierCount"`
	SkuPoolTotal      int                  `json:"skuPoolTotal"`
	SkuPoolSucceeded  int                  `json:"skuPoolSucceeded"`
	SkuPoolFailed     int                  `json:"skuPoolFailed"`
	SkuPoolPending    int                  `json:"skuPoolPending"`
	SkuDailyStats     []JdSkuDailyStat     `json:"skuDailyStats"`
	SkuAbandonedItems []JdSkuAbandonedItem `json:"skuAbandonedItems"`
	Buckets           []BizBucketStat      `json:"buckets"`
	Suppliers         []BizSupplierStat    `json:"suppliers"`
	Creators          []BizCreatorStat     `json:"creators"`
}

// ==================== 7. 超级管理员：全平台供应商统计总览 ====================

type AdminSupplierOrgItem struct {
	AiBudgetMicros    int64    `json:"aiBudgetMicros"`
	AiBudgetPoints    float64  `json:"aiBudgetPoints"`
	AiAllocatedMicros int64    `json:"aiAllocatedMicros"`
	AiAllocatedPoints float64  `json:"aiAllocatedPoints"`
	AiRemainingPoints float64  `json:"aiRemainingPoints"`
	ID                int64    `json:"id"`
	Name              string   `json:"name"`
	DeptCode          string   `json:"deptCode"`
	DeptLabel         string   `json:"deptLabel"`
	BizLine           string   `json:"bizLine"`
	ProjectScopes     string   `json:"projectScopes"`
	AllowedProjects   []string `json:"allowedProjects"`
	ProjectLabel      string   `json:"projectLabel"`
	BizLabel          string   `json:"bizLabel"`
	UnitLabel         string   `json:"unitLabel"`
	ManagePath        string   `json:"managePath"`
	Active            bool     `json:"active"`
	GroupCount        int      `json:"groupCount"`
	UserCount         int      `json:"userCount"`
	TotalSubmitted    int      `json:"totalSubmitted"`
	TotalApproved     int      `json:"totalApproved"`
	TotalOnline       int      `json:"totalOnline"`
	PendingReview     int      `json:"pendingReview"`
	CreatedAt         int64    `json:"createdAt"`
}

type AdminBizSupplierSummary struct {
	DeptCode       string `json:"deptCode"`
	DeptLabel      string `json:"deptLabel"`
	BizLine        string `json:"bizLine"`
	ProjectLabel   string `json:"projectLabel"`
	BizLabel       string `json:"bizLabel"`
	UnitLabel      string `json:"unitLabel"`
	ManagePath     string `json:"managePath"`
	OrgCount       int    `json:"orgCount"`
	ActiveOrgCount int    `json:"activeOrgCount"`
	GroupCount     int    `json:"groupCount"`
	UserCount      int    `json:"userCount"`
	TotalSubmitted int    `json:"totalSubmitted"`
	TotalApproved  int    `json:"totalApproved"`
	TotalOnline    int    `json:"totalOnline"`
}

type AdminSupplierUserItem struct {
	User
	SupplierBizLine  string `json:"supplierBizLine"`
	SupplierBizLabel string `json:"supplierBizLabel"`
	ManagePath       string `json:"managePath"`
}

type AdminSuppliersOverview struct {
	TotalOrgs      int                       `json:"totalOrgs"`
	ActiveOrgs     int                       `json:"activeOrgs"`
	TotalGroups    int                       `json:"totalGroups"`
	TotalUsers     int                       `json:"totalUsers"`
	TotalSubmitted int                       `json:"totalSubmitted"`
	TotalApproved  int                       `json:"totalApproved"`
	TotalOnline    int                       `json:"totalOnline"`
	ByBiz          []AdminBizSupplierSummary `json:"byBiz"`
	Organizations  []AdminSupplierOrgItem    `json:"organizations"`
	Groups         []QuarkGroup              `json:"groups"`
	Users          []AdminSupplierUserItem   `json:"users"`
}

// ==================== 8. 超级管理员：服务器监控与全平台操作日志 ====================

type TableRowStat struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Rows  int64  `json:"rows"`
}

type SystemMetricPoint struct {
	Time      string  `json:"time"`
	CPUPct    float64 `json:"cpuPct"`
	MemPct    float64 `json:"memPct"`
	LoadPct   float64 `json:"loadPct"`
	NetRxKBps float64 `json:"netRxKBps"`
	NetTxKBps float64 `json:"netTxKBps"`
}

type SystemServiceItem struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Endpoint string `json:"endpoint"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
}

type AdminSystemStatus struct {
	Hostname           string              `json:"hostname"`
	OSArch             string              `json:"osArch"`
	OSPretty           string              `json:"osPretty"`
	GoVersion          string              `json:"goVersion"`
	PID                int                 `json:"pid"`
	CPUCores           int                 `json:"cpuCores"`
	CPUUsedPct         float64             `json:"cpuUsedPct"`
	Load1              float64             `json:"load1"`
	Load5              float64             `json:"load5"`
	Load15             float64             `json:"load15"`
	LoadUsedPct        float64             `json:"loadUsedPct"`
	Goroutines         int                 `json:"goroutines"`
	UptimeSec          int64               `json:"uptimeSec"`
	HostMemTotalMB     int64               `json:"hostMemTotalMB"`
	HostMemUsedMB      int64               `json:"hostMemUsedMB"`
	HostMemUsedPct     float64             `json:"hostMemUsedPct"`
	GoMemAllocMB       float64             `json:"goMemAllocMB"`
	GoMemSysMB         float64             `json:"goMemSysMB"`
	DiskTotalGB        float64             `json:"diskTotalGB"`
	DiskUsedGB         float64             `json:"diskUsedGB"`
	DiskFreeGB         float64             `json:"diskFreeGB"`
	DiskUsedPct        float64             `json:"diskUsedPct"`
	NetRxKBps          float64             `json:"netRxKBps"`
	NetTxKBps          float64             `json:"netTxKBps"`
	NetTotalRxGB       float64             `json:"netTotalRxGB"`
	NetTotalTxGB       float64             `json:"netTotalTxGB"`
	DBSizeMB           float64             `json:"dbSizeMB"`
	WALSizeMB          float64             `json:"walSizeMB"`
	SQLiteVersion      string              `json:"sqliteVersion"`
	JournalMode        string              `json:"journalMode"`
	DBPingMs           float64             `json:"dbPingMs"`
	InternalUsers      int                 `json:"internalUsers"`
	SupplierUsers      int                 `json:"supplierUsers"`
	ActiveSupplierOrgs int                 `json:"activeSupplierOrgs"`
	SkillCount         int                 `json:"skillCount"`
	MaterialCount      int                 `json:"materialCount"`
	TechKeyCount       int                 `json:"techKeyCount"`
	PullTotal          int                 `json:"pullTotal"`
	PullSuccessRate    float64             `json:"pullSuccessRate"`
	PullAvgMs          float64             `json:"pullAvgMs"`
	Tables             []TableRowStat      `json:"tables"`
	Services           []SystemServiceItem `json:"services"`
	History            []SystemMetricPoint `json:"history"`
}

type AdminOperationLogItem struct {
	ID           string `json:"id"`
	DeptCode     string `json:"deptCode"`
	DeptLabel    string `json:"deptLabel"`
	BizLine      string `json:"bizLine"`
	ProjectLabel string `json:"projectLabel"`
	OrgName      string `json:"orgName"`
	ActorName    string `json:"actorName"`
	Category     string `json:"category"`
	ActionLabel  string `json:"actionLabel"`
	TargetTitle  string `json:"targetTitle"`
	Detail       string `json:"detail"`
	CreatedAt    int64  `json:"createdAt"`
}

type AdminOperationLogPage struct {
	Total int64                   `json:"total"`
	Items []AdminOperationLogItem `json:"items"`
}

type QuotaApprovalRequest struct {
	ID             int64   `json:"id"`
	OrgID          int64   `json:"orgId"`
	OrgName        string  `json:"orgName"`
	TargetUserID   int64   `json:"targetUserId"`
	TargetNickname string  `json:"targetNickname"`
	OldQuotaPoints float64 `json:"oldQuotaPoints"`
	NewQuotaPoints float64 `json:"newQuotaPoints"`
	YuntuEnabled   bool    `json:"yuntuEnabled"`
	TargetUserName string  `json:"targetUserName"`
	RequesterID    int64   `json:"requesterId"`
	RequesterName  string  `json:"requesterName"`
	BizLine        string  `json:"bizLine"`
	OldMicros      int64   `json:"oldMicros"`
	DeltaMicros    int64   `json:"deltaMicros"`
	NewMicros      int64   `json:"newMicros"`
	Reason         string  `json:"reason"`
	Status         string  `json:"status"`
	ReviewerID     int64   `json:"reviewerId"`
	ReviewerName   string  `json:"reviewerName"`
	ReviewNote     string  `json:"reviewNote"`
	CreatedAt      int64   `json:"createdAt"`
	ReviewedAt     int64   `json:"reviewedAt"`
}

// ==================== 9. B2B 批量工单与创作空间投递幂等 ====================

// 工单状态常量：open 待创作投递 → delivered 已投递待质检 → approved 已质检通过
const (
	WorkOrderStatusOpen      = "open"
	WorkOrderStatusDelivered = "delivered"
	WorkOrderStatusApproved  = "approved"
)

// BizWorkOrder 描述内部主管向业务线/供应商机构批量派发的创作工单。
// 创作空间按工单领取素材要求，投递成功后回填 DeliveredRecordID 形成「派单 → 创作 → 回填 → 质检」闭环。
type BizWorkOrder struct {
	ID                int64  `json:"id"`
	BizLine           string `json:"bizLine"`
	OrgID             int64  `json:"orgId"`
	OrgName           string `json:"orgName"`
	AssigneeUserID    int64  `json:"assigneeUserId"`
	Title             string `json:"title"`
	BookID            string `json:"bookId,omitempty"`
	BookTitle         string `json:"bookTitle,omitempty"`
	SkuID             string `json:"skuId,omitempty"`
	ProductName       string `json:"productName,omitempty"`
	ProductURL        string `json:"productUrl,omitempty"`
	Category          string `json:"category,omitempty"`
	DurationSec       int    `json:"durationSec,omitempty"`
	AspectRatio       string `json:"aspectRatio,omitempty"`
	Status            string `json:"status"`
	DeliveredRecordID string `json:"deliveredRecordId,omitempty"`
	IdempotencyKey    string `json:"idempotencyKey,omitempty"`
	CreatedBy         string `json:"createdBy"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
}

// DeliveryIdempotencyRecord 缓存按 (user_id, idempotency_key) 唯一的已成功投递回执，防止网络重试重复建档。
type DeliveryIdempotencyRecord struct {
	UserID         int64  `json:"userId"`
	IdempotencyKey string `json:"idempotencyKey"`
	TargetProject  string `json:"targetProject"`
	ResultJSON     string `json:"resultJson"`
	CreatedAt      int64  `json:"createdAt"`
}

// ==================== 10. 京东图文实拍线稿与空镜视觉资产库 ====================

const (
	JdVisualAssetKindPoseSingle   = "pose_single"
	JdVisualAssetKindEnvSheet     = "env_sheet"
	JdVisualAssetKindColorHarmony = "color_harmony"
	JdVisualAssetKindPersonaCard  = "persona_card"
	JdVisualAssetKindCameraCard   = "camera_card"
	JdVisualAssetKindLightingRule = "lighting_rule"
	JdVisualAssetKindSceneRecipe  = "scene_recipe"
)

// JdVisualAssetItem 描述系统托管的京东图文实拍视觉资产（单人动作线稿、纯净空镜、配色矩阵、人设卡、机位与光影规则）。
type JdVisualAssetItem struct {
	ID           int64  `json:"id"`
	AssetUID     string `json:"assetUid"`
	AssetKind    string `json:"assetKind"`              // pose_single | env_sheet | color_harmony | persona_card | camera_card | lighting_rule
	Title        string `json:"title,omitempty"`        // 中文规范标题（自 MetaJSON 同步提取）
	Slot         string `json:"slot"`                   // FULL_BODY | HALF_BODY | DYNAMIC_SEATED | DETAIL_POV | ENV_CLEAN 等
	BodyZone     string `json:"bodyZone,omitempty"`     // headwear | handwear | upper_body | lower_body | footwear | object
	ShotScale    string `json:"shotScale,omitempty"`    // HEAD_CLOSEUP | CHEST_HALF | THREE_QUARTER | FULL_BODY 等
	AgeGroup     string `json:"ageGroup,omitempty"`     // young_adult | middle_aged | youth | all
	SceneGroupID string `json:"sceneGroupId,omitempty"` // 所属实景空镜场景组 ID（env_sheet）
	ViewIndex    int    `json:"viewIndex,omitempty"`    // 多视角空镜序号 1/2/3（env_sheet）
	LightingTag  string `json:"lightingTag,omitempty"`  // 光影标签（env_sheet / lighting_rule）
	EnvVariant   string `json:"envVariant,omitempty"`   // single | multi_angle（env_sheet）
	PromptOnly   bool   `json:"promptOnly,omitempty"`   // true 表示仅作前端展示/纯文本注入，不传生图参考图
	CatL1              string `json:"catL1,omitempty"`        // 一级标准类目（如 运动户外）
	CatL2              string `json:"catL2,omitempty"`        // 二级分类（如 服饰类 / 鞋靴类 / 装备配件）
	CatL3              string `json:"catL3"`                  // 三级类目名称
	ProductMode        string `json:"productMode"`            // wearable | object
	Gender             string `json:"gender"`                 // 男 | 女 | 通用
	PosePool           string `json:"posePool,omitempty"`     // WEAR_FULL | WEAR_UPPER | WEAR_FOOT | STILL_PAIR | STILL_ITEM
	PoseCategory       string `json:"poseCategory,omitempty"` // human_full | human_seated | human_upper | footwear_legs | detail_closeup | still_layout | handheld_closeup | floor_layout
	SceneUsage         string `json:"sceneUsage,omitempty"`   // human | still
	CarrierType        string `json:"carrierType,omitempty"`  // human_space | tabletop | handheld_bg | floor_surface
	SpaceEnv           string `json:"spaceEnv,omitempty"`     // outdoor | indoor
	SeasonTag          string `json:"seasonTag,omitempty"`    // all_season | autumn_winter | spring_summer
	AestheticTier      string `json:"aestheticTier,omitempty"` // S | A | B
	SceneStyle         string  `json:"sceneStyle,omitempty"`         // urban_clean | park_neat | wild_outdoor | indoor_clean
	CategoryDomain     string  `json:"categoryDomain,omitempty"`     // scene_recipe: apparel_outerwear | apparel_tops | footwear | electronics_3c 等
	PresenceMode       string  `json:"presenceMode,omitempty"`       // scene_recipe: with_person(有人) | no_person(无人)
	SubjectMode        string  `json:"subjectMode,omitempty"`        // scene_recipe: solo | headless | flatlay | handheld_object
	SilhouetteFit      string  `json:"silhouetteFit,omitempty"`      // scene_recipe: short_fitted | short_loose | mid_long | heavy_winter | tabletop | handheld | general
	CollarHoodRequired string  `json:"collarHoodRequired,omitempty"` // scene_recipe: any | hooded_preferred | collarless_no_hood
	SceneCategory      string  `json:"sceneCategory,omitempty"`      // scene_recipe: 12大标准场景分类（纯色背景/街道/咖啡馆等）
	StyleCluster       string  `json:"styleCluster,omitempty"`       // scene_recipe: 风格簇名称
	SensorPreset       string  `json:"sensorPreset,omitempty"`       // scene_recipe: iphone_overcast | sunset_portra | clean_fuji | cool_ccd
	ToneKey            string  `json:"toneKey,omitempty"`            // scene_recipe: ColorDNA 五档影调标识 (high_key_bright/warm_earthy/cool_crisp/punchy_flash/neutral_daily)
	AestheticScore     int     `json:"aestheticScore,omitempty"`     // scene_recipe: Pass-1 美学评分 8..10
	QAPassCount        int     `json:"qaPassCount,omitempty"`        // scene_recipe: 甲方 7 项终检 PASS 次数
	QAWarnCount        int     `json:"qaWarnCount,omitempty"`        // scene_recipe: 甲方 7 项终检 WARN 次数
	QAFailCount        int     `json:"qaFailCount,omitempty"`        // scene_recipe: 甲方 7 项终检 FAIL 次数
	QAPassRate         float64 `json:"qaPassRate,omitempty"`         // scene_recipe: 综合过审率 (0.0~1.0)
	EffectiveWeight    float64 `json:"effectiveWeight,omitempty"`    // scene_recipe: 飞轮动态权重
	AssetStatus        string  `json:"assetStatus,omitempty"`        // active | needs_adjust
	AdjustNote         string `json:"adjustNote,omitempty"`   // 待调整备注
	PassCount          int    `json:"passCount"`              // 累计审核通过次数
	ExcellentCount     int    `json:"excellentCount"`         // 累计优质通过次数
	RejectCount        int    `json:"rejectCount"`            // 累计整组驳回关联次数
	SingleDeleteCount  int    `json:"singleDeleteCount"`      // 累计单图删除关联次数
	UsageCount         int    `json:"usageCount"`             // 累计实际生图使用次数
	Recent7dUsageCount int    `json:"recent7dUsageCount"`     // 近 7 天实际生图使用次数
	GroupUsageCount    int    `json:"groupUsageCount,omitempty"` // 所属场景组累计被整帖选用次数（仅 env_sheet）
	LastUsedAt         int64  `json:"lastUsedAt,omitempty"`   // 最近一次使用 Unix 秒时间戳
	HasBackPose        bool     `json:"hasBackPose"`              // 是否含背面/背影视角
	HasEmptyScene      bool     `json:"hasEmptyScene,omitempty"`  // scene_recipe: 是否已绑定实拍去人空镜母版与4单镜
	EmptyPanelURLs     []string `json:"emptyPanelUrls,omitempty"` // scene_recipe: 4张实拍去人空镜单图受鉴权URL
	PersonaMode        string   `json:"personaMode,omitempty"`    // persona_card: multiview_16x9 | prompt_only
	BaseOutfitCN       string   `json:"baseOutfitCn,omitempty"`   // persona_card: 纯素打底穿搭描述
	SeasonTags         []string `json:"seasonTags,omitempty"`     // persona_card: 适配季节标签列表
	PromptText         string   `json:"promptText"`               // action_prompt_cn 或 env_prompt_cn 等
	MetaJSON     string `json:"metaJson"`               // 完整结构化元数据 JSON
	FilePath     string `json:"filePath,omitempty"`     // 系统托管磁盘路径（内部使用）
	FileURL      string `json:"fileUrl"`                // 受鉴权保护的静态资源 URL
	SourceBatch  string `json:"sourceBatch"`            // 导入批次/来源目录标识
	Enabled      bool   `json:"enabled"`                // 启用状态
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// JdVisualAssetFilter 定义视觉资产列表筛选参数。
type JdVisualAssetFilter struct {
	Kind          string
	CatL1         string
	CatL2         string
	CatL3         string
	Slot          string
	ShotScale     string
	BodyZone      string
	Gender        string
	AgeGroup      string
	EnvVariant    string
	SceneType     string
	ColorBucket   string
	LightingTag   string
	FocalLength   string
	HasBackPose   *bool
	ProductMode   string
	Enabled       *bool
	PosePool      string
	PoseCategory  string
	SceneUsage    string
	CarrierType   string
	SpaceEnv      string
	SeasonTag          string
	AestheticTier      string
	CategoryDomain     string
	PresenceMode       string
	SubjectMode        string
	SilhouetteFit      string
	CollarHoodRequired string
	SceneCategory      string
	StyleCluster       string
	SensorPreset       string
	ToneKey            string
	AssetStatus        string
	UsageFilter   string // all | unused | used | hot | rejected
	SortBy        string // default | reject_desc | usage_desc | usage_asc
	Keyword       string
	Page          int // >0 且 PageSize>0 时开启服务端分页
	PageSize      int
}

// JdVisualAssetStats 定义视觉资产库聚合统计摘要。
type JdVisualAssetStats struct {
	Total                   int            `json:"total"`
	EnabledCount            int            `json:"enabledCount"`
	NeedsAdjustCount        int            `json:"needsAdjustCount"`
	PoseCount               int            `json:"poseCount"`
	PoseUsedCount           int            `json:"poseUsedCount"`
	PoseUnusedCount         int            `json:"poseUnusedCount"`
	PoseRejectedCount       int            `json:"poseRejectedCount"`
	PosePools               map[string]int `json:"posePools,omitempty"`
	EnvCount                int            `json:"envCount"`
	EnvUsedCount            int            `json:"envUsedCount"`
	EnvUnusedCount          int            `json:"envUnusedCount"`
	EnvRejectedCount        int            `json:"envRejectedCount"`
	SceneGroupCount         int            `json:"sceneGroupCount"`
	SceneGroupUsedCount     int            `json:"sceneGroupUsedCount"`
	SceneGroupUnusedCount   int            `json:"sceneGroupUnusedCount"`
	SceneGroupRejectedCount int            `json:"sceneGroupRejectedCount"`
	HotThreshold            int            `json:"hotThreshold"`
	CardCount               int            `json:"cardCount"`
	ColorCount                int                 `json:"colorCount"`
	PersonaCount              int                 `json:"personaCount"`
	PersonaMultiviewCount     int                 `json:"personaMultiviewCount"`
	PersonaGenderCounts       map[string]int      `json:"personaGenderCounts,omitempty"`
	CameraCount               int                 `json:"cameraCount"`
	LightingCount             int                 `json:"lightingCount"`
	RecipeCount               int                 `json:"recipeCount"`
	RecipeActiveCount         int                 `json:"recipeActiveCount"`
	RecipeWithEmptySceneCount int                 `json:"recipeWithEmptySceneCount"`
	RecipeUsedCount         int                 `json:"recipeUsedCount"`
	RecipeUnusedCount       int                 `json:"recipeUnusedCount"`
	RecipeRejectedCount     int                 `json:"recipeRejectedCount"`
	RecipeDomains           []string            `json:"recipeDomains,omitempty"`
	RecipeSceneCategories   []string            `json:"recipeSceneCategories,omitempty"`
	RecipeSeasonCounts      map[string]int      `json:"recipeSeasonCounts,omitempty"`
	RecipeStyleClusters     []string            `json:"recipeStyleClusters,omitempty"`
	RecipeSensorPresets     []string            `json:"recipeSensorPresets,omitempty"`
	RecipeSilhouetteFits    []string            `json:"recipeSilhouetteFits,omitempty"`
	RecipeToneCounts        map[string]int      `json:"recipeToneCounts,omitempty"`
	RecipePresenceCounts    map[string]int      `json:"recipePresenceCounts,omitempty"`
	RecipeAvgQaPassRate     float64             `json:"recipeAvgQaPassRate,omitempty"`
	Categories              []string            `json:"categories"`
	PoseCategories          []string            `json:"poseCategories"`
	EnvCategories           []string            `json:"envCategories"`
	ColorCategories         []string            `json:"colorCategories"`
	CatL1Options            []string            `json:"catL1Options,omitempty"`
	CatL2ByL1               map[string][]string `json:"catL2ByL1,omitempty"`
	PoseCatL1Options        []string            `json:"poseCatL1Options,omitempty"`
	PoseCatL2ByL1           map[string][]string `json:"poseCatL2ByL1,omitempty"`
	EnvCatL1Options         []string            `json:"envCatL1Options,omitempty"`
	EnvCatL2ByL1            map[string][]string `json:"envCatL2ByL1,omitempty"`
	AestheticTiers          []string            `json:"aestheticTiers,omitempty"`
	SceneTypes              []string            `json:"sceneTypes"`
	EnvLightingTags         []string       `json:"envLightingTags"`
	RuleLightingTags        []string       `json:"ruleLightingTags"`
	ColorBuckets            []string       `json:"colorBuckets"`
	CameraFocalLengths      []string       `json:"cameraFocalLengths"`
	CameraHasBodyZones      bool           `json:"cameraHasBodyZones"`
	CameraHasShotScales     bool           `json:"cameraHasShotScales"`
}

// JdVisualAssetSnapshotPose 是 index_snapshot.json 中单条启用态动作线稿结构。
type JdVisualAssetSnapshotPose struct {
	AssetUID           string `json:"asset_uid"`
	Title              string `json:"title,omitempty"`
	Slot               string `json:"slot"`
	Placement          string `json:"placement,omitempty"`
	BodyZone           string `json:"body_zone,omitempty"`
	ShotScale          string `json:"shot_scale,omitempty"`
	CameraPitch        string `json:"camera_pitch,omitempty"`
	CatL1              string `json:"cat_l1,omitempty"`
	CatL2              string `json:"cat_l2,omitempty"`
	CatL3              string `json:"cat_l3"`
	SuitableCategories any    `json:"suitable_categories,omitempty"`
	SuitableTags       any    `json:"suitable_tags,omitempty"`
	ProductMode        string `json:"product_mode"`
	Gender             string `json:"gender"`
	PosePool           string `json:"pose_pool,omitempty"`
	PoseCategory       string `json:"pose_category,omitempty"`
	StrictCatOnly      bool   `json:"strict_cat_only,omitempty"`
	IsShapeArchetype   bool   `json:"is_shape_archetype,omitempty"`
	ShapeArchetype     string `json:"shape_archetype,omitempty"`
	AssetStatus        string `json:"asset_status,omitempty"`
	AgeGroup           string `json:"age_group,omitempty"`
	HasBackPose        bool   `json:"has_back_pose"`
	PoseFamily         string `json:"pose_family,omitempty"`
	GazeMode           string `json:"gaze_mode,omitempty"`
	ExpressionVibe     string `json:"expression_vibe,omitempty"`
	HeadDirection      string `json:"head_direction"`
	HandGesture        string `json:"hand_gesture"`
	PropTag            string   `json:"prop_tag,omitempty"`
	PropGenericDesc    string   `json:"prop_generic_desc"`
	AccessoryTags      []string `json:"accessory_tags,omitempty"`
	AccessoryDescCN    string   `json:"accessory_desc_cn,omitempty"`
	ExpressionCue      string `json:"expression_cue,omitempty"`
	MicroActionCue     string `json:"micro_action_cue,omitempty"`
	RequiresSeating    bool   `json:"requires_seating,omitempty"`
	HasBakedBench      bool   `json:"has_baked_bench,omitempty"`
	StyleVibe          string  `json:"style_vibe,omitempty"`
	CameraHeightMode   string  `json:"camera_height_mode,omitempty"`
	ContactPhysicsCN   string  `json:"contact_physics_cn,omitempty"`
	ScaleAnchorCN      string  `json:"scale_anchor_cn,omitempty"`
	CandidMicroExprCN  string  `json:"candid_micro_expr_cn,omitempty"`
	ThirdsAnchor       string  `json:"thirds_anchor,omitempty"`
	SubjectHeightRatio float64 `json:"subject_height_ratio,omitempty"`
	HeadroomRatio      float64 `json:"headroom_ratio,omitempty"`
	CompositionCN      string  `json:"composition_cn,omitempty"`
	SceneGroupID       string  `json:"scene_group_id,omitempty"`
	SceneTags          any     `json:"scene_tags,omitempty"`
	ActionPromptCN     string  `json:"action_prompt_cn"`
	PassCount          int     `json:"pass_count,omitempty"`
	RejectCount        int     `json:"reject_count,omitempty"`
	FilePath           string  `json:"file_path"`
	FileURL            string  `json:"file_url"`
}

// JdVisualAssetSnapshotEnv 是 index_snapshot.json 中单条启用态空镜组图/纯净空镜结构。
type JdVisualAssetSnapshotEnv struct {
	AssetUID           string  `json:"asset_uid"`
	Title              string  `json:"title,omitempty"`
	Slot               string  `json:"slot,omitempty"`
	SceneGroupID       string  `json:"scene_group_id,omitempty"`
	ViewIndex          int     `json:"view_index,omitempty"`
	LightingTag        string  `json:"lighting_tag,omitempty"`
	EnvVariant         string  `json:"env_variant,omitempty"`
	SpaceType          string  `json:"space_type,omitempty"`
	Placement          string  `json:"placement,omitempty"`
	SceneUsage         string  `json:"scene_usage,omitempty"`
	SpaceEnv           string  `json:"space_env,omitempty"`
	CarrierType        string  `json:"carrier_type,omitempty"`
	SubSurface         string  `json:"sub_surface,omitempty"`
	StyleVibe          string  `json:"style_vibe,omitempty"`
	CameraHeightMode   string  `json:"camera_height_mode,omitempty"`
	FloorY             float64 `json:"floor_y,omitempty"`
	CompositionCN      string  `json:"composition_cn,omitempty"`
	SeasonTag          string  `json:"season_tag,omitempty"`
	AssetStatus        string  `json:"asset_status,omitempty"`
	CameraPitch        string  `json:"camera_pitch,omitempty"`
	DHash              string  `json:"dhash,omitempty"`
	GreenFoliageRatio  float64 `json:"green_foliage_ratio,omitempty"`
	HasGreenFoliageStat bool   `json:"has_green_foliage_stat,omitempty"`
	IsIndoor           *bool   `json:"is_indoor,omitempty"`
	HasSeating         *bool   `json:"has_seating,omitempty"`
	HasBench           *bool   `json:"has_bench,omitempty"`
	SeatingType        string  `json:"seating_type,omitempty"`
	HasWallOrRail      *bool   `json:"has_wall_or_rail,omitempty"`
	HasSteps           *bool   `json:"has_steps,omitempty"`
	OpenWalkway        *bool   `json:"open_walkway,omitempty"`
	IsToneOutlier      *bool   `json:"is_tone_outlier,omitempty"`
	CarrierTagV2       bool    `json:"carrier_tag_v2,omitempty"`
	AestheticTier      string  `json:"aesthetic_tier,omitempty"`
	SceneStyle         string  `json:"scene_style,omitempty"`
	HasInpaintArtifact *bool   `json:"has_inpaint_artifact,omitempty"`
	ViewUsable         *bool   `json:"view_usable,omitempty"`
	AestheticAuditV1   bool    `json:"aesthetic_audit_v1,omitempty"`
	SceneTags          any     `json:"scene_tags,omitempty"`
	BodyZone           string  `json:"body_zone,omitempty"`
	SuitableZones      any     `json:"suitable_zones,omitempty"`
	SuitableCategories any     `json:"suitable_categories,omitempty"`
	SuitableTags       any     `json:"suitable_tags,omitempty"`
	SceneType          string  `json:"scene_type,omitempty"`
	CatL1              string  `json:"cat_l1,omitempty"`
	CatL2              string  `json:"cat_l2,omitempty"`
	CatL3              string  `json:"cat_l3"`
	ProductMode        string  `json:"product_mode"`
	Palettes           any     `json:"palettes"`
	EnvPromptCN        string  `json:"env_prompt_cn"`
	EnvVisualFacts     string  `json:"env_visual_facts,omitempty"`
	DisallowSeated     *bool   `json:"disallow_seated,omitempty"`
	PassCount          int     `json:"pass_count,omitempty"`
	RejectCount        int     `json:"reject_count,omitempty"`
	FilePath           string  `json:"file_path"`
	FileURL            string  `json:"file_url"`
}

// JdVisualAssetSnapshotRecipe 是 index_snapshot.json 中单条启用态摄影剧本（scene_recipe）结构。
type JdVisualAssetSnapshotRecipe struct {
	AssetUID           string         `json:"asset_uid"`
	RecipeID           string         `json:"recipe_id"`
	Title              string         `json:"title,omitempty"`
	SourceFolder       string         `json:"source_folder,omitempty"`
	CatL1              string         `json:"cat_l1,omitempty"`
	CatL2              string         `json:"cat_l2,omitempty"`
	SceneCategory      string         `json:"scene_category,omitempty"`
	ProductMode        string         `json:"product_mode"`
	CategoryDomain     string         `json:"category_domain"`
	PresenceMode       string         `json:"presence_mode,omitempty"`
	AgeGroup           string         `json:"age_group"`
	SubjectMode        string         `json:"subject_mode"`
	Gender             string         `json:"gender"`
	PoseGenderAffinity string         `json:"pose_gender_affinity,omitempty"`
	SilhouetteFit      string         `json:"silhouette_fit"`
	CollarHoodRequired string         `json:"collar_hood_required"`
	HasBackPose        bool           `json:"has_back_pose"`
	StyleCluster       string         `json:"style_cluster"`
	SensorPreset       string         `json:"sensor_preset"`
	ToneKey            string         `json:"tone_key,omitempty"`
	ColorDNA           map[string]any `json:"color_dna,omitempty"`
	IsIndoor           bool           `json:"is_indoor"`
	SeasonTag          string         `json:"season_tag,omitempty"`
	AestheticScore     int            `json:"aesthetic_score"`
	AssetStatus        string         `json:"asset_status,omitempty"`
	QAPassCount        int            `json:"qa_pass_count,omitempty"`
	QAWarnCount        int            `json:"qa_warn_count,omitempty"`
	QAFailCount        int            `json:"qa_fail_count,omitempty"`
	PassCount          int            `json:"pass_count,omitempty"`
	ExcellentCount     int            `json:"excellent_count,omitempty"`
	RejectCount        int            `json:"reject_count,omitempty"`
	QAPassRate         float64        `json:"qa_pass_rate,omitempty"`
	EffectiveWeight    float64        `json:"effective_weight,omitempty"`
	HasEmptyScene      bool           `json:"has_empty_scene,omitempty"`
	EmptyGridPath      string         `json:"empty_grid_path,omitempty"`
	EmptyGridURL       string         `json:"empty_grid_url,omitempty"`
	EmptyPanelPaths    []string       `json:"empty_panel_paths,omitempty"`
	EmptyPanelURLs     []string       `json:"empty_panel_urls,omitempty"`
	EmptyGridSha256    string         `json:"empty_grid_sha256,omitempty"`
	Recipe             map[string]any `json:"recipe"`
	MicroVariants      map[string]any `json:"micro_variants,omitempty"`
}

// JdVisualAssetSnapshot 为供 prompt_orchestrator.py 与后端共同读取的系统实时快照文件结构。
type JdVisualAssetSnapshot struct {
	UpdatedAt           int64                         `json:"updated_at"`
	SchemaVersion       string                        `json:"schema_version,omitempty"`
	Poses               []JdVisualAssetSnapshotPose   `json:"poses"`
	EnvSheets           []JdVisualAssetSnapshotEnv    `json:"env_sheets"`
	SceneRecipes        []JdVisualAssetSnapshotRecipe `json:"scene_recipes,omitempty"`
	ColorHarmonyMatrix  map[string]any                `json:"color_harmony_matrix"`
	PersonaCards        []map[string]any              `json:"persona_cards"`
	CameraRules         []map[string]any              `json:"camera_rules"`
	LightingRules       []map[string]any              `json:"lighting_rules"`
	CameraLightingCards []map[string]any              `json:"camera_lighting_cards"`
	CategoryShotRecipes map[string]any                `json:"category_shot_recipes,omitempty"`
}

// JdVideoVoiceoverSegment 记录 15 秒种草口播单段文案与时间区间。
type JdVideoVoiceoverSegment struct {
	Slot string `json:"slot"`
	Text string `json:"text"`
}

// JdVideoJob 记录单条京东 14～15s 种草视频流水线的状态机与断线续查回执（防重复提交扣费）。
type JdVideoJob struct {
	ID                int64                     `json:"id"`
	JobCode           string                    `json:"jobCode"`
	SkuPoolID         int64                     `json:"skuPoolId"`
	SkuID             string                    `json:"skuId"`
	OrgID             int64                     `json:"orgId"`
	SlotIndex         int                       `json:"slotIndex"`
	Status            string                    `json:"status"`    // PENDING | KEYFRAME_RUNNING | MAGI_SUBMITTED | RAW_VIDEO_READY | AUDIO_MUXING | SUCCEEDED | FAILED
	AudioMode         string                    `json:"audioMode"` // voiceover | ambient_bgm
	VoicePoolID       string                    `json:"voicePoolId"`
	EngineUsed        string                    `json:"engineUsed"`
	KeyframeURL       string                    `json:"keyframeUrl"`
	MagiAiTaskID      string                    `json:"magiAiTaskId"`
	MagiUpstreamID    string                    `json:"magiUpstreamId"`
	RawVideoPath      string                    `json:"rawVideoPath,omitempty"`
	MuxedVideoPath    string                    `json:"muxedVideoPath,omitempty"`
	VttPath           string                    `json:"vttPath,omitempty"`
	CoverPath         string                    `json:"coverPath,omitempty"`
	DurationSec       int                       `json:"durationSec"`
	Title             string                    `json:"title"`
	VoiceoverSegments []JdVideoVoiceoverSegment `json:"voiceoverSegments,omitempty"`
	OverlayBadges     []string                  `json:"overlayBadges,omitempty"`
	TimelinePrompt    string                    `json:"timelinePrompt,omitempty"`
	RecipeJSON        string                    `json:"recipeJson,omitempty"`
	ContentID         int64                     `json:"contentId"`
	ErrorMsg          string                    `json:"errorMsg,omitempty"`
	CreatorID         int64                     `json:"creatorId"`
	CreatorName       string                    `json:"creatorName"`
	CreatedAt         int64                     `json:"createdAt"`
	UpdatedAt         int64                     `json:"updatedAt"`
}

// JdAuditDeletedMedia 记录审核删图、整篇删稿、资产永删与 SKU 删图时的物理清理凭证。
type JdAuditDeletedMedia struct {
	Scope          string `json:"scope"` // post_panel | post_full | visual_asset | scene_group | sku_image
	PanelIndex     int    `json:"panelIndex,omitempty"`
	ShotLabel      string `json:"shotLabel,omitempty"`
	FileName       string `json:"fileName,omitempty"`
	OriginalURL    string `json:"originalUrl,omitempty"`
	ObjectKey      string `json:"objectKey,omitempty"`
	AssetUID       string `json:"assetUid,omitempty"`
	AssetTitle     string `json:"assetTitle,omitempty"`
	PosePool       string `json:"posePool,omitempty"`
	LocalDeleted   bool   `json:"localDeleted"`
	CloudDeleted   bool   `json:"cloudDeleted"`
	PurgeConfirmed bool   `json:"purgeConfirmed"`
}

// JdAuditAssetDisposition 记录审核驳回或单图删除时对所关联视觉资产的处置指令。
type JdAuditAssetDisposition struct {
	AssetID        int64  `json:"assetId,omitempty"`
	AssetUID       string `json:"assetUid,omitempty"`
	AssetKind      string `json:"assetKind,omitempty"` // pose_single | env_sheet
	SceneGroupID   string `json:"sceneGroupId,omitempty"`
	Disposition    string `json:"disposition"` // keep | delete | needs_adjust | retag
	AdjustNote     string `json:"adjustNote,omitempty"`
	SceneUsage     string `json:"sceneUsage,omitempty"`
	SpaceEnv       string `json:"spaceEnv,omitempty"`
	SeasonTag      string `json:"seasonTag,omitempty"`
	AssetTitle     string `json:"assetTitle,omitempty"`
	PosePool       string `json:"posePool,omitempty"`
	PurgeConfirmed bool   `json:"purgeConfirmed,omitempty"`
}

// JdAuditFeedback 记录图文单图删除、整组审核驳回、资产永删与 SKU 删图的结构化意见及物理清理轨迹。
type JdAuditFeedback struct {
	ID                int64                     `json:"id"`
	ContentID         int64                     `json:"contentId"`
	SkuPoolID         int64                     `json:"skuPoolId"`
	SkuID             string                    `json:"skuId"`
	SlotIndex         int                       `json:"slotIndex"`
	ActionType        string                    `json:"actionType"` // reject | single_delete | content_delete | asset_delete | sku_image_delete
	Reasons           []string                  `json:"reasons"`
	CustomNote        string                    `json:"customNote"`
	SceneGroupID      string                    `json:"sceneGroupId"`
	AffectedPoseUIDs  []string                  `json:"affectedPoseUids"`
	AssetDispositions []JdAuditAssetDisposition `json:"assetDispositions,omitempty"`
	DeletedMedia      []JdAuditDeletedMedia     `json:"deletedMedia,omitempty"`
	AuditorName       string                    `json:"auditorName"`
	CreatedAt         int64                     `json:"createdAt"`
}

// JdAuditQualityStats 汇总京东图文审核通过率、优质率、删图回传数与待调整资产警报信息。
type JdAuditQualityStats struct {
	TotalAudited      int               `json:"totalAudited"`
	ApprovedCount     int               `json:"approvedCount"`
	ExcellentCount    int               `json:"excellentCount"`
	RejectedCount     int               `json:"rejectedCount"`
	PendingCount      int               `json:"pendingCount"`
	PassRate          float64           `json:"passRate"`
	ExcellentRate     float64           `json:"excellentRate"`
	NeedsAdjustCount  int               `json:"needsAdjustCount"`
	DeletedEventCount int               `json:"deletedEventCount"`
	RecentFeedbacks   []JdAuditFeedback `json:"recentFeedbacks,omitempty"`
}

