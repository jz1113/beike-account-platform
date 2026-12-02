package gateway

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
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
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

// IsMiniMaxH3SelfHostBase 判断是否为 AutoDL 自建 MiniMax-H3-Image 接口地址
func IsMiniMaxH3SelfHostBase(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if u.Port() == "6006" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return true
	}
	return strings.HasSuffix(host, ".seetacloud.com") || host == "seetacloud.com"
}

func h3SelfHostRoot(base string) string {
	return strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
}

func applyH3OptionalBearer(req *http.Request, apiKey string) {
	k := strings.TrimSpace(apiKey)
	low := strings.ToLower(k)
	if k != "" && !strings.EqualFold(k, "none") && !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		req.Header.Set("Authorization", "Bearer "+k)
	}
}

// ProbeH3SelfHostHealth 探测自建 MiniMax-H3-Image 服务 /health 状态
func ProbeH3SelfHostHealth(ctx context.Context, base, apiKey string) (map[string]any, error) {
	root := h3SelfHostRoot(base)
	if root == "" {
		return nil, errors.New("MiniMax-H3 服务地址为空")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, root+"/health", nil)
	if err != nil {
		return nil, err
	}
	applyH3OptionalBearer(req, apiKey)
	resp, err := ModelHTTP(probeCtx).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("MiniMax-H3 鉴权失败 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MiniMax-H3 健康检查失败 (HTTP %d)", resp.StatusCode)
	}
	data := map[string]any{}
	if json.Unmarshal(raw, &data) != nil {
		return nil, errors.New("MiniMax-H3 健康检查返回非 JSON 数据")
	}
	return data, nil
}

// FetchH3SelfHostLoras 查询云端 /loras 可用列表
func FetchH3SelfHostLoras(ctx context.Context, base, apiKey string) (H3LoraCatalog, error) {
	root := h3SelfHostRoot(base)
	if root == "" {
		return H3LoraCatalog{}, errors.New("MiniMax-H3 服务地址为空")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(queryCtx, http.MethodGet, root+"/loras", nil)
	if err != nil {
		return H3LoraCatalog{}, err
	}
	applyH3OptionalBearer(req, apiKey)
	resp, err := ModelHTTP(queryCtx).Do(req)
	if err != nil {
		return H3LoraCatalog{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return H3LoraCatalog{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return H3LoraCatalog{}, fmt.Errorf("查询 LoRA 列表失败 (HTTP %d)", resp.StatusCode)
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
		return H3LoraCatalog{}, err
	}
	out := H3LoraCatalog{LoraRoot: parsed.LoraRoot, ActiveLora: parsed.ActiveLora, Loras: make([]H3LoraItem, 0, len(parsed.Loras))}
	for _, item := range parsed.Loras {
		ex := strings.TrimSpace(item.ExamplePrompt)
		if ex == "" {
			ex = strings.TrimSpace(item.ExamplePromptCam)
		}
		cover := strings.TrimSpace(item.CoverURL)
		if cover == "" {
			cover = strings.TrimSpace(item.CoverURLCam)
		}
		out.Loras = append(out.Loras, H3LoraItem{
			Alias: item.Alias, Filename: item.Filename, Path: item.Path, SizeMB: item.SizeMB, IsActive: item.IsActive,
			Title: strings.TrimSpace(item.Title), Badge: strings.TrimSpace(item.Badge),
			Description: strings.TrimSpace(item.Description), ExamplePrompt: ex, CoverURL: cover,
		})
	}
	return out, nil
}

type h3SelfHostImageProtocol struct{}

func (h3SelfHostImageProtocol) ID() string { return "minimax_h3" }

func (h3SelfHostImageProtocol) Poll(ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	return MediaPollResult{}, nil, false
}

func (h3SelfHostImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	root := h3SelfHostRoot(req.Base)
	if root == "" {
		return ImageSubmitResult{}, MediaPrepareError{"MiniMax-H3-Image 服务地址未配置"}
	}
	width, height, minArea := resolveH3SelfHostDimensions(req.AspectRatio, req.Size, req.Quality, req.MinGenerationArea)
	seed := resolveH3SelfHostSeed(req.Seed)
	lora := strings.TrimSpace(req.Lora)
	loraScale := resolveH3SelfHostLoraScale(req.LoraScale)

	ctx, cancel := context.WithTimeout(req.context(), 300*time.Second)
	defer cancel()

	var httpReq *http.Request
	var endpointPath string
	var err error
	if len(req.Refs) == 0 {
		endpointPath = "/generate"
		var loraVal any = nil
		if lora != "" && !strings.EqualFold(lora, "none") {
			loraVal = lora
		}
		payload := map[string]any{
			"prompt": req.Prompt, "width": width, "height": height,
			"seed": seed, "lora": loraVal, "lora_scale": loraScale,
		}
		if minArea != nil {
			payload["min_generation_area"] = *minArea
		}
		rawBody, _ := json.Marshal(payload)
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, root+endpointPath, bytes.NewReader(rawBody))
		if err != nil {
			return ImageSubmitResult{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
	} else {
		endpointPath = "/edit"
		editPrompt := normalizeH3SelfHostEditPrompt(req.Prompt, len(req.Refs))
		loraForm := "none"
		if lora != "" && !strings.EqualFold(lora, "none") {
			loraForm = lora
		}
		bodyReader, contentType, bErr := buildH3SelfHostEditBody(ctx, req, editPrompt, width, height, seed, loraForm, loraScale, minArea)
		if bErr != nil {
			return ImageSubmitResult{}, bErr
		}
		httpReq, err = http.NewRequestWithContext(ctx, http.MethodPost, root+endpointPath, bodyReader)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		httpReq.Header.Set("Content-Type", contentType)
	}

	applyH3OptionalBearer(httpReq, req.APIKey)
	resp, err := ModelHTTP(ctx).Do(httpReq)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 48<<20))
	if err != nil {
		return ImageSubmitResult{}, err
	}
	sizeText := fmt.Sprintf("%dx%d", width, height)
	adapted := imageAdapted{Family: "minimax-h3-image", ModelID: req.Model, Prompt: req.Prompt, Size: sizeText, Endpoint: endpointPath}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errData := map[string]any{}
		_ = json.Unmarshal(raw, &errData)
		msg := parseH3SelfHostError(resp.StatusCode, errData, raw)
		return ImageSubmitResult{Status: resp.StatusCode, Data: map[string]any{"error": msg}, Rejection: msg, Adapted: adapted}, nil
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "image/") {
		return ImageSubmitResult{Status: http.StatusBadGateway, Data: map[string]any{"error": "MiniMax-H3 未返回有效图片流"}}, nil
	}
	directURL := DataImageURL(base64.StdEncoding.EncodeToString(raw))
	data := map[string]any{
		"size": sizeText, "x_inference_time": resp.Header.Get("X-Inference-Time"),
		"x_active_lora": resp.Header.Get("X-Active-LoRA"), "x_lora_scale": resp.Header.Get("X-LoRA-Scale"),
	}
	return ImageSubmitResult{Status: resp.StatusCode, Data: data, Direct: directURL, Adapted: adapted}, nil
}

func buildH3SelfHostEditBody(ctx context.Context, req ImageRequest, prompt string, w, h int, seed int64, lora string, loraScale float64, minArea *int) (*bytes.Reader, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("prompt", prompt)
	_ = writer.WriteField("width", strconv.Itoa(w))
	_ = writer.WriteField("height", strconv.Itoa(h))
	_ = writer.WriteField("seed", strconv.FormatInt(seed, 10))
	_ = writer.WriteField("lora", lora)
	_ = writer.WriteField("lora_scale", strconv.FormatFloat(loraScale, 'f', -1, 64))
	if minArea != nil {
		_ = writer.WriteField("min_generation_area", strconv.Itoa(*minArea))
	}
	for idx, ref := range req.Refs {
		file, err := LoadEditImage(ctx, ref, idx, req.Workspace, req.Production)
		if err != nil {
			return nil, "", err
		}
		data, mimeType, filename := file.Data, file.MIME, file.Filename
		if len(req.Refs) == 1 && (strings.EqualFold(req.TaskType, "outpaint") || strings.EqualFold(lora, "outpaint")) {
			if padded, ok := makeH3OutpaintCanvas(data, w, h); ok {
				data, mimeType, filename = padded, "image/png", "outpaint_canvas.png"
			}
		}
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="images"; filename="%s"`, filename))
		hdr.Set("Content-Type", mimeType)
		part, pErr := writer.CreatePart(hdr)
		if pErr != nil {
			return nil, "", MediaPrepareError{"MiniMax-H3 编辑请求组装失败"}
		}
		if _, wErr := part.Write(data); wErr != nil {
			return nil, "", MediaPrepareError{"MiniMax-H3 编辑请求组装失败"}
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", MediaPrepareError{"MiniMax-H3 编辑请求组装失败"}
	}
	return bytes.NewReader(buf.Bytes()), writer.FormDataContentType(), nil
}

func makeH3OutpaintCanvas(raw []byte, targetW, targetH int) ([]byte, bool) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, false
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || (b.Dx() >= targetW && b.Dy() >= targetH) {
		return raw, false
	}
	canvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 128, G: 128, B: 128, A: 255}}, image.Point{}, draw.Src)
	offX, offY := (targetW-b.Dx())/2, (targetH-b.Dy())/2
	draw.Draw(canvas, image.Rect(offX, offY, offX+b.Dx(), offY+b.Dy()), img, b.Min, draw.Over)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return raw, false
	}
	return buf.Bytes(), true
}

func resolveH3SelfHostDimensions(aspect, rawSize, quality, rawMinArea string) (int, int, *int) {
	round64 := func(v int) int {
		r := ((v + 32) / 64) * 64
		if r < 512 {
			return 512
		}
		if r > 4096 {
			return 4096
		}
		return r
	}
	var explicitMin *int
	if v, err := strconv.Atoi(strings.TrimSpace(rawMinArea)); err == nil && v > 0 {
		explicitMin = &v
	}
	if w, h, ok := parsePixelSize(strings.ToLower(strings.TrimSpace(rawSize))); ok && w >= 256 && h >= 256 && w <= 4096 && h <= 4096 {
		return round64(w), round64(h), explicitMin
	}
	tier := strings.ToUpper(strings.TrimSpace(rawSize))
	if tier != "1K" && tier != "2K" && tier != "4K" {
		tier = map[string]string{"low": "1K", "medium": "2K", "high": "4K"}[strings.ToLower(strings.TrimSpace(quality))]
		if tier == "" {
			tier = "2K"
		}
	}
	if explicitMin == nil && tier == "1K" {
		v := 1048576
		explicitMin = &v
	}
	asp := strings.TrimSpace(aspect)
	if asp == "" || asp == "auto" || asp == "smart" {
		asp = "1:1"
	}
	sizes := map[string]map[string][2]int{
		"1K": {"1:1": {1024, 1024}, "3:4": {896, 1152}, "4:3": {1152, 896}, "16:9": {1344, 768}, "9:16": {768, 1344}, "3:2": {1216, 832}, "2:3": {832, 1216}, "21:9": {1536, 640}},
		"2K": {"1:1": {1536, 1536}, "3:4": {1344, 1792}, "4:3": {1792, 1344}, "16:9": {2048, 1152}, "9:16": {1152, 2048}, "3:2": {1792, 1216}, "2:3": {1216, 1792}, "21:9": {2304, 960}},
		"4K": {"1:1": {2048, 2048}, "3:4": {1792, 2432}, "4:3": {2432, 1792}, "16:9": {2688, 1536}, "9:16": {1536, 2688}, "3:2": {2432, 1600}, "2:3": {1600, 2432}, "21:9": {3072, 1280}},
	}
	if pair, ok := sizes[tier][asp]; ok {
		return pair[0], pair[1], explicitMin
	}
	return sizes[tier]["1:1"][0], sizes[tier]["1:1"][1], explicitMin
}

var h3SelfHostPicRe = regexp.MustCompile(`(?i)(?:@?(?:图片|图|image)\s*(\d+))`)

func normalizeH3SelfHostEditPrompt(prompt string, refCount int) string {
	trimmed := strings.TrimSpace(prompt)
	if refCount <= 0 {
		return trimmed
	}
	converted := h3SelfHostPicRe.ReplaceAllStringFunc(trimmed, func(m string) string {
		sub := h3SelfHostPicRe.FindStringSubmatch(m)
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

func resolveH3SelfHostSeed(raw string) int64 {
	if v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && v >= 0 {
		return v
	}
	var b [4]byte
	if _, err := rand.Read(b[:]); err == nil {
		return int64(binary.BigEndian.Uint32(b[:]) & 0x7fffffff)
	}
	return 42
}

func resolveH3SelfHostLoraScale(raw string) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
		if v < 0 {
			return 0
		}
		if v > 2 {
			return 2
		}
		return v
	}
	return 1.0
}

func parseH3SelfHostError(status int, data map[string]any, raw []byte) string {
	if detail, ok := data["detail"].(string); ok && detail != "" {
		return detail
	}
	if items, ok := data["detail"].([]any); ok && len(items) > 0 {
		msgs := make([]string, 0, len(items))
		for _, item := range items {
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
	if msg := ImageUpstreamError(data, status); msg != "" {
		return msg
	}
	return fmt.Sprintf("MiniMax-H3 请求失败 (HTTP %d): %s", status, strings.TrimSpace(string(raw)))
}
