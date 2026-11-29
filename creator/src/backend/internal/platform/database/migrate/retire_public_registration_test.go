package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestRetirePublicRegistrationPreservesAccountsAndMembership(t *testing.T) {
	items := mustMigrations()
	index := slices.IndexFunc(items, func(m migration) bool { return m.version == "20261130_01_retire_public_registration" })
	if index < 0 {
		t.Fatal("未登记注册功能清理迁移")
	}
	for _, tc := range []struct {
		name                            string
		oldPolicy                       string
		missingPricing                  bool
		wantLegacyLogin, wantMembership int
	}{
		{name: "从未创建过策略"},
		{name: "旧策略表无行", oldPolicy: "empty"},
		{name: "默认融合策略仅限制自有密钥", oldPolicy: "-1,1", wantMembership: 1},
		{name: "原有独立邮箱备用登录", oldPolicy: "1,0", wantLegacyLogin: 1},
		{name: "计费配置缺行仍保留会员限制", oldPolicy: "0,1", missingPricing: true, wantMembership: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "legacy.db")
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := applyPending(t.Context(), db, items[:index]); err != nil {
				t.Fatal(err)
			}
			if tc.oldPolicy != "" {
				if _, err := db.Exec(`CREATE TABLE "RuntimePolicy" ("id" INTEGER PRIMARY KEY, "allowPublicRegister" INTEGER, "requireMembershipForByok" INTEGER, "updatedAt" TEXT)`); err != nil {
					t.Fatal(err)
				}
				if tc.oldPolicy != "empty" {
					if _, err := db.Exec(`INSERT INTO "RuntimePolicy" VALUES (1,` + tc.oldPolicy + `,'')`); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := db.Exec(`
				UPDATE "PricingSetting" SET "smtpPassEncrypted"='v2:unreadable',"pointsPerYuan"=17,"adminPasswordHash"='existing-admin-hash';
				INSERT INTO "User" ("id","email","nickname","passwordHash","workspaceId","lastActiveAt","createdAt","updatedAt")
					VALUES ('usr_old','old@example.test','原有账号','old-hash','ws_old','','',''),
						('ent_u_7','staff@example.test','企业账本','managed','ws_staff','','','');
				INSERT INTO "UserSession" ("id","userId","tokenHash","expiresAt","createdAt") VALUES ('s1','usr_old','session-hash','2100-01-01','');
				INSERT INTO "EmailCode" ("id","email","purpose","codeHash","expiresAt","createdAt") VALUES ('code','old@example.test','reset','discarded','2100-01-01','');
			`); err != nil {
				t.Fatal(err)
			}
			if tc.missingPricing {
				if _, err := db.Exec(`DELETE FROM "PricingSetting"`); err != nil {
					t.Fatal(err)
				}
			}
			if err := Run(dbPath, "", false); err != nil {
				t.Fatal(err)
			}
			var membership, points, localLogin, enterpriseLogin, sessions, retired int
			var userHash, adminHash string
			err = db.QueryRow(`SELECT "requireMembershipForByok","pointsPerYuan","adminPasswordHash",
				(SELECT "passwordHash" FROM "User" WHERE "id"='usr_old'),
				(SELECT "legacyEnterpriseLogin" FROM "User" WHERE "id"='usr_old'),
				(SELECT "legacyEnterpriseLogin" FROM "User" WHERE "id"='ent_u_7'),
				(SELECT count(*) FROM "UserSession" WHERE "tokenHash"='session-hash'),
				(SELECT count(*) FROM sqlite_master WHERE name IN ('EmailCode','RuntimePolicy')) +
				(SELECT count(*) FROM pragma_table_info('PricingSetting') WHERE name LIKE 'smtp%' OR name='registerRequireEmailCode')
				FROM "PricingSetting" WHERE "id"=1`).Scan(&membership, &points, &adminHash, &userHash, &localLogin, &enterpriseLogin, &sessions, &retired)
			if err != nil || membership != tc.wantMembership || localLogin != tc.wantLegacyLogin || enterpriseLogin != 0 || sessions != 1 || retired != 0 || userHash != "old-hash" {
				t.Fatalf("升级后会员限制=%d 独立账号资格=%d 企业影子资格=%d 会话数=%d 退役字段/表=%d err=%v", membership, localLogin, enterpriseLogin, sessions, retired, err)
			}
			if !tc.missingPricing && (points != 17 || adminHash != "existing-admin-hash") {
				t.Fatal("迁移改写了积分定价或管理员凭据")
			}
		})
	}
}
