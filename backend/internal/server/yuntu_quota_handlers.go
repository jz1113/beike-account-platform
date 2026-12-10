package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	ssoCookieName         = "beike_sso_token"
	downloadTicketTTL     = 60 * time.Second
	maxDownloadTicketPool = 4096
)

// YuntuSyncHook 由主进程注入贝壳云图运行时，用于配额同步、通道同步与跨端用量归集
type YuntuSyncHook interface {
	SyncUserQuota(ctx context.Context, u *model.User) error
	GetUserQuotaSummary(ctx context.Context, userID int64) (usedMicros, reservedMicros int64, ok bool)
	SyncChannels(ctx context.Context) error
	ConsumeQuota(ctx context.Context, u *model.User, amountMicros int64, opID, modelID, note string) error
	RecordHostAiTask(ctx context.Context, input any) error
}

// YuntuQuotaReserver 为可选的配额原子预占与释放扩展接口（支持桥接层下沉并发防超支，且不破坏既有 YuntuSyncHook mock）
type YuntuQuotaReserver interface {
	ReserveQuota(ctx context.Context, u *model.User, estimatedMicros int64, opID, modelID string) error
	ReleaseQuota(ctx context.Context, userID int64, opID string) error
}

// SetYuntuHook 挂载贝壳云图联动钩子并自动启用宿主 AI 任务实时入账观察者
func (s *Server) SetYuntuHook(hook YuntuSyncHook) {
	s.yuntuHook = hook
	if hook != nil {
		s.InstallAiTaskBillingObserver()
	}
}

func (s *Server) extractAuthTokens(r *http.Request) []string {
	if r == nil {
		return nil
	}
	var tokens []string
	seen := map[string]bool{}
	add := func(raw string) {
		t := strings.TrimSpace(raw)
		if t == "" || seen[t] {
			return
		}
		seen[t] = true
		tokens = append(tokens, t)
	}
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) > 7 && strings.EqualFold(hdr[:7], "bearer ") {
		add(hdr[7:])
	} else if t := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer")); t != "" {
		add(t)
	}
	if r.Method == http.MethodGet {
		add(r.URL.Query().Get("token"))
	}
	if c, err := r.Cookie(ssoCookieName); err == nil {
		add(c.Value)
	}
	return tokens
}

func (s *Server) extractAuthToken(r *http.Request) string {
	tokens := s.extractAuthTokens(r)
	if len(tokens) > 0 {
		return tokens[0]
	}
	return ""
}

// issueDownloadTicket 为已登录用户签发 60 秒单次有效的高熵下载票据
func (s *Server) issueDownloadTicket(user *model.User, now time.Time) (string, error) {
	if user == nil {
		return "", errors.New("缺少登录用户")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw[:])

	s.downloadTicketsMu.Lock()
	defer s.downloadTicketsMu.Unlock()
	if s.downloadTickets == nil {
		s.downloadTickets = make(map[string]downloadTicketEntry)
	}
	// 惰性清理过期票据，避免内存增长
	for k, entry := range s.downloadTickets {
		if !now.Before(entry.expiresAt) {
			delete(s.downloadTickets, k)
		}
	}
	if len(s.downloadTickets) >= maxDownloadTicketPool {
		for k := range s.downloadTickets {
			delete(s.downloadTickets, k)
			if len(s.downloadTickets) < maxDownloadTicketPool/2 {
				break
			}
		}
	}
	s.downloadTickets[ticket] = downloadTicketEntry{
		userID:       user.ID,
		tokenVersion: user.TokenVersion,
		expiresAt:    now.Add(downloadTicketTTL),
	}
	return ticket, nil
}

// consumeDownloadTicket 校验并单次消费下载票据（校验即删，防止重放）
func (s *Server) consumeDownloadTicket(ticket string, now time.Time) (downloadTicketEntry, bool) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return downloadTicketEntry{}, false
	}
	s.downloadTicketsMu.Lock()
	defer s.downloadTicketsMu.Unlock()
	if len(s.downloadTickets) == 0 {
		return downloadTicketEntry{}, false
	}
	for k, entry := range s.downloadTickets {
		if !now.Before(entry.expiresAt) {
			delete(s.downloadTickets, k)
		}
	}
	entry, ok := s.downloadTickets[ticket]
	if !ok {
		return downloadTicketEntry{}, false
	}
	delete(s.downloadTickets, ticket)
	if !now.Before(entry.expiresAt) {
		return downloadTicketEntry{}, false
	}
	return entry, true
}

// handleCreateDownloadTicket 为当前登录用户签发 60 秒单次有效的文件下载/预览票据，替代在 URL 中拼接长效 ?token=
func (s *Server) handleCreateDownloadTicket(w http.ResponseWriter, r *http.Request) {
	user := getCurrentUser(r)
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "请先登录")
		return
	}
	ticket, err := s.issueDownloadTicket(user, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发下载票据失败")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeOK(w, map[string]any{
		"ticket":       ticket,
		"expiresInSec": int(downloadTicketTTL.Seconds()),
	})
}

// verifyAnyRequestUser 依次尝试请求中携带的短时单次下载票据（仅 GET ?ticket=）及全部候选令牌（Header / Query ?token= / SSO Cookie），
// 防止浏览器 localStorage 残留的失效 Authorization 头遮蔽当前有效的 HttpOnly SSO Cookie。
func (s *Server) verifyAnyRequestUser(r *http.Request) (*auth.Claims, *model.User, int, string) {
	ticketErrMsg := ""
	if r != nil && r.Method == http.MethodGet {
		if ticket := strings.TrimSpace(r.URL.Query().Get("ticket")); ticket != "" {
			if entry, ok := s.consumeDownloadTicket(ticket, time.Now()); ok {
				user, err := s.store.GetUserByID(entry.userID)
				if err == nil && user != nil && user.Status == 1 && entry.tokenVersion == user.TokenVersion {
					claims := &auth.Claims{
						UserID:          user.ID,
						Username:        user.Username,
						Role:            user.Role,
						BizLine:         user.BizLine,
						DeptCode:        user.DeptCode,
						AllowedProjects: user.AllowedProjects,
						OrgID:           user.OrgID,
						GroupID:         user.GroupID,
						TokenVer:        user.TokenVersion,
						Exp:             entry.expiresAt.Unix(),
					}
					return claims, user, 0, ""
				}
				ticketErrMsg = "账号不存在、已停用或登录状态已失效"
			} else {
				ticketErrMsg = "下载票据无效或已过期"
			}
		}
	}
	tokens := s.extractAuthTokens(r)
	if len(tokens) == 0 {
		if ticketErrMsg != "" {
			return nil, nil, http.StatusUnauthorized, ticketErrMsg
		}
		return nil, nil, http.StatusUnauthorized, "请先登录系统"
	}
	lastCode := http.StatusUnauthorized
	lastMsg := "登录状态已失效，请重新登录"
	for _, token := range tokens {
		claims, err := auth.ParseToken(s.jwtSecret, token)
		if err != nil {
			lastCode = http.StatusUnauthorized
			lastMsg = err.Error()
			continue
		}
		user, err := s.store.GetUserByID(claims.UserID)
		if err != nil || user == nil || user.Status != 1 {
			lastCode = http.StatusUnauthorized
			lastMsg = "账号不存在或已被停用"
			continue
		}
		if claims.TokenVer != user.TokenVersion {
			lastCode = http.StatusUnauthorized
			lastMsg = "登录状态已失效，请重新登录"
			continue
		}
		return claims, user, 0, ""
	}
	return nil, nil, lastCode, lastMsg
}

func resolveSSOCookieDomain(r *http.Request) string {
	if explicit := strings.TrimSpace(os.Getenv("SSO_COOKIE_DOMAIN")); explicit != "" {
		return explicit
	}
	if r == nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || host == "localhost" || net.ParseIP(host) != nil {
		return ""
	}
	if host == "aigc.localhost" || host == "yuntu.localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	if strings.HasPrefix(host, "aigc.") || strings.HasPrefix(host, "yuntu.") {
		_, rootDomain, ok := strings.Cut(host, ".")
		if ok && strings.Contains(rootDomain, ".") {
			return "." + rootDomain
		}
	}
	return ""
}

func isHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if first, _, ok := strings.Cut(proto, ","); ok {
		proto = strings.TrimSpace(first)
	}
	return strings.EqualFold(proto, "https")
}

// SetSSOCookie 统一写入跨子域单点登录 Cookie
func SetSSOCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     ssoCookieName,
		Value:    token,
		Path:     "/",
		Domain:   resolveSSOCookieDomain(r),
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSSOCookie 统一清除跨子域单点登录 Cookie
func ClearSSOCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     ssoCookieName,
		Value:    "",
		Path:     "/",
		Domain:   resolveSSOCookieDomain(r),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// isUserYuntuEffective 综合账号自身权限与其所属项目的「开放创作工具」开关，判定是否可进入创作工作台。
func (s *Server) isUserYuntuEffective(u *model.User) bool {
	if u == nil || u.Role == "admin" || u.Role == "c_user" || s == nil || s.store == nil {
		return userHasCreativeStudio(u, nil)
	}
	regs, err := s.store.ListProjectRegistry()
	if err != nil {
		return false
	}
	return userHasCreativeStudio(u, regs)
}

func userHasCreativeStudio(u *model.User, regs []model.BizProjectRegistryItem) bool {
	if u == nil || u.Status != 1 || !u.YuntuEnabled {
		return false
	}
	if u.Role == "admin" || u.Role == "c_user" {
		return true
	}
	for _, reg := range regs {
		if u.HasProject(reg.ProjectKey) && reg.AiEnabled && reg.AiConfig.IsCreativeStudioOpen() {
			return true
		}
	}
	return false
}

// handleCreateSSOTicket 签发 60 秒一次性跨端免登跳转码（仅限已开通创作空间权限且所属项目允许使用的活跃账号）
func (s *Server) handleCreateSSOTicket(w http.ResponseWriter, r *http.Request) {
	user := getCurrentUser(r)
	if user == nil {
		writeErr(w, http.StatusUnauthorized, "请先登录")
		return
	}
	if !s.isUserYuntuEffective(user) {
		writeErr(w, http.StatusForbidden, "当前账号或其所属业务项目尚未开放创作工具权限，如需使用请联系平台管理员开启")
		return
	}
	ticket, err := auth.SignHandoffTicket(s.jwtSecret, user.ID, user.TokenVersion)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发免登票据失败")
		return
	}
	writeOK(w, map[string]any{
		"ticket":       ticket,
		"expiresInSec": 60,
	})
}

// handleGetSSOStatus 探测当前浏览器的根域 SSO 登录态，用于双端登录页智能分流
func (s *Server) handleGetSSOStatus(w http.ResponseWriter, r *http.Request) {
	_, user, errCode, _ := s.verifyAnyRequestUser(r)
	if errCode != 0 || user == nil {
		writeOK(w, map[string]any{"authenticated": false})
		return
	}
	s.enrichUserQuota(r.Context(), user)
	cfg, _ := s.store.GetConfig()
	proUser := toProCurrentUser(user, cfg.SupplierName)
	s.attachUserAiContext(user, proUser)
	writeOK(w, map[string]any{
		"authenticated": true,
		"user":          proUser,
	})
}

func (s *Server) enrichUserQuota(ctx context.Context, u *model.User) {
	if u == nil {
		return
	}
	u.AiQuotaPoints = float64(u.AiQuotaMicros) / float64(model.MicrosPerAiPoint)
	if s.yuntuHook == nil {
		u.AiUsedPoints = 0
		u.AiReservedPoints = 0
		u.AiAvailablePoints = u.AiQuotaPoints
		return
	}
	used, reserved, ok := s.yuntuHook.GetUserQuotaSummary(ctx, u.ID)
	if !ok {
		u.AiUsedPoints = 0
		u.AiReservedPoints = 0
		u.AiAvailablePoints = u.AiQuotaPoints
		return
	}
	avail := u.AiQuotaMicros - used - reserved
	if avail < 0 {
		avail = 0
	}
	u.AiUsedPoints = float64(used) / float64(model.MicrosPerAiPoint)
	u.AiReservedPoints = float64(reserved) / float64(model.MicrosPerAiPoint)
	u.AiAvailablePoints = float64(avail) / float64(model.MicrosPerAiPoint)
}

func (s *Server) enrichUsersQuota(ctx context.Context, list []model.User) {
	for i := range list {
		s.enrichUserQuota(ctx, &list[i])
	}
}

func (s *Server) syncUserQuotaToYuntu(ctx context.Context, u *model.User) {
	if s.yuntuHook != nil && u != nil {
		if err := s.yuntuHook.SyncUserQuota(ctx, u); err != nil {
			log.Printf("同步成员云图配额失败：用户=%d，错误=%v", u.ID, err)
		}
	}
}

func (s *Server) syncYuntuChannels(ctx context.Context) error {
	if s.yuntuHook == nil {
		return nil
	}
	return s.yuntuHook.SyncChannels(ctx)
}

// quotaInput 接收可选的云图开关与额度（指针用于区分未传入与显式置 false/0）
type quotaInput struct {
	Reason        string   `json:"reason"`
	BizLine       string   `json:"bizLine"`
	YuntuEnabled  *bool    `json:"yuntuEnabled"`
	AiQuotaPoints *float64 `json:"aiQuotaPoints"`
	AiQuotaMicros *int64   `json:"aiQuotaMicros"`
}

// userMutationPayload 将 Password 与 Quota 设为具名字段，避免与 model.User 的 JSON Tag 同层冲突。
type userMutationPayload struct {
	model.User
	Password string
	Quota    quotaInput
}

func decodeUserMutationRequest(r *http.Request) (userMutationPayload, error) {
	var payload userMutationPayload
	if r == nil || r.Body == nil {
		return payload, io.EOF
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return payload, err
	}
	if err := json.Unmarshal(body, &payload.User); err != nil {
		return payload, err
	}
	var passWrap struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal(body, &passWrap); err != nil {
		return payload, err
	}
	if err := json.Unmarshal(body, &payload.Quota); err != nil {
		return payload, err
	}
	payload.Password = passWrap.Password
	return payload, nil
}

func (q quotaInput) hasAny() bool {
	return q.YuntuEnabled != nil || q.AiQuotaPoints != nil || q.AiQuotaMicros != nil
}

func validateQuotaPoints(points float64) (int64, error) {
	if math.IsNaN(points) || math.IsInf(points, 0) || points < 0 || points > 1_000_000_000 {
		return 0, fmt.Errorf("AI 额度必须在 0 ~ 1,000,000,000 积分之间")
	}
	return int64(math.Round(points * float64(model.MicrosPerAiPoint))), nil
}

func canManageTargetQuota(actor *model.User, target *model.User) (bool, string) {
	if actor == nil {
		return false, "未登录"
	}
	if actor.Role == "admin" {
		return true, ""
	}
	if actor.IsExternalSupplier() || actor.Role != "biz_lead" {
		return false, "仅平台超管或内部业务主管有权配置云图白名单与 AI 算力额度"
	}
	if target == nil || !target.IsExternalSupplier() {
		return false, "业务主管仅可为外部合作供应商配置白名单与 AI 额度，内部员工额度由平台超管统一管理"
	}
	for _, p := range target.AllowedProjects {
		if actor.HasProject(p) {
			return true, ""
		}
	}
	return false, "无权配置非本业务线合作供应商成员的 AI 额度"
}

// handleUpdateSupplierUserAiQuota 专属接口：仅平台超管或内部业务主管可为负责业务线的供应商开启白名单与划拨额度
func (s *Server) handleUpdateSupplierUserAiQuota(w http.ResponseWriter, r *http.Request) {
	actor, _, _ := s.resolveGovernanceActor(r)
	if actor == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的成员 ID")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil {
		writeErr(w, http.StatusNotFound, "目标成员账号不存在")
		return
	}
	if ok, msg := canManageTargetQuota(actor, target); !ok {
		writeErr(w, http.StatusForbidden, msg)
		return
	}

	var req quotaInput
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	updated, ok := s.applyQuotaOnUserSave(w, r, actor, target, req, false)
	if ok {
		writeOK(w, updated)
	}
}

func (q quotaInput) resolveRequestedQuota(fallbackEnabled bool, fallbackMicros int64) (bool, int64, error) {
	enabled := fallbackEnabled
	if q.YuntuEnabled != nil {
		enabled = *q.YuntuEnabled
	}
	micros := fallbackMicros
	if q.AiQuotaPoints != nil {
		m, err := validateQuotaPoints(*q.AiQuotaPoints)
		if err != nil {
			return false, 0, err
		}
		micros = m
	} else if q.AiQuotaMicros != nil {
		if *q.AiQuotaMicros < 0 || *q.AiQuotaMicros > 1_000_000_000*model.MicrosPerAiPoint {
			return false, 0, fmt.Errorf("AI 额度必须在 0 ~ 1,000,000,000 积分之间")
		}
		micros = *q.AiQuotaMicros
	}
	return enabled, micros, nil
}

// applyQuotaOnUserSave 处理创建/编辑成员时附带的白名单与额度字段（严格拦截未授权提权）
func (s *Server) applyQuotaOnUserSave(w http.ResponseWriter, r *http.Request, actor *model.User, target *model.User, qi quotaInput, isCreate bool) (*model.User, bool) {
	if target == nil || !qi.hasAny() {
		if target != nil {
			s.syncUserQuotaToYuntu(r.Context(), target)
			s.enrichUserQuota(r.Context(), target)
		}
		return target, true
	}
	nextEnabled, nextMicros, err := qi.resolveRequestedQuota(target.YuntuEnabled, target.AiQuotaMicros)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	changed := nextEnabled != target.YuntuEnabled || nextMicros != target.AiQuotaMicros
	if !changed && (!isCreate || (!nextEnabled && nextMicros == 0)) {
		s.syncUserQuotaToYuntu(r.Context(), target)
		s.enrichUserQuota(r.Context(), target)
		return target, true
	}
	if ok, msg := canManageTargetQuota(actor, target); !ok {
		writeErr(w, http.StatusForbidden, msg)
		return nil, false
	}
	projects := supplierAuditProjects(r, actor, target.AllowedProjects, target.BizLine)
	if project := strings.TrimSpace(qi.BizLine); project != "" {
		if !slices.Contains(projects, project) {
			writeErr(w, http.StatusForbidden, "无权在该业务项目下配置成员 AI 额度")
			return nil, false
		}
		projects = []string{project}
	}
	approvalID, err := s.store.SaveUserQuotaRequest(target, actor, nextEnabled, nextMicros, projects, strings.TrimSpace(qi.Reason))
	if err != nil {
		if errors.Is(err, model.ErrQuarkCreativeStudioLocked) {
			writeErr(w, http.StatusForbidden, err.Error())
		} else if errors.Is(err, store.ErrQuotaConflict) {
			writeErr(w, http.StatusConflict, err.Error())
		} else {
			writeErr(w, http.StatusInternalServerError, "更新 AI 额度失败")
		}
		return nil, false
	}
	if approvalID > 0 {
		writeOK(w, map[string]any{"pendingApproval": true, "approvalId": approvalID, "message": "已超出直批限额或机构可用算力池，已提交平台超管二级审批"})
		return nil, false
	}
	updated, err := s.store.GetUserByID(target.ID)
	if err != nil || updated == nil {
		writeErr(w, http.StatusInternalServerError, "读取成员失败")
		return nil, false
	}
	s.syncUserQuotaToYuntu(r.Context(), updated)
	s.enrichUserQuota(r.Context(), updated)
	return updated, true
}

// checkAndConsumeActorAiQuota 校验并扣减 AIGC 平台自身开放接口或内部 Agent 的企业 AI 额度
func (s *Server) checkAndConsumeActorAiQuota(ctx context.Context, user *model.User, opID, modelID, note string) (int, string) {
	if user == nil || s.yuntuHook == nil {
		return 0, ""
	}
	modelKey := strings.ToLower(strings.TrimSpace(modelID))
	if s.store != nil && modelKey != "" && !strings.HasPrefix(modelKey, "/") && modelKey != "image" && modelKey != "video" {
		models, err := s.store.ListAiModels()
		if err == nil {
			for _, candidate := range models {
				if strings.EqualFold(candidate.ModelID, modelID) || slices.ContainsFunc(candidate.Aliases, func(alias string) bool { return strings.EqualFold(alias, modelID) }) {
					modelKey = strings.ToLower(strings.TrimSpace(candidate.Modality))
					break
				}
			}
		}
	}
	var amount int64 = 100_000
	switch {
	case strings.Contains(modelKey, "video"), strings.Contains(modelKey, "seedance"), strings.Contains(modelKey, "kling"), strings.HasPrefix(modelKey, "veo"), strings.HasPrefix(modelKey, "sora"), strings.HasPrefix(modelKey, "wan"), strings.HasPrefix(modelKey, "w3"):
		amount = 5_000_000
	case strings.Contains(modelKey, "image"), strings.Contains(modelKey, "seedream"), strings.Contains(modelKey, "flux"), strings.Contains(modelKey, "dall-e"), strings.HasPrefix(modelKey, "gpt-image"), strings.Contains(modelKey, "ideogram"):
		amount = 1_000_000
	case modelKey == "text" || modelKey == "multimodal" || strings.Contains(modelKey, "/chat/") || strings.HasPrefix(modelKey, "gpt-") || strings.HasPrefix(modelKey, "claude") || strings.HasPrefix(modelKey, "deepseek") || strings.HasPrefix(modelKey, "gemini"):
		amount = 200_000
	}
	if strings.TrimSpace(opID) == "" {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return http.StatusInternalServerError, "生成扣费流水号失败"
		}
		opID = "host:" + hex.EncodeToString(random[:])
	}
	if err := s.yuntuHook.ConsumeQuota(ctx, user, max(amount, 100_000), opID, modelID, note); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "不足") || strings.Contains(msg, "耗尽") {
			return http.StatusPaymentRequired, msg
		}
		return http.StatusForbidden, msg
	}
	return 0, ""
}

func supplierAuditProjects(r *http.Request, actor *model.User, allowed []string, fallback string) []string {
	project := r.PathValue("bizLine")
	if strings.HasPrefix(r.URL.Path, "/api/quark/") {
		project = "quark_account"
	}
	if project != "" && slices.Contains(allowed, project) && actor.HasProject(project) {
		return []string{project}
	}
	var projects []string
	for _, project := range allowed {
		if actor.HasProject(project) {
			projects = append(projects, project)
		}
	}
	if len(projects) == 0 {
		if fallback == "" {
			fallback = "platform_api"
		}
		projects = []string{fallback}
	}
	return projects
}
