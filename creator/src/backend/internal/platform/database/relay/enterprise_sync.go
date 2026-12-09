package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// EnterpriseAccountSnapshot 描述云图库中同步后的企业账号及积分账本状态
type EnterpriseAccountSnapshot struct {
	UserID         string
	KeyID          string
	Status         string
	MicrosTotal    int64
	MicrosUsed     int64
	MicrosReserved int64
}

// SyncEnterpriseAccount 幂等同步企业员工/白名单供应商的云图账号与专属积分账本（不重置已用和在途额度）
func SyncEnterpriseAccount(
	ctx context.Context,
	db *sql.DB,
	userID, email, nickname, workspaceID, keyID, keyHash, keyPrefix string,
	active bool,
	totalMicros int64,
) (EnterpriseAccountSnapshot, error) {
	if db == nil {
		return EnterpriseAccountSnapshot{}, errors.New("数据库未初始化")
	}
	if totalMicros < 0 {
		totalMicros = 0
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return EnterpriseAccountSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingKeyStatus string
	keyExists := true
	if err := tx.QueryRowContext(ctx, `SELECT "status" FROM "PlatformKey" WHERE "id" = ?`, keyID).Scan(&existingKeyStatus); errors.Is(err, sql.ErrNoRows) {
		keyExists = false
	} else if err != nil {
		return EnterpriseAccountSnapshot{}, err
	}

	userStatus := "disabled"
	keyStatus := "disabled"
	userActiveKeyID := keyID
	if active {
		userStatus = "active"
		keyStatus = "active"
	} else if !keyExists || existingKeyStatus == "revoked" {
		userActiveKeyID = ""
		if existingKeyStatus == "revoked" {
			keyStatus = "revoked"
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "User" ("id", "email", "passwordHash", "nickname", "status", "workspaceId", "activeKeyId", "lastActiveAt", "createdAt", "updatedAt")
		VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"email" = excluded."email",
			"nickname" = excluded."nickname",
			"status" = excluded."status",
			"workspaceId" = excluded."workspaceId",
			"activeKeyId" = excluded."activeKeyId",
			"lastActiveAt" = excluded."lastActiveAt",
			"updatedAt" = excluded."updatedAt"
	`, userID, email, nickname, userStatus, workspaceID, userActiveKeyID, ts, ts, ts); err != nil {
		return EnterpriseAccountSnapshot{}, err
	}

	// 未开通云图权限且尚无卡密记录（或已吊销卡密被管理员删除）时，不自动补建 PlatformKey 防止吊销卡密反复再生
	if !active && !keyExists {
		if err := tx.Commit(); err != nil {
			return EnterpriseAccountSnapshot{}, err
		}
		return EnterpriseAccountSnapshot{
			UserID:      userID,
			KeyID:       "",
			Status:      "disabled",
			MicrosTotal: totalMicros,
		}, nil
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "PlatformKey" (
			"id", "keyHash", "keyPrefix", "boundUserId", "assignedEmail",
			"microsTotal", "grantMicros", "microsUsed", "microsReserved", "paidCents",
			"note", "status", "expiresAt", "lastUsedAt", "createdAt", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, 0, '企业内部配额账本', ?, '', '', ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"boundUserId" = excluded."boundUserId",
			"assignedEmail" = excluded."assignedEmail",
			"grantMicros" = excluded."grantMicros",
			"microsTotal" = excluded."grantMicros" + "PlatformKey"."purchasedMicros",
			"status" = excluded."status",
			"updatedAt" = excluded."updatedAt"
	`, keyID, keyHash, keyPrefix, userID, email, totalMicros, totalMicros, keyStatus, ts, ts); err != nil {
		return EnterpriseAccountSnapshot{}, err
	}

	var snap EnterpriseAccountSnapshot
	snap.UserID = userID
	snap.KeyID = keyID
	if err := tx.QueryRowContext(ctx, `
		SELECT "status", "microsTotal", "microsUsed", "microsReserved"
		FROM "PlatformKey" WHERE "id" = ?
	`, keyID).Scan(&snap.Status, &snap.MicrosTotal, &snap.MicrosUsed, &snap.MicrosReserved); err != nil {
		return EnterpriseAccountSnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return EnterpriseAccountSnapshot{}, err
	}
	return snap, nil
}

// ReadEnterpriseKeySummary 读取指定企业用户账本的实时使用情况
func ReadEnterpriseKeySummary(ctx context.Context, db *sql.DB, keyID string) (usedMicros, reservedMicros int64, ok bool) {
	if db == nil || keyID == "" {
		return 0, 0, false
	}
	err := db.QueryRowContext(ctx, `
		SELECT "microsUsed", "microsReserved" FROM "PlatformKey" WHERE "id" = ?
	`, keyID).Scan(&usedMicros, &reservedMicros)
	if err != nil {
		return 0, 0, false
	}
	return usedMicros, reservedMicros, true
}

// ConsumeEnterpriseQuota 对来自 AIGC 管理平台开放接口或内部 Agent 的调用进行原子额度校验与扣减
func ConsumeEnterpriseQuota(ctx context.Context, db *sql.DB, userID, keyID string, amountMicros int64, opID, modelID, note string) error {
	if db == nil {
		return errors.New("账本数据库未就绪")
	}
	opID = strings.TrimSpace(opID)
	if opID == "" {
		return errors.New("扣减操作标识不能为空")
	}
	if amountMicros <= 0 {
		amountMicros = 100_000
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	inserted, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'consume', ?, 0, ?, ?, ?)
		ON CONFLICT("id") DO NOTHING
	`, "kdg_ent_"+opID, keyID, userID, -amountMicros, opID, modelID+":"+note, ts)
	if err != nil {
		return err
	}
	n, err := inserted.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return tx.Commit()
	}

	updated, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsUsed" = "microsUsed" + ?, "lastUsedAt" = ?, "updatedAt" = ?
		WHERE "id" = ? AND "status" = 'active'
		  AND ("microsTotal" - "microsUsed" - "microsReserved") >= ?
	`, amountMicros, ts, ts, keyID, amountMicros)
	if err != nil {
		return err
	}
	n, err = updated.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		var status string
		var available int64
		err := tx.QueryRowContext(ctx, `
			SELECT "status", "microsTotal" - "microsUsed" - "microsReserved"
			FROM "PlatformKey" WHERE "id" = ?
		`, keyID).Scan(&status, &available)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("账号算力账本尚未初始化")
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return errors.New("当前账号 AI 算力已停用或未开通白名单")
		}
		return fmt.Errorf("当前 AI 可用额度不足（剩余 %.2f 积分），请联系业务主管或平台超管补充额度", float64(max(0, available))/1_000_000.0)
	}
	cleanModel := strings.TrimSpace(modelID)
	if cleanModel == "" {
		cleanModel = "enterprise-api"
	}
	_, _ = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "endpoint", "clientIp",
			"promptTokens", "completionTokens", "units", "usageJson",
			"rawUpstreamCost", "rawCurrency", "costSource",
			"pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "errorMessage", "latencyMs", "createdAt"
		) VALUES (?, ?, ?, ?, 'multimodal', '', ?, '', 0, 0, 1, '{}', 0, 'CNY', 'calculated_by_usage', ?, 0, 0, 'success', '', 0, ?)
	`, "log_ent_"+opID, userID, keyID, cleanModel, cleanModel, amountMicros, ts)
	return tx.Commit()
}

// SharedChannelRow 描述从企业网关同步进云图 RelayChannel 的渠道记录
type SharedChannelRow struct {
	ID              string
	Name            string
	Protocol        string
	BillingCurrency string
	BaseURL         string
	KeysRef         string
	Priority        int
	Enabled         bool
	Bindings        []SharedBindingRow
}

// SharedBindingRow 描述从企业网关同步进云图 ChannelModelBinding 的模型绑定
type SharedBindingRow struct {
	ID                        string
	CanonicalModelID          string
	UpstreamModelID           string
	Modality                  string
	PriorityOverride          int
	UnitCostCurrency          string
	UnitCostOverrideMicros    int64
	UnitCostOutOverrideMicros int64
}

// EnterpriseChannelCredential 返回共享渠道的现有来源和凭据引用。
func EnterpriseChannelCredential(ctx context.Context, db *sql.DB, id string) (string, string, error) {
	var base, ref string
	err := db.QueryRowContext(ctx, `SELECT "baseUrl", "apiKeysEncrypted" FROM "RelayChannel" WHERE id=?`, id).Scan(&base, &ref)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	return base, ref, err
}

// UpsertEnterpriseChannels 将 AIGC 管理平台启用的模型渠道与模型绑定幂等写入云图库
func UpsertEnterpriseChannels(ctx context.Context, db *sql.DB, channels []SharedChannelRow) error {
	if db == nil {
		return errors.New("数据库未初始化")
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	channelIDs := make([]string, 0, len(channels))
	for _, ch := range channels {
		channelIDs = append(channelIDs, ch.ID)
	}
	idsJSON, err := json.Marshal(channelIDs)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM "ChannelModelBinding"
		WHERE "channelId" GLOB 'ent_site_*' AND "channelId" NOT IN (SELECT value FROM json_each(?))
	`, string(idsJSON)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM "RelayChannel"
		WHERE "id" GLOB 'ent_site_*' AND "id" NOT IN (SELECT value FROM json_each(?))
	`, string(idsJSON)); err != nil {
		return err
	}

	for _, ch := range channels {
		status := "disabled"
		if ch.Enabled {
			status = "enabled"
		}
		billingCurrency := strings.ToUpper(strings.TrimSpace(ch.BillingCurrency))
		if billingCurrency != "USD" && billingCurrency != "QUOTA" {
			billingCurrency = "CNY"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "RelayChannel" (
				"id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate", "baseUrl",
				"apiKeysEncrypted", "costFactor", "priority", "weight", "status", "createdAt", "updatedAt"
			) VALUES (?, ?, ?, ?, 500000, '', ?, ?, 1.0, ?, 1, ?, ?, ?)
			ON CONFLICT("id") DO UPDATE SET
				"name" = excluded."name",
				"protocol" = excluded."protocol",
				"billingCurrency" = excluded."billingCurrency",
				"baseUrl" = excluded."baseUrl",
				"apiKeysEncrypted" = excluded."apiKeysEncrypted",
				"priority" = excluded."priority",
				"status" = excluded."status",
				"updatedAt" = excluded."updatedAt"
		`, ch.ID, ch.Name, ch.Protocol, billingCurrency, ch.BaseURL, ch.KeysRef, ch.Priority, status, ts, ts); err != nil {
			return err
		}
		if err := upsertEnterpriseBindings(ctx, tx, ch, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func upsertEnterpriseBindings(ctx context.Context, tx *sql.Tx, ch SharedChannelRow, ts string) error {
	bindingsJSON, err := json.Marshal(ch.Bindings)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM "ChannelModelBinding" WHERE "channelId" = ?
		AND NOT EXISTS (
			SELECT 1 FROM json_each(?) AS binding
			WHERE "ChannelModelBinding"."canonicalModelId" = json_extract(binding.value, '$.CanonicalModelID')
			  AND "ChannelModelBinding"."modality" = json_extract(binding.value, '$.Modality')
		)
	`, ch.ID, string(bindingsJSON)); err != nil {
		return err
	}
	for _, b := range ch.Bindings {
		costCur := strings.TrimSpace(b.UnitCostCurrency)
		if _, err := tx.ExecContext(ctx, `
				INSERT INTO "ChannelModelBinding" (
					"id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
					"unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros",
					"priorityOverride", "verifiedStatus", "enabled", "createdAt", "updatedAt"
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'bypassed', 1, ?, ?)
				ON CONFLICT("channelId", "canonicalModelId", "modality") DO UPDATE SET
					"upstreamModelId" = excluded."upstreamModelId",
					"unitCostCurrency" = CASE WHEN excluded."unitCostCurrency" != '' THEN excluded."unitCostCurrency" ELSE "ChannelModelBinding"."unitCostCurrency" END,
					"unitCostOverrideMicros" = CASE WHEN excluded."unitCostOverrideMicros" > 0 THEN excluded."unitCostOverrideMicros" ELSE "ChannelModelBinding"."unitCostOverrideMicros" END,
					"unitCostOutOverrideMicros" = CASE WHEN excluded."unitCostOutOverrideMicros" > 0 THEN excluded."unitCostOutOverrideMicros" ELSE "ChannelModelBinding"."unitCostOutOverrideMicros" END,
					"priorityOverride" = excluded."priorityOverride",
					"verifiedStatus" = 'bypassed',
					"enabled" = 1,
					"updatedAt" = excluded."updatedAt"
			`, b.ID, ch.ID, b.CanonicalModelID, b.UpstreamModelID, b.Modality, costCur, b.UnitCostOverrideMicros, b.UnitCostOutOverrideMicros, b.PriorityOverride, ts, ts); err != nil {
			return err
		}
	}
	return nil
}
