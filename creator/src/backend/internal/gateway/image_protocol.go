package gateway

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ImageRequest struct {
	Ctx               context.Context
	Base              string
	APIKey            string
	OperationID       string
	Model             string
	EndpointOverride  string
	Prompt            string
	Size              string
	AspectRatio       string
	Quality           string
	ImageQuality      string
	ImageBackground   string
	Strength          string
	Negative          string
	GuidanceScale     *float64
	NumInferenceSteps *int
	OutputFormat      string
	N                 int
	Lora              string
	LoraScale         string
	Seed              string
	MinGenerationArea string
	TaskType          string
	Refs              []string
	Mask              string
	Workspace         string
	Production        bool
	Template          json.RawMessage
}

func (req ImageRequest) context() context.Context {
	if req.Ctx != nil {
		return req.Ctx
	}
	return context.Background()
}

type ImageSubmitResult struct {
	Status    int
	Data      map[string]any
	TaskID    string
	Direct    string
	Adapted   imageAdapted
	Rejection string
}

type ImagePollRequest struct {
	Ctx      context.Context
	Base     string
	APIKey   string
	TaskID   string
	Model    string
	Template json.RawMessage
}

func (req ImagePollRequest) context() context.Context {
	if req.Ctx != nil {
		return req.Ctx
	}
	return context.Background()
}

type imageProtocol interface {
	ID() string
	Submit(req ImageRequest) (ImageSubmitResult, error)
	Poll(req ImagePollRequest) (MediaPollResult, map[string]any, bool)
}

func ImageAdapterFor(base, explicit string) imageProtocol {
	switch ResolveImageProtocol(base, explicit) {
	case "template":
		return templateImageProtocol{}
	case "minimax_h3":
		return h3SelfHostImageProtocol{}
	case "dashscope":
		return dashscopeImageProtocol{}
	case "gemini":
		return geminiImageProtocol{}
	case "fal":
		return falImageProtocol{}
	default:
		return openaiImageProtocol{}
	}
}

type dashscopeLimits struct {
	maxTier int
	maxEdge int
	minEdge int
}

func dashscopePixelSize(model, size, quality string) string {
	limits := dashscopeModelLimits(model)
	tier := dashscopeQualityTier(quality)
	if tier > limits.maxTier {
		tier = limits.maxTier
	}
	ratio := dashscopeNearestRatio(size)
	width, height := dashscopeTierSize(ratio, tier)
	width, height = fitDashscopeSize(width, height, limits.maxEdge, limits.minEdge)
	return strconv.Itoa(width) + "*" + strconv.Itoa(height)
}

func dashscopeModelLimits(model string) dashscopeLimits {
	id := strings.ToLower(model)
	switch {
	case strings.Contains(id, "wan2.7-image-pro"):
		return dashscopeLimits{maxTier: 4, maxEdge: 4096, minEdge: 768}
	case strings.Contains(id, "wan2.7-image"):
		return dashscopeLimits{maxTier: 2, maxEdge: 2048, minEdge: 768}
	case strings.Contains(id, "wan2.6-image"):
		return dashscopeLimits{maxTier: 1, maxEdge: 1280, minEdge: 768}
	case strings.Contains(id, "wan2.6-t2i"):
		return dashscopeLimits{maxTier: 1, maxEdge: 1696, minEdge: 768}
	default:
		return dashscopeLimits{maxTier: 2, maxEdge: 2048, minEdge: 512}
	}
}

func dashscopeQualityTier(quality string) int {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "low", "1k":
		return 1
	case "high", "4k", "hd", "xhigh", "max":
		return 4
	default:
		return 2
	}
}

func dashscopeNearestRatio(size string) string {
	text := strings.ToLower(strings.TrimSpace(size))
	text = strings.NewReplacer("×", "x", "*", "x", " ", "").Replace(text)
	known := []string{"21:9", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "1:1"}
	for _, ratio := range known {
		if text == ratio {
			return ratio
		}
	}
	width, height, ok := dashscopePixelPair(text)
	if !ok || width <= 0 || height <= 0 {
		return "1:1"
	}
	target := float64(width) / float64(height)
	best := "1:1"
	bestGap := math.MaxFloat64
	for _, ratio := range known {
		parts := strings.Split(ratio, ":")
		left, _ := strconv.ParseFloat(parts[0], 64)
		right, _ := strconv.ParseFloat(parts[1], 64)
		gap := math.Abs(target - left/right)
		if gap < bestGap {
			bestGap = gap
			best = ratio
		}
	}
	return best
}

func dashscopePixelPair(size string) (int, int, bool) {
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, errW := strconv.Atoi(parts[0])
	height, errH := strconv.Atoi(parts[1])
	if errW != nil || errH != nil {
		return 0, 0, false
	}
	return width, height, true
}

func dashscopeTierSize(ratio string, tier int) (int, int) {
	table := map[string]map[int][2]int{
		"1:1":  {1: {1280, 1280}, 2: {2048, 2048}, 4: {4096, 4096}},
		"16:9": {1: {1696, 960}, 2: {2688, 1536}, 4: {4096, 2304}},
		"9:16": {1: {960, 1696}, 2: {1536, 2688}, 4: {2304, 4096}},
		"4:3":  {1: {1472, 1104}, 2: {2368, 1728}, 4: {4096, 3072}},
		"3:4":  {1: {1104, 1472}, 2: {1728, 2368}, 4: {3072, 4096}},
		"3:2":  {1: {1536, 1024}, 2: {2496, 1664}, 4: {3840, 2560}},
		"2:3":  {1: {1024, 1536}, 2: {1664, 2496}, 4: {2560, 3840}},
		"21:9": {1: {1792, 768}, 2: {2688, 1152}, 4: {4096, 1760}},
	}
	if sizes, ok := table[ratio]; ok {
		if size, ok := sizes[tier]; ok {
			return size[0], size[1]
		}
	}
	edge := map[int]int{1: 1280, 2: 2048, 4: 4096}[tier]
	if edge == 0 {
		edge = 2048
	}
	return edge, edge
}

func fitDashscopeSize(width, height, maxEdge, minEdge int) (int, int) {
	if width < 1 || height < 1 {
		return maxEdge, maxEdge
	}
	longEdge := width
	if height > longEdge {
		longEdge = height
	}
	if longEdge > maxEdge {
		scale := float64(maxEdge) / float64(longEdge)
		width = roundDashscope(float64(width) * scale)
		height = roundDashscope(float64(height) * scale)
	}
	if width > maxEdge {
		width = maxEdge
	}
	if height > maxEdge {
		height = maxEdge
	}
	if width < minEdge {
		width = minEdge
	}
	if height < minEdge {
		height = minEdge
	}
	return width, height
}

func roundDashscope(value float64) int {
	rounded := int(math.Round(value/16) * 16)
	if rounded < 16 {
		return 16
	}
	return rounded
}

type openaiImageProtocol struct{}

func (openaiImageProtocol) ID() string { return "openai" }

func SupportsTransparentImageBackground(protocol, model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	return protocol == "openai" &&
		(strings.HasPrefix(id, "gpt-image-1.5") ||
			(strings.HasPrefix(id, "gpt-image-2") && !strings.Contains(id, "-2k") && !strings.Contains(id, "-4k")))
}

func (openaiImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	switch H3ImageProvider(req.Base, req.Model) {
	case "metaso":
		return submitMetasoImage(req)
	case "moark":
		return submitMoarkImage(req)
	case "minimax":
		return submitMiniMaxH3Image(req)
	}
	comfly := IsComflyImageBase(req.Base)
	wireModel, size := req.Model, req.Size
	if comfly {
		switch wireModel {
		case "doubao-seedream-5-0-pro-260628":
			wireModel = "seedream-v5-pro"
		case "doubao-seedream-5-0-flash-260915":
			wireModel = "seedream-v5-flash"
		}
		if wireModel != req.Model {
			size = fitComflySeedreamSize(size)
			if size == "" {
				return ImageSubmitResult{}, MediaPrepareError{"Comfly Seedream 5.0 支持 1K～2K，请选择 1:1、3:4、4:3、9:16 或 16:9 等支持的比例"}
			}
		}
	}
	adapted := buildImagePayloadWithAspect(wireModel, req.Prompt, size, req.AspectRatio, req.Quality, req.ImageQuality, req.Refs)
	if req.ImageBackground == "transparent" {
		adapted.payload["background"] = "transparent"
		adapted.payload["output_format"] = "png"
	}
	if wireModel != req.Model {
		// The browser uses the selected model ID to restore the saved channel.
		adapted.ModelID = req.Model
	}
	if adapted.Family == "seedream" && NativeVideoProvider(req.Base) == "seedance" {
		if IsModelPEEnabled(req.Model) {
			adapted.payload["optimize_prompt_options"] = map[string]any{"mode": "standard"}
		}
		return submitArkImage(req, adapted)
	}
	if adapted.Family == "seedream" && IsModelPEEnabled(req.Model) {
		adapted.payload["optimize_prompt_options"] = map[string]any{"mode": "standard"}
	}
	if strings.EqualFold(req.Model, "qwen-image-3") && IsModelPEEnabled(req.Model) {
		adapted.payload["prompt_extend"] = true
	}
	if adapted.Family == "grok-image" && IsGrokImageBase(req.Base) {
		return submitXAIImage(req, adapted)
	}
	if isOfficialImage2(req.Base, adapted.ModelID) {
		return submitOfficialImage2(req, adapted)
	}
	if comfly {
		if wireModel == "seedream-v5-pro" || wireModel == "seedream-v5-flash" {
			adapted.payload["output_format"] = "png"
			if len(req.Refs) == 0 {
				adapted.payload["image"] = []string{}
			}
		}
		if len(req.Refs) > 0 && comflyJSONEdit(req.Model) {
			return submitUnifiedImageEdit(req, adapted)
		}
		if adapted.Family == "gemini-nano" {
			tier, _ := adapted.payload["image_size"].(string)
			adapted.payload["model"] = comflyGeminiImageModel(req.Base, req.Model, tier)
			if proModel := comflyProImagesModel(req.Model, tier); proModel != "" {
				adapted.payload["model"] = proModel
			}
		}
	}
	if !adapted.useEdits && len(req.Refs) > 0 {
		resolved, err := dashscopeImageRefs(req)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		if len(resolved) > 0 {
			adapted.payload["image"] = resolved
		}
	}
	urls := imageSubmitURLs(req.Base, adapted.useEdits, adapted.Family, req.Model)
	if override := ResolveEndpointOverride(req.Base, req.EndpointOverride); override != "" {
		urls = append([]string{override}, urls...)
	}
	status, data, err := dispatchImage(req.context(), urls, req.APIKey, adapted.payload, req.Workspace, req.Production)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	if !comfly && adapted.Family == "gemini-nano" && CanTryAnotherEndpoint(status) {
		return geminiImageProtocol{}.Submit(req)
	}
	taskID, direct := imageOutcome(data)
	return ImageSubmitResult{Status: status, Data: data, TaskID: taskID, Direct: direct, Adapted: adapted}, nil
}

func (openaiImageProtocol) Poll(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	switch H3ImageProvider(req.Base, req.Model) {
	case "metaso":
		return pollMetasoImage(req)
	case "moark":
		return pollMoarkImage(req)
	}
	root := strings.TrimRight(NormalizeGatewayBaseURL(req.Base), "/")
	taskID := url.PathEscape(req.TaskID)
	urls := []string{
		root + "/v1/images/tasks/" + taskID,
		root + "/v1/tasks/" + taskID,
		root + "/v1/images/generations/" + taskID,
		root + "/v1/images/" + taskID,
		root + "/v1/query/image_generation?task_id=" + url.QueryEscape(req.TaskID),
	}
	if IsComflyImageBase(root) {
		urls = urls[:1]
	}
	for _, endpoint := range urls {
		status, raw, err := PostModel(req.context(), http.MethodGet, endpoint, req.APIKey, nil, 3500*time.Millisecond)
		if err != nil || status < 200 || status >= 300 {
			continue
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil {
			continue
		}
		parsed, ok := ParseImagePoll(data)
		if !ok {
			continue
		}
		return parsed, data, true
	}
	return MediaPollResult{}, nil, false
}
