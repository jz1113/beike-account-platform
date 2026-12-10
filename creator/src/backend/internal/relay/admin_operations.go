package relay

import (
	"beike.local/cloud/src/backend/internal/auth"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"errors"
	"math"
)

func (s adminService) channels(ctx context.Context) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `SELECT "id" FROM "RelayChannel" ORDER BY "priority" DESC, "createdAt" DESC`)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "查询渠道列表失败"}}
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	channels := make([]RelayChannelRecord, 0, len(ids))
	for _, id := range ids {
		if rec, err := GetChannelByID(ctx, db, s.cfg, id); err == nil {
			channels = append(channels, rec)
		}
	}
	return adminResult{body: map[string]any{"success": true, "channels": channels}}
}

func (s adminService) createChannel(ctx context.Context, in UpsertChannelInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rec, err := SaveChannel(ctx, db, s.cfg, "", in)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{"success": true, "channel": rec}}
}

func (s adminService) updateChannel(ctx context.Context, id string, in UpsertChannelInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rec, err := SaveChannel(ctx, db, s.cfg, id, in)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{"success": true, "channel": rec}}
}

func (s adminService) deleteChannel(ctx context.Context, id string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	var keysRef, sysRef string
	_ = db.QueryRowContext(ctx, `SELECT "apiKeysEncrypted", "systemTokenEncrypted" FROM "RelayChannel" WHERE "id" = ?`, id).Scan(&keysRef, &sysRef)

	res, err := db.ExecContext(ctx, `DELETE FROM "RelayChannel" WHERE "id" = ?`, id)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "删除渠道失败"}}
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到该渠道"}}
	}
	if keysRef != "" {
		_ = auth.DeleteChannelCredential(s.cfg, keysRef)
	}
	if sysRef != "" {
		_ = auth.DeleteChannelCredential(s.cfg, sysRef)
	}
	_ = PruneUnreferencedChannelVault(ctx, db, s.cfg)
	return adminResult{body: map[string]any{"success": true}}
}

func (s adminService) discoverChannelModels(ctx context.Context, channelID string, in ChannelDiscoveryProbeInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	var result ChannelDiscoveryResult
	if channelID == "_probe" || in.DryRun {
		result, err = ProbeChannelModels(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID, in)
	} else {
		result, err = DiscoverChannelModels(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID)
	}
	if err != nil {
		code := apperrors.Upstream
		var appErr *apperrors.Error
		if errors.As(err, &appErr) && appErr.Code != "" {
			code = appErr.Code
		}
		return adminResult{code: code, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{
		"success":     true,
		"channelId":   result.ChannelID,
		"channelName": result.ChannelName,
		"protocol":    result.Protocol,
		"baseUrl":     result.BaseURL,
		"models":      result.Models,
	}}
}

type adminRechargeInput struct {
	AmountRaw  float64 `json:"amountRaw"`
	AmountYuan float64 `json:"amountYuan"`
}

const maxChannelRechargeAmount = 1e12

func validateChannelRecharge(body adminRechargeInput) (int64, error) {
	if math.IsNaN(body.AmountRaw) || math.IsInf(body.AmountRaw, 0) || math.IsNaN(body.AmountYuan) || math.IsInf(body.AmountYuan, 0) {
		return 0, errors.New("充值金额无效")
	}
	if body.AmountRaw < 0 || body.AmountYuan < 0 || (body.AmountRaw == 0 && body.AmountYuan == 0) {
		return 0, errors.New("充值金额必须大于 0")
	}
	if body.AmountRaw > maxChannelRechargeAmount || body.AmountYuan > maxChannelRechargeAmount {
		return 0, errors.New("充值金额超出允许上限")
	}
	cents := int64(math.Round(body.AmountYuan * 100))
	if body.AmountYuan > 0 && cents <= 0 {
		return 0, errors.New("充值金额过小，无法计入分值")
	}
	return cents, nil
}

func (s adminService) rechargeChannel(ctx context.Context, id string, body adminRechargeInput) adminResult {
	cents, valErr := validateChannelRecharge(body)
	if valErr != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": valErr.Error()}}
	}
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	res, err := db.ExecContext(ctx, `
		UPDATE "RelayChannel"
		SET "balanceRaw" = "balanceRaw" + ?, "balanceCnyCents" = "balanceCnyCents" + ?, "updatedAt" = ?
		WHERE "id" = ?
	`, body.AmountRaw, cents, nowTS(), id)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "更新渠道余额失败"}}
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到指定渠道"}}
	}
	rec, _ := GetChannelByID(ctx, db, s.cfg, id)
	return adminResult{body: map[string]any{"success": true, "channel": rec}}
}

func (s adminService) upsertBinding(ctx context.Context, channelID string, in UpsertBindingInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	binding, err := UpsertChannelBinding(ctx, db, s.cfg.Root, channelID, in)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{"success": true, "binding": binding}}
}

func (s adminService) verifyBinding(ctx context.Context, channelID string, bindingID string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	binding, probeErr := VerifyChannelBinding(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID, bindingID)
	if probeErr != nil {
		return adminResult{code: apperrors.Upstream, body: map[string]any{
			"success": false,
			"error":   probeErr.Error(),
			"binding": binding,
		}}
	}
	return adminResult{body: map[string]any{"success": true, "binding": binding}}
}

func (s adminService) verifyChannel(ctx context.Context, channelID string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	checked, passed, results, err := VerifyChannelBindingsBatch(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{
		"success": true,
		"checked": checked,
		"passed":  passed,
		"results": results,
	}}
}

func buildSyncBalanceResult(rec RelayChannelRecord, outcome ChannelBalanceProbeOutcome, err error) adminResult {
	if err != nil {
		return adminResult{code: apperrors.Upstream, body: map[string]any{
			"success":  false,
			"error":    err.Error(),
			"modeUsed": outcome.ModeUsed,
			"channel":  rec,
		}}
	}
	return adminResult{body: map[string]any{
		"success":         true,
		"modeUsed":        outcome.ModeUsed,
		"endpointUsed":    outcome.EndpointUsed,
		"unlimitedToken":  outcome.UnlimitedToken,
		"usedRaw":         outcome.UsedRaw,
		"usedCnyYuan":     outcome.UsedCNYYuan,
		"balanceRaw":      outcome.BalanceRaw,
		"balanceCnyCents": outcome.BalanceCNYCents,
		"message":         outcome.Message,
		"channel":         rec,
	}}
}

func (s adminService) syncChannelBalance(ctx context.Context, channelID string, in ChannelBalanceProbeInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	if channelID == "_probe" || in.DryRun {
		outcome, probeErr := ProbeChannelBalance(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID, in)
		rec := RelayChannelRecord{ID: "_probe", MaskedKeys: []string{}}
		if channelID != "" && channelID != "_probe" {
			if existing, gErr := GetChannelByID(ctx, db, s.cfg, channelID); gErr == nil {
				rec = existing
			}
		}
		return buildSyncBalanceResult(rec, outcome, probeErr)
	}

	rec, outcome, syncErr := syncChannelBalanceDetail(ctx, db, s.cfg, gateway.ModelHTTP(ctx), channelID, true)
	return buildSyncBalanceResult(rec, outcome, syncErr)
}

func (s adminService) syncAllChannelBalances(ctx context.Context) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	results, synced, failed, skipped, err := SyncAllEnabledChannelBalances(ctx, db, s.cfg, gateway.ModelHTTP(ctx))
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": err.Error()}}
	}
	rows, _ := db.QueryContext(ctx, `SELECT "id" FROM "RelayChannel" ORDER BY "priority" DESC, "createdAt" DESC`)
	channels := []RelayChannelRecord{}
	if rows != nil {
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if rec, gErr := GetChannelByID(ctx, db, s.cfg, id); gErr == nil {
				channels = append(channels, rec)
			}
		}
	}
	return adminResult{body: map[string]any{
		"success":  true,
		"synced":   synced,
		"failed":   failed,
		"skipped":  skipped,
		"channels": channels,
		"results":  results,
	}}
}

func (s adminService) keys(ctx context.Context) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		SELECT k."id", k."keyPrefix", k."boundUserId", COALESCE(u."email", ''), COALESCE(u."nickname", ''), k."assignedEmail",
		       k."microsTotal", k."microsUsed", k."microsReserved", k."paidCents", k."grantMicros", k."purchasedMicros",
		       k."note", k."status", k."expiresAt", k."lastUsedAt", k."createdAt", k."updatedAt"
		FROM "PlatformKey" k
		LEFT JOIN "User" u ON u."id" = k."boundUserId"
		ORDER BY k."createdAt" DESC
	`)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "查询 Key 列表失败"}}
	}
	defer rows.Close()
	items := []PlatformKeyRecord{}
	for rows.Next() {
		var rec PlatformKeyRecord
		if rows.Scan(
			&rec.ID, &rec.KeyPrefix, &rec.BoundUserID, &rec.BoundUserEmail, &rec.BoundUserName, &rec.AssignedEmail,
			&rec.MicrosTotal, &rec.MicrosUsed, &rec.MicrosReserved, &rec.PaidCents, &rec.GrantMicros, &rec.PurchasedMicros,
			&rec.Note, &rec.Status, &rec.ExpiresAt, &rec.LastUsedAt, &rec.CreatedAt, &rec.UpdatedAt,
		) == nil {
			hydrateKeyDerived(&rec)
			items = append(items, rec)
		}
	}
	return adminResult{body: map[string]any{"success": true, "keys": items}}
}

func (s adminService) createKey(ctx context.Context, in CreatePlatformKeyInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rec, rawKey, warning, err := CreatePlatformKey(ctx, db, in)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{
		"success": true,
		"key":     rec,
		"rawKey":  rawKey,
		"warning": warning,
	}}
}

type adminTopupInput struct {
	Points    float64 `json:"points"`
	PaidCents int64   `json:"paidCents"`
	Note      string  `json:"note"`
}

func (s adminService) topupKey(ctx context.Context, keyID string, body adminTopupInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	rec, warning, err := TopupPlatformKey(ctx, db, keyID, body.Points, body.PaidCents, body.Note)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{"success": true, "key": rec, "warning": warning}}
}

func (s adminService) setKeyStatus(ctx context.Context, keyID string, nextStatus string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	res, err := db.ExecContext(ctx, `UPDATE "PlatformKey" SET "status" = ?, "updatedAt" = ?
		WHERE "id" = ? AND ("status" != 'revoked' OR ? = 'revoked')`, nextStatus, nowTS(), keyID, nextStatus)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "更新 Key 状态失败"}}
	}
	rec, err := GetPlatformKeyByID(ctx, db, keyID)
	if err == sql.ErrNoRows {
		return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到指定 Key"}}
	}
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取 Key 状态失败"}}
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "已作废的 Key 无法恢复使用"}}
	}
	return adminResult{body: map[string]any{"success": true, "key": rec}}
}

type adminReplaceInput struct {
	Note string `json:"note"`
}

func (s adminService) replaceKey(ctx context.Context, keyID string, body adminReplaceInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	newRec, newRaw, migratedMicros, err := ReplaceAndMigrateKey(ctx, db, keyID, body.Note)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{
		"success":        true,
		"newKey":         newRec,
		"newRawKey":      newRaw,
		"migratedPoints": float64(migratedMicros) / float64(relaydomain.MicrosPerPoint),
	}}
}

func (s adminService) deleteKey(ctx context.Context, keyID string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	if err := DeleteRevokedPlatformKey(ctx, db, keyID); err != nil {
		switch {
		case errors.Is(err, ErrPlatformKeyNotFound):
			return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": err.Error()}}
		case errors.Is(err, ErrPlatformKeyNotRevoked), errors.Is(err, ErrPlatformKeyHasPendingReservation):
			return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
		default:
			return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "删除算力卡密失败"}}
		}
	}
	return adminResult{body: map[string]any{"success": true}}
}

type adminService struct{ cfg config.Config }

type adminResult struct {
	code apperrors.Code
	body map[string]any
}

func (s adminService) open() (*sql.DB, error) {
	return database.OpenRequired(s.cfg.SQLiteFile())
}
