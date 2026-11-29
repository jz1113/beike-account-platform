package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func queryUpstreamTokenQuotaV1(ctx context.Context, client *http.Client, siteRoot, apiKey, billingCurrency string, quotaPerUSD int64) (tokenProbeResult, error) {
	status, rawBody, err := doJSONGet(ctx, client, siteRoot+"/v1/token/quota", map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(apiKey),
	})
	if err != nil {
		return tokenProbeResult{}, err
	}
	if status < 200 || status >= 300 {
		return tokenProbeResult{}, probeStatusError{status: status, msg: fmt.Sprintf("上游 /v1/token/quota 返回 HTTP %d", status)}
	}
	var parsed struct {
		Success        *bool    `json:"success"`
		Quota          *float64 `json:"quota"`
		UnlimitedQuota *bool    `json:"unlimited_quota"`
		UsedQuota      *float64 `json:"used_quota"`
		Data           *struct {
			Quota          *float64 `json:"quota"`
			UnlimitedQuota *bool    `json:"unlimited_quota"`
			UsedQuota      *float64 `json:"used_quota"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return tokenProbeResult{}, errors.New("上游 /v1/token/quota 返回非 JSON 格式")
	}
	if parsed.Success != nil && !*parsed.Success {
		return tokenProbeResult{}, errors.New("上游 /v1/token/quota 令牌额度查询失败")
	}
	quotaPtr := parsed.Quota
	if quotaPtr == nil && parsed.Data != nil {
		quotaPtr = parsed.Data.Quota
	}
	unlimitedPtr := parsed.UnlimitedQuota
	if unlimitedPtr == nil && parsed.Data != nil {
		unlimitedPtr = parsed.Data.UnlimitedQuota
	}
	usedPtr := parsed.UsedQuota
	if usedPtr == nil && parsed.Data != nil {
		usedPtr = parsed.Data.UsedQuota
	}
	isUnlimited := unlimitedPtr != nil && *unlimitedPtr
	if quotaPtr == nil && !isUnlimited {
		return tokenProbeResult{}, errors.New("上游 /v1/token/quota 响应中未找到 quota 数值")
	}

	divisor := float64(quotaPerUSD)
	if divisor <= 0 {
		divisor = float64(relaydomain.DefaultQuotaPerUSD)
	}
	isQuotaCurrency := strings.EqualFold(strings.TrimSpace(billingCurrency), "QUOTA")

	siteQuota := 0.0
	if quotaPtr != nil {
		siteQuota = *quotaPtr
	}
	if isQuotaCurrency && siteQuota >= 1000 {
		siteQuota /= divisor
	}
	usedSite := 0.0
	if usedPtr != nil && *usedPtr > 0 {
		usedSite = *usedPtr
		if isQuotaCurrency && usedSite >= 1000 {
			usedSite /= divisor
		}
	}

	if isUnlimited || siteQuota == 0 {
		if dash, hardLimit, dErr := queryUpstreamDashboardBilling(ctx, client, siteRoot, apiKey); dErr == nil {
			if hardLimit > 0 && hardLimit < 99_999_999 {
				return dash, nil
			}
			usedVal := dash.usedSiteAmount
			if usedVal <= 0 {
				usedVal = usedSite
			}
			return tokenProbeResult{
				usedSiteAmount: usedVal,
				unlimited:      true,
				endpoint:       "/v1/token/quota",
			}, nil
		}
		if isUnlimited {
			return tokenProbeResult{
				usedSiteAmount: usedSite,
				unlimited:      true,
				endpoint:       "/v1/token/quota",
			}, nil
		}
		return tokenProbeResult{
			siteAmount:     0,
			usedSiteAmount: usedSite,
			endpoint:       "/v1/token/quota",
		}, nil
	}
	return tokenProbeResult{
		siteAmount:     siteQuota,
		usedSiteAmount: usedSite,
		endpoint:       "/v1/token/quota",
	}, nil
}

func preferProbeErr(current, next error) error {
	if next == nil {
		return current
	}
	if current == nil {
		return next
	}
	var curStatus, nextStatus probeStatusError
	curNotFound := errors.As(current, &curStatus) && (curStatus.status == http.StatusNotFound || curStatus.status == http.StatusMethodNotAllowed)
	nextNotFound := errors.As(next, &nextStatus) && (nextStatus.status == http.StatusNotFound || nextStatus.status == http.StatusMethodNotAllowed)
	if curNotFound && !nextNotFound {
		return next
	}
	return current
}

func probeSingleToken(ctx context.Context, client *http.Client, siteRoot, apiKey, billingCurrency string, quotaPerUSD int64) (tokenProbeResult, error) {
	var bestErr error
	if res, err := queryUpstreamApiUsageToken(ctx, client, siteRoot, apiKey, quotaPerUSD); err == nil {
		return res, nil
	} else {
		bestErr = preferProbeErr(bestErr, err)
	}
	if res, err := queryUpstreamTokenQuotaV1(ctx, client, siteRoot, apiKey, billingCurrency, quotaPerUSD); err == nil {
		return res, nil
	} else {
		bestErr = preferProbeErr(bestErr, err)
	}
	if res, _, err := queryUpstreamDashboardBilling(ctx, client, siteRoot, apiKey); err == nil {
		return res, nil
	} else {
		bestErr = preferProbeErr(bestErr, err)
	}
	if res, err := queryUpstreamAccountBalanceV1(ctx, client, siteRoot, apiKey); err == nil {
		return res, nil
	} else {
		bestErr = preferProbeErr(bestErr, err)
	}
	return tokenProbeResult{}, bestErr
}

func dedupeProbeKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, raw := range keys {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func probeUpstreamTokenPool(ctx context.Context, client *http.Client, siteRoot string, keys []string, billingCurrency string, quotaPerUSD int64) (tokenProbeResult, error) {
	uniqueKeys := dedupeProbeKeys(keys)
	if len(uniqueKeys) == 0 {
		return tokenProbeResult{}, errors.New("渠道未配置可用 API Key，无法自动查询令牌额度")
	}

	var (
		perKeyCount          int
		totalPerKeySite      float64
		totalPerKeyUsed      float64
		perKeyEndpoint       string
		hasAccountLevel      bool
		accountLevelSite     float64
		accountLevelUsed     float64
		accountLevelEndpoint string
		unlimitedCount       int
		totalUnlimUsed       float64
		unlimitedEndpoint    string
		bestErr              error
	)

	for _, key := range uniqueKeys {
		res, err := probeSingleToken(ctx, client, siteRoot, key, billingCurrency, quotaPerUSD)
		if err != nil {
			bestErr = preferProbeErr(bestErr, err)
			continue
		}
		if res.unlimited {
			unlimitedCount++
			totalUnlimUsed += res.usedSiteAmount
			if unlimitedEndpoint == "" {
				unlimitedEndpoint = res.endpoint
			}
			continue
		}
		// 账户级余额接口（如 SoonStudio /v1/account/balance）对同账号多把 Key 返回同一余额，严禁叠加翻倍
		if res.endpoint == "/v1/account/balance" {
			if !hasAccountLevel {
				hasAccountLevel = true
				accountLevelSite = res.siteAmount
				accountLevelEndpoint = res.endpoint
			}
			accountLevelUsed += res.usedSiteAmount
			continue
		}
		perKeyCount++
		totalPerKeySite += res.siteAmount
		totalPerKeyUsed += res.usedSiteAmount
		if perKeyEndpoint == "" {
			perKeyEndpoint = res.endpoint
		}
	}

	if perKeyCount > 0 {
		return tokenProbeResult{
			siteAmount:     totalPerKeySite,
			usedSiteAmount: totalPerKeyUsed,
			endpoint:       perKeyEndpoint,
		}, nil
	}
	if hasAccountLevel {
		return tokenProbeResult{
			siteAmount:     accountLevelSite,
			usedSiteAmount: accountLevelUsed,
			endpoint:       accountLevelEndpoint,
		}, nil
	}
	if unlimitedCount > 0 {
		return tokenProbeResult{
			usedSiteAmount: totalUnlimUsed,
			unlimited:      true,
			endpoint:       unlimitedEndpoint,
		}, nil
	}
	if bestErr == nil {
		bestErr = errors.New("上游未返回可识别的令牌额度接口响应")
	}
	return tokenProbeResult{}, bestErr
}

// probeUpstreamAccountSelf 统一探测主账户余额，兼容 New-API (/api/user/self) 与 SoonStudio (/v1/account/balance)。
func probeUpstreamAccountSelf(ctx context.Context, client *http.Client, siteRoot, sysToken, upstreamUserID string, keys []string, quotaPerUSD int64) (tokenProbeResult, error) {
	sys := strings.TrimSpace(sysToken)
	uid := strings.TrimSpace(upstreamUserID)
	pool := dedupeProbeKeys(keys)

	var bestErr error
	tryAccountBalanceFallback := func() (tokenProbeResult, bool) {
		if sys != "" {
			if res, err := queryUpstreamAccountBalanceV1(ctx, client, siteRoot, sys); err == nil {
				return res, true
			} else {
				bestErr = preferProbeErr(bestErr, err)
			}
		}
		if len(pool) > 0 {
			if res, err := queryUpstreamAccountBalanceV1(ctx, client, siteRoot, pool[0]); err == nil {
				return res, true
			} else {
				bestErr = preferProbeErr(bestErr, err)
			}
		}
		return tokenProbeResult{}, false
	}

	if sys == "" {
		if res, ok := tryAccountBalanceFallback(); ok {
			return res, nil
		}
		var st probeStatusError
		if bestErr != nil && !(errors.As(bestErr, &st) && (st.status == http.StatusNotFound || st.status == http.StatusMethodNotAllowed)) {
			return tokenProbeResult{}, bestErr
		}
		return tokenProbeResult{}, errors.New("站点账户查额需先填写系统访问令牌或只读查询令牌")
	}

	if strings.HasPrefix(strings.ToLower(sys), "sk-soon") || uid == "" {
		if res, ok := tryAccountBalanceFallback(); ok {
			return res, nil
		}
		if bestErr != nil {
			return tokenProbeResult{}, bestErr
		}
		return tokenProbeResult{}, errors.New("站点账户查额需填写 New-API 用户 ID 与系统令牌，或配置支持账户查额的只读令牌 / API Key")
	}

	siteQuota, err := queryUpstreamUserSelfQuota(ctx, client, siteRoot, sys, uid, quotaPerUSD)
	if err == nil {
		return tokenProbeResult{siteAmount: siteQuota, endpoint: "/api/user/self"}, nil
	}
	bestErr = preferProbeErr(bestErr, err)

	// New-API /api/user/self 失败时（如 SoonStudio 返回 401/404），尝试通用 /v1/account/balance 回退
	if res, ok := tryAccountBalanceFallback(); ok {
		return res, nil
	}
	return tokenProbeResult{}, bestErr
}
