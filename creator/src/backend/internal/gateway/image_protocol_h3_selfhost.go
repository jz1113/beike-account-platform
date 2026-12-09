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
	"strconv"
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

// IsSelfHostSupportedModel 判断模型是否属于 AutoDL 云卡统一网关支持的 4 款图像模型
func IsSelfHostSupportedModel(model string) bool {
	return isMiniMaxH3SelfHostModel(model) ||
		isMossSelfHostModel(model) ||
		isQwenSelfHostModel(model) ||
		isFluxKleinSelfHostModel(model)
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

// DiscoverSelfHostModels 探测 AutoDL 云卡服务（优先 /v1/models，补充 /health，支持统一网关及显式隧道）并返回可用模型列表
func DiscoverSelfHostModels(ctx context.Context, base, apiKey string) ([]SelfHostDiscoveredModel, error) {
	primary := resolveSelfHostRootForModel(base, "minimax-h3-image")
	if primary == "" {
		return nil, errors.New("AutoDL 云卡推理服务地址为空")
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
	out := make([]SelfHostDiscoveredModel, 0, 6)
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
		if status, _, raw, err := doSelfHostHTTP(probeCtx, http.MethodGet, root+"/v1/models", "", apiKey, nil, 512<<10); err == nil {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				cancel()
				return nil, fmt.Errorf("AutoDL 云卡鉴权失败 (HTTP %d)，请核对云端 api_keys.env 中的 Bearer Key", status)
			}
			if status >= 200 && status < 300 {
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
		}
		healthData, hErr := ProbeH3SelfHostHealth(probeCtx, root, apiKey)
		cancel()
		if hErr == nil {
			epOK = true
			if epFound == 0 {
				if modelsArr, ok := healthData["models"].([]any); ok {
					for _, rawID := range modelsArr {
						if s, ok := rawID.(string); ok {
							if m, matched := mapSelfHostModelItem(s); matched {
								addModel(m)
								epFound++
							}
						}
					}
				}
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
				if _, hasWorkers := healthData["workers"].(map[string]any); hasWorkers {
					for _, id := range []string{"minimax-h3-image", "moss-image-sft", "qwen-image-2.1-turbo", "flux.2-klein-4b"} {
						if m, ok := mapSelfHostModelItem(id); ok {
							addModel(m)
						}
					}
				} else {
					addModel(SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"})
				}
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
		return nil, errors.New("AutoDL 云卡推理服务探测失败")
	}
	if len(out) == 0 {
		out = append(out, SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"})
	}
	return out, nil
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
	ctx, cancel := context.WithTimeout(req.context(), 150*time.Second)
	defer cancel()
	statusCode, _, raw, err := doSelfHostHTTP(ctx, http.MethodGet, root+"/v1/images/tasks/"+url.PathEscape(req.TaskID), "", req.APIKey, nil, 32<<20)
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
		return MediaPollResult{Status: "IN_PROGRESS", Progress: firstNonEmptySelfHostText(NestedText(parsed, "progress"), "15%")}, parsed, true
	}
}

type selfHostSubmitParams struct {
	root, modelID, family, effectivePrompt, sizeText, aspectRatio, imageSize, outputFormat, loraForm string
	width, height, n                                                                                 int
	seed                                                                                             int64
	loraScale                                                                                        float64
	guidanceScale                                                                                    *float64
	numSteps                                                                                         *int
	minArea                                                                                          *int
	isH3                                                                                             bool
	loadedRefs                                                                                       []loadedSelfHostRef
	loadedMask                                                                                       *loadedSelfHostRef
}

func (h3SelfHostImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	rawModel := firstNonEmptySelfHostText(req.Model, "minimax-h3-image")
	spec := lookupSelfHostModelSpec(rawModel)
	modelID := spec.CanonicalID
	isH3 := modelID == "minimax-h3-image"

	root := resolveSelfHostRootForModel(req.Base, modelID)
	if root == "" {
		return ImageSubmitResult{}, MediaPrepareError{"AutoDL 云卡推理服务地址未配置"}
	}
	width, height, tier, dimErr := resolveCloudSelfHostDimensions(modelID, req.AspectRatio, req.Size, req.Quality, req.ImageQuality)
	if dimErr != nil {
		return ImageSubmitResult{}, dimErr
	}
	var minArea *int
	if isH3 {
		if v, err := strconv.Atoi(strings.TrimSpace(req.MinGenerationArea)); err == nil && v > 0 {
			minArea = &v
		} else if tier == "1K" {
			v := 1048576
			minArea = &v
		}
	}

	lora := strings.TrimSpace(req.Lora)
	loraForm := "none"
	if lora != "" && !strings.EqualFold(lora, "none") {
		loraForm = lora
	}
	refs := req.Refs
	if spec.MaxRefs > 0 && len(refs) > spec.MaxRefs {
		refs = refs[:spec.MaxRefs]
	}
	effectivePrompt := strings.TrimSpace(req.Prompt)
	if len(refs) > 0 && spec.SupportsPicTags {
		effectivePrompt = normalizeH3SelfHostEditPrompt(effectivePrompt, len(refs))
	}

	ctx, cancel := context.WithTimeout(req.context(), 360*time.Second)
	defer cancel()
	isOutpaint := spec.AllowOutpaintPad && (strings.EqualFold(req.TaskType, "outpaint") || strings.EqualFold(loraForm, "outpaint"))
	refReq := req
	refReq.Refs = refs
	loadedRefs, loadErr := preloadSelfHostRefs(ctx, refReq, width, height, isOutpaint)
	if loadErr != nil {
		return ImageSubmitResult{}, loadErr
	}
	var loadedMask *loadedSelfHostRef
	if maskStr := strings.TrimSpace(req.Mask); maskStr != "" && len(loadedRefs) > 0 {
		mFile, mErr := LoadEditImage(ctx, maskStr, 0, req.Workspace, req.Production)
		if mErr != nil {
			return ImageSubmitResult{}, mErr
		}
		loadedMask = &loadedSelfHostRef{Data: mFile.Data, MIME: mFile.MIME, Filename: mFile.Filename}
	}

	nCount := req.N
	if nCount < 1 {
		nCount = 1
	} else if nCount > 10 {
		nCount = 10
	}
	outFmt := strings.ToLower(strings.TrimSpace(req.OutputFormat))
	if outFmt == "jpg" {
		outFmt = "jpeg"
	}
	if outFmt != "png" && outFmt != "jpeg" && outFmt != "webp" {
		// 自建默认使用 WebP，可将 4K 图体积从 ~10MB 压缩至 ~1MB，大幅提速外网回传
		outFmt = "webp"
	}
	asp := strings.TrimSpace(req.AspectRatio)
	if asp == "" || strings.EqualFold(asp, "auto") || strings.EqualFold(asp, "smart") {
		asp = "1:1"
	}
	var gScale *float64
	if req.GuidanceScale != nil {
		v := *req.GuidanceScale
		gScale = &v
	}
	var stepsPtr *int
	if req.NumInferenceSteps != nil && *req.NumInferenceSteps > 0 {
		v := *req.NumInferenceSteps
		stepsPtr = &v
	}

	p := selfHostSubmitParams{
		root: root, modelID: modelID, family: modelID, effectivePrompt: effectivePrompt,
		sizeText: fmt.Sprintf("%dx%d", width, height), aspectRatio: asp, imageSize: tier,
		outputFormat: outFmt, loraForm: loraForm,
		width: width, height: height, n: nCount, seed: resolveH3SelfHostSeed(req.Seed),
		loraScale: resolveH3SelfHostLoraScale(req.LoraScale), guidanceScale: gScale,
		numSteps: stepsPtr, minArea: minArea, isH3: isH3,
		loadedRefs: loadedRefs, loadedMask: loadedMask,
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
	var (
		endpointPath string
		contentType  string
		reqBody      *bytes.Reader
	)
	if p.loadedMask != nil && len(p.loadedRefs) > 0 {
		var bErr error
		reqBody, contentType, bErr = buildCloudSelfHostV1EditsBody(p, req)
		if bErr != nil {
			return ImageSubmitResult{}, true, bErr
		}
		endpointPath = "/v1/images/edits"
	} else {
		endpointPath = "/v1/images/generations"
		contentType = "application/json"
		v1Payload := map[string]any{
			"model": p.modelID, "prompt": p.effectivePrompt, "size": p.sizeText,
			"aspect_ratio": p.aspectRatio, "image_size": p.imageSize,
			"n": p.n, "seed": p.seed,
			"output_format": p.outputFormat, "response_format": "url",
		}
		var loraVal any
		if p.loraForm != "" && p.loraForm != "none" {
			loraVal = p.loraForm
		}
		v1Payload["lora"] = loraVal
		v1Payload["lora_scale"] = p.loraScale
		if strings.TrimSpace(req.Negative) != "" {
			v1Payload["negative_prompt"] = strings.TrimSpace(req.Negative)
		}
		if p.guidanceScale != nil {
			v1Payload["guidance_scale"] = *p.guidanceScale
		}
		if p.numSteps != nil && *p.numSteps > 0 {
			v1Payload["num_inference_steps"] = *p.numSteps
		}
		if len(p.loadedRefs) > 0 {
			refURIs := make([]string, 0, len(p.loadedRefs))
			for _, item := range p.loadedRefs {
				refURIs = append(refURIs, fmt.Sprintf("data:%s;base64,%s", item.MIME, base64.StdEncoding.EncodeToString(item.Data)))
			}
			v1Payload["image"] = refURIs
		}
		v1Bytes, _ := json.Marshal(v1Payload)
		reqBody = bytes.NewReader(v1Bytes)
	}

	status, _, v1Raw, err := doSelfHostHTTP(ctx, http.MethodPost, p.root+endpointPath+"?async=true", contentType, req.APIKey, reqBody, 48<<20)
	if err != nil {
		return ImageSubmitResult{}, status != 0 || err != nil, err
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return ImageSubmitResult{}, false, nil
	}
	adapted := imageAdapted{Family: p.family, ModelID: p.modelID, Prompt: req.Prompt, Size: p.sizeText, Endpoint: endpointPath}
	if status < 200 || status >= 300 {
		return h3SelfHostRejectResult(status, v1Raw, adapted), true, nil
	}
	var parsed map[string]any
	if json.Unmarshal(v1Raw, &parsed) != nil {
		return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "AutoDL 云卡接口返回非 JSON 数据"}, Adapted: adapted}, true, nil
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
	return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "AutoDL 云卡接口未返回有效图片"}, Adapted: adapted}, true, nil
}

func submitH3SelfHostLegacy(ctx context.Context, req ImageRequest, p selfHostSubmitParams) (ImageSubmitResult, error) {
	var (
		endpointPath, contentType string
		bodyReader                *bytes.Reader
	)
	if len(p.loadedRefs) == 0 {
		endpointPath, contentType = "/generate", "application/json"
		payload := map[string]any{"prompt": p.effectivePrompt, "width": p.width, "height": p.height, "seed": p.seed}
		if p.isH3 {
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
		bodyReader, contentType, bErr = buildH3SelfHostEditBody(p.loadedRefs, p.effectivePrompt, p.width, p.height, p.seed, p.isH3, p.loraForm, p.loraScale, p.minArea)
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
