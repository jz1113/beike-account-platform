package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func buildTestZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s failed: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write zip entry %s failed: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip failed: %v", err)
	}
	return buf.Bytes()
}

func TestMaterialDownloadMimeWhitelistCSPAndDisposition(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	admin, err := st.CreateUser(model.User{
		Username: "mat_dl_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "all",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	adminTok := makeAuthToken(t, secret, admin)

	matDir := filepath.Join(st.DataDir(), "materials")
	if err := os.MkdirAll(matDir, 0o755); err != nil {
		t.Fatalf("mkdir materials failed: %v", err)
	}

	// 1. HTML 与 SVG 即使传 inline=1 也必须强制 attachment + application/octet-stream
	htmlPath := filepath.Join(matDir, "xss.html")
	_ = os.WriteFile(htmlPath, []byte(`<html><body><script>alert(1)</script></body></html>`), 0o644)
	htmlID, err := st.SaveCenterMaterial(model.CenterMaterial{
		Title:     "html_doc",
		ScopeType: "global",
		FileName:  `evil"; filename="pwn.html`,
		FilePath:  htmlPath,
		MimeType:  "text/html; charset=utf-8",
	})
	if err != nil {
		t.Fatalf("save html material failed: %v", err)
	}
	recHTML := doJSONRequest(t, h, http.MethodGet, fmt.Sprintf("/api/datacenter/materials/%d/download?inline=1", htmlID), adminTok, nil)
	if recHTML.Code != http.StatusOK {
		t.Fatalf("html download unexpected status: %d", recHTML.Code)
	}
	if ct := recHTML.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("html material must be forced to application/octet-stream, got %q", ct)
	}
	cdHTML := recHTML.Header().Get("Content-Disposition")
	dispHTML, _, err := mime.ParseMediaType(cdHTML)
	if err != nil || dispHTML != "attachment" {
		t.Fatalf("html material must force attachment Content-Disposition, got %q (err=%v)", cdHTML, err)
	}
	if recHTML.Header().Get("Content-Security-Policy") != "" {
		t.Fatalf("attachment download does not need inline CSP, got %q", recHTML.Header().Get("Content-Security-Policy"))
	}

	svgPath := filepath.Join(matDir, "icon.svg")
	_ = os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), 0o644)
	svgID, _ := st.SaveCenterMaterial(model.CenterMaterial{
		Title:     "svg_doc",
		ScopeType: "global",
		FileName:  "icon.svg",
		FilePath:  svgPath,
		MimeType:  "image/svg+xml",
	})
	recSVG := doJSONRequest(t, h, http.MethodGet, fmt.Sprintf("/api/datacenter/materials/%d/download?inline=1", svgID), adminTok, nil)
	if recSVG.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(recSVG.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("svg material must force attachment + octet-stream, got ct=%q cd=%q", recSVG.Header().Get("Content-Type"), recSVG.Header().Get("Content-Disposition"))
	}

	// 2. 安全白名单类型（PNG）允许 inline，并附加严格沙箱 CSP
	pngPath := filepath.Join(matDir, "safe.png")
	_ = os.WriteFile(pngPath, buildTestPNGBytes(16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255}), 0o644)
	pngID, _ := st.SaveCenterMaterial(model.CenterMaterial{
		Title:     "safe_png",
		ScopeType: "global",
		FileName:  "safe.png",
		FilePath:  pngPath,
		MimeType:  "image/png",
	})
	recPNG := doJSONRequest(t, h, http.MethodGet, fmt.Sprintf("/api/datacenter/materials/%d/download?inline=1", pngID), adminTok, nil)
	if recPNG.Code != http.StatusOK {
		t.Fatalf("png inline failed: %d", recPNG.Code)
	}
	dispPNG, _, err := mime.ParseMediaType(recPNG.Header().Get("Content-Disposition"))
	if err != nil || dispPNG != "inline" {
		t.Fatalf("safe png inline=1 should use inline disposition, got %q", recPNG.Header().Get("Content-Disposition"))
	}
	if csp := recPNG.Header().Get("Content-Security-Policy"); csp != "sandbox; default-src 'none'" {
		t.Fatalf("safe inline material must set sandbox CSP, got %q", csp)
	}
}

func TestHandleSaveSkillPreAuthAndZipLimitCleanup(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	admin, _ := st.CreateUser(model.User{
		Username: "skill_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "all",
		Status:   1,
	}, "Pass1234!")
	lead, _ := st.CreateUser(model.User{
		Username:        "skill_jd_lead",
		Nickname:        "京东主管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	adminTok := makeAuthToken(t, secret, admin)
	leadTok := makeAuthToken(t, secret, lead)

	skillsRoot := filepath.Join(st.DataDir(), "skills")
	countDirs := func() int {
		entries, _ := os.ReadDir(skillsRoot)
		return len(entries)
	}
	beforeCount := countDirs()

	// 1. 非管理员上传 global Skill 压缩包：鉴权必须在解包落盘前拦截，禁止留下任何目录
	validZip := buildTestZipBytes(t, map[string][]byte{
		"SKILL.md": []byte("# test skill\n"),
	})
	var body1 bytes.Buffer
	mw1 := multipart.NewWriter(&body1)
	_ = mw1.WriteField("scopeType", "global")
	_ = mw1.WriteField("skillCode", "unauth-global-skill")
	fw1, _ := mw1.CreateFormFile("file", "unauth.zip")
	_, _ = fw1.Write(validZip)
	_ = mw1.Close()

	req1 := httptest.NewRequest(http.MethodPost, "/api/datacenter/skills", &body1)
	req1.Header.Set("Authorization", "Bearer "+leadTok)
	req1.Header.Set("Content-Type", mw1.FormDataContentType())
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin uploading global skill zip, got %d (%s)", rec1.Code, rec1.Body.String())
	}
	if after := countDirs(); after != beforeCount {
		t.Fatalf("unauthorized upload must not leave extracted directory on disk: before=%d after=%d", beforeCount, after)
	}

	// 2. 超过 500 个文件的压缩包必须被拒绝并自动清理已创建的解压目录
	tooMany := make(map[string][]byte, 505)
	for i := 0; i < 505; i++ {
		tooMany[fmt.Sprintf("f_%03d.txt", i)] = []byte("x")
	}
	bombZip := buildTestZipBytes(t, tooMany)
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	_ = mw2.WriteField("scopeType", "global")
	_ = mw2.WriteField("skillCode", "too-many-files-skill")
	fw2, _ := mw2.CreateFormFile("file", "many.zip")
	_, _ = fw2.Write(bombZip)
	_ = mw2.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/api/datacenter/skills", &body2)
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >500 files zip, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	if after := countDirs(); after != beforeCount {
		t.Fatalf("failed zip extraction must remove temp directory: before=%d after=%d", beforeCount, after)
	}
}

func TestJdProxyImageAuthDialSSRFAndSingleflightWithoutCancel(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. 非京东业务成员访问 /api/jd/proxy-image 必须返回 403
	meituanUser, _ := st.CreateUser(model.User{
		Username:        "mt_only_user",
		Nickname:        "美团运营",
		Role:            "biz_uploader",
		BizLine:         "meituan_novel",
		AllowedProjects: []string{"meituan_novel"},
		Status:          1,
	}, "Pass1234!")
	mtTok := makeAuthToken(t, secret, meituanUser)
	recDeny := doJSONRequest(t, h, http.MethodGet, "/api/jd/proxy-image?url=https%3A%2F%2Fimg10.360buyimg.com%2Fa.jpg", mtTok, nil)
	if recDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-JD user on /api/jd/proxy-image, got %d (%s)", recDeny.Code, recDeny.Body.String())
	}

	// 2. newJdHTTPTransport / newJdGeneratedImageHTTPTransport 拨号阶段阻断内网/回环地址
	for name, tr := range map[string]*http.Transport{
		"jdHTTPTransport":          newJdHTTPTransport(),
		"jdGeneratedImageTransport": newJdGeneratedImageHTTPTransport(),
	} {
		if _, err := tr.DialContext(context.Background(), "tcp", "127.0.0.1:80"); err == nil {
			t.Fatalf("%s must block loopback IP at dial stage", name)
		}
		if _, err := tr.DialContext(context.Background(), "tcp", "169.254.169.254:80"); err == nil {
			t.Fatalf("%s must block metadata IP at dial stage", name)
		}
	}

	// 3. jdVerifyImageClient 必须配置 CheckRedirect 拦截内网跳转
	if jdVerifyImageClient.CheckRedirect == nil {
		t.Fatal("jdVerifyImageClient must configure CheckRedirect")
	}
	redirReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:8080/internal", nil)
	if err := jdVerifyImageClient.CheckRedirect(redirReq, []*http.Request{redirReq}); err == nil {
		t.Fatal("jdVerifyImageClient.CheckRedirect must block loopback redirect")
	}

	// 4. loadJdProxyImageCachedOrFetch 单飞使用 context.WithoutCancel：首个请求取消不影响同飞等待者
	origTransport := jdImageHTTPClient.Transport
	defer func() { jdImageHTTPClient.Transport = origTransport }()
	clearJdProxyMemCache()

	imgBytes := buildTestPNGBytes(24, 24, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	fetchStarted := make(chan struct{})
	releaseFetch := make(chan struct{})
	var once sync.Once
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		once.Do(func() { close(fetchStarted) })
		select {
		case <-releaseFetch:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(imgBytes)),
		}, nil
	})

	targetURL := "https://93.184.216.34/singleflight_no_cancel.png"
	ctx1, cancel1 := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)

	var code2 int
	var body2 []byte
	go func() {
		defer wg.Done()
		_, _, _, _, _ = loadJdProxyImageCachedOrFetch(ctx1, targetURL, false)
	}()
	<-fetchStarted
	go func() {
		defer wg.Done()
		body2, _, _, code2, _ = loadJdProxyImageCachedOrFetch(context.Background(), targetURL, false)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel1() // 首个客户端断连
	time.Sleep(20 * time.Millisecond)
	close(releaseFetch)
	wg.Wait()

	if code2 != http.StatusOK || !bytes.Equal(body2, imgBytes) {
		t.Fatalf("second singleflight waiter should succeed despite first caller cancel, got code=%d len=%d", code2, len(body2))
	}
}

func TestJdGraphicAiIsolationRecipeBizTypeAndLocalDirAdminOnly(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 准备两个不同机构的外部供应商与一个内部京东主管
	supA, _ := st.CreateUser(model.User{
		Username:        "sup_a_gfx",
		Nickname:        "供应商A",
		Role:            "biz_uploader",
		BizLine:         "jd_graphic",
		DeptCode:        "jd_supplier",
		OrgID:           101,
		OrgName:         "机构A",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	supB, _ := st.CreateUser(model.User{
		Username:        "sup_b_gfx",
		Nickname:        "供应商B",
		Role:            "biz_uploader",
		BizLine:         "jd_graphic",
		DeptCode:        "jd_supplier",
		OrgID:           202,
		OrgName:         "机构B",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	intLead, _ := st.CreateUser(model.User{
		Username:        "int_lead_gfx",
		Nickname:        "内部京东主管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		DeptCode:        "jd",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tokSupA := makeAuthToken(t, secret, supA)
	tokIntLead := makeAuthToken(t, secret, intLead)

	skuB, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType: "graphic",
		SkuID:   "1008800001",
		SkuName: "机构B专属商品",
		OrgID:   202,
		OrgName: "机构B",
	})
	if err != nil {
		t.Fatalf("save skuB failed: %v", err)
	}
	skuVideo, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType: "video",
		SkuID:   "1008800002",
		SkuName: "视频板块SKU",
		OrgID:   101,
		OrgName: "机构A",
	})
	if err != nil {
		t.Fatalf("save skuVideo failed: %v", err)
	}

	// 1. 供应商 A 在 ai-assist 中访问供应商 B 的 SKU -> 403
	recCrossOrg := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/ai-assist", tokSupA, map[string]any{
		"mode":      "draft_copy",
		"skuPoolId": skuB,
	})
	if recCrossOrg.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-org supplier SKU in ai-assist, got %d (%s)", recCrossOrg.Code, recCrossOrg.Body.String())
	}

	// 2. 在 graphic ai-assist 中访问 video 板块 SKU -> 403
	recCrossBiz := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/ai-assist", tokSupA, map[string]any{
		"mode":      "draft_copy",
		"skuPoolId": skuVideo,
	})
	if recCrossBiz.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for video SKU in graphic ai-assist, got %d (%s)", recCrossBiz.Code, recCrossBiz.Body.String())
	}

	// 3. resolveJdDraftImages 对 /api/jd/graphic/sku-files/ 和 /api/jd/files/ 校验 OrgID
	pngBytes := buildTestPNGBytes(12, 12, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	skuBDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuB))
	_ = os.MkdirAll(skuBDir, 0o755)
	_ = os.WriteFile(filepath.Join(skuBDir, "secret.png"), pngBytes, 0o644)

	contentB, _ := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "1008800001", Title: "机构B内容", BodyText: "正文。", OrgID: 202,
	})
	contentBDir := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", contentB))
	_ = os.MkdirAll(contentBDir, 0o755)
	_ = os.WriteFile(filepath.Join(contentBDir, "secret.png"), pngBytes, 0o644)

	reqA := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(contextWithUserForTest(supA))
	gotA := srv.resolveJdDraftImages([]string{
		fmt.Sprintf("/api/jd/graphic/sku-files/%d/secret.png", skuB),
		fmt.Sprintf("/api/jd/files/%d/secret.png", contentB),
	}, getClaims(reqA), supA.OrgID, true)
	if len(gotA) != 0 {
		t.Fatalf("supplier A must not resolve supplier B's local files, got %d images", len(gotA))
	}
	reqB := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(contextWithUserForTest(supB))
	gotB := srv.resolveJdDraftImages([]string{
		fmt.Sprintf("/api/jd/graphic/sku-files/%d/secret.png", skuB),
		fmt.Sprintf("/api/jd/files/%d/secret.png", contentB),
	}, getClaims(reqB), supB.OrgID, true)
	if len(gotB) != 2 {
		t.Fatalf("supplier B should resolve its own 2 files, got %d", len(gotB))
	}

	// 4. handleGetJdGraphicAiTask：拒绝空 ProjectKey 及跨机构供应商查询，允许本人查询
	_ = st.SaveAiTask(model.AiTask{TaskID: "task_empty_pk", Modality: "image", ProjectKey: "", Status: "SUCCEEDED", OwnerSubject: fmt.Sprintf("user:%d", supA.ID)})
	_ = st.SaveAiTask(model.AiTask{TaskID: "task_sup_b", Modality: "image", ProjectKey: "jd_graphic", Status: "SUCCEEDED", OwnerSubject: fmt.Sprintf("user:%d", supB.ID)})
	_ = st.SaveAiTask(model.AiTask{TaskID: "task_sup_a", Modality: "image", ProjectKey: "jd_graphic", Status: "SUCCEEDED", OwnerSubject: fmt.Sprintf("user:%d", supA.ID)})

	if rec := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/ai-tasks/task_empty_pk?refresh=0", tokSupA, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for empty ProjectKey task, got %d", rec.Code)
	}
	if rec := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/ai-tasks/task_sup_b?refresh=0", tokSupA, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for other supplier task, got %d", rec.Code)
	}
	if rec := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/ai-tasks/task_sup_a?refresh=0", tokSupA, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for own supplier task, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. handleGetJdItemRecipeAssets 拒绝 video 内容
	videoContentID, _ := st.SaveJdContent(model.JdContentItem{
		BizType: "video", SkuID: "1008800002", Title: "视频内容", BodyText: "脚本。", OrgID: 1,
	})
	if rec := doJSONRequest(t, h, http.MethodGet, fmt.Sprintf("/api/jd/graphic/items/%d/recipe-assets", videoContentID), tokIntLead, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for video content in graphic recipe-assets, got %d", rec.Code)
	}

	// 6. 非 admin（即使是内部 biz_lead）传 localDir 必须返回 403
	if rec := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", tokIntLead, map[string]any{
		"localDir": t.TempDir(),
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin biz_lead using localDir, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestCloudGpuTelemetryScopeSanitizeAndOpenApiToken(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. sanitizeCloudLogText 全局循环脱敏多个敏感凭据
	raw := "auth=Bearer tok_abc123456789 second=Bearer tok_xyz987654321 live=bk_live_111122223333 app=bk_app_aabbccdd1122 sk=sk-secretkey999999 gpu=bk_gpu_deadbeef1234"
	got := sanitizeCloudLogText(raw)
	for _, leaked := range []string{"tok_abc123456789", "tok_xyz987654321", "111122223333", "aabbccdd1122", "secretkey999999", "deadbeef1234"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("sanitizeCloudLogText leaked secret fragment %q in %q", leaked, got)
		}
	}

	// 2. 仅绑定业务项目的入站 OpenAPI Key 不能上报云卡遥测；含 cloud_gpu 作用域的 Key 可上报
	_ = st.SaveTechApiKey(model.TechApiKey{
		Direction:   "inbound",
		ScopeType:   "project",
		ProjectKeys: []string{"jd_graphic"},
		Channel:     "项目开放API",
		Name:        "jd-only-key",
		AppKey:      "bk_app_jd111111",
		AppSecret:   "bk_live_jd_only_secret_111111",
		ExtraConfig: `{"scopes":["models","images"]}`,
		Enabled:     true,
	})
	_ = st.SaveTechApiKey(model.TechApiKey{
		Direction:   "inbound",
		ScopeType:   "project",
		ProjectKeys: []string{"jd_graphic"},
		Channel:     "项目开放API",
		Name:        "gpu-scoped-key",
		AppKey:      "bk_app_gp222222",
		AppSecret:   "bk_live_gpu_scoped_secret_222222",
		ExtraConfig: `{"scopes":["cloud_gpu"]}`,
		Enabled:     true,
	})
	if rec := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/cloud-gpu/telemetry", "bk_live_jd_only_secret_111111", model.CloudGpuTelemetryReport{}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for project-scoped non-cloud_gpu key, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/cloud-gpu/telemetry", "bk_live_gpu_scoped_secret_222222", model.CloudGpuTelemetryReport{}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for cloud_gpu-scoped key, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. handleGenerateOpenApiToken 生成的 appKey 与 appSecret 相互独立
	admin, _ := st.CreateUser(model.User{Username: "tok_admin", Nickname: "超管", Role: "admin", BizLine: "all", Status: 1}, "Pass1234!")
	adminTok := makeAuthToken(t, secret, admin)
	recGen := doJSONRequest(t, h, http.MethodPost, "/api/tech/keys/generate-openapi", adminTok, map[string]any{"name": "independent-key"})
	if recGen.Code != http.StatusOK {
		t.Fatalf("generate open api token failed: %d %s", recGen.Code, recGen.Body.String())
	}
	var genResp struct {
		Data struct {
			AppKey    string `json:"appKey"`
			AppSecret string `json:"appSecret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recGen.Body.Bytes(), &genResp)
	akHex := strings.TrimPrefix(genResp.Data.AppKey, "bk_app_")
	secHex := strings.TrimPrefix(genResp.Data.AppSecret, "bk_live_")
	if len(akHex) != 12 || len(secHex) != 36 || strings.HasPrefix(secHex, akHex) {
		t.Fatalf("appKey and appSecret must use independent random bytes: appKey=%q appSecret=%q", genResp.Data.AppKey, genResp.Data.AppSecret)
	}
}

func TestSkillRuntimeFindToolSSOStatusAndAutoProduceLifecycle(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. findRuntimeTool 并发安全且不篡改进程 PATH
	origPath := os.Getenv("PATH")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := findRuntimeTool("sh")
			if p == "" {
				t.Errorf("expected to find sh binary")
			}
		}()
	}
	wg.Wait()
	if os.Getenv("PATH") != origPath {
		t.Fatalf("findRuntimeTool must not mutate PATH")
	}

	// 2. handleGetSSOStatus 失效 Authorization 头 + 有效 SSO Cookie 应穿透认证返回 authenticated=true
	user, _ := st.CreateUser(model.User{Username: "sso_cookie_u", Nickname: "Cookie用户", Role: "admin", BizLine: "all", Status: 1}, "Pass1234!")
	validTok := makeAuthToken(t, secret, user)
	reqSSO := httptest.NewRequest(http.MethodGet, "/api/auth/sso-status", nil)
	reqSSO.Header.Set("Authorization", "Bearer expired.invalid.jwt")
	reqSSO.AddCookie(&http.Cookie{Name: ssoCookieName, Value: validTok})
	recSSO := httptest.NewRecorder()
	h.ServeHTTP(recSSO, reqSSO)
	var ssoResp struct {
		Data struct {
			Authenticated bool `json:"authenticated"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recSSO.Body.Bytes(), &ssoResp)
	if !ssoResp.Data.Authenticated {
		t.Fatalf("expected handleGetSSOStatus to fall back to valid SSO cookie, body=%s", recSSO.Body.String())
	}

	// 3. handleStopJdAutoProduceByBiz 重建的批次 ctx 必须继续派生自 Server 生命周期 ctx（响应 SIGTERM）
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	srv.StartJdAutoProduceWorker(lifeCtx)
	adminTok := validTok
	recStop := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/skus/auto-produce/stop", adminTok, nil)
	if recStop.Code != http.StatusOK {
		t.Fatalf("stop auto-produce failed: %d %s", recStop.Code, recStop.Body.String())
	}
	srv.jdAutoProduceMu.Lock()
	rebuiltCtx := srv.jdAutoProduceGraphicCtx
	srv.jdAutoProduceMu.Unlock()
	if rebuiltCtx == nil || rebuiltCtx.Err() != nil {
		t.Fatalf("expected fresh active graphic batch ctx after stop, got %v", rebuiltCtx)
	}
	lifeCancel()
	select {
	case <-rebuiltCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("rebuilt auto-produce context after stop failed to cancel on server lifecycle shutdown")
	}
}

func TestPruneMissingVisualAssetsContinuesPhysicalCleanupOnSnapshotErr(t *testing.T) {
	srv, st, _ := setupTestServer(t)

	// 在库内写入 1 条保留空镜与 1 条即将被淘汰的空镜（含真实本地文件）
	localStale := filepath.Join(st.DataDir(), "jd_visual_assets", "env_stale.png")
	_ = os.MkdirAll(filepath.Dir(localStale), 0o755)
	_ = os.WriteFile(localStale, buildTestPNGBytes(16, 16, color.RGBA{R: 9, G: 9, B: 9, A: 255}), 0o644)

	_, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{AssetUID: "env:KEEP_01", AssetKind: model.JdVisualAssetKindEnvSheet, Title: "保留空镜", FilePath: filepath.Join(st.DataDir(), "jd_visual_assets", "env_keep.png"), Enabled: true},
		{AssetUID: "env:STALE_01", AssetKind: model.JdVisualAssetKindEnvSheet, Title: "淘汰空镜", FilePath: localStale, Enabled: true},
	})
	if err != nil {
		t.Fatalf("seed visual assets failed: %v", err)
	}

	packDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(packDir, "规则"), 0o755)
	_ = os.WriteFile(filepath.Join(packDir, "规则", "场景索引.json"), []byte(`[{"asset_uid":"env:KEEP_01"}]`), 0o644)

	// 制造快照刷新失败：将快照路径替换为目录，使 os.WriteFile / Rename 写入快照报错，而 DB 删除成功
	snapPath := st.JdVisualAssetsSnapshotPath()
	_ = os.RemoveAll(snapPath)
	if err := os.MkdirAll(snapPath, 0o755); err != nil {
		t.Fatalf("create blocking snapshot dir failed: %v", err)
	}

	delDB, _, delLocal, pruneErr := srv.PruneMissingJdEnvAssetsFromPackDir(context.Background(), packDir)
	if pruneErr == nil {
		t.Fatal("expected snapshot refresh error to be surfaced")
	}
	if delDB != 1 || delLocal != 1 {
		t.Fatalf("expected physical cleanup to continue when snapshot fails: delDB=%d delLocal=%d err=%v", delDB, delLocal, pruneErr)
	}
	if _, statErr := os.Stat(localStale); !os.IsNotExist(statErr) {
		t.Fatalf("expected stale local file to be deleted despite snapshot refresh error")
	}
}
