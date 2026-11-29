package assistant

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func TestPlatformTurnHoldsBeforeDispatchAndReservesWireTokenLimit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AZHUO_DATA_DIR", dir)
	t.Cleanup(FlushTelemetry)
	ctx := t.Context()
	path := filepath.Join(dir, "assistant.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Root: "../../../..", DatabaseURL: "file:" + path, DatabasePath: path,
		RelaySecretKey: "用于助手计费测试的渠道密钥材料",
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const userID, workspace, model = "assistant-test-user", "assistant-test-workspace", "gpt-6-luna"
	if _, err := dbrelay.SyncEnterpriseAccount(ctx, db, userID, "assistant@example.test", "助手用户", workspace,
		"assistant-test-key", "fixture-hash", "fixture", true, 100_000_000); err != nil {
		t.Fatal(err)
	}
	channel, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{
		Name: "测试渠道", BaseURL: "https://model.example", Protocol: "openai", APIKeys: []string{"fixture-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := relay.UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, relay.UpsertBindingInput{
		CanonicalModelID: model, UpstreamModelID: model, Modality: "multimodal", VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		effort string
		limit  int64
	}{{"low", 8192}, {"high", 16384}} {
		t.Run(tc.effort, func(t *testing.T) {
			turnID := "turn-" + tc.effort
			calls := 0
			var reserved int64
			ctx := httpx.WithWorkspace(httpx.WithUserID(t.Context(), userID), workspace)
			ctx = gateway.WithModelHTTP(ctx, &http.Client{Transport: canvasTestTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				var body struct {
					MaxOutputTokens int64 `json:"max_output_tokens"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.MaxOutputTokens != tc.limit {
					t.Errorf("发送的 Token 上限 = %d，预期 %d，错误 = %v", body.MaxOutputTokens, tc.limit, err)
				}
				var snapshot, outcome string
				if err := db.QueryRow(`SELECT r."reservedMicros",r."priceSnapshotJson",i."outcome"
					FROM "Reservation" r JOIN "RelaySettlementIntent" i ON r."id"=i."reservationId"
					WHERE r."submissionId"=?`, turnID).Scan(&reserved, &snapshot, &outcome); err != nil {
					return nil, fmt.Errorf("上游调用前读取在途预扣：%w", err)
				}
				var price relaydomain.ModelPrice
				if err := json.Unmarshal([]byte(snapshot), &price); err != nil || price.Billing != "token" || price.ModelID != model || outcome != "awaiting" {
					t.Errorf("价格快照 = %+v，在途状态 = %q，错误 = %v", price, outcome, err)
				}
				want := relaydomain.CalculateUsagePointsMicros(price, 1, 8192, tc.limit)
				if reserved <= 0 || reserved != want {
					t.Errorf("实际预扣 = %d，预期 %d", reserved, want)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
					Body: io.NopCloser(strings.NewReader(responsesTestText("完成")))}, nil
			})})
			body := fmt.Sprintf(`{"threadId":%q,"turnId":%q,"model":%q,"reasoningEffort":%q,"messages":[{"role":"user","content":"请简要回答"}]}`, turnID, turnID, model, tc.effort)
			response := httptest.NewRecorder()
			StartTurn(cfg).ServeHTTP(response, httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/assistant/turn/start", strings.NewReader(body)))
			if calls != 1 || response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "turn/completed") {
				t.Fatalf("上游调用 %d 次，响应 %d %s", calls, response.Code, response.Body.String())
			}
			var status string
			var charged int64
			err := db.QueryRow(`SELECT "status","settledMicros" FROM "Reservation" WHERE "submissionId"=?`, turnID).Scan(&status, &charged)
			if err != nil || status != "settled" || charged != reserved {
				t.Fatalf("结算状态 = %s，预扣 = %d，实收 = %d，错误 = %v", status, reserved, charged, err)
			}
		})
	}
}
