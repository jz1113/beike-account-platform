package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/gateway"
)

// 该结果表示上游证据不足，绑定留待校验。人工免校验仍由管理员显式设置。
type inconclusiveBindingProbe string

func (reason inconclusiveBindingProbe) Error() string { return string(reason) }

type bindingCatalog struct {
	models []upstreamRawModel
	err    error
}

func verifyCatalogBinding(ctx context.Context, client *http.Client, base, key, protocol string, binding ChannelModelBinding, cache map[string]bindingCatalog) error {
	if !channelEndpointAllowed(base, binding.EndpointOverride) {
		return errChannelEndpoint
	}
	root := gateway.NormalizeGatewayBaseURL(base)
	target := gateway.ModelsURL(base)
	if queue, auth := gateway.FalQueueBase(base, protocol == "fal"); queue != "" {
		if auth == "Key" {
			return inconclusiveBindingProbe("Fal 直连提供公开模型目录，无法用该目录验证队列密钥或生成权限")
		}
		target = gateway.ModelsURL(strings.TrimSuffix(queue, "/fal"))
	} else if protocol == "gemini" {
		target = strings.TrimSuffix(root, "/v1beta") + "/v1beta/models"
	} else if protocol == "ark" {
		target = strings.TrimSuffix(root, "/api/v3") + "/api/v3/models"
	}
	if binding.EndpointOverride != "" {
		return inconclusiveBindingProbe("该绑定使用自定义生成端点，无法从默认目录验证该端点；可在独立确认后设置免校验")
	}
	cacheKey := protocol + "|" + target
	entry, ok := cache[cacheKey]
	if !ok {
		models, err := readBindingCatalog(ctx, client, protocol, base, target, key)
		entry = bindingCatalog{models, err}
		if cache != nil {
			cache[cacheKey] = entry
		}
	}
	if entry.err != nil {
		return entry.err
	}
	for _, model := range entry.models {
		if strings.EqualFold(model.ID, binding.UpstreamModelID) {
			return nil
		}
	}
	return inconclusiveBindingProbe("已读取渠道模型目录，但其中没有该上游模型，生成权限仍待验证")
}

func readBindingCatalog(ctx context.Context, client *http.Client, protocol, base, target, key string) ([]upstreamRawModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, inconclusiveBindingProbe("渠道模型目录地址无效")
	}
	applyProbeAuthHeaders(req, protocol, base, key)
	req.Header.Set("Accept", "application/json")
	resp, err := gateway.AuthenticatedModelClient(client).Do(req)
	if err != nil {
		return nil, channelProbeTransportError(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("渠道密钥鉴权失败（HTTP %d）", resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, inconclusiveBindingProbe(fmt.Sprintf("无法读取渠道模型目录（HTTP %d），请核对地址和目录权限", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, inconclusiveBindingProbe("无法读取渠道模型目录")
	}
	models, err := parseUpstreamModelDirectory(protocol, raw)
	if err != nil {
		return nil, inconclusiveBindingProbe("上游未返回有效模型目录，无法验证模型权限")
	}
	return models, nil
}
