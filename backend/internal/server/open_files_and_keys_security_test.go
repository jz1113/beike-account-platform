package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestOpenAiFileRequiresAuthOrValidSignature(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	outDir := filepath.Join(st.DataDir(), "ai-outputs")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建 ai-outputs 目录失败: %v", err)
	}
	demoContent := []byte("fake-png-demo-content-12345")
	otherContent := []byte("fake-png-other-content-67890")
	if err := os.WriteFile(filepath.Join(outDir, "demo.png"), demoContent, 0o644); err != nil {
		t.Fatalf("写入 demo.png 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "other.png"), otherContent, 0o644); err != nil {
		t.Fatalf("写入 other.png 失败: %v", err)
	}

	// 1. 匿名无签名访问返回 401
	recAnon := httptest.NewRecorder()
	h.ServeHTTP(recAnon, httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil))
	if recAnon.Code != http.StatusUnauthorized {
		t.Fatalf("匿名无签名访问应返回 401，实际=%d body=%s", recAnon.Code, recAnon.Body.String())
	}

	// 2. 携带有效签名访问返回 200
	signedURL := srv.SignOpenAiFileURL("demo.png", time.Hour)
	parsedSigned, err := url.Parse(signedURL)
	if err != nil {
		t.Fatalf("解析签名 URL 失败: %v", err)
	}
	expStr := parsedSigned.Query().Get("exp")
	sigStr := parsedSigned.Query().Get("sig")
	if expStr == "" || sigStr == "" {
		t.Fatalf("签名 URL 缺少 exp 或 sig: %q", signedURL)
	}
	if !srv.verifyOpenAiFileSig("demo.png", expStr, sigStr, time.Now()) {
		t.Fatalf("有效签名应通过 verifyOpenAiFileSig 校验: %q", signedURL)
	}
	recSigned := httptest.NewRecorder()
	h.ServeHTTP(recSigned, httptest.NewRequest(http.MethodGet, signedURL, nil))
	if recSigned.Code != http.StatusOK || recSigned.Body.String() != string(demoContent) {
		t.Fatalf("有效签名访问应返回 200 且内容一致，实际=%d body=%q", recSigned.Code, recSigned.Body.String())
	}

	// 3. 篡改文件名（沿用 demo.png 的 exp/sig 访问 other.png）返回 403
	tamperedURL := fmt.Sprintf("/api/open/v1/files/other.png?exp=%s&sig=%s", url.QueryEscape(expStr), url.QueryEscape(sigStr))
	recTampered := httptest.NewRecorder()
	h.ServeHTTP(recTampered, httptest.NewRequest(http.MethodGet, tamperedURL, nil))
	if recTampered.Code != http.StatusForbidden {
		t.Fatalf("篡改文件名应返回 403，实际=%d body=%s", recTampered.Code, recTampered.Body.String())
	}

	// 4. 伪造签名返回 403
	forgedURL := fmt.Sprintf("/api/open/v1/files/demo.png?exp=%s&sig=%s", url.QueryEscape(expStr), strings.Repeat("a", 64))
	recForged := httptest.NewRecorder()
	h.ServeHTTP(recForged, httptest.NewRequest(http.MethodGet, forgedURL, nil))
	if recForged.Code != http.StatusForbidden {
		t.Fatalf("伪造签名应返回 403，实际=%d body=%s", recForged.Code, recForged.Body.String())
	}

	// 5. 过期签名（负值 TTL）返回 403
	expiredURL := srv.SignOpenAiFileURL("demo.png", -time.Minute)
	recExpired := httptest.NewRecorder()
	h.ServeHTTP(recExpired, httptest.NewRequest(http.MethodGet, expiredURL, nil))
	if recExpired.Code != http.StatusForbidden {
		t.Fatalf("过期签名应返回 403，实际=%d body=%s", recExpired.Code, recExpired.Body.String())
	}

	// 6. 环境变量 BEIKE_OPEN_FILE_SIGN_TTL_HOURS 覆盖默认 TTL
	t.Setenv("BEIKE_OPEN_FILE_SIGN_TTL_HOURS", "2")
	defaultSigned := srv.SignOpenAiFileURL("demo.png", 0)
	parsedDefault, err := url.Parse(defaultSigned)
	if err != nil {
		t.Fatalf("解析默认签名 URL 失败: %v", err)
	}
	defaultExp, err := strconv.ParseInt(parsedDefault.Query().Get("exp"), 10, 64)
	if err != nil {
		t.Fatalf("解析 exp 失败: %v", err)
	}
	diffSec := defaultExp - time.Now().Unix()
	if diffSec < 7100 || diffSec > 7300 {
		t.Fatalf("BEIKE_OPEN_FILE_SIGN_TTL_HOURS=2 时 exp 应约为 +2h，实际差值=%d 秒", diffSec)
	}

	// 7. 已登录管理端用户（Bearer JWT 与 SSO Cookie）及有效入站 API Key（Bearer / X-API-Key）均放行返回 200
	admin, err := st.CreateUser(model.User{Username: "open_file_admin", Nickname: "超管", Role: "admin", BizLine: "all", Status: 1}, "Pass123456!")
	if err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	adminTok := makeAuthToken(t, secret, admin)

	reqBearer := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+adminTok)
	recBearer := httptest.NewRecorder()
	h.ServeHTTP(recBearer, reqBearer)
	if recBearer.Code != http.StatusOK {
		t.Fatalf("已登录 Bearer JWT 访问应返回 200，实际=%d body=%s", recBearer.Code, recBearer.Body.String())
	}

	reqCookie := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqCookie.AddCookie(&http.Cookie{Name: ssoCookieName, Value: adminTok})
	recCookie := httptest.NewRecorder()
	h.ServeHTTP(recCookie, reqCookie)
	if recCookie.Code != http.StatusOK {
		t.Fatalf("已登录 SSO Cookie 访问应返回 200，实际=%d body=%s", recCookie.Code, recCookie.Body.String())
	}

	inboundSecret := "bk_live_open_file_key_1234567890"
	if err := st.SaveTechApiKey(model.TechApiKey{
		Name:      "产物下载测试Key",
		Direction: "inbound",
		ScopeType: "global",
		AppKey:    "bk_app_openfile01",
		AppSecret: inboundSecret,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("保存入站 API Key 失败: %v", err)
	}
	keyObj, err := st.FindActiveInboundKey(inboundSecret)
	if err != nil || keyObj == nil {
		t.Fatalf("查找入站 API Key 失败: %v", err)
	}

	reqAPIKeyBearer := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqAPIKeyBearer.Header.Set("Authorization", "Bearer "+inboundSecret)
	recAPIKeyBearer := httptest.NewRecorder()
	h.ServeHTTP(recAPIKeyBearer, reqAPIKeyBearer)
	if recAPIKeyBearer.Code != http.StatusOK {
		t.Fatalf("有效入站 API Key (Bearer) 访问应返回 200，实际=%d body=%s", recAPIKeyBearer.Code, recAPIKeyBearer.Body.String())
	}

	reqXAPIKey := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqXAPIKey.Header.Set("X-API-Key", inboundSecret)
	recXAPIKey := httptest.NewRecorder()
	h.ServeHTTP(recXAPIKey, reqXAPIKey)
	if recXAPIKey.Code != http.StatusOK {
		t.Fatalf("有效入站 API Key (X-API-Key) 访问应返回 200，实际=%d body=%s", recXAPIKey.Code, recXAPIKey.Body.String())
	}

	// OpenAPI 接口不再接受通过 URL 查询参数 ?token= 传递入站密钥，防止密钥泄露至访问日志
	recQueryKey := httptest.NewRecorder()
	h.ServeHTTP(recQueryKey, httptest.NewRequest(http.MethodGet, "/api/open/v1/models?token="+url.QueryEscape(inboundSecret), nil))
	if recQueryKey.Code != http.StatusUnauthorized {
		t.Fatalf("OpenAPI 接口通过 URL ?token= 传密钥应返回 401，实际=%d body=%s", recQueryKey.Code, recQueryKey.Body.String())
	}

	// 8. 任务查询返回 /api/open/v1/files/<name> 时自动附带签名，且不污染持久化字段
	task := model.AiTask{
		TaskID:       "signed-url-task-1",
		Modality:     "image",
		Status:       "SUCCEEDED",
		OwnerSubject: fmt.Sprintf("key:%d", keyObj.ID),
		ResultURLs:   []string{"/api/open/v1/files/demo.png", "https://cdn.example.com/public.png"},
	}
	if err := st.SaveAiTask(task); err != nil {
		t.Fatalf("保存 AI 任务失败: %v", err)
	}
	reqTask := httptest.NewRequest(http.MethodGet, "/api/open/v1/tasks/"+task.TaskID, nil)
	reqTask.Header.Set("Authorization", "Bearer "+inboundSecret)
	recTask := httptest.NewRecorder()
	h.ServeHTTP(recTask, reqTask)
	if recTask.Code != http.StatusOK {
		t.Fatalf("查询任务应返回 200，实际=%d body=%s", recTask.Code, recTask.Body.String())
	}
	var taskResp struct {
		Data struct {
			ResultURLs []string `json:"resultUrls"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recTask.Body.Bytes(), &taskResp); err != nil {
		t.Fatalf("解析任务响应失败: %v", err)
	}
	if len(taskResp.Data.ResultURLs) != 2 {
		t.Fatalf("预期 2 条 resultUrls，实际=%v", taskResp.Data.ResultURLs)
	}
	if !strings.Contains(taskResp.Data.ResultURLs[0], "exp=") || !strings.Contains(taskResp.Data.ResultURLs[0], "sig=") {
		t.Fatalf("开放接口返回的本地产物 URL 应自动附带签名参数，实际=%q", taskResp.Data.ResultURLs[0])
	}
	if taskResp.Data.ResultURLs[1] != "https://cdn.example.com/public.png" {
		t.Fatalf("外链 URL 不应被改动，实际=%q", taskResp.Data.ResultURLs[1])
	}
	recFromTaskURL := httptest.NewRecorder()
	h.ServeHTTP(recFromTaskURL, httptest.NewRequest(http.MethodGet, taskResp.Data.ResultURLs[0], nil))
	if recFromTaskURL.Code != http.StatusOK {
		t.Fatalf("使用任务响应返回的签名 URL 拉取产物应返回 200，实际=%d body=%s", recFromTaskURL.Code, recFromTaskURL.Body.String())
	}
	persisted, err := st.GetAiTask(task.TaskID)
	if err != nil || persisted == nil || len(persisted.ResultURLs) == 0 || persisted.ResultURLs[0] != "/api/open/v1/files/demo.png" {
		t.Fatalf("持久化任务中的原始路径不应被签名污染，实际=%+v err=%v", persisted, err)
	}

	// 9. 开启兼容开关 BEIKE_OPEN_FILES_ALLOW_ANON=1 后匿名访问放行返回 200
	t.Setenv("BEIKE_OPEN_FILES_ALLOW_ANON", "1")
	recCompat := httptest.NewRecorder()
	h.ServeHTTP(recCompat, httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil))
	if recCompat.Code != http.StatusOK {
		t.Fatalf("BEIKE_OPEN_FILES_ALLOW_ANON=1 时匿名访问应返回 200，实际=%d body=%s", recCompat.Code, recCompat.Body.String())
	}
}

func TestTechApiKeysMaskedInListAndPreservedOnUpdate(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	admin, err := st.CreateUser(model.User{Username: "tech_keys_admin", Nickname: "密钥管理员", Role: "admin", BizLine: "all", Status: 1}, "Pass123456!")
	if err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	adminTok := makeAuthToken(t, secret, admin)

	rawSecret := "bk_live_super_secret_token_9988"

	// 1. POST /api/tech/keys 创建凭证，单次返回完整明文且带 Cache-Control: no-store
	recCreate := doJSONRequest(t, h, http.MethodPost, "/api/tech/keys", adminTok, map[string]any{
		"direction":   "inbound",
		"scopeType":   "global",
		"channel":     "通用开放API",
		"name":        "测试入站网关密钥",
		"endpoint":    "/api/open/v1/*",
		"appKey":      "bk_app_11223344",
		"appSecret":   rawSecret,
		"extraConfig": `{"scopes":["models"]}`,
		"enabled":     true,
		"remark":      "初始创建",
	})
	if recCreate.Code != http.StatusOK {
		t.Fatalf("POST /api/tech/keys 应返回 200，实际=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	if !strings.Contains(strings.ToLower(recCreate.Header().Get("Cache-Control")), "no-store") {
		t.Fatalf("创建响应必须包含 Cache-Control: no-store，实际=%q", recCreate.Header().Get("Cache-Control"))
	}
	var createResp struct {
		Data model.TechApiKey `json:"data"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("解析创建响应失败: %v", err)
	}
	if createResp.Data.ID <= 0 {
		t.Fatalf("创建响应应返回有效 id，实际=%+v", createResp.Data)
	}
	if createResp.Data.AppSecret != rawSecret || !createResp.Data.HasSecret {
		t.Fatalf("创建接口应单次返回完整明文与 hasSecret=true，实际=%+v", createResp.Data)
	}
	keyID := createResp.Data.ID

	// 2. GET /api/tech/keys 必须返回脱敏掩码与 hasSecret=true，绝不含明文
	recList := doJSONRequest(t, h, http.MethodGet, "/api/tech/keys", adminTok, nil)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET /api/tech/keys 应返回 200，实际=%d body=%s", recList.Code, recList.Body.String())
	}
	if strings.Contains(recList.Body.String(), rawSecret) {
		t.Fatalf("GET /api/tech/keys 响应体绝不可包含明文 AppSecret: %s", recList.Body.String())
	}
	var listResp struct {
		Data []model.TechApiKey `json:"data"`
	}
	if err := json.Unmarshal(recList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("解析列表响应失败: %v", err)
	}
	var listed *model.TechApiKey
	for i := range listResp.Data {
		if listResp.Data[i].ID == keyID {
			listed = &listResp.Data[i]
			break
		}
	}
	if listed == nil {
		t.Fatalf("列表中未找到新建密钥 id=%d", keyID)
	}
	if !listed.HasSecret || !strings.Contains(listed.AppSecret, "••••") || !strings.HasSuffix(listed.AppSecret, "9988") {
		t.Fatalf("列表中密钥应脱敏保留辨识度且 hasSecret=true，实际=%+v", *listed)
	}

	// 3. PUT /api/tech/keys/{id} 留空 appSecret 时保留原明文，且响应不回泄原明文
	recUpdEmpty := doJSONRequest(t, h, http.MethodPut, fmt.Sprintf("/api/tech/keys/%d", keyID), adminTok, map[string]any{
		"direction":   "inbound",
		"scopeType":   "global",
		"channel":     "通用开放API",
		"name":        "测试入站网关密钥-空密钥更新",
		"endpoint":    "/api/open/v1/*",
		"appKey":      "bk_app_11223344",
		"appSecret":   "",
		"extraConfig": `{"scopes":["models"]}`,
		"enabled":     true,
		"remark":      "仅修改备注",
	})
	if recUpdEmpty.Code != http.StatusOK {
		t.Fatalf("PUT 留空 appSecret 应返回 200，实际=%d body=%s", recUpdEmpty.Code, recUpdEmpty.Body.String())
	}
	if strings.Contains(recUpdEmpty.Body.String(), rawSecret) {
		t.Fatalf("未修改密钥时 PUT 响应不应回泄历史明文: %s", recUpdEmpty.Body.String())
	}
	if found, err := st.FindActiveInboundKey(rawSecret); err != nil || found == nil || found.ID != keyID {
		t.Fatalf("留空 appSecret 更新后原明文应保持不变，实际 found=%+v err=%v", found, err)
	}

	// 4. PUT /api/tech/keys/{id} 传入脱敏掩码时同样保留原明文，且入站网关鉴权仍可用原明文通过
	recUpdMasked := doJSONRequest(t, h, http.MethodPut, fmt.Sprintf("/api/tech/keys/%d", keyID), adminTok, map[string]any{
		"direction":   "inbound",
		"scopeType":   "global",
		"channel":     "通用开放API",
		"name":        "测试入站网关密钥-掩码更新",
		"endpoint":    "/api/open/v1/*",
		"appKey":      "bk_app_11223344",
		"appSecret":   listed.AppSecret,
		"extraConfig": `{"scopes":["models"]}`,
		"enabled":     true,
		"remark":      "回传脱敏掩码",
	})
	if recUpdMasked.Code != http.StatusOK {
		t.Fatalf("PUT 传脱敏掩码应返回 200，实际=%d body=%s", recUpdMasked.Code, recUpdMasked.Body.String())
	}
	if strings.Contains(recUpdMasked.Body.String(), rawSecret) {
		t.Fatalf("传脱敏掩码更新时响应不应回泄历史明文: %s", recUpdMasked.Body.String())
	}
	recGateway := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/models", rawSecret, nil)
	if recGateway.Code != http.StatusOK {
		t.Fatalf("传脱敏掩码更新后，原明文仍应通过入站网关鉴权，实际=%d body=%s", recGateway.Code, recGateway.Body.String())
	}

	// 5. PUT /api/tech/keys/{id} 传入新明文时完成轮换并单次返回新明文，旧明文立即失效
	rotatedSecret := "bk_live_rotated_secret_value_7766"
	recRotate := doJSONRequest(t, h, http.MethodPut, fmt.Sprintf("/api/tech/keys/%d", keyID), adminTok, map[string]any{
		"direction":   "inbound",
		"scopeType":   "global",
		"channel":     "通用开放API",
		"name":        "测试入站网关密钥-轮换",
		"endpoint":    "/api/open/v1/*",
		"appKey":      "bk_app_11223344",
		"appSecret":   rotatedSecret,
		"extraConfig": `{"scopes":["models"]}`,
		"enabled":     true,
		"remark":      "密钥轮换",
	})
	if recRotate.Code != http.StatusOK {
		t.Fatalf("轮换密钥应返回 200，实际=%d body=%s", recRotate.Code, recRotate.Body.String())
	}
	if !strings.Contains(strings.ToLower(recRotate.Header().Get("Cache-Control")), "no-store") {
		t.Fatalf("轮换响应应包含 Cache-Control: no-store，实际=%q", recRotate.Header().Get("Cache-Control"))
	}
	var rotateResp struct {
		Data model.TechApiKey `json:"data"`
	}
	_ = json.Unmarshal(recRotate.Body.Bytes(), &rotateResp)
	if rotateResp.Data.AppSecret != rotatedSecret {
		t.Fatalf("轮换接口应单次返回新明文，实际=%+v", rotateResp.Data)
	}
	if recOld := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/models", rawSecret, nil); recOld.Code != http.StatusUnauthorized {
		t.Fatalf("轮换后旧密钥应失效返回 401，实际=%d", recOld.Code)
	}
	if recNew := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/models", rotatedSecret, nil); recNew.Code != http.StatusOK {
		t.Fatalf("轮换后新密钥应通过网关返回 200，实际=%d body=%s", recNew.Code, recNew.Body.String())
	}
}

func TestShortLivedDownloadTicketSingleUse(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	admin, err := st.CreateUser(model.User{Username: "dl_ticket_admin", Nickname: "下载票据管理员", Role: "admin", BizLine: "all", Status: 1}, "Pass123456!")
	if err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	adminTok := makeAuthToken(t, secret, admin)

	matID, err := st.SaveCenterMaterial(model.CenterMaterial{
		ScopeType: "global",
		Title:     "短时票据下载测试文档",
		Category:  "doc",
		Content:   "download-ticket-verified-body",
		UpdatedBy: "dl_ticket_admin",
	})
	if err != nil {
		t.Fatalf("创建测试素材失败: %v", err)
	}
	downloadPath := fmt.Sprintf("/api/datacenter/materials/%d/download", matID)

	// 1. 未登录不能申请下载票据
	recUnauth := doJSONRequest(t, h, http.MethodPost, "/api/auth/download-ticket", "", nil)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("未登录请求下载票据应返回 401，实际=%d", recUnauth.Code)
	}

	// 2. 登录用户申请短时下载票据
	issueTicket := func() string {
		t.Helper()
		rec := doJSONRequest(t, h, http.MethodPost, "/api/auth/download-ticket", adminTok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("申请下载票据应返回 200，实际=%d body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(strings.ToLower(rec.Header().Get("Cache-Control")), "no-store") {
			t.Fatalf("下载票据响应应包含 Cache-Control: no-store，实际=%q", rec.Header().Get("Cache-Control"))
		}
		var resp struct {
			Data struct {
				Ticket       string `json:"ticket"`
				ExpiresInSec int    `json:"expiresInSec"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("解析票据响应失败: %v", err)
		}
		if len(resp.Data.Ticket) < 32 || resp.Data.ExpiresInSec != 60 {
			t.Fatalf("票据应为高熵随机串且有效期 60 秒，实际=%+v", resp.Data)
		}
		return resp.Data.Ticket
	}

	ticket1 := issueTicket()

	// 3. 首次 GET 携带 ?ticket= 访问受保护下载接口返回 200
	recFirst := httptest.NewRecorder()
	h.ServeHTTP(recFirst, httptest.NewRequest(http.MethodGet, downloadPath+"?ticket="+url.QueryEscape(ticket1), nil))
	if recFirst.Code != http.StatusOK || recFirst.Body.String() != "download-ticket-verified-body" {
		t.Fatalf("首次使用下载票据应返回 200 且内容正确，实际=%d body=%q", recFirst.Code, recFirst.Body.String())
	}

	// 4. 同一 ticket 二次重放必须返回 401
	recReplay := httptest.NewRecorder()
	h.ServeHTTP(recReplay, httptest.NewRequest(http.MethodGet, downloadPath+"?ticket="+url.QueryEscape(ticket1), nil))
	if recReplay.Code != http.StatusUnauthorized {
		t.Fatalf("重复使用同一票据应返回 401，实际=%d body=%s", recReplay.Code, recReplay.Body.String())
	}

	// 5. 超过 60 秒过期票据返回 401
	ticketExpired := issueTicket()
	srv.downloadTicketsMu.Lock()
	if entry, ok := srv.downloadTickets[ticketExpired]; ok {
		entry.expiresAt = time.Now().Add(-time.Second)
		srv.downloadTickets[ticketExpired] = entry
	}
	srv.downloadTicketsMu.Unlock()
	recExpired := httptest.NewRecorder()
	h.ServeHTTP(recExpired, httptest.NewRequest(http.MethodGet, downloadPath+"?ticket="+url.QueryEscape(ticketExpired), nil))
	if recExpired.Code != http.StatusUnauthorized {
		t.Fatalf("过期票据应返回 401，实际=%d body=%s", recExpired.Code, recExpired.Body.String())
	}

	// 6. POST 请求携带 ?ticket= 不可通过鉴权
	ticketForPost := issueTicket()
	recPost := httptest.NewRecorder()
	reqPost := httptest.NewRequest(http.MethodPost, "/api/auth/download-ticket?ticket="+url.QueryEscape(ticketForPost), nil)
	h.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusUnauthorized {
		t.Fatalf("POST 请求携带 ?ticket= 不得通过鉴权，应返回 401，实际=%d body=%s", recPost.Code, recPost.Body.String())
	}
}
