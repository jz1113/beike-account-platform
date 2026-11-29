package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// YuntuBridge 实现贝壳云图与 AIGC 管理平台的双向桥接（身份认证、配额账本同步、渠道共享与作品投递）。
type YuntuBridge struct {
	server         *Server
	runtime        *yuntuembed.Runtime
	quotaMu        sync.Mutex
	quotaSnapshots map[int64]quotaSnapshot
	// deliveryLocks 按 (user, idempotencyKey) 哈希分片串行化同键投递，避免并发重试在首次回执落库前重复建档
	deliveryLocks [64]sync.Mutex
}

// lockDelivery 对同一用户的同一幂等键加互斥锁，返回解锁函数；无幂等键时不加锁。
func (b *YuntuBridge) lockDelivery(userID int64, key string) func() {
	if strings.TrimSpace(key) == "" {
		return func() {}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strconv.FormatInt(userID, 10) + ":" + key))
	mu := &b.deliveryLocks[h.Sum32()%uint32(len(b.deliveryLocks))]
	mu.Lock()
	return mu.Unlock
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
		return "/manage/dashboard/workplace"
	}
	if u.Role == "admin" {
		return "/manage/dashboard/workplace"
	}
	if u.IsExternalSupplier() {
		if len(u.AllowedProjects) == 1 {
			switch u.AllowedProjects[0] {
			case "quark_account":
				return "/manage/ali/quark/accounts"
			case "meituan_novel":
				return "/manage/meituan/novel/books"
			case "jd_graphic":
				return "/manage/jd/graphic"
			case "jd_video":
				return "/manage/jd/video"
			}
		}
		if u.BizLine == "quark_supplier" || u.BizLine == "quark_account" {
			return "/manage/ali/quark/accounts"
		}
		if u.BizLine == "meituan_novel" {
			return "/manage/meituan/novel/books"
		}
		if u.BizLine == "jd_graphic" {
			return "/manage/jd/graphic"
		}
		if u.BizLine == "jd_video" {
			return "/manage/jd/video"
		}
	}
	return "/manage/dashboard/workplace"
}

func resolveEnterpriseAvatar(raw string) string {
	v := strings.TrimSpace(raw)
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") ||
		strings.HasPrefix(v, "data:image/") || strings.HasPrefix(v, "/") {
		return v
	}
	return ""
}

func (b *YuntuBridge) toEnterpriseIdentity(u *model.User) *yuntuembed.EnterpriseIdentity {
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
		CanUseCustomApiKey: u.Role != "c_user" || b == nil || b.runtime == nil || !b.runtime.RequiresMembershipForBYOK(context.Background()),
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
	return b.runtime.SyncUserQuota(ctx, b.toEnterpriseIdentity(current))
}

// GetUserQuotaSummary 实现 server.YuntuSyncHook。
func (b *YuntuBridge) GetUserQuotaSummary(ctx context.Context, userID int64) (int64, int64, bool) {
	if b == nil || b.runtime == nil {
		return 0, 0, false
	}
	return b.runtime.GetUserQuotaSummary(ctx, userID)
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
	return b.runtime.ConsumeQuota(ctx, b.toEnterpriseIdentity(u), amountMicros, opID, modelID, note)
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
	ent := b.toEnterpriseIdentity(u)
	if b.runtime != nil {
		b.quotaMu.Lock()
		defer b.quotaMu.Unlock()
		now := time.Now()
		snapshot := quotaSnapshot{u.TokenVersion, u.Status, u.YuntuEnabled, ent.YuntuEnabled, u.AiQuotaMicros, u.Role, time.Time{}}
		old := b.quotaSnapshots[u.ID]
		expires := old.expires
		old.expires = time.Time{}
		if snapshot != old || !now.Before(expires) {
			// 进入同步锁后重新读取，避免并发配额变更被先前读取的身份覆盖。
			current, err := b.server.store.GetUserByID(u.ID)
			if err != nil || current == nil || current.TokenVersion != u.TokenVersion || current.Status != 1 {
				return nil, errors.New("账号状态已变更")
			}
			ent = b.toEnterpriseIdentity(current)
			if err := b.runtime.SyncUserQuota(ctx, ent); err != nil {
				return nil, err
			}
			if b.quotaSnapshots == nil {
				b.quotaSnapshots = make(map[int64]quotaSnapshot)
			}
			if len(b.quotaSnapshots) >= 16384 {
				clear(b.quotaSnapshots)
			}
			b.quotaSnapshots[u.ID] = quotaSnapshot{current.TokenVersion, current.Status, current.YuntuEnabled, ent.YuntuEnabled, current.AiQuotaMicros, current.Role, now.Add(30 * time.Second)}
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
	ent := b.toEnterpriseIdentity(u)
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
	var user *model.User
	u, err := b.server.store.GetUserByUsername(uname)
	if (err != nil || u == nil) && uname != "" {
		u, err = b.server.store.GetUserByPhone(uname)
	}
	if (err != nil || u == nil) && strings.Contains(uname, "@") {
		u, err = b.server.store.GetUserByEmail(uname)
	}
	if err == nil && u != nil && auth.VerifyPassword(password, u.Salt, u.Password) {
		user = u
	}
	if user == nil || user.Status != 1 {
		if b.server.limiter.recordFailure(uname, clientIP) && b.server.store != nil {
			b.server.store.RecordBizLog("platform_api", 1, "安全防护中心", 0, uname, "security", "统一门户登录暴力破解触发临时锁定", "IP="+clientIP)
		}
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
	ent := b.toEnterpriseIdentity(user)
	if b.runtime != nil {
		_ = b.SyncUserQuota(ctx, user)
	}
	return ent, token, nil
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
	ent := b.toEnterpriseIdentity(updated)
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
		})
	}
	outModels := make([]yuntuembed.SharedModelCatalogSpec, 0, len(models))
	for _, m := range models {
		outModels = append(outModels, yuntuembed.SharedModelCatalogSpec{
			ModelID:     m.ModelID,
			DisplayName: m.DisplayName,
			Modality:    m.Modality,
			Vendor:      m.Vendor,
			Enabled:     m.Enabled,
			PEEnabled:   m.PEEnabled,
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

// ListDeliveryTargets 根据登录员工或供应商白名单权限返回可投递的内容管理项目与小说书目候选。
func (b *YuntuBridge) ListDeliveryTargets(_ context.Context, aigcUserID int64, bookKeyword string) (yuntuembed.DeliveryTargetsView, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return yuntuembed.DeliveryTargetsView{}, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	isAdmin := u.Role == "admin"
	targets := make([]yuntuembed.DeliveryTargetOption, 0, 4)
	if isAdmin || u.HasProject("jd_graphic") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "jd_graphic",
			Label:       "京东 · 京东图文",
			Description: "直投京东图文种草稿件列表（自动经过违禁词与查重校验）",
			MediaKind:   "image",
		})
	}
	if isAdmin || u.HasProject("jd_video") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "jd_video",
			Label:       "京东 · 京东视频",
			Description: "直投京东短视频素材与封面待审稿件队列",
			MediaKind:   "video",
		})
	}
	var novelBooks []yuntuembed.DeliveryNovelBookOption
	if isAdmin || u.HasProject("meituan_novel") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "meituan_novel",
			Label:       "美团 · 小说封面图",
			Description: "直接更新美团小说书籍的封面配图（支持按书名检索）",
			MediaKind:   "image",
		})
		scopeOrgID := int64(0)
		if u.IsExternalSupplier() {
			scopeOrgID = u.OrgID
		}
		if books, bErr := b.server.store.ListBooksScoped(false, scopeOrgID); bErr == nil {
			kw := strings.ToLower(strings.TrimSpace(bookKeyword))
			novelBooks = make([]yuntuembed.DeliveryNovelBookOption, 0, 30)
			for _, bk := range books {
				if kw != "" && !strings.Contains(strings.ToLower(bk.BookName), kw) &&
					!strings.Contains(strings.ToLower(bk.BookID), kw) &&
					!strings.Contains(strings.ToLower(bk.AuthorName), kw) {
					continue
				}
				novelBooks = append(novelBooks, yuntuembed.DeliveryNovelBookOption{
					BookID:        bk.BookID,
					BookName:      bk.BookName,
					AuthorName:    bk.AuthorName,
					CoverImageURL: bk.CoverImageURL,
				})
				if len(novelBooks) >= 30 {
					break
				}
			}
		}
	}
	if isAdmin || (!u.IsExternalSupplier() && u.Role == "biz_lead") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "datacenter_material",
			Label:       "资料中心 · 资产素材库",
			Description: "沉淀为内部项目参考素材或标杆视觉资料库资产",
			MediaKind:   "mixed",
		})
	}
	return yuntuembed.DeliveryTargetsView{
		Targets:    targets,
		NovelBooks: novelBooks,
	}, nil
}

// ListWorkspaceWorkOrders 返回创作空间可领取的企业工单（实现 yuntuembed.EnterpriseWorkOrderBridge）。
// 仅限内部员工/外部供应商账号；供应商只能看到本机构或指派给自己的未完结工单。
func (b *YuntuBridge) ListWorkspaceWorkOrders(_ context.Context, aigcUserID int64, targetProject string) ([]yuntuembed.WorkspaceWorkOrderItem, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return nil, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	orders, err := b.server.store.ListWorkspaceWorkOrders(u, strings.TrimSpace(targetProject))
	if err != nil {
		return nil, fmt.Errorf("查询创作空间工单失败: %w", err)
	}
	items := make([]yuntuembed.WorkspaceWorkOrderItem, 0, len(orders))
	for _, o := range orders {
		items = append(items, yuntuembed.WorkspaceWorkOrderItem{
			ID:            o.ID,
			TargetProject: o.BizLine,
			Title:         o.Title,
			BookID:        o.BookID,
			BookTitle:     o.BookTitle,
			SkuID:         o.SkuID,
			ProductName:   o.ProductName,
			ProductURL:    o.ProductURL,
			Category:      o.Category,
			DurationSec:   o.DurationSec,
			AspectRatio:   o.AspectRatio,
			Status:        o.Status,
		})
	}
	return items, nil
}

// userCanAccessWorkOrder 判断账号是否有权领取并回填指定工单（超管/内部按项目授权，供应商按机构或指派人）。
func userCanAccessWorkOrder(u *model.User, wo *model.BizWorkOrder) bool {
	if u == nil || wo == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if !u.HasProject(wo.BizLine) {
		return false
	}
	if u.IsExternalSupplier() {
		return wo.OrgID == u.OrgID || wo.AssigneeUserID == u.ID
	}
	return true
}

// fillDeliveryInputFromWorkOrder 以工单要求补全投递请求中缺失的业务字段（请求显式填写的值优先）。
func fillDeliveryInputFromWorkOrder(in yuntuembed.ProjectDeliveryInput, wo *model.BizWorkOrder) yuntuembed.ProjectDeliveryInput {
	if strings.TrimSpace(in.Title) == "" {
		in.Title = wo.Title
	}
	if strings.TrimSpace(in.SkuID) == "" {
		in.SkuID = wo.SkuID
	}
	if strings.TrimSpace(in.ProductName) == "" {
		in.ProductName = wo.ProductName
	}
	if strings.TrimSpace(in.ProductURL) == "" {
		in.ProductURL = wo.ProductURL
	}
	if strings.TrimSpace(in.Category) == "" {
		in.Category = wo.Category
	}
	if strings.TrimSpace(in.BookID) == "" {
		in.BookID = wo.BookID
	}
	if in.DurationSec <= 0 {
		in.DurationSec = wo.DurationSec
	}
	if strings.TrimSpace(in.AspectRatio) == "" {
		in.AspectRatio = wo.AspectRatio
	}
	return in
}

// DeliverToProject 直接将云图创作完成的字节内容写入 AIGC 宿主目录并创建/更新对应业务记录。
// 支持幂等键（防网络重试重复建档）与工单回填（成功后工单置为 delivered）。
func (b *YuntuBridge) DeliverToProject(_ context.Context, aigcUserID int64, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	if len(input.MediaItems) == 0 {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("没有可投递的媒体内容")
	}
	target := strings.TrimSpace(input.TargetProject)
	switch target {
	case "jd_graphic", "jd_video", "meituan_novel", "datacenter_material":
	default:
		return yuntuembed.ProjectDeliveryResult{}, errors.New("不支持的投递目标项目")
	}

	// 幂等：同一用户同一幂等键串行处理，命中已成功回执则直接返回，不重复建档
	idemKey := strings.TrimSpace(input.IdempotencyKey)
	defer b.lockDelivery(u.ID, idemKey)()
	if idemKey != "" {
		if rec, fErr := b.server.store.FindDeliveryIdempotency(u.ID, idemKey); fErr == nil && rec != nil && rec.TargetProject == target {
			var cached yuntuembed.ProjectDeliveryResult
			if json.Unmarshal([]byte(rec.ResultJSON), &cached) == nil && cached.RecordID != "" {
				return cached, nil
			}
		}
	}

	// 工单校验：必须存在、未完结、业务线匹配且账号有权领取
	var workOrder *model.BizWorkOrder
	if rawWO := strings.TrimSpace(input.WorkOrderID); rawWO != "" {
		woID, pErr := strconv.ParseInt(rawWO, 10, 64)
		if pErr != nil || woID <= 0 {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("无效的工单编号")
		}
		wo, gErr := b.server.store.GetBizWorkOrder(woID)
		if gErr != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("查询工单失败: %w", gErr)
		}
		if wo == nil {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("工单不存在")
		}
		if wo.Status != model.WorkOrderStatusOpen {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("该工单已完结，请勿重复投递")
		}
		if wo.BizLine != target {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("工单所属业务线与投递目标不一致")
		}
		if !userCanAccessWorkOrder(u, wo) {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("无权使用该工单投递")
		}
		input = fillDeliveryInputFromWorkOrder(input, wo)
		workOrder = wo
	}

	var result yuntuembed.ProjectDeliveryResult
	switch target {
	case "jd_graphic", "jd_video":
		result, err = b.deliverToJD(u, target, input)
	case "meituan_novel":
		result, err = b.deliverToMeituanNovel(u, input)
	default:
		result, err = b.deliverToDatacenter(u, input)
	}
	if err != nil {
		return yuntuembed.ProjectDeliveryResult{}, err
	}

	if workOrder != nil {
		markOrg := int64(0)
		if u.IsExternalSupplier() && workOrder.OrgID == u.OrgID {
			markOrg = u.OrgID
		}
		if mErr := b.server.store.MarkWorkOrderDelivered(workOrder.ID, markOrg, result.RecordID); mErr != nil {
			b.server.store.RecordBizLog(target, u.OrgID, u.OrgName, u.ID, u.Nickname, "工单回填失败", workOrder.Title, fmt.Sprintf("workOrderId=%d recordId=%s err=%v", workOrder.ID, result.RecordID, mErr))
		} else {
			b.server.store.RecordBizLog(target, workOrder.OrgID, workOrder.OrgName, u.ID, u.Nickname, "工单投递完成", workOrder.Title, fmt.Sprintf("workOrderId=%d recordId=%s", workOrder.ID, result.RecordID))
		}
	}
	if idemKey != "" {
		if raw, mErr := json.Marshal(result); mErr == nil {
			_ = b.server.store.SaveDeliveryIdempotency(u.ID, idemKey, target, string(raw))
		}
	}
	return result, nil
}

// probeVideoDurationSec 使用系统 ffprobe 探测视频真实秒数；未安装 ffprobe 或探测失败时返回 0（由上层保持原逻辑）。
func probeVideoDurationSec(path string) int {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || sec <= 0 {
		return 0
	}
	return int(sec + 0.5)
}

func resolveDeliveryExt(item yuntuembed.ProjectDeliveryMediaItem, fallbackExt string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(item.Filename)))
	if ext != "" {
		return ext
	}
	if exts, _ := mime.ExtensionsByType(item.MimeType); len(exts) > 0 {
		return strings.ToLower(exts[0])
	}
	return fallbackExt
}

func (b *YuntuBridge) deliverToJD(u *model.User, target string, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && !u.HasProject(target) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至该京东业务板块")
	}
	bizType := "graphic"
	targetLabel := "京东 · 京东图文"
	managePath := "/manage/jd/graphic"
	if target == "jd_video" {
		bizType = "video"
		targetLabel = "京东 · 京东视频"
		managePath = "/manage/jd/video"
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = strings.TrimSpace(input.ProductName)
	}
	if title == "" {
		title = fmt.Sprintf("云图创作-%s", time.Now().Format("0102-1504"))
	}

	skuID := strings.TrimSpace(input.SkuID)
	if skuID == "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("请填写商品 SKU 后再投递至京东项目")
	}

	for _, it := range input.MediaItems {
		fallback := ".png"
		if strings.HasPrefix(it.MimeType, "video/") {
			fallback = ".mp4"
		}
		ext := resolveDeliveryExt(it, fallback)
		if !isAllowedJdExt(bizType, ext) {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("投递至%s的文件扩展名不支持: %s", targetLabel, ext)
		}
	}

	// 第一步：先把全部媒体落盘到唯一暂存目录；任一文件写入失败则整体清理，绝不产生「有稿件记录却缺文件」的半成品
	jdRoot := filepath.Join(b.server.store.DataDir(), "jd")
	if err := os.MkdirAll(jdRoot, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建京东素材目录失败: %w", err)
	}
	stagingDir := filepath.Join(jdRoot, fmt.Sprintf("pending_%d_%d", u.ID, time.Now().UnixNano()))
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建京东素材暂存目录失败: %w", err)
	}
	stagingActive := true
	defer func() {
		if stagingActive {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	type stagedJdFile struct {
		storedName string
		origName   string
		mimeType   string
		size       int64
		isVideo    bool
	}
	staged := make([]stagedJdFile, 0, len(input.MediaItems))
	nowMs := time.Now().UnixMilli()
	for idx, it := range input.MediaItems {
		fallback := ".png"
		if strings.HasPrefix(it.MimeType, "video/") {
			fallback = ".mp4"
		}
		ext := resolveDeliveryExt(it, fallback)
		storedName := fmt.Sprintf("yuntu_%d_%d%s", nowMs, idx+1, ext)
		if err := os.WriteFile(filepath.Join(stagingDir, storedName), it.Data, 0o644); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存投递媒体失败: %w", err)
		}
		origName := filepath.Base(strings.TrimSpace(it.Filename))
		if origName == "" || origName == "." || origName == "/" {
			origName = storedName
		}
		mimeType := it.MimeType
		if mimeType == "" {
			mimeType = mime.TypeByExtension(ext)
		}
		staged = append(staged, stagedJdFile{
			storedName: storedName,
			origName:   origName,
			mimeType:   mimeType,
			size:       int64(len(it.Data)),
			isVideo:    !isAllowedJdExt("graphic", ext),
		})
	}

	// 第二步：京东视频未传时长时，用 ffprobe 探测首个视频文件的真实秒数（无 ffprobe 或探测失败则保持原逻辑）
	durationSec := input.DurationSec
	if target == "jd_video" && durationSec <= 0 {
		for _, sf := range staged {
			if !sf.isVideo {
				continue
			}
			if sec := probeVideoDurationSec(filepath.Join(stagingDir, sf.storedName)); sec > 0 {
				durationSec = sec
				break
			}
		}
	}

	item := model.JdContentItem{
		BizType:      bizType,
		SkuID:        skuID,
		ProductName:  strings.TrimSpace(input.ProductName),
		ProductURL:   strings.TrimSpace(input.ProductURL),
		Category:     strings.TrimSpace(input.Category),
		Channel:      strings.TrimSpace(input.Channel),
		Title:        title,
		BodyText:     input.BodyText,
		DurationSec:  durationSec,
		AspectRatio:  strings.TrimSpace(input.AspectRatio),
		UploaderID:   u.ID,
		UploaderName: u.Nickname,
		OrgID:        u.OrgID,
		OrgName:      u.OrgName,
		AuditStatus:  "pending",
	}
	if msg := b.server.validateJdRules(target, item, len(input.MediaItems), true, true); msg != "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New(msg)
	}

	// 第三步：文件已全部就绪，才写入稿件记录，再把暂存目录原子改名为正式 ID 目录；失败则连同稿件记录一并回滚
	savedID, err := b.server.store.SaveJdContent(item)
	if err != nil {
		return yuntuembed.ProjectDeliveryResult{}, err
	}
	finalDir := filepath.Join(jdRoot, strconv.FormatInt(savedID, 10))
	rollbackRecord := func() {
		_ = b.server.store.DeleteJdContent(savedID, bizType)
		_ = os.RemoveAll(finalDir)
	}
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(stagingDir, finalDir); err != nil {
		rollbackRecord()
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("落地京东素材目录失败: %w", err)
	}
	stagingActive = false

	files := make([]model.JdMediaFile, 0, len(staged))
	savedURLs := make([]string, 0, len(staged))
	coverURL := ""
	for _, sf := range staged {
		fileURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, sf.storedName)
		if coverURL == "" && !sf.isVideo {
			coverURL = fileURL
		}
		files = append(files, model.JdMediaFile{
			Name:       sf.origName,
			StoredName: sf.storedName,
			MimeType:   sf.mimeType,
			Size:       sf.size,
			URL:        fileURL,
		})
		savedURLs = append(savedURLs, fileURL)
	}
	if err := b.server.store.UpdateJdMediaFiles(savedID, coverURL, files); err != nil {
		rollbackRecord()
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("更新京东稿件媒体索引失败: %w", err)
	}

	b.server.store.RecordBizLog(target, u.OrgID, u.OrgName, u.ID, u.Nickname, "云图直投", title, fmt.Sprintf("SKU=%s, 附件=%d, 时长=%ds", item.SkuID, len(files), durationSec))
	return yuntuembed.ProjectDeliveryResult{
		TargetProject: target,
		TargetLabel:   targetLabel,
		RecordID:      strconv.FormatInt(savedID, 10),
		Message:       fmt.Sprintf("已成功投递至%s待审稿件队列（共 %d 个文件）", targetLabel, len(files)),
		ManagePath:    managePath,
		SavedURLs:     savedURLs,
	}, nil
}

func (b *YuntuBridge) deliverToMeituanNovel(u *model.User, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && !u.HasProject("meituan_novel") {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至美团小说业务")
	}
	bookID := strings.TrimSpace(input.BookID)
	if bookID == "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("请选择要更新封面的美团小说书籍")
	}
	bk, err := b.server.store.GetBook(bookID)
	if err != nil || bk == nil {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("未找到指定的美团小说书籍")
	}
	if u.IsExternalSupplier() && bk.OrgID != u.OrgID {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权更新其他供应商名下书籍的封面")
	}
	first := input.MediaItems[0]
	ext := resolveDeliveryExt(first, ".png")
	if !isAllowedJdExt("graphic", ext) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("美团小说封面仅支持 JPG/PNG/WEBP/GIF 图片")
	}
	coverDir := filepath.Join(b.server.store.DataDir(), "covers")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建封面存储目录失败: %w", err)
	}
	sum := sha256.Sum256(first.Data)
	storedName := fmt.Sprintf("cover_%s_%d_%s%s", bookID, time.Now().UnixMilli(), hex.EncodeToString(sum[:4]), ext)
	coverPath := filepath.Join(coverDir, storedName)
	// 先写磁盘封面文件，成功后才更新数据库；数据库更新失败时清理刚写入的新封面，避免孤儿文件
	if err := os.WriteFile(coverPath, first.Data, 0o644); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("写入小说封面文件失败: %w", err)
	}
	coverURL := "/api/covers/" + storedName
	oldCover := bk.CoverImageURL
	// 已上架/已审核通过的书籍被覆盖封面后，无论操作者角色，都必须退回待复审；供应商与上传运营即使书籍未上架也沿用原有降级规则
	wasPublished := bk.PublishedToMeituan || bk.AuditStatus == "approved"
	needReview := wasPublished || u.IsExternalSupplier() || u.Role == "biz_uploader"
	bk.CoverImageURL = coverURL
	if needReview {
		bk.PublishedToMeituan = false
		bk.AuditStatus = "pending"
	}
	if err := b.server.store.SaveBook(*bk); err != nil {
		_ = os.Remove(coverPath)
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("更新书籍封面记录失败: %w", err)
	}
	if needReview {
		// SaveBook 已一并写入待审状态，此处再次显式降级以兜底并保证与历史行为一致
		_ = b.server.store.DemoteBookToPending(bk.BookID)
	}
	oldShown := oldCover
	if strings.TrimSpace(oldShown) == "" {
		oldShown = "（无）"
	}
	b.server.store.RecordBizLog("meituan_novel", bk.OrgID, bk.OrgName, u.ID, u.Nickname, "云图直投封面", bk.BookName,
		fmt.Sprintf("bookId=%s, 封面 %s -> %s, 已退回待复审=%t", bk.BookID, oldShown, coverURL, needReview))
	return yuntuembed.ProjectDeliveryResult{
		TargetProject: "meituan_novel",
		TargetLabel:   "美团 · 小说封面图",
		RecordID:      bk.BookID,
		Message:       fmt.Sprintf("已将作品设为《%s》的封面图", bk.BookName),
		ManagePath:    "/manage/meituan/novel/books",
		SavedURLs:     []string{coverURL},
	}, nil
}

func (b *YuntuBridge) deliverToDatacenter(u *model.User, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && (u.IsExternalSupplier() || u.Role != "biz_lead") {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("仅平台超管或内部业务主管可将创作资产沉淀至资料中心")
	}
	if u.Role != "admin" && (strings.TrimSpace(input.Channel) == "" || !u.HasProject(strings.TrimSpace(input.Channel))) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至该项目")
	}
	first := input.MediaItems[0]
	ext := resolveDeliveryExt(first, ".png")
	matDir := filepath.Join(b.server.store.DataDir(), "materials")
	if err := os.MkdirAll(matDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建资料库目录失败: %w", err)
	}
	sum := sha256.Sum256(first.Data)
	shaHex := hex.EncodeToString(sum[:])
	storedName := fmt.Sprintf("yuntu-%d-%s%s", time.Now().UnixMilli(), shaHex[:12], ext)
	storedPath := filepath.Join(matDir, storedName)
	if err := os.WriteFile(storedPath, first.Data, 0o644); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存资料库文件失败: %w", err)
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = fmt.Sprintf("云图视觉资产-%s", time.Now().Format("0102-1504"))
	}
	projKeys := make([]string, 0, len(u.AllowedProjects))
	if ch := strings.TrimSpace(input.Channel); ch != "" {
		projKeys = append(projKeys, ch)
	} else {
		projKeys = append(projKeys, u.AllowedProjects...)
	}
	scopeType := "project"
	if u.Role == "admin" && len(projKeys) == 0 {
		scopeType = "global"
	}
	scopeType, normKeys, bizScope := store.NormalizeAiCenterScope(scopeType, projKeys, "")
	origName := filepath.Base(strings.TrimSpace(first.Filename))
	if origName == "" || origName == "." || origName == "/" {
		origName = storedName
	}
	mat := model.CenterMaterial{
		Title:       title,
		ScopeType:   scopeType,
		ProjectKeys: normKeys,
		BizScope:    bizScope,
		Category:    firstNonEmptyStr(strings.TrimSpace(input.Category), "视觉参考素材"),
		Tags:        strings.TrimSpace(input.Tags),
		Summary:     firstNonEmptyStr(strings.TrimSpace(input.BodyText), fmt.Sprintf("由 %s 通过创作空间投递", u.Nickname)),
		Content:     strings.TrimSpace(input.BodyText),
		FileName:    origName,
		FilePath:    storedPath,
		FileSize:    int64(len(first.Data)),
		FileSha256:  shaHex[:16],
		MimeType:    firstNonEmptyStr(first.MimeType, mime.TypeByExtension(ext)),
		UpdatedBy:   u.Nickname,
	}
	savedID, err := b.server.store.SaveCenterMaterial(mat)
	if err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存资料中心记录失败: %w", err)
	}
	b.server.store.RecordBizLog(bizScope, u.OrgID, u.OrgName, u.ID, u.Nickname, "云图投递资料中心", title, fmt.Sprintf("素材编号=%d", savedID))
	return yuntuembed.ProjectDeliveryResult{
		TargetProject: "datacenter_material",
		TargetLabel:   "资料中心 · 资产素材库",
		RecordID:      strconv.FormatInt(savedID, 10),
		Message:       fmt.Sprintf("已将作品「%s」存入资料中心资产素材库", title),
		ManagePath:    "/manage/datacenter/materials",
	}, nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// HostSwitchHandler 同源路径感知与双子域兼容统一入口分发器（`/` 为门户与云图创作台，`/manage/*` 为贝壳AGI管理中心）。
func HostSwitchHandler(aigcHandler, yuntuHandler http.Handler) http.Handler {
	explicitHost := strings.ToLower(strings.TrimSpace(os.Getenv("YUNTU_HOST")))
	return hostGateway(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if yuntuHandler == nil {
			aigcHandler.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if r.Method == http.MethodGet && (p == "/user/login" || p == "/manage/user/login") {
			http.Redirect(w, r, "/?auth=login", http.StatusFound)
			return
		}
		if r.Method == http.MethodGet {
			if target, ok := resolveLegacyAdminRedirectPath(p); ok {
				if r.URL.RawQuery != "" {
					target += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}
		if r.Method == http.MethodGet && isLegacyManagePagePath(p) {
			target := "/manage" + p
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if isManageGatewayPath(p) {
			aigcHandler.ServeHTTP(w, r)
			return
		}
		if isYuntuSurfaceRequest(r, explicitHost) || !isLegacyRootStaticRequest(r) {
			yuntuHandler.ServeHTTP(w, r)
			return
		}
		aigcHandler.ServeHTTP(w, r)
	}))
}

func resolveLegacyAdminRedirectPath(p string) (string, bool) {
	if p != "/admin" && !strings.HasPrefix(p, "/admin/") {
		return "", false
	}
	switch {
	case p == "/admin" || p == "/admin/" || p == "/admin/overview" || strings.HasPrefix(p, "/admin/overview/") || p == "/admin/channels" || strings.HasPrefix(p, "/admin/channels/"):
		return "/manage/tech/ai/channels", true
	case p == "/admin/plaza" || strings.HasPrefix(p, "/admin/plaza/"):
		return "/manage/tech/ai/models", true
	case p == "/admin/keys" || strings.HasPrefix(p, "/admin/keys/"):
		return "/manage/tech/ai/keys", true
	case p == "/admin/logs" || strings.HasPrefix(p, "/admin/logs/"):
		return "/manage/admin/logs", true
	case p == "/admin/settings" || strings.HasPrefix(p, "/admin/settings/"):
		return "/manage/admin/settings", true
	default:
		return "/manage" + p, true
	}
}

func isLegacyManagePagePath(p string) bool {
	prefixes := []string{
		"/dashboard",
		"/ali",
		"/meituan",
		"/jd",
		"/suppliers",
		"/rules",
		"/datacenter",
		"/tech",
		"/novel",
		"/quark-account",
		"/meituan-novel",
		"/jd-graphic",
		"/jd-video",
		"/ai-center",
		"/account",
	}
	for _, prefix := range prefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

func isManageGatewayPath(p string) bool {
	if p == "/manage" || strings.HasPrefix(p, "/manage/") {
		return true
	}
	exactPaths := []string{
		"/logo.png",
		"/healthz",
		"/api/ready",
		"/api/currentUser",
		"/api/accountSettingCurrentUser",
		"/api/notices",
		"/api/auth/profile",
		"/api/auth/password",
		"/api/auth/sso-status",
		"/api/auth/sso-ticket",
		"/api/config",
		"/api/debug/sign",
		"/api/logs",
		"/api/admin/suppliers-overview",
		"/api/admin/system-status",
		"/api/admin/operation-logs",
		"/api/admin/quota-approvals",
	}
	for _, exact := range exactPaths {
		if p == exact {
			return true
		}
	}
	prefixes := []string{
		"/brands/",
		"/model-logos/",
		"/platforms/",
		"/sign/",
		"/book/",
		"/volume/",
		"/chapter/",
		"/api/login/",
		"/api/dashboard/",
		"/api/books",
		"/api/covers/",
		"/api/quark/",
		"/api/jd/",
		"/api/biz/",
		"/api/governance/",
		"/api/admin/quota-approvals/",
		"/api/datacenter/",
		"/api/tech/",
		"/api/open/",
		"/api/users",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func isLegacyRootStaticRequest(_ *http.Request) bool {
	return false
}

func isYuntuSurfaceRequest(r *http.Request, explicitHost string) bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Beike-Surface")), "yuntu") {
		return true
	}
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" {
		return false
	}
	if explicitHost != "" && host == explicitHost {
		return true
	}
	return strings.HasPrefix(host, "yuntu.")
}

// handleServeCoverFile 安全返回云图投递或上传的美团小说封面文件
func (s *Server) handleServeCoverFile(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.TrimSpace(r.PathValue("name")))
	if name == "" || name == "." || name == ".." {
		http.NotFound(w, r)
		return
	}
	u := getCurrentUser(r)
	if u == nil || (u.Role != "admin" && !u.HasProject("meituan_novel")) {
		http.NotFound(w, r)
		return
	}
	orgID := int64(0)
	if u.IsExternalSupplier() {
		orgID = u.OrgID
		if orgID <= 1 {
			http.NotFound(w, r)
			return
		}
	}
	if !s.store.CanReadBookCover("/api/covers/"+name, orgID) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	fullPath := filepath.Join(s.store.DataDir(), "covers", name)
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, fullPath)
}

func firstNonEmptySkillText(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mapPlatformSkillGenres(caps []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(g string) {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	for _, c := range caps {
		switch strings.TrimSpace(c) {
		case "image":
			add("图片")
		case "video":
			add("视频")
		case "multimodal", "skill_agent", "ai_databank":
			add("文本")
		}
	}
	if len(out) == 0 {
		out = append(out, "文本")
	}
	return out
}

func readPlatformSkillAttachments(sk model.CenterSkill) []map[string]any {
	if strings.TrimSpace(sk.StorageDir) == "" || len(sk.Files) == 0 {
		return nil
	}
	out := []map[string]any{}
	total := 0
	for _, entry := range sk.Files {
		rel := filepath.ToSlash(filepath.Clean(entry.Path))
		if rel == "" || strings.EqualFold(rel, "SKILL.md") || strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") {
			continue
		}
		target := filepath.Join(sk.StorageDir, filepath.FromSlash(rel))
		if !strings.HasPrefix(target, sk.StorageDir) {
			continue
		}
		raw, err := os.ReadFile(target)
		if err != nil || len(raw) == 0 || len(raw) > 64*1024 || !utf8.Valid(raw) {
			continue
		}
		text := string(raw)
		if total+len(text) > 256*1024 {
			break
		}
		total += len(text)
		out = append(out, map[string]any{"path": rel, "content": text})
		if len(out) >= 12 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ListEnterpriseSkills 将管理系统 Skill总控 的启用状态、全局/项目自建技能同步下发到创作工具与 C 端工作台。
func (b *YuntuBridge) ListEnterpriseSkills(_ context.Context, r *http.Request) ([]map[string]any, []string, bool, error) {
	if b == nil || b.server == nil {
		return nil, nil, false, nil
	}
	disabledIDs, err := b.server.store.GetDisabledBuiltinSkillIDs()
	if err != nil {
		disabledIDs = []string{}
	}

	var currentUser *model.User
	if r != nil {
		_, u, errCode, _ := b.server.verifyAnyRequestUser(r)
		if errCode == 0 && u != nil && u.Status == 1 {
			currentUser = u
		}
	}
	canManage := currentUser != nil && (currentUser.Role == "admin" || (!currentUser.IsExternalSupplier() && currentUser.Role == "biz_lead"))

	skills, err := b.server.store.ListCenterSkills()
	if err != nil {
		return nil, disabledIDs, canManage, err
	}

	materialMap := map[int64]model.CenterMaterial{}
	if mats, mErr := b.server.store.ListCenterMaterials(); mErr == nil {
		for _, m := range mats {
			materialMap[m.ID] = m
		}
	}

	out := make([]map[string]any, 0, len(skills))
	for _, sk := range skills {
		if !sk.Enabled {
			continue
		}
		// 作用域权限过滤：global 对全部创作者（含未登或 c_user）开放；project 仅限管理员及已授权该项目的成员
		if sk.ScopeType != "global" {
			if currentUser == nil {
				continue
			}
			if currentUser.Role != "admin" {
				matched := false
				for _, pk := range sk.ProjectKeys {
					if currentUser.HasProject(pk) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
		}

		title := firstNonEmptySkillText(sk.Name, sk.SkillCode)
		desc := firstNonEmptySkillText(sk.TriggerDesc, sk.Description, title)
		prompt := strings.TrimSpace(sk.PromptContent)
		if prompt == "" {
			prompt = firstNonEmptySkillText(sk.Description, sk.TriggerDesc, title)
		}

		// 若绑定了作用域内可见的 AI 知识库资料，则附带参考摘要供 Agent 推理调用
		var refLines []string
		for _, mid := range sk.LinkedMaterialIDs {
			mat, exists := materialMap[mid]
			if !exists {
				continue
			}
			if mat.ScopeType != "global" && (currentUser == nil || (currentUser.Role != "admin" && !canUserAccessProjectKeys(currentUser, mat.ProjectKeys))) {
				continue
			}
			body := firstNonEmptySkillText(mat.Summary, mat.FullText, mat.Content)
			runes := []rune(body)
			if len(runes) > 1500 {
				body = string(runes[:1500]) + "…"
			}
			if body != "" {
				refLines = append(refLines, fmt.Sprintf("### %s\n%s", mat.Title, body))
			}
			if len(refLines) >= 4 {
				break
			}
		}
		if len(refLines) > 0 {
			prompt = prompt + "\n\n【管理后台联动 AI 知识库参考】\n" + strings.Join(refLines, "\n\n")
		}

		ver := firstNonEmptySkillText(sk.Version, "v1.0.0")
		cat := "平台全局精选"
		if sk.ScopeType != "global" {
			cat = firstNonEmptySkillText(sk.BizScope, "项目专属技能")
		}
		tags := []string{}
		if sk.ScopeType == "global" {
			tags = append(tags, "平台统配")
		} else {
			tags = append(tags, "项目专属")
		}
		for _, g := range mapPlatformSkillGenres(sk.Capabilities) {
			if len(tags) >= 3 {
				break
			}
			tags = append(tags, g)
		}

		item := map[string]any{
			"id":                 "platform-" + sk.SkillCode,
			"name":               title,
			"displayName":        title,
			"description":        desc,
			"displayDescription": firstNonEmptySkillText(sk.Description, sk.TriggerDesc, title),
			"prompt":             prompt,
			"markdownDoc":        prompt,
			"category":           cat,
			"author":             "贝壳AGI中台",
			"version":            ver,
			"createdAt":          sk.UpdatedAt,
			"updatedAt":          sk.UpdatedAt,
			"libraryVersion":     fmt.Sprintf("platform-%d-%d", sk.ID, sk.UpdatedAt),
			"source": map[string]any{
				"kind":     "platform",
				"url":      "/manage/datacenter/skills",
				"revision": ver,
				"license":  "管理系统统一主控",
				"files":    map[string]string{},
			},
			"meta": map[string]any{
				"kind":     "agent",
				"genres":   mapPlatformSkillGenres(sk.Capabilities),
				"tags":     tags,
				"isPublic": sk.ScopeType == "global",
			},
		}
		if files := readPlatformSkillAttachments(sk); len(files) > 0 {
			item["files"] = files
		}
		out = append(out, item)
	}
	return out, disabledIDs, canManage, nil
}

func canUserAccessProjectKeys(u *model.User, projectKeys []string) bool {
	if u == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	for _, pk := range projectKeys {
		if u.HasProject(pk) {
			return true
		}
	}
	return false
}
