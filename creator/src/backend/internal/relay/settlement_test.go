package relay

import (
	requestcontext "beike.local/cloud/src/backend/internal/common/context"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestChannelCostsAccumulateBelowOneCent(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		cost                     float64
		wantCents, wantRemainder int64
	}{
		{"below half cent", 0.004, 99, 2000},
		{"above half cent", 0.006, 99, 8000},
		{"exact cents", 0.01, 97, 0},
		{"exhausted balance", 0.6, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setupRelayTestDB(t)
			ctx := context.Background()
			db, err := database.OpenRequired(cfg.SQLiteFile())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			initialCents := int64(100)
			channel, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{Name: "precision", Protocol: "openai", BillingCurrency: "CNY", BaseURL: "https://relay.example", APIKeys: []string{"dummy"}, BalanceCNYCents: &initialCents})
			if err != nil {
				t.Fatal(err)
			}
			uid := seedTestUser(t, cfg, "precision@test.local")
			_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 100, PaidCents: 1000})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := BindUserKey(ctx, db, uid, "precision@test.local", rawKey); err != nil {
				t.Fatal(err)
			}
			if _, err := UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, UpsertBindingInput{CanonicalModelID: "gpt-6-luna", Modality: "multimodal", VerifiedStatus: "passed"}); err != nil {
				t.Fatal(err)
			}
			for i := range 3 {
				route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{UserID: uid, Modality: "multimodal", RawModel: "gpt-6-luna", SubmissionID: fmt.Sprintf("precision-%d", i)})
				if err != nil {
					t.Fatal(err)
				}
				settlement := relaydomain.Settlement{Success: true, PromptTokens: 100, CompletionTokens: 100, RawUpstreamCost: tc.cost, RawCurrency: "CNY"}
				if err := SettleCall(ctx, cfg, route, settlement); err != nil {
					t.Fatal(err)
				}
				if err := SettleCall(ctx, cfg, route, settlement); err != nil {
					t.Fatal(err)
				}
			}
			var cents int64
			if err := db.QueryRow(`SELECT "balanceCnyCents" FROM "RelayChannel" WHERE "id"=?`, channel.ID).Scan(&cents); err != nil {
				t.Fatal(err)
			}
			if cents != tc.wantCents {
				t.Fatalf("balance=%d cents, want %d", cents, tc.wantCents)
			}
			var remainder, count int64
			if err := db.QueryRow(`SELECT "balanceCostRemainderMicros" FROM "RelayChannel" WHERE "id"=?`, channel.ID).Scan(&remainder); err != nil {
				t.Fatal(err)
			}
			if remainder != tc.wantRemainder {
				t.Fatalf("remainder=%d, want %d", remainder, tc.wantRemainder)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayLog" WHERE "channelId"=?`, channel.ID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 3 {
				t.Fatalf("duplicate settlement created %d logs", count)
			}
			if tc.wantRemainder > 0 {
				edit := UpsertChannelInput{Name: "renamed", BaseURL: "https://relay.example"}
				if _, err := SaveChannel(ctx, db, cfg, channel.ID, edit); err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest("POST", "/recharge", strings.NewReader(`{"amountYuan":1}`))
				r.SetPathValue("id", channel.ID)
				w := httptest.NewRecorder()
				AdminChannelRecharge(cfg).ServeHTTP(w, r)
				if w.Code != 200 {
					t.Fatalf("recharge failed: %s", w.Body.String())
				}
				if err := db.QueryRow(`SELECT "balanceCnyCents","balanceCostRemainderMicros" FROM "RelayChannel" WHERE "id"=?`, channel.ID).Scan(&cents, &remainder); err != nil {
					t.Fatal(err)
				}
				if cents != tc.wantCents+100 || remainder != tc.wantRemainder {
					t.Fatalf("edit or recharge lost fractional balance: %d %d", cents, remainder)
				}
				reconciledCents := int64(200)
				edit.BalanceCNYCents = &reconciledCents
				if _, err := SaveChannel(ctx, db, cfg, channel.ID, edit); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(`SELECT "balanceCostRemainderMicros" FROM "RelayChannel" WHERE "id"=?`, channel.ID).Scan(&remainder); err != nil {
					t.Fatal(err)
				}
				if remainder != 0 {
					t.Fatal("absolute balance reconciliation retained old remainder")
				}
			}
		})
	}
}

func TestPrivacySanitizedLogsAndMetadataFilters(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	chBal := int64(50000)
	channel, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "隐私脱敏渠道", Protocol: "openai", BillingCurrency: "CNY",
		BaseURL: "https://relay.privacy.test", APIKeys: []string{"sk-dummy"},
		BalanceCNYCents: &chBal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna", UpstreamModelID: "gpt-6-luna",
		Modality: "multimodal", VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}

	uid := seedTestUser(t, cfg, "privacy-user@test.local")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points: 500, PaidCents: 5000, Note: "企业隐私专线",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "privacy-user@test.local", rawKey); err != nil {
		t.Fatal(err)
	}

	reqCtx := requestcontext.WithClientIP(ctx, "203.0.113.88")
	reqCtx = requestcontext.WithRequestPath(reqCtx, "/api/assistant/turn/start?token=secret-query-param")

	route, err := ResolveRoute(reqCtx, cfg, relaydomain.RouteRequest{
		UserID:       uid,
		Modality:     "multimodal",
		RawModel:     "gpt-6-luna",
		SubmissionID: "privacy-sub-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := SettleCall(reqCtx, cfg, route, relaydomain.Settlement{
		Success:          true,
		PromptTokens:     1200,
		CompletionTokens: 350,
		RawUpstreamCost:  0.02,
		RawCurrency:      "CNY",
		Usage: map[string]any{
			"prompt":            "机密提示词绝不能落库",
			"image":             "data:image/png;base64,iVBORw0KGgoAAA",
			"prompt_tokens":     1200,
			"completion_tokens": 350,
		},
	}); err != nil {
		t.Fatal(err)
	}

	var storedUsage, endpoint, clientIP string
	var pTok, cTok int64
	if err := db.QueryRowContext(ctx, `
		SELECT "usageJson", "endpoint", "clientIp", "promptTokens", "completionTokens"
		FROM "RelayLog" WHERE "channelId" = ?
	`, channel.ID).Scan(&storedUsage, &endpoint, &clientIP, &pTok, &cTok); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedUsage, "机密提示词") || strings.Contains(storedUsage, "base64") {
		t.Fatalf("usageJson leaked user payload: %s", storedUsage)
	}
	if endpoint != "/api/assistant/turn/start" || clientIP != "203.0.113.88" || pTok != 1200 || cTok != 350 {
		t.Fatalf("unexpected log metadata: endpoint=%q clientIP=%q tokens=%d/%d", endpoint, clientIP, pTok, cTok)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/logs?tokenName=企业隐私专线&source=creator&startAt=2020-01-01&endAt=2099-12-31&limit=20&offset=0", nil)
	rr := httptest.NewRecorder()
	AdminLogsList(cfg).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("AdminLogsList failed: %d %s", rr.Code, rr.Body.String())
	}
	var payload struct {
		Success bool `json:"success"`
		Total   int  `json:"total"`
		Summary struct {
			TotalCount          int     `json:"totalCount"`
			SuccessCount        int     `json:"successCount"`
			RefundedCount       int     `json:"refundedCount"`
			ReservedCount       int     `json:"reservedCount"`
			SelfHostedFreeCount int     `json:"selfHostedFreeCount"`
			SettledPoints       float64 `json:"settledPoints"`
		} `json:"summary"`
		Logs []struct {
			Endpoint         string `json:"endpoint"`
			ClientIP         string `json:"clientIp"`
			UserNickname     string `json:"userNickname"`
			PromptTokens     int64  `json:"promptTokens"`
			CompletionTokens int64  `json:"completionTokens"`
			KeyNote          string `json:"keyNote"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil || !payload.Success || payload.Total != 1 || len(payload.Logs) != 1 {
		t.Fatalf("unexpected AdminLogsList response: %s", rr.Body.String())
	}
	if payload.Summary.TotalCount != 1 || payload.Summary.SuccessCount != 1 {
		t.Fatalf("unexpected AdminLogsList summary: %+v", payload.Summary)
	}
	if payload.Logs[0].Endpoint != "/api/assistant/turn/start" || payload.Logs[0].ClientIP != "203.0.113.88" || payload.Logs[0].PromptTokens != 1200 {
		t.Fatalf("unexpected log row fields: %+v", payload.Logs[0])
	}

	emptyReq := httptest.NewRequest(http.MethodGet, "/api/admin/logs?source=jd_graphic", nil)
	emptyRR := httptest.NewRecorder()
	AdminLogsList(cfg).ServeHTTP(emptyRR, emptyReq)
	if emptyRR.Code != http.StatusOK {
		t.Fatalf("AdminLogsList(source=jd_graphic) failed: %d %s", emptyRR.Code, emptyRR.Body.String())
	}
	var emptyPayload struct {
		Success bool `json:"success"`
		Total   int  `json:"total"`
	}
	if err := json.Unmarshal(emptyRR.Body.Bytes(), &emptyPayload); err != nil || !emptyPayload.Success || emptyPayload.Total != 0 {
		t.Fatalf("expected 0 jd_graphic logs, got: %s", emptyRR.Body.String())
	}
}

func TestSettlementExtractsCamelCaseNestedAndTotalTokens(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	chBal := int64(50000)
	channel, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "多模态计费测试渠道", Protocol: "openai", BillingCurrency: "CNY",
		BaseURL: "https://relay.tokens.test", APIKeys: []string{"sk-dummy"},
		BalanceCNYCents: &chBal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna", UpstreamModelID: "gpt-6-luna",
		Modality: "multimodal", VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}

	uid := seedTestUser(t, cfg, "token-user@test.local")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points: 500, PaidCents: 5000, Note: "Token核算测试",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "token-user@test.local", rawKey); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		subID     string
		usage     map[string]any
		wantIn    int64
		wantOut   int64
		wantPts   int64
		wantUnits float64
	}{
		{
			name:  "camelCase NormalizeUsage envelope",
			subID: "tok-sub-1",
			usage: map[string]any{
				"usage": map[string]any{
					"promptTokens":     float64(1500),
					"completionTokens": float64(500),
					"totalTokens":      float64(2000),
				},
			},
			wantIn:    1500,
			wantOut:   500,
			wantPts:   240_000, // 1500/1e6*80 + 500/1e6*240 = 0.24 积分
			wantUnits: 0,
		},
		{
			name:  "gemini usageMetadata with thoughts",
			subID: "tok-sub-2",
			usage: map[string]any{
				"usageMetadata": map[string]any{
					"promptTokenCount":     float64(1000),
					"candidatesTokenCount": float64(200),
					"thoughtsTokenCount":   float64(300),
					"totalTokenCount":      float64(1500),
				},
			},
			wantIn:    1000,
			wantOut:   500,
			wantPts:   200_000, // 1000/1e6*80 + 500/1e6*240 = 0.20 积分
			wantUnits: 0,
		},
		{
			name:  "total tokens only fallback",
			subID: "tok-sub-3",
			usage: map[string]any{
				"usage": map[string]any{
					"total_tokens": float64(1000),
				},
			},
			wantIn:    0,
			wantOut:   1000,
			wantPts:   240_000, // 1000 * outPrice 240/1e6 = 0.24 积分
			wantUnits: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reqCtx := requestcontext.WithClientIP(ctx, "198.51.100.12")
			reqCtx = requestcontext.WithRequestPath(reqCtx, "/api/generate/canvas-text")
			route, err := ResolveRoute(reqCtx, cfg, relaydomain.RouteRequest{
				UserID:       uid,
				Modality:     "multimodal",
				RawModel:     "gpt-6-luna",
				SubmissionID: tc.subID,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := SettleCall(reqCtx, cfg, route, relaydomain.Settlement{
				Success:     true,
				ActualUnits: 1,
				Usage:       tc.usage,
			}); err != nil {
				t.Fatal(err)
			}

			var pTok, cTok, ptsMicros int64
			var units float64
			if err := db.QueryRow(`
				SELECT "promptTokens", "completionTokens", "units", "pointsMicros"
				FROM "RelayLog"
				WHERE "userId" = ? AND "status" = 'success' AND "endpoint" = '/api/generate/canvas-text'
				ORDER BY "rowid" DESC LIMIT 1
			`, uid).Scan(&pTok, &cTok, &units, &ptsMicros); err != nil {
				t.Fatal(err)
			}
			if pTok != tc.wantIn || cTok != tc.wantOut || units != tc.wantUnits || ptsMicros != tc.wantPts {
				t.Fatalf("got (in=%d, out=%d, units=%v, pts=%d), want (in=%d, out=%d, units=%v, pts=%d)",
					pTok, cTok, units, ptsMicros, tc.wantIn, tc.wantOut, tc.wantUnits, tc.wantPts)
			}
		})
	}
}
