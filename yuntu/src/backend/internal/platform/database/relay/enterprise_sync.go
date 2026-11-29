package relay

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	userStatus := "disabled"
	keyStatus := "disabled"
	if active {
		userStatus = "active"
		keyStatus = "active"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return EnterpriseAccountSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()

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
	`, userID, email, nickname, userStatus, workspaceID, keyID, ts, ts, ts); err != nil {
		return EnterpriseAccountSnapshot{}, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "PlatformKey" (
			"id", "keyHash", "keyPrefix", "boundUserId", "assignedEmail",
			"microsTotal", "microsUsed", "microsReserved", "paidCents",
			"note", "status", "expiresAt", "lastUsedAt", "createdAt", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, '企业内部配额账本', ?, '', '', ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"boundUserId" = excluded."boundUserId",
			"assignedEmail" = excluded."assignedEmail",
			"microsTotal" = excluded."microsTotal",
			"status" = excluded."status",
			"updatedAt" = excluded."updatedAt"
	`, keyID, keyHash, keyPrefix, userID, email, totalMicros, keyStatus, ts, ts); err != nil {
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
	if amountMicros <= 0 {
		amountMicros = 100_000
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var total, used, reserved int64
	if err := tx.QueryRowContext(ctx, `
		SELECT "status", "microsTotal", "microsUsed", "microsReserved"
		FROM "PlatformKey" WHERE "id" = ?
	`, keyID).Scan(&status, &total, &used, &reserved); err != nil {
		return errors.New("账号算力账本尚未初始化")
	}
	if status != "active" {
		return errors.New("当前账号 AI 算力已停用或未开通白名单")
	}
	avail := total - used - reserved
	if avail < amountMicros {
		return fmt.Errorf("当前 AI 可用额度不足（剩余 %.2f 积分），请联系业务主管或平台超管补充额度", float64(maxInt64(0, avail))/1_000_000.0)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsUsed" = "microsUsed" + ?, "lastUsedAt" = ?, "updatedAt" = ?
		WHERE "id" = ?
	`, amountMicros, ts, ts, keyID); err != nil {
		return err
	}
	ledgerID := "kdg_ent_" + opID
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'consume', ?, 0, ?, ?, ?)
		ON CONFLICT("id") DO NOTHING
	`, ledgerID, keyID, userID, -amountMicros, opID, modelID+":"+note, ts); err != nil {
		return err
	}
	return tx.Commit()
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// SharedChannelRow 描述从企业网关同步进云图 RelayChannel 的渠道记录
type SharedChannelRow struct {
	ID       string
	Name     string
	Protocol string
	BaseURL  string
	KeysRef  string
	Priority int
	Enabled  bool
	Bindings []SharedBindingRow
}

// SharedBindingRow 描述从企业网关同步进云图 ChannelModelBinding 的模型绑定
type SharedBindingRow struct {
	ID               string
	CanonicalModelID string
	UpstreamModelID  string
	Modality         string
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

	if _, err := tx.ExecContext(ctx, `UPDATE "RelayChannel" SET "status" = 'disabled', "updatedAt" = ? WHERE "id" LIKE 'ent_site_%'`, ts); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "ChannelModelBinding" WHERE "channelId" LIKE 'ent_site_%'`); err != nil {
		return err
	}

	for _, ch := range channels {
		status := "disabled"
		if ch.Enabled {
			status = "enabled"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "RelayChannel" (
				"id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate", "baseUrl",
				"apiKeysEncrypted", "costFactor", "priority", "weight", "status", "createdAt", "updatedAt"
			) VALUES (?, ?, ?, 'USD', 500000, '', ?, ?, 1.0, ?, 1, ?, ?, ?)
			ON CONFLICT("id") DO UPDATE SET
				"name" = excluded."name",
				"protocol" = excluded."protocol",
				"baseUrl" = excluded."baseUrl",
				"apiKeysEncrypted" = excluded."apiKeysEncrypted",
				"priority" = excluded."priority",
				"status" = excluded."status",
				"updatedAt" = excluded."updatedAt"
		`, ch.ID, ch.Name, ch.Protocol, ch.BaseURL, ch.KeysRef, ch.Priority, status, ts, ts); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM "ChannelModelBinding" WHERE "channelId" = ?`, ch.ID); err != nil {
			return err
		}
		for _, b := range ch.Bindings {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO "ChannelModelBinding" (
					"id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
					"verifiedStatus", "enabled", "createdAt", "updatedAt"
				) VALUES (?, ?, ?, ?, ?, 'bypassed', 1, ?, ?)
				ON CONFLICT("id") DO UPDATE SET
					"canonicalModelId" = excluded."canonicalModelId",
					"upstreamModelId" = excluded."upstreamModelId",
					"modality" = excluded."modality",
					"verifiedStatus" = 'bypassed',
					"enabled" = 1,
					"updatedAt" = excluded."updatedAt"
			`, b.ID, ch.ID, b.CanonicalModelID, b.UpstreamModelID, b.Modality, ts, ts); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
