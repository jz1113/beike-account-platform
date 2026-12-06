package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// H3LoraItem 描述自建 MiniMax-H3-Image 服务返回的单个 LoRA 信息
type H3LoraItem struct {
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

// H3LoraCatalog 描述 GET /loras 返回结构
type H3LoraCatalog struct {
	LoraRoot   string       `json:"loraRoot"`
	ActiveLora string       `json:"activeLora"`
	Loras      []H3LoraItem `json:"loras"`
}

// SelfHostDiscoveredModel 描述英伟达自建双模型服务发现的单个模型条目
type SelfHostDiscoveredModel struct {
	ID          string
	DisplayName string
	Vendor      string
}

// IsSelfHostSupportedModel 判断模型是否属于英伟达自建双模型推理服务支持的图像模型
func IsSelfHostSupportedModel(model string) bool {
	return MiniMaxH3ImageWireModel(model) != "" || isQwenSelfHostModel(model)
}

// IsMiniMaxH3SelfHostBase 判断是否为 AutoDL / 英伟达自建双模型推理接口地址
func IsMiniMaxH3SelfHostBase(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (port == "6006" || port == "16006" || port == "6007" || port == "16007") && isSelfHostLoopback(host) {
		return true
	}
	return isSelfHostCloudDomain(host)
}

// DiscoverSelfHostModels 探测英伟达自建服务（优先 /v1/models，补充 /health，支持双端口 :6006/:6007）并返回可用模型列表
func DiscoverSelfHostModels(ctx context.Context, base, apiKey string) ([]SelfHostDiscoveredModel, error) {
	primary := resolveSelfHostRootForModel(base, "minimax-h3-image")
	if primary == "" {
		return nil, errors.New("英伟达自建推理服务地址为空")
	}
	roots := []string{primary}
	if IsMiniMaxH3SelfHostBase(base) && shouldProbeSelfHostTunnelForURL(base) {
		for _, cand := range []string{dialLocalSelfHostPort("16006", "6006"), dialLocalSelfHostPort("16007", "6007")} {
			if cand != "" && !strings.EqualFold(cand, primary) {
				roots = append(roots, cand)
			}
		}
	}

	seen := map[string]bool{}
	out := make([]SelfHostDiscoveredModel, 0, 4)
	var firstErr error
	anyOK := false
	addModel := func(item SelfHostDiscoveredModel) {
		key := strings.ToLower(strings.TrimSpace(item.ID))
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, item)
		}
	}

	for _, root := range roots {
		epOK, epFound := false, 0
		probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		if status, _, raw, err := doSelfHostHTTP(probeCtx, http.MethodGet, root+"/v1/models", "", apiKey, nil, 512<<10); err == nil && status >= 200 && status < 300 {
			epOK = true
			var parsed struct {
				Data []struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				for _, d := range parsed.Data {
					if m, ok := mapSelfHostModelItem(d.ID); ok {
						addModel(m)
						epFound++
					}
				}
			}
		}
		healthData, hErr := ProbeH3SelfHostHealth(probeCtx, root, apiKey)
		cancel()
		if hErr == nil {
			epOK = true
			if epFound == 0 {
				for _, field := range []string{"model", "backend", "h3_mode"} {
					if v, ok := healthData[field].(string); ok {
						if m, matched := mapSelfHostModelItem(v); matched {
							addModel(m)
							epFound++
						}
					}
				}
			}
			if epFound == 0 {
				addModel(SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"})
			}
		} else if firstErr == nil {
			firstErr = hErr
		}
		if epOK {
			anyOK = true
		}
	}

	if !anyOK {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("英伟达自建推理服务探测失败")
	}
	if len(out) == 0 {
		out = append(out, SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"})
	}
	return out, nil
}

// ProbeH3SelfHostHealth 探测自建 MiniMax-H3-Image 服务 /health 状态
func ProbeH3SelfHostHealth(ctx context.Context, base, apiKey string) (map[string]any, error) {
	root := h3SelfHostRoot(base)
	if root == "" {
		return nil, errors.New("MiniMax-H3 服务地址为空")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, _, raw, err := doSelfHostHTTP(probeCtx, http.MethodGet, root+"/health", "", apiKey, nil, 512<<10)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, fmt.Errorf("MiniMax-H3 鉴权失败 (HTTP %d)", status)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("MiniMax-H3 健康检查失败 (HTTP %d)", status)
	}
	data := map[string]any{}
	if json.Unmarshal(raw, &data) != nil {
		return nil, errors.New("MiniMax-H3 健康检查返回非 JSON 数据")
	}
	return data, nil
}

// FetchH3SelfHostLoras 查询云端 /loras 可用列表
func FetchH3SelfHostLoras(ctx context.Context, base, apiKey string) (H3LoraCatalog, error) {
	root := resolveSelfHostRootForModel(base, "minimax-h3-image")
	if root == "" {
		return H3LoraCatalog{}, errors.New("MiniMax-H3 服务地址为空")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, _, raw, err := doSelfHostHTTP(queryCtx, http.MethodGet, root+"/loras", "", apiKey, nil, 2<<20)
	if err != nil {
		return H3LoraCatalog{}, err
	}
	if status < 200 || status >= 300 {
		return H3LoraCatalog{}, fmt.Errorf("查询 LoRA 列表失败 (HTTP %d)", status)
	}
	return parseH3LoraCatalog(raw)
}

type h3SelfHostImageProtocol struct{}

func (h3SelfHostImageProtocol) ID() string { return "minimax_h3" }

func (h3SelfHostImageProtocol) Poll(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	if strings.TrimSpace(req.TaskID) == "" {
		return MediaPollResult{}, nil, false
	}
	root := resolveSelfHostRootForModel(req.Base, req.Model)
	if root == "" {
		return MediaPollResult{}, nil, false
	}
	ctx, cancel := context.WithTimeout(req.context(), 15*time.Second)
	defer cancel()
	statusCode, _, raw, err := doSelfHostHTTP(ctx, http.MethodGet, root+"/v1/images/tasks/"+url.PathEscape(req.TaskID), "", req.APIKey, nil, 4<<20)
	if err != nil || statusCode < 200 || statusCode >= 300 {
		return MediaPollResult{}, nil, false
	}
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) != nil {
		return MediaPollResult{}, nil, false
	}
	switch strings.ToUpper(strings.TrimSpace(NestedStatus(parsed))) {
	case "SUCCESS", "SUCCEEDED", "COMPLETED":
		imgURL, imgErr := extractSelfHostOpenAIImage(ctx, root, req.APIKey, parsed)
		if imgErr != nil {
			return MediaPollResult{Status: "FAILURE", Reason: imgErr.Error(), Progress: "0%"}, parsed, true
		}
		if imgURL != "" {
			return MediaPollResult{Status: "SUCCESS", Result: imgURL, Progress: "100%"}, parsed, true
		}
		return MediaPollResult{Status: "FAILURE", Reason: "英伟达自建任务完成但未返回图片", Progress: "0%"}, parsed, true
	case "FAILURE", "FAILED", "ERROR":
		reason := firstNonEmptySelfHostText(NestedText(parsed, "fail_reason", "failReason", "error", "message"), "英伟达自建异步生图失败")
		return MediaPollResult{Status: "FAILURE", Reason: reason, Progress: "0%"}, parsed, true
	default:
		return MediaPollResult{Status: "IN_PROGRESS"}, parsed, true
	}
}

type selfHostSubmitParams struct {
	root, modelID, family, effectivePrompt, sizeText, loraForm string
	width, height                                              int
	seed                                                       int64
	loraScale                                                  float64
	minArea                                                    *int
	isQwen                                                     bool
	loadedRefs                                                 []loadedSelfHostRef
}

func (h3SelfHostImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	modelID := firstNonEmptySelfHostText(req.Model, "minimax-h3-image")
	isQwen := isQwenSelfHostModel(modelID)
	root := resolveSelfHostRootForModel(req.Base, modelID)
	if root == "" {
		return ImageSubmitResult{}, MediaPrepareError{"英伟达自建推理服务地址未配置"}
	}
	quality := req.Quality
	if isQwen && strings.TrimSpace(quality) == "" && strings.TrimSpace(req.Size) == "" {
		quality = "low"
	}
	explicitMinArea := ""
	if !isQwen {
		explicitMinArea = req.MinGenerationArea
	}
	width, height, minArea := resolveH3SelfHostDimensions(req.AspectRatio, req.Size, quality, explicitMinArea)
	if isQwen {
		minArea = nil
	}
	lora := strings.TrimSpace(req.Lora)
	loraForm := "none"
	if lora != "" && !strings.EqualFold(lora, "none") {
		loraForm = lora
	}
	effectivePrompt := strings.TrimSpace(req.Prompt)
	if len(req.Refs) > 0 && !isQwen {
		effectivePrompt = normalizeH3SelfHostEditPrompt(effectivePrompt, len(req.Refs))
	}
	family := "minimax-h3-image"
	if isQwen {
		family = "qwen-image-2.1-turbo"
	}

	ctx, cancel := context.WithTimeout(req.context(), 300*time.Second)
	defer cancel()
	isOutpaint := strings.EqualFold(req.TaskType, "outpaint") || strings.EqualFold(loraForm, "outpaint")
	loadedRefs, loadErr := preloadSelfHostRefs(ctx, req, width, height, isQwen, isOutpaint)
	if loadErr != nil {
		return ImageSubmitResult{}, loadErr
	}

	p := selfHostSubmitParams{
		root: root, modelID: modelID, family: family, effectivePrompt: effectivePrompt,
		sizeText: fmt.Sprintf("%dx%d", width, height), loraForm: loraForm,
		width: width, height: height, seed: resolveH3SelfHostSeed(req.Seed),
		loraScale: resolveH3SelfHostLoraScale(req.LoraScale), minArea: minArea,
		isQwen: isQwen, loadedRefs: loadedRefs,
	}
	if res, handled, err := submitH3SelfHostV1(ctx, req, p); err != nil || handled {
		return res, err
	}
	return submitH3SelfHostLegacy(ctx, req, p)
}

func h3SelfHostRejectResult(status int, raw []byte, adapted imageAdapted) ImageSubmitResult {
	errData := map[string]any{}
	_ = json.Unmarshal(raw, &errData)
	msg := parseH3SelfHostError(status, errData, raw)
	return ImageSubmitResult{Status: status, Data: map[string]any{"error": msg}, Rejection: msg, Adapted: adapted}
}

func submitH3SelfHostV1(ctx context.Context, req ImageRequest, p selfHostSubmitParams) (ImageSubmitResult, bool, error) {
	v1Payload := map[string]any{
		"model": p.modelID, "prompt": p.effectivePrompt, "size": p.sizeText,
		"width": p.width, "height": p.height, "n": 1, "seed": p.seed,
		"output_format": "png", "response_format": "b64_json",
	}
	if !p.isQwen {
		var loraVal any
		if p.loraForm != "none" {
			loraVal = p.loraForm
		}
		v1Payload["lora"] = loraVal
		v1Payload["lora_scale"] = p.loraScale
		if p.minArea != nil {
			v1Payload["min_generation_area"] = *p.minArea
		}
	} else if strings.TrimSpace(req.Negative) != "" {
		v1Payload["negative_prompt"] = strings.TrimSpace(req.Negative)
	}
	if len(p.loadedRefs) > 0 {
		refURIs := make([]string, 0, len(p.loadedRefs))
		for _, item := range p.loadedRefs {
			refURIs = append(refURIs, fmt.Sprintf("data:%s;base64,%s", item.MIME, base64.StdEncoding.EncodeToString(item.Data)))
		}
		v1Payload["images"] = refURIs
	}
	v1Body, _ := json.Marshal(v1Payload)
	status, _, v1Raw, err := doSelfHostHTTP(ctx, http.MethodPost, p.root+"/v1/images/generations", "application/json", req.APIKey, bytes.NewReader(v1Body), 48<<20)
	if err != nil {
		return ImageSubmitResult{}, status != 0 || err != nil, err
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return ImageSubmitResult{}, false, nil
	}
	adapted := imageAdapted{Family: p.family, ModelID: p.modelID, Prompt: req.Prompt, Size: p.sizeText, Endpoint: "/v1/images/generations"}
	if status < 200 || status >= 300 {
		return h3SelfHostRejectResult(status, v1Raw, adapted), true, nil
	}
	var parsed map[string]any
	if json.Unmarshal(v1Raw, &parsed) != nil {
		return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "英伟达自建接口返回非 JSON 数据"}, Adapted: adapted}, true, nil
	}
	imgURL, imgErr := extractSelfHostOpenAIImage(ctx, p.root, req.APIKey, parsed)
	if imgErr != nil {
		return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": imgErr.Error()}, Rejection: imgErr.Error(), Adapted: adapted}, true, nil
	}
	if imgURL != "" {
		return ImageSubmitResult{
			Status: status, Data: map[string]any{"size": p.sizeText, "protocol": "openai_v1", "model": p.modelID},
			Direct: imgURL, Adapted: adapted,
		}, true, nil
	}
	if tid, ok := parsed["task_id"].(string); ok && strings.TrimSpace(tid) != "" {
		return ImageSubmitResult{Status: status, Data: parsed, TaskID: strings.TrimSpace(tid), Adapted: adapted}, true, nil
	}
	return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "英伟达自建接口未返回有效图片"}, Adapted: adapted}, true, nil
}

func submitH3SelfHostLegacy(ctx context.Context, req ImageRequest, p selfHostSubmitParams) (ImageSubmitResult, error) {
	var (
		endpointPath, contentType string
		bodyReader                *bytes.Reader
	)
	if len(p.loadedRefs) == 0 {
		endpointPath, contentType = "/generate", "application/json"
		payload := map[string]any{"prompt": p.effectivePrompt, "width": p.width, "height": p.height, "seed": p.seed}
		if !p.isQwen {
			var loraVal any
			if p.loraForm != "none" {
				loraVal = p.loraForm
			}
			payload["lora"] = loraVal
			payload["lora_scale"] = p.loraScale
			if p.minArea != nil {
				payload["min_generation_area"] = *p.minArea
			}
		}
		rawBody, _ := json.Marshal(payload)
		bodyReader = bytes.NewReader(rawBody)
	} else {
		endpointPath = "/edit"
		var bErr error
		bodyReader, contentType, bErr = buildH3SelfHostEditBody(p.loadedRefs, p.effectivePrompt, p.width, p.height, p.seed, p.isQwen, p.loraForm, p.loraScale, p.minArea)
		if bErr != nil {
			return ImageSubmitResult{}, bErr
		}
	}
	status, hdr, raw, err := doSelfHostHTTP(ctx, http.MethodPost, p.root+endpointPath, contentType, req.APIKey, bodyReader, 48<<20)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	adapted := imageAdapted{Family: p.family, ModelID: p.modelID, Prompt: req.Prompt, Size: p.sizeText, Endpoint: endpointPath}
	if status < 200 || status >= 300 {
		return h3SelfHostRejectResult(status, raw, adapted), nil
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(hdr.Get("Content-Type"))), "image/") {
		return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "英伟达自建服务未返回有效图片流"}}, nil
	}
	data := map[string]any{
		"size": p.sizeText, "x_inference_time": hdr.Get("X-Inference-Time"),
		"x_active_lora": hdr.Get("X-Active-LoRA"), "x_lora_scale": hdr.Get("X-LoRA-Scale"),
	}
	return ImageSubmitResult{Status: status, Data: data, Direct: DataImageURL(base64.StdEncoding.EncodeToString(raw)), Adapted: adapted}, nil
}
