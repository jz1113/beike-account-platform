package relay

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
)

type catalogProbeTransport func(*http.Request) (*http.Response, error)

func (transport catalogProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestMediaBindingProbeRequiresAuthenticatedModelDirectory(t *testing.T) {
	for _, tc := range []struct {
		name, base, proto, path, model, body string
		status                               int
		want                                 string
	}{
		{"千问创作", "https://maas.qianwenaiapi.com", "dashscope", "/compatible-mode/v1/models", "qwen-image-3.0", `{"data":[{"id":"qwen-image-3.0"}]}`, 200, ""},
		{"阿里百炼", "https://dashscope.aliyuncs.com", "dashscope", "/compatible-mode/v1/models", "other", `{"data":[{"id":"qwen"}]}`, 200, "其中没有"},
		{"秘塔", "https://metaso.cn", "openai", "/api/openai/v1/models", "MiniMax-H3-Image", `{"data":[{"id":"minimax-h3-image"}]}`, 200, ""},
		{"模力", "https://api.moark.com", "openai", "/v1/models", "MiniMax-H3", `{"data":[{"id":"MiniMax-H3"}]}`, 200, ""},
		{"无效地址", "https://api.moark.com", "openai", "/v1/models", "m", "", 404, "HTTP 404"},
		{"限流", "https://api.moark.com", "openai", "/v1/models", "m", "", 429, "HTTP 429"},
		{"密钥无权", "https://api.moark.com", "openai", "/v1/models", "m", "", 403, "鉴权失败"},
		{"伪成功", "https://api.moark.com", "openai", "/v1/models", "m", `{"success":false,"data":[{"id":"m"}]}`, 200, "有效模型目录"},
		{"HTML", "https://api.moark.com", "openai", "/v1/models", "m", "<html>sign in</html>", 200, "有效模型目录"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.String() != tc.base+tc.path || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Request: req}, nil
			})}
			err := runModalProbe(t.Context(), client, tc.base, "fixture", tc.proto, ChannelModelBinding{Modality: "image", UpstreamModelID: tc.model})
			if calls != 1 || tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("unexpected result %v (%d calls)", err, calls)
			}
			if err != nil && errors.As(err, new(inconclusiveBindingProbe)) != (tc.status != 403) {
				t.Fatalf("wrong verification outcome %v", err)
			}
		})
	}
}

func TestFalPublicCatalogCannotVerifyQueueCredentials(t *testing.T) {
	client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("direct queue key must not be sent to a public model directory: %s", req.URL)
		return nil, nil
	})}
	err := runModalProbe(t.Context(), client, "https://queue.fal.run", "fixture", "fal",
		ChannelModelBinding{Modality: "image", UpstreamModelID: "minimax-h3-image"})
	if !errors.As(err, new(inconclusiveBindingProbe)) {
		t.Fatalf("expected unverified, got %v", err)
	}
}

func TestQianwenCreateDiscoveryAndBindingProbe(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != base+"/api/v1/account/credits/balance" || req.Header.Get("Authorization") != "Bearer fixture" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"available_points":498,"used_points":2}`)),
			Request:    req,
		}, nil
	})}

	models, err := fetchUpstreamChannelModels(t.Context(), client, "dashscope", base, "fixture")
	if err != nil || len(models) != 4 {
		t.Fatalf("expected 4 official qianwen create models, got len=%d err=%v", len(models), err)
	}
	for _, tc := range []struct {
		id       string
		modality string
	}{
		{"qwen-image-3.0", "image"},
		{"qwen-image-3.0-pro", "image"},
		{"wan3.0-video", "video"},
		{"wan3.0-video-prime", "video"},
	} {
		if err := runModalProbe(t.Context(), client, base, "fixture", "dashscope", ChannelModelBinding{Modality: tc.modality, UpstreamModelID: tc.id}); err != nil {
			t.Fatalf("expected %s to verify cleanly, got %v", tc.id, err)
		}
	}

	avail := 498.0
	outcome := qianwenCreateBalanceOutcome(gateway.QianwenCreateBalance{AvailablePoints: &avail, UsedPoints: 2})
	if outcome.BalanceRaw != 498 || outcome.BalanceCNYCents != 4980 || outcome.UsedRaw != 2 || !strings.Contains(outcome.Message, "剩余 498 积分 · 已耗 2 积分") {
		t.Fatalf("unexpected qianwen create balance outcome: %+v", outcome)
	}
	unlimited := qianwenCreateBalanceOutcome(gateway.QianwenCreateBalance{AvailablePoints: nil, UsedPoints: 1.5})
	if !unlimited.UnlimitedToken || unlimited.Message != "剩余 不限积分 · 已耗 1.5 积分" {
		t.Fatalf("unexpected unlimited outcome: %+v", unlimited)
	}

	// 自定义生成端点在千问创作下同样无法通过默认目录验证，需在 IsQianwenCreateBase 之前拦截。
	overrideCalls := 0
	overrideClient := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		overrideCalls++
		return nil, errors.New("should not call upstream")
	})}
	if err := runModalProbe(t.Context(), overrideClient, base, "fixture", "dashscope", ChannelModelBinding{
		Modality: "image", UpstreamModelID: "qwen-image-3.0", EndpointOverride: "/api/v1/custom",
	}); !errors.As(err, new(inconclusiveBindingProbe)) || overrideCalls != 0 {
		t.Fatalf("expected inconclusive without upstream call for EndpointOverride, got err=%v calls=%d", err, overrideCalls)
	}
}

func TestQianwenCreateQuotaModeRespectsNoneAndUsageOnly(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	calls := 0
	client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"available_points":10,"used_points":1}`)), Request: req}, nil
	})}
	for _, mode := range []string{"none", "usage_only"} {
		_, err := probeChannelBalance(t.Context(), relayStore{}, config.Config{}, client, "_probe", ChannelBalanceProbeInput{
			BaseURL: base, BalanceQueryMode: mode, APIKeys: []string{"fixture"},
		})
		if err == nil || !strings.Contains(err.Error(), "无需请求上游余额接口") {
			t.Fatalf("mode %s should skip Qianwen Create balance request, got err=%v", mode, err)
		}
	}
	if calls != 0 {
		t.Fatalf("expected 0 upstream balance calls for none/usage_only, got %d", calls)
	}
}

func TestQianwenCreateBatchVerifyDoesNotDuplicateBalanceProbe(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := "https://open-api-create.qianwen.com"
	ch, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name: "千问创作测试", Protocol: "dashscope", BaseURL: base, APIKeys: []string{"fixture-key"}, BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ model, modality string }{
		{"qwen-image-3.0", "image"},
		{"wan3.0-video", "video"},
	} {
		if _, err := UpsertChannelBinding(t.Context(), db, cfg.Root, ch.ID, UpsertBindingInput{
			CanonicalModelID: item.model, UpstreamModelID: item.model, Modality: item.modality,
		}); err != nil {
			t.Fatal(err)
		}
	}

	calls := 0
	client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"available_points":250,"used_points":10}`)),
			Request:    req,
		}, nil
	})}
	checked, passed, _, err := VerifyChannelBindingsBatch(t.Context(), db, cfg, client, ch.ID)
	if err != nil || checked != 2 || passed != 2 {
		t.Fatalf("batch verify failed: checked=%d passed=%d err=%v", checked, passed, err)
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 balance probe call during batch verify, got %d", calls)
	}
	updated, err := GetChannelByID(t.Context(), db, cfg, ch.ID)
	if err != nil || updated.BalanceRaw != 250 || updated.BalanceCNYCents != 2500 {
		t.Fatalf("expected cached balance to be saved without extra probe, got %+v err=%v", updated, err)
	}
}
