package gateway

import (
	"beike.local/cloud/src/backend/internal/common/str"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/platform/network"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var errorURLPattern = regexp.MustCompile(`https?://[^\s"'<>|，。；：！？]+`)

type SubmitOutcome string

const (
	Accepted SubmitOutcome = "accepted"
	Rejected SubmitOutcome = "rejected"
	Unknown  SubmitOutcome = "unknown"
)

type SubmitResult struct {
	Data             map[string]any
	Outcome          SubmitOutcome
	TaskID           string
	Error            string
	EndpointAttempts int
	UsedSubmitURL    string
	UpstreamStatus   int
}

// VideoForm holds a prepared multipart body containing binary reference files.
type VideoForm struct {
	Body        []byte
	ContentType string
}

type SubmitCommand struct {
	EndpointBodies      map[string]string
	Form                *VideoForm
	Endpoints           []string
	APIKey              string
	PayloadJSON         string
	MultipartFields     map[string][]string
	Headers             map[string]string
	ReadTaskID          func(map[string]any) string
	ReadErrorTaskID     func(map[string]any) string
	Client              *http.Client
	RetryOnMissingInput bool
}

// DispatchVideo applies the provider transport and derives the query URL from
// the endpoint that accepted the submission.
func DispatchVideo(ctx context.Context, base, key string, request VideoRequest, command SubmitCommand) (SubmitResult, string) {
	command.Endpoints = ExpandVideoURLs(base, request.Endpoints, "")
	command.APIKey, command.Headers = key, request.Headers
	command.Client = AuthenticatedModelClient(ModelHTTP(ctx))
	command.ReadTaskID = func(data map[string]any) string { return ReadVideoTaskID(data, request.Family) }
	command.RetryOnMissingInput = request.Family == "wan"
	fal := request.Family == "fal-video" || request.Family == "fal-omni"
	switch {
	case fal:
		command.Client = ModelQueueClient(ctx)
		command.ReadErrorTaskID = func(data map[string]any) string { return FirstString(data, "request_id") }
	case request.Family == "sandai":
		command.APIKey = NormalizeSandAPIKey(key)
		command.Client = ModelQueueClient(ctx)
		command.ReadErrorTaskID = SandErrorGenerationID
	}
	result := SubmitVideo(ctx, command)
	query := matchingVideoQuery(base, command.Endpoints, request.Queries, result.UsedSubmitURL)
	if fal {
		query = FalVideoQueryFromReceipt(query, result.TaskID, result.Data)
	}
	return result, query
}

func matchingVideoQuery(base string, endpoints, queries []string, used string) string {
	for index, endpoint := range endpoints {
		if endpoint == used {
			if index < len(queries) {
				if expanded := ExpandVideoURLs(base, queries[index:index+1], "{taskId}"); len(expanded) > 0 {
					return expanded[0]
				}
			}
			break
		}
	}
	return ""
}

func SubmitVideo(ctx context.Context, command SubmitCommand) SubmitResult {
	client := command.Client
	if client == nil {
		client = AuthenticatedModelClient(network.SafeClient())
	}
	result := SubmitResult{Outcome: Rejected, Error: "视频接口未提供可用提交端点"}
	for _, endpoint := range command.Endpoints {
		result.EndpointAttempts++
		result.UsedSubmitURL = endpoint
		timeout := 20 * time.Second
		if result.EndpointAttempts == 1 {
			timeout = 180 * time.Second
		}
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		status, data, err := postJSON(attemptCtx, client, endpoint, command)
		cancel()
		result.Data = data
		result.UpstreamStatus = status
		if err != nil {
			result.Outcome = Unknown
			result.Error = "视频提交响应未确认"
			return result
		}
		taskID := ""
		if command.ReadTaskID != nil {
			taskID = command.ReadTaskID(data)
		}
		if status >= 200 && status < 300 && taskID != "" {
			result.Outcome = Accepted
			result.TaskID = taskID
			result.Error = ""
			return result
		}
		rawMessage := upstreamMessage(data, status)
		rawMessage = RedactProviderError(rawMessage, command.APIKey, command.Headers)
		if status >= 200 && status < 300 && taskID == "" {
			rawMessage = "响应未返回任务 ID：" + rawMessage
		}
		result.Error = PresentVideoError(rawMessage)
		if command.ReadErrorTaskID != nil && (status < 200 || status >= 300) {
			if id := command.ReadErrorTaskID(data); id != "" {
				result.TaskID, result.Outcome = id, Unknown
				return result
			}
		}
		usage := gatewaydomain.NormalizeUsage(data)
		if taskID == "" && usage == nil {
			target, _ := url.Parse(endpoint)
			if target != nil && target.Scheme == "https" && ComflyFalPoolRejected(status, target.Host, target.Path, rawMessage) {
				result.Outcome = Rejected
				return result
			}
		}
		if status >= 200 && status < 300 || status >= 500 || status == http.StatusRequestTimeout || usage != nil {
			result.Outcome = Unknown
			result.TaskID = taskID
			return result
		}
		if !CanTryAnotherEndpoint(status) && !(command.RetryOnMissingInput && missingVideoInput(rawMessage)) {
			result.Outcome = Rejected
			return result
		}
	}
	return result
}

func postJSON(ctx context.Context, client *http.Client, endpoint string, command SubmitCommand) (int, map[string]any, error) {
	payload := command.PayloadJSON
	if alternate, ok := command.EndpointBodies[endpoint]; ok {
		payload = alternate
	}
	var body io.Reader = strings.NewReader(payload)
	contentType := "application/json"
	if command.Form != nil {
		body = bytes.NewReader(command.Form.Body)
		contentType = command.Form.ContentType
	} else if len(command.MultipartFields) > 0 {
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		for key, values := range command.MultipartFields {
			for _, value := range values {
				if err := writer.WriteField(key, value); err != nil {
					return 0, nil, err
				}
			}
		}
		if err := writer.Close(); err != nil {
			return 0, nil, err
		}
		body = &buffer
		contentType = writer.FormDataContentType()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "Bearer "+command.APIKey)
	if strings.Contains(endpoint, "/video-generation/") || strings.Contains(endpoint, "/qwen/") {
		request.Header.Set("X-DashScope-Async", "enable")
	}
	for key, value := range command.Headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	const videoSubmitResponseLimit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(response.Body, videoSubmitResponseLimit+1))
	if err != nil {
		return response.StatusCode, nil, err
	}
	if len(raw) > videoSubmitResponseLimit {
		return response.StatusCode, nil, errors.New("video response exceeds size limit")
	}
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	return response.StatusCode, data, nil
}

func missingVideoInput(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "missing required parameter 'input'") || strings.Contains(lower, `missing required parameter "input"`)
}

// RedactProviderError strips credentials from an extracted provider diagnostic before display or truncation.
func RedactProviderError(message, apiKey string, headers map[string]string) string {
	message = str.RedactCredential(message, apiKey)
	for header, value := range headers {
		name := strings.ToLower(header)
		if name == "authorization" || strings.Contains(name, "api-key") || strings.Contains(name, "apikey") || strings.Contains(name, "token") || strings.Contains(name, "secret") {
			message = str.RedactCredential(message, value)
		}
	}
	return message
}

func PresentVideoError(message string) string {
	return presentVideoError(message)
}

func presentVideoError(message string) string {
	detail := PresentUpstreamError(message)
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "missing required parameter 'input'") || strings.Contains(lower, `missing required parameter "input"`):
		return "万相官方请求未被接受：" + clipVideoError(detail)
	case strings.Contains(lower, "mode is not supported") || (strings.Contains(detail, "FieldInvalid") && strings.Contains(lower, "model")):
		return "该渠道不接受当前型号或参考方式：" + clipVideoError(detail)
	case strings.Contains(lower, "videourls[") && (strings.Contains(lower, "sensitive") || strings.Contains(detail, "敏感")):
		return "参考视频未通过安全检测（可能包含敏感画面或真人未报备素材），请更换合规的参考视频后重试：" + clipVideoError(detail)
	case strings.Contains(lower, "imageurls[") && (strings.Contains(lower, "sensitive") || strings.Contains(detail, "敏感")):
		return "参考图片未通过安全检测（可能包含敏感内容或违规画面），请更换参考图片后重试：" + clipVideoError(detail)
	case strings.Contains(lower, "sensitive content") || strings.Contains(detail, "包含敏感内容"):
		return "输入素材或提示词未通过安全检测，请更换素材或调整描述后重试：" + clipVideoError(detail)
	default:
		return clipVideoError(detail)
	}
}

func PresentUpstreamError(message string) string {
	return redactSignedMediaURLs(unwrapVideoError(strings.TrimSpace(message)))
}

func redactSignedMediaURLs(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.Contains(trimmed, "http://") && !strings.Contains(trimmed, "https://") {
		return trimmed
	}
	redacted := errorURLPattern.ReplaceAllStringFunc(trimmed, func(raw string) string {
		clean := strings.TrimRight(raw, ".,;:)]}")
		suffix := raw[len(clean):]
		label, signed := summarizeMediaURL(clean)
		if label == "" {
			return raw
		}
		if clean == trimmed && signed {
			return label + "处理失败（上游仅返回临时签名链接，请检查素材合规性或对象存储访问权限后重试）"
		}
		return label + suffix
	})
	return strings.TrimSpace(redacted)
}

func summarizeMediaURL(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	signed := strings.Contains(lower, "x-oss-") || strings.Contains(lower, "x-amz-") || strings.Contains(lower, "signature=") || strings.Contains(lower, "q-sign-") || strings.Contains(lower, "/seedance/refs/")
	parsed, err := url.Parse(raw)
	pathPart := raw
	if err == nil && parsed.Path != "" {
		pathPart = parsed.Path
	} else if idx := strings.Index(pathPart, "?"); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	base := path.Base(strings.TrimRight(pathPart, "/"))
	if decoded, err := url.PathUnescape(base); err == nil && strings.TrimSpace(decoded) != "" {
		base = strings.TrimSpace(decoded)
	}
	ext := strings.ToLower(path.Ext(base))
	isMediaExt := ext == ".mp4" || ext == ".mov" || ext == ".webm" || ext == ".m4v" || ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp"
	if !signed && !isMediaExt && len(raw) < 80 {
		return "", false
	}
	kind := "参考素材"
	if ext == ".mp4" || ext == ".mov" || ext == ".webm" || ext == ".m4v" {
		kind = "参考视频"
	} else if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
		kind = "参考图片"
	}
	if base != "" && base != "." && base != "/" && len([]rune(base)) <= 40 {
		return "【" + kind + "：" + base + "】", signed
	}
	return "【" + kind + "】", signed
}

func unwrapVideoError(message string) string {
	text := strings.TrimSpace(message)
	if start := strings.Index(text, "{"); start > 0 && strings.Contains(strings.ToLower(text[:start]), "failed") {
		text = strings.TrimSpace(text[start:])
	}
	if parsed := nestedVideoError(text); parsed != "" {
		return parsed
	}
	return text
}

func nestedVideoError(text string) string {
	var data map[string]any
	if json.Unmarshal([]byte(text), &data) != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "fail_reason"} {
		switch value := data[key].(type) {
		case string:
			if strings.TrimSpace(value) == "" {
				continue
			}
			if inner := nestedVideoError(strings.TrimSpace(value)); inner != "" {
				return inner
			}
			return strings.TrimSpace(value)
		case map[string]any:
			if msg, ok := value["message"].(string); ok && strings.TrimSpace(msg) != "" {
				if inner := nestedVideoError(strings.TrimSpace(msg)); inner != "" {
					return inner
				}
				return strings.TrimSpace(msg)
			}
		}
	}
	if reason, ok := data["reason"].(string); ok && reason != "" {
		return reason
	}
	return ""
}

func clipVideoError(text string) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) > 180 {
		return string(runes[:180])
	}
	return text
}

func upstreamMessage(data map[string]any, status int) string {
	if data == nil {
		return "HTTP " + strconv.Itoa(status)
	}
	for _, key := range []string{"message", "fail_reason"} {
		if text, ok := data[key].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := data["error"].(string); ok && text != "" {
		return text
	}
	if nested, ok := data["error"].(map[string]any); ok {
		if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	return "HTTP " + strconv.Itoa(status)
}
