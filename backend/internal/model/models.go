package model

import "strings"

// ==================== 组织、部门与账号权限模型 ====================
// 一级内部部门 (DeptCode):
// - platform: 平台管理部（admin，全平台总控，唯一可访问「数据中心」「技术中心」「系统管理」）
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

type User struct {
	ID              int64    `json:"id"`
	Username        string   `json:"username"`
	Password        string   `json:"-"`
	Salt            string   `json:"-"`
	Nickname        string   `json:"nickname"`
	Email           string   `json:"email"`
	Phone           string   `json:"phone"`
	Department      string   `json:"department"`
	Title           string   `json:"title"`
	AvatarColor     string   `json:"avatarColor"`
	Bio             string   `json:"bio"`
	Role            string   `json:"role"`
	BizLine         string   `json:"bizLine"`
	DeptCode        string   `json:"deptCode"`
	ProjectScopes   string   `json:"projectScopes"`
	DeptAllProjects bool     `json:"deptAllProjects"`
	AllowedProjects []string `json:"allowedProjects"`
	OrgID           int64    `json:"orgId"`
	OrgName         string   `json:"orgName"`
	GroupID         int64    `json:"groupId"`
	GroupName       string   `json:"groupName"`
	Status          int      `json:"status"`
	LastLoginAt     int64    `json:"lastLoginAt"`
	CreatedAt       int64    `json:"createdAt"`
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
		u.DeptCode = "platform"
		u.ProjectScopes = "*"
		u.DeptAllProjects = true
		u.AllowedProjects = DeptProjects("platform")
		u.BizLine = "ALL"
		u.OrgID = 0
		u.GroupID = 0
		if strings.TrimSpace(u.Department) == "" {
			u.Department = "平台管理部"
		}
		return
	}

	if strings.TrimSpace(u.Nickname) == "" {
		u.Nickname = strings.TrimSpace(u.Username)
	}

	// 外部合作供应商严格归属单个具体子项目与合作机构
	if u.BizLine == "quark_supplier" || u.OrgID > 1 {
		u.DeptCode = "supplier"
		u.DeptAllProjects = false
		proj := strings.TrimSpace(u.BizLine)
		if proj == "" || proj == "quark_supplier" || proj == "quark_account" || proj == "ALL" {
			proj = "quark_account"
		}
		u.ProjectScopes = proj
		u.AllowedProjects = []string{proj}
		if strings.TrimSpace(u.Title) == "" {
			if u.Role == "biz_lead" {
				u.Title = "机构管理员"
			} else {
				u.Title = "提报专员"
			}
		}
		return
	}

	// 内部大厂部门员工
	dept := strings.TrimSpace(u.DeptCode)
	if dept != "ali" && dept != "meituan" && dept != "jd" {
		dept = InferDeptFromProject(u.BizLine)
	}
	u.DeptCode = dept
	deptProjs := DeptProjects(dept)
	validSet := make(map[string]bool, len(deptProjs))
	for _, p := range deptProjs {
		validSet[p] = true
	}

	rawScopes := strings.TrimSpace(u.ProjectScopes)
	if rawScopes == "*" {
		u.DeptAllProjects = true
		u.AllowedProjects = append([]string(nil), deptProjs...)
	} else {
		u.DeptAllProjects = false
		source := rawScopes
		if source == "" {
			source = strings.TrimSpace(u.BizLine)
		}
		seen := map[string]bool{}
		picked := make([]string, 0, len(deptProjs))
		for _, part := range strings.Split(source, ",") {
			p := strings.TrimSpace(part)
			if p != "" && validSet[p] && !seen[p] {
				seen[p] = true
				picked = append(picked, p)
			}
		}
		if len(picked) == 0 && len(deptProjs) > 0 {
			picked = append(picked, deptProjs[0])
		}
		u.AllowedProjects = picked
		u.ProjectScopes = strings.Join(picked, ",")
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

	u.Department = DeptDefaultName(u.DeptCode)
	trimmedTitle := strings.TrimSpace(u.Title)
	if trimmedTitle == "" || trimmedTitle == "业务运营" || trimmedTitle == "业务主管" || trimmedTitle == "审核运营" || trimmedTitle == "上传运营" {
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
	if u == nil {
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

// 2.1 供应商机构、群组与准入设置
type QuarkOrg struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"` // BEIKE | SUPPLIER
	BizLine      string `json:"bizLine"`
	Active       bool   `json:"active"`
	GroupCount   int    `json:"groupCount"`
	UserCount    int    `json:"userCount"`
	AccountCount int    `json:"accountCount"`
	CreatedAt    int64  `json:"createdAt"`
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
	Total               int `json:"total"`
	PendingReview       int `json:"pendingReview"`
	ReadyExport         int `json:"readyExport"`
	Exported            int `json:"exported"`
	Rejected            int `json:"rejected"`
	Distributed         int `json:"distributed"`
	CustomerApproved    int `json:"customerApproved"`
	CustomerRejected    int `json:"customerRejected"`
	CustomerPending     int `json:"customerPending"`
	DedupKeyCount       int `json:"dedupKeyCount"`
	HistoryRowCount     int `json:"historyRowCount"`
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
	RowNo               int                  `json:"rowNo"`
	Platform            string               `json:"platform"`
	InvalidStatus       string               `json:"invalidStatus"`
	Nickname            string               `json:"nickname"`
	Homepage            string               `json:"homepage"`
	DupAcrossPlatform   string               `json:"dupAcrossPlatform"`
	AccountID           string               `json:"accountId"`
	Level               string               `json:"level"`
	Followers           string               `json:"followers"`
	Works               string               `json:"works"`
	AuditStatus         string               `json:"auditStatus"`
	DupStatus           string               `json:"dupStatus"`
	SubmitTime          string               `json:"submitTime"`
	UploadStatus        string               `json:"uploadStatus"`
	RejectReason        string               `json:"rejectReason"`
	Note                string               `json:"note"`
	DistributeTime      string               `json:"distributeTime"`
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
	TotalRows         int                 `json:"totalRows"`
	MatchedRows       int                 `json:"matchedRows"`
	UnmatchedRows     int                 `json:"unmatchedRows"`
	ApprovedRows      int                 `json:"approvedRows"`
	RejectedRows      int                 `json:"rejectedRows"`
	PendingRows       int                 `json:"pendingRows"`
	ConflictRows      int                 `json:"conflictRows"`
	LevelStats        map[string]int      `json:"levelStats"`
	OrgStats          []OrgDistributeStat `json:"orgStats"`
	HighlightColumns  []string            `json:"highlightColumns"`
	CurrentBeijingDay string              `json:"currentBeijingDay"`
}

type DistributionBatch struct {
	ID        int64  `json:"id"`
	ActorName string `json:"actorName"`
	Filename  string `json:"filename"`
	Total     int    `json:"total"`
	Matched   int    `json:"matched"`
	Synced    int    `json:"synced"`
	Approved  int    `json:"approved"`
	Rejected  int    `json:"rejected"`
	CreatedAt int64  `json:"createdAt"`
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
	ScreenshotURL      string `json:"screenshotUrl"`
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
	DouyinSuccess     int `json:"douyinSuccess"`
	DouyinFailed      int `json:"douyinFailed"`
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

type JdSummary struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Approved  int `json:"approved"`
	Rejected  int `json:"rejected"`
	Online    int `json:"online"`
	WithMedia int `json:"withMedia"`
}

// ==================== 3. 数据中心（中台：真实文件级存储，仅平台管理部可见） ====================

type SkillFileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Sha256 string `json:"sha256"`
}

type CenterSkill struct {
	ID            int64            `json:"id"`
	SkillCode     string           `json:"skillCode"`
	Name          string           `json:"name"`
	BizScope      string           `json:"bizScope"`
	Version       string           `json:"version"`
	Description   string           `json:"description"`
	PromptContent string           `json:"promptContent"`
	StorageDir    string           `json:"-"`
	Files         []SkillFileEntry `json:"files"`
	FileCount     int              `json:"fileCount"`
	TotalSize     int64            `json:"totalSize"`
	Enabled       bool             `json:"enabled"`
	UpdatedBy     string           `json:"updatedBy"`
	UpdatedAt     int64            `json:"updatedAt"`
}

type CenterMaterial struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	BizScope   string `json:"bizScope"`
	Category   string `json:"category"`
	Tags       string `json:"tags"`
	Summary    string `json:"summary"`
	Content    string `json:"content"`
	FileName   string `json:"fileName"`
	FilePath   string `json:"-"`
	MimeType   string `json:"mimeType"`
	FileSize   int64  `json:"fileSize"`
	FileSha256 string `json:"fileSha256"`
	UpdatedBy  string `json:"updatedBy"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// ==================== 4. 技术中心（API 密钥与接口日志：仅平台管理部可见） ====================

type SystemConfig struct {
	SupplierName          string `json:"supplierName"`
	Protocol              string `json:"protocol"`
	Host                  string `json:"host"`
	AppSecret             string `json:"appSecret"`
	AppSeverAuthStaticKey string `json:"appSeverAuthStaticKey"`
	StrictSignCheck       bool   `json:"strictSignCheck"`
	RequiredDateParam     string `json:"requiredDateParam"`
}

type TechApiKey struct {
	ID          int64  `json:"id"`
	Channel     string `json:"channel"`
	Name        string `json:"name"`
	Endpoint    string `json:"endpoint"`
	AppKey      string `json:"appKey"`
	AppSecret   string `json:"appSecret"`
	ExtraConfig string `json:"extraConfig"`
	Enabled     bool   `json:"enabled"`
	Remark      string `json:"remark"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type PullLog struct {
	ID         int64  `json:"id"`
	Channel    string `json:"channel"`
	Endpoint   string `json:"endpoint"`
	Query      string `json:"query"`
	ClientIP   string `json:"clientIp"`
	SignValid  bool   `json:"signValid"`
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	DurationMs int64  `json:"durationMs"`
	CreatedAt  int64  `json:"createdAt"`
}

// ==================== 5. 工作台分部门实时统计 ====================

type DashboardStats struct {
	ViewerBizLine        string          `json:"viewerBizLine"`
	TotalBooks           int             `json:"totalBooks"`
	PublishedBooks       int             `json:"publishedBooks"`
	MeituanPendingAudit  int             `json:"meituanPendingAudit"`
	PaidBooks            int             `json:"paidBooks"`
	SerialBooks          int             `json:"serialBooks"`
	FinishedBooks        int             `json:"finishedBooks"`
	TotalChapters        int             `json:"totalChapters"`
	TotalWords           int64           `json:"totalWords"`
	Cate1Counts          map[string]int  `json:"cate1Counts"`
	QuarkAccountTotal    int             `json:"quarkAccountTotal"`
	QuarkAccountPending  int             `json:"quarkAccountPending"`
	QuarkAccountExported int             `json:"quarkAccountExported"`
	QuarkTotal            int             `json:"quarkTotal"`
	QuarkAuthSuccess      int             `json:"quarkAuthSuccess"`
	QuarkHighValue        int             `json:"quarkHighValue"`
	QuarkPendingAudit     int             `json:"quarkPendingAudit"`
	JdGraphicTotal        int             `json:"jdGraphicTotal"`
	JdGraphicPendingAudit int             `json:"jdGraphicPendingAudit"`
	JdGraphicApproved     int             `json:"jdGraphicApproved"`
	JdGraphicOnline       int             `json:"jdGraphicOnline"`
	JdVideoTotal          int             `json:"jdVideoTotal"`
	JdVideoPendingAudit   int             `json:"jdVideoPendingAudit"`
	JdVideoApproved       int             `json:"jdVideoApproved"`
	JdVideoOnline         int             `json:"jdVideoOnline"`
	SkillCount            int             `json:"skillCount"`
	MaterialCount         int             `json:"materialCount"`
	TechKeyCount          int             `json:"techKeyCount"`
	UserCount             int             `json:"userCount"`
	TotalPullCount        int             `json:"totalPullCount"`
	SuccessPullRate       float64         `json:"successPullRate"`
	AvgLatencyMs          float64         `json:"avgLatencyMs"`
	RecentLogs            []PullLog       `json:"recentLogs"`
	RecentBooks           []Book          `json:"recentBooks"`
	RecentQuarkAccounts   []QuarkAccount  `json:"recentQuarkAccounts"`
	RecentQuark           []QuarkAuthItem `json:"recentQuark"`
	RecentJdGraphic       []JdContentItem `json:"recentJdGraphic"`
	RecentJdVideo         []JdContentItem `json:"recentJdVideo"`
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
	BizLine               string `json:"bizLine"`
	MinChapterWords       int    `json:"minChapterWords"`
	MinPublishChapters    int    `json:"minPublishChapters"`
	RequireCoverOnPublish bool   `json:"requireCoverOnPublish"`
	MinImageCount         int    `json:"minImageCount"`
	MinBodyWords          int    `json:"minBodyWords"`
	MinDurationSec        int    `json:"minDurationSec"`
	MaxDurationSec        int    `json:"maxDurationSec"`
	RequireSkuId          bool   `json:"requireSkuId"`
	ForbiddenWords        string `json:"forbiddenWords"`
	UpdatedBy             string `json:"updatedBy"`
	UpdatedAt             int64  `json:"updatedAt"`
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

type BizDashboardAnalytics struct {
	BizLine       string            `json:"bizLine"`
	Total         int               `json:"total"`
	Pending       int               `json:"pending"`
	Approved      int               `json:"approved"`
	Rejected      int               `json:"rejected"`
	Online        int               `json:"online"`
	ExtraCount    int               `json:"extraCount"` // 小说章节总数 / 京东含素材内容数
	PassRate      float64           `json:"passRate"`
	SupplierCount int               `json:"supplierCount"`
	Buckets       []BizBucketStat   `json:"buckets"`
	Suppliers     []BizSupplierStat `json:"suppliers"`
	Creators      []BizCreatorStat  `json:"creators"`
}

// ==================== 7. 超级管理员：全平台供应商统计总览 ====================

type AdminSupplierOrgItem struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	DeptCode       string `json:"deptCode"`
	DeptLabel      string `json:"deptLabel"`
	BizLine        string `json:"bizLine"`
	ProjectLabel   string `json:"projectLabel"`
	BizLabel       string `json:"bizLabel"`
	UnitLabel      string `json:"unitLabel"`
	ManagePath     string `json:"managePath"`
	Active         bool   `json:"active"`
	GroupCount     int    `json:"groupCount"`
	UserCount      int    `json:"userCount"`
	TotalSubmitted int    `json:"totalSubmitted"`
	TotalApproved  int    `json:"totalApproved"`
	TotalOnline    int    `json:"totalOnline"`
	CreatedAt      int64  `json:"createdAt"`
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
