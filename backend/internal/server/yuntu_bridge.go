package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// YuntuBridge 实现贝壳云图与 AIGC 管理平台的双向桥接（身份认证、配额账本同步、渠道共享与作品投递）。
type YuntuBridge struct {
	server  *Server
	runtime *yuntuembed.Runtime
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
	if u.Role == "admin" {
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
		CanUseCustomApiKey: true,
		AiQuotaMicros:      u.AiQuotaMicros,
		YuntuUserID:        fmt.Sprintf("ent_u_%d", u.ID),
		WorkspaceID:        fmt.Sprintf("ent_ws_%d", u.ID),
		YuntuKeyID:         fmt.Sprintf("ent_key_%d", u.ID),
	}
}

// SyncUserQuota 实现 server.YuntuSyncHook。
func (b *YuntuBridge) SyncUserQuota(ctx context.Context, u *model.User) error {
	if b == nil || b.runtime == nil || u == nil {
		return nil
	}
	return b.runtime.SyncUserQuota(ctx, b.toEnterpriseIdentity(u))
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
		return nil
	}
	return b.runtime.ConsumeQuota(ctx, b.toEnterpriseIdentity(u), amountMicros, opID, modelID, note)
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
		_ = b.runtime.SyncUserQuota(ctx, ent)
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
		_ = b.runtime.SyncUserQuota(ctx, ent)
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
		_ = b.runtime.SyncUserQuota(ctx, ent)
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
		_ = b.runtime.SyncUserQuota(ctx, ent)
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
	if err != nil || u == nil {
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
	if err != nil || u == nil || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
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

// DeliverToProject 直接将云图创作完成的字节内容写入 AIGC 宿主目录并创建/更新对应业务记录。
func (b *YuntuBridge) DeliverToProject(_ context.Context, aigcUserID int64, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	if len(input.MediaItems) == 0 {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("没有可投递的媒体内容")
	}
	target := strings.TrimSpace(input.TargetProject)
	switch target {
	case "jd_graphic", "jd_video":
		return b.deliverToJD(u, target, input)
	case "meituan_novel":
		return b.deliverToMeituanNovel(u, input)
	case "datacenter_material":
		return b.deliverToDatacenter(u, input)
	default:
		return yuntuembed.ProjectDeliveryResult{}, errors.New("不支持的投递目标项目")
	}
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

	item := model.JdContentItem{
		BizType:      bizType,
		SkuID:        strings.TrimSpace(input.SkuID),
		ProductName:  strings.TrimSpace(input.ProductName),
		ProductURL:   strings.TrimSpace(input.ProductURL),
		Category:     strings.TrimSpace(input.Category),
		Channel:      strings.TrimSpace(input.Channel),
		Title:        title,
		BodyText:     input.BodyText,
		DurationSec:  input.DurationSec,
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

	savedID, err := b.server.store.SaveJdContent(item)
	if err != nil {
		return yuntuembed.ProjectDeliveryResult{}, err
	}
	itemDir := filepath.Join(b.server.store.DataDir(), "jd", strconv.FormatInt(savedID, 10))
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建京东素材目录失败: %w", err)
	}

	files := make([]model.JdMediaFile, 0, len(input.MediaItems))
	savedURLs := make([]string, 0, len(input.MediaItems))
	coverURL := ""
	nowMs := time.Now().UnixMilli()
	for idx, it := range input.MediaItems {
		fallback := ".png"
		if strings.HasPrefix(it.MimeType, "video/") {
			fallback = ".mp4"
		}
		ext := resolveDeliveryExt(it, fallback)
		storedName := fmt.Sprintf("yuntu_%d_%d%s", nowMs, idx+1, ext)
		fullPath := filepath.Join(itemDir, storedName)
		if err := os.WriteFile(fullPath, it.Data, 0o644); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存投递媒体失败: %w", err)
		}
		origName := filepath.Base(strings.TrimSpace(it.Filename))
		if origName == "" || origName == "." || origName == "/" {
			origName = storedName
		}
		fileURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, storedName)
		if coverURL == "" && isAllowedJdExt("graphic", ext) {
			coverURL = fileURL
		}
		mimeType := it.MimeType
		if mimeType == "" {
			mimeType = mime.TypeByExtension(ext)
		}
		files = append(files, model.JdMediaFile{
			Name:       origName,
			StoredName: storedName,
			MimeType:   mimeType,
			Size:       int64(len(it.Data)),
			URL:        fileURL,
		})
		savedURLs = append(savedURLs, fileURL)
	}
	if err := b.server.store.UpdateJdMediaFiles(savedID, coverURL, files); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("更新京东稿件媒体索引失败: %w", err)
	}

	b.server.store.RecordBizLog(target, u.OrgID, u.OrgName, u.ID, u.Nickname, "云图直投", title, fmt.Sprintf("SKU=%s, 附件=%d", item.SkuID, len(files)))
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
	if err := os.WriteFile(filepath.Join(coverDir, storedName), first.Data, 0o644); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("写入小说封面文件失败: %w", err)
	}
	coverURL := "/api/covers/" + storedName
	bk.CoverImageURL = coverURL
	if err := b.server.store.SaveBook(*bk); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("更新书籍封面记录失败: %w", err)
	}
	if u.IsExternalSupplier() || u.Role == "biz_uploader" {
		_ = b.server.store.DemoteBookToPending(bk.BookID)
	}
	b.server.store.RecordBizLog("meituan_novel", bk.OrgID, bk.OrgName, u.ID, u.Nickname, "云图直投封面", bk.BookName, "bookId="+bk.BookID)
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	})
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
	fullPath := filepath.Join(s.store.DataDir(), "covers", name)
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, fullPath)
}
