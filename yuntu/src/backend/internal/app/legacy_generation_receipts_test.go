package app

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestRetiredWorkshopGenerationRoutesPreserveReceipts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-receipts.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ownerToken := strings.Repeat("a", 32)
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(ownerToken)))
	cfg := config.Config{DatabaseURL: "file:" + path, AccessToken: "test-app", NodeEnv: "production"}
	handler := New(cfg)

	for _, endpoint := range []struct {
		path, kind, result string
	}{
		{"/api/generate/analyze", "workshop-analyze", `"prompts":[{"prompt":"旧分镜"}]`},
		{"/api/generate/copywriting", "workshop-copywriting", `"content":"旧文案"`},
		{"/api/generate/layer-decomposition", "canvas-layer-decomposition", `"layers":[{"url":"/storage/old-layer.png"}]`},
	} {
		t.Run(endpoint.kind, func(t *testing.T) {
			saved := `{"success":true,` + endpoint.result + `,"_beikePollRouteBinding":{"private":true}}`
			_, err := db.Exec(`INSERT INTO GenerationSubmission
				(id,workspaceId,kind,operationKey,fingerprint,httpStatus,response,createdAt,updatedAt)
				VALUES (?, ?, ?, 'old', 'old-fingerprint', 200, ?, 'original', 'original'),
				       (?, ?, ?, 'pending', 'pending-fingerprint', 0, '', 'original', 'original')`,
				endpoint.kind+"-old", owner, endpoint.kind, saved, endpoint.kind+"-pending", owner, endpoint.kind)
			if err != nil {
				t.Fatal(err)
			}
			for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
				req := httptest.NewRequest(method, endpoint.path+"?operationKey=old", strings.NewReader(`{"productTitle":"新商品"}`))
				req.Header.Set("x-app-token", cfg.AccessToken)
				req.Header.Set("x-workspace-token", ownerToken)
				req.Header.Set("x-idempotency-key", "old")
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "接口不存在") {
					t.Errorf("%s: got %d %s, want 404 for retired route", method, rec.Code, rec.Body.String())
				}
			}
			var total, untouched int
			err = db.QueryRow(`SELECT count(*), count(CASE WHEN updatedAt = 'original' AND (
				(operationKey = 'old' AND response = ? AND httpStatus = 200)
				OR (operationKey = 'pending' AND response = '' AND httpStatus = 0)
			) THEN 1 END)
				FROM GenerationSubmission WHERE kind = ?`, saved, endpoint.kind).Scan(&total, &untouched)
			if err != nil || total != 2 || untouched != 2 {
				t.Fatalf("receipts changed: total %d, unchanged %d, error %v", total, untouched, err)
			}
		})
	}
}
