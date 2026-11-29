package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

const seedanceAssetPollWait = 1200 * time.Millisecond
const seedanceAssetMaxWait = 90 * time.Second

var ErrSeedanceAssetUnavailable = errors.New("Seedance 素材不存在或已失效，请重新选择原始素材")
var ErrSeedanceAssetQueryUnsupported = errors.New("当前渠道不支持查询 Seedance 素材状态，请改用原始素材地址")

func RegisterSeedanceAsset(ctx context.Context, base, key, mediaURL, assetType string) (string, error) {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	if root == "" || key == "" {
		return "", nil
	}
	endpoint := root + "/seedance/v3/assets/create"
	status, raw, err := PostModel(ctx, http.MethodPost, endpoint, key, map[string]any{
		"url":       mediaURL,
		"assetType": assetType,
	}, 20*time.Second)
	if err != nil || status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented || status >= 500 {
		return "", nil
	}
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		if status < 200 || status >= 300 {
			return "", errors.New("Seedance 素材创建失败，请检查渠道凭证和素材地址")
		}
		return "", nil
	}
	assetID, assetState, reason := parseSeedanceAssetResponse(data)
	if status < 200 || status >= 300 || isSeedanceAssetFailure(data, assetState) {
		if reason == "" {
			reason = seedanceAssetRejectText(assetType, assetState)
		}
		return "", errors.New(PresentVideoError(reason))
	}
	if assetID == "" {
		return "", nil
	}
	if strings.EqualFold(assetState, "Active") {
		return "asset://" + assetID, nil
	}
	uri, err := EnsureSeedanceAssetActive(ctx, base, key, assetID, assetType)
	if errors.Is(err, ErrSeedanceAssetQueryUnsupported) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return uri, nil
}

func EnsureSeedanceAssetActive(ctx context.Context, base, key, assetID, assetType string) (string, error) {
	assetID = strings.TrimSpace(strings.TrimPrefix(assetID, "asset://"))
	if assetID == "" {
		return "", MediaPrepareError{Message: "Seedance 素材 ID 不能为空"}
	}
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	endpoint := root + "/seedance/v3/assets/query"
	deadline := time.Now().Add(seedanceAssetMaxWait)
	for {
		status, raw, err := PostModel(ctx, http.MethodPost, endpoint, key, map[string]any{
			"assetId": assetID,
		}, 15*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return "", errors.New("等待 Seedance 素材审核就绪已取消")
			}
		} else if status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented {
			return "", ErrSeedanceAssetQueryUnsupported
		} else {
			var data map[string]any
			if json.Unmarshal(raw, &data) == nil {
				_, state, reason := parseSeedanceAssetResponse(data)
				missing := seedanceAssetUnavailable(state, reason) && !seedanceAssetAccessFailure(data)
				failed := isSeedanceAssetFailure(data, state)
				if status >= 200 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden &&
					(missing || ((status == http.StatusNotFound || status == http.StatusGone) && !failed)) {
					return "", ErrSeedanceAssetUnavailable
				}
				if failed || (status >= 400 && status < 500) {
					if reason == "" {
						reason = seedanceAssetRejectText(assetType, state)
					}
					return "", errors.New(PresentVideoError(reason))
				}
				if status >= 200 && status < 300 && strings.EqualFold(state, "Active") {
					return "asset://" + assetID, nil
				}
			}
			if status == http.StatusNotFound || status == http.StatusGone {
				return "", ErrSeedanceAssetUnavailable
			}
			if status >= 400 && status < 500 {
				return "", errors.New("Seedance 素材查询失败，请检查渠道凭证和素材地址")
			}
		}
		if !time.Now().Before(deadline) {
			return "", errors.New("Seedance 素材状态仍为处理中（未达到 Active），请稍后重试")
		}
		select {
		case <-ctx.Done():
			return "", errors.New("等待 Seedance 素材审核就绪已取消")
		case <-time.After(seedanceAssetPollWait):
		}
	}
}

func parseSeedanceAssetResponse(data map[string]any) (assetID, status, reason string) {
	nested, _ := data["data"].(map[string]any)
	assetID = FirstString(nested, "assetId", "asset_id", "id")
	if assetID == "" {
		assetID = FirstString(data, "assetId", "asset_id", "id")
	}
	status = FirstString(nested, "status", "state")
	if status == "" {
		status = FirstString(data, "status", "state")
	}
	reason = FirstString(nested, "failReason", "fail_reason", "message", "error", "reason")
	if reason == "" {
		reason = seedanceErrorMessages(data["errorMessages"])
	}
	if reason == "" {
		msg := FirstString(data, "msg", "message", "fail_reason", "error")
		if !strings.EqualFold(msg, "success") && !strings.EqualFold(msg, "ok") {
			reason = msg
		}
	}
	if reason == "" {
		reason = VideoErrorMessage(data)
	}
	return assetID, status, reason
}

func seedanceErrorMessages(raw any) string {
	switch typed := raw.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				parts = append(parts, strings.TrimSpace(text))
			}
		}
		return strings.Join(parts, "；")
	default:
		return ""
	}
}

func isSeedanceAssetFailure(data map[string]any, state string) bool {
	if code, ok := data["code"].(float64); ok && code != 0 {
		return true
	}
	if code, ok := data["code"].(string); ok && code != "" && code != "0" {
		return true
	}
	if data["error"] != nil && data["error"] != "" {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "FAILED", "FAILURE", "ERROR", "REJECTED", "INVALID", "BLOCKED", "SENSITIVE", "INACTIVE", "DELETED", "EXPIRED":
		return true
	default:
		return false
	}
}

func seedanceAssetRejectText(assetType, state string) string {
	label := "参考图片"
	if strings.EqualFold(assetType, "Video") {
		label = "参考视频"
	} else if strings.EqualFold(assetType, "Audio") {
		label = "参考音频"
	}
	if state != "" {
		return "Seedance " + label + "素材检测未通过（状态：" + state + "），请更换无敏感内容或清晰合规的素材后重试"
	}
	return "Seedance " + label + "素材检测未通过，请更换无敏感内容或清晰合规的素材后重试"
}

func seedanceAssetUnavailable(state, reason string) bool {
	lower := strings.ToLower(reason)
	for _, marker := range []string{"unauthorized", "forbidden", "access denied", "permission", "api key", "token", "credential", "sensitive", "鉴权", "权限", "密钥", "敏感"} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "DELETED", "EXPIRED", "NOT_FOUND":
		return true
	}
	return strings.Contains(lower, "asset") && (strings.Contains(lower, "not found") || strings.Contains(lower, "does not exist") || strings.Contains(lower, "expired")) ||
		strings.Contains(reason, "素材不存在") || strings.Contains(reason, "素材已过期") || strings.Contains(reason, "指定的资源未找到")
}

func seedanceAssetAccessFailure(data map[string]any) bool {
	code, _ := data["code"].(string)
	if numeric, ok := data["code"].(float64); ok && (numeric == 401 || numeric == 403 || numeric == 1501) {
		return true
	}
	switch strings.ToLower(code) {
	case "401", "403", "1501", "unauthorized", "forbidden", "permissiondenied", "accessdenied":
		return true
	}
	if nested, ok := data["error"].(map[string]any); ok {
		return seedanceAssetAccessFailure(nested)
	}
	return false
}

func PrepareSeedanceContent(body map[string]any, image func(string, int) (string, error), video, audio func(string) (string, error)) error {
	content, ok := body["content"].([]map[string]any)
	if !ok || len(content) == 0 {
		return nil
	}
	imageIndex := 0
	for index, item := range content {
		switch item["type"] {
		case "image_url":
			node, _ := item["image_url"].(map[string]string)
			raw := strings.TrimSpace(node["url"])
			resolved, err := image(raw, imageIndex)
			if err != nil {
				return err
			}
			content[index]["image_url"] = map[string]string{"url": resolved}
			imageIndex++
		case "video_url":
			node, _ := item["video_url"].(map[string]string)
			raw := strings.TrimSpace(node["url"])
			resolved, err := video(raw)
			if err != nil {
				return err
			}
			content[index]["video_url"] = map[string]string{"url": resolved}
		case "audio_url":
			node, _ := item["audio_url"].(map[string]string)
			resolved, err := audio(node["url"])
			if err != nil {
				return err
			}
			content[index]["audio_url"] = map[string]string{"url": resolved}
		}
	}
	body["content"] = content
	return nil
}
