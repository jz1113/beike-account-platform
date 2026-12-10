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

type cloudSelfHostModelSpec struct {
	CanonicalID      string
	AlignMultiple    int
	MaxRefs          int
	SupportsPicTags  bool
	AllowOutpaintPad bool
}

var cloudSelfHostModelSpecs = map[string]cloudSelfHostModelSpec{
	"minimax-h3-image": {
		CanonicalID:      "minimax-h3-image",
		AlignMultiple:    32,
		MaxRefs:          16,
		SupportsPicTags:  true,
		AllowOutpaintPad: true,
	},
	"moss-image-sft": {
		CanonicalID:   "moss-image-sft",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
	"qwen-image-2.1-turbo": {
		CanonicalID:   "qwen-image-2.1-turbo",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
	"flux.2-klein-4b": {
		CanonicalID:   "flux.2-klein-4b",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
}

// DefaultSelfHostModels 返回 AutoDL 云卡统一网关默认支持的 4 款图像模型 ID
func DefaultSelfHostModels() []string {
	return []string{
		"minimax-h3-image",
		"moss-image-sft",
		"qwen-image-2.1-turbo",
		"flux.2-klein-4b",
	}
}

func isMiniMaxH3SelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return lower == "minimax-h3-image" ||
		lower == "minimax-h3" ||
		lower == "minimax_h3" ||
		lower == "minimax" ||
		lower == "minimaxai/minimax-h3-image" ||
		strings.Contains(lower, "minimax-h3-image") ||
		strings.Contains(lower, "minimaxai/minimax-h3-image")
}

func isMossSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return lower == "moss" ||
		lower == "moss-image" ||
		lower == "moss-image-sft" ||
		strings.Contains(lower, "moss-image")
}

func isFluxKleinSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return lower == "flux.2-klein-4b" ||
		lower == "flux2-klein-4b" ||
		lower == "flux-klein-4b" ||
		strings.Contains(lower, "flux.2-klein") ||
		strings.Contains(lower, "flux2-klein") ||
		strings.Contains(lower, "flux-klein")
}

func isQwenSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(lower, "qwen-image-2.1") ||
		strings.Contains(lower, "qwen-image-2-1") ||
		strings.Contains(lower, "qwen_image_21") ||
		strings.Contains(lower, "qwen21")
}

func canonicalSelfHostModelID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "minimax-h3-image"
	}
	switch {
	case isMiniMaxH3SelfHostModel(trimmed):
		return "minimax-h3-image"
	case isMossSelfHostModel(trimmed):
		return "moss-image-sft"
	case isQwenSelfHostModel(trimmed):
		return "qwen-image-2.1-turbo"
	case isFluxKleinSelfHostModel(trimmed):
		return "flux.2-klein-4b"
	default:
		return trimmed
	}
}

func lookupSelfHostModelSpec(modelID string) cloudSelfHostModelSpec {
	canon := canonicalSelfHostModelID(modelID)
	if spec, ok := cloudSelfHostModelSpecs[canon]; ok {
		return spec
	}
	return cloudSelfHostModelSpec{
		CanonicalID:   canon,
		AlignMultiple: 16,
		MaxRefs:       4,
	}
}

func isDefaultSelfHostModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return isMiniMaxH3SelfHostModel(lower) ||
		isMossSelfHostModel(lower) ||
		isQwenSelfHostModel(lower) ||
		isFluxKleinSelfHostModel(lower)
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

// resolveEffectiveSelfHostRoot 根据目标模型与环境配置动态解析可用的 AutoDL 云卡网关根地址（按实际匹配优先级）：
// 1. 若站点显式配置了 AutoDL 公网域名（*.seetacloud.com / *.autodl.com / *.autodl.pro），优先尊重站点配置，不被全局环境变量或本机端口劫持
// 2. 站点若显式配置了旧双端口 Qwen 隧道（:6007/:16007）或非标准测试/反代端口则原样保留，不被全局环境变量劫持
// 3. 若显式配置了模型专属覆盖变量（QWEN_IMAGE_SELFHOST_URL / QWEN_IMAGE_BASE_URL / MINIMAX_H3_SELFHOST_URL）则优先直连
// 4. 统一网关变量（CLOUD_BASE_URL / CLOUD_GPU_BASE_URL / NVIDIA_SELFHOST_URL）与单端口 :6006/:16006 服务全部 4 款云卡模型
// 5. 否则回退到归一化后的站点 BaseURL
func resolveEffectiveSelfHostRoot(baseURL, modelID string) string {
	canon := canonicalSelfHostModelID(modelID)
	isQwen := canon == "qwen-image-2.1-turbo"
	isH3 := canon == "minimax-h3-image"

	root := normalizeRootURL(baseURL)
	baseU, baseErr := url.Parse(root)
	if baseErr == nil {
		bHost := strings.ToLower(baseU.Hostname())
		bPort := baseU.Port()
		// 显式配置的 AutoDL 云卡公网域名优先级最高，防止换卡后被服务器残留环境变量劫持回旧卡
		if isAutoDLCloudHost(bHost) {
			return root
		}
		if isQwen && isLoopbackHost(bHost) && (bPort == "6007" || bPort == "16007") {
			return root
		}
		// 若配置的是非标准自建测试/反代端口，原样直连不被全局环境变量劫持
		if bPort != "" && bPort != "6006" && bPort != "16006" && bPort != "6007" && bPort != "16007" {
			return root
		}
	}

	if isQwen {
		for _, envKey := range []string{"QWEN_IMAGE_SELFHOST_URL", "QWEN_IMAGE_BASE_URL"} {
			if envURL := strings.TrimSpace(os.Getenv(envKey)); envURL != "" {
				if envRoot := normalizeRootURL(envURL); envRoot != "" {
					return envRoot
				}
			}
		}
	} else if isH3 {
		if envURL := strings.TrimSpace(os.Getenv("MINIMAX_H3_SELFHOST_URL")); envURL != "" {
			if envRoot := normalizeRootURL(envURL); envRoot != "" {
				return envRoot
			}
		}
	}

	for _, envKey := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL"} {
		if envURL := strings.TrimSpace(os.Getenv(envKey)); envURL != "" {
			if envRoot := normalizeRootURL(envURL); envRoot != "" {
				return envRoot
			}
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
	if isDefaultSelfHostModel(low) {
		return []string{canonicalSelfHostModelID(low)}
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
				res.errMsg = fmt.Sprintf("鉴权失败 (HTTP %d)，请核对云端 api_keys.env 中的 Bearer Key", mResp.StatusCode)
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

	// 2. 探测 GET /health 获取多卡 Workers 状态、GPU 型号与模型清单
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
			res.errMsg = "连接 AutoDL 云卡推理网关失败（本机 6006/16006 端口未监听，请先开启 SSH 隧道或部署云卡网关）: " + err.Error()
		} else {
			res.errMsg = "连接 AutoDL 云卡推理网关失败: " + err.Error()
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
		MockBackend     bool     `json:"mock_backend"`
		Models          []string `json:"models"`
		Model           string   `json:"model"`
		Backend         string   `json:"backend"`
		H3Mode          string   `json:"h3_mode"`
		ActiveLora      string   `json:"active_lora"`
		ActiveLoraScale *float64 `json:"active_lora_scale"`
		GPU             string   `json:"gpu"`
		Workers         map[string]struct {
			Status           string   `json:"status"`
			WorkerName       string   `json:"worker_name"`
			GPU              string   `json:"gpu"`
			LoadedModels     []string `json:"loaded_models"`
			ConfiguredModels []string `json:"configured_models"`
			Inflight         int      `json:"inflight"`
			Error            string   `json:"error"`
		} `json:"workers"`
	}
	_ = json.Unmarshal(raw, &health)
	if health.Status != "" && !strings.EqualFold(health.Status, "ok") {
		res.status = "warn"
		res.errMsg = "服务返回非 ok 状态: " + health.Status
		return res
	}

	models := v1Models
	if len(models) == 0 && len(health.Models) > 0 {
		for _, item := range health.Models {
			models = MergeUniqueModelIDs(models, inferSelfHostModelIDsFromRaw(item))
		}
	}
	if len(models) == 0 {
		for _, hint := range []string{health.Model, health.Backend, health.H3Mode} {
			if inferred := inferSelfHostModelIDsFromRaw(hint); len(inferred) > 0 {
				models = MergeUniqueModelIDs(models, inferred)
			}
		}
	}
	if len(models) == 0 {
		if len(health.Workers) > 0 {
			models = DefaultSelfHostModels()
		} else {
			models = []string{"minimax-h3-image"}
		}
	}
	res.models = models

	var gpuList []string
	if g := strings.TrimSpace(health.GPU); g != "" {
		gpuList = append(gpuList, g)
	}
	totalWorkers := len(health.Workers)
	onlineWorkers := 0
	for _, w := range health.Workers {
		if strings.EqualFold(w.Status, "ok") || strings.EqualFold(w.Status, "mock_ok") {
			onlineWorkers++
			if g := strings.TrimSpace(w.GPU); g != "" && !containsStringFold(gpuList, g) {
				gpuList = append(gpuList, g)
			}
			for _, cm := range w.ConfiguredModels {
				res.models = MergeUniqueModelIDs(res.models, inferSelfHostModelIDsFromRaw(cm))
			}
		}
	}
	if len(gpuList) > 0 {
		if onlineWorkers > 1 {
			res.gpu = fmt.Sprintf("%s (%d卡在线)", strings.Join(gpuList, " / "), onlineWorkers)
		} else {
			res.gpu = strings.Join(gpuList, " / ")
		}
	}
	if totalWorkers > 0 && onlineWorkers == 0 && !health.MockBackend {
		res.status = "warn"
		res.errMsg = "云卡网关在线，但所有推理 Worker 均离线，请检查 GET /health 与 /root/autodl-tmp/logs/*.log"
		return res
	}

	res.ok = true
	res.status = "ok"

	if lorasResp, lErr := FetchMiniMaxH3Loras(ctx, root, apiKey); lErr == nil {
		for _, item := range lorasResp.Loras {
			if item.Alias != "" {
				res.loraAliases = append(res.loraAliases, item.Alias)
			}
		}
	}
	return res
}

// ProbeMiniMaxH3Site 无计费探测 AutoDL 云卡统一绘图 API 网关（自动覆盖 /v1/models、/health、/v1/loras）
func ProbeMiniMaxH3Site(ctx context.Context, baseURL, apiKey string) (string, string, []string) {
	primary := resolveEffectiveH3Root(baseURL)
	if primary == "" {
		return "error", "站点 Base URL 为空", nil
	}

	roots := []string{primary}
	if IsMiniMaxH3SelfHostBase(baseURL) {
		u, parseErr := url.Parse(normalizeRootURL(baseURL))
		explicitPort := ""
		if parseErr == nil {
			explicitPort = u.Port()
		}
		if explicitPort == "" || explicitPort == "6006" || explicitPort == "16006" || isAutoDLCloudHost(strings.ToLower(u.Hostname())) {
			for _, candidate := range []string{
				dialFirstLocalPort("16006", "6006"),
				dialFirstLocalPort("16007", "6007"),
			} {
				if candidate != "" && !containsStringFold(roots, candidate) {
					roots = append(roots, candidate)
				}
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
			firstErrMsg = "AutoDL 云卡推理服务未连通"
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
		Status       string   `json:"status"`
		MockBackend  bool     `json:"mock_backend"`
		Models       []string `json:"models"`
		GPU          string   `json:"gpu"`
		VramMode     string   `json:"vram_mode"`
		ActiveLora   string   `json:"active_lora"`
		TotalVramMiB float64  `json:"total_vram_mib"`
		CurVramMiB   float64  `json:"current_vram_mib"`
		PeakVramMiB  float64  `json:"peak_vram_mib"`
		LastPeakMiB  float64  `json:"last_peak_vram_mib"`
		QueuedJobs   int      `json:"queued_jobs"`
		Workers      map[string]struct {
			Status           string   `json:"status"`
			WorkerName       string   `json:"worker_name"`
			GPU              string   `json:"gpu"`
			LoadedModels     []string `json:"loaded_models"`
			ConfiguredModels []string `json:"configured_models"`
			Inflight         int      `json:"inflight"`
			Completed        int      `json:"completed"`
			ComfyAlive       bool     `json:"comfy_alive"`
			VramUsedMB       float64  `json:"vram_used_mb"`
			VramTotalMB      float64  `json:"vram_total_mb"`
			Error            string   `json:"error"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(hRaw, &h); err != nil {
		return nil, nil, err
	}
	peak := h.PeakVramMiB
	if h.LastPeakMiB > peak {
		peak = h.LastPeakMiB
	}
	curVram := h.CurVramMiB
	totalVram := h.TotalVramMiB
	queued := h.QueuedJobs
	gpuName := strings.TrimSpace(h.GPU)
	stats := map[string]any{
		"vramMode":   h.VramMode,
		"activeLora": h.ActiveLora,
	}
	if len(h.Models) > 0 {
		stats["models"] = h.Models
	}
	if len(h.Workers) > 0 {
		var (
			sumUsed       float64
			sumTotal      float64
			sumInflight   int
			onlineWorkers int
			gpuNames      []string
			loadedModels  []string
			workerList    []map[string]any
		)
		for workerURL, w := range h.Workers {
			isWorkerOnline := strings.EqualFold(w.Status, "ok") || strings.EqualFold(w.Status, "mock_ok")
			if isWorkerOnline {
				onlineWorkers++
				sumUsed += w.VramUsedMB
				sumTotal += w.VramTotalMB
				sumInflight += w.Inflight
				if g := strings.TrimSpace(w.GPU); g != "" && !containsStringFold(gpuNames, g) {
					gpuNames = append(gpuNames, g)
				}
				loadedModels = MergeUniqueModelIDs(loadedModels, w.LoadedModels)
			}
			workerList = append(workerList, map[string]any{
				"url":              workerURL,
				"name":             w.WorkerName,
				"status":           w.Status,
				"gpu":              w.GPU,
				"loadedModels":     w.LoadedModels,
				"configuredModels": w.ConfiguredModels,
				"inflight":         w.Inflight,
				"completed":        w.Completed,
				"comfyAlive":       w.ComfyAlive,
				"vramUsedMb":       w.VramUsedMB,
				"vramTotalMb":      w.VramTotalMB,
				"error":            w.Error,
			})
		}
		if sumTotal > 0 {
			curVram = sumUsed
			totalVram = sumTotal
		}
		queued = sumInflight
		if gpuName == "" && len(gpuNames) > 0 {
			if onlineWorkers > 1 {
				gpuName = fmt.Sprintf("%s (%d卡在线)", strings.Join(gpuNames, " / "), onlineWorkers)
			} else {
				gpuName = strings.Join(gpuNames, " / ")
			}
		}
		stats["workers"] = workerList
		stats["onlineWorkers"] = onlineWorkers
		stats["totalWorkers"] = len(h.Workers)
		stats["loadedModels"] = loadedModels
	}

	nodeStatus := "idle"
	if queued > 0 || (len(h.Workers) == 0 && curVram > 5000) {
		nodeStatus = "running"
	} else if len(h.Workers) > 0 && !h.MockBackend {
		if onlineWorkers, ok := stats["onlineWorkers"].(int); ok && onlineWorkers == 0 {
			nodeStatus = "error"
		}
	}
	return &model.CloudGpuNodeStatus{
		NodeID:       "autodl-5090",
		NodeName:     "AutoDL 云卡集群网关",
		GpuName:      gpuName,
		Endpoint:     root,
		Status:       nodeStatus,
		Online:       true,
		VramUsedMiB:  curVram,
		VramTotalMiB: totalVram,
		PeakVramMiB:  peak,
		QueuedJobs:   queued,
		Stats:        stats,
		SourceMode:   "direct_pull",
		HeartbeatAt:  now,
		UpdatedAt:    now,
	}, nil, nil
}

// FetchMiniMaxH3Loras 查询云端 /root/autodl-tmp/loras/ 目录下已安装的全部 LoRA（优先 /v1/loras，404/405 降级 /loras）
func FetchMiniMaxH3Loras(ctx context.Context, baseURL, apiKey string) (*MiniMaxH3LoraListResponse, error) {
	root := resolveEffectiveH3Root(baseURL)
	if root == "" {
		return nil, errors.New("云卡服务地址为空")
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: sharedGatewayTransport}
	var (
		raw        []byte
		statusCode int
	)
	for _, ep := range []string{root + "/v1/loras", root + "/loras"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			return nil, err
		}
		applyOptionalH3Auth(req, apiKey)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		statusCode = resp.StatusCode
		raw = body
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			return nil, fmt.Errorf("查询 LoRA 列表鉴权失败 (HTTP %d)，请核对云端 api_keys.env 中的 Bearer Key", statusCode)
		}
		if statusCode == http.StatusNotFound || statusCode == http.StatusMethodNotAllowed {
			continue
		}
		break
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("查询 LoRA 列表失败 (HTTP %d): %s", statusCode, truncateString(string(raw), 240))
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

const (
	cloudSelfHostMaxEdge   = 3840
	cloudSelfHostMinPixels = 262144
	cloudSelfHostMaxPixels = 8294400
	cloudSelfHostMaxAspect = 3.5
)

var cloudSelfHostAspectPresets = map[string]map[string][2]int{
	"1K": {
		"3:4":  {960, 1280},
		"4:3":  {1280, 960},
		"16:9": {1536, 864},
		"9:16": {864, 1536},
		"1:1":  {1024, 1024},
		"3:2":  {1536, 1024},
		"2:3":  {1024, 1536},
		"21:9": {1536, 656},
		"9:21": {656, 1536},
	},
	"2K": {
		"3:4":  {1536, 2048},
		"4:3":  {2048, 1536},
		"16:9": {2048, 1152},
		"9:16": {1152, 2048},
		"1:1":  {2048, 2048},
		"3:2":  {2304, 1536},
		"2:3":  {1536, 2304},
		"21:9": {2560, 1088},
		"9:21": {1088, 2560},
	},
	"4K": {
		"3:4":  {2400, 3200},
		"4:3":  {3200, 2400},
		"16:9": {3840, 2160},
		"9:16": {2160, 3840},
		"1:1":  {2880, 2880},
		"3:2":  {3456, 2304},
		"2:3":  {2304, 3456},
		"21:9": {3840, 1648},
		"9:21": {1648, 3840},
	},
}

func alignDimToMultiple(v, multiple int) int {
	if multiple <= 1 {
		return v
	}
	r := ((v + multiple - 1) / multiple) * multiple
	if r < multiple {
		return multiple
	}
	return r
}

// ResolveCloudSelfHostDimensions 严格按云卡 API 2.2 映射表与模型步长（32px/16px）解析宽高并校验像素上限
func ResolveCloudSelfHostDimensions(modelID, aspect, resolution, customSize string) (int, int, error) {
	spec := lookupSelfHostModelSpec(modelID)
	multiple := spec.AlignMultiple
	if multiple <= 0 {
		multiple = 16
	}

	var w, h int
	isCustomSize := false
	rawSize := strings.ToLower(strings.TrimSpace(customSize))
	if rawSize != "" && rawSize != "auto" {
		wStr, hStr, ok := strings.Cut(rawSize, "x")
		if !ok {
			return 0, 0, fmt.Errorf("size 格式无效 %q，请使用 WIDTHxHEIGHT（如 2400x3200）或 auto", customSize)
		}
		pw, errW := strconv.Atoi(strings.TrimSpace(wStr))
		ph, errH := strconv.Atoi(strings.TrimSpace(hStr))
		if errW != nil || errH != nil || pw <= 0 || ph <= 0 {
			return 0, 0, fmt.Errorf("size 格式无效 %q，请使用 WIDTHxHEIGHT（如 2400x3200）", customSize)
		}
		w, h = pw, ph
		isCustomSize = true
	} else {
		tier := strings.ToUpper(strings.TrimSpace(resolution))
		if tier == "" {
			tier = "2K"
		}
		tierMap, ok := cloudSelfHostAspectPresets[tier]
		if !ok {
			tierMap = cloudSelfHostAspectPresets["2K"]
		}
		asp := strings.TrimSpace(aspect)
		if asp == "" || strings.EqualFold(asp, "auto") || strings.EqualFold(asp, "smart") {
			asp = "1:1"
		}
		pair, ok := tierMap[asp]
		if !ok {
			pair = tierMap["1:1"]
		}
		w, h = pair[0], pair[1]
	}

	maxSide := max(w, h)
	minSide := max(1, min(w, h))
	if maxSide > cloudSelfHostMaxEdge {
		return 0, 0, fmt.Errorf("分辨率 %dx%d 超过单边上限 %dpx", w, h, cloudSelfHostMaxEdge)
	}
	pixels := int64(w) * int64(h)
	if pixels > cloudSelfHostMaxPixels || pixels < cloudSelfHostMinPixels {
		return 0, 0, fmt.Errorf("分辨率 %dx%d (%d 像素) 超出有效范围 [%d .. %d]（注意 1:1 最高 4K 请用 2880x2880）", w, h, pixels, cloudSelfHostMinPixels, cloudSelfHostMaxPixels)
	}
	if float64(maxSide)/float64(minSide) > cloudSelfHostMaxAspect {
		return 0, 0, fmt.Errorf("分辨率 %dx%d 长短比超过 3.5:1 限制", w, h)
	}

	if !isCustomSize {
		return w, h, nil
	}
	wAl := alignDimToMultiple(w, multiple)
	hAl := alignDimToMultiple(h, multiple)
	if int64(wAl)*int64(hAl) > cloudSelfHostMaxPixels {
		wAl = max(multiple, (w/multiple)*multiple)
		hAl = max(multiple, (h/multiple)*multiple)
	}
	return wAl, hAl, nil
}

// ResolveMiniMaxH3Dimensions 根据画幅比例、分辨率档位或自定义尺寸计算云卡兼容宽高与可选最小面积
func ResolveMiniMaxH3Dimensions(aspect, resolution, customSize string, explicitMinArea *int) (int, int, *int) {
	var minArea *int
	tier := strings.ToUpper(strings.TrimSpace(resolution))
	if explicitMinArea != nil && *explicitMinArea > 0 {
		v := *explicitMinArea
		minArea = &v
	} else if tier == "1K" {
		v := 1048576
		minArea = &v
	}

	if w, h, err := ResolveCloudSelfHostDimensions("minimax-h3-image", aspect, resolution, customSize); err == nil {
		return w, h, minArea
	}

	// 兼容极端旧自定义尺寸输入，安全夹紧并对齐 32px
	if wStr, hStr, ok := strings.Cut(strings.ToLower(strings.TrimSpace(customSize)), "x"); ok {
		pw, errW := strconv.Atoi(strings.TrimSpace(wStr))
		ph, errH := strconv.Atoi(strings.TrimSpace(hStr))
		if errW == nil && errH == nil && pw >= 256 && ph >= 256 {
			cw := min(cloudSelfHostMaxEdge, alignDimToMultiple(pw, 32))
			ch := min(cloudSelfHostMaxEdge, alignDimToMultiple(ph, 32))
			for int64(cw)*int64(ch) > cloudSelfHostMaxPixels && cw >= 512 && ch >= 512 {
				cw = max(512, cw-32)
				ch = max(512, ch-32)
			}
			return cw, ch, minArea
		}
	}
	return 2048, 2048, minArea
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
		if errObj, ok := parsed["error"].(map[string]any); ok {
			if msg := firstNonEmptyString(errObj, "message", "msg", "detail"); msg != "" {
				if status == http.StatusRequestEntityTooLarge {
					return "上传图像体积过大（建议长边缩至 <= 2048px）: " + msg
				}
				return msg
			}
		}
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
	if status == http.StatusRequestEntityTooLarge {
		return "上传图像体积过大 (HTTP 413)，请将长边缩至 <= 2048px 后重试"
	}
	return fmt.Sprintf("HTTP %d: %s", status, truncateString(string(raw), 240))
}

// isLocalServerRefPath 判断参考图路径是否指向服务端站内私有路径或本机磁盘路径。
func isLocalServerRefPath(ref string) bool {
	s := strings.TrimSpace(ref)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return false
	}
	if strings.HasPrefix(s, "/api/open/v1/files/") ||
		strings.HasPrefix(s, "/api/jd/files/") ||
		strings.HasPrefix(s, "/api/jd/graphic/sku-files/") ||
		strings.HasPrefix(lower, "file://") {
		return true
	}
	assetLibDir := strings.TrimSpace(os.Getenv("JD_SEED_ASSET_LIB_DIR"))
	if assetLibDir == "" {
		assetLibDir = "/Volumes/H/运动户外_实拍资产库"
	}
	if assetBase := filepath.Clean(assetLibDir); assetBase != "" && assetBase != "." {
		cleaned := filepath.Clean(s)
		if cleaned == assetBase || strings.HasPrefix(cleaned, assetBase+string(filepath.Separator)) {
			return true
		}
	}
	if strings.HasPrefix(s, "/") || filepath.IsAbs(s) {
		return true
	}
	return false
}

// loadH3RefImageBytes 读取本地或远端参考图字节流，供 /edit multipart 上传。
// 仅当 allowLocal == true 时才允许解析服务端站内私有路径及受控本地资产目录，外部接口必须传 false。
func loadH3RefImageBytes(ctx context.Context, dataDir, ref string, allowLocal bool) ([]byte, string, error) {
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
	if isLocalServerRefPath(s) {
		if !allowLocal {
			return nil, "", ErrLocalRefPathForbidden
		}
		if strings.HasPrefix(s, "/api/open/v1/files/") && dataDir != "" {
			rel := strings.TrimPrefix(s, "/api/open/v1/files/")
			if idx := strings.IndexByte(rel, '?'); idx >= 0 {
				rel = rel[:idx]
			}
			rel = strings.TrimSpace(rel)
			name := filepath.Base(rel)
			if name == "" || name == "." || name == ".." || strings.ContainsAny(rel, "/\\") {
				return nil, "", errors.New("无效的站内生成图片路径")
			}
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
		return nil, "", fmt.Errorf("不支持的参考图路径格式: %s", truncateString(s, 80))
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

// fetchSelfHostImageToOutputs 将自建服务返回的图片 URL（如 http://127.0.0.1:6007/v1/images/files/...）拉取并落盘到平台输出目录。
// 仅当 imageURL 与自建站点 root 同源时附带 apiKey；跨源下载剥离认证头并执行严格 SSRF 安全校验。
func fetchSelfHostImageToOutputs(ctx context.Context, dataDir, root, imageURL, apiKey string) (string, error) {
	imgU, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || imgU == nil || (imgU.Scheme != "http" && imgU.Scheme != "https") {
		return "", errors.New("无效的自建图片地址")
	}
	var rootU *url.URL
	if strings.TrimSpace(root) != "" {
		rootU, _ = url.Parse(strings.TrimSpace(root))
	}
	isSameOrigin := rootU != nil && sameOriginURL(rootU, imgU)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgU.String(), nil)
	if err != nil {
		return "", err
	}

	var client *http.Client
	if isSameOrigin {
		applyOptionalH3Auth(req, apiKey)
		allowLoopback := isLoopbackHost(rootU.Hostname())
		client = &http.Client{
			Timeout:   60 * time.Second,
			Transport: SharedSafeExternalTransport(allowLoopback),
			CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("重定向次数过多")
				}
				if len(via) > 0 && !sameOriginURL(via[0].URL, nextReq.URL) {
					nextReq.Header.Del("Authorization")
					nextReq.Header.Del("Cookie")
					if err := ValidateSafeExternalEndpoint(nextReq.URL.String(), false); err != nil {
						return fmt.Errorf("跨站重定向目标未通过 SSRF 安全校验: %w", err)
					}
				}
				return nil
			},
		}
	} else {
		if err := ValidateSafeExternalEndpoint(imgU.String(), false); err != nil {
			return "", fmt.Errorf("跨源图片地址未通过 SSRF 安全校验: %w", err)
		}
		client = NewSafeExternalHTTPClient(60*time.Second, false, true)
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
			localURL, dlErr := fetchSelfHostImageToOutputs(ctx, dataDir, root, u, apiKey)
			if dlErr != nil && root != "" {
				if pu, pErr := url.Parse(u); pErr == nil &&
					(isLoopbackHost(pu.Hostname()) || strings.EqualFold(pu.Hostname(), "0.0.0.0")) &&
					(strings.HasPrefix(pu.Path, "/v1/files/") || strings.HasPrefix(pu.Path, "/v1/images/files/")) {
					if effParsed, eErr := url.Parse(root); eErr == nil && effParsed.Host != "" && effParsed.Host != pu.Host {
						copied := *pu
						copied.Scheme = effParsed.Scheme
						copied.Host = effParsed.Host
						if retryURL, retryErr := fetchSelfHostImageToOutputs(ctx, dataDir, root, copied.String(), apiKey); retryErr == nil && retryURL != "" {
							localURL, dlErr = retryURL, nil
						}
					}
				}
			}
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

func appendSelfHostAsyncQuery(endpoint string, wantAsync bool, webhook string) string {
	q := url.Values{}
	if wantAsync {
		q.Set("async", "true")
	}
	if wh := strings.TrimSpace(webhook); wh != "" {
		q.Set("webhook", wh)
	}
	if len(q) == 0 {
		return endpoint
	}
	return endpoint + "?" + q.Encode()
}

func resolveSelfHostExtraString(extra map[string]any, keys ...string) string {
	if extra == nil {
		return ""
	}
	for _, k := range keys {
		if raw, ok := extra[k]; ok && raw != nil {
			if s := strings.TrimSpace(fmt.Sprint(raw)); s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func resolveSelfHostExtraInt(extra map[string]any, keys ...string) *int {
	if extra == nil {
		return nil
	}
	for _, k := range keys {
		raw, ok := extra[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case int:
			return &v
		case int64:
			iv := int(v)
			return &iv
		case float64:
			iv := int(v)
			return &iv
		case json.Number:
			if iv64, err := v.Int64(); err == nil {
				iv := int(iv64)
				return &iv
			}
		case string:
			if iv, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return &iv
			}
		}
	}
	return nil
}

func resolveSelfHostExtraFloat(extra map[string]any, keys ...string) *float64 {
	if extra == nil {
		return nil
	}
	for _, k := range keys {
		raw, ok := extra[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case float64:
			return &v
		case float32:
			fv := float64(v)
			return &fv
		case int:
			fv := float64(v)
			return &fv
		case int64:
			fv := float64(v)
			return &fv
		case json.Number:
			if fv, err := v.Float64(); err == nil {
				return &fv
			}
		case string:
			if fv, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return &fv
			}
		}
	}
	return nil
}

// SubmitSelfHostImage 调用 AutoDL 云卡统一绘图 API 网关（单端口 :6006 / :8443，支持 4 大模型）：
// - 文生图 / URL 或 DataURI 图生图：POST /v1/images/generations（JSON，"image" 数组）
// - 蒙版局部重绘：POST /v1/images/edits（multipart/form-data，同名多张 "image" + "mask"）
// - 若远端为旧版未升级服务（返回 404/405）则自动无感降级调用原生 POST /generate 与 POST /edit
func SubmitSelfHostImage(
	ctx context.Context,
	st *store.Store,
	site model.AiProviderSite,
	req ImageInvokeRequest,
	finalPrompt string,
	aspect string,
	wireModel string,
) (urls []string, upstreamTaskID string, pollURL string, endpoint string, reqSummary map[string]any, respSummary map[string]any, statusCode int, err error) {
	rawModel := strings.TrimSpace(wireModel)
	if rawModel == "" {
		rawModel = strings.TrimSpace(req.Model)
	}
	if rawModel == "" {
		rawModel = "minimax-h3-image"
	}
	spec := lookupSelfHostModelSpec(rawModel)
	effectiveModel := spec.CanonicalID
	isH3 := effectiveModel == "minimax-h3-image"

	root := resolveEffectiveSelfHostRoot(site.BaseURL, effectiveModel)
	if root == "" {
		return nil, "", "", "", nil, nil, 0, errors.New("AutoDL 云卡推理站点地址无效")
	}

	resTier := strings.ToUpper(strings.TrimSpace(req.Resolution))
	if resTier == "" {
		resTier = "2K"
	}
	aspectNorm := strings.TrimSpace(aspect)
	if aspectNorm == "" || strings.EqualFold(aspectNorm, "auto") || strings.EqualFold(aspectNorm, "smart") {
		aspectNorm = "1:1"
	}
	width, height, dimErr := ResolveCloudSelfHostDimensions(effectiveModel, aspectNorm, resTier, req.Size)
	if dimErr != nil {
		return nil, "", "", root + "/v1/images/generations", nil, nil, 400, dimErr
	}
	var minArea *int
	if isH3 {
		if req.MinGenerationArea != nil && *req.MinGenerationArea > 0 {
			v := *req.MinGenerationArea
			minArea = &v
		} else if resTier == "1K" {
			v := 1048576
			minArea = &v
		}
	}

	nCount := req.N
	if nCount <= 0 {
		if extraN := resolveSelfHostExtraInt(req.Extra, "n"); extraN != nil {
			nCount = *extraN
		}
	}
	if nCount < 1 {
		nCount = 1
	} else if nCount > 10 {
		nCount = 10
	}

	outFmt := strings.ToLower(strings.TrimSpace(req.OutputFormat))
	if outFmt == "" {
		outFmt = strings.ToLower(resolveSelfHostExtraString(req.Extra, "output_format", "outputFormat"))
	}
	if outFmt == "jpg" {
		outFmt = "jpeg"
	}
	if outFmt != "png" && outFmt != "jpeg" && outFmt != "webp" {
		outFmt = "png"
	}

	negPrompt := strings.TrimSpace(req.NegativePrompt)
	if negPrompt == "" {
		negPrompt = resolveSelfHostExtraString(req.Extra, "negative_prompt", "negativePrompt")
	}
	guidanceScale := req.GuidanceScale
	if guidanceScale == nil {
		guidanceScale = resolveSelfHostExtraFloat(req.Extra, "guidance_scale", "guidanceScale", "true_cfg_scale")
	}
	numSteps := req.NumInferenceSteps
	if numSteps == nil {
		numSteps = resolveSelfHostExtraInt(req.Extra, "num_inference_steps", "numInferenceSteps")
	}
	webhook := strings.TrimSpace(req.Webhook)
	if webhook == "" {
		webhook = resolveSelfHostExtraString(req.Extra, "webhook")
	}
	maskRef := strings.TrimSpace(req.Mask)
	if maskRef == "" {
		maskRef = resolveSelfHostExtraString(req.Extra, "mask")
	}

	seed := resolveH3Seed(req.Seed)
	lora := strings.TrimSpace(req.Lora)
	loraScale := resolveH3LoraScale(req.LoraScale)
	refs := cleanStringList(req.Refs)
	if spec.MaxRefs > 0 && len(refs) > spec.MaxRefs {
		refs = refs[:spec.MaxRefs]
	}
	wantAsync := req.Async != nil && *req.Async

	effectivePrompt := strings.TrimSpace(finalPrompt)
	if len(refs) > 0 && spec.SupportsPicTags {
		effectivePrompt = NormalizeMiniMaxH3EditPrompt(effectivePrompt, len(refs))
	}

	// 预加载参考图字节流（供 OpenAI JSON Data URI、/v1/images/edits 及降级 /edit 共用）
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
		imgBytes, mimeType, loadErr := loadH3RefImageBytes(ctx, st.DataDir(), ref, req.AllowLocalRefPaths)
		if loadErr != nil {
			return nil, "", "", root + "/v1/images/generations", nil, nil, 400, fmt.Errorf("第 %d 张参考图读取失败: %w", idx+1, loadErr)
		}
		if spec.AllowOutpaintPad && maskRef == "" && len(refs) == 1 && (strings.EqualFold(req.TaskType, "outpaint") || strings.EqualFold(loraForm, "outpaint")) {
			if padded, paddedMime, ok := buildGrayOutpaintCanvas(imgBytes, width, height); ok {
				imgBytes, mimeType = padded, paddedMime
			}
		}
		loadedRefs = append(loadedRefs, loadedRef{raw: imgBytes, mimeType: mimeType})
	}

	var loadedMask *loadedRef
	if maskRef != "" && len(loadedRefs) > 0 {
		mBytes, mMime, mErr := loadH3RefImageBytes(ctx, st.DataDir(), maskRef, req.AllowLocalRefPaths)
		if mErr != nil {
			return nil, "", "", root + "/v1/images/edits", nil, nil, 400, fmt.Errorf("蒙版图片读取失败: %w", mErr)
		}
		loadedMask = &loadedRef{raw: mBytes, mimeType: mMime}
	}

	respFmt := "b64_json"
	if wantAsync {
		respFmt = "url"
	}
	sizeStr := fmt.Sprintf("%dx%d", width, height)
	client := &http.Client{Timeout: 360 * time.Second, Transport: sharedGatewayTransport}

	// ── 1A. 若传入蒙版（mask + image）：优先走 POST /v1/images/edits (multipart/form-data)
	if loadedMask != nil && len(loadedRefs) > 0 {
		editsEndpoint := appendSelfHostAsyncQuery(root+"/v1/images/edits", wantAsync, webhook)
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		_ = writer.WriteField("model", effectiveModel)
		_ = writer.WriteField("prompt", effectivePrompt)
		_ = writer.WriteField("size", sizeStr)
		_ = writer.WriteField("aspect_ratio", aspectNorm)
		_ = writer.WriteField("image_size", resTier)
		_ = writer.WriteField("n", strconv.Itoa(nCount))
		_ = writer.WriteField("response_format", respFmt)
		_ = writer.WriteField("output_format", outFmt)
		_ = writer.WriteField("seed", strconv.FormatInt(seed, 10))
		if negPrompt != "" {
			_ = writer.WriteField("negative_prompt", negPrompt)
		}
		if guidanceScale != nil {
			_ = writer.WriteField("guidance_scale", strconv.FormatFloat(*guidanceScale, 'f', -1, 64))
		}
		if numSteps != nil && *numSteps > 0 {
			_ = writer.WriteField("num_inference_steps", strconv.Itoa(*numSteps))
		}
		if loraForm != "none" {
			_ = writer.WriteField("lora", loraForm)
			_ = writer.WriteField("lora_scale", strconv.FormatFloat(loraScale, 'f', -1, 64))
		}
		for idx, item := range loadedRefs {
			ext := ".png"
			if strings.Contains(item.mimeType, "jpeg") || strings.Contains(item.mimeType, "jpg") {
				ext = ".jpg"
			} else if strings.Contains(item.mimeType, "webp") {
				ext = ".webp"
			}
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="image_%d%s"`, idx+1, ext))
			hdr.Set("Content-Type", item.mimeType)
			part, pErr := writer.CreatePart(hdr)
			if pErr != nil {
				return nil, "", "", editsEndpoint, nil, nil, 500, pErr
			}
			if _, wErr := part.Write(item.raw); wErr != nil {
				return nil, "", "", editsEndpoint, nil, nil, 500, wErr
			}
		}
		mHdr := make(textproto.MIMEHeader)
		mHdr.Set("Content-Disposition", `form-data; name="mask"; filename="mask.png"`)
		mHdr.Set("Content-Type", loadedMask.mimeType)
		mPart, mpErr := writer.CreatePart(mHdr)
		if mpErr != nil {
			return nil, "", "", editsEndpoint, nil, nil, 500, mpErr
		}
		if _, mwErr := mPart.Write(loadedMask.raw); mwErr != nil {
			return nil, "", "", editsEndpoint, nil, nil, 500, mwErr
		}
		_ = writer.Close()

		editsSummary := map[string]any{
			"model":     effectiveModel,
			"prompt":    effectivePrompt,
			"size":      sizeStr,
			"n":         nCount,
			"seed":      seed,
			"ref_count": len(loadedRefs),
			"has_mask":  true,
			"async":     wantAsync,
		}
		eReq, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, editsEndpoint, &buf)
		if reqErr == nil {
			eReq.Header.Set("Content-Type", writer.FormDataContentType())
			applyOptionalH3Auth(eReq, site.APIKey)
			eResp, doErr := client.Do(eReq)
			if doErr != nil {
				return nil, "", "", editsEndpoint, editsSummary, nil, 0, doErr
			}
			eRaw, readErr := io.ReadAll(io.LimitReader(eResp.Body, 96<<20))
			_ = eResp.Body.Close()
			if readErr != nil {
				return nil, "", "", editsEndpoint, editsSummary, nil, eResp.StatusCode, readErr
			}
			if eResp.StatusCode != http.StatusNotFound && eResp.StatusCode != http.StatusMethodNotAllowed {
				if eResp.StatusCode < 200 || eResp.StatusCode >= 300 {
					return nil, "", "", editsEndpoint, editsSummary, map[string]any{"raw": truncateString(string(eRaw), 1000)}, eResp.StatusCode, errors.New(parseH3ErrorBody(eResp.StatusCode, eRaw))
				}
				var parsed map[string]any
				if json.Unmarshal(eRaw, &parsed) != nil {
					return nil, "", "", editsEndpoint, editsSummary, map[string]any{"raw": truncateString(string(eRaw), 1000)}, eResp.StatusCode, errors.New("自建 /v1/images/edits 接口返回非 JSON 响应")
				}
				savedURLs, upTaskID, parseErr := parseOpenAISelfHostImages(ctx, st.DataDir(), root, site.APIKey, parsed)
				if parseErr != nil {
					return nil, "", "", editsEndpoint, editsSummary, map[string]any{"raw": truncateString(string(eRaw), 1000)}, eResp.StatusCode, parseErr
				}
				if upTaskID != "" && len(savedURLs) == 0 {
					pURL := root + "/v1/images/tasks/" + url.PathEscape(upTaskID)
					respSummary = map[string]any{"status": eResp.StatusCode, "task_id": upTaskID, "poll": pURL, "model": effectiveModel}
					return nil, upTaskID, pURL, editsEndpoint, editsSummary, respSummary, eResp.StatusCode, nil
				}
				respSummary = map[string]any{"status": eResp.StatusCode, "protocol": "openai_v1_edits", "model": effectiveModel, "output_urls": savedURLs}
				return savedURLs, "", "", editsEndpoint, editsSummary, respSummary, eResp.StatusCode, nil
			}
		}
	}

	// ── 1B. 优先尝试新版统一 OpenAI Images 接口：POST /v1/images/generations
	v1Endpoint := appendSelfHostAsyncQuery(root+"/v1/images/generations", wantAsync, webhook)
	v1Payload := map[string]any{
		"model":           effectiveModel,
		"prompt":          effectivePrompt,
		"size":            sizeStr,
		"aspect_ratio":    aspectNorm,
		"image_size":      resTier,
		"n":               nCount,
		"response_format": respFmt,
		"output_format":   outFmt,
		"seed":            seed,
	}
	if negPrompt != "" {
		v1Payload["negative_prompt"] = negPrompt
	}
	if guidanceScale != nil {
		v1Payload["guidance_scale"] = *guidanceScale
	}
	if numSteps != nil && *numSteps > 0 {
		v1Payload["num_inference_steps"] = *numSteps
	}
	if len(loadedRefs) > 0 {
		refURIs := make([]string, 0, len(loadedRefs))
		for _, item := range loadedRefs {
			refURIs = append(refURIs, fmt.Sprintf("data:%s;base64,%s", item.mimeType, base64.StdEncoding.EncodeToString(item.raw)))
		}
		v1Payload["image"] = refURIs
	}
	var loraVal any = nil
	if loraForm != "none" {
		loraVal = loraForm
	}
	v1Payload["lora"] = loraVal
	v1Payload["lora_scale"] = loraScale
	if req.Extra != nil {
		for _, key := range []string{"sigmas", "output_resolution", "use_kv_cache"} {
			if val, exists := req.Extra[key]; exists && val != nil {
				v1Payload[key] = val
			}
		}
	}

	v1Summary := map[string]any{
		"model":        effectiveModel,
		"prompt":       effectivePrompt,
		"size":         sizeStr,
		"aspect_ratio": aspectNorm,
		"image_size":   resTier,
		"n":            nCount,
		"seed":         seed,
		"ref_count":    len(loadedRefs),
		"async":        wantAsync,
		"lora":         v1Payload["lora"],
		"lora_scale":   loraScale,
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
		if isH3 {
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
		if isH3 {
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
		if isH3 {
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
