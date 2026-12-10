package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	if cc := strings.ToLower(recSigned.Header().Get("Cache-Control")); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
		t.Fatalf("开放产物响应必须携带 Cache-Control: private, no-store，实际=%q", recSigned.Header().Get("Cache-Control"))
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

	// 7b. 公众创作者账号 c_user 禁止凭共享 SSO Cookie 或 Bearer JWT 无签名跨端访问管理端产物
	cUser, err := st.CreateUser(model.User{Username: "open_file_cuser", Nickname: "公众创作者", Role: "c_user", BizLine: "yuntu", Status: 1}, "Pass123456!")
	if err != nil {
		t.Fatalf("创建 c_user 失败: %v", err)
	}
	cUserTok := makeAuthToken(t, secret, cUser)

	reqCUserBearer := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqCUserBearer.Header.Set("Authorization", "Bearer "+cUserTok)
	recCUserBearer := httptest.NewRecorder()
	h.ServeHTTP(recCUserBearer, reqCUserBearer)
	if recCUserBearer.Code != http.StatusUnauthorized {
		t.Fatalf("c_user 携 Bearer 无签名访问产物应返回 401，实际=%d body=%s", recCUserBearer.Code, recCUserBearer.Body.String())
	}

	reqCUserCookie := httptest.NewRequest(http.MethodGet, "/api/open/v1/files/demo.png", nil)
	reqCUserCookie.AddCookie(&http.Cookie{Name: ssoCookieName, Value: cUserTok})
	recCUserCookie := httptest.NewRecorder()
	h.ServeHTTP(recCUserCookie, reqCUserCookie)
	if recCUserCookie.Code != http.StatusUnauthorized {
		t.Fatalf("c_user 凭共享 SSO Cookie 无签名访问产物应返回 401，实际=%d body=%s", recCUserCookie.Code, recCUserCookie.Body.String())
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

	// 6. 边界校验：非法/空白路径 ID 返回 400；负 ID 返回 400；POST 携带既有 ID 时强制新建不覆盖旧记录
	for _, badPath := range []string{"/api/tech/keys/abc", "/api/tech/keys/0", "/api/tech/keys/-3", "/api/tech/keys/%20"} {
		recBad := doJSONRequest(t, h, http.MethodPut, badPath, adminTok, map[string]any{
			"name":      "非法ID更新",
			"direction": "inbound",
		})
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s 应返回 400，实际=%d body=%s", badPath, recBad.Code, recBad.Body.String())
		}
	}
	recNegPost := doJSONRequest(t, h, http.MethodPost, "/api/tech/keys", adminTok, map[string]any{
		"id":        -9,
		"name":      "负ID创建",
		"direction": "inbound",
		"appSecret": "bk_live_neg_id_secret_0001",
	})
	if recNegPost.Code != http.StatusBadRequest {
		t.Fatalf("POST 传负 ID 应返回 400，实际=%d body=%s", recNegPost.Code, recNegPost.Body.String())
	}
	recPostWithExistingID := doJSONRequest(t, h, http.MethodPost, "/api/tech/keys", adminTok, map[string]any{
		"id":        keyID,
		"direction": "inbound",
		"scopeType": "global",
		"channel":   "通用开放API",
		"name":      "POST强制新建不覆盖",
		"endpoint":  "/api/open/v1/*",
		"appKey":    "bk_app_new_create",
		"appSecret": "bk_live_new_created_secret_5544",
		"enabled":   true,
	})
	if recPostWithExistingID.Code != http.StatusOK {
		t.Fatalf("POST 携既有 ID 强制新建应返回 200，实际=%d body=%s", recPostWithExistingID.Code, recPostWithExistingID.Body.String())
	}
	var newCreatedResp struct {
		Data model.TechApiKey `json:"data"`
	}
	_ = json.Unmarshal(recPostWithExistingID.Body.Bytes(), &newCreatedResp)
	if newCreatedResp.Data.ID <= 0 || newCreatedResp.Data.ID == keyID {
		t.Fatalf("POST 应分配全新 ID 而非覆盖 keyID=%d，实际=%+v", keyID, newCreatedResp.Data)
	}
	if orig, err := st.GetTechApiKey(keyID); err != nil || orig == nil || orig.AppSecret != rotatedSecret {
		t.Fatalf("原记录 keyID=%d 不应被 POST 覆盖，实际=%+v err=%v", keyID, orig, err)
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

func TestJdGraphicAiAndAgentImageResponsesSignOpenAiFiles(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1x1 有效 PNG，供上游模拟返回 b64_json 落盘至 ai-outputs 并生成 /api/open/v1/files/<name>
	pngBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO7Z0X8AAAAASUVORK5CYII=")
	if err != nil {
		t.Fatalf("解码测试 PNG 失败: %v", err)
	}
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)

	var (
		mu              sync.Mutex
		chatTurns       int
		toolMsgToLLM    string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/images/generations"):
			_, _ = fmt.Fprintf(w, `{"created":1700000000,"data":[{"b64_json":%q}]}`, pngB64)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			rawBody, _ := io.ReadAll(r.Body)
			// 仅当请求携带 Agent tools 定义时进入多轮工具调用剧本（避免 Prompt 增强调用误消耗轮次）
			if !strings.Contains(string(rawBody), `"tools"`) {
				_, _ = io.WriteString(w, `{"id":"pe-chat","choices":[{"message":{"role":"assistant","content":"增强后的实拍提示词"}}]}`)
				return
			}
			mu.Lock()
			chatTurns++
			turn := chatTurns
			if turn >= 2 {
				var reqPayload struct {
					Messages []struct {
						Role    string `json:"role"`
						Content string `json:"content"`
					} `json:"messages"`
				}
				_ = json.Unmarshal(rawBody, &reqPayload)
				for _, msg := range reqPayload.Messages {
					if msg.Role == "tool" {
						toolMsgToLLM = msg.Content
					}
				}
			}
			mu.Unlock()
			if turn == 1 {
				_, _ = io.WriteString(w, `{"id":"chat-1","choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_img_1","type":"function","function":{"name":"generate_image","arguments":"{\"skill_code\":\"img_sign_skill\",\"prompt\":\"户外防风冲锋衣实拍\",\"aspect_ratio\":\"3:4\"}"}}]}}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"chat-2","choices":[{"message":{"role":"assistant","content":"已完成打样生图"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "签名回归测试站点",
		BaseURL:         upstream.URL,
		APIKey:          "sk-sign-test-site-key",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("保存测试站点失败: %v", err)
	}
	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"skill_agent", "multimodal", "image"}, "开启图文生图与小Agent", "admin"); err != nil {
		t.Fatalf("开启 jd_graphic AI 配置失败: %v", err)
	}
	if _, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:    "img_sign_skill",
		Name:         "签名测试生图技能",
		ScopeType:    "global",
		AutoInvoke:   true,
		Capabilities: []string{"image"},
		BuiltinTools: []string{"generate_image"},
		Enabled:      true,
		UpdatedBy:    "admin",
	}); err != nil {
		t.Fatalf("保存测试技能失败: %v", err)
	}

	admin, err := st.CreateUser(model.User{
		Username:        "jd_sign_admin",
		Nickname:        "签名测试管理员",
		Role:            "admin",
		BizLine:         "all",
		AllowedProjects: []string{"jd_graphic"},
		YuntuEnabled:    true,
		Status:          1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	adminTok := makeAuthToken(t, secret, admin)

	assertSignedOpenFileURL := func(label, gotURL, taskID string) {
		t.Helper()
		if !strings.HasPrefix(gotURL, "/api/open/v1/files/") || !strings.Contains(gotURL, "exp=") || !strings.Contains(gotURL, "sig=") {
			t.Fatalf("%s 返回的本地产物 URL 必须自动携带 exp/sig 签名，实际=%q", label, gotURL)
		}
		recFile := httptest.NewRecorder()
		h.ServeHTTP(recFile, httptest.NewRequest(http.MethodGet, gotURL, nil))
		if recFile.Code != http.StatusOK {
			t.Fatalf("%s 返回的签名 URL 匿名拉取应返回 200，实际=%d body=%s", label, recFile.Code, recFile.Body.String())
		}
		if taskID != "" {
			saved, gErr := st.GetAiTask(taskID)
			if gErr != nil || saved == nil || len(saved.ResultURLs) == 0 {
				t.Fatalf("%s 查询持久化任务失败: saved=%+v err=%v", label, saved, gErr)
			}
			if strings.Contains(saved.ResultURLs[0], "?") {
				t.Fatalf("%s 持久化任务的 ResultURLs 不应被签名参数污染，实际=%q", label, saved.ResultURLs[0])
			}
		}
	}

	// 1. POST /api/jd/graphic/ai-assist (sample_image) 响应自动签名
	recAssist := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/ai-assist", adminTok, map[string]any{
		"mode":        "sample_image",
		"imagePrompt": "实拍冲锋衣户外打样",
		"imageModel":  "gpt-image-2",
		"imageSiteId": siteID,
	})
	if recAssist.Code != http.StatusOK {
		t.Fatalf("sample_image 请求应返回 200，实际=%d body=%s", recAssist.Code, recAssist.Body.String())
	}
	var assistResp struct {
		Data model.AiTask `json:"data"`
	}
	if err := json.Unmarshal(recAssist.Body.Bytes(), &assistResp); err != nil {
		t.Fatalf("解析 sample_image 响应失败: %v", err)
	}
	if len(assistResp.Data.ResultURLs) == 0 {
		t.Fatalf("sample_image 应返回至少 1 条本地产物 URL，实际=%+v", assistResp.Data)
	}
	assertSignedOpenFileURL("handleJdGraphicAiAssist(sample_image)", assistResp.Data.ResultURLs[0], assistResp.Data.TaskID)

	// 2. GET /api/jd/graphic/ai-tasks/{taskId} 响应自动签名
	recTask := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/ai-tasks/"+assistResp.Data.TaskID+"?refresh=0", adminTok, nil)
	if recTask.Code != http.StatusOK {
		t.Fatalf("查询 jd_graphic AI 任务应返回 200，实际=%d body=%s", recTask.Code, recTask.Body.String())
	}
	var jdTaskResp struct {
		Data model.AiTask `json:"data"`
	}
	if err := json.Unmarshal(recTask.Body.Bytes(), &jdTaskResp); err != nil {
		t.Fatalf("解析 jd_graphic 任务响应失败: %v", err)
	}
	if len(jdTaskResp.Data.ResultURLs) == 0 {
		t.Fatalf("jd_graphic 任务应返回产物 URL，实际=%+v", jdTaskResp.Data)
	}
	assertSignedOpenFileURL("handleGetJdGraphicAiTask", jdTaskResp.Data.ResultURLs[0], jdTaskResp.Data.TaskID)

	// 3. POST /api/datacenter/agent/run 调用 generate_image 工具回传给模型的 resultUrls 自动签名
	recAgent := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", adminTok, map[string]any{
		"projectKey": "jd_graphic",
		"skillCode":  "img_sign_skill",
		"prompt":     "请帮我生成一张实拍冲锋衣样图",
	})
	if recAgent.Code != http.StatusOK {
		t.Fatalf("agent/run 应返回 200，实际=%d body=%s", recAgent.Code, recAgent.Body.String())
	}
	mu.Lock()
	capturedToolJSON := toolMsgToLLM
	mu.Unlock()
	var agentToolPayload struct {
		TaskID     string   `json:"taskId"`
		ResultURLs []string `json:"resultUrls"`
	}
	if err := json.Unmarshal([]byte(capturedToolJSON), &agentToolPayload); err != nil {
		t.Fatalf("解析 agent generate_image 工具输出失败: err=%v raw=%q", err, capturedToolJSON)
	}
	if len(agentToolPayload.ResultURLs) == 0 {
		t.Fatalf("agent generate_image 工具输出缺少 resultUrls: %q", capturedToolJSON)
	}
	assertSignedOpenFileURL("handleRunInternalAgent(generate_image)", agentToolPayload.ResultURLs[0], agentToolPayload.TaskID)
}
