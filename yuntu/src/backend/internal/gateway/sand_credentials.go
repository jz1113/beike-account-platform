package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

const (
	SandAIBaseURL      = "https://api.sand.ai"
	SandAIChinaBaseURL = "https://api.sandai.cn"
)

func IsSandAIBase(base string) bool {
	switch strings.ToLower(strings.TrimRight(strings.TrimSpace(base), "/")) {
	case SandAIBaseURL, SandAIChinaBaseURL:
		return true
	default:
		return false
	}
}

// NormalizeSandAPIKey accepts a raw API key or a pasted Bearer value.
func NormalizeSandAPIKey(value string) string {
	key := strings.TrimSpace(value)
	if strings.EqualFold(key, "Bearer") {
		return ""
	}
	if separator := strings.IndexFunc(key, unicode.IsSpace); separator >= 0 && strings.EqualFold(key[:separator], "Bearer") {
		return strings.TrimSpace(key[separator:])
	}
	return key
}

// ProbeSandAICredential uses the authenticated generation read endpoint. Sand has
// no model-list or key-info API. A typed missing-generation response confirms
// authentication without creating a billable job or exposing any output URL.
func ProbeSandAICredential(ctx context.Context, client *http.Client, base, key string) (int, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !IsSandAIBase(base) {
		return http.StatusBadRequest, errors.New("Sand AI 需要使用官方 API 地址")
	}
	key = NormalizeSandAPIKey(key)
	if key == "" {
		return http.StatusBadRequest, errors.New("请填写 Sand AI API Key")
	}
	const probeID = "9223372036854775807"
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+SandGenerationPath("text")+"/"+probeID, nil)
	if err != nil {
		return http.StatusBadRequest, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	reader := *client
	reader.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := reader.Do(req)
	if err != nil {
		return http.StatusBadGateway, errors.New("Sand AI 接口连接失败")
	}
	defer resp.Body.Close()
	var body struct {
		Code string `json:"code"`
		ID   string `json:"id"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	if decodeErr == nil && ((resp.StatusCode == http.StatusNotFound && body.Code == "generation_not_found") ||
		(resp.StatusCode == http.StatusOK && body.ID == probeID)) {
		return http.StatusOK, nil
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return resp.StatusCode, errors.New("Sand AI 鉴权失败，请检查 API Key 和组织权限")
	case http.StatusTooManyRequests:
		return resp.StatusCode, errors.New("Sand AI 查询频率受限，请稍后重试")
	default:
		return http.StatusBadGateway, fmt.Errorf("Sand AI 密钥检测未收到预期响应（HTTP %d）", resp.StatusCode)
	}
}
