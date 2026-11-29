package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
)

const ssoCookieName = "beike_sso_token"

// YuntuSyncHook 由主进程注入贝壳云图运行时，用于配额同步、通道同步与跨端用量归集
type YuntuSyncHook interface {
	SyncUserQuota(ctx context.Context, u *model.User) error
	GetUserQuotaSummary(ctx context.Context, userID int64) (usedMicros, reservedMicros int64, ok bool)
	SyncChannels(ctx context.Context) error
	ConsumeQuota(ctx context.Context, u *model.User, amountMicros int64, opID, modelID, note string) error
}

// SetYuntuHook 挂载贝壳云图联动钩子
func (s *Server) SetYuntuHook(hook YuntuSyncHook) {
	s.yuntuHook = hook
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

// verifyAnyRequestUser 依次尝试请求中携带的所有候选令牌（Header / Query / SSO Cookie），
// 防止浏览器 localStorage 残留的失效 Authorization 头遮蔽当前有效的 HttpOnly SSO Cookie。
func (s *Server) verifyAnyRequestUser(r *http.Request) (*auth.Claims, *model.User, int, string) {
	tokens := s.extractAuthTokens(r)
	if len(tokens) == 0 {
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
	if u == nil || u.Status != 1 || !u.YuntuEnabled {
		return false
	}
	if u.Role == "admin" || u.Role == "c_user" || s == nil || s.store == nil {
		return true
	}
	regs, err := s.store.ListProjectRegistry()
	if err != nil {
		return u.YuntuEnabled
	}
	hasAssigned := false
	for _, reg := range regs {
		if !u.HasProject(reg.ProjectKey) {
			continue
		}
		hasAssigned = true
		if reg.AiEnabled && reg.AiConfig.IsCreativeStudioOpen() {
			return true
		}
	}
	return !hasAssigned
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
	token := s.extractAuthToken(r)
	if token == "" {
		writeOK(w, map[string]any{"authenticated": false})
		return
	}
	claims, err := auth.ParseToken(s.jwtSecret, token)
	if err != nil {
		writeOK(w, map[string]any{"authenticated": false})
		return
	}
	user, err := s.store.GetUserByID(claims.UserID)
	if err != nil || user == nil || user.Status != 1 || claims.TokenVer != user.TokenVersion {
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
		_ = s.yuntuHook.SyncUserQuota(ctx, u)
	}
}

func (s *Server) syncYuntuChannelsAsync(ctx context.Context) {
	if s.yuntuHook == nil {
		return
	}
	_ = s.yuntuHook.SyncChannels(ctx)
}

// quotaInput 接收可选的云图开关与额度（指针用于区分未传入与显式置 false/0）
type quotaInput struct {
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
	nextEnabled := target.YuntuEnabled
	if req.YuntuEnabled != nil {
		nextEnabled = *req.YuntuEnabled
	}
	nextMicros := target.AiQuotaMicros
	if req.AiQuotaPoints != nil {
		m, vErr := validateQuotaPoints(*req.AiQuotaPoints)
		if vErr != nil {
			writeErr(w, http.StatusBadRequest, vErr.Error())
			return
		}
		nextMicros = m
	} else if req.AiQuotaMicros != nil {
		if *req.AiQuotaMicros < 0 {
			writeErr(w, http.StatusBadRequest, "AI 额度不能为负数")
			return
		}
		nextMicros = *req.AiQuotaMicros
	}

	if err := s.store.UpdateUserYuntuQuota(id, nextEnabled, nextMicros); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新 AI 配额失败")
		return
	}
	updated, err := s.store.GetUserByID(id)
	if err != nil || updated == nil {
		writeErr(w, http.StatusInternalServerError, "读取更新后成员失败")
		return
	}
	s.syncUserQuotaToYuntu(r.Context(), updated)
	s.enrichUserQuota(r.Context(), updated)

	bizLine := target.BizLine
	if len(target.AllowedProjects) > 0 {
		bizLine = target.AllowedProjects[0]
	}
	statusText := "关闭云图白名单"
	if updated.YuntuEnabled {
		statusText = "开启云图特批白名单"
	}
	s.store.RecordBizLog(
		bizLine, updated.OrgID, updated.OrgName, actor.ID, actor.Nickname,
		"ai_quota", updated.Nickname,
		fmt.Sprintf("%s · 划拨额度 %.2f 积分", statusText, updated.AiQuotaPoints),
	)
	writeOK(w, updated)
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
		if *q.AiQuotaMicros < 0 {
			return false, 0, fmt.Errorf("AI 额度不能为负数")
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
	if err := s.store.UpdateUserYuntuQuota(target.ID, nextEnabled, nextMicros); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新 AI 额度失败")
		return nil, false
	}
	updated, err := s.store.GetUserByID(target.ID)
	if err != nil || updated == nil {
		writeErr(w, http.StatusInternalServerError, "读取成员失败")
		return nil, false
	}
	s.syncUserQuotaToYuntu(r.Context(), updated)
	s.enrichUserQuota(r.Context(), updated)
	if target.IsExternalSupplier() && actor != nil {
		bizLine := updated.BizLine
		if len(updated.AllowedProjects) > 0 {
			bizLine = updated.AllowedProjects[0]
		}
		statusText := "关闭云图白名单"
		if updated.YuntuEnabled {
			statusText = "开启云图特批白名单"
		}
		s.store.RecordBizLog(
			bizLine, updated.OrgID, updated.OrgName, actor.ID, actor.Nickname,
			"ai_quota", updated.Nickname,
			fmt.Sprintf("%s · 划拨额度 %.2f 积分", statusText, updated.AiQuotaPoints),
		)
	}
	return updated, true
}

// checkAndConsumeActorAiQuota 校验并扣减 AIGC 平台自身开放接口或内部 Agent 的企业 AI 额度
func (s *Server) checkAndConsumeActorAiQuota(ctx context.Context, user *model.User, opID, modelID, note string) (int, string) {
	if user == nil || s.yuntuHook == nil {
		return 0, ""
	}
	const minStandardCallMicros int64 = 100_000 // 0.1 积分保底记账单位
	if err := s.yuntuHook.ConsumeQuota(ctx, user, minStandardCallMicros, opID, modelID, note); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "不足") || strings.Contains(msg, "耗尽") {
			return http.StatusPaymentRequired, msg
		}
		return http.StatusForbidden, msg
	}
	return 0, ""
}
