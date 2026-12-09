package relay

import (
	"context"
	"sort"
	"strings"
	"time"

	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

type adminLogsFilter struct {
	Limit     int
	Offset    int
	Model     string
	ChannelID string
	Status    string
	Source    string
	UserID    string
	TokenName string
	StartAt   string
	EndAt     string
}

func normalizeFilterBoundTS(raw string, isEnd bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, trimmed, time.Local); err == nil {
			if layout == "2006-01-02T15:04" && isEnd {
				t = t.Add(59*time.Second + 999*time.Millisecond)
			}
			return t.UTC().Format("2006-01-02T15:04:05.000Z")
		}
	}
	if d, err := time.ParseInLocation("2006-01-02", trimmed, time.Local); err == nil {
		if isEnd {
			d = d.Add(24*time.Hour - time.Millisecond)
		}
		return d.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return ""
}

func appendLogSourceFilterSQL(col, source string, where *[]string) {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "creator":
		*where = append(*where, `(lower(COALESCE(`+col+`, '')) LIKE '/api/generate/%' OR lower(COALESCE(`+col+`, '')) LIKE '/api/assistant/%')`)
	case "jd_graphic":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/jd_graphic%'`)
	case "jd_video":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/jd_video%'`)
	case "meituan_novel":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/meituan_novel%'`)
	case "quark":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/quark%'`)
	case "open_api":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/api/open/%'`)
	case "agent":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/api/agent/%'`)
	case "tech_ai":
		*where = append(*where, `lower(COALESCE(`+col+`, '')) LIKE '/api/tech/ai/%'`)
	}
}

func (s adminService) logs(ctx context.Context, filter adminLogsFilter) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	if filter.Limit <= 0 || filter.Limit > 500 {
		filter.Limit = 80
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	startISO := normalizeFilterBoundTS(filter.StartAt, false)
	endISO := normalizeFilterBoundTS(filter.EndAt, true)

	type logRow struct {
		ID               string  `json:"id"`
		RecordType       string  `json:"recordType"`
		ReservationID    string  `json:"reservationId,omitempty"`
		SettlementIntent string  `json:"settlementIntent,omitempty"`
		CanReconcile     bool    `json:"canReconcile,omitempty"`
		LegacyUnverified bool    `json:"legacyUnverified,omitempty"`
		UpstreamTaskID   string  `json:"upstreamTaskId,omitempty"`
		UserID           string  `json:"userId"`
		UserEmail        string  `json:"userEmail"`
		UserNickname     string  `json:"userNickname,omitempty"`
		KeyID            string  `json:"keyId"`
		KeyPrefix        string  `json:"keyPrefix"`
		KeyNote          string  `json:"keyNote,omitempty"`
		Model            string  `json:"model"`
		Modality         string  `json:"modality"`
		ChannelID        string  `json:"channelId"`
		ChannelName      string  `json:"channelName"`
		Endpoint         string  `json:"endpoint"`
		ClientIP         string  `json:"clientIp"`
		PromptTokens     int64   `json:"promptTokens"`
		CompletionTokens int64   `json:"completionTokens"`
		TotalTokens      int64   `json:"totalTokens"`
		Units            float64 `json:"units"`
		UsageJSON        string  `json:"usageJson"`
		RawUpstreamCost  float64 `json:"rawUpstreamCost"`
		RawCurrency      string  `json:"rawCurrency"`
		CostSource       string  `json:"costSource"`
		ReservedPoints   float64 `json:"reservedPoints,omitempty"`
		Points           float64 `json:"points"`
		RevenueYuan      float64 `json:"revenueYuan"`
		CostYuan         float64 `json:"costYuan"`
		ProfitYuan       float64 `json:"profitYuan"`
		Status           string  `json:"status"`
		ErrorMessage     string  `json:"errorMessage"`
		LatencyMs        int     `json:"latencyMs"`
		CreatedAt        string  `json:"createdAt"`
		UpdatedAt        string  `json:"updatedAt,omitempty"`
	}
	items := []logRow{}
	totalCount := 0
	var successCount, refundedCount, runningCount, selfHostedFreeCount, resTotal int
	var settledPointsMicros, settledCostMicros, reservedPointsMicros int64
	fetchWindow := filter.Limit + filter.Offset

	where := []string{"1=1"}
	args := []any{}
	if filter.Model != "" {
		where = append(where, `lower(l."model") LIKE lower('%' || ? || '%')`)
		args = append(args, filter.Model)
	}
	if filter.ChannelID != "" {
		where = append(where, `l."channelId" = ?`)
		args = append(args, filter.ChannelID)
	}
	if filter.Status == "reserved" {
		where = append(where, `l."status" = 'running'`)
	} else if filter.Status != "" {
		where = append(where, `l."status" = ?`)
		args = append(args, filter.Status)
	}
	if filter.Source != "" {
		appendLogSourceFilterSQL(`l."endpoint"`, filter.Source, &where)
	}
	if filter.UserID != "" {
		where = append(where, `(l."userId" = ? OR lower(COALESCE(u."email", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(u."nickname", '')) LIKE lower('%' || ? || '%'))`)
		args = append(args, filter.UserID, filter.UserID, filter.UserID)
	}
	if filter.TokenName != "" {
		where = append(where, `(lower(COALESCE(k."keyPrefix", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(k."note", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(k."assignedEmail", '')) LIKE lower('%' || ? || '%'))`)
		args = append(args, filter.TokenName, filter.TokenName, filter.TokenName)
	}
	if startISO != "" {
		where = append(where, `l."createdAt" >= ?`)
		args = append(args, startISO)
	}
	if endISO != "" {
		where = append(where, `l."createdAt" <= ?`)
		args = append(args, endISO)
	}

	whereSQL := strings.Join(where, " AND ")
	var logTotal int
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(1),
		       COALESCE(SUM(CASE WHEN l."status" = 'success' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN l."status" = 'refunded' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN l."status" = 'running' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN l."status" = 'success' AND l."costSource" = 'self_hosted_free' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN l."status" = 'success' THEN l."pointsMicros" ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN l."status" = 'success' THEN l."costCnyMicros" ELSE 0 END), 0)
		FROM "RelayLog" l
		LEFT JOIN "User" u ON u."id" = l."userId"
		LEFT JOIN "PlatformKey" k ON k."id" = l."keyId"
		WHERE `+whereSQL, args...).Scan(
		&logTotal, &successCount, &refundedCount, &runningCount,
		&selfHostedFreeCount, &settledPointsMicros, &settledCostMicros,
	)
	totalCount += logTotal

	queryArgs := append(append([]any{}, args...), fetchWindow)
	query := `
		SELECT l."id", l."userId", COALESCE(NULLIF(u."email", ''), l."userId"), COALESCE(u."nickname", ''), l."keyId", COALESCE(k."keyPrefix", ''), COALESCE(k."note", ''),
		       l."model", l."modality", l."channelId", COALESCE(c."name", ''),
		       COALESCE(l."endpoint", ''), COALESCE(l."clientIp", ''), l."promptTokens", l."completionTokens", l."units",
		       l."rawUpstreamCost", l."rawCurrency", l."costSource",
		       l."pointsMicros", l."revenueCnyMicros", l."costCnyMicros", l."status", l."errorMessage", l."latencyMs", l."createdAt"
		FROM "RelayLog" l
		LEFT JOIN "User" u ON u."id" = l."userId"
		LEFT JOIN "PlatformKey" k ON k."id" = l."keyId"
		LEFT JOIN "RelayChannel" c ON c."id" = l."channelId"
		WHERE ` + whereSQL + `
		ORDER BY l."createdAt" DESC LIMIT ?
	`
	rows, err := db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "查询调用日志失败"}}
	}
	defer rows.Close()

	for rows.Next() {
		var it logRow
		var ptsMicros, revMicros, costMicros int64
		if rows.Scan(
			&it.ID, &it.UserID, &it.UserEmail, &it.UserNickname, &it.KeyID, &it.KeyPrefix, &it.KeyNote,
			&it.Model, &it.Modality, &it.ChannelID, &it.ChannelName,
			&it.Endpoint, &it.ClientIP, &it.PromptTokens, &it.CompletionTokens, &it.Units,
			&it.RawUpstreamCost, &it.RawCurrency, &it.CostSource,
			&ptsMicros, &revMicros, &costMicros, &it.Status, &it.ErrorMessage, &it.LatencyMs, &it.CreatedAt,
		) == nil {
			it.RecordType = "log"
			it.TotalTokens = it.PromptTokens + it.CompletionTokens
			it.UsageJSON = buildSanitizedUsageJSON(it.PromptTokens, it.CompletionTokens, it.Units)
			it.Points = float64(ptsMicros) / float64(relaydomain.MicrosPerPoint)
			it.RevenueYuan = float64(revMicros) / float64(relaydomain.MicrosPerYuan)
			it.CostYuan = float64(costMicros) / float64(relaydomain.MicrosPerYuan)
			it.ProfitYuan = float64(revMicros-costMicros) / float64(relaydomain.MicrosPerYuan)
			items = append(items, it)
		}
	}

	// 同步合并展示尚处于预扣冻结状态（status = 'reserved'）的在途或超时任务，仅保留脱敏数值与路由信息。
	if filter.Status == "" || filter.Status == "reserved" {
		rWhere := []string{`r."status" = 'reserved'`}
		rArgs := []any{}
		if filter.Model != "" {
			rWhere = append(rWhere, `lower(r."canonicalModelId") LIKE lower('%' || ? || '%')`)
			rArgs = append(rArgs, filter.Model)
		}
		if filter.ChannelID != "" {
			rWhere = append(rWhere, `r."channelId" = ?`)
			rArgs = append(rArgs, filter.ChannelID)
		}
		if filter.Source != "" {
			appendLogSourceFilterSQL(`r."endpoint"`, filter.Source, &rWhere)
		}
		if filter.UserID != "" {
			rWhere = append(rWhere, `(r."userId" = ? OR lower(COALESCE(u."email", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(u."nickname", '')) LIKE lower('%' || ? || '%'))`)
			rArgs = append(rArgs, filter.UserID, filter.UserID, filter.UserID)
		}
		if filter.TokenName != "" {
			rWhere = append(rWhere, `(lower(COALESCE(k."keyPrefix", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(k."note", '')) LIKE lower('%' || ? || '%') OR lower(COALESCE(k."assignedEmail", '')) LIKE lower('%' || ? || '%'))`)
			rArgs = append(rArgs, filter.TokenName, filter.TokenName, filter.TokenName)
		}
		if startISO != "" {
			rWhere = append(rWhere, `r."createdAt" >= ?`)
			rArgs = append(rArgs, startISO)
		}
		if endISO != "" {
			rWhere = append(rWhere, `r."createdAt" <= ?`)
			rArgs = append(rArgs, endISO)
		}

		rWhereSQL := strings.Join(rWhere, " AND ")
		_ = db.QueryRowContext(ctx, `
			SELECT COUNT(1), COALESCE(SUM(r."reservedMicros"), 0)
			FROM "Reservation" r
			LEFT JOIN "User" u ON u."id" = r."userId"
			LEFT JOIN "PlatformKey" k ON k."id" = r."keyId"
			WHERE `+rWhereSQL, rArgs...).Scan(&resTotal, &reservedPointsMicros)
		totalCount += resTotal

		rQueryArgs := append(append([]any{}, rArgs...), fetchWindow)
		rQuery := `
			SELECT r."id", r."userId", COALESCE(u."email", ''), COALESCE(u."nickname", ''), r."keyId", COALESCE(k."keyPrefix", ''), COALESCE(k."note", ''),
			       r."channelId", COALESCE(c."name", ''), COALESCE(NULLIF(r."canonicalModelId", ''), '异步/在途预扣'),
			       COALESCE(NULLIF(r."modality", ''), 'reserved'), COALESCE(r."endpoint", ''), COALESCE(r."clientIp", ''),
			       r."upstreamTaskId", r."reservedMicros", r."createdAt", r."updatedAt", COALESCE(i."outcome", ''), COALESCE(i."outcome"='awaiting' AND i."reviewAfter"<=unixepoch(), 0),
			       COALESCE(json_extract(i."details", '$.LegacyUnverified'), 0)
			FROM "Reservation" r
			LEFT JOIN "User" u ON u."id" = r."userId"
			LEFT JOIN "PlatformKey" k ON k."id" = r."keyId"
			LEFT JOIN "RelayChannel" c ON c."id" = r."channelId"
			LEFT JOIN "RelaySettlementIntent" i ON i."reservationId" = r."id"
			WHERE ` + rWhereSQL + `
			ORDER BY r."createdAt" DESC LIMIT ?
		`
		rRows, err := db.QueryContext(ctx, rQuery, rQueryArgs...)
		if err == nil {
			defer rRows.Close()
			for rRows.Next() {
				var resID, uid, uEmail, uNickname, kid, kPrefix, kNote, cid, cName, resModel, resModality, ep, ip, taskID, createdAt, updatedAt, intent string
				var resMicros int64
				var canReconcile, legacyUnverified bool
				if rRows.Scan(&resID, &uid, &uEmail, &uNickname, &kid, &kPrefix, &kNote, &cid, &cName, &resModel, &resModality, &ep, &ip, &taskID, &resMicros, &createdAt, &updatedAt, &intent, &canReconcile, &legacyUnverified) == nil {
					resPts := float64(resMicros) / float64(relaydomain.MicrosPerPoint)
					items = append(items, logRow{
						ID:               "rsv_" + resID,
						RecordType:       "reservation",
						ReservationID:    resID,
						SettlementIntent: intent,
						CanReconcile:     canReconcile,
						LegacyUnverified: legacyUnverified,
						UpstreamTaskID:   taskID,
						UserID:           uid,
						UserEmail:        uEmail,
						UserNickname:     uNickname,
						KeyID:            kid,
						KeyPrefix:        kPrefix,
						KeyNote:          kNote,
						Model:            resModel,
						Modality:         resModality,
						ChannelID:        cid,
						ChannelName:      cName,
						Endpoint:         ep,
						ClientIP:         ip,
						UsageJSON:        "{}",
						CostSource:       "reserved_freeze",
						ReservedPoints:   resPts,
						Points:           resPts,
						Status:           "reserved",
						ErrorMessage:     "预扣冻结中，等待上游结果或人工核退",
						CreatedAt:        createdAt,
						UpdatedAt:        updatedAt,
					})
				}
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt > items[j].CreatedAt
	})
	if filter.Offset >= len(items) {
		items = []logRow{}
	} else {
		end := filter.Offset + filter.Limit
		if end > len(items) {
			end = len(items)
		}
		items = items[filter.Offset:end]
	}
	summary := map[string]any{
		"totalCount":          totalCount,
		"successCount":        successCount,
		"refundedCount":       refundedCount,
		"reservedCount":       runningCount + resTotal,
		"selfHostedFreeCount": selfHostedFreeCount,
		"settledPoints":       float64(settledPointsMicros) / float64(relaydomain.MicrosPerPoint),
		"reservedPoints":      float64(reservedPointsMicros) / float64(relaydomain.MicrosPerPoint),
		"costYuan":            float64(settledCostMicros) / float64(relaydomain.MicrosPerYuan),
	}
	return adminResult{body: map[string]any{"success": true, "total": totalCount, "summary": summary, "logs": items}}
}
