package aigateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type taskRefreshLockEntry struct {
	mu   sync.Mutex
	refs int
}

var (
	taskRefreshLocksMu sync.Mutex
	taskRefreshLocks   = make(map[string]*taskRefreshLockEntry)
)

func lockAiTaskRefresh(taskID string) func() {
	if strings.TrimSpace(taskID) == "" {
		return func() {}
	}
	taskRefreshLocksMu.Lock()
	entry, ok := taskRefreshLocks[taskID]
	if !ok {
		entry = &taskRefreshLockEntry{}
		taskRefreshLocks[taskID] = entry
	}
	entry.refs++
	taskRefreshLocksMu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		taskRefreshLocksMu.Lock()
		entry.refs--
		if entry.refs <= 0 {
			delete(taskRefreshLocks, taskID)
		}
		taskRefreshLocksMu.Unlock()
	}
}

// AcceptedTaskSaveError 表示上游已经受理，重新发起生成可能重复扣费。
type AcceptedTaskSaveError struct {
	taskID, upstreamID string
	cause              error
}

func (e *AcceptedTaskSaveError) Error() string {
	reference := "本地任务号 " + e.taskID
	if e.upstreamID != "" {
		reference += "，上游回执号 " + e.upstreamID
	}
	return "上游已受理，平台未能保存任务记录。请勿重复提交，请联系管理员核对并提供" + reference + "。"
}

func (e *AcceptedTaskSaveError) Unwrap() error { return e.cause }

func saveAcceptedTask(st *store.Store, task model.AiTask) error {
	if task.CreatedAt <= 0 {
		task.CreatedAt = time.Now().UnixMilli()
	}
	if err := st.SaveAiTask(task); err != nil {
		log.Printf("受理回执保存失败：本地任务 %s，上游回执 %q：%v", task.TaskID, task.UpstreamTaskID, err)
		return &AcceptedTaskSaveError{taskID: task.TaskID, upstreamID: task.UpstreamTaskID, cause: err}
	}
	return nil
}

// StartBackgroundPoller 启动后台异步任务轮询协程，自动追踪所有 RUNNING/PENDING 的绘图与视频任务
func StartBackgroundPoller(ctx context.Context, st *store.Store) {
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tasks, err := st.ListPendingAiTasks(20)
				if err != nil || len(tasks) == 0 {
					continue
				}
				now := time.Now().UnixMilli()
				for i := range tasks {
					t := tasks[i]
					if t.LastPolledAt > 0 && now-t.LastPolledAt < 3500 {
						continue
					}
					if _, err := RefreshAiTask(ctx, st, &t); err != nil && ctx.Err() == nil {
						log.Printf("轮询任务 %s 失败：%v", t.TaskID, err)
					}
				}
			}
		}
	}()
}

// RefreshAiTask 主动向对应上游站点查询一次最新任务状态并持久化更新
func RefreshAiTask(ctx context.Context, st *store.Store, task *model.AiTask) (*model.AiTask, error) {
	if task == nil || (task.Status != "PENDING" && task.Status != "RUNNING") {
		return task, nil
	}
	if strings.TrimSpace(task.UpstreamTaskID) == "" {
		return task, nil
	}
	unlock := lockAiTaskRefresh(task.TaskID)
	defer unlock()

	if st != nil && strings.TrimSpace(task.TaskID) != "" {
		if latest, gErr := st.GetAiTask(task.TaskID); gErr == nil && latest != nil {
			if latest.Status != "PENDING" && latest.Status != "RUNNING" {
				*task = *latest
				return task, nil
			}
			*task = *latest
		}
	}

	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		return task, err
	}
	siteMap := buildSiteSummaryMap(sites)
	site, ok := siteMap[task.SiteID]
	proto := ResolveProtocol(site)
	if !ok || (strings.TrimSpace(site.APIKey) == "" && proto != "minimax_h3") {
		return task, nil
	}

	pollURLs := buildCandidatePollURLs(task, site)
	next := *task
	next.PollCount++
	next.LastPolledAt = time.Now().UnixMilli()

	for _, ep := range pollURLs {
		if ctx.Err() != nil {
			return task, ctx.Err()
		}
		headers := map[string]string{}
		if k := strings.TrimSpace(site.APIKey); k != "" && !strings.EqualFold(k, "none") {
			if proto == "vidu" {
				headers["Authorization"] = "Token " + k
			} else {
				headers["Authorization"] = "Bearer " + k
			}
		}
		status, raw, callErr := doHTTPJSON(ctx, http.MethodGet, ep, headers, nil, 15*time.Second)
		if callErr != nil || status >= 500 {
			continue
		}
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			continue
		}
		parsed := decodeJSONMapUseNumber(raw)
		if parsed == nil {
			continue
		}
		next.PollURL = ep
		next.RawResponse = truncateString(string(raw), 8000)

		if next.Modality == "image" {
			applyImagePollResultWithSite(ctx, st, site, &next, parsed)
		} else {
			applyVideoPollResult(ctx, site, &next, parsed)
		}
		if next.Status == "SUCCEEDED" || next.Status == "FAILED" {
			nowMs := time.Now().UnixMilli()
			if next.CreatedAt > 1_000_000_000_000 && nowMs >= next.CreatedAt {
				next.DurationMs = nowMs - next.CreatedAt
			}
		}
		break
	}

	if err := st.SaveAiTask(next); err != nil {
		return task, fmt.Errorf("任务 %s 的轮询进度未能保存：%w", task.TaskID, err)
	}
	*task = next
	return task, nil
}

func buildCandidatePollURLs(task *model.AiTask, site model.AiProviderSite) []string {
	var urls []string
	if strings.TrimSpace(task.PollURL) != "" {
		urls = append(urls, strings.ReplaceAll(task.PollURL, "{taskId}", url.PathEscape(task.UpstreamTaskID)))
	}
	root := normalizeRootURL(site.BaseURL)
	if ResolveProtocol(site) == "minimax_h3" {
		if eff := resolveEffectiveSelfHostRoot(site.BaseURL, task.ModelID); eff != "" {
			root = eff
		}
	}
	tid := url.PathEscape(task.UpstreamTaskID)
	if task.Modality == "image" {
		urls = append(urls,
			root+"/v1/images/tasks/"+tid,
			root+"/v1/tasks/"+tid,
		)
	} else {
		family := VideoFamily(task.ModelID)
		switch family {
		case "sandai":
			urls = append(urls,
				root+"/v2/generations/"+tid,
				root+"/compatible/ark/api/v3/contents/generations/tasks/"+tid,
			)
		case "wan":
			urls = append(urls,
				root+"/api/v1/tasks/"+tid,
				root+"/qwen/api/v1/tasks/"+tid,
				root+"/wan/api/v1/tasks/"+tid,
				root+"/v2/videos/generations/"+tid,
			)
		case "minimax":
			urls = append(urls,
				root+"/v2/query/video_generation/"+tid,
				root+"/minimax/v2/query/video_generation/"+tid,
				root+"/v1/videos/"+tid,
				root+"/v2/videos/generations/"+tid,
			)
		case "seedance":
			urls = append(urls,
				root+"/api/v3/contents/generations/tasks/"+tid,
				root+"/seedance/v3/contents/generations/tasks/"+tid,
				root+"/v2/videos/generations/"+tid,
				root+"/v1/videos/"+tid,
			)
		default:
			urls = append(urls,
				root+"/v2/videos/generations/"+tid,
				root+"/v1/videos/"+tid,
			)
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func applyImagePollResult(st *store.Store, task *model.AiTask, parsed map[string]any) {
	applyImagePollResultWithSite(context.Background(), st, model.AiProviderSite{}, task, parsed)
}

func resolvePollImageBaseRoot(task *model.AiTask, site model.AiProviderSite) string {
	if task != nil && strings.TrimSpace(task.PollURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(task.PollURL)); err == nil && (pu.Scheme == "http" || pu.Scheme == "https") && pu.Host != "" {
			return pu.Scheme + "://" + pu.Host
		}
	}
	if strings.TrimSpace(site.BaseURL) != "" {
		modelID := ""
		if task != nil {
			modelID = task.ModelID
		}
		if ResolveProtocol(site) == "minimax_h3" {
			if eff := resolveEffectiveSelfHostRoot(site.BaseURL, modelID); eff != "" {
				return eff
			}
		}
		return normalizeRootURL(site.BaseURL)
	}
	return ""
}

func isSelfHostOrTunnelImageURL(raw string, site model.AiProviderSite) (needsPersist bool, parsedURL *url.URL, isRelative bool) {
	u := strings.TrimSpace(raw)
	if u == "" || strings.HasPrefix(u, "/api/open/v1/files/") {
		return false, nil, false
	}
	low := strings.ToLower(u)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		return true, nil, true
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Host == "" {
		return true, nil, true
	}
	host := strings.ToLower(pu.Hostname())
	if ResolveProtocol(site) == "minimax_h3" ||
		isLoopbackHost(host) ||
		host == "0.0.0.0" ||
		isAutoDLCloudHost(host) ||
		IsMiniMaxH3SelfHostBase(u) {
		return true, pu, false
	}
	return false, pu, false
}

func applyImagePollResultWithSite(ctx context.Context, st *store.Store, site model.AiProviderSite, task *model.AiTask, parsed map[string]any) {
	node := unwrapTaskNode(parsed)
	rawStatus := strings.ToUpper(firstNonEmptyString(node, "status", "task_status", "state"))
	if rawStatus == "" {
		rawStatus = strings.ToUpper(firstNonEmptyString(parsed, "status", "task_status", "state"))
	}

	_, urls, outErr := extractImageOutcomeContext(ctx, node, st.DataDir())
	if outErr != nil {
		task.Status = "FAILED"
		task.Progress = "0%"
		task.ResultURLs = nil
		task.ErrorMsg = "保存生成图片失败：" + outErr.Error()
		return
	}
	if len(urls) == 0 {
		_, urls, outErr = extractImageOutcomeContext(ctx, parsed, st.DataDir())
		if outErr != nil {
			task.Status = "FAILED"
			task.Progress = "0%"
			task.ResultURLs = nil
			task.ErrorMsg = "保存生成图片失败：" + outErr.Error()
			return
		}
	}
	if len(urls) > 0 {
		effectiveRoot := resolvePollImageBaseRoot(task, site)
		localized := make([]string, 0, len(urls))
		for _, rawURL := range urls {
			u := strings.TrimSpace(rawURL)
			needsPersist, parsedURL, isRel := isSelfHostOrTunnelImageURL(u, site)
			if !needsPersist {
				localized = append(localized, u)
				continue
			}
			fetchURL := u
			if isRel {
				if effectiveRoot == "" {
					task.Status = "FAILED"
					task.Progress = "0%"
					task.ResultURLs = nil
					task.ErrorMsg = fmt.Sprintf("自建图片返回相对路径 %q 但缺少有效站点根地址，无法拉取持久化", u)
					return
				}
				fetchURL = strings.TrimRight(effectiveRoot, "/") + "/" + strings.TrimLeft(u, "/")
			} else if parsedURL != nil && strings.EqualFold(parsedURL.Hostname(), "0.0.0.0") && effectiveRoot != "" {
				if effParsed, eErr := url.Parse(effectiveRoot); eErr == nil && effParsed.Host != "" {
					copied := *parsedURL
					copied.Scheme = effParsed.Scheme
					copied.Host = effParsed.Host
					fetchURL = copied.String()
				}
			}
			saved, dlErr := fetchSelfHostImageToOutputs(ctx, st.DataDir(), effectiveRoot, fetchURL, site.APIKey)
			if (dlErr != nil || strings.TrimSpace(saved) == "") && parsedURL != nil && isLoopbackHost(parsedURL.Hostname()) && effectiveRoot != "" {
				if effParsed, eErr := url.Parse(effectiveRoot); eErr == nil && effParsed.Host != "" && effParsed.Host != parsedURL.Host {
					copied := *parsedURL
					copied.Scheme = effParsed.Scheme
					copied.Host = effParsed.Host
					if retrySaved, retryErr := fetchSelfHostImageToOutputs(ctx, st.DataDir(), effectiveRoot, copied.String(), site.APIKey); retryErr == nil && strings.TrimSpace(retrySaved) != "" {
						saved = retrySaved
						dlErr = nil
					}
				}
			}
			if dlErr != nil || strings.TrimSpace(saved) == "" {
				if dlErr == nil {
					dlErr = errors.New("持久化后返回空地址")
				}
				task.Status = "FAILED"
				task.Progress = "0%"
				task.ResultURLs = nil
				task.ErrorMsg = fmt.Sprintf("拉取并持久化自建图片失败：%v", dlErr)
				return
			}
			localized = append(localized, saved)
		}
		if len(localized) == 0 {
			task.Status = "FAILED"
			task.Progress = "0%"
			task.ResultURLs = nil
			task.ErrorMsg = "未能生成有效图片地址"
			return
		}
		task.Status = "SUCCEEDED"
		task.Progress = "100%"
		task.ResultURLs = localized
		return
	}
	if isDoneStatus(rawStatus) {
		task.Status = "FAILED"
		task.Progress = "0%"
		task.ErrorMsg = "上游任务标记完成但未返回图片地址"
		return
	}
	if isFailedStatus(rawStatus) {
		task.Status = "FAILED"
		task.Progress = "0%"
		task.ErrorMsg = ExtractUpstreamError(node, nil, 500)
		return
	}
	task.Status = "RUNNING"
	if p := firstNonEmptyString(node, "progress"); p != "" {
		task.Progress = p
	}
}

func applyVideoPollResult(ctx context.Context, site model.AiProviderSite, task *model.AiTask, parsed map[string]any) {
	node := unwrapTaskNode(parsed)
	rawStatus := strings.ToUpper(firstNonEmptyString(node, "task_status", "status", "state"))
	if rawStatus == "" {
		rawStatus = strings.ToUpper(firstNonEmptyString(parsed, "task_status", "status", "state"))
	}

	videoURL := extractVideoResultURL(parsed, node)
	// MiniMax 官方 /v2/query/video_generation 若返回 file_id，再调 /v1/files/retrieve 换取 download_url
	if videoURL == "" && VideoFamily(task.ModelID) == "minimax" {
		if fileID := firstNonEmptyString(node, "file_id"); fileID != "" {
			videoURL = fetchMiniMaxFileURL(ctx, site, fileID)
		} else if fileID := firstNonEmptyString(parsed, "file_id"); fileID != "" {
			videoURL = fetchMiniMaxFileURL(ctx, site, fileID)
		}
	}

	if isFailedStatus(rawStatus) {
		task.Status = "FAILED"
		task.Progress = "0%"
		task.ErrorMsg = ExtractUpstreamError(node, nil, 500)
		return
	}
	if videoURL != "" {
		task.Status = "SUCCEEDED"
		task.Progress = "100%"
		task.ResultURLs = []string{videoURL}
		return
	}
	if isDoneStatus(rawStatus) {
		task.Progress = "95%"
		return
	}
	task.Status = "RUNNING"
	if p := firstNonEmptyString(node, "progress"); p != "" {
		task.Progress = p
	}
}

func fetchMiniMaxFileURL(ctx context.Context, site model.AiProviderSite, fileID string) string {
	ep := normalizeRootURL(site.BaseURL) + "/v1/files/retrieve?file_id=" + url.QueryEscape(fileID)
	status, raw, err := doHTTPJSON(ctx, http.MethodGet, ep, map[string]string{
		"Authorization": "Bearer " + site.APIKey,
	}, nil, 10*time.Second)
	if err != nil || status < 200 || status >= 300 {
		return ""
	}
	var res struct {
		File struct {
			DownloadURL string `json:"download_url"`
		} `json:"file"`
		DownloadURL string `json:"download_url"`
	}
	if json.Unmarshal(raw, &res) == nil {
		if res.File.DownloadURL != "" {
			return res.File.DownloadURL
		}
		return res.DownloadURL
	}
	return ""
}

func unwrapTaskNode(data map[string]any) map[string]any {
	for _, k := range []string{"task", "data", "output"} {
		if sub, ok := data[k].(map[string]any); ok {
			return sub
		}
	}
	return data
}

func extractVideoResultURL(roots ...map[string]any) string {
	for _, r := range roots {
		if r == nil {
			continue
		}
		if u := firstNonEmptyString(r, "video_url", "videoUrl", "url"); strings.HasPrefix(u, "http") {
			return u
		}
		if out, ok := r["output"].(map[string]any); ok {
			if u := firstNonEmptyString(out, "videoUrl", "video_url", "url"); strings.HasPrefix(u, "http") {
				return u
			}
		}
		if s, ok := r["output"].(string); ok && strings.HasPrefix(strings.TrimSpace(s), "http") {
			return strings.TrimSpace(s)
		}
		if content, ok := r["content"].(map[string]any); ok {
			if u := firstNonEmptyString(content, "video_url", "videoUrl", "url"); strings.HasPrefix(u, "http") {
				return u
			}
		}
		if vid, ok := r["video"].(map[string]any); ok {
			if u := firstNonEmptyString(vid, "url", "video_url"); strings.HasPrefix(u, "http") {
				return u
			}
		}
		if outputs, ok := r["outputs"].([]any); ok {
			for _, it := range outputs {
				if obj, ok := it.(map[string]any); ok {
					if u := firstNonEmptyString(obj, "url", "video_url"); strings.HasPrefix(u, "http") {
						return u
					}
				}
			}
		}
		if tr, ok := r["task_result"].(map[string]any); ok {
			if u := firstNonEmptyString(tr, "video_url", "url"); strings.HasPrefix(u, "http") {
				return u
			}
			if vids, ok := tr["videos"].([]any); ok && len(vids) > 0 {
				if v0, ok := vids[0].(map[string]any); ok {
					if u := firstNonEmptyString(v0, "url", "video_url"); strings.HasPrefix(u, "http") {
						return u
					}
				}
			}
		}
	}
	return ""
}

func isDoneStatus(s string) bool {
	switch s {
	case "SUCCESS", "SUCCEEDED", "COMPLETED", "FINISHED", "DONE", "SUCCEED":
		return true
	default:
		return false
	}
}

func isFailedStatus(s string) bool {
	switch s {
	case "FAIL", "FAILED", "FAILURE", "ERROR", "CANCELED", "CANCELLED":
		return true
	default:
		return false
	}
}
