package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
)

// EncryptCredential marks credentials written with the stable, password-independent key.
func EncryptCredential(cfg config.Config, plaintext string) (string, error) {
	sealed, err := EncryptSecret(SecretMaterial(cfg), plaintext)
	if err != nil || sealed == "" {
		return sealed, err
	}
	return "v2:" + strings.TrimPrefix(sealed, "v1:"), nil
}

// DecryptCredential accepts the former admin-hash key only for unversioned-key v1 data.
func DecryptCredential(cfg config.Config, encoded string) (string, error) {
	trimmed := strings.TrimSpace(encoded)
	if strings.HasPrefix(trimmed, "v2:") {
		return DecryptSecret(SecretMaterial(cfg), "v1:"+strings.TrimPrefix(trimmed, "v2:"))
	}
	plain, err := DecryptSecret(SecretMaterial(cfg), trimmed)
	if err == nil || !strings.HasPrefix(trimmed, "v1:") || strings.TrimSpace(cfg.RelaySecretKey) != "" || strings.TrimSpace(cfg.AdminPasswordHash) == "" {
		return plain, err
	}
	return DecryptSecret(strings.TrimSpace(cfg.AdminPasswordHash), trimmed)
}

// MigrateCredentials upgrades inline channel ciphertext before the CLI exits or the server listens.
func MigrateCredentials(ctx context.Context, db *sql.DB, cfg config.Config) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA secure_delete=ON`); err != nil {
		return err
	}
	if err := migrateCredentialRows(ctx, conn, cfg); err != nil {
		return err
	}
	var pending bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ChannelCredentialCleanup WHERE id=1)`).Scan(&pending); err != nil || !pending {
		return err
	}
	// Rebuild pages once to remove historical remnants on freelist/overflow pages.
	// The marker survives interruptions including a committed conversion with old WAL frames.
	if _, err := conn.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("整理旧渠道凭据页失败，恢复可用空间后重试: %w", err)
	}
	var busy, logPages, checkpointed int
	if err := conn.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("旧渠道凭据日志页仍在使用，请在原读事务结束后重试")
	}
	_, err = conn.ExecContext(ctx, `DELETE FROM ChannelCredentialCleanup WHERE id=1`)
	return err
}

func migrateCredentialRows(ctx context.Context, conn *sql.Conn, cfg config.Config) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var newRefs []string
	defer func() {
		if tx.Rollback() == nil {
			discardUncommittedChannelRefs(cfg, newRefs)
		}
	}()
	// Acquire the writer lock before taking a snapshot, also on concurrent process startup.
	if _, err := tx.ExecContext(ctx, `UPDATE RelayChannel SET id=id WHERE 0`); err != nil {
		return err
	}
	if err := migrateSMTP(ctx, tx, cfg); err != nil {
		return err
	}
	var scanDiagnostics bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ChannelCredentialCleanup
		WHERE stage='legacy' OR diagnosticsPending=1)`).Scan(&scanDiagnostics); err != nil {
		return err
	}
	var oldValues map[string][]string
	if scanDiagnostics {
		oldValues = map[string][]string{}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,baseUrl,apiKeysEncrypted,systemTokenEncrypted FROM RelayChannel
		WHERE apiKeysEncrypted<>'' OR systemTokenEncrypted<>''`)
	if err != nil {
		return err
	}
	type channelSecrets struct{ id, base, keys, token string }
	var channels []channelSecrets
	for rows.Next() {
		var ch channelSecrets
		if err := rows.Scan(&ch.id, &ch.base, &ch.keys, &ch.token); err != nil {
			rows.Close()
			return err
		}
		channels = append(channels, ch)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, ch := range channels {
		keys, err := migrateChannelValue(cfg, ch.id, ch.base, ChannelKeyPool, ch.keys, &newRefs, oldValues)
		if err != nil {
			return fmt.Errorf("升级渠道 %s API 密钥失败: %w", ch.id, err)
		}
		token, err := migrateChannelValue(cfg, ch.id, ch.base, ChannelSystemToken, ch.token, &newRefs, oldValues)
		if err != nil {
			return fmt.Errorf("升级渠道 %s 系统令牌失败: %w", ch.id, err)
		}
		if keys == ch.keys && token == ch.token {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE RelayChannel SET apiKeysEncrypted=?, systemTokenEncrypted=? WHERE id=?`, keys, token, ch.id); err != nil {
			return err
		}
	}
	if err := cleanHistoricalCredentialEchoes(ctx, tx, oldValues); err != nil {
		return err
	}
	// Enforce vault-only writes immediately upon commit, including while VACUUM is pending.
	if _, err := tx.ExecContext(ctx, `UPDATE ChannelCredentialCleanup SET stage='vacuum',diagnosticsPending=0
		WHERE stage='legacy' OR diagnosticsPending=1`); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateChannelValue(cfg config.Config, id, base, purpose, stored string, newRefs *[]string, oldValues map[string][]string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if validChannelRef(stored) {
		plain, err := LoadChannelCredential(cfg, id, base, purpose, stored)
		if err != nil {
			return "", err
		}
		return stored, collectHistoricalCredential(oldValues, id, purpose, plain)
	}
	plain, err := DecryptCredential(cfg, stored)
	if err != nil || plain == "" {
		return "", errors.New("旧渠道凭据无法解密，请保留原加密密钥和管理员密码哈希")
	}
	if err := collectHistoricalCredential(oldValues, id, purpose, plain); err != nil {
		return "", err
	}
	ref, err := StoreChannelCredential(cfg, id, base, purpose, plain)
	if err == nil {
		*newRefs = append(*newRefs, ref)
	}
	return ref, err
}

func discardUncommittedChannelRefs(cfg config.Config, refs []string) {
	if len(refs) == 0 {
		return
	}
	root, err := openChannelVault(cfg, false)
	if err != nil {
		return
	}
	defer root.Close()
	for _, ref := range refs {
		_ = root.Remove(strings.TrimPrefix(ref, channelRefPrefix))
	}
}

func migrateSMTP(ctx context.Context, tx *sql.Tx, cfg config.Config) error {
	var smtp string
	if err := tx.QueryRowContext(ctx, `SELECT "smtpPassEncrypted" FROM "PricingSetting" WHERE "id"=1`).Scan(&smtp); err != nil && err != sql.ErrNoRows {
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(smtp), "v1:") {
		return nil
	}
	plain, err := DecryptCredential(cfg, smtp)
	if err != nil {
		return fmt.Errorf("升级 SMTP 凭据失败（请保留原 BEIKE_ADMIN_PASSWORD_HASH 和加密密钥）: %w", err)
	}
	sealed, err := EncryptCredential(cfg, plain)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE "PricingSetting" SET "smtpPassEncrypted"=? WHERE "id"=1`, sealed)
	return err
}
