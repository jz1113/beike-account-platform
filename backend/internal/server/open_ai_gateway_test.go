package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestAcceptedAiTaskWriteFailure(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "receipt.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const secret = "test-secret-receipt-recording-123456"
	srv := New(st, secret, "")
	var submissions atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			// 图片和视频可能先调用对话接口增强提示词，仅统计原始生成请求。
			isChat := strings.HasSuffix(r.URL.Path, "/chat/completions")
			var payload struct{ Model string }
			if isChat && json.NewDecoder(r.Body).Decode(&payload) != nil {
				http.Error(w, "无效测试请求", http.StatusBadRequest)
				return
			}
			if !isChat || payload.Model == "fixture-chat" {
				submissions.Add(1)
			}
			io.WriteString(w, `{"id":"fixture-receipt","task_id":"fixture-receipt","choices":[{"message":{"content":"fixture"}}]}`)
			return
		}
		io.WriteString(w, `{"status":"SUCCEEDED","url":"https://example.invalid/fixture.png"}`)
	}))
	defer upstream.Close()
	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name: "测试站点", BaseURL: upstream.URL, APIKey: "fixture-provider",
		ProtocolMode: "openai_relay", AllowAnyModel: true, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	key := model.TechApiKey{Name: "测试调用方", AppSecret: "fixture-inbound", Direction: "inbound", Enabled: true}
	if err := st.SaveTechApiKey(key); err != nil {
		t.Fatal(err)
	}
	caller, err := st.FindActiveInboundKey(key.AppSecret)
	if err != nil || caller == nil {
		t.Fatalf("读取测试调用方：%v", err)
	}
	admin, err := st.CreateUser(model.User{Username: "receipt-admin", Role: "admin", Status: 1}, "fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	adminToken := makeAuthToken(t, secret, admin)
	task := model.AiTask{
		TaskID: "poll-write-failure", Modality: "image", SiteID: siteID, Status: "RUNNING",
		UpstreamTaskID: "fixture-receipt", PollURL: upstream.URL + "/poll", OwnerSubject: fmt.Sprintf("key:%d", caller.ID),
	}
	if err := st.SaveAiTask(task); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER reject_ai_task BEFORE INSERT ON ai_tasks BEGIN SELECT RAISE(FAIL, 'fixture-write-error'); END"); err != nil {
		t.Fatal(err)
	}
	handler := srv.Handler()
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct{ modality, modelID, route string }{
		{"chat", "fixture-chat", "chat/completions"},
		{"image", "gpt-image-1", "images/generations"},
		{"video", "seedance-2.5", "videos/generations"},
	} {
		body := fmt.Sprintf(`{"modality":%q,"model":%q,"prompt":"fixture","siteId":%d}`, tc.modality, tc.modelID, siteID)
		for _, endpoint := range []struct{ path, token string }{
			{"/api/open/v1/" + tc.route, key.AppSecret}, {"/api/tech/ai/invoke", adminToken},
		} {
			before := submissions.Load()
			w := request(http.MethodPost, endpoint.path, body, endpoint.token)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "勿重复提交") || !strings.Contains(w.Body.String(), "fixture-receipt") || submissions.Load() != before+1 {
				t.Fatalf("%s %s：状态 %d，供应商调用次数 %d，响应 %s", endpoint.path, tc.modality, w.Code, submissions.Load()-before, w.Body.String())
			}
		}
	}
	for _, endpoint := range []struct{ path, token string }{
		{"/api/open/v1/tasks/", key.AppSecret}, {"/api/tech/ai/tasks/", adminToken},
	} {
		w := request(http.MethodGet, endpoint.path+task.TaskID, "", endpoint.token)
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), task.TaskID) {
			t.Fatalf("%s：状态 %d，响应 %s", endpoint.path, w.Code, w.Body.String())
		}
	}
	saved, err := st.GetAiTask(task.TaskID)
	if err != nil || saved == nil || saved.Status != "RUNNING" || saved.PollCount != 0 {
		t.Fatalf("未持久化的轮询改变了任务：%+v，%v", saved, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_ai_task"); err != nil {
		t.Fatal(err)
	}
	w := request(http.MethodGet, "/api/open/v1/tasks/"+task.TaskID, "", key.AppSecret)
	saved, err = st.GetAiTask(task.TaskID)
	if w.Code != http.StatusOK || err != nil || saved == nil || saved.Status != "SUCCEEDED" || saved.OwnerSubject != task.OwnerSubject || submissions.Load() != 6 {
		t.Fatalf("恢复存储后原任务核对失败：状态 %d，记录 %+v，错误 %v", w.Code, saved, err)
	}
}

func TestOpenTaskOwnership(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	createKey := func(token string) *model.TechApiKey {
		t.Helper()
		key := model.TechApiKey{Name: "公共显示名", AppSecret: token, Direction: "inbound", Enabled: true}
		if err := st.SaveTechApiKey(key); err != nil {
			t.Fatal(err)
		}
		saved, err := st.FindActiveInboundKey(token)
		if err != nil || saved == nil {
			t.Fatalf("未找到合成调用方：%v", err)
		}
		return saved
	}
	owner, other := createKey("test-ownership-a"), createKey("test-ownership-b")
	task := model.AiTask{TaskID: "ownership-test", Status: "SUCCEEDED", CreatedBy: "APIKey:" + owner.Name, OwnerSubject: fmt.Sprintf("key:%d", owner.ID)}
	if err := st.SaveAiTask(task); err != nil {
		t.Fatal(err)
	}
	legacy := model.AiTask{TaskID: "legacy-ownership", Status: "SUCCEEDED", CreatedBy: task.CreatedBy}
	if err := st.SaveAiTask(legacy); err != nil {
		t.Fatal(err)
	}

	handler := srv.Handler()
	check := func(token, taskID string, expected int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/open/v1/tasks/"+taskID, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("任务 %s：得到 %d，预期 %d", taskID, w.Code, expected)
		}
	}
	check(owner.AppSecret, task.TaskID, 200)
	check(other.AppSecret, task.TaskID, 403)
	owner.Name = "新名称"
	if err := st.SaveTechApiKey(*owner); err != nil {
		t.Fatal(err)
	}
	check(owner.AppSecret, task.TaskID, 200)
	check(owner.AppSecret, legacy.TaskID, 403)
	admin, err := st.CreateUser(model.User{Username: "test_open_admin", Nickname: "管理员", Role: "admin", Status: 1}, "test-password-ownership")
	if err != nil {
		t.Fatal(err)
	}
	check(makeAuthToken(t, secret, admin), legacy.TaskID, 200)
}

func TestHandleProbeAiSitePreservesMiniMaxH3Diagnostic(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "probe_h3.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const secret = "test-secret-probe-h3-123456"
	srv := New(st, secret, "")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			io.WriteString(w, `{"status":"ok","model":"MiniMax-H3-Image","gpu":"NVIDIA RTX PRO 6000"}`)
		case "/loras":
			io.WriteString(w, `{"lora_root":"/root/autodl-tmp/loras","active_lora":"","loras":[{"alias":"character_swap","filename":"character_swap.safetensors","size_mb":120,"is_active":false}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MiniMax-H3 自建推理",
		BaseURL:         upstream.URL,
		ProtocolMode:    "minimax_h3",
		SupportedModels: []string{"minimax-h3-image"},
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := st.CreateUser(model.User{Username: "probe_h3_admin", Nickname: "管理员", Role: "admin", Status: 1}, "test-password-probe")
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)

	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/tech/ai/sites/%d/probe", siteID), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("探测接口返回异常状态码 %d: %s", rec.Code, rec.Body.String())
	}

	var parsed struct {
		Success bool `json:"success"`
		Data    struct {
			Status           string   `json:"status"`
			Message          string   `json:"message"`
			DiscoveredModels []string `json:"discoveredModels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("解析探测响应失败: %v", err)
	}
	if parsed.Data.Status != "ok" {
		t.Fatalf("期望 status=ok，实际=%s msg=%s", parsed.Data.Status, parsed.Data.Message)
	}
	if !strings.Contains(parsed.Data.Message, "NVIDIA RTX PRO 6000") || !strings.Contains(parsed.Data.Message, "character_swap") {
		t.Fatalf("期望保留 GPU 与 LoRA 诊断信息，实际 msg=%q", parsed.Data.Message)
	}
}

func TestOpenGatewayZeroQuotaStrictSelfHostIsolation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "quota_iso.db"), DataDir: dir})
	if err != nil {
		t.Fatalf("init store failed: %v", err)
	}
	defer st.Close()

	const secret = "test-jwt-secret-quota-iso"
	srv := New(st, secret, "")
	bridge := NewYuntuBridge(srv)
	ctx := t.Context()
	rt, err := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
		DataDir:        filepath.Join(dir, "yuntu"),
		ProjectRoot:    filepath.Join("..", "..", "..", "creator"),
		RelaySecretKey: "test-relay-secret-iso",
		Enterprise:     bridge,
		Production:     false,
	})
	if err != nil {
		t.Fatalf("init embedded runtime failed: %v", err)
	}
	defer rt.Shutdown(context.Background())
	bridge.SetRuntime(rt)
	srv.SetYuntuHook(bridge)

	var paidHits atomic.Int32
	paidUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paidHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"paid-task","status":"SUCCEEDED","data":[{"url":"https://example.invalid/paid.png"}]}`)
	}))
	defer paidUpstream.Close()

	selfHostUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = io.WriteString(w, `{"status":"ok","model":"minimax-h3-image"}`)
		case "/v1/images/generations":
			_, _ = io.WriteString(w, `{"task_id":"selfhost-ok"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer selfHostUpstream.Close()

	_, err = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "商业付费站", BaseURL: paidUpstream.URL, APIKey: "sk-paid",
		ProtocolMode: "openai_relay", SupportedModels: []string{"minimax-h3-image"}, Priority: 100, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	selfHostID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name: "自建免费站", BaseURL: selfHostUpstream.URL, APIKey: "none",
		ProtocolMode: "minimax_h3", SupportedModels: []string{"minimax-h3-image"}, Priority: 150, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	op := mustCreateTestUser(t, st, model.User{
		Username: "zero_quota_user", Nickname: "零额度用户", Role: "biz_uploader",
		DeptCode: "jd", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"},
		YuntuEnabled: true, AiQuotaMicros: 0,
	}, "Pass123456")
	if err := bridge.SyncUserQuota(ctx, op); err != nil {
		t.Fatalf("sync user quota failed: %v", err)
	}
	tok := makeAuthToken(t, secret, op)
	h := srv.Handler()

	// 1. 当 0 额度用户通过 excludeSiteIds 排除自建站点时，必须返回 402 阻断，绝不能穿透到商业付费站
	bodyExcluded := fmt.Sprintf(`{"model":"minimax-h3-image","prompt":"test","projectKey":"jd_graphic","excludeSiteIds":[%d]}`, selfHostID)
	rec := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/images/generations", tok, json.RawMessage(bodyExcluded))
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("0 额度排除自建站后应返回 402，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	if paidHits.Load() != 0 {
		t.Fatalf("商业付费站不应收到任何请求，实际=%d", paidHits.Load())
	}

	// 2. 不排除自建站时正常走自建站，同样不触发商业付费站
	bodyAllowed := `{"model":"minimax-h3-image","prompt":"test","projectKey":"jd_graphic"}`
	recOK := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/images/generations", tok, json.RawMessage(bodyAllowed))
	if recOK.Code != http.StatusOK {
		t.Fatalf("0 额度走连通自建站应放行，实际=%d body=%s", recOK.Code, recOK.Body.String())
	}
	if paidHits.Load() != 0 {
		t.Fatalf("0 额度命中自建站时商业站不应被调用，实际=%d", paidHits.Load())
	}
}

func TestOpenGatewayInboundKeyProjectScoping(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	h := srv.Handler()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat-ok","choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer upstream.Close()
	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name: "OpenChatSite", BaseURL: upstream.URL, APIKey: "sk-chat",
		ProtocolMode: "openai_relay", AllowAnyModel: true, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	singleKeySecret := "inbound-single-jd-key"
	if err := st.SaveTechApiKey(model.TechApiKey{
		Name: "京东图文专用Key", Direction: "inbound", ScopeType: "project",
		ProjectKeys: []string{"jd_graphic"}, AppSecret: singleKeySecret, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	multiKeySecret := "inbound-multi-key"
	if err := st.SaveTechApiKey(model.TechApiKey{
		Name: "双项目Key", Direction: "inbound", ScopeType: "project",
		ProjectKeys: []string{"jd_graphic", "jd_video"}, AppSecret: multiKeySecret, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 越权指定未授权的 projectKey 必须被 403 拦截
	recCross := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", singleKeySecret, map[string]any{
		"model": "gpt-4o", "prompt": "hi", "projectKey": "meituan_novel",
	})
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("单项目 APIKey 越权访问其他项目应返回 403，实际=%d body=%s", recCross.Code, recCross.Body.String())
	}

	// 2. 多项目 APIKey 未显式指定或传 global 必须被 403 拦截
	for _, pk := range []string{"", "global"} {
		recAmb := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", multiKeySecret, map[string]any{
			"model": "gpt-4o", "prompt": "hi", "projectKey": pk,
		})
		if recAmb.Code != http.StatusForbidden {
			t.Fatalf("多项目 APIKey 传 projectKey=%q 应返回 403，实际=%d body=%s", pk, recAmb.Code, recAmb.Body.String())
		}
	}

	// 3. 单项目 APIKey 省略 projectKey 时自动收敛为唯一授权项目并放行
	recAuto := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", singleKeySecret, map[string]any{
		"model": "gpt-4o", "prompt": "hi",
	})
	if recAuto.Code != http.StatusOK {
		t.Fatalf("单项目 APIKey 空传 projectKey 应自动收敛放行，实际=%d body=%s", recAuto.Code, recAuto.Body.String())
	}

	// 4. 关闭目标项目的 AI 开关后，即使在授权范围内也必须返回 403 拦截
	if _, err := st.UpdateProjectAiConfig("jd_graphic", false, []string{"chat"}, "停用", "admin"); err != nil {
		t.Fatalf("停用项目 AI 开关失败: %v", err)
	}
	recDisabled := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", singleKeySecret, map[string]any{
		"model": "gpt-4o", "prompt": "hi", "projectKey": "jd_graphic",
	})
	if recDisabled.Code != http.StatusForbidden {
		t.Fatalf("目标项目已停用 AI 服务时应返回 403，实际=%d body=%s", recDisabled.Code, recDisabled.Body.String())
	}
}
