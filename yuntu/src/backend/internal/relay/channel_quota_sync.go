package relay

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// ChannelBalanceSyncResult 描述单渠道上游余额同步结果摘要。
type ChannelBalanceSyncResult struct {
	ChannelID       string  `json:"channelId"`
	ChannelName     string  `json:"channelName"`
	ModeUsed        string  `json:"modeUsed"`
	Success         bool    `json:"success"`
	BalanceRaw      float64 `json:"balanceRaw"`
	BalanceCNYCents int64   `json:"balanceCnyCents"`
	Error           string  `json:"error,omitempty"`
}

// ChannelBalanceProbeInput 描述前端弹窗探测或覆盖同步的参数。
type ChannelBalanceProbeInput struct {
	BaseURL          string   `json:"baseUrl"`
	BillingCurrency  string   `json:"billingCurrency"`
	QuotaPerUSD      int64    `json:"quotaPerUsd"`
	CustomFXRate     string   `json:"customFxRate"`
	BalanceQueryMode string   `json:"balanceQueryMode"`
	APIKeys          []string `json:"apiKeys"`
	UpstreamUserID   string   `json:"upstreamUserId"`
	SystemToken      string   `json:"systemToken"`
	ClearSystemToken bool     `json:"clearSystemToken"`
	DryRun           bool     `json:"dryRun"`
}

// ChannelBalanceProbeOutcome 描述单次余额探测或同步的详细结果。
type ChannelBalanceProbeOutcome struct {
	ModeUsed        string  `json:"modeUsed"`
	EndpointUsed    string  `json:"endpointUsed,omitempty"`
	UnlimitedToken  bool    `json:"unlimitedToken,omitempty"`
	UsedRaw         float64 `json:"usedRaw,omitempty"`
	UsedCNYYuan     float64 `json:"usedCnyYuan,omitempty"`
	BalanceRaw      float64 `json:"balanceRaw"`
	BalanceCNYCents int64   `json:"balanceCnyCents"`
	Message         string  `json:"message,omitempty"`
}

func convertSiteQuotaToCents(siteQuota float64, billingCurrency string, usdRate float64) (float64, int64) {
	if siteQuota < 0 || math.IsNaN(siteQuota) || math.IsInf(siteQuota, 0) {
		return 0, 0
	}
	balRaw := math.Round(siteQuota*10000) / 10000
	cur := strings.ToUpper(strings.TrimSpace(billingCurrency))
	if cur == "CNY" || cur == "RMB" {
		return balRaw, int64(math.Round(siteQuota * 100))
	}
	return balRaw, int64(math.Round(siteQuota * usdRate * 100))
}

func probeChannelBalance(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID string, in ChannelBalanceProbeInput) (ChannelBalanceProbeOutcome, error) {
	var saved channelBalanceSettings
	if channelID != "" && channelID != "_probe" && store.available() {
		var err error
		saved, err = store.channelBalanceSettings(ctx, channelID)
		if err != nil {
			return ChannelBalanceProbeOutcome{}, errors.New("未找到指定算力渠道")
		}
	}

	baseURL := strings.TrimSpace(in.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(saved.baseURL)
	}
	if baseURL == "" {
		return ChannelBalanceProbeOutcome{}, errors.New("请先填写接入地址 (Base URL)")
	}
	if saved.baseURL != "" && !sameChannelOrigin(saved.baseURL, baseURL) {
		saved.keysRef, saved.systemTokenRef, saved.upstreamUserID = "", "", ""
	}
	siteRoot := channelSiteRoot(baseURL)
	if cfg.Production() && !network.SafeURL(siteRoot) {
		return ChannelBalanceProbeOutcome{}, errors.New("渠道地址未通过安全 URL 校验")
	}

	billingCurrency := strings.TrimSpace(in.BillingCurrency)
	if billingCurrency == "" {
		billingCurrency = saved.currency
	}
	billingCurrency = relaydomain.NormalizeBillingCurrency(billingCurrency)

	quotaPerUSD := in.QuotaPerUSD
	if quotaPerUSD <= 0 {
		quotaPerUSD = saved.quotaPerUSD
	}
	if quotaPerUSD <= 0 {
		quotaPerUSD = relaydomain.DefaultQuotaPerUSD
	}
	customFX := strings.TrimSpace(in.CustomFXRate)
	if customFX == "" {
		customFX = saved.customFX
	}

	mode := normalizeBalanceQueryMode(in.BalanceQueryMode)
	if strings.TrimSpace(in.BalanceQueryMode) == "" {
		mode = normalizeBalanceQueryMode(saved.mode)
	}

	keys := dedupeProbeKeys(in.APIKeys)
	if len(keys) == 0 && strings.TrimSpace(saved.keysRef) != "" {
		var err error
		keys, err = loadChannelKeys(cfg, channelID, baseURL, saved.keysRef)
		if err != nil {
			return ChannelBalanceProbeOutcome{}, errChannelKeyPoolUnavailable
		}
	}
	upstreamUserID := strings.TrimSpace(in.UpstreamUserID)
	if upstreamUserID == "" {
		upstreamUserID = strings.TrimSpace(saved.upstreamUserID)
	}
	sysToken := strings.TrimSpace(in.SystemToken)
	if sysToken == "" && !in.ClearSystemToken && strings.TrimSpace(saved.systemTokenRef) != "" {
		var err error
		sysToken, err = auth.LoadChannelCredential(cfg, channelID, baseURL, auth.ChannelSystemToken, saved.systemTokenRef)
		if err != nil {
			return ChannelBalanceProbeOutcome{}, errors.New("无法从独立凭据库读取渠道系统令牌")
		}
	}

	if mode == "none" || mode == "usage_only" {
		return ChannelBalanceProbeOutcome{ModeUsed: mode}, errors.New("当前记账方式无需请求上游余额接口")
	}
	resolvedMode := mode
	if mode == "auto" {
		if sysToken != "" {
			resolvedMode = "user_self"
		} else {
			resolvedMode = "token_quota"
		}
	}

	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	usdRate := store.effectiveChannelUsdRate(ctx, customFX)

	if resolvedMode == "user_self" {
		probe, err := probeUpstreamAccountSelf(ctx, client, siteRoot, sysToken, upstreamUserID, keys, quotaPerUSD)
		if err != nil {
			return ChannelBalanceProbeOutcome{ModeUsed: resolvedMode}, err
		}
		balRaw, balCents := convertSiteQuotaToCents(probe.siteAmount, billingCurrency, usdRate)
		return ChannelBalanceProbeOutcome{
			ModeUsed:        resolvedMode,
			EndpointUsed:    probe.endpoint,
			BalanceRaw:      balRaw,
			BalanceCNYCents: balCents,
			Message:         fmt.Sprintf("探测成功（%s）：主账户剩余约 ¥%.2f", probe.endpoint, float64(balCents)/100.0),
		}, nil
	}

	if len(keys) == 0 {
		return ChannelBalanceProbeOutcome{ModeUsed: resolvedMode}, errors.New("请先填写至少一把上游 API Key")
	}
	probe, err := probeUpstreamTokenPool(ctx, client, siteRoot, keys, billingCurrency, quotaPerUSD)
	if err != nil {
		return ChannelBalanceProbeOutcome{ModeUsed: resolvedMode}, err
	}
	if probe.unlimited {
		usedRaw, usedCents := convertSiteQuotaToCents(probe.usedSiteAmount, billingCurrency, usdRate)
		usedYuan := float64(usedCents) / 100.0
		msg := fmt.Sprintf("已识别为无限额度令牌（%s）", probe.endpoint)
		if usedYuan > 0 {
			msg += fmt.Sprintf("，上游累计已用约 ¥%.2f", usedYuan)
		}
		return ChannelBalanceProbeOutcome{
			ModeUsed:       resolvedMode,
			EndpointUsed:   probe.endpoint,
			UnlimitedToken: true,
			UsedRaw:        usedRaw,
			UsedCNYYuan:    usedYuan,
			Message:        msg,
		}, nil
	}
	balRaw, balCents := convertSiteQuotaToCents(probe.siteAmount, billingCurrency, usdRate)
	usedRaw, usedCents := convertSiteQuotaToCents(probe.usedSiteAmount, billingCurrency, usdRate)
	return ChannelBalanceProbeOutcome{
		ModeUsed:        resolvedMode,
		EndpointUsed:    probe.endpoint,
		UsedRaw:         usedRaw,
		UsedCNYYuan:     float64(usedCents) / 100.0,
		BalanceRaw:      balRaw,
		BalanceCNYCents: balCents,
		Message:         fmt.Sprintf("探测成功（%s）：剩余约 ¥%.2f", probe.endpoint, float64(balCents)/100.0),
	}, nil
}

func syncChannelBalance(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID string, explicit bool) (RelayChannelRecord, string, error) {
	rec, outcome, err := syncChannelBalanceWithStore(ctx, store, cfg, client, channelID, explicit)
	return rec, outcome.ModeUsed, err
}

func syncChannelBalanceWithStore(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID string, explicit bool) (RelayChannelRecord, ChannelBalanceProbeOutcome, error) {
	saved, err := store.channelBalanceSettings(ctx, channelID)
	baseURL, billingCurrency, quotaPerUSD, customFXRate := saved.baseURL, saved.currency, saved.quotaPerUSD, saved.customFX
	keysRef, modeRaw, upstreamUserID, systemTokenRef := saved.keysRef, saved.mode, saved.upstreamUserID, saved.systemTokenRef
	if err != nil {
		return RelayChannelRecord{}, ChannelBalanceProbeOutcome{}, errors.New("未找到指定算力渠道")
	}

	mode := normalizeBalanceQueryMode(modeRaw)
	if mode == "none" || mode == "usage_only" {
		rec, _ := store.channelByID(ctx, cfg, channelID)
		msg := "该渠道未启用自动查额"
		if explicit {
			msg = "当前渠道为本地账本或仅统计消耗模式，无需同步上游接口"
		}
		return rec, ChannelBalanceProbeOutcome{ModeUsed: mode}, errors.New(msg)
	}

	sysToken, tokenErr := auth.LoadChannelCredential(cfg, channelID, baseURL, auth.ChannelSystemToken, systemTokenRef)
	keys, keysErr := loadChannelKeys(cfg, channelID, baseURL, keysRef)
	if tokenErr != nil || keysErr != nil {
		rec, m, err := store.recordBalanceSyncErr(ctx, cfg, channelID, mode, "无法从独立凭据库读取渠道凭据")
		return rec, ChannelBalanceProbeOutcome{ModeUsed: m}, err
	}

	resolvedMode := mode
	if mode == "auto" {
		if strings.TrimSpace(sysToken) != "" {
			resolvedMode = "user_self"
		} else {
			resolvedMode = "token_quota"
		}
	}

	siteRoot := channelSiteRoot(baseURL)
	if cfg.Production() && !network.SafeURL(siteRoot) {
		rec, m, rErr := store.recordBalanceSyncErr(ctx, cfg, channelID, resolvedMode, "渠道地址未通过安全 URL 校验")
		return rec, ChannelBalanceProbeOutcome{ModeUsed: m}, rErr
	}
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}

	usdRate := store.effectiveChannelUsdRate(ctx, customFXRate)
	var probe tokenProbeResult
	switch resolvedMode {
	case "user_self":
		probe, err = probeUpstreamAccountSelf(ctx, client, siteRoot, sysToken, upstreamUserID, keys, quotaPerUSD)
	case "token_quota":
		probe, err = probeUpstreamTokenPool(ctx, client, siteRoot, keys, billingCurrency, quotaPerUSD)
	}
	if err != nil {
		rec, m, rErr := store.recordBalanceSyncErr(ctx, cfg, channelID, resolvedMode, err.Error())
		return rec, ChannelBalanceProbeOutcome{ModeUsed: m}, rErr
	}

	ts := nowTS()
	if probe.unlimited {
		usedRaw, usedCents := convertSiteQuotaToCents(probe.usedSiteAmount, billingCurrency, usdRate)
		usedYuan := float64(usedCents) / 100.0
		note := "[INFO] 无限额度令牌"
		if usedYuan > 0 {
			note = fmt.Sprintf("[INFO] 无限额度令牌 · 上游已用 ¥%.2f", usedYuan)
		}
		if probe.endpoint != "" {
			note += " (" + probe.endpoint + ")"
		}
		if err := store.saveUnlimitedQuota(ctx, channelID, ts, note); err != nil {
			return RelayChannelRecord{}, ChannelBalanceProbeOutcome{ModeUsed: resolvedMode}, err
		}
		rec, err := store.channelByID(ctx, cfg, channelID)
		return rec, ChannelBalanceProbeOutcome{
			ModeUsed:        resolvedMode,
			EndpointUsed:    probe.endpoint,
			UnlimitedToken:  true,
			UsedRaw:         usedRaw,
			UsedCNYYuan:     usedYuan,
			BalanceRaw:      rec.BalanceRaw,
			BalanceCNYCents: rec.BalanceCNYCents,
			Message:         rec.BalanceSyncNote,
		}, err
	}

	balRaw, balCents := convertSiteQuotaToCents(probe.siteAmount, billingCurrency, usdRate)
	usedRaw, usedCents := convertSiteQuotaToCents(probe.usedSiteAmount, billingCurrency, usdRate)
	syncNote := ""
	if probe.endpoint != "" {
		syncNote = fmt.Sprintf("[INFO] 已通过 %s 同步", probe.endpoint)
	}
	if err := store.saveChannelQuota(ctx, channelID, ts, syncNote, balRaw, balCents); err != nil {
		return RelayChannelRecord{}, ChannelBalanceProbeOutcome{ModeUsed: resolvedMode}, err
	}
	rec, err := store.channelByID(ctx, cfg, channelID)
	return rec, ChannelBalanceProbeOutcome{
		ModeUsed:        resolvedMode,
		EndpointUsed:    probe.endpoint,
		UsedRaw:         usedRaw,
		UsedCNYYuan:     float64(usedCents) / 100.0,
		BalanceRaw:      balRaw,
		BalanceCNYCents: balCents,
		Message:         fmt.Sprintf("已同步渠道余额：¥%.2f", float64(balCents)/100.0),
	}, err
}

func syncAllEnabledChannelBalances(ctx context.Context, store relayStore, cfg config.Config, client *http.Client) ([]ChannelBalanceSyncResult, int, int, int, error) {
	targets, skipped, err := store.balanceSyncTargets(ctx)
	if err != nil {
		return nil, 0, 0, 0, err
	}

	results := make([]ChannelBalanceSyncResult, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, item balanceSyncTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rec, modeUsed, syncErr := syncChannelBalance(ctx, store, cfg, client, item.id, false)
			res := ChannelBalanceSyncResult{
				ChannelID:       item.id,
				ChannelName:     item.name,
				ModeUsed:        modeUsed,
				Success:         syncErr == nil,
				BalanceRaw:      rec.BalanceRaw,
				BalanceCNYCents: rec.BalanceCNYCents,
			}
			if syncErr != nil {
				res.Error = syncErr.Error()
			}
			results[idx] = res
		}(i, tgt)
	}
	wg.Wait()

	synced, failed := 0, 0
	for _, r := range results {
		if r.Success {
			synced++
		} else {
			failed++
		}
	}
	return results, synced, failed, skipped, nil
}
