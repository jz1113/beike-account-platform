package aigateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// MiniMaxH3LoraItem 描述云端 MiniMax-H3-Image 服务暴露的单个可用 LoRA 权重信息
type MiniMaxH3LoraItem struct {
	Alias         string  `json:"alias"`
	Filename      string  `json:"filename"`
	Path          string  `json:"path"`
	SizeMB        float64 `json:"sizeMb"`
	IsActive      bool    `json:"isActive"`
	Title         string  `json:"title,omitempty"`
	Badge         string  `json:"badge,omitempty"`
	Description   string  `json:"description,omitempty"`
	ExamplePrompt string  `json:"examplePrompt,omitempty"`
	CoverURL      string  `json:"coverUrl,omitempty"`
}

// MiniMaxH3LoraListResponse 描述 GET /loras 的标准化响应结构
type MiniMaxH3LoraListResponse struct {
	LoraRoot   string              `json:"loraRoot"`
	ActiveLora string              `json:"activeLora"`
	Loras      []MiniMaxH3LoraItem `json:"loras"`
}

// MergeUniqueModelIDs 合并并去重模型 ID（保留首次出现的大小写与顺序）
func MergeUniqueModelIDs(groups ...[]string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, g := range groups {
		for _, raw := range g {
			clean := strings.TrimSpace(raw)
			if clean == "" {
				continue
			}
			key := strings.ToLower(clean)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, clean)
		}
	}
	return out
}

func mergeUniqueModelIDs(groups ...[]string) []string {
	return MergeUniqueModelIDs(groups...)
}

func isQwenSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(lower, "qwen-image-2.1") ||
		strings.Contains(lower, "qwen-image-2-1") ||
		strings.Contains(lower, "qwen_image_21") ||
		strings.Contains(lower, "qwen21")
}

func isDefaultSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return lower == "minimax-h3-image" || lower == "minimaxai/minimax-h3-image" || isQwenSelfHostModel(lower)
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isAutoDLCloudHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return strings.HasSuffix(h, ".seetacloud.com") || h == "seetacloud.com" ||
		strings.HasSuffix(h, ".autodl.com") || h == "autodl.com" ||
		strings.HasSuffix(h, ".autodl.pro") || h == "autodl.pro"
}

func dialFirstLocalPort(ports ...string) string {
	for _, port := range ports {
		addr := "127.0.0.1:" + port
		conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return "http://" + addr
		}
	}
	return ""
}

// IsMiniMaxH3SelfHostBase 判断 BaseURL 是否为 AutoDL / 英伟达自建双模型推理 API 地址（:6006 / :6007 或 AutoDL 域名）
func IsMiniMaxH3SelfHostBase(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (port == "6006" || port == "16006" || port == "6007" || port == "16007") && isLoopbackHost(host) {
		return true
	}
	return isAutoDLCloudHost(host)
}

// resolveEffectiveSelfHostRoot 根据目标模型动态解析可用的英伟达自建推理根地址：
// - Qwen-Image-2.1-Turbo 优先走 QWEN_IMAGE_SELFHOST_URL 或本机 :16007/:6007 隧道
// - MiniMax-H3-Image 优先走 MINIMAX_H3_SELFHOST_URL 或本机 :16006/:6006 隧道
// - 自定义非标准地址（如测试/私有反代端口）原样直连，不劫持端口
func resolveEffectiveSelfHostRoot(baseURL, modelID string) string {
	isQwen := isQwenSelfHostModel(modelID)
	if isQwen {
		for _, envKey := range []string{"QWEN_IMAGE_SELFHOST_URL", "QWEN_IMAGE_BASE_URL"} {
			if envURL := strings.TrimSpace(os.Getenv(envKey)); envURL != "" {
				if root := normalizeRootURL(envURL); root != "" {
					return root
				}
			}
		}
	} else {
		if envURL := strings.TrimSpace(os.Getenv("MINIMAX_H3_SELFHOST_URL")); envURL != "" {
			if root := normalizeRootURL(envURL); root != "" {
				return root
			}
		}
	}

	root := normalizeRootURL(baseURL)
	baseU, baseErr := url.Parse(root)
	if baseErr == nil && isQwen {
		bHost := strings.ToLower(baseU.Hostname())
		bPort := baseU.Port()
		if isLoopbackHost(bHost) && (bPort == "6007" || bPort == "16007") {
			return root
		}
	}
	if baseErr == nil && !isQwen {
		bHost := strings.ToLower(baseU.Hostname())
		bPort := baseU.Port()
		// 若配置的是非标准自建测试/反代端口，原样直连不被其它默认环境变量劫持
		if bPort != "" && bPort != "6006" && bPort != "16006" && bPort != "6007" && bPort != "16007" && !isAutoDLCloudHost(bHost) {
			if strings.TrimSpace(os.Getenv("NVIDIA_SELFHOST_URL")) == "" {
				return root
			}
		}
	}

	if envURL := strings.TrimSpace(os.Getenv("NVIDIA_SELFHOST_URL")); envURL != "" {
		if envRoot := normalizeRootURL(envURL); envRoot != "" {
			if eu, eErr := url.Parse(envRoot); eErr == nil {
				eHost := strings.ToLower(eu.Hostname())
				ePort := eu.Port()
				if isQwen {
					// 防止 NVIDIA_SELFHOST_URL（通常指向 MiniMax-H3 的 :6006/:16006 或 AutoDL 主域名）劫持 Qwen :16007/:6007 端口探测
					if isLoopbackHost(eHost) && (ePort == "6007" || ePort == "16007") {
						return envRoot
					}
					if isAutoDLCloudHost(eHost) || (isLoopbackHost(eHost) && (ePort == "6006" || ePort == "16006")) {
						if local := dialFirstLocalPort("16007", "6007"); local != "" {
							return local
						}
						if isLoopbackHost(eHost) && (ePort == "6006" || ePort == "16006") {
							if root != "" && baseErr == nil && !isLoopbackHost(strings.ToLower(baseU.Hostname())) && !isAutoDLCloudHost(strings.ToLower(baseU.Hostname())) {
								return root
							}
							return "http://127.0.0.1:6007"
						}
					}
					return envRoot
				}
				if isLoopbackHost(eHost) && (ePort == "6006" || ePort == "16006") {
					return envRoot
				}
				if isAutoDLCloudHost(eHost) || (isLoopbackHost(eHost) && (ePort == "6007" || ePort == "16007")) {
					if local := dialFirstLocalPort("16006", "6006"); local != "" {
						return local
					}
					if isLoopbackHost(eHost) && (ePort == "6007" || ePort == "16007") {
						if root != "" && baseErr == nil && !isLoopbackHost(strings.ToLower(baseU.Hostname())) && !isAutoDLCloudHost(strings.ToLower(baseU.Hostname())) {
							return root
						}
						return "http://127.0.0.1:6006"
					}
				}
				return envRoot
			}
		}
	}

	if baseErr != nil {
		return root
	}
	host := strings.ToLower(baseU.Hostname())
	port := baseU.Port()
	if isQwen {
		if isLoopbackHost(host) && (port == "6007" || port == "16007") {
			return root
		}
		if isAutoDLCloudHost(host) || (isLoopbackHost(host) && (port == "6006" || port == "16006")) {
			if local := dialFirstLocalPort("16007", "6007"); local != "" {
				return local
			}
		}
		return root
	}
	if isLoopbackHost(host) && (port == "6006" || port == "16006") {
		return root
	}
	if isAutoDLCloudHost(host) || (isLoopbackHost(host) && (port == "6007" || port == "16007")) {
		if local := dialFirstLocalPort("16006", "6006"); local != "" {
			return local
		}
	}
	return root
}

// resolveEffectiveH3Root 动态解析可用的自建 MiniMax-H3-Image 服务根地址（兼容既有调用）
func resolveEffectiveH3Root(baseURL string) string {
	return resolveEffectiveSelfHostRoot(baseURL, "minimax-h3-image")
}

// IsMiniMaxH3SelfHostSite 判断站点是否走英伟达自建推理协议（含历史 minimax_h3 标识）
func IsMiniMaxH3SelfHostSite(site model.AiProviderSite) bool {
	mode := strings.ToLower(strings.TrimSpace(site.ProtocolMode))
	if mode == "minimax_h3" || mode == "minimax-h3-selfhost" || mode == "nvidia_selfhost" || mode == "nvidia-selfhost" {
		return true
	}
	return (mode == "" || mode == "auto") && IsMiniMaxH3SelfHostBase(site.BaseURL)
}

func applyOptionalH3Auth(req *http.Request, apiKey string) {
	k := strings.TrimSpace(apiKey)
	low := strings.ToLower(k)
	if k != "" && !strings.EqualFold(k, "none") && !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		req.Header.Set("Authorization", "Bearer "+k)
	}
}

type selfHostEndpointProbe struct {
	root        string
	ok          bool
	status      string
	errMsg      string
	gpu         string
	models      []string
	loraAliases []string
}

func inferSelfHostModelIDsFromRaw(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	low := strings.ToLower(s)
	if low == "dall-e-3" || low == "dall-e-2" {
		return nil
	}
	if isQwenSelfHostModel(low) {
		return []string{"qwen-image-2.1-turbo"}
	}
	if strings.Contains(low, "minimax-h3-image") || strings.Contains(low, "minimax_h3") || strings.Contains(low, "minimaxai/minimax-h3-image") {
		return []string{"minimax-h3-image"}
	}
	return []string{s}
}

func probeSingleSelfHostEndpoint(ctx context.Context, client *http.Client, root, apiKey string) selfHostEndpointProbe {
	res := selfHostEndpointProbe{root: root}

	// 1. 优先探测新版 OpenAI 标准接口 GET /v1/models
	var v1Models []string
	var v1Reachable bool
	if mReq, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/v1/models", nil); err == nil {
		applyOptionalH3Auth(mReq, apiKey)
		if mResp, mErr := client.Do(mReq); mErr == nil {
			mRaw, _ := io.ReadAll(io.LimitReader(mResp.Body, 512<<10))
			_ = mResp.Body.Close()
			if mResp.StatusCode == http.StatusUnauthorized || mResp.StatusCode == http.StatusForbidden {
				res.status = "error"
				res.errMsg = fmt.Sprintf("鉴权失败 (HTTP %d)", mResp.StatusCode)
				return res
			}
			if mResp.StatusCode >= 200 && mResp.StatusCode < 300 {
				v1Reachable = true
				var parsed struct {
					Data []struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				if json.Unmarshal(mRaw, &parsed) == nil {
					for _, item := range parsed.Data {
						v1Models = MergeUniqueModelIDs(v1Models, inferSelfHostModelIDsFromRaw(item.ID))
					}
				}
			}
		}
	}

	// 2. 探测 GET /health 获取 GPU 型号与运行态底模信息
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/health", nil)
	if err != nil {
		res.status = "error"
		res.errMsg = err.Error()
		return res
	}
	applyOptionalH3Auth(req, apiKey)
	resp, err := client.Do(req)
	if err != nil {
		if v1Reachable {
			res.ok = true
			res.status = "ok"
			res.models = v1Models
			return res
		}
		res.status = "error"
		if IsMiniMaxH3SelfHostBase(root) && strings.Contains(strings.ToLower(err.Error()), "connection refused") {
			res.errMsg = "连接英伟达自建推理服务失败（本机 6006/6007 端口未监听，请先开启 AutoDL SSH 隧道；若暂不使用自建 GPU，关闭此渠道即可自动走聚合网关）: " + err.Error()
		} else {
			res.errMsg = "连接英伟达自建推理服务失败: " + err.Error()
		}
		return res
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		res.status = "error"
		res.errMsg = fmt.Sprintf("鉴权失败 (HTTP %d)", resp.StatusCode)
		return res
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if v1Reachable {
			res.ok = true
			res.status = "ok"
			res.models = v1Models
			return res
		}
		res.status = "error"
		res.errMsg = fmt.Sprintf("健康检查返回 HTTP %d: %s", resp.StatusCode, truncateString(string(raw), 180))
		return res
	}

	var health struct {
		Status          string   `json:"status"`
		Model           string   `json:"model"`
		Backend         string   `json:"backend"`
		H3Mode          string   `json:"h3_mode"`
		ActiveLora      string   `json:"active_lora"`
		ActiveLoraScale *float64 `json:"active_lora_scale"`
		GPU             string   `json:"gpu"`
	}
	_ = json.Unmarshal(raw, &health)
	if health.Status != "" && !strings.EqualFold(health.Status, "ok") {
		res.status = "warn"
		res.errMsg = "服务返回非 ok 状态: " + health.Status
		return res
	}
	res.ok = true
	res.status = "ok"
	res.gpu = strings.TrimSpace(health.GPU)

	models := v1Models
	if len(models) == 0 {
		for _, hint := range []string{health.Model, health.Backend, health.H3Mode} {
			if inferred := inferSelfHostModelIDsFromRaw(hint); len(inferred) > 0 {
				models = MergeUniqueModelIDs(models, inferred)
			}
		}
	}
	if len(models) == 0 {
		models = []string{"minimax-h3-image"}
	}
	res.models = models

	// 仅在非纯 Qwen 端点时顺带查询 /loras
	isPureQwen := len(models) == 1 && isQwenSelfHostModel(models[0])
	if !isPureQwen {
		if lorasResp, lErr := FetchMiniMaxH3Loras(ctx, root, apiKey); lErr == nil {
			for _, item := range lorasResp.Loras {
				if item.Alias != "" {
					res.loraAliases = append(res.loraAliases, item.Alias)
				}
			}
		}
	}
	return res
}

// ProbeMiniMaxH3Site 无计费探测英伟达自建双模型服务（自动覆盖 /v1/models、/health、/loras 以及双端口 :6006/:6007）
func ProbeMiniMaxH3Site(ctx context.Context, baseURL, apiKey string) (string, string, []string) {
	primary := resolveEffectiveH3Root(baseURL)
	if primary == "" {
		return "error", "站点 Base URL 为空", nil
	}

	roots := []string{primary}
	if IsMiniMaxH3SelfHostBase(baseURL) {
		for _, candidate := range []string{
			dialFirstLocalPort("16006", "6006"),
			dialFirstLocalPort("16007", "6007"),
		} {
			if candidate != "" && !containsStringFold(roots, candidate) {
				roots = append(roots, candidate)
			}
		}
	}

	client := &http.Client{Timeout: 12 * time.Second, Transport: sharedGatewayTransport}
	var (
		anyOK       bool
		firstErrMsg string
		firstWarn   string
		gpuNames    []string
		models      []string
		loraAliases []string
	)
	for _, root := range roots {
		r := probeSingleSelfHostEndpoint(ctx, client, root, apiKey)
		if r.ok {
			anyOK = true
			if r.gpu != "" && !containsStringFold(gpuNames, r.gpu) {
				gpuNames = append(gpuNames, r.gpu)
			}
			models = MergeUniqueModelIDs(models, r.models)
			loraAliases = MergeUniqueModelIDs(loraAliases, r.loraAliases)
		} else if r.status == "warn" && firstWarn == "" {
			firstWarn = r.errMsg
		} else if firstErrMsg == "" {
			firstErrMsg = r.errMsg
		}
	}

	if !anyOK {
		if firstWarn != "" {
			return "warn", firstWarn, nil
		}
		if firstErrMsg == "" {
			firstErrMsg = "英伟达自建推理服务未连通"
		}
		return "error", firstErrMsg, nil
	}

	msg := "连通正常"
	if len(gpuNames) > 0 {
		msg += " · " + strings.Join(gpuNames, " / ")
	}
	if len(models) > 0 {
		msg += " · 在线模型: " + strings.Join(models, ", ")
	}
	if len(loraAliases) > 0 {
		msg += fmt.Sprintf(" · 可用 LoRA(%d): %s", len(loraAliases), strings.Join(loraAliases, ", "))
	}
	return "ok", msg, models
}

func containsStringFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

// FetchMiniMaxH3RuntimeStatus 探测自建 MiniMax-H3-Image 服务的 /tasks/status（步进监控接口），
// 若远端尚未升级则自动降级读取 /health，返回统一的节点实时状态与增量日志事件。
func FetchMiniMaxH3RuntimeStatus(ctx context.Context, baseURL, apiKey string) (*model.CloudGpuNodeStatus, []model.CloudGpuLogEntry, error) {
	root := resolveEffectiveH3Root(baseURL)
	if root == "" {
		return nil, nil, errors.New("MiniMax-H3 服务地址为空")
	}
	client := &http.Client{Timeout: 1800 * time.Millisecond, Transport: sharedGatewayTransport}
	now := time.Now().UnixMilli()

	// 1. 优先尝试新版步进状态接口 GET /tasks/status
	statusReq, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/tasks/status", nil)
	if err != nil {
		return nil, nil, err
	}
	applyOptionalH3Auth(statusReq, apiKey)
	if resp, sErr := client.Do(statusReq); sErr == nil {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var parsed struct {
				Status       string  `json:"status"`
				GPU          string  `json:"gpu"`
				VramMode     string  `json:"vram_mode"`
				ActiveLora   string  `json:"active_lora"`
				QueuedJobs   int     `json:"queued_jobs"`
				TotalVramMiB float64 `json:"total_vram_mib"`
				CurVramMiB   float64 `json:"current_vram_mib"`
				PeakVramMiB  float64 `json:"peak_vram_mib"`
				LastPeakMiB  float64 `json:"last_peak_vram_mib"`
				GpuUtilPct   float64 `json:"gpu_util_pct"`
				TempC        float64 `json:"temp_c"`
				PowerW       float64 `json:"power_w"`
				ActiveBatch  *struct {
					BatchID     string  `json:"batch_id"`
					Kind        string  `json:"kind"`
					BatchSize   int     `json:"batch_size"`
					Canvas      string  `json:"canvas"`
					Stage       string  `json:"stage"`
					StepCurrent int     `json:"step_current"`
					StepTotal   int     `json:"step_total"`
					ElapsedSec  float64 `json:"elapsed_sec"`
					EtaSec      float64 `json:"eta_sec"`
					ActiveLora  string  `json:"active_lora"`
				} `json:"active_batch"`
				Stats  map[string]any `json:"stats"`
				Events []struct {
					Seq     int64          `json:"seq"`
					Ts      float64        `json:"ts"`
					Level   string         `json:"level"`
					Stage   string         `json:"stage"`
					Message string         `json:"message"`
					Meta    map[string]any `json:"meta"`
				} `json:"events"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				nodeStatus := "idle"
				var active *model.CloudGpuActiveBatch
				if parsed.ActiveBatch != nil && parsed.ActiveBatch.Stage != "" && parsed.ActiveBatch.Stage != "idle" {
					nodeStatus = "running"
					active = &model.CloudGpuActiveBatch{
						BatchID:     parsed.ActiveBatch.BatchID,
						Kind:        parsed.ActiveBatch.Kind,
						BatchSize:   parsed.ActiveBatch.BatchSize,
						Canvas:      parsed.ActiveBatch.Canvas,
						Stage:       parsed.ActiveBatch.Stage,
						StepCurrent: parsed.ActiveBatch.StepCurrent,
						StepTotal:   parsed.ActiveBatch.StepTotal,
						ElapsedSec:  parsed.ActiveBatch.ElapsedSec,
						EtaSec:      parsed.ActiveBatch.EtaSec,
						ActiveLora:  parsed.ActiveBatch.ActiveLora,
					}
				} else if parsed.QueuedJobs > 0 {
					nodeStatus = "running"
				}
				peak := parsed.PeakVramMiB
				if parsed.LastPeakMiB > peak {
					peak = parsed.LastPeakMiB
				}
				node := &model.CloudGpuNodeStatus{
					NodeID:       "autodl-5090",
					NodeName:     "AutoDL RTX 5090 自建云卡",
					GpuName:      parsed.GPU,
					Endpoint:     root,
					Status:       nodeStatus,
					Online:       true,
					VramUsedMiB:  parsed.CurVramMiB,
					VramTotalMiB: parsed.TotalVramMiB,
					PeakVramMiB:  peak,
					GpuUtilPct:   parsed.GpuUtilPct,
					TempC:        parsed.TempC,
					PowerW:       parsed.PowerW,
					QueuedJobs:   parsed.QueuedJobs,
					ActiveBatch:  active,
					Stats:        parsed.Stats,
					SourceMode:   "direct_pull",
					HeartbeatAt:  now,
					UpdatedAt:    now,
				}
				logs := make([]model.CloudGpuLogEntry, 0, len(parsed.Events))
				for _, ev := range parsed.Events {
					tsMs := now
					if ev.Ts > 1_000_000_000 {
						tsMs = int64(ev.Ts * 1000)
					}
					logs = append(logs, model.CloudGpuLogEntry{
						NodeID:    "autodl-5090",
						Source:    "cloud_gpu",
						Level:     strings.ToUpper(strings.TrimSpace(ev.Level)),
						Stage:     ev.Stage,
						Message:   ev.Message,
						Meta:      ev.Meta,
						CreatedAt: tsMs,
					})
				}
				return node, logs, nil
			}
		}
	}

	// 2. 降级兼容旧版仅支持 /health 的服务端
	hReq, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/health", nil)
	if err != nil {
		return nil, nil, err
	}
	applyOptionalH3Auth(hReq, apiKey)
	hResp, err := client.Do(hReq)
	if err != nil {
		return nil, nil, err
	}
	defer hResp.Body.Close()
	hRaw, _ := io.ReadAll(io.LimitReader(hResp.Body, 512<<10))
	if hResp.StatusCode < 200 || hResp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("云卡 /health 返回 HTTP %d", hResp.StatusCode)
	}
	var h struct {
		Status       string  `json:"status"`
		GPU          string  `json:"gpu"`
		VramMode     string  `json:"vram_mode"`
		ActiveLora   string  `json:"active_lora"`
		TotalVramMiB float64 `json:"total_vram_mib"`
		CurVramMiB   float64 `json:"current_vram_mib"`
		PeakVramMiB  float64 `json:"peak_vram_mib"`
		LastPeakMiB  float64 `json:"last_peak_vram_mib"`
		QueuedJobs   int     `json:"queued_jobs"`
	}
	if err := json.Unmarshal(hRaw, &h); err != nil {
		return nil, nil, err
	}
	peak := h.PeakVramMiB
	if h.LastPeakMiB > peak {
		peak = h.LastPeakMiB
	}
	nodeStatus := "idle"
	if h.CurVramMiB > 5000 || h.QueuedJobs > 0 {
		nodeStatus = "running"
	}
	return &model.CloudGpuNodeStatus{
		NodeID:       "autodl-5090",
		NodeName:     "AutoDL RTX 5090 自建云卡",
		GpuName:      h.GPU,
		Endpoint:     root,
		Status:       nodeStatus,
		Online:       true,
		VramUsedMiB:  h.CurVramMiB,
		VramTotalMiB: h.TotalVramMiB,
		PeakVramMiB:  peak,
		QueuedJobs:   h.QueuedJobs,
		Stats: map[string]any{
			"vramMode":   h.VramMode,
			"activeLora": h.ActiveLora,
		},
		SourceMode:  "direct_pull",
		HeartbeatAt: now,
		UpdatedAt:   now,
	}, nil, nil
}

// FetchMiniMaxH3Loras 查询云端 /root/autodl-tmp/loras/ 目录下已安装的全部 LoRA
func FetchMiniMaxH3Loras(ctx context.Context, baseURL, apiKey string) (*MiniMaxH3LoraListResponse, error) {
	root := resolveEffectiveH3Root(baseURL)
	if root == "" {
		return nil, errors.New("MiniMax-H3 服务地址为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/loras", nil)
	if err != nil {
		return nil, err
	}
	applyOptionalH3Auth(req, apiKey)
	resp, err := (&http.Client{Timeout: 12 * time.Second, Transport: sharedGatewayTransport}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("查询 LoRA 列表失败 (HTTP %d): %s", resp.StatusCode, truncateString(string(raw), 240))
	}
	var parsed struct {
		LoraRoot   string `json:"lora_root"`
		ActiveLora string `json:"active_lora"`
		Loras      []struct {
			Alias            string  `json:"alias"`
			Filename         string  `json:"filename"`
			Path             string  `json:"path"`
			SizeMB           float64 `json:"size_mb"`
			IsActive         bool    `json:"is_active"`
			Title            string  `json:"title"`
			Badge            string  `json:"badge"`
			Description      string  `json:"description"`
			ExamplePrompt    string  `json:"example_prompt"`
			ExamplePromptCam string  `json:"examplePrompt"`
			CoverURL         string  `json:"cover_url"`
			CoverURLCam      string  `json:"coverUrl"`
		} `json:"loras"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析 LoRA 列表响应失败: %w", err)
	}
	out := &MiniMaxH3LoraListResponse{
		LoraRoot:   parsed.LoraRoot,
		ActiveLora: parsed.ActiveLora,
		Loras:      make([]MiniMaxH3LoraItem, 0, len(parsed.Loras)),
	}
	for _, item := range parsed.Loras {
		ex := strings.TrimSpace(item.ExamplePrompt)
		if ex == "" {
			ex = strings.TrimSpace(item.ExamplePromptCam)
		}
		cover := strings.TrimSpace(item.CoverURL)
		if cover == "" {
			cover = strings.TrimSpace(item.CoverURLCam)
		}
		out.Loras = append(out.Loras, MiniMaxH3LoraItem{
			Alias:         item.Alias,
			Filename:      item.Filename,
			Path:          item.Path,
			SizeMB:        item.SizeMB,
			IsActive:      item.IsActive,
			Title:         strings.TrimSpace(item.Title),
			Badge:         strings.TrimSpace(item.Badge),
			Description:   strings.TrimSpace(item.Description),
			ExamplePrompt: ex,
			CoverURL:      cover,
		})
	}
	return out, nil
}

// ResolveMiniMaxH3Dimensions 根据画幅比例、分辨率档位或自定义尺寸计算 64 倍数宽高与可选最小面积
func ResolveMiniMaxH3Dimensions(aspect, resolution, customSize string, explicitMinArea *int) (int, int, *int) {
	round64 := func(v int64) int {
		if v < 512 {
			return 512
		}
		if v > 4096 {
			return 4096
		}
		r := ((v + 32) / 64) * 64
		if r < 512 {
			return 512
		}
		if r > 4096 {
			return 4096
		}
		return int(r)
	}

	if wStr, hStr, ok := strings.Cut(strings.ToLower(strings.TrimSpace(customSize)), "x"); ok {
		w, errW := strconv.ParseInt(strings.TrimSpace(wStr), 10, 64)
		h, errH := strconv.ParseInt(strings.TrimSpace(hStr), 10, 64)
		if errW == nil && errH == nil && w >= 256 && h >= 256 && w <= 4096 && h <= 4096 {
			return round64(w), round64(h), explicitMinArea
		}
	}

	tier := strings.ToUpper(strings.TrimSpace(resolution))
	if tier == "" {
		tier = "2K"
	}
	asp := strings.TrimSpace(aspect)
	if asp == "" || asp == "auto" || asp == "smart" {
		asp = "1:1"
	}

	table := map[string]map[string][2]int{
		"1K": {
			"1:1":  {1024, 1024},
			"3:4":  {896, 1152},
			"4:3":  {1152, 896},
			"16:9": {1344, 768},
			"9:16": {768, 1344},
			"3:2":  {1216, 832},
			"2:3":  {832, 1216},
			"21:9": {1536, 640},
		},
		"2K": {
			"1:1":  {1536, 1536},
			"3:4":  {1344, 1792},
			"4:3":  {1792, 1344},
			"16:9": {2048, 1152},
			"9:16": {1152, 2048},
			"3:2":  {1792, 1216},
			"2:3":  {1216, 1792},
			"21:9": {2304, 960},
		},
		"4K": {
			"1:1":  {2880, 2880},
			"3:4":  {2400, 3200},
			"4:3":  {3200, 2400},
			"16:9": {2688, 1536},
			"9:16": {1536, 2688},
			"3:2":  {2432, 1600},
			"2:3":  {1600, 2432},
			"21:9": {3072, 1280},
		},
	}

	var minArea *int
	if explicitMinArea != nil && *explicitMinArea > 0 {
		v := *explicitMinArea
		minArea = &v
	} else if tier == "1K" {
		v := 1048576
		minArea = &v
	}

	if tierMap, ok := table[tier]; ok {
		if pair, ok := tierMap[asp]; ok {
			return pair[0], pair[1], minArea
		}
		return tierMap["1:1"][0], tierMap["1:1"][1], minArea
	}
	if pair, ok := table["2K"][asp]; ok {
		return pair[0], pair[1], minArea
	}
	return 1536, 1536, minArea
}

var h3PictureMentionRe = regexp.MustCompile(`(?i)(?:@?(?:图片|图|image)\s*(\d+))`)

// HasImageIndexMention 判断提示词中是否包含多图序号引用（@图1 / @图片1 / @image1 / <Picture 1>）。
func HasImageIndexMention(prompt string) bool {
	if strings.TrimSpace(prompt) == "" {
		return false
	}
	return strings.Contains(prompt, "<Picture") || h3PictureMentionRe.MatchString(prompt)
}

// NormalizeMiniMaxH3EditPrompt 将 @图片N / @图N / 图片N 归一化为 <Picture N>，并确保参考图有效指代
func NormalizeMiniMaxH3EditPrompt(prompt string, refCount int) string {
	trimmed := strings.TrimSpace(prompt)
	if refCount <= 0 {
		return trimmed
	}
	converted := h3PictureMentionRe.ReplaceAllStringFunc(trimmed, func(m string) string {
		sub := h3PictureMentionRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		idx, err := strconv.Atoi(sub[1])
		if err != nil || idx < 1 || idx > refCount {
			return m
		}
		return fmt.Sprintf("<Picture %d>", idx)
	})
	if !strings.Contains(converted, "<Picture ") {
		tags := make([]string, 0, refCount)
		for i := 1; i <= refCount; i++ {
			tags = append(tags, fmt.Sprintf("<Picture %d>", i))
		}
		if converted == "" {
			return strings.Join(tags, " ")
		}
		return strings.Join(tags, " ") + " " + converted
	}
	return converted
}

func resolveH3LoraScale(scale *float64) float64 {
	if scale == nil {
		return 1.0
	}
	v := *scale
	if v < 0 {
		return 0
	}
	if v > 2.0 {
		return 2.0
	}
	return v
}

func resolveH3Seed(seed *int64) int64 {
	if seed != nil && *seed >= 0 {
		return *seed
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err == nil {
		return int64(binary.BigEndian.Uint32(b[:]) & 0x7fffffff)
	}
	return 42
}

func parseH3ErrorBody(status int, raw []byte) string {
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) == nil && parsed != nil {
		if detailList, ok := parsed["detail"].([]any); ok && len(detailList) > 0 {
			msgs := make([]string, 0, len(detailList))
			for _, item := range detailList {
				if obj, ok := item.(map[string]any); ok {
					if msg, ok := obj["msg"].(string); ok && msg != "" {
						msgs = append(msgs, msg)
					}
				}
			}
			if len(msgs) > 0 {
				return strings.Join(msgs, "; ")
			}
		}
		if detailStr, ok := parsed["detail"].(string); ok && detailStr != "" {
			return detailStr
		}
		if msg := ExtractUpstreamError(parsed, raw, status); msg != "" {
			return msg
		}
	}
	return fmt.Sprintf("HTTP %d: %s", status, truncateString(string(raw), 240))
}

// loadH3RefImageBytes 读取本地或远端参考图字节流，供 /edit multipart 上传
func loadH3RefImageBytes(ctx context.Context, dataDir, ref string) ([]byte, string, error) {
	s := strings.TrimSpace(ref)
	if strings.HasPrefix(s, "data:") {
		head, body, ok := strings.Cut(s, ",")
		if !ok {
			return nil, "", errors.New("无效的 DataURL 图片")
		}
		raw, err := base64.StdEncoding.DecodeString(body)
		if err != nil || len(raw) == 0 {
			return nil, "", errors.New("解码参考图 Base64 失败")
		}
		mime := "image/png"
		if strings.Contains(head, "jpeg") || strings.Contains(head, "jpg") {
			mime = "image/jpeg"
		} else if strings.Contains(head, "webp") {
			mime = "image/webp"
		}
		return raw, mime, nil
	}
	if strings.HasPrefix(s, "/api/open/v1/files/") && dataDir != "" {
		name := filepath.Base(strings.TrimPrefix(s, "/api/open/v1/files/"))
		raw, err := os.ReadFile(filepath.Join(dataDir, "ai-outputs", name))
		if err != nil {
			return nil, "", fmt.Errorf("读取站内生成图片失败: %w", err)
		}
		return raw, http.DetectContentType(raw), nil
	}
	if strings.HasPrefix(s, "/api/jd/files/") && dataDir != "" {
		rel := strings.TrimPrefix(s, "/api/jd/files/")
		if idx := strings.IndexByte(rel, '?'); idx >= 0 {
			rel = rel[:idx]
		}
		jdRoot := filepath.Clean(filepath.Join(dataDir, "jd"))
		full := filepath.Clean(filepath.Join(jdRoot, filepath.FromSlash(rel)))
		if strings.HasPrefix(full, jdRoot+string(filepath.Separator)) {
			raw, err := os.ReadFile(full)
			if err != nil {
				return nil, "", fmt.Errorf("读取京东参考图片失败: %w", err)
			}
			return raw, http.DetectContentType(raw), nil
		}
	}
	if strings.HasPrefix(s, "/api/jd/graphic/sku-files/") && dataDir != "" {
		rel := strings.TrimPrefix(s, "/api/jd/graphic/sku-files/")
		if idx := strings.IndexByte(rel, '?'); idx >= 0 {
			rel = rel[:idx]
		}
		skuRoot := filepath.Clean(filepath.Join(dataDir, "jd_sku_pool"))
		full := filepath.Clean(filepath.Join(skuRoot, filepath.FromSlash(rel)))
		if strings.HasPrefix(full, skuRoot+string(filepath.Separator)) {
			raw, err := os.ReadFile(full)
			if err != nil && strings.HasSuffix(strings.ToLower(full), ".png") {
				raw, err = os.ReadFile(full[:len(full)-4] + ".jpg")
			}
			if err != nil {
				return nil, "", fmt.Errorf("读取京东商品池图片失败: %w", err)
			}
			return raw, http.DetectContentType(raw), nil
		}
	}
	assetLibDir := strings.TrimSpace(os.Getenv("JD_SEED_ASSET_LIB_DIR"))
	if assetLibDir == "" {
		assetLibDir = "/Volumes/H/运动户外_实拍资产库"
	}
	if assetBase := filepath.Clean(assetLibDir); strings.HasPrefix(filepath.Clean(s), assetBase+string(filepath.Separator)) {
		ext := strings.ToLower(filepath.Ext(s))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
			raw, err := os.ReadFile(filepath.Clean(s))
			if err != nil {
				return nil, "", fmt.Errorf("读取实拍资产库图片失败: %w", err)
			}
			return raw, http.DetectContentType(raw), nil
		}
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if err := ValidateSafeExternalEndpoint(s, false); err != nil {
			return nil, "", fmt.Errorf("参考图 URL 安全校验失败: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s, nil)
		if err != nil {
			return nil, "", err
		}
		resp, err := NewSafeExternalHTTPClient(30*time.Second, false, true).Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("下载参考图失败: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, "", fmt.Errorf("下载参考图返回 HTTP %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
		if err != nil || len(raw) == 0 {
			return nil, "", errors.New("读取远端参考图内容失败")
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(strings.ToLower(ct), "image/") {
			ct = http.DetectContentType(raw)
		}
		return raw, ct, nil
	}
	return nil, "", fmt.Errorf("不支持的参考图路径格式: %s", truncateString(s, 80))
}

func buildGrayOutpaintCanvas(raw []byte, targetW, targetH int) ([]byte, string, bool) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, "", false
	}
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || (srcW >= targetW && srcH >= targetH) {
		return raw, "", false
	}
	canvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 128, G: 128, B: 128, A: 255}}, image.Point{}, draw.Src)
	offsetX := (targetW - srcW) / 2
	offsetY := (targetH - srcH) / 2
	dstRect := image.Rect(offsetX, offsetY, offsetX+srcW, offsetY+srcH)
	draw.Draw(canvas, dstRect, img, b.Min, draw.Over)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return raw, "", false
	}
	return buf.Bytes(), "image/png", true
}

// fetchSelfHostImageToOutputs 将自建服务返回的图片 URL（如 http://127.0.0.1:6007/v1/images/files/...）拉取并落盘到平台输出目录
func fetchSelfHostImageToOutputs(ctx context.Context, dataDir, imageURL, apiKey string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return "", err
	}
	applyOptionalH3Auth(req, apiKey)
	client := &http.Client{
		Timeout:   60 * time.Second,
		Transport: sharedGatewayTransport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向次数过多")
			}
			if len(via) > 0 && !strings.EqualFold(via[0].URL.Scheme, nextReq.URL.Scheme) || (len(via) > 0 && !strings.EqualFold(via[0].URL.Host, nextReq.URL.Host)) {
				nextReq.Header.Del("Authorization")
				nextReq.Header.Del("Cookie")
				if err := ValidateSafeExternalEndpoint(nextReq.URL.String(), false); err != nil {
					return fmt.Errorf("跨站重定向目标未通过 SSRF 安全校验: %w", err)
				}
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("拉取自建图片失败 (HTTP %d)", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 96<<20))
	if err != nil || len(raw) == 0 {
		return "", errors.New("拉取自建图片内容为空")
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(ct), "image/") {
		ct = http.DetectContentType(raw)
	}
	return SaveBinaryImageToOutputsContext(ctx, dataDir, raw, ct)
}

func parseOpenAISelfHostImages(ctx context.Context, dataDir, root, apiKey string, parsed map[string]any) (urls []string, upstreamTaskID string, err error) {
	// 1. 异步提交响应：{"code":"success","task_id":"task_...","status":"SUBMITTED"}
	if tid := firstNonEmptyString(parsed, "task_id", "taskId", "id"); tid != "" {
		if _, hasArr := parsed["data"].([]any); !hasArr {
			return nil, tid, nil
		}
	}
	items, ok := parsed["data"].([]any)
	if !ok || len(items) == 0 {
		return nil, "", errors.New("自建 OpenAI 接口未返回有效图像数据")
	}
	saved := make([]string, 0, len(items))
	for _, rawItem := range items {
		obj, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		if b64 := firstNonEmptyString(obj, "b64_json", "b64Json"); b64 != "" {
			if idx := strings.Index(b64, ","); strings.HasPrefix(b64, "data:") && idx >= 0 {
				b64 = b64[idx+1:]
			}
			imgBytes, decErr := base64.StdEncoding.DecodeString(b64)
			if decErr != nil || len(imgBytes) == 0 {
				return nil, "", errors.New("解码自建接口返回的 b64_json 失败")
			}
			ct := http.DetectContentType(imgBytes)
			if f := strings.ToLower(firstNonEmptyString(obj, "format")); f == "webp" {
				ct = "image/webp"
			} else if f == "jpg" || f == "jpeg" {
				ct = "image/jpeg"
			} else if f == "png" {
				ct = "image/png"
			}
			localURL, saveErr := SaveBinaryImageToOutputsContext(ctx, dataDir, imgBytes, ct)
			if saveErr != nil {
				return nil, "", saveErr
			}
			saved = append(saved, localURL)
			continue
		}
		if u := firstNonEmptyString(obj, "url"); u != "" {
			if strings.HasPrefix(u, "/") {
				u = strings.TrimRight(root, "/") + u
			}
			localURL, dlErr := fetchSelfHostImageToOutputs(ctx, dataDir, u, apiKey)
			if dlErr != nil {
				return nil, "", dlErr
			}
			saved = append(saved, localURL)
		}
	}
	if len(saved) == 0 {
		return nil, "", errors.New("自建 OpenAI 接口响应中未包含 b64_json 或图片 url")
	}
	return saved, "", nil
}

// SubmitSelfHostImage 调用英伟达自建双模型推理服务（MiniMax-H3-Image :6006 & Qwen-Image-2.1-Turbo :6007）：
// 优先走统一 OpenAI 标准接口 POST /v1/images/generations（文生图/图生图一体 + 可选 async=true 异步队列），
// 若远端为旧版未升级接口（返回 404/405）则自动无感降级调用原生 POST /generate 与 POST /edit。
func SubmitSelfHostImage(
	ctx context.Context,
	st *store.Store,
	site model.AiProviderSite,
	req ImageInvokeRequest,
	finalPrompt string,
	aspect string,
	wireModel string,
) (urls []string, upstreamTaskID string, pollURL string, endpoint string, reqSummary map[string]any, respSummary map[string]any, statusCode int, err error) {
	effectiveModel := strings.TrimSpace(wireModel)
	if effectiveModel == "" {
		effectiveModel = strings.TrimSpace(req.Model)
	}
	if effectiveModel == "" {
		effectiveModel = "minimax-h3-image"
	}
	isQwen := isQwenSelfHostModel(effectiveModel)

	root := resolveEffectiveSelfHostRoot(site.BaseURL, effectiveModel)
	if root == "" {
		return nil, "", "", "", nil, nil, 0, errors.New("英伟达自建推理站点地址无效")
	}

	resTier := strings.TrimSpace(req.Resolution)
	if resTier == "" && isQwen {
		resTier = "1K"
	}
	var explicitMinArea *int
	if !isQwen {
		explicitMinArea = req.MinGenerationArea
	}
	width, height, minArea := ResolveMiniMaxH3Dimensions(aspect, resTier, req.Size, explicitMinArea)
	if isQwen {
		minArea = nil
	}
	seed := resolveH3Seed(req.Seed)
	lora := strings.TrimSpace(req.Lora)
	loraScale := resolveH3LoraScale(req.LoraScale)
	refs := cleanStringList(req.Refs)
	wantAsync := req.Async != nil && *req.Async

	effectivePrompt := strings.TrimSpace(finalPrompt)
	if len(refs) > 0 && !isQwen {
		effectivePrompt = NormalizeMiniMaxH3EditPrompt(effectivePrompt, len(refs))
	}

	// 预加载参考图字节流（供 OpenAI JSON Data URI 与降级 multipart 共用，避免重复下载）
	type loadedRef struct {
		raw      []byte
		mimeType string
	}
	loadedRefs := make([]loadedRef, 0, len(refs))
	loraForm := "none"
	if lora != "" && !strings.EqualFold(lora, "none") {
		loraForm = lora
	}
	for idx, ref := range refs {
		imgBytes, mimeType, loadErr := loadH3RefImageBytes(ctx, st.DataDir(), ref)
		if loadErr != nil {
			return nil, "", "", root + "/v1/images/generations", nil, nil, 400, fmt.Errorf("第 %d 张参考图读取失败: %w", idx+1, loadErr)
		}
		if !isQwen && len(refs) == 1 && (strings.EqualFold(req.TaskType, "outpaint") || strings.EqualFold(loraForm, "outpaint")) {
			if padded, paddedMime, ok := buildGrayOutpaintCanvas(imgBytes, width, height); ok {
				imgBytes, mimeType = padded, paddedMime
			}
		}
		loadedRefs = append(loadedRefs, loadedRef{raw: imgBytes, mimeType: mimeType})
	}

	client := &http.Client{Timeout: 300 * time.Second, Transport: sharedGatewayTransport}

	// ── 1. 优先尝试新版统一 OpenAI DALL-E 接口：POST /v1/images/generations
	v1Endpoint := root + "/v1/images/generations"
	if wantAsync {
		v1Endpoint += "?async=true"
	}
	v1Payload := map[string]any{
		"model":           effectiveModel,
		"prompt":          effectivePrompt,
		"size":            fmt.Sprintf("%dx%d", width, height),
		"width":           width,
		"height":          height,
		"n":               1,
		"seed":            seed,
		"output_format":   "png",
		"response_format": "b64_json",
	}
	if wantAsync {
		v1Payload["async"] = true
		v1Payload["response_format"] = "url"
	}
	if q := strings.TrimSpace(req.Quality); q != "" {
		v1Payload["quality"] = q
	}
	if len(loadedRefs) > 0 {
		refURIs := make([]string, 0, len(loadedRefs))
		for _, item := range loadedRefs {
			refURIs = append(refURIs, fmt.Sprintf("data:%s;base64,%s", item.mimeType, base64.StdEncoding.EncodeToString(item.raw)))
		}
		v1Payload["images"] = refURIs
	}
	if !isQwen {
		var loraVal any = nil
		if loraForm != "none" {
			loraVal = loraForm
		}
		v1Payload["lora"] = loraVal
		v1Payload["lora_scale"] = loraScale
		if minArea != nil {
			v1Payload["min_generation_area"] = *minArea
		}
	} else if req.Extra != nil {
		for _, key := range []string{"negative_prompt", "true_cfg_scale", "num_inference_steps", "sigmas", "output_resolution", "use_kv_cache"} {
			if val, exists := req.Extra[key]; exists && val != nil {
				v1Payload[key] = val
			}
		}
	}

	v1Summary := map[string]any{
		"model":     effectiveModel,
		"prompt":    effectivePrompt,
		"width":     width,
		"height":    height,
		"seed":      seed,
		"ref_count": len(loadedRefs),
		"async":     wantAsync,
	}
	if !isQwen {
		v1Summary["lora"] = v1Payload["lora"]
		v1Summary["lora_scale"] = loraScale
	}

	v1Body, _ := json.Marshal(v1Payload)
	v1Req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, v1Endpoint, bytes.NewReader(v1Body))
	if reqErr == nil {
		v1Req.Header.Set("Content-Type", "application/json")
		applyOptionalH3Auth(v1Req, site.APIKey)
		v1Resp, doErr := client.Do(v1Req)
		if doErr != nil {
			return nil, "", "", v1Endpoint, v1Summary, nil, 0, doErr
		}
		v1Raw, readErr := io.ReadAll(io.LimitReader(v1Resp.Body, 96<<20))
		_ = v1Resp.Body.Close()
		if readErr != nil {
			return nil, "", "", v1Endpoint, v1Summary, nil, v1Resp.StatusCode, readErr
		}
		// 仅当远端尚未升级 OpenAI 路由（404/405）时自动降级到旧版 /generate 或 /edit
		if v1Resp.StatusCode != http.StatusNotFound && v1Resp.StatusCode != http.StatusMethodNotAllowed {
			if v1Resp.StatusCode < 200 || v1Resp.StatusCode >= 300 {
				return nil, "", "", v1Endpoint, v1Summary, map[string]any{"raw": truncateString(string(v1Raw), 1000)}, v1Resp.StatusCode, errors.New(parseH3ErrorBody(v1Resp.StatusCode, v1Raw))
			}
			var parsed map[string]any
			if json.Unmarshal(v1Raw, &parsed) != nil {
				return nil, "", "", v1Endpoint, v1Summary, map[string]any{"raw": truncateString(string(v1Raw), 1000)}, v1Resp.StatusCode, errors.New("自建 OpenAI 接口返回非 JSON 响应")
			}
			savedURLs, upTaskID, parseErr := parseOpenAISelfHostImages(ctx, st.DataDir(), root, site.APIKey, parsed)
			if parseErr != nil {
				return nil, "", "", v1Endpoint, v1Summary, map[string]any{"raw": truncateString(string(v1Raw), 1000)}, v1Resp.StatusCode, parseErr
			}
			if upTaskID != "" && len(savedURLs) == 0 {
				pURL := root + "/v1/images/tasks/" + url.PathEscape(upTaskID)
				respSummary = map[string]any{
					"status":  v1Resp.StatusCode,
					"task_id": upTaskID,
					"poll":    pURL,
					"model":   effectiveModel,
				}
				return nil, upTaskID, pURL, v1Endpoint, v1Summary, respSummary, v1Resp.StatusCode, nil
			}
			respSummary = map[string]any{
				"status":      v1Resp.StatusCode,
				"protocol":    "openai_v1",
				"model":       effectiveModel,
				"output_urls": savedURLs,
			}
			return savedURLs, "", "", v1Endpoint, v1Summary, respSummary, v1Resp.StatusCode, nil
		}
	}

	// ── 2. 向下兼容降级：原生 POST /generate（文生图）或 POST /edit（multipart 图生图）
	var httpReq *http.Request
	if len(loadedRefs) == 0 {
		endpoint = root + "/generate"
		payload := map[string]any{
			"prompt": effectivePrompt,
			"width":  width,
			"height": height,
			"seed":   seed,
		}
		if !isQwen {
			var loraVal any = nil
			if loraForm != "none" {
				loraVal = loraForm
			}
			payload["lora"] = loraVal
			payload["lora_scale"] = loraScale
			if minArea != nil {
				payload["min_generation_area"] = *minArea
			}
		}
		reqSummary = payload
		bodyBytes, _ := json.Marshal(payload)
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, "", "", endpoint, reqSummary, nil, 0, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
	} else {
		endpoint = root + "/edit"
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		_ = writer.WriteField("prompt", effectivePrompt)
		_ = writer.WriteField("width", strconv.Itoa(width))
		_ = writer.WriteField("height", strconv.Itoa(height))
		_ = writer.WriteField("seed", strconv.FormatInt(seed, 10))
		if !isQwen {
			_ = writer.WriteField("lora", loraForm)
			_ = writer.WriteField("lora_scale", strconv.FormatFloat(loraScale, 'f', -1, 64))
			if minArea != nil {
				_ = writer.WriteField("min_generation_area", strconv.Itoa(*minArea))
			}
		}
		for idx, item := range loadedRefs {
			ext := ".png"
			if strings.Contains(item.mimeType, "jpeg") || strings.Contains(item.mimeType, "jpg") {
				ext = ".jpg"
			} else if strings.Contains(item.mimeType, "webp") {
				ext = ".webp"
			}
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="images"; filename="ref_%d%s"`, idx+1, ext))
			hdr.Set("Content-Type", item.mimeType)
			part, pErr := writer.CreatePart(hdr)
			if pErr != nil {
				return nil, "", "", endpoint, nil, nil, 500, pErr
			}
			if _, wErr := part.Write(item.raw); wErr != nil {
				return nil, "", "", endpoint, nil, nil, 500, wErr
			}
		}
		_ = writer.Close()
		reqSummary = map[string]any{
			"model":     effectiveModel,
			"prompt":    effectivePrompt,
			"width":     width,
			"height":    height,
			"seed":      seed,
			"ref_count": len(loadedRefs),
		}
		if !isQwen {
			reqSummary["lora"] = loraForm
			reqSummary["lora_scale"] = loraScale
		}
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
		if err != nil {
			return nil, "", "", endpoint, reqSummary, nil, 0, err
		}
		httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	}

	applyOptionalH3Auth(httpReq, site.APIKey)
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, "", "", endpoint, reqSummary, nil, 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 96<<20))
	if err != nil {
		return nil, "", "", endpoint, reqSummary, nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", endpoint, reqSummary, map[string]any{"raw": truncateString(string(raw), 1000)}, resp.StatusCode, errors.New(parseH3ErrorBody(resp.StatusCode, raw))
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(ct), "image/") {
		return nil, "", "", endpoint, reqSummary, map[string]any{"raw": truncateString(string(raw), 1000)}, resp.StatusCode, fmt.Errorf("上游未返回图像流 (Content-Type=%s)", ct)
	}
	savedURL, saveErr := SaveBinaryImageToOutputsContext(ctx, st.DataDir(), raw, ct)
	if saveErr != nil {
		return nil, "", "", endpoint, reqSummary, nil, resp.StatusCode, saveErr
	}
	respSummary = map[string]any{
		"status":         resp.StatusCode,
		"bytes":          len(raw),
		"inference_time": resp.Header.Get("X-Inference-Time"),
		"active_lora":    resp.Header.Get("X-Active-LoRA"),
		"lora_scale":     resp.Header.Get("X-LoRA-Scale"),
		"output_url":     savedURL,
	}
	return []string{savedURL}, "", "", endpoint, reqSummary, respSummary, resp.StatusCode, nil
}

// SubmitMiniMaxH3Image 兼容旧签名调用英伟达自建推理服务
func SubmitMiniMaxH3Image(
	ctx context.Context,
	st *store.Store,
	site model.AiProviderSite,
	req ImageInvokeRequest,
	finalPrompt string,
	aspect string,
) (urls []string, endpoint string, reqSummary map[string]any, respSummary map[string]any, statusCode int, err error) {
	urls, _, _, endpoint, reqSummary, respSummary, statusCode, err = SubmitSelfHostImage(ctx, st, site, req, finalPrompt, aspect, req.Model)
	return urls, endpoint, reqSummary, respSummary, statusCode, err
}
