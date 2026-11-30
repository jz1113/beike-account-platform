package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDailyReportDispatchAndIdempotency(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	if err := st.EnsureDailyReportConfigs(); err != nil {
		t.Fatalf("EnsureDailyReportConfigs failed: %v", err)
	}

	var sentBodies []string
	srv.dailyReportHTTPClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			sentBodies = append(sentBodies, string(raw))
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"errcode":0,"errmsg":"ok"}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	// 验证非平台管理员无法读取或修改日报配置
	h := srv.Handler()
	nonAdmin, err := st.CreateUser(model.User{
		Username: "supplier_demo",
		Nickname: "普通专员",
		Role:     "biz_uploader",
		BizLine:  "quark_account",
		Status:   1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("create nonAdmin user failed: %v", err)
	}
	reqDenied := httptest.NewRequest(http.MethodGet, "/api/tech/daily-reports", nil)
	reqDenied.Header.Set("Authorization", "Bearer "+makeAuthToken(t, secret, nonAdmin))
	recDenied := httptest.NewRecorder()
	h.ServeHTTP(recDenied, reqDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", recDenied.Code)
	}

	// 验证平台管理员可通过 HTTP PUT 保存企微配置并触发测试推送
	adminUser := &model.User{
		ID:           1,
		Username:     "admin",
		Role:         "admin",
		BizLine:      "all",
		TokenVersion: 0,
	}
	adminToken := makeAuthToken(t, secret, adminUser)

	saveBody, _ := json.Marshal(map[string]any{
		"enabled":     true,
		"channelType": "wecom",
		"webhookUrl":  "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=testwebhookkey1234",
		"deadline":    "18:00",
		"skipWeekend": false,
	})
	reqSave := httptest.NewRequest(http.MethodPut, "/api/tech/daily-reports/quark_account", bytes.NewReader(saveBody))
	reqSave.Header.Set("Authorization", "Bearer "+adminToken)
	reqSave.Header.Set("Content-Type", "application/json")
	recSave := httptest.NewRecorder()
	h.ServeHTTP(recSave, reqSave)
	if recSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving daily report, got %d body=%s", recSave.Code, recSave.Body.String())
	}

	cfg, err := st.GetDailyReportConfig("quark_account")
	if err != nil || !cfg.Enabled {
		t.Fatalf("expected enabled config, got cfg=%+v err=%v", cfg, err)
	}

	beforeDeadline := time.Date(2026, 11, 28, 17, 30, 0, 0, store.ShanghaiTZ)
	atDeadline := time.Date(2026, 11, 28, 18, 0, 0, 0, store.ShanghaiTZ)

	// 1. 手动测试发送不应锁住当日正式自动推送
	if _, err := srv.dispatchDailyReport(context.Background(), *cfg, "test", "金卓", beforeDeadline); err != nil {
		t.Fatalf("test dispatch failed: %v", err)
	}
	if len(sentBodies) != 1 {
		t.Fatalf("expected 1 test webhook call, got %d", len(sentBodies))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(sentBodies[0]), &payload); err != nil || payload["msgtype"] != "markdown" {
		t.Fatalf("unexpected webhook payload: %s", sentBodies[0])
	}

	locked, _ := st.HasAutoReportSent("quark_account", "2026-11-28")
	if locked {
		t.Fatalf("test trigger must not acquire auto report lock")
	}
	cfg, err = st.GetDailyReportConfig("quark_account")
	if err != nil || cfg.LastSentDate != "2026-11-28" || cfg.LastOfficialSentDate != "" {
		t.Fatalf("测试历史不应作为正式日报成功日期：cfg=%+v err=%v", cfg, err)
	}

	// 2. 17:30 未到 18:00 截止点，不应自动推送
	srv.runDailyReportTick(context.Background(), beforeDeadline)
	if len(sentBodies) != 1 {
		t.Fatalf("should not send before deadline, got count=%d", len(sentBodies))
	}

	// 3. 18:00 到点自动推送夸克正式日报，再次轮询应幂等跳过
	srv.runDailyReportTick(context.Background(), atDeadline)
	srv.runDailyReportTick(context.Background(), atDeadline.Add(2*time.Minute))
	if len(sentBodies) != 2 {
		t.Fatalf("expected exactly 1 auto push after deadline (total=2), got %d", len(sentBodies))
	}
	if !strings.Contains(sentBodies[1], "【夸克提报日报】2026-11-28 截至 18:00") ||
		strings.Contains(sentBodies[1], "实时预览") {
		t.Fatalf("18:00 应发送夸克正式日报，实际报文：%s", sentBodies[1])
	}

	logs, err := st.ListDailyReportSends("quark_account", 10)
	if err != nil || len(logs) != 2 {
		t.Fatalf("expected 2 send logs (test + auto), got len=%d err=%v", len(logs), err)
	}
	configs, err := st.ListDailyReportConfigs()
	if err != nil {
		t.Fatalf("读取日报列表失败：%v", err)
	}
	for _, config := range configs {
		var want string
		if config.BizLine == "quark_account" {
			want = "2026-11-28"
		}
		if config.LastOfficialSentDate != want {
			t.Errorf("%s 正式日报成功日期 = %q，期望 %q", config.BizLine, config.LastOfficialSentDate, want)
		}
	}
}
