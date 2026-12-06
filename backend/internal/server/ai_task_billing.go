package server

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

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
	})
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
	if user == nil || s.yuntuHook == nil {
		return 0, "", 0
	}
	if err := s.yuntuHook.SyncUserQuota(ctx, user); err != nil {
		return http.StatusForbidden, err.Error(), 0
	}
	used, reserved, ok := s.yuntuHook.GetUserQuotaSummary(ctx, user.ID)
	if !ok {
		return 0, "", 0
	}
	if user.AiQuotaMicros >= 0 && user.AiQuotaMicros-used-reserved <= 0 {
		if selfHostSiteID, liveSelfHost := s.isSelfHostRouteLiveForModel(ctx, modelID, preferredSiteID, excludeSiteIDs); liveSelfHost {
			return 0, "", selfHostSiteID
		}
		return http.StatusPaymentRequired, "当前 AI 可用额度不足（剩余 0.00 积分），请联系业务主管或平台超管补充额度", 0
	}
	return 0, "", 0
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
