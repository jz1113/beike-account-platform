package migrate

import (
	"path/filepath"
	"slices"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestChannelPrecisionUpgradePreservesExistingBalances(t *testing.T) {
	file := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := database.OpenRequired(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(item migration) bool { return item.version == "20261116_02_channel_balance_precision" })
	if index < 0 {
		t.Fatal("缺少待测迁移")
	}
	if err := applyPending(t.Context(), db, items[:index]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "RelayChannel" ("id","name","baseUrl","balanceRaw","balanceCnyCents","createdAt","updatedAt") VALUES ('existing','existing','https://example.test',12.34,1234,'','')`); err != nil {
		t.Fatal(err)
	}
	if err := Run(file, "", false); err != nil {
		t.Fatal(err)
	}
	if err := Run(file, "", false); err != nil {
		t.Fatal(err)
	}
	var raw float64
	var cents, remainder int64
	if err := db.QueryRow(`SELECT "balanceRaw","balanceCnyCents","balanceCostRemainderMicros" FROM "RelayChannel" WHERE "id"='existing'`).Scan(&raw, &cents, &remainder); err != nil {
		t.Fatal(err)
	}
	if raw != 12.34 || cents != 1234 || remainder != 0 {
		t.Fatalf("upgrade changed balance: %v %d %d", raw, cents, remainder)
	}
}
