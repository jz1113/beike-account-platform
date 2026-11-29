package auth

import (
	"context"
	"database/sql"
	"errors"
)

type SMTPSettings struct {
	Host, Secure, User, Password, From string
	Port                               int
}

func ReadSMTPSettings(ctx context.Context, db *sql.DB) (SMTPSettings, error) {
	var settings SMTPSettings
	err := db.QueryRowContext(ctx, `
		SELECT "smtpHost","smtpPort","smtpSecure","smtpUser","smtpPassEncrypted","smtpFrom"
		FROM "PricingSetting" WHERE "id"=1
	`).Scan(&settings.Host, &settings.Port, &settings.Secure, &settings.User, &settings.Password, &settings.From)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return settings, err
}

func WriteSMTPSettings(ctx context.Context, db *sql.DB, settings SMTPSettings, replacePassword bool, updatedAt string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO "PricingSetting" (
			"id","smtpHost","smtpPort","smtpSecure","smtpUser","smtpPassEncrypted","smtpFrom","updatedAt"
		) VALUES (1,?,?,?,?,?,?,?)
		ON CONFLICT("id") DO UPDATE SET
			"smtpHost"=excluded."smtpHost", "smtpPort"=excluded."smtpPort", "smtpSecure"=excluded."smtpSecure",
			"smtpUser"=excluded."smtpUser", "smtpFrom"=excluded."smtpFrom", "updatedAt"=excluded."updatedAt",
			"smtpPassEncrypted"=CASE WHEN ? THEN excluded."smtpPassEncrypted" ELSE "PricingSetting"."smtpPassEncrypted" END
	`, settings.Host, settings.Port, settings.Secure, settings.User, settings.Password, settings.From, updatedAt, replacePassword)
	return err
}

func (r *Accounts) SetRegistrationEmailCode(ctx context.Context, required bool, updatedAt string) error {
	_, err := r.DB.ExecContext(ctx, `
		INSERT INTO "PricingSetting" ("id","registerRequireEmailCode","updatedAt") VALUES (1,?,?)
		ON CONFLICT("id") DO UPDATE SET "registerRequireEmailCode"=excluded."registerRequireEmailCode", "updatedAt"=excluded."updatedAt"
	`, required, updatedAt)
	return err
}

func ensureRuntimePolicyTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS "RuntimePolicy" (
			"id" INTEGER PRIMARY KEY CHECK ("id" = 1),
			"allowPublicRegister" INTEGER NOT NULL DEFAULT -1,
			"requireMembershipForByok" INTEGER NOT NULL DEFAULT 0,
			"updatedAt" TEXT NOT NULL DEFAULT ''
		);
		INSERT OR IGNORE INTO "RuntimePolicy" ("id", "allowPublicRegister", "requireMembershipForByok", "updatedAt") VALUES (1, -1, 0, '');
	`)
	return err
}

// ReadRuntimePolicy 读取持久化运行时认证策略（allowPublicRegister=-1 表示未显式配置，按企业/独立模式决定默认值）。
func ReadRuntimePolicy(ctx context.Context, db *sql.DB, enterpriseMode bool) (allowPublicRegister bool, requireMembershipForByok bool) {
	allowPublicRegister = !enterpriseMode
	if db == nil {
		return allowPublicRegister, false
	}
	if err := ensureRuntimePolicyTable(ctx, db); err != nil {
		return allowPublicRegister, false
	}
	var rawRegister, rawMembership int
	if err := db.QueryRowContext(ctx, `SELECT "allowPublicRegister", "requireMembershipForByok" FROM "RuntimePolicy" WHERE "id"=1`).Scan(&rawRegister, &rawMembership); err == nil {
		if rawRegister >= 0 {
			allowPublicRegister = rawRegister != 0
		}
		requireMembershipForByok = rawMembership != 0
	}
	return allowPublicRegister, requireMembershipForByok
}

// WriteRuntimePolicy 持久化更新开放注册开关与会员 BYOK 策略开关。
func WriteRuntimePolicy(ctx context.Context, db *sql.DB, allowPublicRegister, requireMembershipForByok *bool, updatedAt string) error {
	if err := ensureRuntimePolicyTable(ctx, db); err != nil {
		return err
	}
	if allowPublicRegister != nil {
		val := 0
		if *allowPublicRegister {
			val = 1
		}
		if _, err := db.ExecContext(ctx, `UPDATE "RuntimePolicy" SET "allowPublicRegister"=?, "updatedAt"=? WHERE "id"=1`, val, updatedAt); err != nil {
			return err
		}
	}
	if requireMembershipForByok != nil {
		val := 0
		if *requireMembershipForByok {
			val = 1
		}
		if _, err := db.ExecContext(ctx, `UPDATE "RuntimePolicy" SET "requireMembershipForByok"=?, "updatedAt"=? WHERE "id"=1`, val, updatedAt); err != nil {
			return err
		}
	}
	return nil
}
