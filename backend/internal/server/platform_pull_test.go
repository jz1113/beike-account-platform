package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
	"meituan-novel-backend/internal/store"
)

func TestPlatformPullConfigsSyncGatewaysAndDocs(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{
		DBPath:  filepath.Join(dataDir, "test.db"),
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	jwtSecret := "test-jwt-secret-key-32-characters-long"
	srv := New(st, jwtSecret, "")
	handler := srv.Handler()

	// 准备真实入库管理员并签发 JWT
	adminUser, err := st.CreateUser(model.User{
		Username: "pull_admin",
		Nickname: "测试超管",
		Role:     "admin",
		BizLine:  "ALL",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建 admin 用户失败: %v", err)
	}
	tokAdmin := makeAuthToken(t, jwtSecret, adminUser)

	// 1. 仅允许已真实接入三方拉取协议的美团小说存在拉取网关配置，不得凭空生成夸克/京东假接口配置
	cfgs, err := st.ListPlatformPullConfigs()
	if err != nil || len(cfgs) != 1 || cfgs[0].BizLine != "meituan_novel" {
		t.Fatalf("期望仅返回 meituan_novel 1 条真实拉取网关配置，实际: %+v err=%v", cfgs, err)
	}

	for _, unconfiguredBiz := range []string{"quark_account", "jd_graphic", "jd_video"} {
		if _, err := st.SavePlatformPullConfig(model.PlatformPullConfig{
			BizLine:      unconfiguredBiz,
			SupplierName: "贝壳测试",
			AppSecret:    "123",
		}); err == nil {
			t.Fatalf("未开通三方接口的业务 %s 不应允许写入拉取网关配置", unconfiguredBiz)
		}
		recDoc404 := doJSONRequest(t, handler, http.MethodGet, "/api/tech/platform/configs/"+unconfiguredBiz+"/doc", tokAdmin, nil)
		if recDoc404.Code != http.StatusNotFound {
			t.Fatalf("未开通三方接口的业务 %s 不应返回假对接文档，实际状态=%d", unconfiguredBiz, recDoc404.Code)
		}
	}

	// 2. 验证 meituan_novel 与 /api/config 双向同步 + 域名清洗 + 开关/IP 白名单拦截
	savedMt, err := st.SavePlatformPullConfig(model.PlatformPullConfig{
		BizLine:               "meituan_novel",
		Enabled:               true,
		SupplierName:          "贝壳测试主体",
		Protocol:              "https",
		Host:                  "https://novel-gateway.xingyue.cn/extra",
		AppSecret:             "00112233445566778899aabbccddeeff",
		AppSeverAuthStaticKey: "TestKey8",
		StrictSignCheck:       true,
		IPWhitelist:           "10.10.1.5",
	})
	if err != nil {
		t.Fatalf("保存 meituan_novel 配置失败: %v", err)
	}
	if savedMt.Host != "novel-gateway.xingyue.cn" {
		t.Fatalf("域名清洗失败: got=%s", savedMt.Host)
	}
	legacyCfg, _ := st.GetConfig()
	if legacyCfg.Host != "novel-gateway.xingyue.cn" || legacyCfg.AppSecret != "00112233445566778899aabbccddeeff" {
		t.Fatalf("保存 platform_pull_configs 未同步更新 configs 表: %+v", legacyCfg)
	}

	// 非白名单 IP 请求美团接口应返 403；白名单 IP 应返 0
	qMt := url.Values{}
	qMt.Set("sign", sign.Compute(map[string]string{}, savedMt.AppSecret, savedMt.AppSeverAuthStaticKey).Sign)
	req403 := httptest.NewRequest(http.MethodGet, "/sign/book/list?"+qMt.Encode(), nil)
	req403.RemoteAddr = "1.2.3.4:9999"
	rec403 := httptest.NewRecorder()
	handler.ServeHTTP(rec403, req403)
	var body403 map[string]any
	_ = json.Unmarshal(rec403.Body.Bytes(), &body403)
	if int(body403["code"].(float64)) != 403 {
		t.Fatalf("非白名单 IP 应返回 code=403，实际: %+v", body403)
	}

	reqOk := httptest.NewRequest(http.MethodGet, "/sign/book/list?"+qMt.Encode(), nil)
	reqOk.RemoteAddr = "10.10.1.5:9999"
	recOk := httptest.NewRecorder()
	handler.ServeHTTP(recOk, reqOk)
	var bodyOk map[string]any
	_ = json.Unmarshal(recOk.Body.Bytes(), &bodyOk)
	if int(bodyOk["code"].(float64)) != 0 {
		t.Fatalf("白名单 IP 合法签名应返回 code=0，实际: %+v", bodyOk)
	}

	// 停用美团网关应返 503
	savedMt.Enabled = false
	_, _ = st.SavePlatformPullConfig(*savedMt)
	rec503 := httptest.NewRecorder()
	handler.ServeHTTP(rec503, reqOk)
	var body503 map[string]any
	_ = json.Unmarshal(rec503.Body.Bytes(), &body503)
	if int(body503["code"].(float64)) != 503 {
		t.Fatalf("停用网关应返回 code=503，实际: %+v", body503)
	}

	// 3. 验证美团小说 Markdown 对接文档完整版与脱敏版接口及下载头
	recDocFull := doJSONRequest(t, handler, http.MethodGet, "/api/tech/platform/configs/meituan_novel/doc", tokAdmin, nil)
	if recDocFull.Code != http.StatusOK {
		t.Fatalf("获取美团对接文档失败: %d %s", recDocFull.Code, recDocFull.Body.String())
	}
	var docFullResp struct {
		Data struct {
			Filename string `json:"filename"`
			Markdown string `json:"markdown"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recDocFull.Body.Bytes(), &docFullResp)
	if !strings.Contains(docFullResp.Data.Markdown, savedMt.AppSecret) || !strings.Contains(docFullResp.Data.Markdown, "/sign/book/list") {
		t.Fatalf("完整版 MD 文档缺少关键密钥或接口路径")
	}

	reqMdDownload := httptest.NewRequest(http.MethodGet, "/api/tech/platform/configs/meituan_novel/doc.md?masked=1", nil)
	reqMdDownload.Header.Set("Authorization", "Bearer "+tokAdmin)
	recMdDownload := httptest.NewRecorder()
	handler.ServeHTTP(recMdDownload, reqMdDownload)
	if recMdDownload.Code != http.StatusOK {
		t.Fatalf("下载脱敏 MD 文档失败: %d", recMdDownload.Code)
	}
	if !strings.Contains(recMdDownload.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("响应 Content-Type 应为 text/markdown，实际=%s", recMdDownload.Header().Get("Content-Type"))
	}
	if strings.Contains(recMdDownload.Body.String(), savedMt.AppSecret) {
		t.Fatalf("脱敏版 MD 文档不应泄露明文 AppSecret")
	}
}
