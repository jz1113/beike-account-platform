package relay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/httpx"
)

func TestPlatformKeyDisclosedOnlyWhenIssued(t *testing.T) {
	cfg := setupRelayTestDB(t)
	userID := seedTestUser(t, cfg, "recipient@example.test")
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	request := func(handler http.Handler, method, id, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r = r.WithContext(httpx.WithUserID(r.Context(), userID))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("expected status %d, got %d", status, w.Code)
		}
		return w
	}

	checkIssued := func(w *httptest.ResponseRecorder, rawField, recordField string) (string, PlatformKeyRecord) {
		t.Helper()
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("credential response can be cached")
		}
		var out map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var raw string
		var rec PlatformKeyRecord
		if json.Unmarshal(out[rawField], &raw) != nil || !isPlatformKeyString(raw) ||
			json.Unmarshal(out[recordField], &rec) != nil || rec.ID == "" || len(raw) <= len(rec.KeyPrefix) {
			t.Fatal("missing issued key or masked record")
		}
		var hash, prefix string
		if err := store.db.QueryRow(`SELECT keyHash, keyPrefix FROM PlatformKey WHERE id=?`, rec.ID).Scan(&hash, &prefix); err != nil {
			t.Fatal(err)
		}
		if hash != auth.HashToken(raw) || prefix != rec.KeyPrefix || prefix != raw[:10]+"..."+raw[len(raw)-4:] {
			t.Fatal("unexpected stored digest or display identifier")
		}
		if strings.Count(w.Body.String(), raw) != 1 || strings.Contains(w.Body.String(), hash) {
			t.Fatal("credential appears outside its one-time response field")
		}
		return raw, rec
	}

	create := request(AdminKeyCreate(cfg), "POST", "", `{"points":12}`, 201)
	first, oldKey := checkIssued(create, "rawKey", "key")
	bind := request(UserBindKey(cfg), "POST", "", `{"key":"`+first+`"}`, 200)
	rotate := request(AdminKeyReplaceAndMigrate(cfg), "POST", oldKey.ID, "{}", 200)
	second, newKey := checkIssued(rotate, "newRawKey", "newKey")
	if first == second || newKey.ID == oldKey.ID || newKey.BoundUserID != userID || newKey.PointsAvailable != 12 {
		t.Fatal("replacement failed to preserve binding and balance")
	}
	for _, status := range []string{"active", "disabled"} {
		request(AdminKeyStatus(cfg), "POST", oldKey.ID, `{"status":"`+status+`"}`, 400)
	}
	request(AdminKeyTopup(cfg), "POST", oldKey.ID, `{"points":1}`, 400)
	retry := request(AdminKeyReplaceAndMigrate(cfg), "POST", oldKey.ID, "{}", 400)
	refused := request(UserBindKey(cfg), "POST", "", `{"key":"`+first+`"}`, 400)
	if _, _, err := resolveUserPlatformKey(t.Context(), store, "", first); err == nil {
		t.Fatal("revoked bearer still authenticates")
	}
	if id, _, err := resolveUserPlatformKey(t.Context(), store, "", second); err != nil || id != newKey.ID {
		t.Fatal("replacement bearer failed to authenticate")
	}

	account := request(UserAccount(cfg), "GET", "", "", 200)
	keys := request(AdminKeysList(cfg), "GET", "", "", 200)
	if !strings.Contains(keys.Body.String(), newKey.KeyPrefix) || !strings.Contains(account.Body.String(), newKey.KeyPrefix) {
		t.Fatal("masked key missing from account or admin list")
	}
	for _, w := range []*httptest.ResponseRecorder{bind, keys, account, refused, retry} {
		for _, secret := range []string{first, second, auth.HashToken(first), auth.HashToken(second)} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("credential or digest disclosed in a later response")
			}
		}
	}
	for _, path := range []string{cfg.SQLiteFile(), cfg.SQLiteFile() + "-wal"} {
		data, err := os.ReadFile(path)
		if err != nil && !(strings.HasSuffix(path, "-wal") && os.IsNotExist(err)) {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(first)) || bytes.Contains(data, []byte(second)) {
			t.Fatal("complete platform key persisted in the database or WAL")
		}
	}
}

func TestHistoricalKeyRotationPreservesCurrentBinding(t *testing.T) {
	cfg := setupRelayTestDB(t)
	email := "switched@example.test"
	userID := seedTestUser(t, cfg, email)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	issueAndBind := func() PlatformKeyRecord {
		t.Helper()
		rec, raw, _, err := CreatePlatformKey(t.Context(), store.db, CreatePlatformKeyInput{Points: 5})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := BindUserKey(t.Context(), store.db, userID, email, raw); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	oldKey := issueAndBind()
	if _, err := store.db.Exec(`UPDATE PlatformKey SET microsUsed=microsTotal WHERE id=?`, oldKey.ID); err != nil {
		t.Fatal(err)
	}
	current := issueAndBind()
	if _, _, _, err := ReplaceAndMigrateKey(t.Context(), store.db, oldKey.ID, ""); err != nil {
		t.Fatal(err)
	}
	if id, err := store.activePlatformKey(t.Context(), userID); err != nil || id != current.ID {
		t.Fatal("rotating a historical key overwrote the current binding")
	}
}
