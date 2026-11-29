package relay

import (
	"beike.local/cloud/src/backend/internal/gateway"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

type tokenProbeResult struct {
	siteAmount     float64
	usedSiteAmount float64
	unlimited      bool
	endpoint       string
}

type probeStatusError struct {
	status int
	msg    string
}

func (e probeStatusError) Error() string { return e.msg }

// Transport errors can include credential-bearing URLs or text supplied by the peer.
func channelProbeTransportError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return errors.New("无法连接上游渠道，请检查接入地址和网络")
}

func channelSiteRoot(baseURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return strings.TrimSuffix(trimmed, "/v1")
	}
	return trimmed
}

func doJSONGet(ctx context.Context, client *http.Client, targetURL string, headers map[string]string) (int, []byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, nil, errors.New("渠道查额地址无效")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := gateway.AuthenticatedModelClient(client).Do(req)
	if err != nil {
		return 0, nil, channelProbeTransportError(err)
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	return resp.StatusCode, rawBody, nil
}

func isDirectBalanceUnit(unit string) bool {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "credits", "cny", "rmb", "usd":
		return true
	default:
		return false
	}
}

func queryUpstreamUserSelfQuota(ctx context.Context, client *http.Client, siteRoot, sysToken, userID string, quotaPerUSD int64) (float64, error) {
	status, rawBody, err := doJSONGet(ctx, client, siteRoot+"/api/user/self", map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(sysToken),
		"New-API-User":  strings.TrimSpace(userID),
	})
	if err != nil {
		return 0, err
	}
	if status < 200 || status >= 300 {
		return 0, probeStatusError{status: status, msg: fmt.Sprintf("上游 /api/user/self 返回 HTTP %d", status)}
	}

	var parsed struct {
		Success *bool `json:"success"`
		Data    *struct {
			Quota float64 `json:"quota"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return 0, errors.New("上游 /api/user/self 返回非 JSON 格式")
	}
	if parsed.Success != nil && !*parsed.Success {
		return 0, errors.New("上游 /api/user/self 鉴权或查询失败，请检查系统令牌和用户 ID")
	}
	if parsed.Data == nil {
		return 0, errors.New("上游 /api/user/self 未包含 data.quota 字段")
	}
	divisor := float64(quotaPerUSD)
	if divisor <= 0 {
		divisor = float64(relaydomain.DefaultQuotaPerUSD)
	}
	return parsed.Data.Quota / divisor, nil
}

// queryUpstreamAccountBalanceV1 请求通用 /v1/account/balance（如 SoonStudio 账户级余额与只读查询令牌）。
func queryUpstreamAccountBalanceV1(ctx context.Context, client *http.Client, siteRoot, bearerToken string) (tokenProbeResult, error) {
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return tokenProbeResult{}, errors.New("缺少可用于查询账户余额的令牌")
	}
	status, rawBody, err := doJSONGet(ctx, client, siteRoot+"/v1/account/balance", map[string]string{
		"Authorization": "Bearer " + token,
	})
	if err != nil {
		return tokenProbeResult{}, err
	}
	if status < 200 || status >= 300 {
		return tokenProbeResult{}, probeStatusError{status: status, msg: fmt.Sprintf("上游 /v1/account/balance 返回 HTTP %d", status)}
	}

	var parsed struct {
		Code    *bool    `json:"code"`
		Success *bool    `json:"success"`
		Balance *float64 `json:"balance"`
		Unit    string   `json:"unit"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
		Data *struct {
			Balance *float64 `json:"balance"`
			Unit    string   `json:"unit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return tokenProbeResult{}, errors.New("上游 /v1/account/balance 返回非 JSON 格式")
	}
	if (parsed.Code != nil && !*parsed.Code) || (parsed.Success != nil && !*parsed.Success) {
		return tokenProbeResult{}, errors.New("上游 /v1/account/balance 鉴权或查询失败")
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" && parsed.Balance == nil && parsed.Data == nil {
		return tokenProbeResult{}, errors.New("上游 /v1/account/balance 查询失败")
	}

	balPtr := parsed.Balance
	if balPtr == nil && parsed.Data != nil {
		balPtr = parsed.Data.Balance
	}
	if balPtr == nil {
		return tokenProbeResult{}, errors.New("上游 /v1/account/balance 未包含 balance 字段")
	}
	return tokenProbeResult{
		siteAmount: math.Max(0, *balPtr),
		endpoint:   "/v1/account/balance",
	}, nil
}

func queryUpstreamDashboardUsage(ctx context.Context, client *http.Client, siteRoot, apiKey string) float64 {
	now := time.Now().UTC()
	startDate := now.AddDate(0, 0, -90).Format("2006-01-02")
	endDate := now.AddDate(0, 0, 1).Format("2006-01-02")
	target := fmt.Sprintf("%s/v1/dashboard/billing/usage?start_date=%s&end_date=%s", siteRoot, startDate, endDate)
	status, rawBody, err := doJSONGet(ctx, client, target, map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(apiKey),
	})
	if err != nil || status < 200 || status >= 300 {
		return 0
	}
	var parsed struct {
		TotalUsage float64 `json:"total_usage"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil || parsed.TotalUsage <= 0 {
		return 0
	}
	return parsed.TotalUsage / 100.0
}

func queryUpstreamDashboardBilling(ctx context.Context, client *http.Client, siteRoot, apiKey string) (tokenProbeResult, float64, error) {
	status, rawBody, err := doJSONGet(ctx, client, siteRoot+"/v1/dashboard/billing/subscription", map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(apiKey),
	})
	if err != nil {
		return tokenProbeResult{}, 0, err
	}
	if status < 200 || status >= 300 {
		return tokenProbeResult{}, 0, probeStatusError{status: status, msg: fmt.Sprintf("上游 /v1/dashboard/billing/subscription 返回 HTTP %d", status)}
	}
	var parsed struct {
		HardLimitUSD       float64 `json:"hard_limit_usd"`
		SystemHardLimitUSD float64 `json:"system_hard_limit_usd"`
		SoftLimitUSD       float64 `json:"soft_limit_usd"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return tokenProbeResult{}, 0, errors.New("上游 /v1/dashboard/billing/subscription 返回非 JSON 格式")
	}
	hardLimit := parsed.HardLimitUSD
	if hardLimit <= 0 {
		hardLimit = parsed.SystemHardLimitUSD
	}
	if hardLimit <= 0 {
		hardLimit = parsed.SoftLimitUSD
	}
	if hardLimit <= 0 {
		return tokenProbeResult{}, 0, errors.New("上游 /v1/dashboard/billing/subscription 未包含有效额度上限")
	}
	usedUSD := queryUpstreamDashboardUsage(ctx, client, siteRoot, apiKey)
	if hardLimit >= 99_999_999 {
		return tokenProbeResult{
			usedSiteAmount: usedUSD,
			unlimited:      true,
			endpoint:       "/v1/dashboard/billing/subscription",
		}, hardLimit, nil
	}
	return tokenProbeResult{
		siteAmount:     math.Max(0, hardLimit-usedUSD),
		usedSiteAmount: usedUSD,
		endpoint:       "/v1/dashboard/billing/subscription",
	}, hardLimit, nil
}

func queryUpstreamApiUsageToken(ctx context.Context, client *http.Client, siteRoot, apiKey string, quotaPerUSD int64) (tokenProbeResult, error) {
	status, rawBody, err := doJSONGet(ctx, client, siteRoot+"/api/usage/token", map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(apiKey),
	})
	if err != nil {
		return tokenProbeResult{}, err
	}
	if status < 200 || status >= 300 {
		return tokenProbeResult{}, probeStatusError{status: status, msg: fmt.Sprintf("上游 /api/usage/token 返回 HTTP %d", status)}
	}
	var parsed struct {
		Code    *bool `json:"code"`
		Success *bool `json:"success"`
		Data    *struct {
			Unit           string   `json:"unit"`
			TotalGranted   float64  `json:"total_granted"`
			TotalUsed      float64  `json:"total_used"`
			TotalAvailable *float64 `json:"total_available"`
			UnlimitedQuota bool     `json:"unlimited_quota"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return tokenProbeResult{}, errors.New("上游 /api/usage/token 返回非 JSON 格式")
	}
	if (parsed.Code != nil && !*parsed.Code) || (parsed.Success != nil && !*parsed.Success) {
		return tokenProbeResult{}, errors.New("上游 /api/usage/token 鉴权或查询失败")
	}
	if parsed.Data == nil {
		return tokenProbeResult{}, errors.New("上游 /api/usage/token 未包含 data 字段")
	}

	divisor := float64(quotaPerUSD)
	if isDirectBalanceUnit(parsed.Data.Unit) {
		// SoonStudio 等站点在 unit="credits" 下直接返回可读积分，无需再按 500000 缩放
		divisor = 1.0
	} else if divisor <= 0 {
		divisor = float64(relaydomain.DefaultQuotaPerUSD)
	}
	used := math.Max(0, parsed.Data.TotalUsed) / divisor

	if parsed.Data.UnlimitedQuota {
		// 对不限额 Key，优先尝试通过 /v1/account/balance 穿透获取所属账户真实余额
		if acct, aErr := queryUpstreamAccountBalanceV1(ctx, client, siteRoot, apiKey); aErr == nil {
			return tokenProbeResult{
				siteAmount:     acct.siteAmount,
				usedSiteAmount: used,
				endpoint:       acct.endpoint,
			}, nil
		}
		if dash, hardLimit, dErr := queryUpstreamDashboardBilling(ctx, client, siteRoot, apiKey); dErr == nil && hardLimit > 0 && hardLimit < 99_999_999 {
			return dash, nil
		}
		return tokenProbeResult{
			usedSiteAmount: used,
			unlimited:      true,
			endpoint:       "/api/usage/token",
		}, nil
	}
	if parsed.Data.TotalAvailable == nil {
		return tokenProbeResult{}, errors.New("上游 /api/usage/token 未包含 total_available 字段")
	}
	return tokenProbeResult{
		siteAmount:     math.Max(0, *parsed.Data.TotalAvailable) / divisor,
		usedSiteAmount: used,
		endpoint:       "/api/usage/token",
	}, nil
}
