package migrate

import (
	"path/filepath"
	"slices"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestUnifiedLedgerBackfillsLegacyCredit(t *testing.T) {
	db, err := database.OpenRequired(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(item migration) bool { return item.version == "20261129_01_unified_ledger_and_redeem" })
	if index < 0 {
		t.Fatal("缺少待测迁移")
	}
	if err := applyPending(t.Context(), db, items[:index]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "PlatformKey" ("id","keyHash","keyPrefix","microsTotal","createdAt","updatedAt")
		VALUES ('ent_key_1','hash1','prefix',100,'',''), ('key_1','hash2','prefix',200,'','')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := applyPending(t.Context(), db, items); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string][2]int64{"ent_key_1": {100, 0}, "key_1": {0, 200}} {
		var grant, purchased int64
		if err := db.QueryRow(`SELECT "grantMicros","purchasedMicros" FROM "PlatformKey" WHERE "id"=?`, id).Scan(&grant, &purchased); err != nil {
			t.Fatal(err)
		}
		if [2]int64{grant, purchased} != want {
			t.Fatalf("%s grant=%d purchased=%d want=%v", id, grant, purchased, want)
		}
	}
}
