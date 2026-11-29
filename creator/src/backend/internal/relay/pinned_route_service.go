package relay

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func reservationConflict() error {
	return &RouteError{Status: http.StatusConflict, Code: "OPERATION_ALREADY_CLAIMED", Message: "该操作已领取，请查询原操作回执"}
}

func credentialFingerprint(base, key string) string {
	return auth.HashToken(gateway.NormalizeGatewayBaseURL(base) + "\x00" + key)
}

// ResolvePinnedRoute 在生图/视频异步轮询阶段通过 upstreamTaskId 或 submissionId 精准找回提交时的原始渠道与密钥（不扣费）。
func ResolvePinnedRoute(ctx context.Context, cfg config.Config, submissionID, upstreamTaskID string) (relaydomain.ResolvedRoute, bool) {
	route, err := CheckedPinnedRoute(ctx, cfg, submissionID, upstreamTaskID, "")
	return route, err == nil && route.Mode == "platform"
}

var errPinnedRouteUnavailable = errors.New("原任务的平台渠道暂时无法核对")

// CheckedPinnedRoute returns an empty route only when no owned reservation matches.
// A known but unverifiable receipt must not fall back to caller-supplied credentials.
func CheckedPinnedRoute(ctx context.Context, cfg config.Config, submissionID, upstreamTaskID, recordID string) (relaydomain.ResolvedRoute, error) {
	var empty relaydomain.ResolvedRoute
	owner := httpx.UserIDFrom(ctx)
	if (owner == "" && httpx.ScopedWorkspace(ctx) == "") || (submissionID == "" && upstreamTaskID == "") {
		return empty, nil
	}
	store, err := openRelayStore(cfg)
	if err != nil {
		return empty, err
	}
	defer store.close()
	row, found, err := store.lookupPinnedReservation(ctx, submissionID, upstreamTaskID, httpx.WorkspaceIn(ctx), owner)
	if err != nil {
		// Local receipt-only stores can predate platform billing altogether.
		if !cfg.Production() {
			var n int
			if e := store.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE name='Reservation'`).Scan(&n); e == nil && n == 0 {
				return empty, nil
			}
		}
		return empty, err
	}
	if !found {
		return empty, nil
	}
	if recordID != "" && (row.mediaRecordID != "" || row.requestFingerprint != "") && row.mediaRecordID != recordID {
		return empty, errPinnedRouteUnavailable
	}
	if route, ok := row.hydrate(ctx, store, cfg); ok {
		return route, nil
	}
	return empty, errPinnedRouteUnavailable
}

func (r pinnedReservation) hydrate(ctx context.Context, store relayStore, cfg config.Config) (relaydomain.ResolvedRoute, bool) {
	chName, chProto, baseURL, keysRef, updatedAt, err := store.pinnedChannel(ctx, r.chanID)
	if err != nil || !channelEndpointAllowed(baseURL, r.endpointOverride) {
		return relaydomain.ResolvedRoute{}, false
	}
	keys, err := loadChannelKeys(cfg, r.chanID, baseURL, keysRef)
	if err != nil || len(keys) == 0 {
		return relaydomain.ResolvedRoute{}, false
	}
	idx := -1
	if r.fingerprint != "" {
		for index, key := range keys {
			if credentialFingerprint(baseURL, key) == r.fingerprint {
				idx = index
				break
			}
		}
	} else {
		// For an old receipt, the recorded slot is evidence only while the
		// channel configuration demonstrably predates the original reservation.
		channelTime, chErr := time.Parse(time.RFC3339Nano, updatedAt)
		reservationTime, resErr := time.Parse(time.RFC3339Nano, r.createdAt)
		if chErr == nil && resErr == nil && channelTime.Before(reservationTime) {
			idx = r.keyIdx
		}
	}
	if idx < 0 || idx >= len(keys) {
		return relaydomain.ResolvedRoute{}, false
	}
	base := gateway.NormalizeGatewayBaseURL(baseURL)
	if base == "" {
		base = strings.TrimRight(baseURL, "/")
	}
	effProto := strings.ToLower(strings.TrimSpace(r.proto))
	if effProto == "" {
		effProto = strings.ToLower(strings.TrimSpace(chProto))
	}
	return relaydomain.ResolvedRoute{
		Mode:             "platform",
		UserID:           r.userID,
		KeyID:            r.keyID,
		ChannelID:        r.chanID,
		ChannelName:      chName,
		ChannelKeyIndex:  idx,
		ReservationID:    r.resID,
		MediaRecordID:    r.mediaRecordID,
		SubmissionID:     r.subID,
		CanonicalModel:   r.canonicalModel,
		UpstreamModel:    r.upstreamModel,
		Modality:         r.modality,
		Protocol:         effProto,
		EndpointOverride: r.endpointOverride,
		Endpoint:         r.endpoint,
		ClientIP:         r.clientIP,
		BaseURL:          base,
		APIKey:           keys[idx],
		ReservedMicros:   r.reserved,
		PinnedQuery:      r.pinnedQuery,
	}, true
}
