package config

import (
	"context"
	"errors"
	"net/http"
)

// ErrEnterpriseAccountNotFound 表示宿主确认该登录名不属于企业账号。
var ErrEnterpriseAccountNotFound = errors.New("账号或密码错误")

// EnterpriseIdentity 描述由宿主 AIGC 内容管理平台认证通过的用户身份与配额信息
type EnterpriseIdentity struct {
	AIGCUserID         int64
	Username           string
	Nickname           string
	Email              string
	Phone              string
	Department         string
	Title              string
	Avatar             string
	Signature          string
	MustChangePwd      bool
	AccountType        string // admin | supplier | internal
	Role               string
	DeptCode           string
	BizLine            string
	DeptAllProjects    bool
	AllowedProjects    []string
	OrgID              int64
	OrgName            string
	GroupName          string
	IsSupplier         bool
	YuntuEnabled       bool
	CanAccessManage    bool
	ManageEntryPath    string
	CanUseCustomApiKey bool
	AiQuotaMicros      int64
	YuntuUserID        string
	WorkspaceID        string
	YuntuKeyID         string
}

// EnterpriseProfileUpdate 描述统一资料更新补丁（nil 指针表示保持原值）。
type EnterpriseProfileUpdate struct {
	Nickname   string
	Signature  *string
	Avatar     *string
	Email      *string
	Phone      *string
	Department *string
	Title      *string
}

// SharedChannelSpec 描述由 AIGC 管理平台共享给云图的 AI 上游站点配置
type SharedChannelSpec struct {
	ID              int64
	Name            string
	BaseURL         string
	APIKey          string
	ProtocolMode    string
	Region          string
	SupportedModels []string
	ModelMapping    map[string]string
	AllowAnyModel   bool
	Priority        int
	Enabled         bool
	LastCheckStatus string
}

// SharedModelCatalogSpec 描述共享模型目录项
type SharedModelCatalogSpec struct {
	ModelID          string
	DisplayName      string
	Modality         string
	Vendor           string
	Enabled          bool
	PEEnabled        bool
	PreferredSiteIDs []int64
}

// UsageAuditEntry 描述云图侧消费结算后回写 AIGC 审计日志的记录
type UsageAuditEntry struct {
	AIGCUserID    int64
	ModelID       string
	Modality      string
	ChannelName   string
	PointsMicros  int64
	CostCNYMicros int64
	LatencyMs     int64
	Success       bool
}

// DeliveryTargetOption 描述当前用户可投递的业务项目目标
type DeliveryTargetOption struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	MediaKind   string `json:"mediaKind"` // image | video | mixed
}

// DeliveryNovelBookOption 描述可绑定封面图的美团小说书目
type DeliveryNovelBookOption struct {
	BookID        string `json:"bookId"`
	BookName      string `json:"bookName"`
	AuthorName    string `json:"authorName"`
	CoverImageURL string `json:"coverImageUrl"`
}

// DeliveryTargetsView 返回云图弹窗所需的可投递目标与书目候选
type DeliveryTargetsView struct {
	Targets    []DeliveryTargetOption    `json:"targets"`
	NovelBooks []DeliveryNovelBookOption `json:"novelBooks,omitempty"`
}

// ProjectDeliveryMediaItem 描述解析后的待投递媒体字节与元信息
type ProjectDeliveryMediaItem struct {
	Filename string
	MimeType string
	Data     []byte
}

// ProjectDeliveryInput 描述从云图投递到 AIGC 业务项目的完整请求
type ProjectDeliveryInput struct {
	TargetProject  string
	IdempotencyKey string
	WorkOrderID    string
	Title          string
	BodyText       string
	SkuID          string
	ProductName    string
	ProductURL     string
	Category       string
	Channel        string
	BookID         string
	Tags           string
	DurationSec    int
	AspectRatio    string
	MediaItems     []ProjectDeliveryMediaItem
}

// ProjectDeliveryResult 描述投递成功后的回执信息
type ProjectDeliveryResult struct {
	TargetProject string   `json:"targetProject"`
	TargetLabel   string   `json:"targetLabel"`
	RecordID      string   `json:"recordId"`
	Message       string   `json:"message"`
	ManagePath    string   `json:"managePath"`
	SavedURLs     []string `json:"savedUrls,omitempty"`
}

// WorkspaceWorkOrderItem 描述创作空间可查询的企业工单。
type WorkspaceWorkOrderItem struct {
	ID            int64  `json:"id"`
	TargetProject string `json:"targetProject"`
	Title         string `json:"title"`
	BookID        string `json:"bookId,omitempty"`
	BookTitle     string `json:"bookTitle,omitempty"`
	SkuID         string `json:"skuId,omitempty"`
	ProductName   string `json:"productName,omitempty"`
	ProductURL    string `json:"productUrl,omitempty"`
	Category      string `json:"category,omitempty"`
	DurationSec   int    `json:"durationSec,omitempty"`
	AspectRatio   string `json:"aspectRatio,omitempty"`
	Status        string `json:"status"`
}

// EnterpriseWorkOrderBridge 由支持创作空间工单查询的宿主实现。
type EnterpriseWorkOrderBridge interface {
	ListWorkspaceWorkOrders(ctx context.Context, aigcUserID int64, targetProject string) ([]WorkspaceWorkOrderItem, error)
}

// EnterpriseStorageBridge 由支持服务端统一对象存储配置的宿主实现。
type EnterpriseStorageBridge interface {
	ResolveEnterpriseObjectStorage(ctx context.Context) map[string]any
}

// EnterpriseBridge 定义贝壳云图向宿主 AIGC 内容管理平台请求认证、渠道与投递的依赖倒置端口
type EnterpriseBridge interface {
	AuthenticateRequest(ctx context.Context, r *http.Request) (*EnterpriseIdentity, error)
	ExchangeSSOTicket(ctx context.Context, ticket string) (*EnterpriseIdentity, string, error)
	LoginWithCredentials(ctx context.Context, account, password, clientIP string) (*EnterpriseIdentity, string, error)
	Logout(ctx context.Context, r *http.Request) error
	WriteSSOCookie(w http.ResponseWriter, r *http.Request, token string)
	ClearSSOCookie(w http.ResponseWriter, r *http.Request)
	UpdateUserProfile(ctx context.Context, aigcUserID int64, patch EnterpriseProfileUpdate) (*EnterpriseIdentity, error)
	ChangeUserPassword(ctx context.Context, aigcUserID int64, oldPassword, newPassword string) error
	ListSharedChannels(ctx context.Context) ([]SharedChannelSpec, []SharedModelCatalogSpec, error)
	RecordPlatformUsage(ctx context.Context, entry UsageAuditEntry)
	ListDeliveryTargets(ctx context.Context, aigcUserID int64, bookKeyword string) (DeliveryTargetsView, error)
	DeliverToProject(ctx context.Context, aigcUserID int64, input ProjectDeliveryInput) (ProjectDeliveryResult, error)
	ListEnterpriseSkills(ctx context.Context, r *http.Request) (skills []map[string]any, disabledBuiltinIDs []string, canManage bool, err error)
}
