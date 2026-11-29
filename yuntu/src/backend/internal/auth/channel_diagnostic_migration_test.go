package auth

import (
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestHistoricalEchoCleanupOnlyChangesCredentialMatchesInDiagnostics(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", "")
	t.Setenv("AZHUO_CACHE_DIR", "")
	path := filepath.Join(t.TempDir(), "legacy.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{DatabasePath: path, RelaySecretKey: "synthetic-master"}
	keys, err := EncryptCredential(cfg, `["example-key","example-key-extra","a"]`)
	if err != nil {
		t.Fatal(err)
	}
	token, err := EncryptCredential(cfg, "Bearer example-token")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO RelayChannel(id,name,baseUrl,apiKeysEncrypted,systemTokenEncrypted,createdAt,updatedAt)
		VALUES ('c','channel','https://example.test',?,?,'','')`, keys, token)
	exec(`INSERT INTO ImageTask(id,prompt,failReason,updatedAt) VALUES ('i','example-key','request example-key-extra rejected',''),
		('ok','example-token','adapter has a network timeout',''),('short','prompt','api_key=a','')`)
	exec(`INSERT INTO RelayLog(id,userId,keyId,model,modality,channelId,pointsMicros,errorMessage,createdAt)
		VALUES ('log','u','k','m','image','c',14,'denied Bearer example-token',''),
		('other','u','k','m','image','other',3,'example-key-extra','')`)
	exec(`INSERT INTO Reservation(id,submissionId,userId,keyId,channelId,createdAt,updatedAt) VALUES ('r','s','u','k','c','','')`)
	exec(`INSERT INTO RelaySettlementIntent(reservationId,outcome,details)
		VALUES ('r','failure','{"Reason":"denied example-key / example-token","Units":3,"other":"example-token"}')`)
	verify := func(imageReason string) {
		t.Helper()
		var matched int
		err := db.QueryRow(`SELECT count(*) FROM ImageTask i, RelayLog l, RelaySettlementIntent s WHERE i.id='i' AND l.id='log' AND s.reservationId='r'
			AND i.prompt='example-key' AND i.failReason=? AND l.pointsMicros=14 AND l.errorMessage='denied [redacted]'
			AND s.outcome='failure' AND json_extract(s.details,'$.Reason')='denied [redacted] / [redacted]'
			AND json_extract(s.details,'$.Units')=3 AND json_extract(s.details,'$.other')='example-token'
			AND EXISTS(SELECT 1 FROM ImageTask WHERE id='ok' AND failReason='adapter has a network timeout')
			AND EXISTS(SELECT 1 FROM ImageTask WHERE id='short' AND failReason='api_key=[redacted]')
			AND EXISTS(SELECT 1 FROM RelayLog WHERE id='other' AND errorMessage='example-key-extra')`, imageReason).Scan(&matched)
		if err != nil || matched != 1 {
			t.Fatalf("unexpected cleanup result: count=%d, err=%v", matched, err)
		}
	}
	if err := MigrateCredentials(t.Context(), db, cfg); err != nil {
		t.Fatal(err)
	}
	verify("request [redacted] rejected")
	exec(`UPDATE ImageTask SET failReason='synthetic example-token' WHERE id='i'`)
	if err := MigrateCredentials(t.Context(), db, cfg); err != nil {
		t.Fatal(err)
	}
	verify("synthetic example-token")
}
