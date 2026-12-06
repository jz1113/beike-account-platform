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
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type loadedSelfHostRef struct {
	Data     []byte
	MIME     string
	Filename string
}

type rawH3LoraCatalog struct {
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

func firstNonEmptySelfHostText(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func isQwenSelfHostModel(model string) bool {
	low := strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(low, "qwen-image-2.1") ||
		strings.Contains(low, "qwen-image-2-1") ||
		strings.Contains(low, "qwen_image_21") ||
		strings.Contains(low, "qwen21")
}

func isSelfHostLoopback(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isSelfHostCloudDomain(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return strings.HasSuffix(h, ".seetacloud.com") || h == "seetacloud.com" ||
		strings.HasSuffix(h, ".autodl.com") || h == "autodl.com" ||
		strings.HasSuffix(h, ".autodl.pro") || h == "autodl.pro"
}

func dialLocalSelfHostPort(ports ...string) string {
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

func h3SelfHostRoot(base string) string {
	return strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
}

func resolveSelfHostRootForModel(base, model string) string {
	isQwen := isQwenSelfHostModel(model)
	if isQwen {
		for _, envKey := range []string{"QWEN_IMAGE_SELFHOST_URL", "QWEN_IMAGE_BASE_URL"} {
			if r := h3SelfHostRoot(os.Getenv(envKey)); r != "" {
				return r
			}
		}
	} else if r := h3SelfHostRoot(os.Getenv("MINIMAX_H3_SELFHOST_URL")); r != "" {
		return r
	}

	root := h3SelfHostRoot(base)
	if r := h3SelfHostRoot(os.Getenv("NVIDIA_SELFHOST_URL")); r != "" && (root == "" || IsMiniMaxH3SelfHostBase(root)) {
		if !isQwen {
			return r
		}
		// Qwen 不被 NVIDIA_SELFHOST_URL 直接拦截返回：保留显式 :6007/:16007 端口，并允许探测本地 Qwen 隧道端口。
		u, err := url.Parse(root)
		if err != nil || !isSelfHostLoopback(u.Hostname()) || (u.Port() != "6007" && u.Port() != "16007") {
			root = r
		}
	}

	u, err := url.Parse(root)
	if err != nil {
		return root
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if isQwen {
		if isSelfHostLoopback(host) && (port == "6007" || port == "16007") {
			return root
		}
		if (isSelfHostCloudDomain(host) && allowSelfHostLocalTunnel()) || (isSelfHostLoopback(host) && (port == "6006" || port == "16006")) {
			if local := dialLocalSelfHostPort("16007", "6007"); local != "" {
				return local
			}
		}
		return root
	}
	if isSelfHostLoopback(host) && (port == "6006" || port == "16006") {
		return root
	}
	if (isSelfHostCloudDomain(host) && allowSelfHostLocalTunnel()) || (isSelfHostLoopback(host) && (port == "6007" || port == "16007")) {
		if local := dialLocalSelfHostPort("16006", "6006"); local != "" {
			return local
		}
	}
	return root
}

func applyH3OptionalBearer(req *http.Request, apiKey string) {
	k := strings.TrimSpace(apiKey)
	low := strings.ToLower(k)
	if k != "" && !strings.EqualFold(k, "none") && !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		req.Header.Set("Authorization", "Bearer "+k)
	}
}

func doSelfHostHTTP(ctx context.Context, method, endpoint, contentType, apiKey string, body io.Reader, limit int64) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	applyH3OptionalBearer(req, apiKey)
	resp, err := ModelHTTP(ctx).Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, err
	}
	return resp.StatusCode, resp.Header, raw, nil
}

func mapSelfHostModelItem(raw string) (SelfHostDiscoveredModel, bool) {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	if s == "" || low == "dall-e-3" || low == "dall-e-2" {
		return SelfHostDiscoveredModel{}, false
	}
	if isQwenSelfHostModel(low) {
		return SelfHostDiscoveredModel{ID: "qwen-image-2.1-turbo", DisplayName: "Qwen-Image-2.1-Turbo", Vendor: "alibaba"}, true
	}
	if strings.Contains(low, "minimax-h3-image") || strings.Contains(low, "minimax_h3") || strings.Contains(low, "minimaxai/minimax-h3-image") {
		return SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"}, true
	}
	return SelfHostDiscoveredModel{ID: s, DisplayName: s, Vendor: "local"}, true
}

func parseH3LoraCatalog(raw []byte) (H3LoraCatalog, error) {
	var parsed rawH3LoraCatalog
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return H3LoraCatalog{}, err
	}
	out := H3LoraCatalog{LoraRoot: parsed.LoraRoot, ActiveLora: parsed.ActiveLora, Loras: make([]H3LoraItem, 0, len(parsed.Loras))}
	for _, item := range parsed.Loras {
		out.Loras = append(out.Loras, H3LoraItem{
			Alias: item.Alias, Filename: item.Filename, Path: item.Path, SizeMB: item.SizeMB, IsActive: item.IsActive,
			Title: strings.TrimSpace(item.Title), Badge: strings.TrimSpace(item.Badge),
			Description:   strings.TrimSpace(item.Description),
			ExamplePrompt: firstNonEmptySelfHostText(item.ExamplePrompt, item.ExamplePromptCam),
			CoverURL:      firstNonEmptySelfHostText(item.CoverURL, item.CoverURLCam),
		})
	}
	return out, nil
}

func extractSelfHostOpenAIImage(ctx context.Context, root, apiKey string, parsed map[string]any) (string, error) {
	var items []any
	if arr, ok := parsed["data"].([]any); ok {
		items = arr
	} else if nested, ok := parsed["data"].(map[string]any); ok {
		if arr, ok := nested["data"].([]any); ok {
			items = arr
		}
	}
	for _, rawItem := range items {
		obj, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		if b64, ok := obj["b64_json"].(string); ok && strings.TrimSpace(b64) != "" {
			b64 = strings.TrimSpace(b64)
			if strings.HasPrefix(b64, "data:") {
				return b64, nil
			}
			return DataImageURL(b64), nil
		}
		if imgURL, ok := obj["url"].(string); ok && strings.TrimSpace(imgURL) != "" {
			imgURL = strings.TrimSpace(imgURL)
			if strings.HasPrefix(imgURL, "/") {
				imgURL = strings.TrimRight(root, "/") + imgURL
			}
			// 自建本机图片地址拉取转 DataURL，避免浏览器或公网环境无法访问 127.0.0.1 死链；外链则剥离 apiKey 并校验 SSRF
			status, _, imgBytes, dErr := fetchSelfHostResultImage(ctx, root, imgURL, apiKey)
			if dErr != nil {
				return "", fmt.Errorf("拉取自建图片失败: %w", dErr)
			}
			if status < 200 || status >= 300 {
				return "", fmt.Errorf("拉取自建图片失败 (HTTP %d)", status)
			}
			if len(imgBytes) == 0 {
				return "", errors.New("拉取自建图片内容为空")
			}
			return DataImageURL(base64.StdEncoding.EncodeToString(imgBytes)), nil
		}
	}
	return "", nil
}

func preloadSelfHostRefs(ctx context.Context, req ImageRequest, width, height int, isQwen, isOutpaint bool) ([]loadedSelfHostRef, error) {
	if len(req.Refs) == 0 {
		return nil, nil
	}
	loaded := make([]loadedSelfHostRef, 0, len(req.Refs))
	for idx, ref := range req.Refs {
		file, loadErr := LoadEditImage(ctx, ref, idx, req.Workspace, req.Production)
		if loadErr != nil {
			return nil, loadErr
		}
		data, mimeType, filename := file.Data, file.MIME, file.Filename
		if !isQwen && len(req.Refs) == 1 && isOutpaint {
			if padded, ok := makeH3OutpaintCanvas(data, width, height); ok {
				data, mimeType, filename = padded, "image/png", "outpaint_canvas.png"
			}
		}
		loaded = append(loaded, loadedSelfHostRef{Data: data, MIME: mimeType, Filename: filename})
	}
	return loaded, nil
}

func buildH3SelfHostEditBody(refs []loadedSelfHostRef, prompt string, w, h int, seed int64, isQwen bool, lora string, loraScale float64, minArea *int) (*bytes.Reader, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("prompt", prompt)
	_ = writer.WriteField("width", strconv.Itoa(w))
	_ = writer.WriteField("height", strconv.Itoa(h))
	_ = writer.WriteField("seed", strconv.FormatInt(seed, 10))
	if !isQwen {
		_ = writer.WriteField("lora", lora)
		_ = writer.WriteField("lora_scale", strconv.FormatFloat(loraScale, 'f', -1, 64))
		if minArea != nil {
			_ = writer.WriteField("min_generation_area", strconv.Itoa(*minArea))
		}
	}
	for _, ref := range refs {
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="images"; filename="%s"`, ref.Filename))
		hdr.Set("Content-Type", ref.MIME)
		part, pErr := writer.CreatePart(hdr)
		if pErr != nil {
			return nil, "", MediaPrepareError{"MiniMax-H3 编辑请求组装失败"}
		}
		if _, wErr := part.Write(ref.Data); wErr != nil {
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
		"4K": {"1:1": {2880, 2880}, "3:4": {2400, 3200}, "4:3": {3200, 2400}, "16:9": {3840, 2160}, "9:16": {2160, 3840}, "3:2": {2432, 1600}, "2:3": {1600, 2432}, "21:9": {3072, 1280}},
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
