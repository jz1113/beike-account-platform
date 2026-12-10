package system

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func probeWanbang(ctx context.Context, client *http.Client, key, secret string, endpoints []string) (bool, string, string) {
	last := ""
	for _, endpoint := range endpoints {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			last = "万邦网关请求失败"
			continue
		}
		query := parsed.Query()
		query.Set("key", key)
		query.Set("secret", secret)
		parsed.RawQuery = query.Encode()
		data, status, err := getJSON(ctx, client, parsed.String())
		if err != nil || status < 200 || status >= 300 {
			if status > 0 {
				last = "万邦网关请求失败（HTTP " + strconv.Itoa(status) + "）"
			} else {
				last = "万邦网关请求失败"
			}
			continue
		}
		code := strings.TrimSpace(stringifyConfig(data["error_code"]))
		if code == "4005" || code == "1001" {
			return false, "", "万邦接口鉴权失败 [" + code + "]: " + configReason(data, "请检查 Key 与 Secret")
		}
		if code != "" && code != "0000" && code != "0" {
			last = "万邦接口返回异常 [" + code + "]: " + configReason(data, "未知错误")
			continue
		}
		item, _ := data["item"].(map[string]any)
		if code == "" && len(item) == 0 {
			last = "万邦接口未返回商品或业务状态，请检查接口权限"
			continue
		}
		if wanbangProbeHasError(data["error"]) || wanbangProbeHasError(item["error"]) {
			last = "万邦接口返回业务错误，请检查凭据与采集权限"
			continue
		}
		return true, wanbangQuota(stringifyConfig(data["api_info"])), ""
	}
	if last == "" {
		last = "万邦网关响应异常，请检查 Key 与 Secret"
	}
	return false, "", last
}

func wanbangProbeHasError(value any) bool {
	switch strings.ToLower(strings.TrimSpace(stringifyConfig(value))) {
	case "", "ok", "success":
		return false
	default:
		return true
	}
}

func wanbangQuota(info string) string {
	today := regexp.MustCompile(`today:(\d+)`).FindStringSubmatch(info)
	max := regexp.MustCompile(`max:(\d+)`).FindStringSubmatch(info)
	expires := regexp.MustCompile(`expires:([\d-]+)`).FindStringSubmatch(info)
	if len(max) < 2 {
		return ""
	}
	todayCount := "0"
	if len(today) == 2 {
		todayCount = today[1]
	}
	quota := " (今日调用: " + todayCount + " / 每日上限: " + max[1]
	if len(expires) == 2 {
		quota += " / 到期日: " + expires[1]
	}
	return quota + ")"
}

func probeMediaCatalog(ctx context.Context, client *http.Client, baseURL, apiKey, model string) (int, map[string]any) {
	data, status, err := authorizedJSON(ctx, client, http.MethodGet, gateway.ModelsURL(baseURL), apiKey, nil)
	if err != nil || status < 200 || status >= 300 {
		code := status
		if code == 0 {
			code = http.StatusBadGateway
		}
		return http.StatusBadRequest, map[string]any{"success": false, "status": code, "error": "模型目录请求失败（HTTP " + strconv.Itoa(code) + "），请检查网关地址、凭证或额度。", "testedGeneration": false}
	}
	list, _ := data["data"].([]any)
	if list == nil {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "网关未返回有效的模型目录，无法确认模型是否可见。", "testedGeneration": false}
	}
	visible := false
	for _, item := range list {
		object, _ := item.(map[string]any)
		if stringifyConfig(object["id"]) == model {
			visible = true
		}
	}
	message := "网关连接正常，但目录中未找到该模型；生成权限和可用性尚未确认。"
	if visible {
		message = "网关连接正常，模型在目录中可见；未执行图片或视频生成。"
	}
	return http.StatusOK, map[string]any{"success": true, "model": model, "modelVisible": visible, "testedGeneration": false, "message": message}
}

func probeChat(ctx context.Context, client *http.Client, baseURL, apiKey, model string) (int, map[string]any) {
	protocol := gateway.TextTransportProtocol(ctx, model, gateway.TextProtocolForBase(ctx, model, baseURL), baseURL, "")
	if protocol == "openai-responses" {
		status, err := gateway.ProbeResponses(ctx, gateway.TextRequest{BaseURL: baseURL, APIKey: apiKey, Client: client, Timeout: 40 * time.Second}, model)
		if err != nil {
			return http.StatusBadRequest, map[string]any{"success": false, "status": status, "error": err.Error(), "textProtocol": protocol}
		}
		return http.StatusOK, map[string]any{"success": true, "model": model, "textProtocol": protocol, "testedGeneration": true}
	}
	if protocol != "openai" {
		status, _, err := gateway.CompleteText(ctx, gateway.TextRequest{
			BaseURL: baseURL, APIKey: apiKey, Protocol: protocol, Client: client, Timeout: 40 * time.Second,
			Payload: map[string]any{"model": model, "max_tokens": 4096, "reasoning_effort": "low", "messages": []map[string]string{{"role": "user", "content": "Ping. Reply PONG only."}}},
		})
		if err != nil {
			return http.StatusBadRequest, map[string]any{"success": false, "status": status, "error": err.Error(), "textProtocol": protocol}
		}
		return http.StatusOK, map[string]any{"success": true, "model": model, "textProtocol": protocol, "testedGeneration": true}
	}
	tokenField, tokenLimit := "max_tokens", 10
	if gateway.UsesMaxCompletionTokens(model) {
		tokenField, tokenLimit = "max_completion_tokens", 256
	}
	payload, _ := json.Marshal(map[string]any{
		"model": model, tokenField: tokenLimit,
		"messages": []map[string]string{{"role": "user", "content": "Ping. Reply \"PONG\" only."}},
	})
	_, status, err := authorizedJSON(ctx, client, http.MethodPost, gateway.ChatCompletionsURL(baseURL), apiKey, payload)
	if err != nil || status < 200 || status >= 300 {
		return http.StatusBadRequest, map[string]any{"success": false, "status": status, "error": "接口响应异常"}
	}
	return http.StatusOK, map[string]any{"success": true, "model": model}
}

func getJSON(ctx context.Context, client *http.Client, rawURL string) (map[string]any, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	return doJSON(client, request)
}

func authorizedJSON(ctx context.Context, client *http.Client, method, rawURL, apiKey string, body []byte) (map[string]any, int, error) {
	request, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", "application/json")
	return doJSON(client, request)
}

func doJSON(client *http.Client, request *http.Request) (map[string]any, int, error) {
	if client == nil {
		client = network.SafeClient()
	}
	if request.Header.Get("Authorization") != "" || request.Header.Get("x-api-key") != "" || request.Header.Get("x-goog-api-key") != "" {
		client = originBoundCatalogClient(client)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, response.StatusCode, err
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return nil, response.StatusCode, err
	}
	return data, response.StatusCode, nil
}

func configReason(data map[string]any, fallback string) string {
	for _, key := range []string{"reason", "error"} {
		if text := stringifyConfig(data[key]); text != "" {
			return text
		}
	}
	return fallback
}

func stringifyConfig(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func gatewayGET(ctx context.Context, client *http.Client, rawURL, token, userID string) (map[string]any, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	request.Header.Set("Accept", "application/json")
	if userID != "" {
		request.Header.Set("New-API-User", userID)
		request.Header.Set("Content-Type", "application/json")
	}
	if client == nil {
		client = network.SafeClient()
	}
	if token != "" {
		client = originBoundCatalogClient(client)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	var data map[string]any
	decoder := json.NewDecoder(io.LimitReader(response.Body, 2<<20))
	decoder.UseNumber()
	_ = decoder.Decode(&data)
	if data == nil {
		data = map[string]any{}
	}
	return data, response.StatusCode, nil
}

func firstTextValue(values ...any) string {
	for _, value := range values {
		text, ok := value.(string)
		if ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
