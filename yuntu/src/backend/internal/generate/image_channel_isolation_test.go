package generate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func imageChannelRequest(handler http.Handler, method, path, base, key, operation, record, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("x-relay-mode", "byok_only")
	req.Header.Set("x-custom-base-url", base)
	req.Header.Set("x-custom-api-key", key)
	req.Header.Set("x-idempotency-key", operation)
	req.Header.Set("x-task-record-id", record)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func TestMediaReceiptsWithSameProviderNumberStayOnOriginalChannel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipts.db")
	root, _ := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err := migrate.Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DatabaseURL: "file:" + path, NodeEnv: "development"}
	var polls int
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.Method + " " + r.URL.Host + r.URL.Path {
		case "POST metaso.cn/api/minimax/v2/image_generation", "POST api.moark.com/v1/async/images/generations":
			body = `{"task_id":"shared-57"}`
		case "GET metaso.cn/api/minimax/v2/query/image_generation/shared-57":
			polls++
			body = `{"task":{"id":"shared-57","status":"succeeded","content":{"url":"https://cdn.example/metaso.png"}}}`
		case "GET api.moark.com/v1/task/shared-57":
			polls++
			body = `{"task_id":"shared-57","status":"success","output":{"file_url":"https://cdn.example/moark.png"}}`
		default:
			t.Fatalf("unexpected route %s %s", r.Method, r.URL)
		}
		want := "fixture-metaso"
		if r.URL.Host == "api.moark.com" {
			want = "fixture-moark"
		}
		if r.Header.Get("Authorization") != "Bearer "+want {
			t.Fatalf("wrong channel credentials at %s", r.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	handler := modelTestHandler(Image(cfg), client)
	post := func(base, channel string) string {
		res := imageChannelRequest(handler, http.MethodPost, "/api/generate/image", base, "fixture-"+channel, "op-"+channel, "",
			`{"model":"minimax-h3-image","prompt":"test","size":"1024x1024"}`)
		row := readImageArchiveResponse(t, res)
		id, _ := row["recordId"].(string)
		if id == "" || row["taskId"] != "shared-57" {
			t.Fatalf("invalid receipt: %#v", row)
		}
		return id
	}
	metaso, moark := "https://metaso.cn", "https://api.moark.com"
	first, second := post(metaso, "metaso"), post(moark, "moark")
	const query = "/api/generate/image?taskId=shared-57"
	if first == second {
		t.Fatal("independent submissions returned the same local record")
	}
	if res := imageChannelRequest(handler, http.MethodGet, query, metaso, "fixture-metaso", "", "", ""); res.Code != http.StatusConflict {
		t.Fatalf("ambiguous poll returned %d", res.Code)
	}
	if res := imageChannelRequest(handler, http.MethodGet, query, moark, "fixture-moark", "", first, ""); res.Code != http.StatusConflict || polls != 0 {
		t.Fatalf("polling the wrong channel was allowed: response=%d polls=%d", res.Code, polls)
	}
	for _, route := range [][3]string{{moark, "moark", second}, {metaso, "metaso", first}} {
		res := imageChannelRequest(handler, http.MethodGet, query, route[0], "fixture-"+route[1], "", route[2], "")
		got := readImageArchiveResponse(t, res)
		if got["recordId"] != route[2] || got["resultUrl"] != "https://cdn.example/"+route[1]+".png" {
			t.Fatalf("wrong receipt for %s: %#v", route[1], got)
		}
	}
	if polls != 2 {
		t.Fatalf("unexpected upstream poll count: %d", polls)
	}
}

func TestNonH3ImagesOnSpecializedHostsUseCompatiblePolling(t *testing.T) {
	for _, base := range []string{"https://metaso.cn", "https://api.moark.com"} {
		t.Run(base, func(t *testing.T) {
			cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
			client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
				path := r.Method + " " + r.URL.Path
				switch path {
				case "POST /v1/images/generations":
					return moarkFixtureResponse(`{"task_id":"generic-1"}`), nil
				case "GET /v1/images/tasks/generic-1":
					return moarkFixtureResponse(`{"status":"SUCCESS","url":"https://cdn.example/generic.png"}`), nil
				default:
					t.Fatalf("generic image used a specialized route: %s", path)
					return nil, nil
				}
			})}
			handler := modelTestHandler(Image(cfg), client)
			res := imageChannelRequest(handler, http.MethodPost, "/api/generate/image", base, "fixture-key", "generic-op", "",
				`{"model":"gpt-image-2","prompt":"test","size":"1024x1024"}`)
			row := readImageArchiveResponse(t, res)
			res = imageChannelRequest(handler, http.MethodGet, "/api/generate/image?taskId=generic-1&model=minimax-h3-image",
				base, "fixture-key", "", row["recordId"].(string), "")
			if got := readImageArchiveResponse(t, res); got["resultUrl"] != "https://cdn.example/generic.png" {
				t.Fatalf("generic result did not arrive: %#v", got)
			}
		})
	}
}
