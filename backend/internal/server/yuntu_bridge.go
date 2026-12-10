package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
)

type internalJdCollectKey struct{}

// YuntuBridge 实现贝壳云图与 AIGC 管理平台的双向桥接（身份认证、配额账本同步、渠道共享与作品投递）。
type YuntuBridge struct {
	server                *Server
	runtime               *yuntuembed.Runtime
	quotaMu               sync.Mutex
	quotaSnapshots        map[int64]quotaSnapshot
	pendingQuotaUserLocks [pendingQuotaShardCount]sync.Mutex
	pendingQuotaMu        sync.Mutex
	pendingQuotas         map[int64]map[string]pendingQuotaEntry
	pendingQuotaTTL       time.Duration
	wbPoolOnce            sync.Once
	wbPool                *jdWanbangGatewayPool
}

func (b *YuntuBridge) getWanbangPool() *jdWanbangGatewayPool {
	b.wbPoolOnce.Do(func() {
		b.wbPool = newJdWanbangGatewayPool(nil, wanbangDefaultScheme, nil)
	})
	return b.wbPool
}

// NewYuntuBridge 创建挂接在 AIGC Server 上的桥接适配器。
func NewYuntuBridge(srv *Server) *YuntuBridge {
	return &YuntuBridge{server: srv}
}

// SetRuntime 绑定初始化完成后的云图嵌入式运行时实例。
func (b *YuntuBridge) SetRuntime(rt *yuntuembed.Runtime) {
	b.runtime = rt
}

func resolveManageEntryPath(u *model.User) string {
	if u == nil {
		return "/manage/"
	}
	if u.Role == "admin" {
		return "/manage/"
	}
	if u.IsExternalSupplier() {
		if len(u.AllowedProjects) == 1 {
			switch u.AllowedProjects[0] {
			case "quark_account":
				return "/manage/quark/accounts"
			case "meituan_novel":
				return "/manage/novel/books"
			case "jd_graphic":
				return "/manage/jd/graphic"
			case "jd_video":
				return "/manage/jd/video"
			}
		}
		if u.BizLine == "quark_supplier" || u.BizLine == "quark_account" {
			return "/manage/quark/accounts"
		}
		if u.BizLine == "meituan_novel" {
			return "/manage/novel/books"
		}
		if u.BizLine == "jd_graphic" {
			return "/manage/jd/graphic"
		}
		if u.BizLine == "jd_video" {
			return "/manage/jd/video"
		}
	}
	return "/manage/"
}

func resolveEnterpriseAvatar(raw string) string {
	v := strings.TrimSpace(raw)
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") ||
		strings.HasPrefix(v, "data:image/") || strings.HasPrefix(v, "/") {
		return v
	}
	return ""
}

func (b *YuntuBridge) toEnterpriseIdentity(ctx context.Context, u *model.User) *yuntuembed.EnterpriseIdentity {
	if u == nil {
		return nil
	}
	accountType := "internal"
	if u.Role == "c_user" {
		accountType = "c_user"
	} else if u.Role == "admin" {
		accountType = "admin"
	} else if u.IsExternalSupplier() {
		accountType = "supplier"
	}
	effectiveYuntu := u.YuntuEnabled
	if b != nil && b.server != nil {
		effectiveYuntu = b.server.isUserYuntuEffective(u)
	}
	return &yuntuembed.EnterpriseIdentity{
		AIGCUserID:         u.ID,
		Username:           u.Username,
		Nickname:           u.Nickname,
		Email:              strings.TrimSpace(u.Email),
		Phone:              strings.TrimSpace(u.Phone),
		Department:         strings.TrimSpace(u.Department),
		Title:              strings.TrimSpace(u.Title),
		Avatar:             resolveEnterpriseAvatar(u.AvatarColor),
		Signature:          strings.TrimSpace(u.Bio),
		MustChangePwd:      u.MustChangePwd,
		AccountType:        accountType,
		Role:               u.Role,
		DeptCode:           u.DeptCode,
		BizLine:            u.BizLine,
		DeptAllProjects:    u.DeptAllProjects,
		AllowedProjects:    append([]string(nil), u.AllowedProjects...),
		OrgID:              u.OrgID,
		OrgName:            u.OrgName,
		GroupName:          strings.TrimSpace(u.GroupName),
		IsSupplier:         u.IsExternalSupplier(),
		YuntuEnabled:       effectiveYuntu,
		CanAccessManage:    u.Role != "c_user",
		ManageEntryPath:    resolveManageEntryPath(u),
		CanUseCustomApiKey: effectiveYuntu && (u.Role != "c_user" || (b != nil && b.runtime != nil && !b.runtime.RequiresMembershipForBYOK(ctx))),
		AiQuotaMicros:      u.AiQuotaMicros,
		YuntuUserID:        fmt.Sprintf("ent_u_%d", u.ID),
		WorkspaceID:        fmt.Sprintf("ent_ws_%d", u.ID),
		YuntuKeyID:         fmt.Sprintf("ent_key_%d", u.ID),
	}
}

// SyncUserQuota 实现 server.YuntuSyncHook。
func (b *YuntuBridge) SyncUserQuota(ctx context.Context, u *model.User) error {
	if b == nil || b.server == nil || b.runtime == nil || u == nil {
		return errors.New("云图配额服务未就绪")
	}
	b.quotaMu.Lock()
	defer b.quotaMu.Unlock()
	delete(b.quotaSnapshots, u.ID)
	current, err := b.server.store.GetUserByID(u.ID)
	if err != nil {
		return err
	}
	return b.runtime.SyncUserQuota(ctx, b.toEnterpriseIdentity(ctx, current))
}

// GetUserQuotaSummary 实现 server.YuntuSyncHook（叠加本进程内尚未落账的在途预占微积分）。
func (b *YuntuBridge) GetUserQuotaSummary(ctx context.Context, userID int64) (int64, int64, bool) {
	if b == nil || b.runtime == nil {
		return 0, 0, false
	}
	used, reserved, ok := b.runtime.GetUserQuotaSummary(ctx, userID)
	if !ok {
		return 0, 0, false
	}
	return used, reserved + b.localPendingQuotaSum(userID), true
}

func (b *YuntuBridge) pendingQuotaEntryTTL() time.Duration {
	if b != nil && b.pendingQuotaTTL > 0 {
		return b.pendingQuotaTTL
	}
	return defaultPendingQuotaTTL
}

func (b *YuntuBridge) localPendingQuotaSum(userID int64) int64 {
	if b == nil || userID <= 0 {
		return 0
	}
	now := time.Now()
	b.pendingQuotaMu.Lock()
	defer b.pendingQuotaMu.Unlock()
	return b.localPendingQuotaSumLocked(userID, "", now)
}

func (b *YuntuBridge) localPendingQuotaSumLocked(userID int64, excludeOpID string, now time.Time) int64 {
	if b == nil || b.pendingQuotas == nil {
		return 0
	}
	ops := b.pendingQuotas[userID]
	if len(ops) == 0 {
		return 0
	}
	var sum int64
	for op, entry := range ops {
		if !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt) {
			delete(ops, op)
			continue
		}
		if excludeOpID != "" && op == excludeOpID {
			continue
		}
		if entry.micros > 0 {
			sum += entry.micros
		}
	}
	if len(ops) == 0 {
		delete(b.pendingQuotas, userID)
	}
	return sum
}

// ReserveQuota 实现 server.YuntuQuotaReserver：按 userID 分片锁隔离 SQLite 账本读与内存预占写入。
func (b *YuntuBridge) ReserveQuota(ctx context.Context, u *model.User, estimatedMicros int64, opID, modelID string) error {
	if u == nil || u.AiQuotaMicros < 0 {
		return nil
	}
	if b == nil || b.runtime == nil {
		return errQuotaServiceUnavailable
	}
	if estimatedMicros <= 0 {
		estimatedMicros = defaultEstimatedQuotaMicros(modelID)
	}
	op := strings.TrimSpace(opID)
	if op == "" {
		op = fmt.Sprintf("bridge_%d_%d", u.ID, time.Now().UnixNano())
	}

	shard := &b.pendingQuotaUserLocks[pendingQuotaShardIndex(u.ID)]
	shard.Lock()
	defer shard.Unlock()

	used, reserved, ok := b.runtime.GetUserQuotaSummary(ctx, u.ID)
	if !ok {
		return errQuotaServiceUnavailable
	}
	now := time.Now()
	ttl := b.pendingQuotaEntryTTL()
	b.pendingQuotaMu.Lock()
	defer b.pendingQuotaMu.Unlock()

	localPending := b.localPendingQuotaSumLocked(u.ID, op, now)
	remaining := u.AiQuotaMicros - used - reserved - localPending
	if remaining <= 0 || ((localPending > 0 || reserved > 0) && remaining < estimatedMicros) {
		return errQuotaInsufficient
	}
	if b.pendingQuotas == nil {
		b.pendingQuotas = make(map[int64]map[string]pendingQuotaEntry)
	}
	if b.pendingQuotas[u.ID] == nil {
		b.pendingQuotas[u.ID] = make(map[string]pendingQuotaEntry)
	}
	b.pendingQuotas[u.ID][op] = pendingQuotaEntry{
		micros:    estimatedMicros,
		expiresAt: now.Add(ttl),
	}
	return nil
}

// ReleaseQuota 实现 server.YuntuQuotaReserver：幂等释放在途微积分预占并清理空桶。
func (b *YuntuBridge) ReleaseQuota(_ context.Context, userID int64, opID string) error {
	if b == nil || userID <= 0 {
		return nil
	}
	op := strings.TrimSpace(opID)
	if op == "" {
		return nil
	}
	b.pendingQuotaMu.Lock()
	defer b.pendingQuotaMu.Unlock()
	if b.pendingQuotas == nil {
		return nil
	}
	if ops := b.pendingQuotas[userID]; ops != nil {
		delete(ops, op)
		if len(ops) == 0 {
			delete(b.pendingQuotas, userID)
		}
	}
	return nil
}

// RebindQuota 将桥接层内的在途微积分预占从临时操作号原子迁移至持久化 taskID（供观察者在任务终态幂等释放）。
func (b *YuntuBridge) RebindQuota(userID int64, oldOpID, newOpID string) bool {
	oldOp := strings.TrimSpace(oldOpID)
	newOp := strings.TrimSpace(newOpID)
	if b == nil || userID <= 0 || oldOp == "" || newOp == "" {
		return false
	}
	now := time.Now()
	b.pendingQuotaMu.Lock()
	defer b.pendingQuotaMu.Unlock()
	if b.pendingQuotas == nil {
		return false
	}
	ops := b.pendingQuotas[userID]
	if ops == nil {
		return false
	}
	entry, exists := ops[oldOp]
	if !exists {
		return false
	}
	delete(ops, oldOp)
	if !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt) {
		if len(ops) == 0 {
			delete(b.pendingQuotas, userID)
		}
		return false
	}
	ops[newOp] = entry
	return true
}

// SyncChannels 实现 server.YuntuSyncHook。
func (b *YuntuBridge) SyncChannels(ctx context.Context) error {
	if b == nil || b.runtime == nil {
		return nil
	}
	return b.runtime.SyncChannels(ctx)
}

// ConsumeQuota 实现 server.YuntuSyncHook。
func (b *YuntuBridge) ConsumeQuota(ctx context.Context, u *model.User, amountMicros int64, opID, modelID, note string) error {
	if b == nil || b.runtime == nil || u == nil {
		return errors.New("云图配额服务未就绪")
	}
	return b.runtime.ConsumeQuota(ctx, b.toEnterpriseIdentity(ctx, u), amountMicros, opID, modelID, note)
}

// RecordHostAiTask 实现 server.YuntuSyncHook（兼容单条与批量切片）。
func (b *YuntuBridge) RecordHostAiTask(ctx context.Context, input any) error {
	if b == nil || b.runtime == nil {
		return nil
	}
	switch v := input.(type) {
	case yuntuembed.HostAiTaskInput:
		return b.runtime.RecordHostAiTask(ctx, v)
	case []yuntuembed.HostAiTaskInput:
		return b.runtime.RecordHostAiTasks(ctx, v)
	default:
		return nil
	}
}

type quotaSnapshot struct {
	version, status    int
	enabled, effective bool
	micros             int64
	role               string
	expires            time.Time
}

// AuthenticateRequest 校验请求的统一同源会话态（自动穿透失效 Authorization 头尝试有效 SSO Cookie），返回映射身份。
func (b *YuntuBridge) AuthenticateRequest(ctx context.Context, r *http.Request) (*yuntuembed.EnterpriseIdentity, error) {
	if b == nil || b.server == nil {
		return nil, errors.New("服务未就绪")
	}
	_, u, errCode, errMsg := b.server.verifyAnyRequestUser(r)
	if errCode != 0 || u == nil {
		if errMsg == "" {
			errMsg = "未提供认证令牌"
		}
		return nil, errors.New(errMsg)
	}
	ent := b.toEnterpriseIdentity(ctx, u)
	realEffective := ent.YuntuEnabled
	allowInternalJdCollect := false
	if ctx != nil {
		if allow, _ := ctx.Value(internalJdCollectKey{}).(bool); allow {
			allowInternalJdCollect = true
			ent.YuntuEnabled = true
		}
	}
	if b.runtime != nil {
		b.quotaMu.Lock()
		defer b.quotaMu.Unlock()
		now := time.Now()
		snapshot := quotaSnapshot{u.TokenVersion, u.Status, u.YuntuEnabled, realEffective, u.AiQuotaMicros, u.Role, time.Time{}}
		old := b.quotaSnapshots[u.ID]
		expires := old.expires
		old.expires = time.Time{}
		if snapshot != old || !now.Before(expires) {
			// 进入同步锁后重新读取，避免并发配额变更被先前读取的身份覆盖。
			current, err := b.server.store.GetUserByID(u.ID)
			if err != nil || current == nil || current.TokenVersion != u.TokenVersion || current.Status != 1 {
				return nil, errors.New("账号状态已变更")
			}
			ent = b.toEnterpriseIdentity(ctx, current)
			curEffective := ent.YuntuEnabled
			if allowInternalJdCollect {
				ent.YuntuEnabled = true
			}
			if err := b.runtime.SyncUserQuota(ctx, ent); err != nil {
				return nil, err
			}
			if b.quotaSnapshots == nil {
				b.quotaSnapshots = make(map[int64]quotaSnapshot)
			}
			if len(b.quotaSnapshots) >= 16384 {
				clear(b.quotaSnapshots)
			}
			b.quotaSnapshots[u.ID] = quotaSnapshot{current.TokenVersion, current.Status, current.YuntuEnabled, curEffective, current.AiQuotaMicros, current.Role, now.Add(30 * time.Second)}
		}
	}
	return ent, nil
}

// ExchangeSSOTicket 将来自管理平台的 60 秒一次性免登票据兑换为正式跨子域 JWT 会话。
func (b *YuntuBridge) ExchangeSSOTicket(ctx context.Context, ticket string) (*yuntuembed.EnterpriseIdentity, string, error) {
	if b == nil || b.server == nil {
		return nil, "", errors.New("服务未就绪")
	}
	claims, err := auth.ParseHandoffTicket(b.server.jwtSecret, ticket)
	if err != nil {
		return nil, "", err
	}
	u, err := b.server.store.GetUserByID(claims.UserID)
	if err != nil || u == nil || u.Status != 1 || claims.TokenVer != u.TokenVersion {
		return nil, "", errors.New("免登票据已失效")
	}
	if !b.server.isUserYuntuEffective(u) {
		return nil, "", errors.New("当前账号或其所属项目尚未开放创作工具权限")
	}
	token, err := auth.SignTokenWithVer(b.server.jwtSecret, u.ID, u.Username, u.Role, u.BizLine, u.TokenVersion)
	if err != nil {
		return nil, "", err
	}
	used, err := b.server.store.ConsumeHandoffTicket(ctx, claims.Nonce, claims.Exp)
	if err != nil {
		return nil, "", fmt.Errorf("兑换免登票据失败：%w", err)
	}
	if !used {
		return nil, "", errors.New("免登票据已使用或已过期")
	}
	ent := b.toEnterpriseIdentity(ctx, u)
	if b.runtime != nil {
		_ = b.SyncUserQuota(ctx, u)
	}
	return ent, token, nil
}

// LoginWithCredentials 在统一登录框中直接验证内部工号/手机号/邮箱与密码。
func (b *YuntuBridge) LoginWithCredentials(ctx context.Context, account, password, clientIP string) (*yuntuembed.EnterpriseIdentity, string, error) {
	if b == nil || b.server == nil {
		return nil, "", errors.New("服务未就绪")
	}
	uname := strings.TrimSpace(account)
	if allowed, waitMins := b.server.limiter.check(uname, clientIP); !allowed {
		return nil, "", fmt.Errorf("登录失败次数过多，请 %d 分钟后再试", waitMins)
	}
	user, err := b.server.store.GetUserByUsername(uname)
	if errors.Is(err, sql.ErrNoRows) && uname != "" {
		user, err = b.server.store.GetUserByPhone(uname)
	}
	if errors.Is(err, sql.ErrNoRows) && strings.Contains(uname, "@") {
		user, err = b.server.store.GetUserByEmail(uname)
		if errors.Is(err, sql.ErrNoRows) {
			// 仅宿主确无此邮箱身份时，交由创作端验证历史独立账号。
			return nil, "", yuntuembed.ErrEnterpriseAccountNotFound
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", errors.New("登录服务暂不可用")
	}
	if user == nil || !auth.VerifyPassword(password, user.Salt, user.Password) || user.Status != 1 {
		b.recordLoginFailure(uname, clientIP)
		return nil, "", errors.New("账号或密码错误")
	}
	b.server.limiter.clear(uname, clientIP)
	if !auth.IsBcryptHash(user.Password) {
		b.server.store.UpgradeUserPasswordHash(user.ID, password)
	}
	b.server.store.TouchUserLogin(user.ID)
	token, err := auth.SignTokenWithVer(b.server.jwtSecret, user.ID, user.Username, user.Role, user.BizLine, user.TokenVersion)
	if err != nil {
		return nil, "", errors.New("签发登录令牌失败")
	}
	ent := b.toEnterpriseIdentity(ctx, user)
	if b.runtime != nil {
		_ = b.SyncUserQuota(ctx, user)
	}
	return ent, token, nil
}

func (b *YuntuBridge) recordLoginFailure(account, clientIP string) {
	if b.server.limiter.recordFailure(account, clientIP) {
		b.server.store.RecordBizLog("platform_api", 1, "安全防护中心", 0, account, "security", "统一门户登录暴力破解触发临时锁定", "IP="+clientIP)
	}
}

// RecordStandaloneLoginResult 将历史独立账号的密码验证结果计入统一门户的登录保护。
func (b *YuntuBridge) RecordStandaloneLoginResult(account, clientIP string, success bool) {
	if success {
		b.server.limiter.clear(account, clientIP)
		return
	}
	b.recordLoginFailure(account, clientIP)
}

// Logout 处理退出登录并递增 TokenVersion 使全站同源会话立即失效。
func (b *YuntuBridge) Logout(_ context.Context, r *http.Request) error {
	if b == nil || b.server == nil || r == nil {
		return nil
	}
	for _, token := range b.server.extractAuthTokens(r) {
		if claims, err := auth.ParseToken(b.server.jwtSecret, token); err == nil && claims != nil {
			b.server.store.BumpUserTokenVersion(claims.UserID)
		}
	}
	return nil
}

// UpdateUserProfile 同步更新 AIGC 主库与云图账本的个人资料（昵称、签名、头像、邮箱、手机号、部门、职务）。
func (b *YuntuBridge) UpdateUserProfile(
	ctx context.Context,
	aigcUserID int64,
	patch yuntuembed.EnterpriseProfileUpdate,
) (*yuntuembed.EnterpriseIdentity, error) {
	if b == nil || b.server == nil || aigcUserID <= 0 {
		return nil, errors.New("服务未就绪或用户无效")
	}
	cur, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || cur == nil {
		return nil, errors.New("账号不存在")
	}
	nextNickname := strings.TrimSpace(patch.Nickname)
	if nextNickname == "" {
		nextNickname = cur.Nickname
	}
	nextBio := cur.Bio
	if patch.Signature != nil {
		nextBio = strings.TrimSpace(*patch.Signature)
	}
	nextAvatar := cur.AvatarColor
	if patch.Avatar != nil {
		if trimmed := strings.TrimSpace(*patch.Avatar); trimmed != "" {
			nextAvatar = trimmed
		}
	}
	nextEmail := cur.Email
	if patch.Email != nil {
		nextEmail = strings.TrimSpace(*patch.Email)
	}
	nextPhone := cur.Phone
	if patch.Phone != nil {
		nextPhone = strings.TrimSpace(*patch.Phone)
	}
	nextDept := cur.Department
	if patch.Department != nil {
		nextDept = strings.TrimSpace(*patch.Department)
	}
	nextTitle := cur.Title
	if patch.Title != nil {
		nextTitle = strings.TrimSpace(*patch.Title)
	}
	updated, err := b.server.store.UpdateUserProfile(aigcUserID, model.User{
		Nickname:    nextNickname,
		Email:       nextEmail,
		Phone:       nextPhone,
		Department:  nextDept,
		Title:       nextTitle,
		AvatarColor: nextAvatar,
		Bio:         nextBio,
	}, cur.Role == "admin")
	if err != nil {
		return nil, err
	}
	ent := b.toEnterpriseIdentity(ctx, updated)
	if b.runtime != nil {
		_ = b.SyncUserQuota(ctx, updated)
	}
	return ent, nil
}

// ChangeUserPassword 校验原密码后更新登录密码并清理 MustChangePwd 标记。
func (b *YuntuBridge) ChangeUserPassword(_ context.Context, aigcUserID int64, oldPassword, newPassword string) error {
	if b == nil || b.server == nil || aigcUserID <= 0 {
		return errors.New("服务未就绪")
	}
	if len([]byte(newPassword)) < 6 {
		return errors.New("新密码长度不能少于 6 位")
	}
	user, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || user == nil {
		return errors.New("用户不存在")
	}
	if !auth.VerifyPassword(oldPassword, user.Salt, user.Password) {
		return errors.New("原密码校验不正确")
	}
	return b.server.store.UpdateUserPassword(aigcUserID, newPassword)
}

// WriteSSOCookie 统一写入根域共享会话 Cookie。
func (b *YuntuBridge) WriteSSOCookie(w http.ResponseWriter, r *http.Request, token string) {
	SetSSOCookie(w, r, token)
}

// ClearSSOCookie 统一清理根域共享会话 Cookie。
func (b *YuntuBridge) ClearSSOCookie(w http.ResponseWriter, r *http.Request) {
	ClearSSOCookie(w, r)
}

// ListSharedChannels 将 AIGC 后台统一管理的 AI 站点与模型目录暴露给云图调度器。
func (b *YuntuBridge) ListSharedChannels(_ context.Context) ([]yuntuembed.SharedChannelSpec, []yuntuembed.SharedModelCatalogSpec, error) {
	sites, err := b.server.store.ListAiProviderSites(true)
	if err != nil {
		return nil, nil, err
	}
	models, _ := b.server.store.ListAiModels()

	outSites := make([]yuntuembed.SharedChannelSpec, 0, len(sites))
	for _, s := range sites {
		// 项目专享隔离令牌严禁同步到公共创作画布渠道池，防止跨部门盗刷
		if strings.EqualFold(strings.TrimSpace(s.ScopeType), "project") {
			continue
		}
		outSites = append(outSites, yuntuembed.SharedChannelSpec{
			ID:              s.ID,
			Name:            s.Name,
			BaseURL:         s.BaseURL,
			APIKey:          s.APIKey,
			ProtocolMode:    s.ProtocolMode,
			Region:          s.Region,
			SupportedModels: append([]string(nil), s.SupportedModels...),
			ModelMapping:    s.ModelMapping,
			AllowAnyModel:   s.AllowAnyModel,
			Priority:        s.Priority,
			Enabled:         s.Enabled,
			LastCheckStatus: s.LastCheckStatus,
		})
	}
	outModels := make([]yuntuembed.SharedModelCatalogSpec, 0, len(models))
	for _, m := range models {
		outModels = append(outModels, yuntuembed.SharedModelCatalogSpec{
			ModelID:          m.ModelID,
			DisplayName:      m.DisplayName,
			Modality:         m.Modality,
			Vendor:           m.Vendor,
			Enabled:          m.Enabled,
			PEEnabled:        m.PEEnabled,
			PreferredSiteIDs: append([]int64(nil), m.PreferredSiteIDs...),
		})
	}
	return outSites, outModels, nil
}

// RecordPlatformUsage 将云图算力调用结算流水记录入 AIGC 业务操作日志以供追溯。
func (b *YuntuBridge) RecordPlatformUsage(_ context.Context, entry yuntuembed.UsageAuditEntry) {
	if b == nil || b.server == nil || !entry.Success || entry.PointsMicros <= 0 {
		return
	}
	u, err := b.server.store.GetUserByID(entry.AIGCUserID)
	if err != nil || u == nil || u.Role == "c_user" {
		return
	}
	bizLine := "ai_yuntu"
	if len(u.AllowedProjects) > 0 {
		bizLine = u.AllowedProjects[0]
	}
	b.server.store.RecordBizLog(
		bizLine, u.OrgID, u.OrgName, u.ID, u.Nickname,
		"yuntu_ai_consume", entry.ModelID,
		fmt.Sprintf("模态=%s · 消耗=%.4f积分 · 渠道=%s", entry.Modality, float64(entry.PointsMicros)/1_000_000.0, entry.ChannelName),
	)
}

// CollectEcommerceProduct 通过万邦 5 网关轮询节点池（api-gw / api-1~api-4.onebound.cn）执行京东商品采集与容灾切换。
func (b *YuntuBridge) CollectEcommerceProduct(
	ctx context.Context,
	_ *http.Request,
	skuOrURL string,
	wanbangKey string,
	wanbangSecret string,
	forceRefresh bool,
) (*model.JdSkuPoolItem, int, error) {
	if b == nil {
		return nil, http.StatusServiceUnavailable, errors.New("商品采集服务未就绪")
	}
	return b.getWanbangPool().CollectJdProduct(ctx, skuOrURL, wanbangKey, wanbangSecret, forceRefresh)
}
