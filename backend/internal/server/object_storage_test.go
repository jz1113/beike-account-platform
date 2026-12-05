package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type spyObjectStore struct {
	mu    sync.Mutex
	puts  []string
	dels  []string
	cfgs  []yuntuembed.ObjectStorageConfig
	fails bool
}

func (s *spyObjectStore) Put(_ context.Context, cfg yuntuembed.ObjectStorageConfig, key, _ string, _ []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fails {
		return context.DeadlineExceeded
	}
	s.puts = append(s.puts, key)
	s.cfgs = append(s.cfgs, cfg)
	return nil
}

func (s *spyObjectStore) Delete(_ context.Context, _ yuntuembed.ObjectStorageConfig, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dels = append(s.dels, key)
	return nil
}

func TestTechStorageConfigLifecycleAndBridge(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	defer aigateway.SetObjectOutputUploader(nil)

	spy := &spyObjectStore{}
	t.Cleanup(yuntuembed.SwapObjectStoreForTest(spy))

	srv.storageProbeClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	h := srv.Handler()
	nonAdmin, err := st.CreateUser(model.User{
		Username: "jd_lead_test",
		Nickname: "京东主管",
		Role:     "biz_lead",
		BizLine:  "jd_graphic",
		Status:   1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	nonAdminTok := makeAuthToken(t, secret, nonAdmin)
	recDeny := httptest.NewRequest(http.MethodGet, "/api/tech/storage/config", nil)
	recDeny.Header.Set("Authorization", "Bearer "+nonAdminTok)
	wDeny := httptest.NewRecorder()
	h.ServeHTTP(wDeny, recDeny)
	if wDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", wDeny.Code)
	}

	adminTok := makeAuthToken(t, secret, &model.User{ID: 1, Username: "admin", Role: "admin", BizLine: "all"})

	// 1. 环境变量兜底读取测试
	t.Setenv("STORAGE_PROVIDER", "tos")
	t.Setenv("TOS_REGION", "cn-beijing")
	t.Setenv("TOS_ENDPOINT", "https://tos-cn-beijing.volces.com")
	t.Setenv("TOS_BUCKET", "env-bucket")
	t.Setenv("TOS_ACCESS_KEY_ID", "env-ak")
	t.Setenv("TOS_SECRET_ACCESS_KEY", "env-sk-secret")

	reqGet := httptest.NewRequest(http.MethodGet, "/api/tech/storage/config", nil)
	reqGet.Header.Set("Authorization", "Bearer "+adminTok)
	wGet := httptest.NewRecorder()
	h.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("GET storage config failed: %d %s", wGet.Code, wGet.Body.String())
	}
	var envResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(wGet.Body.Bytes(), &envResp)
	if envResp.Data["source"] != "env" || envResp.Data["endpoint"] != "https://tos-s3-cn-beijing.volces.com" {
		t.Fatalf("unexpected env storage response: %+v", envResp.Data)
	}
	if _, hasRawSecret := envResp.Data["secretAccessKey"]; hasRawSecret {
		t.Fatalf("response must not leak raw secretAccessKey: %+v", envResp.Data)
	}

	// 2. 管理员保存后台 TOS 配置并自动归一化域名
	savePayload, _ := json.Marshal(map[string]any{
		"enabled":         true,
		"provider":        "tos",
		"region":          "cn-shanghai",
		"endpoint":        "https://my-tos-bkt.tos-cn-shanghai.volces.com",
		"bucketName":      "my-tos-bkt",
		"accessKeyId":     "tos-ak-123",
		"secretAccessKey": "tos-sk-123456",
		"jdPrefix":        "jd-graphic/",
	})
	reqSave := httptest.NewRequest(http.MethodPut, "/api/tech/storage/config", bytes.NewReader(savePayload))
	reqSave.Header.Set("Authorization", "Bearer "+adminTok)
	reqSave.Header.Set("Content-Type", "application/json")
	wSave := httptest.NewRecorder()
	h.ServeHTTP(wSave, reqSave)
	if wSave.Code != http.StatusOK {
		t.Fatalf("PUT storage config failed: %d %s", wSave.Code, wSave.Body.String())
	}
	var saveResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(wSave.Body.Bytes(), &saveResp)
	if saveResp.Data["source"] != "server_config" || saveResp.Data["endpoint"] != "https://tos-s3-cn-shanghai.volces.com" {
		t.Fatalf("unexpected saved storage response: %+v", saveResp.Data)
	}

	// 3. 再次保存不传 secretAccessKey 时继承原密钥，且可桥接给云图引擎
	resavePayload, _ := json.Marshal(map[string]any{
		"enabled":     true,
		"provider":    "tos",
		"region":      "cn-shanghai",
		"endpoint":    "https://tos-s3-cn-shanghai.volces.com",
		"bucketName":  "my-tos-bkt",
		"accessKeyId": "tos-ak-123",
		"jdPrefix":    "jd-posts/",
	})
	reqResave := httptest.NewRequest(http.MethodPut, "/api/tech/storage/config", bytes.NewReader(resavePayload))
	reqResave.Header.Set("Authorization", "Bearer "+adminTok)
	reqResave.Header.Set("Content-Type", "application/json")
	wResave := httptest.NewRecorder()
	h.ServeHTTP(wResave, reqResave)
	if wResave.Code != http.StatusOK {
		t.Fatalf("resave failed: %d %s", wResave.Code, wResave.Body.String())
	}

	bridged := NewYuntuBridge(srv).ResolveEnterpriseObjectStorage(context.Background())
	if bridged == nil || bridged["secretAccessKey"] != "tos-sk-123456" || bridged["provider"] != "tos" {
		t.Fatalf("unexpected enterprise storage bridge map: %+v", bridged)
	}

	// 4. 测试连通性探针（secretAccessKey 留空时继承已有密钥）
	testPayload, _ := json.Marshal(map[string]any{
		"provider":    "tos",
		"region":      "cn-shanghai",
		"endpoint":    "https://tos-cn-shanghai.volces.com",
		"bucketName":  "my-tos-bkt",
		"accessKeyId": "tos-ak-123",
	})
	reqTest := httptest.NewRequest(http.MethodPost, "/api/tech/storage/test", bytes.NewReader(testPayload))
	reqTest.Header.Set("Authorization", "Bearer "+adminTok)
	reqTest.Header.Set("Content-Type", "application/json")
	wTest := httptest.NewRecorder()
	h.ServeHTTP(wTest, reqTest)
	if wTest.Code != http.StatusOK {
		t.Fatalf("POST storage test failed: %d %s", wTest.Code, wTest.Body.String())
	}
	var testResp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(wTest.Body.Bytes(), &testResp)
	testURL, _ := testResp.Data["testUrl"].(string)
	if !strings.HasPrefix(testURL, "https://my-tos-bkt.tos-cn-shanghai.volces.com/seedance/health_check_") {
		t.Fatalf("unexpected TOS testUrl: %q", testURL)
	}
}

func TestJdGraphicSaveUploadsToTOSAndRespectsFallbackFlag(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	defer aigateway.SetObjectOutputUploader(nil)

	spy := &spyObjectStore{}
	t.Cleanup(yuntuembed.SwapObjectStoreForTest(spy))

	if err := st.SavePlatformStorageConfig(store.PlatformStorageConfig{
		Enabled:         true,
		PersistResults:  true,
		Provider:        "tos",
		Region:          "cn-beijing",
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		BucketName:      "jd-tos-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		ApiPrefix:       "seedance/",
		MaterialsPrefix: "canvas-materials/",
		JdPrefix:        "jd-graphic/",
	}); err != nil {
		t.Fatalf("SavePlatformStorageConfig failed: %v", err)
	}

	h := srv.Handler()
	adminTok := makeAuthToken(t, secret, &model.User{ID: 1, Username: "admin", Role: "admin", BizLine: "all"})

	// 测试手动提交图文成片自动上传至 TOS
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("skuId", "SKU-TOS-001")
	_ = mw.WriteField("productName", "测试商品")
	_ = mw.WriteField("category", "数码")
	_ = mw.WriteField("title", "高颜值无线降噪耳机开箱实测")
	_ = mw.WriteField("bodyText", "这副降噪耳机佩戴非常舒适，音质表现也很扎实，通勤降噪很安静。")
	part, _ := mw.CreateFormFile("files", "shot1.jpg")
	_, _ = part.Write([]byte("fake-jpeg-data"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/items", &body)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/jd/graphic/items failed: %d %s", rec.Code, rec.Body.String())
	}
	var itemResp struct {
		Data model.JdContentItem `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &itemResp)
	expectedPrefix := "https://jd-tos-bucket.tos-cn-beijing.volces.com/jd-graphic/" + time.Now().In(store.ShanghaiTZ).Format("2006-01-02") + "/"
	if len(itemResp.Data.MediaFiles) != 1 || !strings.HasPrefix(itemResp.Data.MediaFiles[0].URL, expectedPrefix) || !strings.HasSuffix(itemResp.Data.MediaFiles[0].URL, "/1.jpg") {
		t.Fatalf("expected TOS URL on saved JD item, got %+v", itemResp.Data.MediaFiles)
	}

	// 测试 AI 网关图片输出同步自动落桶
	outURL, err := aigateway.SaveBinaryImageToOutputs(st.DataDir(), []byte("fake-png"), "image/png")
	if err != nil {
		t.Fatalf("SaveBinaryImageToOutputs failed: %v", err)
	}
	if !strings.HasPrefix(outURL, "https://jd-tos-bucket.tos-cn-beijing.volces.com/seedance/ai-outputs/") {
		t.Fatalf("expected TOS URL from SaveBinaryImageToOutputs, got %q", outURL)
	}
	if ents, rErr := os.ReadDir(filepath.Join(st.DataDir(), "ai-outputs")); rErr == nil && len(ents) > 0 {
		t.Fatalf("expected zero local ai-outputs residue when uploaded to TOS, got %d files", len(ents))
	}

	// 测试 STORAGE_FALLBACK_LOCAL=0 时上传失败应明确拦截
	spy.fails = true
	t.Setenv("STORAGE_FALLBACK_LOCAL", "0")
	if _, err := srv.uploadJdAssetToObjectStore(context.Background(), "posts/9", "01.jpg", "image/jpeg", []byte("x"), "/api/jd/files/9/01.jpg"); err == nil {
		t.Fatal("expected error when STORAGE_FALLBACK_LOCAL=0 and TOS upload fails")
	}
}

func TestResolveJdPostDateFolderAlwaysUsesBeijingTimezone(t *testing.T) {
	// 2026-12-06 00:05:00 +08:00 对应 UTC 2026-12-05 16:05:00
	beijingMidnightNext := time.Date(2026, 12, 6, 0, 5, 0, 0, store.ShanghaiTZ)
	utcTime := beijingMidnightNext.UTC()
	if utcTime.Format("2006-01-02") != "2026-12-05" {
		t.Fatalf("unexpected utc fixture date: %s", utcTime.Format("2006-01-02"))
	}
	got := resolveJdPostDateFolder("2026-11-27", beijingMidnightNext.UnixMilli())
	if got != "2026-12-06" {
		t.Fatalf("expected Beijing date 2026-12-06 even when UTC is previous day, got %q", got)
	}
}
