package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/httpx"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

var roundRobinCounter atomic.Uint64

type candidateBinding struct {
	channelID                 string
	channelName               string
	channelProtocol           string
	billingCurrency           string
	quotaPerUSD               int64
	customFXRate              string
	baseURL                   string
	keysRef                   string
	costFactor                float64
	priority                  int
	priorityOverride          int
	weight                    int
	successRate               float64
	avgLatencyMs              int
	upstreamModelID           string
	protocolOverride          string
	endpointOverride          string
	unitCostCurrency          string
	unitCostOverrideMicros    int64
	unitCostOutOverrideMicros int64
	margin                    relaydomain.MarginHealth
}

func reservePlatformRoute(ctx context.Context, store relayStore, cfg config.Config, req relaydomain.RouteRequest, canonical, modality, rawPlatformKey string) (relaydomain.ResolvedRoute, error) {
	submissionID := strings.TrimSpace(req.SubmissionID)
	if submissionID == "" {
		id, err := auth.NewID("sub")
		if err != nil {
			return relaydomain.ResolvedRoute{}, err
		}
		submissionID = id
	}

	keyID, userID, err := resolveUserPlatformKey(ctx, store, req.UserID, rawPlatformKey)
	if err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	// Only a newly claimed reservation authorizes dispatch. Replays use the original receipt.
	workspace := httpx.WorkspaceIn(ctx)
	if err := checkSubmission(ctx, store.db, submissionID, workspace, req.UserID, keyID, req.ReceiptFingerprint); err != nil {
		return relaydomain.ResolvedRoute{}, err
	}

	// 3. 读取定价配置与全局防亏损策略。
	setting, err := store.pricingSetting(ctx)
	if err != nil {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusInternalServerError, Message: "读取积分定价配置失败"}
	}
	if rawTrimmed := strings.TrimSpace(req.RawModel); rawTrimmed != "" && !strings.EqualFold(rawTrimmed, canonical) {
		// 若渠道已直接按原始模型 ID 建立启用中的映射绑定，优先使用原始 ID 调度，避免被静态别名强行改写。
		if directID, qErr := store.directCanonicalModel(ctx, rawTrimmed, modality); qErr == nil && directID != "" {
			canonical = directID
		}
	}
	price, err := store.modelPrice(ctx, cfg.Root, canonical, modality)
	if err != nil {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusInternalServerError, Message: "读取模型价格失败"}
	}
	if !price.Enabled || price.Archived {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusForbidden, Message: "该模型已在平台停用或归档，请联系管理员或改用自有 Key"}
	}

	// 4. 按（模态 × 标准模型）查询可用已验证渠道绑定，企业内部模式下允许跳过 C 端毛利保护拦截。
	accountType := httpx.EnterpriseAccountType(ctx)
	skipMarginLoss := cfg.Enterprise != nil && accountType != "" && accountType != "c_user"
	candidates, err := selectHealthyCandidates(ctx, store, canonical, modality, price, setting, req.ExcludeChans, skipMarginLoss)
	if err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	if len(candidates) == 0 {
		return relaydomain.ResolvedRoute{}, &RouteError{
			Status:  http.StatusServiceUnavailable,
			Message: fmt.Sprintf("模型「%s（%s）」暂无已验证且满足毛利保护的算力渠道，请稍后重试或联系管理员配置渠道定价", canonical, modality),
			Code:    "NO_HEALTHY_CHANNEL",
		}
	}

	chosen := candidates[0]
	keys, err := loadChannelKeys(cfg, chosen.channelID, chosen.baseURL, chosen.keysRef)
	if err != nil || len(keys) == 0 {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusInternalServerError, Message: errChannelKeyPoolUnavailable.Error()}
	}
	keyIndex := int(roundRobinCounter.Add(1)-1) % len(keys)
	selectedKey := keys[keyIndex]

	effProto := chosen.protocolOverride
	if effProto == "" {
		effProto = chosen.channelProtocol
	}
	selfHostedFree := relaydomain.IsSelfHostedProtocolOrBase(effProto, chosen.baseURL)

	// 5. 计算最大预扣微积分（自建推理渠道免扣积分）。
	maxUnits := req.EstimatedUnits
	if maxUnits <= 0 {
		maxUnits = 1
	}
	inTok := req.MaxPromptToks
	if inTok <= 0 {
		inTok = 4096
	}
	outTok := req.MaxOutputToks
	if outTok <= 0 {
		outTok = 2048
	}
	var estimatedMicros int64
	if !selfHostedFree {
		estimatedMicros = relaydomain.CalculateUsagePointsMicros(price, maxUnits, inTok, outTok)
		if estimatedMicros <= 0 {
			estimatedMicros = 1
		}
	}

	priceSnapshot, err := json.Marshal(price)
	if err != nil {
		return relaydomain.ResolvedRoute{}, err
	}

	// 6. BEGIN IMMEDIATE 原子事务检查可用余额并预扣 microsReserved。
	resID, err := auth.NewID("rsv")
	if err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	ts := nowTS()
	tx, err := store.beginReservation(ctx)
	if err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	defer tx.rollback()
	if err := checkSubmission(ctx, tx.tx, submissionID, workspace, req.UserID, keyID, req.ReceiptFingerprint); err != nil {
		return relaydomain.ResolvedRoute{}, err
	}

	balance, err := tx.keyBalance(ctx, keyID)
	if err != nil {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusBadRequest, Message: "专属 Key 不可用或未找到", Code: "NO_ACTIVE_KEY"}
	}
	if balance.boundUserID != "" && balance.boundUserID != userID {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusForbidden, Message: "专属 Key 的绑定身份已变更", Code: "KEY_BOUND_OTHER"}
	}
	if balance.assignedEmail != "" && balance.boundUserID == "" {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusForbidden, Message: "请先使用分配邮箱登录并绑定此专属 Key", Code: "KEY_BINDING_REQUIRED"}
	}
	if balance.status != "active" {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusForbidden, Message: "专属 Key 已停用或作废", Code: "KEY_INACTIVE"}
	}
	if isPlatformKeyExpired(balance.expiresAt, time.Now().UTC()) {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusForbidden, Message: "专属 Key 已过期，请联系管理员续期", Code: "KEY_EXPIRED"}
	}
	available := balance.total - balance.used - balance.reserved
	if available < estimatedMicros {
		return relaydomain.ResolvedRoute{}, &RouteError{
			Status:  http.StatusPaymentRequired,
			Message: fmt.Sprintf("专属 Key 可用积分不足（当前剩余 %.2f 积分，本次预估需 %.2f 积分）", float64(available)/float64(relaydomain.MicrosPerPoint), float64(estimatedMicros)/float64(relaydomain.MicrosPerPoint)),
			Code:    "INSUFFICIENT_POINTS",
		}
	}

	if err := tx.reserveBalance(ctx, keyID, ts, estimatedMicros); err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	if err := tx.insertReservation(ctx, reservationWrite{
		id: resID, submissionID: submissionID, userID: userID, keyID: keyID,
		channelID: chosen.channelID, channelKeyIndex: keyIndex, canonical: canonical,
		workspace: workspace, requestUser: req.UserID, credentialFingerprint: credentialFingerprint(chosen.baseURL, selectedKey), requestFingerprint: req.ReceiptFingerprint,
		upstream: chosen.upstreamModelID, modality: modality, protocol: effProto,
		endpointOverride: chosen.endpointOverride, endpoint: strings.TrimSpace(req.Endpoint),
		clientIP: strings.TrimSpace(req.ClientIP), micros: estimatedMicros, at: ts, priceSnapshotJSON: string(priceSnapshot),
	}); err != nil {
		return relaydomain.ResolvedRoute{}, err
	}
	if err := tx.commit(); err != nil {
		return relaydomain.ResolvedRoute{}, err
	}

	base := gateway.NormalizeGatewayBaseURL(chosen.baseURL)
	if base == "" {
		base = strings.TrimRight(chosen.baseURL, "/")
	}
	return relaydomain.ResolvedRoute{
		Mode:             "platform",
		UserID:           userID,
		KeyID:            keyID,
		ChannelID:        chosen.channelID,
		ChannelName:      chosen.channelName,
		ChannelKeyIndex:  keyIndex,
		ReservationID:    resID,
		SubmissionID:     submissionID,
		CanonicalModel:   canonical,
		UpstreamModel:    chosen.upstreamModelID,
		Modality:         modality,
		Protocol:         effProto,
		EndpointOverride: chosen.endpointOverride,
		Endpoint:         strings.TrimSpace(req.Endpoint),
		ClientIP:         strings.TrimSpace(req.ClientIP),
		BaseURL:          base,
		APIKey:           selectedKey,
		ReservedMicros:   estimatedMicros,
	}, nil
}

func resolveUserPlatformKey(ctx context.Context, store relayStore, userID, rawPlatformKey string) (keyID string, resolvedUserID string, err error) {
	if isPlatformKeyString(rawPlatformKey) {
		keyID, boundUserID, assignedEmail, status, expiresAt, err := store.platformKeyByHash(ctx, auth.HashToken(rawPlatformKey))
		if errors.Is(err, errRelayNoRows) {
			return "", "", &RouteError{Status: http.StatusUnauthorized, Message: "提供的贝壳云图专属 Key 无效", Code: "INVALID_KEY"}
		}
		if err != nil {
			return "", "", err
		}
		if status != "active" {
			return "", "", &RouteError{Status: http.StatusForbidden, Message: "专属 Key 已停用或作废", Code: "KEY_INACTIVE"}
		}
		if isPlatformKeyExpired(expiresAt, time.Now().UTC()) {
			return "", "", &RouteError{Status: http.StatusForbidden, Message: "专属 Key 已过期", Code: "KEY_EXPIRED"}
		}
		if assignedEmail != "" && boundUserID == "" {
			return "", "", &RouteError{Status: http.StatusForbidden, Message: "请先使用分配邮箱登录并绑定此专属 Key", Code: "KEY_BINDING_REQUIRED"}
		}
		if userID != "" && boundUserID != "" && boundUserID != userID {
			return "", "", &RouteError{Status: http.StatusForbidden, Message: "该专属 Key 已绑定其他账号，不能跨账号使用", Code: "KEY_BOUND_OTHER"}
		}
		if userID == "" {
			userID = boundUserID
		}
		return keyID, userID, nil
	}

	if strings.TrimSpace(userID) == "" {
		return "", "", &RouteError{
			Status:        http.StatusBadRequest,
			Message:       "请先登录账号并绑定专属 Key，或在设置中添加自有 API Key",
			MissingConfig: "apiKey",
			Code:          "NO_ACTIVE_KEY",
		}
	}
	keyID, err = store.activePlatformKey(ctx, userID)
	if err != nil || strings.TrimSpace(keyID) == "" {
		return "", "", &RouteError{
			Status:        http.StatusBadRequest,
			Message:       "尚未绑定平台专属 Key，请前往「设置 → API 接入」输入专属 Key 或配置自有 API Key",
			MissingConfig: "apiKey",
			Code:          "NO_ACTIVE_KEY",
		}
	}
	return keyID, userID, nil
}

func selectHealthyCandidates(
	ctx context.Context,
	store relayStore,
	canonical, modality string,
	price relaydomain.ModelPrice,
	setting relaydomain.PricingSetting,
	excludeIDs []string,
	skipMarginLoss bool,
) ([]candidateBinding, error) {
	excluded := map[string]bool{}
	for _, id := range excludeIDs {
		excluded[id] = true
	}
	candidates := []candidateBinding{}
	err := store.scanCandidateBindings(ctx, canonical, modality, func(c candidateBinding) {
		if excluded[c.channelID] || catalogclient.IsRetiredModel(c.upstreamModelID) || !channelEndpointAllowed(c.baseURL, c.endpointOverride) {
			return
		}
		fx := relaydomain.ChannelFX{
			BillingCurrency: c.billingCurrency,
			QuotaPerUSD:     c.quotaPerUSD,
			CustomFXRate:    relaydomain.ParseCustomFXRate(c.customFXRate),
			CostFactor:      c.costFactor,
		}
		c.margin = relaydomain.EvaluateChannelMarginWithOut(c.channelID, c.channelName, fx, c.unitCostCurrency, c.unitCostOverrideMicros, c.unitCostOutOverrideMicros, price, setting)
		// C 端和独立模式仅调度已知成本且满足毛利保护的渠道。
		if !skipMarginLoss && (c.margin.IsLoss || c.margin.CostCNYMicros <= 0) {
			return
		}
		candidates = append(candidates, c)
	})
	if err != nil {
		return nil, err
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.priorityOverride != b.priorityOverride {
			return a.priorityOverride > b.priorityOverride
		}
		if setting.Strategy == "priority_first" {
			if a.priority != b.priority {
				return a.priority > b.priority
			}
			if a.margin.CostCNYMicros != b.margin.CostCNYMicros {
				return a.margin.CostCNYMicros < b.margin.CostCNYMicros
			}
		} else {
			if a.margin.CostCNYMicros != b.margin.CostCNYMicros {
				return a.margin.CostCNYMicros < b.margin.CostCNYMicros
			}
			if a.priority != b.priority {
				return a.priority > b.priority
			}
		}
		if a.successRate != b.successRate {
			return a.successRate > b.successRate
		}
		return a.avgLatencyMs < b.avgLatencyMs
	})
	return candidates, nil
}
