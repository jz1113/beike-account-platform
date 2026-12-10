package aigateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestLoadH3RefImageRejectsLocalPathsWhenDisabled(t *testing.T) {
	dataDir := t.TempDir()
	assetLibDir := t.TempDir()
	t.Setenv("JD_SEED_ASSET_LIB_DIR", assetLibDir)

	pngBytes := makeTinyPNG(t, 16, 16)
	jpgBytes := makeTinyJPEG(t, 16, 16)

	openFile := filepath.Join(dataDir, "ai-outputs", "a.png")
	jdFile := filepath.Join(dataDir, "jd", "1", "a.jpg")
	skuFile := filepath.Join(dataDir, "jd_sku_pool", "1", "a.jpg")
	assetFile := filepath.Join(assetLibDir, "a.jpg")
	outsideFile := filepath.Join(t.TempDir(), "outside.jpg")

	for path, raw := range map[string][]byte{
		openFile:    pngBytes,
		jdFile:      jpgBytes,
		skuFile:     jpgBytes,
		assetFile:   jpgBytes,
		outsideFile: jpgBytes,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s failed: %v", path, err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatalf("write %s failed: %v", path, err)
		}
	}

	localRefs := []string{
		"/api/open/v1/files/a.png",
		"/api/open/v1/files/a.png?v=1",
		"/api/jd/files/1/a.jpg",
		"/api/jd/graphic/sku-files/1/a.jpg",
		assetFile,
		"file://" + assetFile,
		outsideFile,
	}
	for _, ref := range localRefs {
		if _, _, err := loadH3RefImageBytes(context.Background(), dataDir, ref, false); err == nil {
			t.Fatalf("allowLocal=false 时必须拒绝本地路径 %q，但返回 nil", ref)
		} else if !errors.Is(err, ErrLocalRefPathForbidden) {
			t.Fatalf("allowLocal=false 拒绝 %q 时应返回 ErrLocalRefPathForbidden，实际=%v", ref, err)
		}
	}

	// allowLocal=true 时允许读取白名单目录内受控本地参考图
	allowedCases := []struct {
		ref      string
		expected []byte
	}{
		{ref: "/api/open/v1/files/a.png", expected: pngBytes},
		{ref: "/api/jd/files/1/a.jpg", expected: jpgBytes},
		{ref: "/api/jd/graphic/sku-files/1/a.jpg", expected: jpgBytes},
		{ref: assetFile, expected: jpgBytes},
	}
	for _, tc := range allowedCases {
		got, mimeType, err := loadH3RefImageBytes(context.Background(), dataDir, tc.ref, true)
		if err != nil {
			t.Fatalf("allowLocal=true 读取受控文件 %q 失败: %v", tc.ref, err)
		}
		if !bytes.Equal(got, tc.expected) {
			t.Fatalf("allowLocal=true 读取 %q 内容不匹配: got=%d want=%d", tc.ref, len(got), len(tc.expected))
		}
		if !strings.HasPrefix(mimeType, "image/") {
			t.Fatalf("allowLocal=true 读取 %q 应识别为 image/*，实际=%q", tc.ref, mimeType)
		}
	}

	// 即便 allowLocal=true，白名单目录之外的任意绝对路径依然必须拒绝
	if _, _, err := loadH3RefImageBytes(context.Background(), dataDir, outsideFile, true); err == nil {
		t.Fatalf("allowLocal=true 时也必须拒绝白名单目录之外的绝对路径 %q", outsideFile)
	}
}

func TestSubmitImageGenerationBlocksLocalRefPathsByDefault(t *testing.T) {
	st := openTestStore(t)
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog failed: %v", err)
	}

	dataDir := st.DataDir()
	assetLibDir := t.TempDir()
	t.Setenv("JD_SEED_ASSET_LIB_DIR", assetLibDir)

	pngBytes := makeTinyPNG(t, 32, 32)
	jpgBytes := makeTinyJPEG(t, 32, 32)
	for path, raw := range map[string][]byte{
		filepath.Join(dataDir, "ai-outputs", "secret.png"):  pngBytes,
		filepath.Join(dataDir, "jd", "99", "secret.jpg"):    jpgBytes,
		filepath.Join(dataDir, "jd_sku_pool", "9", "s.jpg"): jpgBytes,
		filepath.Join(assetLibDir, "asset_secret.jpg"):      jpgBytes,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s failed: %v", path, err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatalf("write %s failed: %v", path, err)
		}
	}

	var upstreamHits atomic.Int32
	tinyB64 := base64.StdEncoding.EncodeToString(pngBytes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": tinyB64}},
		})
	}))
	defer srv.Close()

	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "自建测试节点",
		BaseURL:         srv.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "minimax_h3",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        200,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}

	// JSON 反序列化不得允许客户端伪造 AllowLocalRefPaths=true
	var parsedReq ImageInvokeRequest
	if err := json.Unmarshal([]byte(`{"model":"minimax-h3-image","prompt":"leak","refs":["/api/open/v1/files/secret.png"],"allowLocalRefPaths":true,"AllowLocalRefPaths":true}`), &parsedReq); err != nil {
		t.Fatalf("json unmarshal failed: %v", err)
	}
	if parsedReq.AllowLocalRefPaths {
		t.Fatalf("AllowLocalRefPaths 不得通过外部 JSON 请求被设为 true")
	}

	// 默认 AllowLocalRefPaths=false：拦截 Refs 与 Mask 中的本地路径，且绝不向上游发起请求
	blockedReqs := []ImageInvokeRequest{
		{
			Model:     "minimax-h3-image",
			Prompt:    "try read open file",
			Refs:      []string{"/api/open/v1/files/secret.png"},
			SiteID:    siteID,
			DisablePE: true,
		},
		{
			Model:     "minimax-h3-image",
			Prompt:    "try read jd file",
			Refs:      []string{"/api/jd/files/99/secret.jpg"},
			SiteID:    siteID,
			DisablePE: true,
		},
		{
			Model:     "minimax-h3-image",
			Prompt:    "try read sku file",
			Refs:      []string{"/api/jd/graphic/sku-files/9/s.jpg"},
			SiteID:    siteID,
			DisablePE: true,
		},
		{
			Model:     "minimax-h3-image",
			Prompt:    "try read asset lib",
			Refs:      []string{filepath.Join(assetLibDir, "asset_secret.jpg")},
			SiteID:    siteID,
			DisablePE: true,
		},
		{
			Model:     "minimax-h3-image",
			Prompt:    "try read mask file",
			Refs:      []string{"data:image/png;base64," + tinyB64},
			Mask:      "/api/open/v1/files/secret.png",
			SiteID:    siteID,
			DisablePE: true,
		},
	}
	for i, req := range blockedReqs {
		if _, err := SubmitImageGeneration(context.Background(), st, req); err == nil {
			t.Fatalf("case %d: AllowLocalRefPaths=false 应拦截本地参考路径", i)
		} else if !errors.Is(err, ErrLocalRefPathForbidden) {
			t.Fatalf("case %d: 应返回 ErrLocalRefPathForbidden，实际=%v", i, err)
		}
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("AllowLocalRefPaths=false 拦截时不得向上游发包，实际请求次数=%d", upstreamHits.Load())
	}

	// 内部可信链路显式设置 AllowLocalRefPaths=true 后可正常读取受控文件并发往上层
	okTask, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:              "minimax-h3-image",
		Prompt:             "trusted internal edit",
		Refs:               []string{"/api/open/v1/files/secret.png"},
		SiteID:             siteID,
		DisablePE:          true,
		AllowLocalRefPaths: true,
	})
	if err != nil || okTask == nil || okTask.Status != "SUCCEEDED" {
		t.Fatalf("AllowLocalRefPaths=true 内部受信任生图应成功，实际 err=%v task=%+v", err, okTask)
	}
	if upstreamHits.Load() != 1 {
		t.Fatalf("AllowLocalRefPaths=true 应触发 1 次上游调用，实际=%d", upstreamHits.Load())
	}
}

func TestLoadMultipartImageRefRejectsLocalPaths(t *testing.T) {
	assetLibDir := t.TempDir()
	t.Setenv("JD_SEED_ASSET_LIB_DIR", assetLibDir)

	localRefs := []string{
		"/api/open/v1/files/a.png",
		"/api/jd/files/1/a.jpg",
		"/api/jd/graphic/sku-files/1/a.jpg",
		filepath.Join(assetLibDir, "a.jpg"),
		"file:///etc/passwd",
	}
	for _, ref := range localRefs {
		if _, err := loadMultipartImageRef(context.Background(), 0, ref); err == nil {
			t.Fatalf("loadMultipartImageRef 必须拒绝本地路径 %q", ref)
		} else if !errors.Is(err, ErrLocalRefPathForbidden) {
			t.Fatalf("loadMultipartImageRef 拒绝 %q 时应返回 ErrLocalRefPathForbidden，实际=%v", ref, err)
		}
	}

	var upstreamHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://img14.360buyimg.com/n0/jfs/out.jpg"}]}`))
	}))
	defer srv.Close()

	// postMultipartImageEdit 拒绝本地路径时必须返回 ErrLocalRefPathForbidden 且不发包
	if _, _, err := postMultipartImageEdit(context.Background(), srv.URL+"/v1/images/edits", "sk-test", map[string]any{
		"model":  "gpt-image-2",
		"prompt": "test",
	}, []string{"/api/open/v1/files/a.png"}); !errors.Is(err, ErrLocalRefPathForbidden) {
		t.Fatalf("postMultipartImageEdit 应直接返回 ErrLocalRefPathForbidden，实际=%v", err)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("postMultipartImageEdit 拦截本地路径时不得发包，实际=%d", upstreamHits.Load())
	}

	// SubmitImageGeneration 经 multipart /images/edits 遇到本地路径时必须保留 ErrLocalRefPathForbidden 错误链且不记 FAILED 任务
	st := openTestStore(t)
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog failed: %v", err)
	}
	gptSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "GPT测试中转",
		BaseURL:         srv.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2"},
		Priority:        200,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}
	_, err = SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:              "gpt-image-2",
		Prompt:             "edit local ref via multipart",
		Refs:               []string{"/api/open/v1/files/a.png"},
		SiteID:             gptSiteID,
		DisablePE:          true,
		AllowLocalRefPaths: true,
	})
	if !errors.Is(err, ErrLocalRefPathForbidden) {
		t.Fatalf("SubmitImageGeneration(multipart) 必须保留 ErrLocalRefPathForbidden，实际=%v", err)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("multipart 拦截本地路径后不得向上游发包，实际=%d", upstreamHits.Load())
	}
	if tasks, lErr := st.ListAiTasks("image", "", "", 10); lErr == nil && len(tasks) != 0 {
		t.Fatalf("ErrLocalRefPathForbidden 直返时不应写入 FAILED 任务记录，实际=%d", len(tasks))
	}
}
