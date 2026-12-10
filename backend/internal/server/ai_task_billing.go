package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

var (
	errQuotaServiceUnavailable = errors.New("算力额度服务暂不可用，请稍后重试")
	errQuotaInsufficient       = errors.New("当前 AI 可用额度不足（剩余 0.00 积分），请联系业务主管或平台超管补充额度")
)

type jdQuotaReservedCtxKey struct{}

type jdStrictSelfHostRouteCtxKey struct{}

type jdStrictSelfHostRoute struct {
	SiteID         int64
	ExcludeSiteIDs []int64
}

const (
	pendingQuotaShardCount = 64
	defaultPendingQuotaTTL = 30 * time.Minute
)

type pendingQuotaEntry struct {
	micros    int64
	expiresAt time.Time
}

type pendingQuotaOpEntry struct {
	userID   int64
	hookOpID string
}

type yuntuQuotaRebinder interface {
	RebindQuota(userID int64, oldOpID, newOpID string) bool
}

func pendingQuotaShardIndex(userID int64) int {
	return int(uint64(userID) % pendingQuotaShardCount)
}

func withJdQuotaAlreadyReserved(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, jdQuotaReservedCtxKey{}, true)
}

func isJdQuotaAlreadyReserved(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(jdQuotaReservedCtxKey{}).(bool)
	return v
}

func withJdStrictSelfHostRoute(ctx context.Context, siteID int64, excludeSiteIDs []int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if siteID <= 0 {
		return ctx
	}
	return context.WithValue(ctx, jdStrictSelfHostRouteCtxKey{}, jdStrictSelfHostRoute{
		SiteID:         siteID,
		ExcludeSiteIDs: append([]int64(nil), excludeSiteIDs...),
	})
}

func jdStrictSelfHostRouteFromContext(ctx context.Context) (jdStrictSelfHostRoute, bool) {
	if ctx == nil {
		return jdStrictSelfHostRoute{}, false
	}
	v, ok := ctx.Value(jdStrictSelfHostRouteCtxKey{}).(jdStrictSelfHostRoute)
	return v, ok && v.SiteID > 0
}

type hostUserResolver struct {
	byID       map[int64]*model.User
	byName     map[string]*model.User
	byNickname map[string]*model.User
}

func (s *Server) buildHostUserResolver() *hostUserResolver {
	res := &hostUserResolver{
		byID:       make(map[int64]*model.User),
		byName:     make(map[string]*model.User),
		byNickname: make(map[string]*model.User),
	}
	if s == nil || s.store == nil {
		return res
	}
	users, err := s.store.ListUsers()
	if err != nil {
		return res
	}
	for i := range users {
		u := users[i]
		copyU := u
		res.byID[u.ID] = &copyU
		if key := strings.ToLower(strings.TrimSpace(u.Username)); key != "" {
			res.byName[key] = &copyU
		}
		if nick := strings.ToLower(strings.TrimSpace(u.Nickname)); nick != "" {
			if _, exists := res.byNickname[nick]; !exists {
				res.byNickname[nick] = &copyU
			}
		}
	}
	return res
}

func (r *hostUserResolver) resolve(task model.AiTask) (*model.User, string) {
	subj := strings.TrimSpace(task.OwnerSubject)
	if strings.HasPrefix(subj, "user:") {
		if uid, err := strconv.ParseInt(strings.TrimPrefix(subj, "user:"), 10, 64); err == nil && uid > 0 {
			if u, ok := r.byID[uid]; ok {
				return u, ""
			}
		}
	}
	if strings.HasPrefix(subj, "key:") {
		label := strings.TrimSpace(task.CreatedBy)
		if label == "" {
			label = subj
		}
		return nil, label
	}
	actor := strings.TrimSpace(task.CreatedBy)
	for _, prefix := range []string{"Admin:", "User:"} {
		if strings.HasPrefix(actor, prefix) {
			actor = strings.TrimSpace(strings.TrimPrefix(actor, prefix))
		}
	}
	if actor != "" {
		low := strings.ToLower(actor)
		if u, ok := r.byName[low]; ok {
			return u, ""
		}
		if u, ok := r.byNickname[low]; ok {
			return u, ""
		}
		if strings.HasPrefix(actor, "APIKey:") {
			return nil, actor
		}
		return nil, actor + " (系统任务)"
	}
	return nil, "系统任务"
}

func deriveHostTaskEndpoint(task model.AiTask) string {
	ep := strings.TrimSpace(task.SubmitURL)
	if strings.HasPrefix(ep, "/api/") {
		return ep
	}
	mod := strings.ToLower(strings.TrimSpace(task.Modality))
	if mod == "" {
		mod = "multimodal"
	}
	if pk := strings.TrimSpace(task.ProjectKey); pk != "" && pk != "global" {
		if mod == "multimodal" {
			return "/" + pk + "/chat"
		}
		return "/" + pk + "/" + mod
	}
	if strings.HasPrefix(strings.TrimSpace(task.OwnerSubject), "key:") {
		switch mod {
		case "image":
			return "/api/open/v1/images/generations"
		case "video":
			return "/api/open/v1/videos/generations"
		default:
			return "/api/open/v1/chat/completions"
		}
	}
	return "/api/tech/ai/invoke"
}

const hostUserResolverTTL = 15 * time.Second

func (s *Server) getCachedHostUserResolver() *hostUserResolver {
	if s == nil {
		return &hostUserResolver{}
	}
	now := time.Now()
	s.hostUserResolverMu.RLock()
	cached := s.hostUserResolverCache
	exp := s.hostUserResolverExp
	s.hostUserResolverMu.RUnlock()
	if cached != nil && now.Before(exp) {
		return cached
	}
	fresh := s.buildHostUserResolver()
	s.hostUserResolverMu.Lock()
	s.hostUserResolverCache = fresh
	s.hostUserResolverExp = time.Now().Add(hostUserResolverTTL)
	s.hostUserResolverMu.Unlock()
	return fresh
}

func (s *Server) resolveTaskActor(task model.AiTask, res *hostUserResolver) (*model.User, string) {
	if res != nil {
		return res.resolve(task)
	}
	subj := strings.TrimSpace(task.OwnerSubject)
	if strings.HasPrefix(subj, "user:") && s != nil && s.store != nil {
		if uid, err := strconv.ParseInt(strings.TrimPrefix(subj, "user:"), 10, 64); err == nil && uid > 0 {
			if u, uErr := s.store.GetUserByID(uid); uErr == nil && u != nil {
				return u, ""
			}
		}
	}
	if strings.HasPrefix(subj, "key:") {
		label := strings.TrimSpace(task.CreatedBy)
		if label == "" {
			label = subj
		}
		return nil, label
	}
	return s.getCachedHostUserResolver().resolve(task)
}

func (s *Server) toHostAiTaskInput(task model.AiTask, res *hostUserResolver, deduct bool) yuntuembed.HostAiTaskInput {
	u, fallback := s.resolveTaskActor(task, res)
	var identity *yuntuembed.EnterpriseIdentity
	if u != nil {
		if bridge, ok := s.yuntuHook.(*YuntuBridge); ok && bridge != nil {
			identity = bridge.toEnterpriseIdentity(context.Background(), u)
		} else {
			identity = &yuntuembed.EnterpriseIdentity{
				AIGCUserID:    u.ID,
				Username:      u.Username,
				Nickname:      u.Nickname,
				Email:         strings.TrimSpace(u.Email),
				YuntuEnabled:  true,
				AiQuotaMicros: u.AiQuotaMicros,
			}
		}
	}
	proto := ""
	if task.SiteID > 0 && s.store != nil {
		if site, err := s.store.GetAiProviderSite(task.SiteID, false); err == nil && site != nil {
			proto = aigateway.ResolveProtocol(*site)
		}
	}
	return yuntuembed.HostAiTaskInput{
		TaskID:            task.TaskID,
		Modality:          task.Modality,
		ModelID:           task.ModelID,
		SiteID:            task.SiteID,
		SiteName:          task.SiteName,
		SiteBaseURL:       task.SiteBaseURL,
		Protocol:          proto,
		Endpoint:          deriveHostTaskEndpoint(task),
		Status:            strings.ToUpper(strings.TrimSpace(task.Status)),
		ErrorMessage:      strings.TrimSpace(task.ErrorMsg),
		RequestJSON:       task.RequestJSON,
		RawResponseJSON:   task.RawResponse,
		ResultCount:       len(task.ResultURLs),
		DurationMs:        task.DurationMs,
		CreatedAtUnixMs:   task.CreatedAt,
		Identity:          identity,
		FallbackUserLabel: fallback,
		DeductBalance:     deduct,
	}
}

// BackfillHistoricalAiTaskLogs 将历史已完成的 ai_tasks 幂等批量回填至算力账单（仅展示不倒扣余额）。
func (s *Server) BackfillHistoricalAiTaskLogs(ctx context.Context) {
	if s == nil || s.store == nil || s.yuntuHook == nil {
		return
	}
	tasks, err := s.store.ListAllSucceededAiTasksForBilling()
	if err != nil {
		log.Printf("回填历史算力账单失败（读取 ai_tasks 异常）: %v", err)
		return
	}
	if len(tasks) == 0 {
		return
	}
	resolver := s.buildHostUserResolver()
	batch := make([]yuntuembed.HostAiTaskInput, 0, len(tasks))
	for _, t := range tasks {
		batch = append(batch, s.toHostAiTaskInput(t, resolver, false))
	}
	if err := s.yuntuHook.RecordHostAiTask(ctx, batch); err != nil {
		log.Printf("批量回填历史算力账单（%d 条）失败: %v", len(batch), err)
	}
}

// InstallAiTaskBillingObserver 注册任务落库观察者，确保后续每次 AI 调用在途及完成后实时同步至算力账单并精准扣费。
func (s *Server) InstallAiTaskBillingObserver() {
	if s == nil || s.store == nil {
		return
	}
	s.store.SetAiTaskObserver(func(t model.AiTask) {
		if s.yuntuHook == nil {
			return
		}
		st := strings.ToUpper(strings.TrimSpace(t.Status))
		switch st {
		case "PENDING", "RUNNING", "SUCCEEDED", "FAILED":
		default:
			return
		}
		deduct := st == "SUCCEEDED"
		if err := s.yuntuHook.RecordHostAiTask(context.Background(), s.toHostAiTaskInput(t, nil, deduct)); err != nil {
			log.Printf("实时记录 AI 任务 %s 算力账单失败: %v", t.TaskID, err)
		}
		if st == "SUCCEEDED" || st == "FAILED" {
			s.releasePendingQuotaByOp(t.TaskID)
		}
	})
}

func defaultEstimatedQuotaMicros(modelID string) int64 {
	low := strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case strings.Contains(low, "magi"),
		strings.Contains(low, "video"),
		strings.Contains(low, "kling"),
		strings.Contains(low, "sora"),
		strings.Contains(low, "veo"),
		strings.Contains(low, "seedance"),
		strings.Contains(low, "vidu"):
		return 2_000_000 // 视频生成单次预估 2.0 积分
	case strings.Contains(low, "image"),
		strings.Contains(low, "banana"),
		strings.Contains(low, "flux"),
		strings.Contains(low, "midjourney"),
		strings.Contains(low, "sunburst"),
		strings.Contains(low, "flare"):
		return 600_000 // 图像生成单次预估 0.6 积分
	case strings.Contains(low, "tts"),
		strings.Contains(low, "speech"),
		strings.Contains(low, "audio"):
		return 100_000 // 语音合成单次预估 0.1 积分
	default:
		return 100_000 // 文本/视觉多模态对话单次预估 0.1 积分
	}
}

func (s *Server) estimateAiCallQuotaMicros(modelID string) int64 {
	if s != nil && s.estimateQuotaFn != nil {
		if v := s.estimateQuotaFn(modelID); v > 0 {
			return v
		}
	}
	return defaultEstimatedQuotaMicros(modelID)
}

func (s *Server) nextPendingQuotaOpID(userID int64) string {
	var seq uint64
	if s != nil {
		seq = s.pendingQuotaSeq.Add(1)
	}
	return fmt.Sprintf("quota_op_%d_%d", userID, seq)
}

func (s *Server) pendingQuotaEntryTTL() time.Duration {
	if s != nil && s.pendingQuotaTTL > 0 {
		return s.pendingQuotaTTL
	}
	return defaultPendingQuotaTTL
}

func (s *Server) localPendingQuotaSumLocked(userID int64, excludeOpID string, now time.Time) int64 {
	if s == nil || s.pendingQuotas == nil || userID <= 0 {
		return 0
	}
	ops := s.pendingQuotas[userID]
	if len(ops) == 0 {
		return 0
	}
	var sum int64
	for op, entry := range ops {
		if !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt) {
			delete(ops, op)
			if s.pendingQuotaOpMap != nil {
				delete(s.pendingQuotaOpMap, op)
			}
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
		delete(s.pendingQuotas, userID)
	}
	return sum
}

func (s *Server) getLocalPendingQuotaMicros(userID int64) int64 {
	if s == nil || userID <= 0 {
		return 0
	}
	now := time.Now()
	s.pendingQuotaMu.Lock()
	defer s.pendingQuotaMu.Unlock()
	return s.localPendingQuotaSumLocked(userID, "", now)
}

func (s *Server) trackPendingQuotaOp(userID int64, opID string) {
	if s == nil || userID <= 0 || strings.TrimSpace(opID) == "" {
		return
	}
	s.pendingQuotaMu.Lock()
	if s.pendingQuotaOpMap == nil {
		s.pendingQuotaOpMap = make(map[string]pendingQuotaOpEntry)
	}
	s.pendingQuotaOpMap[opID] = pendingQuotaOpEntry{userID: userID, hookOpID: opID}
	s.pendingQuotaMu.Unlock()
}

func (s *Server) untrackPendingQuotaOp(opID string) {
	if s == nil || strings.TrimSpace(opID) == "" {
		return
	}
	s.pendingQuotaMu.Lock()
	if s.pendingQuotaOpMap != nil {
		delete(s.pendingQuotaOpMap, opID)
	}
	s.pendingQuotaMu.Unlock()
}

func (s *Server) releaseLocalPendingQuota(userID int64, opID string) {
	if s == nil || userID <= 0 || strings.TrimSpace(opID) == "" {
		return
	}
	s.pendingQuotaMu.Lock()
	if s.pendingQuotas != nil {
		if ops := s.pendingQuotas[userID]; ops != nil {
			delete(ops, opID)
			if len(ops) == 0 {
				delete(s.pendingQuotas, userID)
			}
		}
	}
	if s.pendingQuotaOpMap != nil {
		delete(s.pendingQuotaOpMap, opID)
	}
	s.pendingQuotaMu.Unlock()
}

func (s *Server) releaseIfTaskAlreadyTerminal(taskID string) {
	if s == nil || s.store == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	latest, err := s.store.GetAiTask(taskID)
	if err != nil || latest == nil {
		return
	}
	st := strings.ToUpper(strings.TrimSpace(latest.Status))
	if st == "SUCCEEDED" || st == "FAILED" {
		s.releasePendingQuotaByOp(taskID)
	}
}

// rebindPendingQuotaOp 将异步任务提交前的临时预占键迁移至持久化 taskID，
// 交由 InstallAiTaskBillingObserver 在任务进入 SUCCEEDED/FAILED 终态时幂等释放。
func (s *Server) rebindPendingQuotaOp(userID int64, oldOpID, newTaskID string) bool {
	oldOp := strings.TrimSpace(oldOpID)
	newOp := strings.TrimSpace(newTaskID)
	if s == nil || userID <= 0 || oldOp == "" || newOp == "" {
		return false
	}
	if oldOp == newOp {
		s.releaseIfTaskAlreadyTerminal(newOp)
		return true
	}

	hookRebound := false
	if s.yuntuHook != nil {
		if rebinder, ok := s.yuntuHook.(yuntuQuotaRebinder); ok {
			hookRebound = rebinder.RebindQuota(userID, oldOp, newOp)
		}
	}

	rebound := false
	now := time.Now()
	s.pendingQuotaMu.Lock()
	if s.pendingQuotas != nil {
		if ops := s.pendingQuotas[userID]; ops != nil {
			if entry, exists := ops[oldOp]; exists {
				delete(ops, oldOp)
				if entry.expiresAt.IsZero() || now.Before(entry.expiresAt) {
					ops[newOp] = entry
					if s.pendingQuotaOpMap == nil {
						s.pendingQuotaOpMap = make(map[string]pendingQuotaOpEntry)
					}
					delete(s.pendingQuotaOpMap, oldOp)
					s.pendingQuotaOpMap[newOp] = pendingQuotaOpEntry{userID: userID, hookOpID: newOp}
					rebound = true
				} else {
					if s.pendingQuotaOpMap != nil {
						delete(s.pendingQuotaOpMap, oldOp)
					}
					if len(ops) == 0 {
						delete(s.pendingQuotas, userID)
					}
				}
			}
		}
	}
	if !rebound && s.pendingQuotaOpMap != nil {
		if entry, exists := s.pendingQuotaOpMap[oldOp]; exists && entry.userID == userID {
			delete(s.pendingQuotaOpMap, oldOp)
			nextHookOp := entry.hookOpID
			if hookRebound {
				nextHookOp = newOp
			}
			s.pendingQuotaOpMap[newOp] = pendingQuotaOpEntry{userID: userID, hookOpID: nextHookOp}
			rebound = true
		}
	}
	if !rebound && hookRebound {
		if s.pendingQuotaOpMap == nil {
			s.pendingQuotaOpMap = make(map[string]pendingQuotaOpEntry)
		}
		s.pendingQuotaOpMap[newOp] = pendingQuotaOpEntry{userID: userID, hookOpID: newOp}
		rebound = true
	}
	s.pendingQuotaMu.Unlock()

	if rebound {
		// 兜底防竞态：若并发刷新已在重绑定完成前将任务推进至终态，立即触发幂等释放，杜绝永久残留预占。
		s.releaseIfTaskAlreadyTerminal(newOp)
	}
	return rebound
}

// handoffPendingQuotaToAsyncTask 将异步未终态（PENDING/RUNNING）任务的临时预占迁移至持久化 taskID，
// 交由账务终态观察者幂等释放，并在重绑定后执行终态兜底检查以防观察者先于重绑定完成。
func (s *Server) handoffPendingQuotaToAsyncTask(userID int64, forcedSelfHostSiteID int64, quotaOpID string, task *model.AiTask) bool {
	if s == nil || task == nil || userID <= 0 || forcedSelfHostSiteID > 0 || strings.TrimSpace(quotaOpID) == "" {
		return false
	}
	st := strings.ToUpper(strings.TrimSpace(task.Status))
	taskID := strings.TrimSpace(task.TaskID)
	if (st != "PENDING" && st != "RUNNING") || taskID == "" {
		return false
	}
	if !s.rebindPendingQuotaOp(userID, quotaOpID, taskID) {
		return false
	}
	s.releaseIfTaskAlreadyTerminal(taskID)
	return true
}

func (s *Server) releasePendingQuotaByOp(opID string) {
	op := strings.TrimSpace(opID)
	if s == nil || op == "" {
		return
	}
	var entry pendingQuotaOpEntry
	s.pendingQuotaMu.Lock()
	if s.pendingQuotaOpMap != nil {
		entry = s.pendingQuotaOpMap[op]
		if entry.userID > 0 {
			if s.pendingQuotas != nil {
				if ops := s.pendingQuotas[entry.userID]; ops != nil {
					delete(ops, op)
					if len(ops) == 0 {
						delete(s.pendingQuotas, entry.userID)
					}
				}
			}
			delete(s.pendingQuotaOpMap, op)
		}
	}
	s.pendingQuotaMu.Unlock()
	if entry.userID > 0 && s.yuntuHook != nil {
		if reserver, ok := s.yuntuHook.(YuntuQuotaReserver); ok {
			hookOp := strings.TrimSpace(entry.hookOpID)
			if hookOp == "" {
				hookOp = op
			}
			_ = reserver.ReleaseQuota(context.Background(), entry.userID, hookOp)
		}
	}
}

// resolveRequestQuotaUser 解析当前操作用户；若已显式指定 uid > 0 但查库失败（且请求上下文无用户），
// 返回 errQuotaServiceUnavailable 实现 Fail-Closed，避免后台查库异常退化为免检放行。
func (s *Server) resolveRequestQuotaUser(r *http.Request, uid int64) (*model.User, error) {
	if r != nil {
		if u := getCurrentUser(r); u != nil {
			return u, nil
		}
	}
	if uid <= 0 {
		return nil, nil
	}
	if s == nil || s.store == nil {
		return nil, errQuotaServiceUnavailable
	}
	u, err := s.store.GetUserByID(uid)
	if err != nil || u == nil {
		return nil, errQuotaServiceUnavailable
	}
	return u, nil
}

func jdOwnerUserIDFromContext(ctx context.Context) int64 {
	subj := jdOwnerSubjectFromContext(ctx)
	if !strings.HasPrefix(subj, "user:") {
		return 0
	}
	uid, err := strconv.ParseInt(strings.TrimPrefix(subj, "user:"), 10, 64)
	if err != nil || uid <= 0 {
		return 0
	}
	return uid
}

// resolveUserFromOwnerSubject 从 ownerSubject（user:<uid>）解析操作用户；
// 系统无操作者时返回 (nil, nil)，明确指定 user:<uid> 但查库异常时 Fail-Closed 返回 errQuotaServiceUnavailable。
func (s *Server) resolveUserFromOwnerSubject(ownerSubject string) (*model.User, error) {
	subj := strings.TrimSpace(ownerSubject)
	if !strings.HasPrefix(subj, "user:") {
		return nil, nil
	}
	uid, err := strconv.ParseInt(strings.TrimPrefix(subj, "user:"), 10, 64)
	if err != nil || uid <= 0 {
		return nil, nil
	}
	if s == nil || s.store == nil {
		return nil, errQuotaServiceUnavailable
	}
	u, gErr := s.store.GetUserByID(uid)
	if gErr != nil || u == nil {
		return nil, errQuotaServiceUnavailable
	}
	return u, nil
}

// reserveActorAiQuotaForRequest 结合请求上下文或显式 uid 执行 Fail-Closed 额度门禁与原子预占。
func (s *Server) reserveActorAiQuotaForRequest(
	ctx context.Context,
	r *http.Request,
	uid int64,
	modelID string,
	preferredSiteID int64,
	excludeSiteIDs []int64,
	opID string,
) (int, string, int64, func()) {
	noop := func() {}
	if s == nil || s.yuntuHook == nil {
		return 0, "", 0, noop
	}
	user, err := s.resolveRequestQuotaUser(r, uid)
	if err != nil {
		return http.StatusServiceUnavailable, err.Error(), 0, noop
	}
	return s.reserveActorAiQuota(ctx, user, modelID, preferredSiteID, excludeSiteIDs, opID)
}

// reserveActorAiQuotaForOwnerSubject 依据上下文中的 ownerSubject 执行 Fail-Closed 额度门禁与原子预占。
func (s *Server) reserveActorAiQuotaForOwnerSubject(
	ctx context.Context,
	ownerSubject string,
	modelID string,
	preferredSiteID int64,
	excludeSiteIDs []int64,
	opID string,
) (int, string, int64, func()) {
	noop := func() {}
	if s == nil || s.yuntuHook == nil {
		return 0, "", 0, noop
	}
	user, err := s.resolveUserFromOwnerSubject(ownerSubject)
	if err != nil {
		return http.StatusServiceUnavailable, err.Error(), 0, noop
	}
	return s.reserveActorAiQuota(ctx, user, modelID, preferredSiteID, excludeSiteIDs, opID)
}

// checkActorAiQuotaAvailable 在执行调用前校验用户是否仍有可用 AI 积分（不做事前定额盲扣；实际用量由任务完成后统一结算）。
func (s *Server) checkActorAiQuotaAvailable(ctx context.Context, user *model.User, modelID string) (int, string) {
	code, msg, _ := s.checkActorAiQuotaAvailableForRoute(ctx, user, modelID, 0, nil)
	return code, msg
}

func (s *Server) isSelfHostRouteLiveForModel(ctx context.Context, modelID string, preferredSiteID int64, excludeSiteIDs []int64) (int64, bool) {
	if s == nil || s.store == nil || strings.TrimSpace(modelID) == "" {
		return 0, false
	}
	catalog, _ := s.store.ListAiModels()
	canon, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
	var aliases []string
	var prefs []int64
	if meta != nil {
		aliases = meta.Aliases
		prefs = meta.PreferredSiteIDs
	}
	sites, err := s.store.ListAiProviderSites(true)
	if err != nil {
		return 0, false
	}
	matched := aigateway.MatchSitesForModelWithPrefs(sites, canon, aliases, preferredSiteID, prefs)
	if len(excludeSiteIDs) > 0 && len(matched) > 0 {
		excluded := make(map[int64]bool, len(excludeSiteIDs))
		for _, id := range excludeSiteIDs {
			if id > 0 {
				excluded[id] = true
			}
		}
		if len(excluded) > 0 {
			filtered := make([]model.AiProviderSite, 0, len(matched))
			for _, st := range matched {
				if !excluded[st.ID] {
					filtered = append(filtered, st)
				}
			}
			if len(filtered) == 0 {
				return 0, false
			}
			matched = filtered
		}
	}
	if len(matched) == 0 || aigateway.ResolveProtocol(matched[0]) != "minimax_h3" {
		return 0, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	status, _, discovered := aigateway.ProbeSite(probeCtx, matched[0])
	cancel()
	if status != "ok" {
		return 0, false
	}
	if len(matched) > 1 && len(discovered) > 0 {
		covered := false
		for _, d := range discovered {
			if strings.EqualFold(strings.TrimSpace(d), strings.TrimSpace(canon)) {
				covered = true
				break
			}
		}
		if !covered {
			return 0, false
		}
	}
	return matched[0].ID, true
}

func (s *Server) checkActorAiQuotaAvailableForRoute(ctx context.Context, user *model.User, modelID string, preferredSiteID int64, excludeSiteIDs []int64) (int, string, int64) {
	if s == nil || user == nil || s.yuntuHook == nil {
		return 0, "", 0
	}
	if user.AiQuotaMicros < 0 {
		return 0, "", 0
	}
	if err := s.yuntuHook.SyncUserQuota(ctx, user); err != nil {
		return http.StatusForbidden, err.Error(), 0
	}
	used, reserved, ok := s.yuntuHook.GetUserQuotaSummary(ctx, user.ID)
	if !ok {
		return http.StatusServiceUnavailable, errQuotaServiceUnavailable.Error(), 0
	}
	localPending := s.getLocalPendingQuotaMicros(user.ID)
	if user.AiQuotaMicros-used-reserved-localPending <= 0 {
		if selfHostSiteID, liveSelfHost := s.isSelfHostRouteLiveForModel(ctx, modelID, preferredSiteID, excludeSiteIDs); liveSelfHost {
			return 0, "", selfHostSiteID
		}
		return http.StatusPaymentRequired, errQuotaInsufficient.Error(), 0
	}
	return 0, "", 0
}

// reserveActorAiQuota 统一执行 AI 算力额度门禁校验、Fail-Closed 拦截与并发原子预占，返回幂等释放闭包 release。
func (s *Server) reserveActorAiQuota(
	ctx context.Context,
	user *model.User,
	modelID string,
	preferredSiteID int64,
	excludeSiteIDs []int64,
	opID string,
) (statusCode int, errMsg string, forcedSelfHostSiteID int64, release func()) {
	noop := func() {}
	if s == nil || user == nil || s.yuntuHook == nil {
		return 0, "", 0, noop
	}
	if user.AiQuotaMicros < 0 {
		return 0, "", 0, noop
	}
	if err := s.yuntuHook.SyncUserQuota(ctx, user); err != nil {
		return http.StatusForbidden, err.Error(), 0, noop
	}

	op := strings.TrimSpace(opID)
	if op == "" {
		op = s.nextPendingQuotaOpID(user.ID)
	}
	estimatedMicros := s.estimateAiCallQuotaMicros(modelID)
	if estimatedMicros <= 0 {
		estimatedMicros = 100_000
	}

	// 若挂接了支持原子预占的扩展钩子（如 YuntuBridge），直接委托其原子预占，避免双重计数。
	if reserver, ok := s.yuntuHook.(YuntuQuotaReserver); ok {
		err := reserver.ReserveQuota(ctx, user, estimatedMicros, op, modelID)
		if err == nil {
			s.trackPendingQuotaOp(user.ID, op)
			var once sync.Once
			rel := func() {
				once.Do(func() {
					_ = reserver.ReleaseQuota(context.Background(), user.ID, op)
					s.untrackPendingQuotaOp(op)
				})
			}
			return 0, "", 0, rel
		}
		if errors.Is(err, errQuotaServiceUnavailable) {
			return http.StatusServiceUnavailable, errQuotaServiceUnavailable.Error(), 0, noop
		}
		if errors.Is(err, errQuotaInsufficient) {
			if selfHostSiteID, liveSelfHost := s.isSelfHostRouteLiveForModel(ctx, modelID, preferredSiteID, excludeSiteIDs); liveSelfHost {
				return 0, "", selfHostSiteID, noop
			}
			return http.StatusPaymentRequired, errQuotaInsufficient.Error(), 0, noop
		}
		return http.StatusServiceUnavailable, err.Error(), 0, noop
	}

	// 普通 YuntuSyncHook 按 userID 分片加锁执行「读账本 + 判定 + 登记预占」，
	// 既避免跨用户全局阻塞，又杜绝同用户高并发突刺超额透支。
	shard := &s.pendingQuotaUserLocks[pendingQuotaShardIndex(user.ID)]
	shard.Lock()
	used, reserved, summaryOK := s.yuntuHook.GetUserQuotaSummary(ctx, user.ID)
	if !summaryOK {
		shard.Unlock()
		return http.StatusServiceUnavailable, errQuotaServiceUnavailable.Error(), 0, noop
	}
	now := time.Now()
	ttl := s.pendingQuotaEntryTTL()
	s.pendingQuotaMu.Lock()
	localPending := s.localPendingQuotaSumLocked(user.ID, op, now)
	remaining := user.AiQuotaMicros - used - reserved - localPending
	if remaining <= 0 || ((localPending > 0 || reserved > 0) && remaining < estimatedMicros) {
		s.pendingQuotaMu.Unlock()
		shard.Unlock()
		if selfHostSiteID, liveSelfHost := s.isSelfHostRouteLiveForModel(ctx, modelID, preferredSiteID, excludeSiteIDs); liveSelfHost {
			return 0, "", selfHostSiteID, noop
		}
		return http.StatusPaymentRequired, errQuotaInsufficient.Error(), 0, noop
	}
	if s.pendingQuotas == nil {
		s.pendingQuotas = make(map[int64]map[string]pendingQuotaEntry)
	}
	if s.pendingQuotas[user.ID] == nil {
		s.pendingQuotas[user.ID] = make(map[string]pendingQuotaEntry)
	}
	s.pendingQuotas[user.ID][op] = pendingQuotaEntry{
		micros:    estimatedMicros,
		expiresAt: now.Add(ttl),
	}
	if s.pendingQuotaOpMap == nil {
		s.pendingQuotaOpMap = make(map[string]pendingQuotaOpEntry)
	}
	s.pendingQuotaOpMap[op] = pendingQuotaOpEntry{userID: user.ID, hookOpID: op}
	s.pendingQuotaMu.Unlock()
	shard.Unlock()

	var once sync.Once
	rel := func() {
		once.Do(func() {
			s.releaseLocalPendingQuota(user.ID, op)
		})
	}
	return 0, "", 0, rel
}

func (s *Server) nonSelfHostSiteIDs() []int64 {
	if s == nil || s.store == nil {
		return nil
	}
	sites, err := s.store.ListAiProviderSites(true)
	if err != nil {
		return nil
	}
	var ids []int64
	for _, st := range sites {
		if aigateway.ResolveProtocol(st) != "minimax_h3" {
			ids = append(ids, st.ID)
		}
	}
	return ids
}

func quotaErrorForCode(code int, msg string) error {
	switch code {
	case http.StatusPaymentRequired:
		return errQuotaInsufficient
	case http.StatusServiceUnavailable:
		return errQuotaServiceUnavailable
	default:
		return errors.New(msg)
	}
}

func quotaOrAiInvokeErrorStatus(err error) int {
	if errors.Is(err, errQuotaInsufficient) {
		return http.StatusPaymentRequired
	}
	if errors.Is(err, errQuotaServiceUnavailable) {
		return http.StatusServiceUnavailable
	}
	return aiInvokeErrorStatus(err)
}
