package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/platform/network"
)

const (
	QianwenCreateTaskPath    = "/api/v1/aigc/tasks"
	QianwenCreateQueryPath   = "/api/v1/tasks/{taskId}"
	QianwenCreateBalancePath = "/api/v1/account/credits/balance"
)

// QianwenCreateModelSpec 描述千问创作开放平台官方支持的图像与视频模型。
type QianwenCreateModelSpec struct {
	ID          string
	DisplayName string
	Modality    string
}

// QianwenCreateBalance 描述千问创作开放平台账户积分余额（¥1 = 10 积分）。
type QianwenCreateBalance struct {
	AvailablePoints *float64 `json:"available_points"`
	UsedPoints      float64  `json:"used_points"`
}

// IsQianwenCreateBase 判断地址是否为千问创作开放平台（https://open-api-create.qianwen.com）。
func IsQianwenCreateBase(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "open-api-create.qianwen.com" || strings.HasSuffix(host, ".open-api-create.qianwen.com")
}

// QianwenCreateModels 返回千问创作开放平台官方 API 支持的全部 4 款模型。
func QianwenCreateModels() []QianwenCreateModelSpec {
	return []QianwenCreateModelSpec{
		{ID: "qwen-image-3.0", DisplayName: "Qwen Image 3.0", Modality: "image"},
		{ID: "qwen-image-3.0-pro", DisplayName: "Qwen Image 3.0 Pro", Modality: "image"},
		{ID: "wan3.0-video", DisplayName: "Wan 3.0", Modality: "video"},
		{ID: "wan3.0-video-prime", DisplayName: "Wan 3.0 Prime", Modality: "video"},
	}
}

// ProbeQianwenCreateCredential 通过无计费的账户积分余额接口校验千问创作开放平台 API Key。
func ProbeQianwenCreateCredential(ctx context.Context, client *http.Client, baseURL, apiKey string) (QianwenCreateBalance, int, error) {
	root := DashScopeRoot(baseURL)
	if root == "" {
		return QianwenCreateBalance{}, 0, errors.New("千问创作接口地址无效")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, root+QianwenCreateBalancePath, nil)
	if err != nil {
		return QianwenCreateBalance{}, 0, errors.New("千问创作余额接口地址无效")
	}
	if key := strings.TrimSpace(apiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := AuthenticatedModelClient(client).Do(req)
	if err != nil {
		return QianwenCreateBalance{}, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return QianwenCreateBalance{}, resp.StatusCode, errors.New("读取千问创作余额响应失败")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return QianwenCreateBalance{}, resp.StatusCode, fmt.Errorf("上游渠道鉴权失败（HTTP %d），请检查 API Key 是否有效", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return QianwenCreateBalance{}, resp.StatusCode, fmt.Errorf("千问创作余额接口返回异常（HTTP %d）", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return QianwenCreateBalance{}, resp.StatusCode, errors.New("千问创作余额接口未返回有效 JSON")
	}
	if errMsg := qianwenCreateBodyError(obj); errMsg != "" {
		return QianwenCreateBalance{}, resp.StatusCode, errors.New(errMsg)
	}
	_, hasAvail := obj["available_points"]
	_, hasUsed := obj["used_points"]
	if !hasAvail && !hasUsed {
		return QianwenCreateBalance{}, resp.StatusCode, errors.New("千问创作余额响应缺少积分字段")
	}
	var bal QianwenCreateBalance
	if err := json.Unmarshal(raw, &bal); err != nil {
		return QianwenCreateBalance{}, resp.StatusCode, errors.New("千问创作余额接口未返回有效 JSON")
	}
	if err := validateQianwenCreateBalance(bal); err != nil {
		return QianwenCreateBalance{}, resp.StatusCode, err
	}
	return bal, resp.StatusCode, nil
}

const maxQianwenPoints = 1e13

func validateQianwenCreateBalance(bal QianwenCreateBalance) error {
	if math.IsNaN(bal.UsedPoints) || math.IsInf(bal.UsedPoints, 0) || bal.UsedPoints < 0 || bal.UsedPoints > maxQianwenPoints {
		return errors.New("千问创作余额响应中的已用积分数值无效")
	}
	if bal.AvailablePoints != nil {
		v := *bal.AvailablePoints
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > maxQianwenPoints {
			return errors.New("千问创作余额响应中的可用积分数值无效")
		}
	}
	return nil
}

func qianwenCreateBodyError(obj map[string]any) string {
	if msg := qianwenErrorFromMap(obj); msg != "" {
		return msg
	}
	if output, ok := obj["output"].(map[string]any); ok {
		return qianwenErrorFromMap(output)
	}
	return ""
}

func qianwenErrorFromMap(m map[string]any) string {
	if errVal, ok := m["error"]; ok && errVal != nil {
		switch v := errVal.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return "千问创作余额接口返回错误：" + strings.TrimSpace(v)
			}
		case bool:
			if v {
				return "千问创作余额接口返回错误响应"
			}
		case map[string]any:
			if len(v) > 0 {
				if msg, _ := v["message"].(string); strings.TrimSpace(msg) != "" {
					return "千问创作余额接口返回错误：" + strings.TrimSpace(msg)
				}
				return "千问创作余额接口返回错误响应"
			}
		default:
			return "千问创作余额接口返回错误响应"
		}
	}
	if codeVal, ok := m["code"]; ok && codeVal != nil {
		switch v := codeVal.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return "千问创作余额接口返回异常码：" + strings.TrimSpace(v)
			}
		case float64:
			if v != 0 {
				return fmt.Sprintf("千问创作余额接口返回异常码：%v", v)
			}
		default:
			return "千问创作余额接口返回异常码"
		}
	}
	if msgVal, ok := m["message"]; ok && msgVal != nil {
		if msg, ok := msgVal.(string); ok && strings.TrimSpace(msg) != "" {
			return "千问创作余额接口返回错误：" + strings.TrimSpace(msg)
		}
	}
	return ""
}

func isPublicHTTPMediaURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.TrimRight(strings.ToLower(strings.Trim(parsed.Hostname(), "[]")), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "0.0.0.0" || host == "::" {
		return false
	}
	if _, blocked := selfHostMetadataHosts[host]; blocked {
		return false
	}
	if network.PrivateIP(host) {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}

func prepareQianwenWanImageRef(raw string, index int, uploadImage func(string, int) (string, error)) (string, error) {
	if raw == "" {
		return "", MediaPrepareError{Message: "参考图地址为空"}
	}
	if isPublicHTTPMediaURL(raw) {
		return raw, nil
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(raw, "/storage/") || strings.HasPrefix(lower, "data:image/") {
		if uploadImage == nil {
			return "", MediaPrepareError{Message: "千问创作开放平台参考图仅支持公网可访问的 HTTP/HTTPS 链接，请配置对象存储或直接使用公网图片链接"}
		}
		uploaded, err := uploadImage(raw, index)
		if err != nil {
			return "", err
		}
		if !isPublicHTTPMediaURL(uploaded) {
			return "", MediaPrepareError{Message: "千问创作开放平台参考图需要公网可访问的 HTTP/HTTPS 链接"}
		}
		return uploaded, nil
	}
	return "", MediaPrepareError{Message: "千问创作开放平台参考图仅支持公网可访问的 HTTP/HTTPS 链接，不支持 Base64、本地文件或内网地址"}
}

func PrepareWanMedia(ctx context.Context, base string, body map[string]any, workspace string, production bool, uploadImage func(string, int) (string, error), uploadVideo func(string) (string, error), resolveAudio func(string) (string, error)) error {
	input, _ := body["input"].(map[string]any)
	if input == nil {
		return nil
	}
	media, _ := input["media"].([]map[string]string)
	if len(media) == 0 {
		return nil
	}
	isQianwenCreate := IsQianwenCreateBase(base)
	imageIndex := 0
	for index, item := range media {
		raw := strings.TrimSpace(LocalEditStorageReference(NormalizeImageRef(item["url"])))
		switch item["type"] {
		case "first_frame", "last_frame", "reference_image":
			var (
				converted string
				err       error
			)
			if isQianwenCreate {
				converted, err = prepareQianwenWanImageRef(raw, imageIndex, uploadImage)
			} else {
				converted, err = DashscopeImageRef(ctx, raw, imageIndex, workspace, production)
			}
			if err != nil {
				return err
			}
			if converted == "" {
				return MediaPrepareError{Message: "参考图地址为空"}
			}
			media[index]["url"] = converted
			imageIndex++
		case "reference_video":
			if strings.HasPrefix(raw, "/storage/") {
				uploaded, err := uploadVideo(raw)
				if err != nil {
					return err
				}
				raw = uploaded
			}
			if isQianwenCreate && !isPublicHTTPMediaURL(raw) {
				return MediaPrepareError{Message: "千问创作开放平台参考视频仅支持公网可访问的 HTTP/HTTPS 链接"}
			}
			if !strings.HasPrefix(strings.ToLower(raw), "https://") && !strings.HasPrefix(strings.ToLower(raw), "http://") {
				return MediaPrepareError{Message: "万相参考视频需要公网可访问链接或当前工作区的已上传视频"}
			}
			media[index]["url"] = raw
		case "reference_audio":
			resolved, err := resolveAudio(raw)
			if err != nil {
				return err
			}
			media[index]["url"] = resolved
		default:
			if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://") {
				return MediaPrepareError{Message: "参考素材需要可访问的公网地址"}
			}
			media[index]["url"] = raw
		}
	}
	input["media"] = media
	return nil
}
