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
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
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

func resolveSelfHostRootForModel(base, model string) string {
	canon := canonicalSelfHostModelID(model)
	isQwen := canon == "qwen-image-2.1-turbo"
	isH3 := canon == "minimax-h3-image"

	if isQwen {
		for _, envKey := range []string{"QWEN_IMAGE_SELFHOST_URL", "QWEN_IMAGE_BASE_URL"} {
			if r := h3SelfHostRoot(os.Getenv(envKey)); r != "" {
				return r
			}
		}
	} else if isH3 {
		if r := h3SelfHostRoot(os.Getenv("MINIMAX_H3_SELFHOST_URL")); r != "" {
			return r
		}
	}

	root := h3SelfHostRoot(base)
	if u, err := url.Parse(root); err == nil {
		bHost, bPort := strings.ToLower(u.Hostname()), u.Port()
		if isQwen && isSelfHostLoopback(bHost) && (bPort == "6007" || bPort == "16007") {
			return root
		}
		if bPort != "" && bPort != "6006" && bPort != "16006" && bPort != "6007" && bPort != "16007" && !isSelfHostCloudDomain(bHost) {
			return root
		}
	}

	for _, envKey := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL"} {
		if r := h3SelfHostRoot(os.Getenv(envKey)); r != "" {
			return r
		}
	}

	u, err := url.Parse(root)
	if err != nil {
		return root
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if isSelfHostLoopback(host) && (port == "6006" || port == "16006") {
		return root
	}
	if isSelfHostCloudDomain(host) && allowSelfHostLocalTunnel() {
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
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, err
	}
	if limit > 0 && int64(len(raw)) > limit {
		return resp.StatusCode, resp.Header, nil, errors.New("响应体超过允许大小上限")
	}
	return resp.StatusCode, resp.Header, raw, nil
}

func isSelfHostLoopback(host string) bool {
	h := strings.TrimRight(strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]")), ".")
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isSelfHostCloudDomain(host string) bool {
	h := strings.TrimRight(strings.ToLower(strings.TrimSpace(host)), ".")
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

func mapSelfHostModelItem(raw string) (SelfHostDiscoveredModel, bool) {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	if s == "" || low == "dall-e-3" || low == "dall-e-2" {
		return SelfHostDiscoveredModel{}, false
	}
	switch canonicalSelfHostModelID(low) {
	case "minimax-h3-image":
		return SelfHostDiscoveredModel{ID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Vendor: "minimax"}, true
	case "moss-image-sft":
		return SelfHostDiscoveredModel{ID: "moss-image-sft", DisplayName: "MOSS-Image-SFT", Vendor: "openmoss"}, true
	case "qwen-image-2.1-turbo":
		return SelfHostDiscoveredModel{ID: "qwen-image-2.1-turbo", DisplayName: "Qwen-Image-2.1-Turbo", Vendor: "alibaba"}, true
	case "flux.2-klein-4b":
		return SelfHostDiscoveredModel{ID: "flux.2-klein-4b", DisplayName: "FLUX.2-klein-4B", Vendor: "bfl"}, true
	default:
		return SelfHostDiscoveredModel{ID: s, DisplayName: s, Vendor: "local"}, true
	}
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

func extractSelfHostOpenAIItems(node map[string]any) []any {
	cur := node
	for depth := 0; depth < 6 && cur != nil; depth++ {
		if arr, ok := cur["data"].([]any); ok {
			return arr
		}
		nested, ok := cur["data"].(map[string]any)
		if !ok {
			break
		}
		cur = nested
	}
	return nil
}

func extractSelfHostOpenAIImage(ctx context.Context, root, apiKey string, parsed map[string]any) (string, error) {
	items := extractSelfHostOpenAIItems(parsed)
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
			// 优先按当前有效 root 同源重写已知云卡 /v1/files/ 路径，避免隧道断开时对过期 127.0.0.1 地址触发 SSRF 拦截
			primaryURL := imgURL
			fallbackURL := ""
			if root != "" {
				if pu, pErr := url.Parse(imgURL); pErr == nil &&
					(strings.HasPrefix(pu.Path, "/v1/files/") || strings.HasPrefix(pu.Path, "/v1/images/files/")) &&
					(isSelfHostLoopback(pu.Hostname()) || strings.EqualFold(pu.Hostname(), "0.0.0.0") || isSelfHostCloudDomain(pu.Hostname())) {
					if effParsed, eErr := url.Parse(root); eErr == nil && effParsed.Host != "" && (effParsed.Host != pu.Host || effParsed.Scheme != pu.Scheme) {
						copied := *pu
						copied.Scheme = effParsed.Scheme
						copied.Host = effParsed.Host
						primaryURL = copied.String()
						if !isSelfHostLoopback(pu.Hostname()) && !strings.EqualFold(pu.Hostname(), "0.0.0.0") {
							fallbackURL = imgURL
						}
					}
				}
			}
			status, _, imgBytes, dErr := fetchSelfHostResultImage(ctx, root, primaryURL, apiKey)
			if (dErr != nil || status < 200 || status >= 300 || len(imgBytes) == 0) && fallbackURL != "" {
				if rStatus, _, rBytes, rErr := fetchSelfHostResultImage(ctx, root, fallbackURL, apiKey); rErr == nil && rStatus >= 200 && rStatus < 300 && len(rBytes) > 0 {
					status, imgBytes, dErr = rStatus, rBytes, nil
				}
			}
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

func preloadSelfHostRefs(ctx context.Context, req ImageRequest, width, height int, allowOutpaintPad bool) ([]loadedSelfHostRef, error) {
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
		if allowOutpaintPad && len(req.Refs) == 1 && strings.TrimSpace(req.Mask) == "" {
			if padded, ok := makeH3OutpaintCanvas(data, width, height); ok {
				data, mimeType, filename = padded, "image/png", "outpaint_canvas.png"
			}
		}
		loaded = append(loaded, loadedSelfHostRef{Data: data, MIME: mimeType, Filename: filename})
	}
	return loaded, nil
}

func buildH3SelfHostEditBody(refs []loadedSelfHostRef, prompt string, w, h int, seed int64, isH3 bool, lora string, loraScale float64, minArea *int) (*bytes.Reader, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("prompt", prompt)
	_ = writer.WriteField("width", strconv.Itoa(w))
	_ = writer.WriteField("height", strconv.Itoa(h))
	_ = writer.WriteField("seed", strconv.FormatInt(seed, 10))
	if isH3 {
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

// ProbeH3SelfHostHealth 探测 AutoDL 云卡服务 /health 状态
func ProbeH3SelfHostHealth(ctx context.Context, base, apiKey string) (map[string]any, error) {
	root := h3SelfHostRoot(base)
	if root == "" {
		return nil, errors.New("AutoDL 云卡服务地址为空")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, _, raw, err := doSelfHostHTTP(probeCtx, http.MethodGet, root+"/health", "", apiKey, nil, 512<<10)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, fmt.Errorf("AutoDL 云卡鉴权失败 (HTTP %d)", status)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("AutoDL 云卡健康检查失败 (HTTP %d)", status)
	}
	data := map[string]any{}
	if json.Unmarshal(raw, &data) != nil {
		return nil, errors.New("AutoDL 云卡健康检查返回非 JSON 数据")
	}
	return data, nil
}

// FetchH3SelfHostLoras 查询云端 /v1/loras 可用列表（404/405 降级旧版 /loras）
func FetchH3SelfHostLoras(ctx context.Context, base, apiKey string) (H3LoraCatalog, error) {
	root := resolveSelfHostRootForModel(base, "minimax-h3-image")
	if root == "" {
		return H3LoraCatalog{}, errors.New("AutoDL 云卡服务地址为空")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var (
		status int
		raw    []byte
		err    error
	)
	for _, ep := range []string{root + "/v1/loras", root + "/loras"} {
		status, _, raw, err = doSelfHostHTTP(queryCtx, http.MethodGet, ep, "", apiKey, nil, 2<<20)
		if err != nil {
			return H3LoraCatalog{}, err
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return H3LoraCatalog{}, fmt.Errorf("查询 LoRA 列表鉴权失败 (HTTP %d)，请核对云端 api_keys.env 中的 Bearer Key", status)
		}
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			continue
		}
		break
	}
	if status < 200 || status >= 300 {
		return H3LoraCatalog{}, fmt.Errorf("查询 LoRA 列表失败 (HTTP %d)", status)
	}
	return parseH3LoraCatalog(raw)
}
