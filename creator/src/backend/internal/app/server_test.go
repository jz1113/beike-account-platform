package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestHealthOmitsMediaSessionWithoutToken(t *testing.T) {
	handler := New(config.Config{AccessToken: "secret"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status %d", response.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["success"] != true || body["ok"] != true || body["mediaSession"] != nil {
		t.Fatalf("body %#v", body)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("health 响应必须禁止缓存")
	}
}

func TestSystemConfigPostRequiresToken(t *testing.T) {
	handler := New(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/config", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
	handler = New(config.Config{AccessToken: "secret", NodeEnv: "development"})
	request := httptest.NewRequest(http.MethodPost, "/api/system/config", strings.NewReader(`{}`))
	request.Header.Set("x-app-token", "secret")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "缺少 AI API Key") {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestNativeSystemRouteRequiresToken(t *testing.T) {
	handler := New(config.Config{AccessToken: "secret", NodeEnv: "development"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/system/models/pricing", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestUnknownAPIIsJSON(t *testing.T) {
	handler := New(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/not-registered", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d", response.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["success"] != false || body["error"] != "接口不存在" {
		t.Fatalf("body %#v", body)
	}
}

func TestRetiredRoutesAreNotServed(t *testing.T) {
	t.Setenv("AZHUO_CACHE_DIR", t.TempDir())
	handler := New(config.Config{AccessToken: "secret", NodeEnv: "development"})
	for _, pattern := range []string{
		"POST /api/catalog/styles/parse-link", "POST /api/catalog/assets/source-check",
		"GET /api/system/config", "GET /api/catalog/assets/source-check",
		"GET /api/catalog/assets/deconstruct/progress", "GET /api/assistant/threads/example/turns",
		"GET /api/system/media-review",
		"POST /api/assistant/chat",
		"GET /api/assistant/threads/example/memory", "PUT /api/assistant/threads/example/memory",
		"GET /api/pets", "POST /api/pets/import", "GET /api/pets/example/spritesheet",
		"GET /api/avatar/characters", "POST /api/avatar/characters", "DELETE /api/avatar/characters/example",
		"GET /api/avatar/voices", "POST /api/avatar/voices", "DELETE /api/avatar/voices/example",
		"GET /api/avatar/fonts", "GET /api/avatar/tasks", "GET /api/avatar/tasks/example",
		"DELETE /api/avatar/tasks/example", "POST /api/avatar/render",
		"POST /api/generate/ppt-outline", "POST /api/generate/ppt-detail",
		"POST /api/generate/ppt-slide", "POST /api/generate/ppt-narration",
		"POST /api/generate/video-sales/analyze", "POST /api/generate/video-sales/script",
		"POST /api/generate/video-sales/select-images", "POST /api/generate/video-sales/finalize-prompts",
		"POST /api/generate/video-sales/compose", "POST /api/generate/video-sales/transcode",
		"GET /api/system/local-storage/stats",
		"POST /api/system/local-storage/clear-derived", "POST /api/system/memory-cleanup",
		"GET /api/catalog/assets/scene/example/performance",
		"POST /api/catalog/assets/scene/example/publish", "POST /api/catalog/assets/scene/example/disable",
		"POST /api/sales/ocr",
		"POST /api/sales/asset-view-grid",
		"POST /api/sales/asset-view-jobs",
		"GET /api/sales/asset-view-jobs",
		"POST /api/sales/script-analysis",
		"GET /api/sales/script-analysis/prompt",
		"GET /api/sales/prompts",
		"PUT /api/sales/prompts/example",
		"POST /api/sales/script-video",
		"GET /api/sales/task-records",
		"GET /api/workshop/task-records",
		"GET /api/sales/media-jobs",
		"POST /api/sales/media-jobs",
		"POST /api/sales/audio-mix",
		"GET /api/catalog/workshop-batches",
		"POST /api/catalog/workshop-batches",
		"POST /api/catalog/workshop-batches/active/archive",
		"POST /api/catalog/workshop-batches/example/events",
		"GET /api/catalog/workshop-batches/active",
		"GET /api/catalog/workshop-batches/example",
		"PUT /api/catalog/workshop-batches/example",
		"PATCH /api/catalog/workshop-batches/example",
		"DELETE /api/catalog/workshop-batches/example",
		"GET /api/catalog/workshop-workspace",
		"PUT /api/catalog/workshop-workspace",
		"POST /api/generate/image-batch",
		"POST /api/workshop/tasks/example/review",
		"DELETE /api/catalog/products",
		"DELETE /api/sales/products/example",
		"DELETE /api/sales/script-taxonomy/example",
		"GET /api/catalog/products",
		"GET /api/catalog/styles",
		"GET /api/library/preferences",
		"GET /api/library/shared-materials",
		"GET /api/sales/products",
		"GET /api/sales/products/example",
		"GET /api/sales/script-taxonomy",
		"GET /api/sales/studio-bgms/builtin",
		"PATCH /api/library/preferences",
		"PATCH /api/sales/products/example",
		"PATCH /api/sales/script-taxonomy/example",
		"PATCH /api/sales/scripts/example",
		"POST /api/catalog/products",
		"POST /api/library/shared-materials",
		"POST /api/sales/products",
		"POST /api/sales/script-taxonomy",
		"POST /api/sales/scripts",
		"POST /api/sales/studio-bgms/import",
		"POST /api/sales/studio-sounds",
		"POST /api/sales/video-clip",
		"POST /api/sales/video-review",
		"PUT /api/catalog/products",
		"PUT /api/catalog/styles",
		"POST /api/catalog/styles?action=seed",
	} {
		t.Run(pattern, func(t *testing.T) {
			method, path, _ := strings.Cut(pattern, " ")
			request := httptest.NewRequest(method, path, nil)
			request.Header.Set("x-app-token", "secret")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "接口不存在") {
				t.Fatalf("status %d body %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestRetiredAssetReviewListPreservesWriteAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asset-reviews.db")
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
	if _, err := db.Exec(`INSERT INTO "DeconstructReview" ("id","workspaceId","albumName","payload","status","createdAt") VALUES
		('pending',?,'原图集','{"review":"原结果"}','pending','2026-02-01T00:00:00Z'),
		('rejected',?,'旧图集','{"review":"旧结果"}','rejected','2026-01-01T00:00:00Z'),
		('other','elsewhere','另一个图集','{}','pending','2026-03-01T00:00:00Z')`, owner, owner); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DatabaseURL: "file:" + path, AccessToken: "test-app", NodeEnv: "production"}
	handler := New(cfg)
	send := func(method, query, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/catalog/assets/reviews"+query, strings.NewReader(body))
		req.Header.Set("x-app-token", cfg.AccessToken)
		req.Header.Set("x-workspace-token", ownerToken)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := send(method, "?status=rejected", "")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "接口不存在") {
			t.Errorf("%s: status %d body %s", method, rec.Code, rec.Body.String())
		}
	}
	expectReviews := func(status string) {
		t.Helper()
		var total, matched int
		err := db.QueryRow(`SELECT count(*), count(CASE WHEN
			("id" = 'pending' AND "workspaceId" = ? AND "albumName" = '原图集'
			 AND "payload" = '{"review":"原结果"}' AND "status" = ? AND "createdAt" = '2026-02-01T00:00:00Z') OR
			("id" = 'rejected' AND "workspaceId" = ? AND "albumName" = '旧图集'
			 AND "payload" = '{"review":"旧结果"}' AND "status" = 'rejected' AND "createdAt" = '2026-01-01T00:00:00Z') OR
			("id" = 'other' AND "workspaceId" = 'elsewhere' AND "albumName" = '另一个图集'
			 AND "payload" = '{}' AND "status" = 'pending' AND "createdAt" = '2026-03-01T00:00:00Z')
			THEN 1 END) FROM "DeconstructReview"`, owner, status, owner).Scan(&total, &matched)
		if err != nil || total != 3 || matched != 3 {
			t.Fatalf("review rows differ: total=%d matched=%d error=%v", total, matched, err)
		}
	}
	expectReviews("pending")
	if rec := send(http.MethodPost, "", `{"id":"pending","action":"reject"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("POST: status %d body %s", rec.Code, rec.Body.String())
	}
	expectReviews("rejected")
}

func TestProductionStorageTestRequiresAdmin(t *testing.T) {
	handler := New(config.Config{AccessToken: "app", AdminToken: "admin", NodeEnv: "production"})
	for _, tc := range []struct {
		token, workspace string
		status           int
	}{
		{"", strings.Repeat("a", 32), http.StatusUnauthorized},
		{"admin", "", http.StatusUnauthorized},
		{"app", strings.Repeat("a", 32), http.StatusForbidden},
		{"app", strings.Repeat("b", 32), http.StatusForbidden},
		{"admin", strings.Repeat("a", 32), http.StatusInternalServerError},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/assets/storage/test", strings.NewReader("["))
		req.Header.Set("x-app-token", tc.token)
		req.Header.Set("x-workspace-token", tc.workspace)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("token %q: status %d, want %d", tc.token, rec.Code, tc.status)
		}
		if tc.status == http.StatusInternalServerError && !strings.Contains(rec.Body.String(), "请求数据格式异常") {
			t.Fatalf("authorized request did not reach storage validation: %s", rec.Body.String())
		}
	}
}

func TestSystemConfigPostRejectsInvalidPayload(t *testing.T) {
	handler := New(config.Config{AccessToken: "app", NodeEnv: "production"})
	for _, body := range []string{"{", "null", "[]", `{}{}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/system/config", strings.NewReader(body))
		req.Header.Set("x-app-token", "app")
		req.Header.Set("x-workspace-token", strings.Repeat("a", 32))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "请求数据格式异常") {
			t.Fatalf("payload %q: status %d body %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestProductionIndexCookieRequiresTrustedEntryAndSetsHttpOnlySecure(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>ok</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := New(config.Config{AccessToken: "prod-secret", NodeEnv: "production", WebDistDir: dist})

	untrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	untrusted.RemoteAddr = "203.0.113.10:54321"
	recUntrusted := httptest.NewRecorder()
	handler.ServeHTTP(recUntrusted, untrusted)
	if len(recUntrusted.Result().Cookies()) != 0 {
		t.Fatalf("expected no app_token cookie for untrusted public request, got %+v", recUntrusted.Result().Cookies())
	}

	proxiedNoAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	proxiedNoAuth.RemoteAddr = "127.0.0.1:43210"
	proxiedNoAuth.Header.Set("X-Forwarded-For", "203.0.113.10")
	proxiedNoAuth.Header.Set("Authorization", "Basic spoofed")
	recProxiedNoAuth := httptest.NewRecorder()
	handler.ServeHTTP(recProxiedNoAuth, proxiedNoAuth)
	if len(recProxiedNoAuth.Result().Cookies()) != 0 {
		t.Fatalf("expected no app_token cookie for unauthenticated proxied request, got %+v", recProxiedNoAuth.Result().Cookies())
	}

	proxiedBasicAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	proxiedBasicAuth.RemoteAddr = "127.0.0.1:43210"
	proxiedBasicAuth.Header.Set("X-Forwarded-For", "203.0.113.10")
	proxiedBasicAuth.Header.Set("X-Forwarded-Proto", "https")
	proxiedBasicAuth.Header.Set("X-Beike-Web-User", "beike")
	recTrusted := httptest.NewRecorder()
	handler.ServeHTTP(recTrusted, proxiedBasicAuth)
	cookies := recTrusted.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "app_token" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("expected HttpOnly+Secure app_token cookie on authenticated entry, got %+v", cookies)
	}
}

func TestPublicWebSessionKeepsWorkspaceProtection(t *testing.T) {
	dist := t.TempDir()
	t.Setenv("AZHUO_DATA_DIR", dist)
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>ok</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := New(config.Config{AccessToken: "prod-secret", NodeEnv: "production", WebDistDir: dist, PublicWeb: true})
	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "https://example.test/", nil))
	cookies := index.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "beike_public_session" || cookies[0].Value == "prod-secret" || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("expected a signed Secure HttpOnly public session, got %+v", cookies)
	}

	for _, tc := range []struct {
		name, cookie, workspace string
		want                    int
	}{
		{"no session", "", strings.Repeat("w", 32), http.StatusUnauthorized},
		{"tampered session", cookies[0].Value + "x", strings.Repeat("w", 32), http.StatusUnauthorized},
		{"no workspace", cookies[0].Value, "", http.StatusUnauthorized},
		{"valid session and workspace", cookies[0].Value, strings.Repeat("w", 32), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// An authorized empty probe reaches request validation without contacting a provider.
			req := httptest.NewRequest(http.MethodPost, "/api/system/config", strings.NewReader(`{}`))
			req.AddCookie(&http.Cookie{Name: cookies[0].Name, Value: tc.cookie})
			req.Header.Set("x-workspace-token", tc.workspace)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestLibraryPutRouteIsNative(t *testing.T) {
	handler := New(config.Config{AccessToken: "secret", NodeEnv: "development"})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/catalog/assets/library", bytes.NewBufferString(`{}`))
	request.Header.Set("x-app-token", "secret")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestNativeRoutesAreInOpenAPI(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "src/shared/contracts/openapi.yaml")); statErr == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("找不到 src/shared/contracts/openapi.yaml")
		}
		dir = parent
	}
	raw, err := os.ReadFile(filepath.Join(dir, "src/shared/contracts/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec := string(raw)
	for _, route := range nativeRoutes(config.Config{}) {
		pattern := route.pattern
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("路由格式不正确: %s", pattern)
		}
		quoted := "  '" + path + "':"
		plain := "  " + path + ":"
		index := strings.Index(spec, quoted)
		if index < 0 {
			index = strings.Index(spec, plain)
		}
		if index < 0 {
			t.Errorf("OpenAPI 缺少 %s", path)
			continue
		}
		section := spec[index:]
		if next := strings.Index(section[1:], "\n  /"); next >= 0 {
			section = section[:next+1]
		}
		if !strings.Contains(section, "\n    "+strings.ToLower(method)+":") {
			t.Errorf("OpenAPI 的 %s 缺少 %s", path, method)
		}
	}
}

func TestProductionWorkspaceIsolationAtHTTPBoundary(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	path := filepath.Join(t.TempDir(), "workspace.db")
	if err := migrate.Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	workspaceA, workspaceB := strings.Repeat("a", 32), strings.Repeat("b", 32)
	cfg := config.Config{NodeEnv: "production", AccessToken: "browser-fixture", DatabaseURL: "file:" + path}
	handler := New(cfg)
	send := func(method, path, workspace, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("x-app-token", cfg.AccessToken)
		req.Header.Set("x-workspace-token", workspace)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d, want %d, body %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}

	const sessions = "/api/assistant/sessions"
	send(http.MethodPut, sessions, workspaceA, `{"sessions":[{"id":"scope-test","title":"workspace A conversation","messages":[]}]}`, http.StatusOK)
	if got := send(http.MethodGet, sessions, workspaceA, "", http.StatusOK); !strings.Contains(got, "workspace A conversation") {
		t.Fatal(got)
	}
	if got := send(http.MethodGet, sessions, workspaceB, "", http.StatusOK); !strings.Contains(got, `"sessions":[]`) {
		t.Fatal(got)
	}

	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const sound = "/api/sales/studio-sounds/historical-voice"
	send(http.MethodPatch, sound, "", `{"name":"unauthorized update"}`, http.StatusUnauthorized)
	if _, err := db.Exec(`INSERT INTO "AvatarVoice" ("id","workspaceId","name","audioUrl")
		VALUES ('historical-voice',?,'Original private voice','')`, fmt.Sprintf("%x", sha256.Sum256([]byte(workspaceA)))); err != nil {
		t.Fatal(err)
	}
	send(http.MethodPatch, sound, workspaceB, `{"name":"foreign update"}`, http.StatusNotFound)
	send(http.MethodDelete, sound, workspaceB, "", http.StatusNotFound)
	send(http.MethodPatch, sound, workspaceA, `{"name":"Updated private voice"}`, http.StatusOK)
	var name string
	if err := db.QueryRow(`SELECT "name" FROM "AvatarVoice" WHERE "id"='historical-voice'`).Scan(&name); err != nil || name != "Updated private voice" {
		t.Fatalf("owner update was not persisted: %q %v", name, err)
	}

	if _, err := db.Exec(`INSERT INTO "SceneAsset" ("id","workspaceId","title","description","lighting","updatedAt") VALUES
		('guest-visible-scene','official','Public fixture','','',CURRENT_TIMESTAMP),
		('guest-private-scene',?,'Private fixture','','',CURRENT_TIMESTAMP)`, fmt.Sprintf("%x", sha256.Sum256([]byte(workspaceA)))); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/sales/studio-assets", "/api/catalog/assets/library?type=all&slim=1"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Workspace-Token", workspaceA)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "guest-visible-scene") || strings.Contains(body, "guest-private-scene") {
			t.Fatalf("public catalog %s leaked data or failed, status %d", path, rec.Code)
		}
	}
	const draftID = "00000000-0000-4000-8000-000000000001"
	const graph = `{"title":"workspace A draft","nodes":[{"id":"text","type":"text-node","title":"Draft","text":"Fixture"}],"edges":[]}`
	if _, err := db.Exec(`INSERT INTO canvas_drafts (workspace,id,revision,graph,prompt_changes,created_at,updated_at)
		VALUES (?,?,1,?,'[]',1,1)`, fmt.Sprintf("%x", sha256.Sum256([]byte(workspaceA))), draftID, graph); err != nil {
		t.Fatal(err)
	}
	draft := "/api/canvas/drafts/" + draftID
	if got := send(http.MethodGet, draft, workspaceA, "", http.StatusOK); !strings.Contains(got, "workspace A draft") {
		t.Fatal(got)
	}
	send(http.MethodGet, draft, workspaceB, "", http.StatusNotFound)
}

func TestPublicCatalogKeepsPrivateReadsAndWritesProtected(t *testing.T) {
	handler := New(config.Config{AccessToken: "secret", NodeEnv: "production"})
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/catalog/skills", 200},
		{"GET", "/api/sales/scripts", 200},
		{"GET", "/api/catalog/assets/library?type=all&export=1", 401},
		{"GET", "/api/assistant/sessions", 401},
		{"POST", "/api/catalog/skills", 401},
		{"POST", "/api/catalog/assets/library", 401},
		{"PATCH", "/api/sales/studio-sounds/example", 401},
	} {
		req := httptest.NewRequest(test.method, test.path, nil)
		req.Header.Set("X-Workspace-Token", "anonymous-cannot-select-a-private-workspace")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Errorf("%s %s: got %d, want %d", test.method, test.path, rec.Code, test.status)
		}
	}
}

func TestStaticHandlerReadsCurrentIndexAndRejectsMissingAsset(t *testing.T) {
	dist := t.TempDir()
	index := filepath.Join(dist, "index.html")
	handler := staticHandler(config.Config{WebDistDir: dist})
	for _, content := range []string{"<html>first</html>", "<html>second</html>"} {
		if err := os.WriteFile(index, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
		if response.Code != http.StatusOK || response.Body.String() != content {
			t.Fatalf("index = %d %q", response.Code, response.Body.String())
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/assets/old.js", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing asset = %d", response.Code)
	}
}

func TestStaticCacheOnlyForFingerprintedBundles(t *testing.T) {
	dist := t.TempDir()
	if err := os.Mkdir(filepath.Join(dist, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	handler := staticHandler(config.Config{WebDistDir: dist})
	for _, urlPath := range []string{"assets/index-AB9_de1x.js", "assets/app-Xyz34567.css", "assets/fixed.js", "theme-init.js"} {
		if err := os.WriteFile(filepath.Join(dist, urlPath), []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/"+urlPath, nil))
		wantImmutable := urlPath == "assets/index-AB9_de1x.js" || urlPath == "assets/app-Xyz34567.css"
		if response.Code != http.StatusOK || strings.Contains(response.Header().Get("Cache-Control"), "immutable") != wantImmutable {
			t.Errorf("%s 的缓存策略不符合资源版本: %d %q", urlPath, response.Code, response.Header().Get("Cache-Control"))
		}
	}
}

func TestHealthRecognizesOnlyItsOwnLauncherProbe(t *testing.T) {
	t.Setenv("BEIKE_LAUNCH_PROBE", "fixture-probe")
	handler := health(config.Config{})
	for _, probe := range []string{"", "fixture-probe", "other-instance"} {
		request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		request.Header.Set("X-Beike-Launch-Probe", probe)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if probe == "other-instance" {
			if response.Code != http.StatusNotFound {
				t.Fatalf("other instance = %d", response.Code)
			}
			continue
		}
		if response.Code != http.StatusOK || (response.Header().Get("X-Beike-Launch-Ready") == "1") != (probe != "") {
			t.Fatalf("probe %q = %d %v", probe, response.Code, response.Header())
		}
	}
}

func TestDiscoverChannelModelsProbeRouteMountedAndRequiresAdmin(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "probe-route.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	passHash, err := auth.HashPassword("admin-fixture-pass")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		NodeEnv:           "development",
		DatabaseURL:       "file:" + dbPath,
		AdminUsername:     "admin",
		AdminPasswordHash: passHash,
	}
	handler := New(cfg)

	// 1. 未登录访问 POST /api/admin/channels/_probe/models/discover 必须返回 401
	unauthReq := httptest.NewRequest(
		http.MethodPost,
		"/api/admin/channels/_probe/models/discover",
		strings.NewReader(`{"protocol":"openai","baseUrl":"https://api.example.test","keys":["fixture-probe-key"]}`),
	)
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin session, got %d: %s", unauthRec.Code, unauthRec.Body.String())
	}

	// 2. 登录管理员获取会话 Cookie
	loginReq := httptest.NewRequest(
		http.MethodPost,
		"/api/admin/auth/login",
		strings.NewReader(`{"username":"admin","password":"admin-fixture-pass"}`),
	)
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected admin session cookie after login")
	}

	// 3. 已认证管理员访问 POST /api/admin/channels/_probe/models/discover 真实命中探测端点且零落库
	mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"route-probe-model","owned_by":"openai"}]}`))
	}))
	defer mockTS.Close()

	probeReq := httptest.NewRequest(
		http.MethodPost,
		"/api/admin/channels/_probe/models/discover",
		strings.NewReader(`{"name":"路由探测","protocol":"openai","baseUrl":"`+mockTS.URL+`","keys":["fixture-route-key"]}`),
	).WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
	for _, c := range cookies {
		probeReq.AddCookie(c)
	}
	probeRec := httptest.NewRecorder()
	handler.ServeHTTP(probeRec, probeReq)
	if probeRec.Code != http.StatusOK || !strings.Contains(probeRec.Body.String(), `"route-probe-model"`) {
		t.Fatalf("expected 200 with route-probe-model, got %d: %s", probeRec.Code, probeRec.Body.String())
	}

	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var channelCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayChannel"`).Scan(&channelCount); err != nil {
		t.Fatal(err)
	}
	if channelCount != 0 {
		t.Fatalf("expected 0 RelayChannel rows after mounted _probe route call, got %d", channelCount)
	}
}
