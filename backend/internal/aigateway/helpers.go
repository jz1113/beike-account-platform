package aigateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
)

var (
	objectOutputUploaderMu sync.RWMutex
	objectOutputUploader   func(ctx context.Context, filename, contentType string, raw []byte) (string, error)
)

// SetObjectOutputUploader 注册 AI 网关生成图片的云端对象存储上传钩子（为空时不启用）。
func SetObjectOutputUploader(fn func(ctx context.Context, filename, contentType string, raw []byte) (string, error)) {
	objectOutputUploaderMu.Lock()
	objectOutputUploader = fn
	objectOutputUploaderMu.Unlock()
}

func NewTaskID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(b[:4]))
}

var sharedGatewayTransport = newSharedGatewayTransport()

func newSharedGatewayTransport() *http.Transport {
	proxyGuard := func(req *http.Request) (*url.URL, error) {
		p, err := http.ProxyFromEnvironment(req)
		if err != nil || p == nil {
			return nil, err
		}
		host := strings.ToLower(p.Hostname())
		if (host == "127.0.0.1" || host == "localhost") && p.Port() == "57777" {
			return nil, nil
		}
		return p, nil
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.Proxy = proxyGuard
		tr.MaxIdleConns = 256
		tr.MaxIdleConnsPerHost = 100
		tr.IdleConnTimeout = 90 * time.Second
		return tr
	}
	return &http.Transport{
		Proxy:               proxyGuard,
		MaxIdleConns:        256,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
	}
}

func doHTTPJSON(ctx context.Context, method, endpoint string, headers map[string]string, payload any, timeout time.Duration) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{Timeout: timeout, Transport: sharedGatewayTransport}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	return resp.StatusCode, raw, err
}

func ShouldFallbackRoute(status int, rawBody []byte) bool {
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusNotFound || status == http.StatusMethodNotAllowed ||
		status == http.StatusUnsupportedMediaType ||
		status == http.StatusTooManyRequests || status >= 500 {
		return true
	}
	lower := strings.ToLower(string(rawBody))
	for _, hint := range []string{
		"无可用渠道",
		"没有可用源站",
		"不支持此 api 路径",
		"model not found",
		"does not exist",
		"invalid_model",
		"unknown model",
	} {
		if strings.Contains(lower, strings.ToLower(hint)) {
			return true
		}
	}
	return false
}

func ExtractUpstreamError(data map[string]any, raw []byte, status int) string {
	if data != nil {
		if errObj, ok := data["error"].(map[string]any); ok {
			if msg := firstNonEmptyString(errObj, "message", "msg", "detail"); msg != "" {
				return msg
			}
		}
		if msg := firstNonEmptyString(data, "message", "msg", "fail_reason", "detail", "error"); msg != "" {
			return msg
		}
		if baseResp, ok := data["base_resp"].(map[string]any); ok {
			if msg := firstNonEmptyString(baseResp, "status_msg"); msg != "" {
				return msg
			}
		}
	}
	if s := strings.TrimSpace(string(raw)); s != "" && len(s) < 600 {
		return s
	}
	return fmt.Sprintf("上游接口返回 HTTP %d", status)
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func SaveBase64ImageToOutputs(dataDir, dataOrB64 string) (string, error) {
	if dataDir == "" {
		return "", fmt.Errorf("未配置存储目录")
	}
	ext := ".png"
	b64 := strings.TrimSpace(dataOrB64)
	if strings.HasPrefix(b64, "data:") {
		head, body, ok := strings.Cut(b64, ",")
		if !ok {
			return "", fmt.Errorf("无效的图片 DataURL")
		}
		b64 = body
		switch {
		case strings.Contains(head, "image/jpeg"), strings.Contains(head, "image/jpg"):
			ext = ".jpg"
		case strings.Contains(head, "image/webp"):
			ext = ".webp"
		}
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("解码图片 Base64 失败")
	}
	return SaveBinaryImageToOutputs(dataDir, raw, "image/"+strings.TrimPrefix(ext, "."))
}

// SaveBinaryImageToOutputs 将二进制图片数据保存至 ai-outputs 目录并返回站内相对 URL
func SaveBinaryImageToOutputs(dataDir string, raw []byte, contentType string) (string, error) {
	if dataDir == "" {
		return "", fmt.Errorf("未配置存储目录")
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("图片内容为空")
	}
	ext := ".png"
	ctLower := strings.ToLower(strings.TrimSpace(contentType))
	switch {
	case strings.Contains(ctLower, "jpeg"), strings.Contains(ctLower, "jpg"):
		ext = ".jpg"
	case strings.Contains(ctLower, "webp"):
		ext = ".webp"
	}
	var rb [4]byte
	_, _ = rand.Read(rb[:])
	filename := fmt.Sprintf("img_%d_%s%s", time.Now().UnixMilli(), hex.EncodeToString(rb[:]), ext)
	outDir := filepath.Join(dataDir, "ai-outputs")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, filename), raw, 0o644); err != nil {
		return "", err
	}
	objectOutputUploaderMu.RLock()
	uploader := objectOutputUploader
	objectOutputUploaderMu.RUnlock()
	if uploader != nil {
		remoteURL, upErr := uploader(context.Background(), filename, ctLower, raw)
		if upErr != nil {
			if strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) != "1" {
				return "", upErr
			}
		} else if strings.TrimSpace(remoteURL) != "" {
			return strings.TrimSpace(remoteURL), nil
		}
	}
	return "/api/open/v1/files/" + filename, nil
}

func truncateString(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(已截断)"
}

func buildSiteSummaryMap(sites []model.AiProviderSite) map[int64]model.AiProviderSite {
	m := make(map[int64]model.AiProviderSite, len(sites))
	for _, s := range sites {
		m[s.ID] = s
	}
	return m
}
