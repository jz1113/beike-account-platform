package embed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"beike.local/cloud/src/backend/internal/app"
	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/relay"
)

// 对外导出企业类型，供创作引擎外的宿主模块实现企业桥接接口。
type (
	EnterpriseBridge           = config.EnterpriseBridge
	EnterpriseWorkOrderBridge  = config.EnterpriseWorkOrderBridge
	EnterpriseAuthenticator    = config.EnterpriseAuthenticator
	EnterpriseIdentity         = config.EnterpriseIdentity
	EnterpriseProfileUpdate    = config.EnterpriseProfileUpdate
	SharedChannelSpec          = config.SharedChannelSpec
	SharedModelCatalogSpec     = config.SharedModelCatalogSpec
	UsageAuditEntry            = config.UsageAuditEntry
	DeliveryTargetOption       = config.DeliveryTargetOption
	DeliveryNovelBookOption    = config.DeliveryNovelBookOption
	DeliveryTargetsView        = config.DeliveryTargetsView
	ProjectDeliveryMediaItem   = config.ProjectDeliveryMediaItem
	ProjectDeliveryInput       = config.ProjectDeliveryInput
	ProjectDeliveryResult      = config.ProjectDeliveryResult
	WorkspaceWorkOrderItem     = config.WorkspaceWorkOrderItem
	BuiltinSkillFileSummary    = assistant.BuiltinSkillFileSummary
	BuiltinSkillPackageSummary = assistant.BuiltinSkillPackageSummary
)

// ListBuiltinSkillPackages 对外导出系统内置技能摘要列表，供宿主管理台统一展示与控制。
func ListBuiltinSkillPackages() []BuiltinSkillPackageSummary {
	return assistant.ListBuiltinSkillPackages()
}

// Options 定义在 AIGC 管理平台主进程内嵌入运行贝壳云图时的启动配置。
type Options struct {
	DataDir        string
	StaticDir      string
	ProjectRoot    string
	RelaySecretKey string
	Enterprise     config.EnterpriseBridge
	Production     bool
}

func resolveYuntuProjectRoot(explicit, fallbackDataDir string) string {
	candidates := []string{
		strings.TrimSpace(explicit),
		strings.TrimSpace(os.Getenv("BEIKE_CREATOR_ROOT")),
		strings.TrimSpace(os.Getenv("BEIKE_YUNTU_ROOT")),
		".",
		"./creator",
		filepath.Join("..", "creator"),
		"./yuntu",
		filepath.Join("..", "yuntu"),
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, statErr := os.Stat(filepath.Join(abs, "tools", "scripts")); statErr == nil && info.IsDir() {
			return abs
		}
		if info, statErr := os.Stat(filepath.Join(abs, "src", "shared", "contracts", "openapi.yaml")); statErr == nil && !info.IsDir() {
			return abs
		}
	}
	return fallbackDataDir
}

// Runtime 对外暴露云图路由处理器及配额/渠道实时同步能力。
type Runtime struct {
	Handler http.Handler
	cfg     config.Config
	inner   *app.EmbeddedRuntime
}

// NewEmbeddedRuntime 初始化贝壳云图嵌入式运行时，并完成共享 AI 渠道初次全量同步。
func NewEmbeddedRuntime(ctx context.Context, opts Options) (*Runtime, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "beike-yuntu-data")
	}
	if abs, absErr := filepath.Abs(dataDir); absErr == nil {
		dataDir = abs
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建云图数据目录失败: %w", err)
	}
	storageRoot := filepath.Join(dataDir, "storage")
	_ = os.MkdirAll(storageRoot, 0o755)
	dbPath := filepath.Join(dataDir, "yuntu.db")

	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("加载云图运行时配置失败: %w", err)
	}
	projectRoot := resolveYuntuProjectRoot(opts.ProjectRoot, dataDir)
	cfg.Root = projectRoot
	cfg.SetDefaultEnv("AZHUO_DATA_DIR", dataDir)
	if modelsDir := filepath.Join(projectRoot, "models"); func() bool {
		info, statErr := os.Stat(modelsDir)
		return statErr == nil && info.IsDir()
	}() {
		cfg.SetDefaultEnv("BEIKE_MODELS_DIR", modelsDir)
	}
	cfg.DatabasePath = dbPath
	cfg.DatabaseURL = "file:" + dbPath
	cfg.WebDistDir = strings.TrimSpace(opts.StaticDir)
	cfg.Enterprise = opts.Enterprise
	if opts.Production {
		cfg.NodeEnv = "production"
	} else {
		cfg.NodeEnv = "development"
	}

	relaySecret := strings.TrimSpace(opts.RelaySecretKey)
	if relaySecret == "" {
		sum := sha256.Sum256([]byte("beike-yuntu-embed:" + dataDir))
		relaySecret = hex.EncodeToString(sum[:])
	}
	cfg.RelaySecretKey = relaySecret
	if strings.TrimSpace(cfg.AccessToken) == "" || config.IsPlaceholderToken(cfg.AccessToken) {
		sum := sha256.Sum256([]byte("beike-yuntu-media:" + relaySecret))
		cfg.AccessToken = hex.EncodeToString(sum[:])
	}
	if strings.TrimSpace(cfg.AdminToken) == "" || config.IsPlaceholderToken(cfg.AdminToken) {
		sum := sha256.Sum256([]byte("beike-yuntu-admin:" + relaySecret))
		cfg.AdminToken = hex.EncodeToString(sum[:])
	}

	inner, err := app.StartEmbedded(ctx, cfg)
	if err != nil {
		return nil, err
	}
	rt := &Runtime{
		Handler: inner.Handler,
		cfg:     cfg,
		inner:   inner,
	}
	if opts.Enterprise != nil {
		_ = rt.SyncChannels(ctx)
	}
	return rt, nil
}

// Shutdown 优雅关闭嵌入式云图后台任务与数据库。
func (r *Runtime) Shutdown(ctx context.Context) error {
	if r == nil || r.inner == nil {
		return nil
	}
	return r.inner.Shutdown(ctx)
}

// SyncUserQuota 将管理平台用户的启停状态与有限 AI 总额同步至云图库。
func (r *Runtime) SyncUserQuota(ctx context.Context, identity *config.EnterpriseIdentity) error {
	if r == nil {
		return nil
	}
	_, err := relay.SyncEnterpriseUser(ctx, r.cfg, identity)
	return err
}

// GetUserQuotaSummary 查询指定企业用户在云图侧的累计已用与在途预扣微积分。
func (r *Runtime) GetUserQuotaSummary(ctx context.Context, aigcUserID int64) (usedMicros, reservedMicros int64, ok bool) {
	if r == nil {
		return 0, 0, false
	}
	return relay.GetEnterpriseUserQuota(ctx, r.cfg, aigcUserID)
}

// ConsumeQuota 对管理平台直连开放接口与内置 Agent 调用执行统一额度校验与扣减。
func (r *Runtime) ConsumeQuota(ctx context.Context, identity *config.EnterpriseIdentity, amountMicros int64, opID, modelID, note string) error {
	if r == nil {
		return nil
	}
	return relay.ConsumeEnterpriseUserQuota(ctx, r.cfg, identity, amountMicros, opID, modelID, note)
}

// SyncChannels 将管理平台的共享 AI 站点池同步至云图调度器。
func (r *Runtime) SyncChannels(ctx context.Context) error {
	if r == nil {
		return nil
	}
	return relay.SyncEnterpriseChannels(ctx, r.cfg)
}

// AllowsPublicRegistration 读取云图运行时的公众自助注册策略。
func (rt *Runtime) AllowsPublicRegistration(ctx context.Context) bool {
	return rt != nil && rt.inner != nil && auth.RuntimePolicy(ctx, rt.cfg).AllowPublicRegister
}

// RequiresMembershipForBYOK 读取云图的自定义密钥会员策略。
func (rt *Runtime) RequiresMembershipForBYOK(ctx context.Context) bool {
	return rt != nil && rt.inner != nil && auth.RuntimePolicy(ctx, rt.cfg).RequireMembershipForByok
}
