package generate

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/relay"
)

// Convert known refusal reasons to safe messages for the canvas and its receipts.
func canvasStoryboardForbidden(err error) string {
	if err != nil {
		detail := strings.ToLower(err.Error())
		switch {
		case strings.Contains(detail, "verify your account") || strings.Contains(detail, "account verification required"):
			return "分镜模型渠道要求验证上游账号（HTTP 403），请在渠道侧完成验证或切换渠道"
		case strings.Contains(detail, "content safety system") || strings.Contains(detail, "content_policy_violation"):
			return "分镜素材未通过模型渠道的内容审核（HTTP 403），请检查参考素材后重试"
		}
	}
	return "分镜模型渠道拒绝了请求（HTTP 403），请在渠道侧核对该模型的调用权限或更换渠道"
}

func canvasStoryboardRefusal(status int, data map[string]any, err error) string {
	switch status {
	case http.StatusForbidden:
		return canvasStoryboardForbidden(err)
	case http.StatusTooManyRequests:
		detail := ""
		if err != nil {
			detail = strings.ToLower(err.Error())
		}
		upstreamError, _ := data["error"].(map[string]any)
		code, _ := upstreamError["code"].(string)
		switch {
		case code == "insufficient_quota", code == "insufficient_balance", strings.Contains(detail, "quota exhausted"),
			strings.Contains(detail, "insufficient quota"), strings.Contains(detail, "insufficient balance"),
			strings.Contains(detail, "余额不足"), strings.Contains(detail, "配额不足"):
			return "分镜模型渠道额度不足（HTTP 429），请检查所选渠道的额度或切换渠道"
		default:
			return "分镜模型渠道限流（HTTP 429），请等待渠道恢复或切换模型渠道"
		}
	}
	return ""
}

// Preserve tool calls and multimodal messages when the canvas uses its text model.
func canvasChatResult(cfg config.Config, r *http.Request, p map[string]any) (int, map[string]any) {
	model, _ := p["model"].(string)
	route, base, key, upstream, status, message := resolveCanvasTextRelay(cfg, r, p, model)
	if message != "" {
		return status, map[string]any{"error": message, "submissionRejected": true}
	}
	started := time.Now()
	textCtx := gateway.WithTextRoute(r.Context(), route.Protocol, route.EndpointOverride)
	wire := map[string]any{"model": upstream}
	for _, field := range []string{"messages", "tools", "tool_choice", "temperature", "max_tokens", "response_format", "reasoning_effort"} {
		if v := p[field]; v != nil {
			wire[field] = v
		}
	}
	req := gateway.TextRequest{BaseURL: base, APIKey: key, Protocol: gateway.TextProtocolForBase(textCtx, upstream, base), EndpointOverride: route.EndpointOverride, Payload: wire, Client: gateway.ModelHTTP(textCtx), Timeout: 3 * time.Minute}
	if err := inlineCanvasStorageImages(textCtx, wire, httpx.WorkspaceFrom(r), cfg.Production()); err != nil {
		settleRelayRoute(r.Context(), cfg, route, false, nil, 1, int(time.Since(started).Milliseconds()), err.Error())
		return http.StatusBadRequest, map[string]any{"error": err.Error(), "submissionRejected": true}
	}
	if req.Protocol == "gemini" && p["beikeStoryboardAnalysis"] != true {
		if err := inlineCanvasChatVideos(textCtx, wire, httpx.WorkspaceFrom(r), cfg.Production()); err != nil {
			settleRelayRoute(r.Context(), cfg, route, false, nil, 1, int(time.Since(started).Milliseconds()), err.Error())
			return http.StatusBadRequest, map[string]any{"error": err.Error(), "submissionRejected": true}
		}
	}
	if enabled, _ := p["canvasWebSearch"].(bool); enabled {
		wire["canvasWebSearch"] = true
	}
	if err := relay.HoldForProvider(r.Context(), cfg, route, 0); err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "预扣状态未确认，请核对原操作", "submissionUnknown": true}
	}
	var evidence *canvasStoryboardEvidence
	var observed map[string]any
	var observation string
	if p["beikeStoryboardAnalysis"] == true {
		var err error
		evidence, err = prepareCanvasStoryboard(r.Context(), cfg, wire, httpx.WorkspaceFrom(r))
		if err != nil {
			settleRelayRoute(r.Context(), cfg, route, false, nil, 1, int(time.Since(started).Milliseconds()), err.Error())
			return 422, map[string]any{"error": err.Error(), "submissionRejected": true}
		}
		code, stage := canvasObservationReceipt(cfg, r, p, func(ctx context.Context, _ string) (int, map[string]any) {
			status, data, callErr := gateway.CompleteText(gateway.WithTextRoute(ctx, route.Protocol, route.EndpointOverride), canvasObservationRequest(req, evidence))
			if callErr != nil || status < 200 || status >= 300 {
				errBody := map[string]any{"success": false, "stage": "observation", "error": "05逐镜观察结果待核对，请查询原回执，不要重新分析"}
				if status >= 100 && status <= 599 {
					errBody["gatewayStatus"] = status
				}
				if gateway.TextRequestNotSent(callErr) {
					errBody["submissionRejected"] = true
					errBody["error"] = "05逐镜观察请求准备失败，请检查素材大小和模型渠道设置后重试"
				} else if canvasUpstreamRejected(status) {
					errBody["submissionRejected"] = true
					errBody["error"] = fmt.Sprintf("05逐镜观察被上游拒绝（HTTP %d）", status)
					if message := canvasStoryboardRefusal(status, data, callErr); message != "" {
						errBody["error"] = message
					}
				}
				return http.StatusBadGateway, errBody
			}
			text, parseErr := canvasObservationText(data, evidence)
			if parseErr != nil {
				return 502, map[string]any{"success": false, "stage": "observation", "error": parseErr.Error()}
			}
			return http.StatusOK, map[string]any{"success": true, "observation": text, "storyboardEvidence": evidence, "usage": data["usage"]}
		})
		if code != 200 || stage["success"] != true || stage["submissionUnknown"] == true {
			detail := "05逐镜观察未完成"
			if message, _ := stage["error"].(string); strings.HasPrefix(message, "分镜模型渠道") {
				detail = message
			}
			settleRelayRoute(r.Context(), cfg, route, false, nil, 1, int(time.Since(started).Milliseconds()), detail)
			return code, stage
		}
		observation, _ = stage["observation"].(string)
		observed = stage

		canvasStoryboardAdaptation(wire, evidence, observation)
	}
	status, data, err := gateway.CompleteText(textCtx, req)
	if err != nil || status < 200 || status >= 300 || data["choices"] == nil {
		detail := "上游未返回可用的 choices"
		if err != nil {
			detail = err.Error()
		}
		if key != "" {
			detail = strings.ReplaceAll(detail, key, "[redacted]")
		}
		detail = gateway.PresentUpstreamError(detail)
		if len([]rune(detail)) > 1000 {
			detail = string([]rune(detail)[:1000])
		}
		message := fmt.Sprintf("文本模型 %s 调用失败（协议 %s，HTTP %d）：%s", upstream, req.Protocol, status, detail)
		var refusal string
		if evidence != nil {
			refusal = canvasStoryboardRefusal(status, data, err)
		}
		if refusal != "" {
			message, detail = refusal, refusal
		}
		settleRelayRoute(r.Context(), cfg, route, false, data, 1, int(time.Since(started).Milliseconds()), detail)
		failure := map[string]any{"success": false, "stage": "result", "observation": observation, "storyboardEvidence": evidence, "error": message}
		if canvasUpstreamRejected(status) {
			failure["submissionRejected"] = true
		}
		if refusal != "" {
			failure["gatewayStatus"] = status
		}
		return http.StatusBadGateway, failure
	}
	if observed != nil {
		combineCanvasUsage(observed, data)
	}
	settleRelayRoute(r.Context(), cfg, route, true, data, 1, int(time.Since(started).Milliseconds()), "")
	choices, _ := data["choices"].([]any)
	for _, value := range choices {
		choice, _ := value.(map[string]any)
		message, _ := choice["message"].(map[string]any)
		if observation != "" {
			if text, ok := message["content"].(string); ok {
				if at := strings.Index(text, "【原片风格分析】"); at >= 0 && !strings.Contains(text, "### 分镜分析") {
					message["content"] = "【原片观察】\n" + observation + "\n" + text[at:]
				}
			}
		}
		delete(message, "native_content")
	}
	return http.StatusOK, map[string]any{"success": true, "stage": "result", "observation": observation, "choices": choices, "model": upstream, "usage": data["usage"], "object": "chat.completion", "storyboardEvidence": evidence}
}

var errCanvasVideoIncomplete = errors.New("参考视频下载未完成，请检查素材链接或重新上传")

func inlineCanvasStorageImages(ctx context.Context, wire map[string]any, workspace string, production bool) error {
	index := 0
	for _, raw := range anySlice(wire["messages"]) {
		message, _ := raw.(map[string]any)
		for _, rawPart := range anySlice(message["content"]) {
			part, _ := rawPart.(map[string]any)
			if part["type"] != "image_url" {
				continue
			}
			index++
			image, _ := part["image_url"].(map[string]any)
			source, _ := image["url"].(string)
			if !strings.HasPrefix(source, "/storage/") {
				continue
			}
			file, err := gateway.ReadStorageImage(ctx, source, workspace, production)
			if err != nil {
				return fmt.Errorf("第 %d 张参考图读取失败：%w", index, err)
			}
			image["url"] = "data:" + file.MIME + ";base64," + base64.StdEncoding.EncodeToString(file.Data)
		}
	}
	return nil
}

func inlineCanvasChatVideos(ctx context.Context, wire map[string]any, workspace string, production bool) error {
	messages, _ := wire["messages"].([]any)
	for _, raw := range messages {
		message, _ := raw.(map[string]any)
		parts, _ := message["content"].([]any)
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			if part["type"] != "video_url" {
				continue
			}
			video, _ := part["video_url"].(map[string]any)
			source, _ := video["url"].(string)
			if strings.HasPrefix(source, "data:video/") {
				continue
			}
			data, err := canvasChatVideoForWorkspace(ctx, source, workspace, production)
			if err != nil {
				return err
			}
			video["url"] = data
		}
	}
	return nil
}

func canvasChatVideoForWorkspace(ctx context.Context, source, workspace string, production bool) (string, error) {
	if !strings.HasPrefix(source, "/storage/") {
		return downloadCanvasChatVideo(ctx, source)
	}
	path, err := gateway.WorkspaceReferencePath(ctx, source, workspace, production)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("参考视频不可读取，请重新上传")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, gateway.TextVideoInlineByteLimit+1))
	if err != nil {
		return "", errors.New("参考视频不可读取，请重新上传")
	}
	return encodeCanvasChatVideo(data, mime.TypeByExtension(strings.ToLower(filepath.Ext(path))))
}

func downloadCanvasChatVideo(ctx context.Context, source string) (string, error) {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
		return "", errors.New("参考视频地址无效，请重新上传")
	}
	data, err := fetchCanvasChatVideo(ctx, u)
	if errors.Is(err, errCanvasVideoIncomplete) && ctx.Err() == nil {
		// Retry only the media GET, before submitting any model request.
		return fetchCanvasChatVideo(ctx, u)
	}
	return data, err
}

func fetchCanvasChatVideo(ctx context.Context, u *url.URL) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", errors.New("参考视频下载请求无效")
	}
	response, err := network.MediaClient(ctx).Do(req)
	if err != nil {
		return "", errors.New("参考视频下载失败，请检查素材链接是否可访问")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("参考视频下载失败（HTTP %d）", response.StatusCode)
	}
	if response.ContentLength > gateway.TextVideoInlineByteLimit {
		return "", errors.New("原生视频分析素材超过16MB，请压缩后重试")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, gateway.TextVideoInlineByteLimit+1))
	if err != nil {
		return "", errCanvasVideoIncomplete
	}
	return encodeCanvasChatVideo(data, response.Header.Get("Content-Type"))
}

func encodeCanvasChatVideo(data []byte, contentType string) (string, error) {
	if len(data) == 0 || len(data) > gateway.TextVideoInlineByteLimit {
		return "", errors.New("原生视频分析素材为空或超过16MB")
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if !strings.HasPrefix(mediaType, "video/") {
		mediaType = http.DetectContentType(data)
	}
	if mediaType != "video/mp4" && mediaType != "video/quicktime" && mediaType != "video/webm" {
		return "", errors.New("原生视频分析支持 MP4、MOV 和 WebM")
	}
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

var canvasSceneTime = regexp.MustCompile(`pts_time:([0-9.]+(?:[eE][+-]?[0-9]+)?)`)
var canvasBlackStart = regexp.MustCompile(`black_start:([0-9.]+)`)
