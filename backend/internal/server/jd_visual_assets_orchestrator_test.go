package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func createTestPNGFile(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(path, encodeSolidTestPNG(t, w, h, c), 0o644); err != nil {
		t.Fatalf("write png failed: %v", err)
	}
}

func createTestJPEGFile(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 96}); err != nil {
		t.Fatalf("encode jpeg failed: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write jpeg failed: %v", err)
	}
}

func buildTestVisualAssetsPackDir(t *testing.T, withSubPack bool) string {
	t.Helper()
	root := t.TempDir()
	packDir := root
	if withSubPack {
		packDir = filepath.Join(root, "system_assets_pack")
	}

	poses := []map[string]any{
		{
			"pose_id":             "pose_full_front_01",
			"title":               "正面站姿行走 · 男 · 冲锋衣",
			"slot":                "FULL_BODY",
			"body_zone":           "upper_body",
			"shot_scale":          "FULL_BODY",
			"cate3":               "冲锋衣裤",
			"suitable_categories": []string{"冲锋衣裤"},
			"suitable_tags":       []string{"户外", "站姿"},
			"product_mode":        "wearable",
			"wireframe_path":      "/Volumes/H/运动户外_实拍资产库/pose_singles/FULL_BODY/pose_full_front_01.png",
			"gender":              "男",
			"age_group":           "young_adult",
			"camera_angle":        "平视正面",
			"head_direction":      "正前方",
			"hand_gesture":        "自然垂落",
			"has_prop":            false,
			"prop_generic_desc":   "",
			"expression_cue":      "自然平视微微笑意",
			"micro_action_cue":    "迈步摆臂自然",
			"has_back_pose":       false,
			"action_prompt_cn":    "全身正面站姿行走",
		},
		{
			"pose_id":          "pose_half_front_02",
			"slot":             "HALF_BODY",
			"cate3":            "冲锋衣裤",
			"product_mode":     "wearable",
			"wireframe_path":   "/Volumes/H/运动户外_实拍资产库/pose_singles/HALF_BODY/pose_half_front_02.png",
			"gender":           "男",
			"camera_angle":     "45度前侧",
			"head_direction":   "微侧左",
			"hand_gesture":     "轻整理拉链",
			"has_prop":         false,
			"has_back_pose":    false,
			"action_prompt_cn": "半身前侧整理防风拉链",
		},
		{
			"pose_id":           "pose_seated_03",
			"slot":              "DYNAMIC_SEATED",
			"cate3":             "冲锋衣裤",
			"product_mode":      "wearable",
			"wireframe_path":    "/Volumes/H/运动户外_实拍资产库/pose_singles/DYNAMIC_SEATED/pose_seated_03.png",
			"gender":            "女",
			"camera_angle":      "平视",
			"head_direction":    "微侧右",
			"hand_gesture":      "轻扶木椅",
			"has_prop":          true,
			"prop_generic_desc": "木质长椅",
			"has_back_pose":     false,
			"action_prompt_cn":  "七分身户外长椅动态坐姿",
		},
		{
			"pose_id":          "pose_pov_04",
			"slot":             "DETAIL_POV",
			"cate3":            "冲锋衣裤",
			"product_mode":     "wearable",
			"wireframe_path":   "/Volumes/H/运动户外_实拍资产库/pose_singles/DETAIL_POV/pose_pov_04.png",
			"gender":           "女",
			"camera_angle":     "近景俯拍",
			"head_direction":   "低头微侧",
			"hand_gesture":     "手部轻拉袖口魔术贴",
			"has_prop":         false,
			"has_back_pose":    false,
			"action_prompt_cn": "近景局部袖口调节特写",
		},
		{
			"pose_id":          "pose_back_05",
			"slot":             "FULL_BODY",
			"cate3":            "冲锋衣裤",
			"product_mode":     "wearable",
			"wireframe_path":   "/Volumes/H/运动户外_实拍资产库/pose_singles/FULL_BODY/pose_back_05.png",
			"gender":           "女",
			"camera_angle":     "背影后拍",
			"head_direction":   "背对镜头",
			"hand_gesture":     "自然垂落",
			"has_prop":         false,
			"has_back_pose":    true,
			"action_prompt_cn": "背面站姿展示背影版型",
		},
	}

	for _, p := range poses {
		slot := p["slot"].(string)
		pid := p["pose_id"].(string)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", slot, pid+".png"), 300, 400, color.RGBA{R: 40, G: 60, B: 80, A: 255})
	}
	poseIdxBytes, _ := json.MarshalIndent(poses, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), poseIdxBytes, 0o644)

	envs := []map[string]any{
		{
			"post_id":       "env_jacket_01",
			"cate3":         "冲锋衣裤",
			"product_mode":  "wearable",
			"path":          "/Volumes/H/运动户外_实拍资产库/env_sheets/env_env_jacket_01.png",
			"palettes":      []map[string]any{{"view": 1, "bg_upper": "#9AA4AE", "bg_lower": "#6F7478"}},
			"env_prompt_cn": "城市户外石板步道与灰墙自然光空镜",
		},
		{
			"post_id":       "env_lamp_02",
			"cate3":         "户外照明",
			"product_mode":  "object",
			"path":          "/Volumes/H/运动户外_实拍资产库/env_sheets/env_env_lamp_02.png",
			"palettes":      []map[string]any{{"view": 1, "bg_upper": "#4D555E", "bg_lower": "#33373D"}},
			"env_prompt_cn": "营地原木桌面与花岗岩地面户外空镜",
		},
	}
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "env_env_jacket_01.png"), 400, 300, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "env_env_lamp_02.png"), 400, 300, color.RGBA{R: 70, G: 80, B: 90, A: 255})
	envIdxBytes, _ := json.MarshalIndent(envs, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), envIdxBytes, 0o644)

	_ = os.MkdirAll(filepath.Join(packDir, "color_harmony"), 0o755)
	_ = os.WriteFile(filepath.Join(packDir, "color_harmony", "color_harmony_matrix.json"), []byte(`{
		"COLOR-DARK-TONE": {
			"id": "COLOR-DARK-TONE",
			"bucket": "dark_tone",
			"title": "深暗色主品协调配色卡",
			"label": "深暗色主品",
			"image_path": "color_harmony/COLOR-DARK-TONE.png",
			"inner_layer_hex": "#F5F5F3",
			"inner_layer_desc": "纯白打底",
			"secondary_garment_hex": "#E3DDD3",
			"secondary_garment_desc": "燕麦色长裤",
			"footwear_hex": "#D8D6D1",
			"footwear_desc": "灰白休闲鞋",
			"background_hex": "#D4D3CE",
			"background_desc": "浅灰水刷石墙面",
			"zone_overrides": {
				"headwear": {
					"outerwear_hex": "#E6E1D8",
					"outerwear_desc": "燕麦米外套",
					"inner_layer_hex": "#F7F7F5",
					"inner_layer_desc": "纯白打底",
					"secondary_garment_hex": "#5E646C",
					"secondary_garment_desc": "深灰休闲裤"
				}
			}
		}
	}`), 0o644)
	createTestPNGFile(t, filepath.Join(packDir, "color_harmony", "COLOR-DARK-TONE.png"), 240, 180, color.RGBA{R: 210, G: 205, B: 195, A: 255})

	_ = os.MkdirAll(filepath.Join(packDir, "cards", "personas"), 0o755)
	_ = os.MkdirAll(filepath.Join(packDir, "cards", "cameras"), 0o755)
	createTestPNGFile(t, filepath.Join(packDir, "cards", "personas", "PERSONA-p1.png"), 300, 400, color.RGBA{R: 180, G: 150, B: 130, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "cards", "cameras", "CAM-c1.png"), 400, 300, color.RGBA{R: 100, G: 110, B: 120, A: 255})
	_ = os.WriteFile(filepath.Join(packDir, "cards", "persona_cards.json"), []byte(`[{"id":"p1","title":"24岁清爽阳光男","gender":"男","age":"24岁","age_group":"young_adult","image_path":"cards/personas/PERSONA-p1.png","face_bone":"东亚青年骨相","hair":"短发","expression":"松弛自然","expression_management":"嘴角轻扬不僵笑","micro_action_rules":"自然抬手扶肩带","accessories":"无标腕表"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(packDir, "cards", "camera_lighting_cards.json"), []byte(`[{"id":"c1","title":"24mm户外漫射自然光","prompt_only":true,"image_path":"cards/cameras/CAM-c1.png","device":"24mm 广角直拍","dof":"深景深","light":"自然漫射光","color_rule":"准确还原"}]`), 0o644)

	return root
}

func zipDirToBytes(t *testing.T, rootDir string, extraEvilEntry bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if extraEvilEntry {
		fw, _ := zw.Create("../../evil.txt")
		_, _ = fw.Write([]byte("hack"))
	}
	err := filepath.Walk(rootDir, func(path string, info os.FileInfo, wErr error) error {
		if wErr != nil || info.IsDir() {
			return wErr
		}
		rel, _ := filepath.Rel(rootDir, path)
		fw, cErr := zw.Create(filepath.ToSlash(rel))
		if cErr != nil {
			return cErr
		}
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return rErr
		}
		_, wErr2 := fw.Write(raw)
		return wErr2
	})
	if err != nil {
		t.Fatalf("zip failed: %v", err)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func copyFileForTest(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s failed: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("mkdir %s failed: %v", dst, err)
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		t.Fatalf("write %s failed: %v", dst, err)
	}
}

func TestGoCompose2x2Wireframes2400x3200(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 4)
	for i := 0; i < 4; i++ {
		p := filepath.Join(dir, "pose_"+string(rune('1'+i))+".png")
		createTestPNGFile(t, p, 300, 400, color.RGBA{R: uint8(30 + i*30), G: 60, B: 90, A: 255})
		paths[i] = p
	}
	dataURI, err := composePosePathsTo2x2DataURI(paths, 2400, 3200)
	if err != nil {
		t.Fatalf("compose failed: %v", err)
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURI, prefix) {
		t.Fatalf("expected png data URI, got prefix: %s", dataURI[:32])
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURI, prefix))
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png decode failed: %v", err)
	}
	if img.Bounds().Dx() != 2400 || img.Bounds().Dy() != 3200 {
		t.Fatalf("expected 2400x3200, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestVisualAssetsAPIImportAndOrchestratorPipeline(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "app.db")
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	// 部署真实 prompt_orchestrator.py 到测试 DataDir 以验证端到端挂载与执行
	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	realPy := filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py")
	realRes := filepath.Join(realSkillRoot, "resources", "default_assets.json")
	realMd := filepath.Join(realSkillRoot, "SKILL.md")
	if _, statErr := os.Stat(realPy); statErr != nil {
		t.Fatalf("missing prompt_orchestrator.py at %s: %v", realPy, statErr)
	}
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, realPy, filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, realRes, filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, realMd, filepath.Join(testSkillRoot, "SKILL.md"))

	const jwtSecret = "test-jwt-secret-123456"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()

	// 验证内置挂载了 jd-graphic-prompt-orchestrator
	skills, _ := st.ListCenterSkills()
	var mountedOrch *model.CenterSkill
	for i := range skills {
		if skills[i].SkillCode == SkillCodeJdGraphicPromptOrchestrator {
			mountedOrch = &skills[i]
			break
		}
	}
	if mountedOrch == nil || !mountedOrch.Enabled || mountedOrch.Name != "图文Prompt编排" {
		t.Fatalf("expected jd-graphic-prompt-orchestrator mounted & enabled, got: %+v", mountedOrch)
	}

	users, err := st.ListUsers()
	if err != nil {
		t.Fatalf("list users failed: %v", err)
	}
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	if adminUser == nil {
		t.Fatalf("expected seeded admin user in %+v", users)
	}
	token, err := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	if err != nil {
		t.Fatalf("sign token failed: %v", err)
	}

	handler := srv.Handler()
	authReq := func(method, target string, body io.Reader, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, body)
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. 测试 Zip Slip 拦截
	packRoot := buildTestVisualAssetsPackDir(t, true)
	evilZip := zipDirToBytes(t, packRoot, true)
	var mBody bytes.Buffer
	mw := multipart.NewWriter(&mBody)
	fw, _ := mw.CreateFormFile("file", "evil.zip")
	_, _ = fw.Write(evilZip)
	_ = mw.Close()
	recEvil := authReq(http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", &mBody, mw.FormDataContentType())
	if recEvil.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on zip slip, got %d: %s", recEvil.Code, recEvil.Body.String())
	}

	// 2. 测试合法 .zip（含 system_assets_pack/）导入
	cleanZip := zipDirToBytes(t, packRoot, false)
	var zipBody bytes.Buffer
	zw := multipart.NewWriter(&zipBody)
	zfw, _ := zw.CreateFormFile("file", "system_pack.zip")
	_, _ = zfw.Write(cleanZip)
	_ = zw.Close()
	recZip := authReq(http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", &zipBody, zw.FormDataContentType())
	if recZip.Code != http.StatusOK {
		t.Fatalf("zip import failed (%d): %s", recZip.Code, recZip.Body.String())
	}
	var zipResp struct {
		Code int `json:"code"`
		Data struct {
			Imported int `json:"imported"`
			Total    int `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recZip.Body.Bytes(), &zipResp)
	if zipResp.Data.Imported != 10 || zipResp.Data.Total != 10 {
		t.Fatalf("unexpected zip import counts: %+v", zipResp.Data)
	}

	// 3. 测试 localDir 幂等直导与 replaceAll=true 清空旧资产重建
	localPayload, _ := json.Marshal(map[string]any{"localDir": packRoot})
	recLocal := authReq(http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", bytes.NewReader(localPayload), "application/json")
	if recLocal.Code != http.StatusOK {
		t.Fatalf("localDir import failed (%d): %s", recLocal.Code, recLocal.Body.String())
	}
	var localResp struct {
		Data struct {
			Imported int `json:"imported"`
			Updated  int `json:"updated"`
			Total    int `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recLocal.Body.Bytes(), &localResp)
	if localResp.Data.Imported != 0 || localResp.Data.Updated != 10 {
		t.Fatalf("expected idempotent update=10, got %+v", localResp.Data)
	}

	replacePayload, _ := json.Marshal(map[string]any{"localDir": packRoot, "replaceAll": true})
	recReplace := authReq(http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", bytes.NewReader(replacePayload), "application/json")
	if recReplace.Code != http.StatusOK {
		t.Fatalf("replaceAll import failed (%d): %s", recReplace.Code, recReplace.Body.String())
	}
	var repResp struct {
		Data struct {
			Purged   int64 `json:"purged"`
			Imported int   `json:"imported"`
			Total    int   `json:"total"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recReplace.Body.Bytes(), &repResp)
	if repResp.Data.Purged != 10 || repResp.Data.Imported != 10 || repResp.Data.Total != 10 {
		t.Fatalf("expected purge=10 import=10 total=10, got %+v", repResp.Data)
	}

	// 验证 color_harmony / persona_card / camera_card 均已托管实图且支持 bodyZone 过滤
	for _, kind := range []string{"color_harmony", "persona_card", "camera_card"} {
		recK := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind="+kind, nil, "")
		if recK.Code != http.StatusOK {
			t.Fatalf("list %s failed: %d", kind, recK.Code)
		}
		var kResp struct {
			Data struct {
				Items []model.JdVisualAssetItem `json:"items"`
			} `json:"data"`
		}
		_ = json.Unmarshal(recK.Body.Bytes(), &kResp)
		if len(kResp.Data.Items) != 1 || kResp.Data.Items[0].FileURL == "" {
			t.Fatalf("expected staged fileUrl for %s, got %+v", kind, kResp.Data.Items)
		}
		rf := authReq(http.MethodGet, kResp.Data.Items[0].FileURL, nil, "")
		if rf.Code != http.StatusOK {
			t.Fatalf("serve %s image failed: %d", kind, rf.Code)
		}
	}
	recZone := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=pose_single&bodyZone=upper_body", nil, "")
	if recZone.Code != http.StatusOK || !strings.Contains(recZone.Body.String(), "pose:pose_full_front_01") {
		t.Fatalf("bodyZone filter failed: %d %s", recZone.Code, recZone.Body.String())
	}

	// 4. 测试静态图片读取及路径穿越防御
	recList := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=pose_single", nil, "")
	if recList.Code != http.StatusOK {
		t.Fatalf("list failed (%d): %s", recList.Code, recList.Body.String())
	}
	var listResp struct {
		Data struct {
			Items []model.JdVisualAssetItem `json:"items"`
			Stats model.JdVisualAssetStats  `json:"stats"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listResp)
	if len(listResp.Data.Items) != 5 {
		t.Fatalf("expected 5 poses, got %d", len(listResp.Data.Items))
	}
	recFile := authReq(http.MethodGet, listResp.Data.Items[0].FileURL, nil, "")
	if recFile.Code != http.StatusOK || !strings.HasPrefix(recFile.Header().Get("Content-Type"), "image/") {
		t.Fatalf("serve file failed: code=%d ct=%s", recFile.Code, recFile.Header().Get("Content-Type"))
	}
	if gotCC := recFile.Header().Get("Cache-Control"); gotCC != "private, max-age=604800" {
		t.Fatalf("expected Cache-Control private, max-age=604800, got %q", gotCC)
	}
	if gotETag := strings.TrimSpace(recFile.Header().Get("ETag")); gotETag == "" {
		t.Fatalf("expected non-empty ETag header for visual asset file")
	}
	recTrav := authReq(http.MethodGet, "/api/jd/graphic/visual-assets/files/pose_single/..%2Findex_snapshot.json", nil, "")
	if recTrav.Code != http.StatusBadRequest && recTrav.Code != http.StatusNotFound {
		t.Fatalf("expected traversal rejection, got %d", recTrav.Code)
	}

	// 5. 测试 preview-prompt 联动（含穿戴 has_back=false、器物路由、useVisualAssets=false 降级）
	jacketID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-JACKET-01",
		SkuName: "户外防风防水硬壳冲锋衣男",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "藏青色硬壳冲锋衣，正面防水拉链",
		},
	})
	if err != nil {
		t.Fatalf("save jacket sku failed: %v", err)
	}

	// 5.1 测试显式 single 模式 preview-prompt 联动（含穿戴 has_back=false、shots_plan、single_prompts、实图卡牌）
	prevBody, _ := json.Marshal(map[string]any{"slotIndex": 1, "useVisualAssets": true, "mode": "single"})
	recPrev := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", bytes.NewReader(prevBody), "application/json")
	if recPrev.Code != http.StatusOK {
		t.Fatalf("preview-prompt failed (%d): %s", recPrev.Code, recPrev.Body.String())
	}
	var prevResp struct {
		Data struct {
			Version          string                   `json:"version"`
			Mode             string                   `json:"mode"`
			BodyZone         string                   `json:"body_zone"`
			RouteMode        string                   `json:"routeMode"`
			UsedOrchestrator bool                     `json:"usedOrchestrator"`
			GridPrompt       string                   `json:"grid_prompt"`
			ShotsPlan        []JdOrchestratorShotPlan `json:"shots_plan"`
			SinglePrompts    map[string]string        `json:"single_prompts"`
			SelectedAssets   struct {
				PoseUIDs     []string       `json:"pose_uids"`
				UsedPoseGrid bool           `json:"used_pose_grid"`
				UsedEnvSheet bool           `json:"used_env_sheet"`
				PersonaCard  map[string]any `json:"persona_card"`
				CameraCard   map[string]any `json:"camera_card"`
				ColorCard    map[string]any `json:"color_card"`
				Poses        []struct {
					AssetUID    string `json:"assetUid"`
					HasBackPose bool   `json:"hasBackPose"`
					FileURL     string `json:"fileUrl"`
				} `json:"poses"`
			} `json:"selected_assets"`
			RecommendedLora struct {
				Role string `json:"role"`
			} `json:"recommended_lora"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recPrev.Body.Bytes(), &prevResp)
	if !prevResp.Data.UsedOrchestrator || prevResp.Data.Mode != "single" || prevResp.Data.RouteMode != "wearable-single-4ref" {
		t.Fatalf("expected orchestrator single mode wearable-single-4ref, got used=%v mode=%s route=%s body=%s", prevResp.Data.UsedOrchestrator, prevResp.Data.Mode, prevResp.Data.RouteMode, recPrev.Body.String())
	}
	if strings.Contains(recPrev.Body.String(), "<Picture") || !strings.Contains(prevResp.Data.SinglePrompts["shot_1"], "@图1") {
		t.Fatalf("expected single mode prompts to use @图1..@图N without <Picture, got: %s", prevResp.Data.SinglePrompts["shot_1"])
	}
	if prevResp.Data.Version == "" || prevResp.Data.BodyZone != "upper_body" || len(prevResp.Data.ShotsPlan) != 4 || len(prevResp.Data.SinglePrompts) < 4 {
		t.Fatalf("unexpected single orchestrator payload: version=%s zone=%s shots=%d singles=%d", prevResp.Data.Version, prevResp.Data.BodyZone, len(prevResp.Data.ShotsPlan), len(prevResp.Data.SinglePrompts))
	}
	if prevResp.Data.SelectedAssets.PersonaCard["fileUrl"] == nil || prevResp.Data.SelectedAssets.CameraCard["fileUrl"] == nil || prevResp.Data.SelectedAssets.ColorCard["fileUrl"] == nil {
		t.Fatalf("expected persona/camera/color fileUrl in selected_assets: %+v", prevResp.Data.SelectedAssets)
	}
	if prevResp.Data.RecommendedLora.Role != "ootd" || !prevResp.Data.SelectedAssets.UsedPoseGrid || !prevResp.Data.SelectedAssets.UsedEnvSheet {
		t.Fatalf("unexpected orchestrator selection: %+v", prevResp.Data)
	}
	for _, p := range prevResp.Data.SelectedAssets.Poses {
		if p.HasBackPose || p.AssetUID == "pose:pose_back_05" {
			t.Fatalf("has_back=false must exclude back pose, got: %+v", p)
		}
		if p.FileURL == "" {
			t.Fatalf("expected enriched fileUrl on pose %+v", p)
		}
	}

	// 5.2 显式 mode=grid 兼容测试（5～9 独立参考图弹性路由：1 多视图 + 0～4 软线稿 + 4 空镜）
	assertValidWearableGridResp := func(label string, rec *httptest.ResponseRecorder) {
		if rec.Code != http.StatusOK {
			t.Fatalf("%s failed (%d): %s", label, rec.Code, rec.Body.String())
		}
		var gr struct {
			Data struct {
				Mode       string `json:"mode"`
				RouteMode  string `json:"routeMode"`
				PoseCount  int    `json:"pose_count"`
				RefsCount  int    `json:"refs_count"`
				GridPrompt string `json:"grid_prompt"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &gr); err != nil {
			t.Fatalf("%s decode failed: %v", label, err)
		}
		if gr.Data.Mode != "grid" {
			t.Fatalf("%s expected mode=grid, got %q", label, gr.Data.Mode)
		}
		if gr.Data.PoseCount < 0 || gr.Data.PoseCount > 4 || gr.Data.RefsCount != 5+gr.Data.PoseCount {
			t.Fatalf("%s unexpected elastic counts: pose_count=%d refs_count=%d route=%q", label, gr.Data.PoseCount, gr.Data.RefsCount, gr.Data.RouteMode)
		}
		wantRoute := "wearable-9ref"
		if gr.Data.PoseCount == 0 {
			wantRoute = "wearable-5ref"
		} else if gr.Data.PoseCount <= 3 {
			wantRoute = fmt.Sprintf("wearable-elastic-%dref", 5+gr.Data.PoseCount)
		}
		if gr.Data.RouteMode != wantRoute {
			t.Fatalf("%s expected routeMode=%q, got %q", label, wantRoute, gr.Data.RouteMode)
		}
		for idxTag := 1; idxTag <= gr.Data.RefsCount; idxTag++ {
			wantTag := fmt.Sprintf("@图%d", idxTag)
			if !strings.Contains(gr.Data.GridPrompt, wantTag) {
				t.Fatalf("%s grid_prompt missing %s (refs=%d): %s", label, wantTag, gr.Data.RefsCount, gr.Data.GridPrompt)
			}
		}
		if outOfBounds := fmt.Sprintf("@图%d", gr.Data.RefsCount+1); strings.Contains(gr.Data.GridPrompt, outOfBounds) {
			t.Fatalf("%s grid_prompt unexpectedly referenced out-of-bounds %s (refs=%d)", label, outOfBounds, gr.Data.RefsCount)
		}
		if strings.Contains(rec.Body.String(), "<Picture") {
			t.Fatalf("%s must not expose raw <Picture: %s", label, rec.Body.String())
		}
	}
	gridBody, _ := json.Marshal(map[string]any{"slotIndex": 1, "useVisualAssets": true, "mode": "grid"})
	recGrid := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", bytes.NewReader(gridBody), "application/json")
	assertValidWearableGridResp("grid preview-prompt compat", recGrid)
	// 5.2b 未传 mode 时默认走 grid 四宫格模式
	defaultGridBody, _ := json.Marshal(map[string]any{"slotIndex": 1, "useVisualAssets": true})
	recDefaultGrid := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", bytes.NewReader(defaultGridBody), "application/json")
	assertValidWearableGridResp("default grid preview-prompt", recDefaultGrid)

	// 器物路由（户外照明）不得挂载人体线稿，推荐 stilllife
	lampID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-LAMP-01",
		SkuName: "户外强光感应头灯夜钓露营灯",
		CatL1:   "运动户外",
		CatL2:   "户外装备/旅行用品",
		CatL3:   "户外照明",
	})
	if err != nil {
		t.Fatalf("save lamp sku failed: %v", err)
	}
	recLamp := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(lampID)+"/preview-prompt", bytes.NewReader(prevBody), "application/json")
	if recLamp.Code != http.StatusOK {
		t.Fatalf("lamp preview failed: %d %s", recLamp.Code, recLamp.Body.String())
	}
	var lampResp struct {
		Data struct {
			ProductMode     string `json:"productMode"`
			RouteMode       string `json:"routeMode"`
			RecommendedLora struct {
				Role string `json:"role"`
			} `json:"recommended_lora"`
			SelectedAssets struct {
				UsedPoseGrid bool `json:"used_pose_grid"`
				UsedEnvSheet bool `json:"used_env_sheet"`
			} `json:"selected_assets"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recLamp.Body.Bytes(), &lampResp)
	if lampResp.Data.ProductMode != "object" || lampResp.Data.SelectedAssets.UsedPoseGrid || lampResp.Data.RecommendedLora.Role != "stilllife" {
		t.Fatalf("unexpected lamp routing: %+v", lampResp.Data)
	}

	// 测试 useVisualAssets=false 关闭资产库降级
	noAssetBody, _ := json.Marshal(map[string]any{"slotIndex": 2, "useVisualAssets": false})
	recNoAsset := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", bytes.NewReader(noAssetBody), "application/json")
	if recNoAsset.Code != http.StatusOK {
		t.Fatalf("no-asset preview failed: %d", recNoAsset.Code)
	}
	if strings.Contains(recNoAsset.Body.String(), "<Picture") || strings.Contains(recNoAsset.Body.String(), "@图2") || strings.Contains(recNoAsset.Body.String(), "@图3") {
		t.Fatalf("clean-1ref mode must use @图1 only and not reference @图2/@图3 or <Picture")
	}

	// 6. 测试脚本缺失时 orchestrateJdPostWithSkill 平稳回退至 compileJdFourGridPostPrompt + [mvRef]
	_ = os.Remove(filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	skuItem, _ := st.GetJdSkuPoolItem(jacketID)
	fallbackRes := srv.orchestrateJdPostWithSkill(
		context.Background(),
		*skuItem,
		*skuItem.Multiview,
		nil,
		"data:image/png;base64,MVREF",
		1,
		true,
		0,
		"grid",
		"multi_angle",
		false,
	)
	if fallbackRes.UsedOrchestrator || fallbackRes.Input.RouteMode != "fallback-1ref" || len(fallbackRes.Input.Refs) != 1 || fallbackRes.Input.Refs[0] != "data:image/png;base64,MVREF" {
		t.Fatalf("unexpected fallback result: %+v", fallbackRes)
	}

	// 7. 测试 DELETE /api/jd/graphic/visual-assets 一键彻底清空视觉资产库
	recPurge := authReq(http.MethodDelete, "/api/jd/graphic/visual-assets", nil, "")
	if recPurge.Code != http.StatusOK {
		t.Fatalf("purge all visual assets failed (%d): %s", recPurge.Code, recPurge.Body.String())
	}
	var purgeResp struct {
		Data struct {
			Purged int64                    `json:"purged"`
			Stats  model.JdVisualAssetStats `json:"stats"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recPurge.Body.Bytes(), &purgeResp)
	if purgeResp.Data.Purged <= 0 || purgeResp.Data.Stats.Total != 0 {
		t.Fatalf("expected purged > 0 and stats.Total == 0, got %+v", purgeResp.Data)
	}
}

func strconvInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestVisualAssetsV31SplitRulesAndFilters(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")
	// 切换为 v3.1 拆分纯文本 camera_rules.json + lighting_rules.json，并追加多视角 env_index.json
	_ = os.Remove(filepath.Join(packDir, "cards", "camera_lighting_cards.json"))
	_ = os.WriteFile(filepath.Join(packDir, "cards", "camera_rules.json"), []byte(`[
		{"id":"CAM-RULE-FULL","title":"35mm全身户外直拍","body_zones":["upper_body","lower_body"],"shot_scales":["FULL_BODY"],"focal_length":"35mm","dof":"f/4自然景深","shooting_rule":"全身构图留白10%","prompt_only":true}
	]`), 0o644)
	_ = os.WriteFile(filepath.Join(packDir, "cards", "lighting_rules.json"), []byte(`[
		{"id":"LIGHT-OVERCAST","title":"阴天漫射自然光","lighting_tag":"overcast_soft","color_temperature":"5600K","light":"均匀阴天漫射光","exposure_rule":"不过曝暗部有细节","prompt_only":true}
	]`), 0o644)
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "ENV-TRAIL-001_V1.png"), 400, 300, color.RGBA{R: 110, G: 120, B: 130, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "ENV-TRAIL-001_V2.png"), 400, 300, color.RGBA{R: 115, G: 125, B: 135, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "ENV-TRAIL-001_V3.png"), 400, 300, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "ENV-TRAIL-001_V4.png"), 400, 300, color.RGBA{R: 125, G: 135, B: 145, A: 255})
	createTestPNGFile(t, filepath.Join(packDir, "env_sheets", "ENV-SINGLE-001.png"), 400, 300, color.RGBA{R: 95, G: 105, B: 115, A: 255})
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), []byte(`[
		{"asset_uid":"env:ENV-TRAIL-001_V1","title":"林间步道正面","scene_group_id":"ENV-TRAIL-001","view_index":1,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["冲锋衣裤"],"product_mode":"wearable","file_path":"env_sheets/ENV-TRAIL-001_V1.png","env_prompt_cn":"林间石板步道正视角"},
		{"asset_uid":"env:ENV-TRAIL-001_V2","title":"林间步道侧景","scene_group_id":"ENV-TRAIL-001","view_index":2,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["冲锋衣裤"],"product_mode":"wearable","file_path":"env_sheets/ENV-TRAIL-001_V2.png","env_prompt_cn":"林间石板步道侧视角"},
		{"asset_uid":"env:ENV-TRAIL-001_V3","title":"林间步道远景","scene_group_id":"ENV-TRAIL-001","view_index":3,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["冲锋衣裤"],"product_mode":"wearable","file_path":"env_sheets/ENV-TRAIL-001_V3.png","env_prompt_cn":"林间石板步道远视角"},
		{"asset_uid":"env:ENV-TRAIL-001_V4","title":"林间步道近景","scene_group_id":"ENV-TRAIL-001","view_index":4,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["冲锋衣裤"],"product_mode":"wearable","file_path":"env_sheets/ENV-TRAIL-001_V4.png","env_prompt_cn":"林间石板步道近视角"},
		{"asset_uid":"env:ENV-SINGLE-001","title":"固定户外木桌","scene_group_id":"ENV-SINGLE-001","view_index":1,"lighting_tag":"overcast_soft","env_variant":"single","suitable_categories":["户外照明"],"product_mode":"object","file_path":"env_sheets/ENV-SINGLE-001.png","env_prompt_cn":"单张固定桌面空镜"}
	]`), 0o644)

	// 补充静物 POSE-OBJ-* 构图稿与人设九视图提示词 TXT 文件校验
	createTestPNGFile(t, filepath.Join(packDir, "pose_singles", "OBJ_HERO", "POSE-OBJ-HERO-001.png"), 300, 400, color.RGBA{R: 250, G: 250, B: 250, A: 255})
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), []byte(`[
		{"pose_id":"pose_full_front_01","title":"正面站姿行走 · 男","slot":"FULL_BODY","body_zone":"upper_body","shot_scale":"FULL_BODY","product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/FULL_BODY/pose_full_front_01.png","action_prompt_cn":"正面站姿行走"},
		{"pose_id":"pose_seated_03","title":"坐姿长椅 · 女","slot":"DYNAMIC_SEATED","body_zone":"upper_body","shot_scale":"SEATED_FULL","product_mode":"wearable","gender":"女","age_group":"young_adult","wireframe_path":"pose_singles/DYNAMIC_SEATED/pose_seated_03.png","action_prompt_cn":"坐姿长椅"},
		{"pose_id":"POSE-OBJ-HERO-001","title":"静物台面35°几何占位","slot":"OBJ_HERO","body_zone":"object","shot_scale":"OBJ_HERO","product_mode":"object","gender":"none","age_group":"all","wireframe_path":"pose_singles/OBJ_HERO/POSE-OBJ-HERO-001.png","action_prompt_cn":"台面35度通用几何占位体块"}
	]`), 0o644)
	_ = os.WriteFile(filepath.Join(packDir, "cards", "personas", "PERSONA-p1-MULTIVIEW-PROMPT.txt"), []byte("九视图写实模特档案板提示词测试正文"), 0o644)
	_ = os.WriteFile(filepath.Join(packDir, "cards", "persona_cards.json"), []byte(`[{"id":"p1","title":"24岁清爽阳光男","gender":"男","age":"24岁","age_group":"young_adult","image_path":"cards/personas/PERSONA-p1.png","multiview_prompt_file":"cards/personas/PERSONA-p1-MULTIVIEW-PROMPT.txt","distilled_appearance_cn":"自然东亚青年骨相","expression_management":"嘴角轻扬","micro_action_rules":"双手自然垂落"}]`), 0o644)

	const jwtSecret = "test-jwt-secret-v31"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()
	users, _ := st.ListUsers()
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	token, _ := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	handler := srv.Handler()
	authReq := func(method, target string, body io.Reader, ct string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, body)
		req.Header.Set("Authorization", "Bearer "+token)
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	impBody, _ := json.Marshal(map[string]any{"localDir": packRoot, "replaceAll": true})
	recImp := authReq(http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", bytes.NewReader(impBody), "application/json")
	if recImp.Code != http.StatusOK {
		t.Fatalf("v3.1 import-bundle failed (%d): %s", recImp.Code, recImp.Body.String())
	}
	var impResp struct {
		Data struct {
			Stats model.JdVisualAssetStats `json:"stats"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recImp.Body.Bytes(), &impResp)
	stData := impResp.Data.Stats
	if stData.CameraCount != 1 || stData.LightingCount != 1 || stData.EnvCount != 5 || stData.SceneGroupCount != 2 {
		t.Fatalf("v3.1 stats mismatch: %+v", stData)
	}
	// 验证实景空镜组按 <sceneGroupID>/ 子目录隔离存放与读取（已无损瘦身为 .jpg，同时保持旧 .png 路由兼容）
	groupedFile := filepath.Join(st.JdVisualAssetsDir(), "env_sheet", "ENV-TRAIL-001", "ENV-TRAIL-001_V1.jpg")
	if _, statErr := os.Stat(groupedFile); statErr != nil {
		t.Fatalf("expected env_sheet file under group subdir %s: %v", groupedFile, statErr)
	}
	recGroupFile := authReq(http.MethodGet, "/api/jd/graphic/visual-assets/files/env_sheet/ENV-TRAIL-001/ENV-TRAIL-001_V1.png", nil, "")
	if recGroupFile.Code != http.StatusOK {
		t.Fatalf("expected 200 for grouped env file, got %d: %s", recGroupFile.Code, recGroupFile.Body.String())
	}

	// 验证 camera_card & lighting_rule 为纯文本无配图，且 env_sheet 带 sceneGroupId/viewIndex/lightingTag/envVariant
	recCam := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=camera_card&shotScale=FULL_BODY", nil, "")
	if recCam.Code != http.StatusOK || !strings.Contains(recCam.Body.String(), "CAM-RULE-FULL") || strings.Contains(recCam.Body.String(), "CAM-c1.png") {
		t.Fatalf("pure-text camera_card filter failed: %d %s", recCam.Code, recCam.Body.String())
	}
	recLight := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=lighting_rule", nil, "")
	if recLight.Code != http.StatusOK || !strings.Contains(recLight.Body.String(), "LIGHT-OVERCAST") {
		t.Fatalf("lighting_rule query failed: %d %s", recLight.Code, recLight.Body.String())
	}
	recPose := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=pose_single&gender=male&ageGroup=young_adult&shotScale=FULL_BODY", nil, "")
	if recPose.Code != http.StatusOK || !strings.Contains(recPose.Body.String(), "pose:pose_full_front_01") || strings.Contains(recPose.Body.String(), "pose:pose_seated_03") {
		t.Fatalf("pose gender/ageGroup/shotScale filter failed: %d %s", recPose.Code, recPose.Body.String())
	}
	recObjPose := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=pose_single&gender=none&shotScale=OBJ_HERO", nil, "")
	if recObjPose.Code != http.StatusOK || !strings.Contains(recObjPose.Body.String(), "pose:POSE-OBJ-HERO-001") || strings.Contains(recObjPose.Body.String(), "pose:pose_full_front_01") {
		t.Fatalf("stilllife pose gender=none & shotScale=OBJ_HERO filter failed: %d %s", recObjPose.Code, recObjPose.Body.String())
	}
	recEnv := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=env_sheet&envVariant=multi_angle", nil, "")
	if recEnv.Code != http.StatusOK || !strings.Contains(recEnv.Body.String(), `"sceneGroupId":"ENV-TRAIL-001"`) || !strings.Contains(recEnv.Body.String(), `"viewIndex":2`) || !strings.Contains(recEnv.Body.String(), `"envVariant":"multi_angle"`) || strings.Contains(recEnv.Body.String(), "ENV-SINGLE-001") {
		t.Fatalf("env envVariant=multi_angle metadata missing or unfiltered: %d %s", recEnv.Code, recEnv.Body.String())
	}
	recEnvSingle := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=env_sheet&envVariant=single", nil, "")
	if recEnvSingle.Code != http.StatusOK || !strings.Contains(recEnvSingle.Body.String(), "ENV-SINGLE-001") || strings.Contains(recEnvSingle.Body.String(), "ENV-TRAIL-001") {
		t.Fatalf("env envVariant=single filter failed: %d %s", recEnvSingle.Code, recEnvSingle.Body.String())
	}
	recPersona := authReq(http.MethodGet, "/api/jd/graphic/visual-assets?kind=persona_card", nil, "")
	if recPersona.Code != http.StatusOK || !strings.Contains(recPersona.Body.String(), "九视图写实模特档案板提示词测试正文") {
		t.Fatalf("persona multiview_prompt_cn fallback read failed: %d %s", recPersona.Code, recPersona.Body.String())
	}

	// 验证静物 SKU 在含 POSE-OBJ-* 与多视角空镜时预演返回 object-single-3ref 与 envMode/fusionMode
	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	lampID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-OBJ-3REF-01",
		SkuName: "户外强光感应头灯夜钓露营灯",
		CatL1:   "运动户外",
		CatL2:   "户外装备/旅行用品",
		CatL3:   "户外照明",
	})
	if err != nil {
		t.Fatalf("save lamp sku failed: %v", err)
	}
	prevLampBody, _ := json.Marshal(map[string]any{"slotIndex": 1, "useVisualAssets": true, "envMode": "single", "mode": "single"})
	recLampPrev := authReq(http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(lampID)+"/preview-prompt", bytes.NewReader(prevLampBody), "application/json")
	if recLampPrev.Code != http.StatusOK {
		t.Fatalf("lamp preview failed (%d): %s", recLampPrev.Code, recLampPrev.Body.String())
	}
	if !strings.Contains(recLampPrev.Body.String(), `"routeMode":"object-single-3ref"`) || !strings.Contains(recLampPrev.Body.String(), `"fusionMode":"object-single-3ref"`) || !strings.Contains(recLampPrev.Body.String(), `"pose:POSE-OBJ-HERO-001"`) {
		t.Fatalf("expected object-single-3ref with POSE-OBJ-HERO-001, got: %s", recLampPrev.Body.String())
	}
	if !strings.Contains(recLampPrev.Body.String(), `"zoom_factor"`) || !strings.Contains(recLampPrev.Body.String(), `"composition_rule"`) {
		t.Fatalf("expected photographer zoom_factor & composition_rule in preview shots_plan, got: %s", recLampPrev.Body.String())
	}

	// 验证 composed_preview 静态路由可安全提供重排线稿与取景器预览图访问
	compDir := filepath.Join(st.JdVisualAssetsDir(), "composed_preview", "sku_test_slot_1")
	createTestPNGFile(t, filepath.Join(compDir, "shot_01_viewfinder.png"), 64, 64, color.RGBA{R: 255, G: 224, B: 90, A: 255})
	recCompFile := authReq(http.MethodGet, "/api/jd/graphic/visual-assets/files/composed_preview/sku_test_slot_1/shot_01_viewfinder.png", nil, "")
	if recCompFile.Code != http.StatusOK {
		t.Fatalf("expected 200 for composed_preview file, got %d: %s", recCompFile.Code, recCompFile.Body.String())
	}

	// 验证整组启停与整组删除 API（自动清理组子目录）
	recDisableGrp := authReq(http.MethodPatch, "/api/jd/graphic/visual-assets/scene-groups/ENV-TRAIL-001/enabled", strings.NewReader(`{"enabled":false}`), "application/json")
	if recDisableGrp.Code != http.StatusOK || !strings.Contains(recDisableGrp.Body.String(), `"updated":4`) {
		t.Fatalf("disable scene group failed: %d %s", recDisableGrp.Code, recDisableGrp.Body.String())
	}
	recEnableGrp := authReq(http.MethodPatch, "/api/jd/graphic/visual-assets/scene-groups/ENV-TRAIL-001/enabled", strings.NewReader(`{"enabled":true}`), "application/json")
	if recEnableGrp.Code != http.StatusOK || !strings.Contains(recEnableGrp.Body.String(), `"updated":4`) {
		t.Fatalf("enable scene group failed: %d %s", recEnableGrp.Code, recEnableGrp.Body.String())
	}
	recDelGrp := authReq(http.MethodDelete, "/api/jd/graphic/visual-assets/scene-groups/ENV-TRAIL-001", nil, "")
	if recDelGrp.Code != http.StatusOK || !strings.Contains(recDelGrp.Body.String(), `"deletedCount":4`) {
		t.Fatalf("delete scene group failed: %d %s", recDelGrp.Code, recDelGrp.Body.String())
	}
	if _, statErr := os.Stat(filepath.Join(st.JdVisualAssetsDir(), "env_sheet", "ENV-TRAIL-001")); !os.IsNotExist(statErr) {
		t.Fatalf("expected empty scene group directory ENV-TRAIL-001 to be removed, statErr=%v", statErr)
	}
}

func TestOrchestratorV32MultimodalReintegrationAndSkipped(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	// 部署真实 prompt_orchestrator.py 与 v3.1/v3.2 资产包
	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")
	createTestPNGFile(t, filepath.Join(packDir, "pose_singles", "FULL_BODY", "pose_stand_replace.png"), 300, 400, color.RGBA{R: 50, G: 70, B: 90, A: 255})
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), []byte(`[
		{"pose_id":"pose_full_front_01","title":"正面站姿行走 · 男","slot":"FULL_BODY","body_zone":"upper_body","shot_scale":"FULL_BODY","product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/FULL_BODY/pose_full_front_01.png","action_prompt_cn":"正面站姿行走"},
		{"pose_id":"pose_half_front_02","title":"胸上整理 · 男","slot":"HALF_BODY","body_zone":"upper_body","shot_scale":"CHEST_HALF","product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/HALF_BODY/pose_half_front_02.png","action_prompt_cn":"半身整理领口"},
		{"pose_id":"pose_seated_bench_03","title":"公园长椅坐姿 · 男","slot":"DYNAMIC_SEATED","body_zone":"upper_body","shot_scale":"SEATED_FULL","requires_seating":true,"has_baked_bench":true,"product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/DYNAMIC_SEATED/pose_seated_03.png","action_prompt_cn":"公园木条长椅坐姿"},
		{"pose_id":"pose_stand_replace","title":"林间侧身站姿 · 男","slot":"FULL_BODY","body_zone":"upper_body","shot_scale":"THREE_QUARTER","product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/FULL_BODY/pose_stand_replace.png","action_prompt_cn":"林间侧身七分站姿"},
		{"pose_id":"pose_pov_04","title":"袖口局部微距","slot":"DETAIL_POV","body_zone":"upper_body","shot_scale":"MACRO_DETAIL","product_mode":"wearable","gender":"男","age_group":"young_adult","wireframe_path":"pose_singles/DETAIL_POV/pose_pov_04.png","action_prompt_cn":"近景局部袖口微距"}
	]`), 0o644)

	var vlmCallCount atomic.Int64
	var imageCallCount atomic.Int64
	var mockMode atomic.Value
	mockMode.Store("OK")

	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/v1/chat/completions") || strings.HasSuffix(r.URL.Path, "/chat/completions") {
			vlmCallCount.Add(1)
			modeStr, _ := mockMode.Load().(string)
			if modeStr == "SKIP" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"decision":"SKIP","skip_reason":"图中为365nm紫光翡翠鉴定手电筒，当前户外空镜均不匹配室内暗光鉴定场景","product_visual_facts":"紫光手电筒","env_visual_facts":"户外步道","selected_env_uid":"","replace_seated_poses":false,"shots":[]}`,
						},
					}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"decision":"OK","skip_reason":"","product_visual_facts":"纯黑圆领套头卫衣，无拉链无风帽","env_visual_facts":"城市灰墙步道，无木条长椅","selected_env_uid":"","replace_seated_poses":true,"shots":[{"shot_index":1,"integrated_prompt":"<Picture 1> 穿纯黑圆领套头卫衣，<Picture 5> 越界应剔除","head_and_gaze":"头颈微偏12°平视镜头","action_and_hands":"单手自然插裤袋"},{"shot_index":2,"integrated_prompt":"@图1 圆领罗纹领口整理，不看镜头","head_and_gaze":"转头40°低眸看袖口，不看镜头","action_and_hands":"轻挽罗纹袖口"},{"shot_index":3,"integrated_prompt":"@图1 侧身漫步实拍","head_and_gaze":"侧头50°望向侧前方远景，不看镜头","action_and_hands":"步态自然摆臂"},{"shot_index":4,"integrated_prompt":"@图1 面料毛圈与罗纹微距，无头禁人脸","head_and_gaze":"无头微距禁人脸","action_and_hands":"局部面料特写"}]}`,
					},
				}},
			})
			return
		}
		imageCallCount.Add(1)
		http.Error(w, "image api must not be called in skipped test", http.StatusInternalServerError)
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockVlmGateway",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Enabled:         true,
		Priority:        1,
	})
	// 配置 jd_graphic 默认 PromptGenModel 为 gemini-4-argon
	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "gemini-4-argon",
		ImageModel:       "gpt-image-2",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "admin")

	const jwtSecret = "test-jwt-secret-v32"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()
	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "v32-test"); iErr != nil {
		t.Fatalf("import failed: %v", iErr)
	}

	users, _ := st.ListUsers()
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	token, _ := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	handler := srv.Handler()

	// 1. 测试决策 OK：重写 Prompt + 替换长椅坐姿 + 裁剪越界引用 + 缓存复用
	sweatshirtID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-CREW-01",
		SkuName: "官方黑色圆领套头卫衣男",
		CatL1:   "运动户外",
		CatL2:   "运动服饰",
		CatL3:   "卫衣/套头衫",
		Multiview: &model.JdSkuMultiview{
			Status:    "ready",
			LabelMode: "none",
			HasSide:   true,
			HasBack:   false,
			Summary:   "纯黑圆领套头卫衣",
		},
	})
	if err != nil {
		t.Fatalf("save sweatshirt failed: %v", err)
	}
	rec1 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(sweatshirtID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "mode": "single"})
	if rec1.Code != http.StatusOK {
		t.Fatalf("v3.2 preview failed: %d %s", rec1.Code, rec1.Body.String())
	}
	body1 := rec1.Body.String()
	if !strings.Contains(body1, `"multimodalUsed":true`) || !strings.Contains(body1, `"纯黑圆领套头卫衣，无拉链无风帽"`) || !strings.Contains(body1, `"head_and_gaze":"转头40°低眸看袖口，不看镜头"`) {
		t.Fatalf("expected multimodal v3.2 fields in preview response, got: %s", body1)
	}
	if strings.Contains(body1, "@图5") || strings.Contains(body1, "<Picture 5>") || strings.Contains(body1, "pose:pose_seated_bench_03") {
		t.Fatalf("expected out-of-range @图5 stripped and seated pose replaced, got: %s", body1)
	}
	if vlmCallCount.Load() != 1 {
		t.Fatalf("expected 1 VLM call on first preview, got %d", vlmCallCount.Load())
	}

	// 第二次调用相同 SKU 必须命中磁盘缓存，不再重复请求 VLM
	rec2 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(sweatshirtID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "mode": "single"})
	if rec2.Code != http.StatusOK || vlmCallCount.Load() != 1 {
		t.Fatalf("expected cache hit on second preview (vlm calls=%d), got code=%d", vlmCallCount.Load(), rec2.Code)
	}

	// 第三次跨槽位（slotIndex=2）即使 skipStage2WhenMultiviewReady=false（模拟正式生图），也应直接复用入库的商品/空镜真值，不再重复调 VLM
	updatedSweat, _ := st.GetJdSkuPoolItem(sweatshirtID)
	if updatedSweat == nil || updatedSweat.Multiview == nil || updatedSweat.Multiview.HasVisibleLogo == nil {
		t.Fatalf("expected Stage-2 VLM to persist logo evidence into jd_sku_pool.multiview: %+v", updatedSweat)
	}
	resSlot2 := srv.orchestrateJdPostWithSkill(context.Background(), *updatedSweat, *updatedSweat.Multiview, nil, "", 2, true, 0, "grid", "multi_angle", false)
	if resSlot2.Skipped || !resSlot2.MultimodalUsed || vlmCallCount.Load() != 1 {
		t.Fatalf("expected cross-slot DB persistence reuse without VLM call (vlm calls=%d, skipped=%v, mm=%v)", vlmCallCount.Load(), resSlot2.Skipped, resSlot2.MultimodalUsed)
	}

	// 2. 测试决策 SKIP：preview 与 generate-post 均返回 skipped=true 且零 4K 生图 API 调用
	// 2a. 第一层 Python 直接拦截室内特种器材 365nm 紫光鉴玉灯 -> SKIPPED
	mvDir := filepath.Join(st.DataDir(), "jd_sku_pool")
	uvID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-UV-365NM",
		SkuName: "365nm强光紫光灯照玉石翡翠鉴定专用手电筒",
		CatL1:   "运动户外",
		CatL2:   "户外照明",
		CatL3:   "户外照明",
		Multiview: &model.JdSkuMultiview{
			Status:    "ready",
			LabelMode: "none",
			Summary:   "365nm紫光手电筒",
		},
	})
	if err != nil {
		t.Fatalf("save uv sku failed: %v", err)
	}
	uvMvPNG := filepath.Join(mvDir, strconvInt64(uvID), "mv_uv.png")
	createTestPNGFile(t, uvMvPNG, 400, 225, color.RGBA{R: 30, G: 30, B: 40, A: 255})
	uvItem, _ := st.GetJdSkuPoolItem(uvID)
	uvItem.Multiview.URL = "/api/jd/graphic/sku-files/" + strconvInt64(uvID) + "/mv_uv.png"
	_, _ = st.SaveJdSkuPoolItem(*uvItem)

	recPySkip := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(uvID)+"/preview-prompt", token, map[string]any{"slotIndex": 1})
	if recPySkip.Code != http.StatusOK || !strings.Contains(recPySkip.Body.String(), `"skipped":true`) {
		t.Fatalf("expected Stage-1 Python preview skipped=true, got %d %s", recPySkip.Code, recPySkip.Body.String())
	}

	// 2b. 第二层 VLM 看图核验拦截（mockMode=SKIP）-> preview 与 generate-post 均返回 SKIPPED 且不调用生图
	mockMode.Store("SKIP")
	vlmSkipID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-VLM-SKIP-02",
		SkuName: "户外防风保暖冲锋衣女款",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:    "ready",
			LabelMode: "none",
			Summary:   "冲锋衣测试",
		},
	})
	if err != nil {
		t.Fatalf("save vlmSkip sku failed: %v", err)
	}
	mvPNG := filepath.Join(mvDir, strconvInt64(vlmSkipID), "mv_skip.png")
	createTestPNGFile(t, mvPNG, 400, 225, color.RGBA{R: 30, G: 30, B: 40, A: 255})
	skipItem, _ := st.GetJdSkuPoolItem(vlmSkipID)
	skipItem.Multiview.URL = "/api/jd/graphic/sku-files/" + strconvInt64(vlmSkipID) + "/mv_skip.png"
	_, _ = st.SaveJdSkuPoolItem(*skipItem)

	recSkipPrev := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(vlmSkipID)+"/preview-prompt", token, map[string]any{"slotIndex": 1})
	if recSkipPrev.Code != http.StatusOK || !strings.Contains(recSkipPrev.Body.String(), `"skipped":true`) || !strings.Contains(recSkipPrev.Body.String(), `"multimodalUsed":true`) {
		t.Fatalf("expected VLM preview skipped=true & multimodalUsed=true, got %d %s", recSkipPrev.Code, recSkipPrev.Body.String())
	}

	recSkipGen := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(vlmSkipID)+"/generate-post", token, map[string]any{"slotIndex": 1})
	if recSkipGen.Code != http.StatusOK || !strings.Contains(recSkipGen.Body.String(), `"skipped":true`) || !strings.Contains(recSkipGen.Body.String(), `"status":"SKIPPED"`) {
		t.Fatalf("expected generate-post SKIPPED gracefully, got %d %s", recSkipGen.Code, recSkipGen.Body.String())
	}
	if imageCallCount.Load() != 0 {
		t.Fatalf("SKIPPED sku must NEVER invoke 4K image generation, got calls=%d", imageCallCount.Load())
	}
}

func TestParseVlmOrchestrateRespRawNewlines(t *testing.T) {
	raw := "```json\n{\n  \"decision\": \"OK\",\n  \"product_visual_facts\": \"圆领套头毛衣\n无拉链无风帽\",\n  \"env_visual_facts\": \"户外草地\",\n  \"shots\": [\n    {\"shot_index\": 1, \"integrated_prompt\": \"@图1 实拍第一行\n第二行动作\", \"head_and_gaze\": \"平视\", \"action_and_hands\": \"自然垂手\"}\n  ]\n}\n```"
	parsed, err := parseVlmOrchestrateResp(raw)
	if err != nil {
		t.Fatalf("expected raw-newline JSON to parse cleanly, got %v", err)
	}
	if parsed.Decision != "OK" || len(parsed.Shots) != 1 || !strings.Contains(parsed.Shots[0].IntegratedPrompt, "第二行动作") {
		t.Fatalf("unexpected parsed result: %+v", parsed)
	}
}

func TestJdVisualAssetsStrictProductModeAndFourViewSceneGroup(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	const jwtSecret = "test-jwt-secret-strict-mode"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()

	users, _ := st.ListUsers()
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	token, _ := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	handler := srv.Handler()

	// 1. 仅导入 wearable 穿戴类空镜（无任何 object 空镜）
	wearOnlyRoot := buildTestVisualAssetsPackDir(t, true)
	wearOnlyPack := filepath.Join(wearOnlyRoot, "system_assets_pack")
	_ = os.WriteFile(filepath.Join(wearOnlyPack, "env_sheets", "env_index.json"), []byte(`[
		{"asset_uid":"env:ENV-JACKET-ONLY_V1","title":"冲锋衣城市步道 · 视角 01/04","scene_group_id":"ENV-JACKET-ONLY","view_index":1,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["冲锋衣裤"],"product_mode":"wearable","file_path":"env_sheets/env_env_jacket_01.png","env_prompt_cn":"城市步道"}
	]`), 0o644)
	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(wearOnlyRoot, "wear-only"); iErr != nil {
		t.Fatalf("import wear-only failed: %v", iErr)
	}

	headlampID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-TANLUFENG-01",
		SkuName: "探路蜂户外强光头灯",
		CatL1:   "运动户外",
		CatL2:   "户外照明",
		CatL3:   "户外照明",
	})
	if err != nil {
		t.Fatalf("save headlamp sku failed: %v", err)
	}
	recObjSkip := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(headlampID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true})
	if recObjSkip.Code != http.StatusOK {
		t.Fatalf("headlamp preview failed: %d %s", recObjSkip.Code, recObjSkip.Body.String())
	}
	var skipObjResp struct {
		Data struct {
			Status      string `json:"status"`
			Skipped     bool   `json:"skipped"`
			SkipReason  string `json:"skipReason"`
			ProductMode string `json:"productMode"`
			BodyZone    string `json:"bodyZone"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recObjSkip.Body.Bytes(), &skipObjResp)
	if !skipObjResp.Data.Skipped || skipObjResp.Data.Status != "SKIPPED" || skipObjResp.Data.ProductMode != "object" || !strings.Contains(skipObjResp.Data.SkipReason, "户外照明") {
		t.Fatalf("expected object SKU without object env to SKIPPED cleanly, got: %+v (%s)", skipObjResp.Data, recObjSkip.Body.String())
	}

	// 2. 仅导入 object 器物空镜时，wearable 商品也必须返回 SKIPPED
	objOnlyRoot := buildTestVisualAssetsPackDir(t, true)
	objOnlyPack := filepath.Join(objOnlyRoot, "system_assets_pack")
	_ = os.WriteFile(filepath.Join(objOnlyPack, "env_sheets", "env_index.json"), []byte(`[
		{"asset_uid":"env:ENV-LAMP-ONLY_V1","title":"营地木桌 · 视角 01/02","scene_group_id":"ENV-LAMP-ONLY","view_index":1,"lighting_tag":"overcast_soft","env_variant":"multi_angle","suitable_categories":["户外照明"],"product_mode":"object","file_path":"env_sheets/env_env_lamp_02.png","env_prompt_cn":"户外木桌"}
	]`), 0o644)
	recImpObj := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", token, map[string]any{"localDir": objOnlyRoot, "replaceAll": true})
	if recImpObj.Code != http.StatusOK {
		t.Fatalf("import obj-only failed (%d): %s", recImpObj.Code, recImpObj.Body.String())
	}

	jacketID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-WEAR-SKIP-01",
		SkuName: "户外防风硬壳冲锋衣男",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	})
	if err != nil {
		t.Fatalf("save jacket sku failed: %v", err)
	}
	recWearSkip := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true})
	if recWearSkip.Code != http.StatusOK || !strings.Contains(recWearSkip.Body.String(), `"skipped":true`) || !strings.Contains(recWearSkip.Body.String(), `"status":"SKIPPED"`) {
		t.Fatalf("expected wearable SKU without wearable env to SKIPPED, got %d %s", recWearSkip.Code, recWearSkip.Body.String())
	}

	// 3. 场景组固定输出 4 张图：6 视角取 V1..V4，2 视角轮换补齐 4 镜，single 模式 4 镜共用同张且 env_title 清洗后缀
	fullRoot := buildTestVisualAssetsPackDir(t, true)
	fullPack := filepath.Join(fullRoot, "system_assets_pack")
	envList := make([]map[string]any, 0, 8)
	for vi := 1; vi <= 6; vi++ {
		fname := "ENV-PARK-001_V" + strconvInt64(int64(vi)) + ".png"
		createTestPNGFile(t, filepath.Join(fullPack, "env_sheets", fname), 400, 300, color.RGBA{R: uint8(100 + vi*10), G: 120, B: 130, A: 255})
		envList = append(envList, map[string]any{
			"asset_uid":           "env:ENV-PARK-001_V" + strconvInt64(int64(vi)),
			"title":               "城市公园步道 · 视角 0" + strconvInt64(int64(vi)) + "/06",
			"scene_group_id":      "ENV-PARK-001",
			"view_index":          vi,
			"lighting_tag":        "overcast_soft",
			"env_variant":         "multi_angle",
			"suitable_categories": []string{"冲锋衣裤"},
			"product_mode":        "wearable",
			"file_path":           "env_sheets/" + fname,
			"env_prompt_cn":       "公园步道实景视角",
		})
	}
	for vi := 1; vi <= 2; vi++ {
		fname := "ENV-CAMP-001_V" + strconvInt64(int64(vi)) + ".png"
		createTestPNGFile(t, filepath.Join(fullPack, "env_sheets", fname), 400, 300, color.RGBA{R: uint8(60 + vi*10), G: 70, B: 80, A: 255})
		envList = append(envList, map[string]any{
			"asset_uid":           "env:ENV-CAMP-001_V" + strconvInt64(int64(vi)),
			"title":               "营地原木桌面 · 视角 0" + strconvInt64(int64(vi)) + "/02",
			"scene_group_id":      "ENV-CAMP-001",
			"view_index":          vi,
			"lighting_tag":        "overcast_soft",
			"env_variant":         "multi_angle",
			"suitable_categories": []string{"户外照明"},
			"product_mode":        "object",
			"file_path":           "env_sheets/" + fname,
			"env_prompt_cn":       "营地原木桌面空镜",
		})
	}
	envBytes, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(fullPack, "env_sheets", "env_index.json"), envBytes, 0o644)
	recImpFull := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", token, map[string]any{"localDir": fullRoot, "replaceAll": true})
	if recImpFull.Code != http.StatusOK {
		t.Fatalf("import full-group failed (%d): %s", recImpFull.Code, recImpFull.Body.String())
	}

	type previewFourViewResp struct {
		Data struct {
			Status         string                   `json:"status"`
			Skipped        bool                     `json:"skipped"`
			ShotsPlan      []JdOrchestratorShotPlan `json:"shots_plan"`
			SelectedAssets struct {
				EnvGroupViews []struct {
					AssetUID     string `json:"assetUid"`
					AssetUIDSnk  string `json:"asset_uid"`
					Title        string `json:"title"`
					FileURL      string `json:"fileUrl"`
					FileURLSnk   string `json:"file_url"`
					SceneGroupID string `json:"sceneGroupId"`
					ViewIndex    int    `json:"viewIndex"`
				} `json:"env_group_views"`
			} `json:"selected_assets"`
		} `json:"data"`
	}

	// 3a. 6 视角 wearable multi_angle -> 固定 4 镜无放回抽取 4 个不重复视角（view_index 严格升序），title 清洗
	recWearMA := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "envMode": "multi_angle"})
	if recWearMA.Code != http.StatusOK {
		t.Fatalf("wear multi_angle failed: %d %s", recWearMA.Code, recWearMA.Body.String())
	}
	var wearMAResp previewFourViewResp
	_ = json.Unmarshal(recWearMA.Body.Bytes(), &wearMAResp)
	if wearMAResp.Data.Skipped || len(wearMAResp.Data.ShotsPlan) != 4 || len(wearMAResp.Data.SelectedAssets.EnvGroupViews) != 4 {
		t.Fatalf("expected 4 shots & 4 env_group_views, got shots=%d views=%d body=%s", len(wearMAResp.Data.ShotsPlan), len(wearMAResp.Data.SelectedAssets.EnvGroupViews), recWearMA.Body.String())
	}
	seenWearViews := make(map[int]bool, 4)
	for i := 0; i < 4; i++ {
		sp := wearMAResp.Data.ShotsPlan[i]
		gv := wearMAResp.Data.SelectedAssets.EnvGroupViews[i]
		if sp.ViewIndex < 1 || sp.ViewIndex > 6 || seenWearViews[sp.ViewIndex] || gv.ViewIndex != sp.ViewIndex {
			t.Fatalf("shot %d expected distinct viewIndex in 1..6, got shot=%d gv=%d seen=%v", i+1, sp.ViewIndex, gv.ViewIndex, seenWearViews)
		}
		seenWearViews[sp.ViewIndex] = true
		if sp.EnvTitle != "城市公园步道" || gv.Title != "城市公园步道" {
			t.Fatalf("shot %d expected cleaned title '城市公园步道', got sp=%q gv=%q", i+1, sp.EnvTitle, gv.Title)
		}
		if gv.AssetUID == "" || gv.AssetUIDSnk == "" || gv.FileURL == "" || gv.FileURLSnk == "" {
			t.Fatalf("shot %d missing dual-case fields on env_group_views: %+v", i+1, gv)
		}
	}

	// 3b. 2 视角 object multi_angle -> 按序轮换补齐 4 镜头 [V1, V2, V1, V2]
	recObjMA := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(headlampID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "envMode": "multi_angle"})
	if recObjMA.Code != http.StatusOK {
		t.Fatalf("obj multi_angle failed: %d %s", recObjMA.Code, recObjMA.Body.String())
	}
	var objMAResp previewFourViewResp
	_ = json.Unmarshal(recObjMA.Body.Bytes(), &objMAResp)
	if objMAResp.Data.Skipped || len(objMAResp.Data.ShotsPlan) != 4 || len(objMAResp.Data.SelectedAssets.EnvGroupViews) != 4 {
		t.Fatalf("expected 4 shots & 4 env_group_views for object, got shots=%d views=%d", len(objMAResp.Data.ShotsPlan), len(objMAResp.Data.SelectedAssets.EnvGroupViews))
	}
	wantObjViews := []int{1, 2, 1, 2}
	for i := 0; i < 4; i++ {
		if objMAResp.Data.ShotsPlan[i].ViewIndex != wantObjViews[i] || objMAResp.Data.SelectedAssets.EnvGroupViews[i].ViewIndex != wantObjViews[i] {
			t.Fatalf("object shot %d expected rotated view %d, got shot=%d gv=%d", i+1, wantObjViews[i], objMAResp.Data.ShotsPlan[i].ViewIndex, objMAResp.Data.SelectedAssets.EnvGroupViews[i].ViewIndex)
		}
		if objMAResp.Data.ShotsPlan[i].EnvTitle != "营地原木桌面" {
			t.Fatalf("expected cleaned object env_title '营地原木桌面', got %q", objMAResp.Data.ShotsPlan[i].EnvTitle)
		}
	}

	// 3c. single 模式 -> 4 镜共用同张空镜且 env_group_views 长度仍为 4
	recWearSingle := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(jacketID)+"/preview-prompt", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "envMode": "single"})
	if recWearSingle.Code != http.StatusOK {
		t.Fatalf("wear single failed: %d %s", recWearSingle.Code, recWearSingle.Body.String())
	}
	var wearSingleResp previewFourViewResp
	_ = json.Unmarshal(recWearSingle.Body.Bytes(), &wearSingleResp)
	if len(wearSingleResp.Data.SelectedAssets.EnvGroupViews) != 4 || len(wearSingleResp.Data.ShotsPlan) != 4 {
		t.Fatalf("single mode must also emit 4 env_group_views and 4 shots, got views=%d shots=%d", len(wearSingleResp.Data.SelectedAssets.EnvGroupViews), len(wearSingleResp.Data.ShotsPlan))
	}
	firstUID := wearSingleResp.Data.ShotsPlan[0].EnvUID
	for i := 0; i < 4; i++ {
		if wearSingleResp.Data.ShotsPlan[i].EnvUID != firstUID || wearSingleResp.Data.SelectedAssets.EnvGroupViews[i].AssetUID != firstUID {
			t.Fatalf("single mode shot %d expected shared env %q, got sp=%q gv=%q", i+1, firstUID, wearSingleResp.Data.ShotsPlan[i].EnvUID, wearSingleResp.Data.SelectedAssets.EnvGroupViews[i].AssetUID)
		}
	}
}

func TestJdVisualAssetsApplyVlmReintegrationCrossModeGuardAndGroupViews(t *testing.T) {
	snap := &model.JdVisualAssetSnapshot{
		EnvSheets: []model.JdVisualAssetSnapshotEnv{
			{AssetUID: "env:OBJ-1", Title: "营地木桌 · 视角 01/02", SceneGroupID: "GRP-OBJ", ViewIndex: 1, ProductMode: "object", FilePath: "/tmp/obj1.png", FileURL: "/f/obj1.png"},
			{AssetUID: "env:WEAR-5", Title: "冲锋衣林道 · 视角 05/06", SceneGroupID: "GRP-WEAR", ViewIndex: 5, ProductMode: "wearable", FilePath: "/tmp/w5.png", FileURL: "/f/w5.png"},
			{AssetUID: "env:WEAR-2", Title: "冲锋衣林道 · 视角 02/06", SceneGroupID: "GRP-WEAR", ViewIndex: 2, ProductMode: "wearable", FilePath: "/tmp/w2.png", FileURL: "/f/w2.png"},
			{AssetUID: "env:WEAR-OBJ-MIX", Title: "错误形态同组 · 视角 03/06", SceneGroupID: "GRP-WEAR", ViewIndex: 3, ProductMode: "object", FilePath: "/tmp/mix.png", FileURL: "/f/mix.png"},
			{AssetUID: "env:WEAR-4", Title: "冲锋衣林道 · 视角 04/06", SceneGroupID: "GRP-WEAR", ViewIndex: 4, ProductMode: "wearable", FilePath: "/tmp/w4.png", FileURL: "/f/w4.png"},
			{AssetUID: "env:WEAR-1", Title: "冲锋衣林道 · 视角 01/06", SceneGroupID: "GRP-WEAR", ViewIndex: 1, ProductMode: "wearable", FilePath: "/tmp/w1.png", FileURL: "/f/w1.png"},
			{AssetUID: "env:WEAR-3", Title: "冲锋衣林道 · 视角 03/06", SceneGroupID: "GRP-WEAR", ViewIndex: 3, ProductMode: "wearable", FilePath: "/tmp/w3.png", FileURL: "/f/w3.png"},
		},
	}

	// 1. 跨形态改选拦截：object 商品不可被 VLM 改选成 wearable 空镜
	objOut := &rawPromptOrchestratorStdout{ProductMode: "object", EnvSheetPath: "/tmp/obj1.png"}
	objShots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, EnvUID: "env:OBJ-1", EnvTitle: "营地木桌", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 2, EnvUID: "env:OBJ-1", EnvTitle: "营地木桌", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 3, EnvUID: "env:OBJ-1", EnvTitle: "营地木桌", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 4, EnvUID: "env:OBJ-1", EnvTitle: "营地木桌", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
	}
	objSel := map[string]any{}
	objSingles := map[string]string{}
	applyVlmReintegrationResult(&vlmOrchestrateReintegrationResp{
		Decision:       "OK",
		SelectedEnvUID: "env:WEAR-1",
		Shots:          []vlmOrchestrateShotResp{{ShotIndex: 1, IntegratedPrompt: "@图1 测试"}},
	}, "gemini-4-argon", snap, objOut, "multi_angle", "object", false, &objShots, objSingles, objSel)
	if objShots[0].EnvUID != "env:OBJ-1" || objOut.EnvSheetPath != "/tmp/obj1.png" {
		t.Fatalf("cross-mode SelectedEnvUID must be ignored, got envUID=%s path=%s", objShots[0].EnvUID, objOut.EnvSheetPath)
	}

	// 2. 同形态 VLM 改选：过滤 ProductMode + 组内无放回抽取 4 张不重复视角按 ViewIndex 升序分配 + 清洗 EnvTitle + 输出 4 项 env_group_views + 跨组切景清空旧 EnvVisualFacts
	wearOut := &rawPromptOrchestratorStdout{ProductMode: "wearable", EnvSheetPath: "/tmp/other.png"}
	wearShots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, EnvUID: "env:OTHER", SceneGroupID: "GRP-OLD-PARKING", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 2, EnvUID: "env:OTHER", SceneGroupID: "GRP-OLD-PARKING", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 3, EnvUID: "env:OTHER", SceneGroupID: "GRP-OLD-PARKING", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 4, EnvUID: "env:OTHER", SceneGroupID: "GRP-OLD-PARKING", ViewIndex: 1, RefRoles: []string{"multiview", "env"}},
	}
	wearSel := map[string]any{}
	wearSingles := map[string]string{}
	wearSummary := applyVlmReintegrationResult(&vlmOrchestrateReintegrationResp{
		Decision:       "OK",
		EnvVisualFacts: "旧空镜：开阔沥青铺装地面带白色标线",
		SelectedEnvUID: "env:WEAR-1",
		Shots:          []vlmOrchestrateShotResp{{ShotIndex: 1, IntegratedPrompt: "@图1 测试"}},
	}, "gemini-4-argon", snap, wearOut, "multi_angle", "upper_body", false, &wearShots, wearSingles, wearSel)
	if wearSummary == nil || wearSummary.EnvVisualFacts != "" {
		t.Fatalf("expected EnvVisualFacts cleared after cross-group env switch, got %+v", wearSummary)
	}

	// 3. 同组内视角微调切换（SceneGroupID 相同）保留 EnvVisualFacts
	sameGroupOut := &rawPromptOrchestratorStdout{ProductMode: "wearable", EnvSheetPath: "/tmp/w2.png"}
	sameGroupShots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, EnvUID: "env:WEAR-2", SceneGroupID: "GRP-WEAR", ViewIndex: 2, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 2, EnvUID: "env:WEAR-2", SceneGroupID: "GRP-WEAR", ViewIndex: 2, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 3, EnvUID: "env:WEAR-2", SceneGroupID: "GRP-WEAR", ViewIndex: 2, RefRoles: []string{"multiview", "env"}},
		{ShotIndex: 4, EnvUID: "env:WEAR-2", SceneGroupID: "GRP-WEAR", ViewIndex: 2, RefRoles: []string{"multiview", "env"}},
	}
	sameGroupSummary := applyVlmReintegrationResult(&vlmOrchestrateReintegrationResp{
		Decision:       "OK",
		EnvVisualFacts: "林间石板步道与竹林漫射天光",
		SelectedEnvUID: "env:WEAR-1",
	}, "gemini-4-argon", snap, sameGroupOut, "multi_angle", "upper_body", false, &sameGroupShots, map[string]string{}, map[string]any{})
	if sameGroupSummary == nil || sameGroupSummary.EnvVisualFacts != "林间石板步道与竹林漫射天光" {
		t.Fatalf("expected EnvVisualFacts preserved on same-group switch, got %+v", sameGroupSummary)
	}

	seenViews := make(map[int]bool)
	prevView := 0
	for i := 0; i < 4; i++ {
		vi := wearShots[i].ViewIndex
		if wearShots[i].SceneGroupID != "GRP-WEAR" || wearShots[i].EnvUID == "env:WEAR-OBJ-MIX" || wearShots[i].EnvTitle != "冲锋衣林道" {
			t.Fatalf("shot %d mismatch: got uid=%s group=%s title=%q", i+1, wearShots[i].EnvUID, wearShots[i].SceneGroupID, wearShots[i].EnvTitle)
		}
		if vi <= prevView || seenViews[vi] || vi < 1 || vi > 5 {
			t.Fatalf("shot %d expected strictly increasing distinct view_index in 1..5, got %d (prev=%d)", i+1, vi, prevView)
		}
		seenViews[vi] = true
		prevView = vi
	}
	gvRaw, ok := wearSel["env_group_views"].([]map[string]any)
	if !ok || len(gvRaw) != 4 {
		t.Fatalf("expected 4 env_group_views in enrichedSel, got %T %+v", wearSel["env_group_views"], wearSel["env_group_views"])
	}
	for i := 0; i < 4; i++ {
		if gvRaw[i]["assetUid"] != wearShots[i].EnvUID || gvRaw[i]["title"] != "冲锋衣林道" {
			t.Fatalf("env_group_views[%d] mismatch: %+v", i, gvRaw[i])
		}
	}
}

func TestJdVisualAssetsColorCategoryIsolationAndStorage(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "test.db")
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: dataDir})
	if err != nil {
		t.Fatalf("open store failed: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-secret-color-cat", "")
	packRoot := filepath.Join(dataDir, "pack_color_cat")
	packSub := filepath.Join(packRoot, "03_system_assets_pack")

	createTestPNGFile(t, filepath.Join(packSub, "color_harmony", "通用基础色桶", "COLOR-COOL-OUTDOOR.png"), 16, 16, color.RGBA{91, 120, 136, 255})
	createTestPNGFile(t, filepath.Join(packSub, "color_harmony", "冲锋衣裤", "冲锋衣裤_色卡_005.png"), 16, 16, color.RGBA{104, 130, 150, 255})
	createTestPNGFile(t, filepath.Join(packSub, "color_harmony", "跑步鞋", "跑步鞋_色卡_001.png"), 16, 16, color.RGBA{42, 44, 48, 255})

	matrix := map[string]any{
		"COLOR-COOL-OUTDOOR": map[string]any{
			"seq":       1,
			"asset_uid": "color:COLOR-COOL-OUTDOOR",
			"bucket":    "cool_outdoor",
			"title":     "冷调户外主品配色方案（通用兜底）",
			"label":     "冷调户外主品",
			"cat_l3":    "通用基础",
			"file_path": "color_harmony/通用基础色桶/COLOR-COOL-OUTDOOR.png",
			"zone_overrides": map[string]any{
				"upper_body": map[string]any{"upper_garment_hex": "#5B7888"},
				"footwear":   map[string]any{"footwear_hex": "#5B7888"},
			},
		},
		"COLOR-DYN-005": map[string]any{
			"seq":       5,
			"asset_uid": "color:COLOR-DYN-005",
			"bucket":    "dyn_hue_06_muted_upper_body_005",
			"title":     "冲锋衣裤 · 青蓝柔调上装配色方案",
			"label":     "青蓝柔调 · 上装协调配色",
			"cat_l3":    "冲锋衣裤",
			"file_path": "color_harmony/冲锋衣裤/冲锋衣裤_色卡_005.png",
			"zone_overrides": map[string]any{
				"upper_body": map[string]any{"upper_garment_hex": "#688296"},
				"footwear":   map[string]any{"footwear_hex": "#688296"},
			},
		},
		"COLOR-DYN-006": map[string]any{
			"seq":       1,
			"asset_uid": "color:COLOR-DYN-006",
			"bucket":    "dyn_dark_neutral_footwear_006",
			"title":     "跑步鞋 · 深炭黑调鞋靴配色方案",
			"label":     "深炭黑调 · 鞋靴协调配色",
			"cat_l3":    "跑步鞋",
			"file_path": "color_harmony/跑步鞋/跑步鞋_色卡_001.png",
			"zone_overrides": map[string]any{
				"footwear": map[string]any{"footwear_hex": "#2A2C30"},
			},
		},
	}
	matBytes, _ := json.MarshalIndent(matrix, "", "  ")
	if wErr := os.WriteFile(filepath.Join(packSub, "color_harmony", "color_harmony_matrix.json"), matBytes, 0o644); wErr != nil {
		t.Fatalf("write matrix failed: %v", wErr)
	}

	imp, _, skip, stats, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "test-color-cat")
	if iErr != nil {
		t.Fatalf("ImportJdVisualAssetsFromLocalDir failed: %v", iErr)
	}
	if imp != 3 || skip != 0 {
		t.Fatalf("expected imported=3 skipped=0, got imp=%d skip=%d", imp, skip)
	}
	if len(stats.ColorCategories) != 3 || stats.ColorCategories[0] != "冲锋衣裤" || stats.ColorCategories[1] != "跑步鞋" || stats.ColorCategories[2] != "通用基础" {
		t.Fatalf("unexpected stats.ColorCategories: %+v", stats.ColorCategories)
	}
	for _, cat := range stats.Categories {
		if cat == "通用基础" {
			t.Fatalf("global stats.Categories must exclude 通用基础, got %+v", stats.Categories)
		}
	}
	for _, b := range stats.ColorBuckets {
		if strings.HasPrefix(b, "dyn_") {
			t.Fatalf("stats.ColorBuckets must normalize dyn_ keys, got %+v", stats.ColorBuckets)
		}
	}

	// 验证磁盘按类目分目录存储 & 筛选不串卡
	itemsJkt, _, lErr := st.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindColorHarmony, CatL3: "冲锋衣裤"})
	if lErr != nil || len(itemsJkt) != 1 {
		t.Fatalf("expected 1 color card for 冲锋衣裤, got len=%d err=%v", len(itemsJkt), lErr)
	}
	if itemsJkt[0].BodyZone != "upper_body" || !strings.Contains(itemsJkt[0].FilePath, filepath.Join("color_harmony", "冲锋衣裤")) {
		t.Fatalf("expected 冲锋衣裤 color card in subdir with upper_body zone, got zone=%s path=%s", itemsJkt[0].BodyZone, itemsJkt[0].FilePath)
	}

	// 筛 bodyZone=footwear 时，不应把 已绑定 upper_body 的冲锋衣裤色卡 误召回
	itemsFoot, _, fErr := st.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindColorHarmony, BodyZone: "footwear"})
	if fErr != nil {
		t.Fatalf("list footwear color cards failed: %v", fErr)
	}
	for _, it := range itemsFoot {
		if it.CatL3 == "冲锋衣裤" {
			t.Fatalf("footwear filter leaked upper_body 冲锋衣裤 color card: %+v", it)
		}
	}
	// 应包含 跑步鞋 专属卡 + 通用基础 兜底卡
	if len(itemsFoot) != 2 {
		t.Fatalf("expected 2 footwear-compatible color cards (跑步鞋 + 通用基础), got %d", len(itemsFoot))
	}
}

func TestJdVisualAssetsEnrichSelectedAssetsPassThroughHeadDirectionAndSceneTags(t *testing.T) {
	snap := &model.JdVisualAssetSnapshot{
		Poses: []model.JdVisualAssetSnapshotPose{
			{
				AssetUID:       "pose:P-01",
				Title:          "正面微侧行走",
				Slot:           "FULL_BODY",
				BodyZone:       "upper_body",
				ShotScale:      "THREE_QUARTER",
				CatL3:          "冲锋衣裤",
				ProductMode:    "wearable",
				Gender:         "男",
				AgeGroup:       "young_adult",
				HeadDirection:  "微侧左",
				SceneTags:      []string{"mountain_trail", "forest_path"},
				ActionPromptCN: "林间自然迈步",
				FileURL:        "/f/p01.png",
			},
		},
		EnvSheets: []model.JdVisualAssetSnapshotEnv{
			{
				AssetUID:     "env:E-01",
				Title:        "山林步道 · 视角 01/04",
				SceneGroupID: "ENV-01",
				ViewIndex:    1,
				LightingTag:  "overcast_soft",
				EnvVariant:   "multi_angle",
				SceneTags:    []string{"mountain_trail", "daylight"},
				BodyZone:     "upper_body",
				CatL3:        "冲锋衣裤",
				ProductMode:  "wearable",
				FileURL:      "/f/e01.png",
			},
		},
	}

	rawSel := map[string]any{
		"pose_uids": []any{"pose:P-01"},
		"env_uid":   "env:E-01",
	}
	enriched := enrichSelectedAssetsFromSnapshot(rawSel, snap, nil, nil, nil, nil, "dark_tone", "wearable")

	poses, ok := enriched["poses"].([]map[string]any)
	if !ok || len(poses) != 1 {
		t.Fatalf("expected 1 enriched pose, got %T %+v", enriched["poses"], enriched["poses"])
	}
	if poses[0]["headDirection"] != "微侧左" {
		t.Fatalf("expected pose headDirection='微侧左', got %#v", poses[0]["headDirection"])
	}
	poseTags, ok := poses[0]["sceneTags"].([]string)
	if !ok || len(poseTags) != 2 || poseTags[0] != "mountain_trail" {
		t.Fatalf("expected pose sceneTags=[mountain_trail forest_path], got %#v", poses[0]["sceneTags"])
	}

	envSheet, ok := enriched["env_sheet"].(map[string]any)
	if !ok || envSheet == nil {
		t.Fatalf("expected enriched env_sheet, got %#v", enriched["env_sheet"])
	}
	envTags, ok := envSheet["sceneTags"].([]string)
	if !ok || len(envTags) != 2 || envTags[0] != "mountain_trail" {
		t.Fatalf("expected env_sheet sceneTags=[mountain_trail daylight], got %#v", envSheet["sceneTags"])
	}
}

func TestStage2VlmFallbackEmptyAndNonJsonPreservesInitialAssets(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	packRoot := buildTestVisualAssetsPackDir(t, true)
	var fallbackReply atomic.Value
	fallbackReply.Store("")
	var seenModels []string
	var mu sync.Mutex

	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		mu.Lock()
		seenModels = append(seenModels, reqBody.Model)
		mu.Unlock()
		if strings.EqualFold(reqBody.Model, "gemini-4-argon") {
			http.Error(w, "upstream gateway timeout", http.StatusGatewayTimeout)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply, _ := fallbackReply.Load().(string)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": reply},
			}},
		})
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockFallbackVlmGW",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Enabled:         true,
		Priority:        1,
	})
	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "gemini-4-argon",
		ImageModel:       "gpt-image-2",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "admin")

	srv := New(st, "test-jwt-secret-stage2-fallback", "")
	srv.EnsureBuiltinCenterSkills()
	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "stage2-fb"); iErr != nil {
		t.Fatalf("import failed: %v", iErr)
	}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-STAGE2-FB-01",
		SkuName: "户外防风连帽冲锋衣男款",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:    "ready",
			LabelMode: "none",
			HasSide:   true,
			HasBack:   false,
			Summary:   "黑色连帽冲锋衣",
		},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	skuItem, _ := st.GetJdSkuPoolItem(skuID)

	// 1. 主模型超时 + 二级模型 glm-5.3-flash 返回空字符串 -> 优雅保留初选资产且不跳过
	resEmpty := srv.orchestrateJdPostWithSkill(context.Background(), *skuItem, *skuItem.Multiview, nil, "data:image/png;base64,MV", 1, true, 0, "single", "multi_angle", true)
	if resEmpty.Skipped || resEmpty.MultimodalUsed || len(resEmpty.ShotsPlan) != 4 || !resEmpty.UsedOrchestrator {
		t.Fatalf("expected graceful Stage-1 preservation on empty fallback reply, got skipped=%v mm=%v shots=%d usedOrch=%v", resEmpty.Skipped, resEmpty.MultimodalUsed, len(resEmpty.ShotsPlan), resEmpty.UsedOrchestrator)
	}
	mu.Lock()
	gotModels1 := append([]string(nil), seenModels...)
	seenModels = nil
	mu.Unlock()
	if len(gotModels1) != 2 || gotModels1[0] != "gemini-4-argon" || gotModels1[1] != "glm-5.3-flash" {
		t.Fatalf("expected gemini-4-argon -> glm-5.3-flash fallback sequence, got %v", gotModels1)
	}

	// 2. 主模型超时 + 二级模型返回非 JSON 纯文本 -> 同样优雅保留初选资产且不阻塞出图
	fallbackReply.Store("<think>分析中...</think>抱歉，当前无法解析该图片结构。")
	resNonJSON := srv.orchestrateJdPostWithSkill(context.Background(), *skuItem, *skuItem.Multiview, nil, "data:image/png;base64,MV", 1, true, 0, "single", "multi_angle", true)
	if resNonJSON.Skipped || resNonJSON.MultimodalUsed || len(resNonJSON.ShotsPlan) != 4 || !resNonJSON.UsedOrchestrator {
		t.Fatalf("expected graceful Stage-1 preservation on non-JSON fallback reply, got skipped=%v mm=%v shots=%d usedOrch=%v", resNonJSON.Skipped, resNonJSON.MultimodalUsed, len(resNonJSON.ShotsPlan), resNonJSON.UsedOrchestrator)
	}
}

func TestJdAutoGeneratePostFourShotConcurrentPersonaSheet1x4(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")
	_ = os.MkdirAll(filepath.Join(packDir, "cards", "personas"), 0o755)
	createTestPNGFile(t, filepath.Join(packDir, "cards", "personas", "PERSONA-p1.png"), 320, 180, color.RGBA{R: 180, G: 150, B: 130, A: 255})
	_ = os.WriteFile(filepath.Join(packDir, "cards", "persona_cards.json"), []byte(`[{"id":"p1","title":"24岁清爽阳光男","gender":"男","age":"24岁","age_group":"young_adult","image_path":"cards/personas/PERSONA-p1.png","face_bone":"东亚青年骨相","hair":"短发","expression":"松弛自然","expression_management":"嘴角轻扬不僵笑","micro_action_rules":"自然抬手扶肩带","accessories":"无"}]`), 0o644)

	var panelBuf bytes.Buffer
	panelImg := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			panelImg.SetRGBA(x, y, color.RGBA{R: 200, G: 180, B: 160, A: 255})
		}
	}
	_ = jpeg.Encode(&panelBuf, panelImg, &jpeg.Options{Quality: 85})
	panelB64 := base64.StdEncoding.EncodeToString(panelBuf.Bytes())

	var imgCalls atomic.Int32
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions") || strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var reqBody struct {
				Messages []struct {
					Content any `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			// 区分 Stage-2 VLM 与 文案生成请求
			rawBytes, _ := json.Marshal(reqBody)
			if strings.Contains(string(rawBytes), "candidate_envs") || strings.Contains(string(rawBytes), "product_visual_facts") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"decision":"OK","skip_reason":"","product_visual_facts":"黑色连帽防风冲锋衣","env_visual_facts":"户外步道自然光","selected_env_uid":"","replace_seated_poses":false}`,
						},
					}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"title":"秋季户外徒步穿这件防风夹克真耐穿","alt_titles":["秋日山野徒步防风夹克实穿"],"body_text":"周末和朋友去近郊徒步试了这件黑色防风夹克，正面版型利落不臃肿，大风天拉起立领护颈很实用。\n\n平时日常通勤搭一条深色工装长裤就能出门，耐磨抗皱打理起来很省心。175厘米68公斤选L码里面再叠穿一件薄打底刚刚好。","overlay_headline":"户外防风黑夹克","overlay_tags":["防风耐穿","立领利落"]}`,
					},
				}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			imgCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": panelB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockConcurrentGW",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "glm-5.3-flash", "gpt-image-2"},
		AllowAnyModel:   true,
		Enabled:         true,
		Priority:        1,
	})
	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "gemini-4-argon",
		ImageModel:       "gpt-image-2",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "admin")

	const jwtSecret = "test-jwt-secret-concurrent-persona"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()
	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "concurrent-persona"); iErr != nil {
		t.Fatalf("import failed: %v", iErr)
	}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "SKU-CONC-1X4",
		SkuName:       "户外防风冲锋衣男款",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣裤",
		CollectStatus: "manual",
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
		Multiview: &model.JdSkuMultiview{
			Status:    "ready",
			LabelMode: "none",
			HasSide:   true,
			HasBack:   false,
			Summary:   "黑色立领冲锋衣",
		},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	mvDir := filepath.Join(st.DataDir(), "jd_sku_pool", strconvInt64(skuID))
	_ = os.MkdirAll(mvDir, 0o755)
	createTestPNGFile(t, filepath.Join(mvDir, "mv.png"), 320, 180, color.RGBA{R: 30, G: 30, B: 40, A: 255})
	skuPtr, _ := st.GetJdSkuPoolItem(skuID)
	skuPtr.Multiview.URL = "/api/jd/graphic/sku-files/" + strconvInt64(skuID) + "/mv.png"
	_, _ = st.SaveJdSkuPoolItem(*skuPtr)

	users, _ := st.ListUsers()
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	token, _ := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	handler := srv.Handler()

	genRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(skuID)+"/generate-post", token, map[string]any{"slotIndex": 1, "useVisualAssets": true, "mode": "single"})
	if genRec.Code != http.StatusOK {
		t.Fatalf("generate-post failed: %d %s", genRec.Code, genRec.Body.String())
	}
	if imgCalls.Load() != 4 {
		t.Fatalf("expected 4 concurrent image calls, got %d", imgCalls.Load())
	}

	var genResp struct {
		Data struct {
			Content model.JdContentItem `json:"content"`
		} `json:"data"`
	}
	_ = json.Unmarshal(genRec.Body.Bytes(), &genResp)
	recipeRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", genResp.Data.Content.ID), token, nil)
	if recipeRec.Code != http.StatusOK {
		t.Fatalf("GET /recipe failed: %d %s", recipeRec.Code, recipeRec.Body.String())
	}
	recipeStr := recipeRec.Body.String()
	if strings.Contains(recipeStr, "shot_1_candid_anchor") {
		t.Fatalf("recipe must NOT use deprecated shot_1_candid_anchor: %s", recipeStr)
	}
	var recipeData struct {
		Data struct {
			PersonaRefSource map[string]string `json:"persona_ref_source"`
			PersonaAnchorURL string            `json:"persona_anchor_url"`
			StageAAnchorShot int               `json:"stage_a_anchor_shot"`
			ShotsPlan        []struct {
				ShotIndex         int    `json:"shot_index"`
				ShotScale         string `json:"shot_scale"`
				IncludePersonaRef bool   `json:"include_persona_ref"`
				PersonaRefSource  string `json:"persona_ref_source"`
			} `json:"shots_plan"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recipeRec.Body.Bytes(), &recipeData); err != nil {
		t.Fatalf("unmarshal recipe failed: %v", err)
	}
	originCount := 0
	anchorCount := 0
	includedCount := 0
	expectedAnchorRef := fmt.Sprintf("shot_%d_live_anchor", recipeData.Data.StageAAnchorShot)
	for _, sp := range recipeData.Data.ShotsPlan {
		src := sp.PersonaRefSource
		if !sp.IncludePersonaRef {
			if src != "" {
				t.Fatalf("headless shot %d should have empty persona_ref_source, got %q", sp.ShotIndex, src)
			}
			continue
		}
		includedCount++
		if src == "stage_a_live_origin" {
			originCount++
		} else if src == expectedAnchorRef {
			anchorCount++
		} else {
			t.Fatalf("unexpected persona_ref_source for shot %d: %q (expected stage_a_live_origin or %s)", sp.ShotIndex, src, expectedAnchorRef)
		}
	}
	if includedCount < 3 || originCount != 1 || anchorCount != includedCount-1 || recipeData.Data.StageAAnchorShot <= 0 {
		t.Fatalf("expected 1 Stage A origin + %d Stage B anchors (included=%d), got origin=%d anchor=%d anchorShot=%d map=%+v",
			includedCount-1, includedCount, originCount, anchorCount, recipeData.Data.StageAAnchorShot, recipeData.Data.PersonaRefSource)
	}
	if !strings.Contains(recipeData.Data.PersonaAnchorURL, "/composed/live_face_anchor.jpg") {
		t.Fatalf("expected archived persona_anchor_url, got %q", recipeData.Data.PersonaAnchorURL)
	}
	anchorFilePath := filepath.Join(st.DataDir(), "jd", strconvInt64(genResp.Data.Content.ID), "composed", "live_face_anchor.jpg")
	if info, sErr := os.Stat(anchorFilePath); sErr != nil || info.Size() == 0 {
		t.Fatalf("expected composed/live_face_anchor.jpg on disk, err=%v", sErr)
	}
}

func TestVisualAssetsV50ZeroTraceSidecarImport(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "app.db")
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()
	srv := New(st, "test-jwt-secret-v50", "")

	packDir := filepath.Join(t.TempDir(), "03_system_assets_pack")
	writeJSON := func(p string, v any) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatalf("write json failed: %v", err)
		}
	}

	// v5.0 pose_singles (zero file_path / seq / asset_uid)
	pose1 := map[string]any{
		"id":               "pose-001",
		"title":            "男青年 · 屈膝松弛坐姿 · 上装展示",
		"cat_l3":           "冲锋衣裤",
		"product_mode":     "wearable",
		"placement":        "wear_seat",
		"body_zone":        "upper_body",
		"slot":             "DYNAMIC_SEATED",
		"shot_scale":       "SEATED_FULL",
		"gender":           "male",
		"age_group":        "young_adult",
		"has_back_pose":    false,
		"camera_pitch":     "eye_level",
		"scene_tags":       []string{"daily_scene", "seated"},
		"action_prompt_cn": "男青年上装全身坐姿自然构图姿态。",
	}
	pose2 := map[string]any{
		"id":               "pose-002",
		"title":            "平铺摆拍构图 · 主视角陈列",
		"cat_l3":           "冲锋衣裤",
		"product_mode":     "object",
		"placement":        "flatlay",
		"body_zone":        "object",
		"slot":             "DETAIL_POV",
		"shot_scale":       "OBJ_HERO",
		"gender":           "none",
		"age_group":        "all",
		"has_back_pose":    false,
		"camera_pitch":     "high_angle_down",
		"scene_tags":       []string{"style:flatlay"},
		"action_prompt_cn": "无人物商品平铺摆拍构图。",
	}
	createTestJPEGFile(t, filepath.Join(packDir, "pose_singles", "冲锋衣裤", "冲锋衣裤_0001.jpg"), 120, 160, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	writeJSON(filepath.Join(packDir, "pose_singles", "冲锋衣裤", "冲锋衣裤_0001.json"), pose1)
	createTestJPEGFile(t, filepath.Join(packDir, "pose_singles", "冲锋衣裤", "冲锋衣裤_0002.jpg"), 120, 160, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	writeJSON(filepath.Join(packDir, "pose_singles", "冲锋衣裤", "冲锋衣裤_0002.json"), pose2)
	writeJSON(filepath.Join(packDir, "pose_singles", "pose_index.json"), []map[string]any{pose1, pose2})

	// v5.0 env_sheets: 4-view wear_stand + 1-view flatlay_surface
	var envs []map[string]any
	for v := 1; v <= 4; v++ {
		e := map[string]any{
			"id":             fmt.Sprintf("env-001-%02d", v),
			"group_id":       "env-001",
			"view_index":     v,
			"total_views":    4,
			"title":          "户外清透顺光空镜",
			"cat_l3":         "冲锋衣裤",
			"product_mode":   "wearable",
			"env_variant":    "multi_angle",
			"is_indoor":      false,
			"space_type":     "outdoor_nature",
			"placement":      "wear_stand",
			"has_seating":    false,
			"lighting_tag":   "morning_crisp",
			"camera_pitch":   "eye_level",
			"suitable_zones": []string{"upper_body", "lower_body"},
			"scene_tags":     []string{"outdoor", "daily_scene"},
			"env_prompt_cn":  "户外清透顺光空镜，无人物无杂物。",
		}
		stem := fmt.Sprintf("冲锋衣裤_0001_%02d", v)
		createTestJPEGFile(t, filepath.Join(packDir, "env_sheets", "冲锋衣裤", "冲锋衣裤_0001", stem+".jpg"), 120, 160, color.RGBA{R: 120, G: 150, B: 170, A: 255})
		writeJSON(filepath.Join(packDir, "env_sheets", "冲锋衣裤", "冲锋衣裤_0001", stem+".json"), e)
		envs = append(envs, e)
	}
	flatEnv := map[string]any{
		"id":             "env-002-01",
		"group_id":       "env-002",
		"view_index":     1,
		"total_views":    1,
		"title":          "户外自然平铺底板",
		"cat_l3":         "冲锋衣裤",
		"product_mode":   "object",
		"env_variant":    "single",
		"is_indoor":      false,
		"space_type":     "outdoor_nature",
		"placement":      "flatlay",
		"has_seating":    false,
		"lighting_tag":   "overcast_day",
		"camera_pitch":   "high_angle_down",
		"suitable_zones": []string{"object", "upper_body"},
		"scene_tags":     []string{"outdoor", "style:flatlay_surface"},
		"env_prompt_cn":  "户外自然平铺底板，适合平铺陈列。",
	}
	createTestJPEGFile(t, filepath.Join(packDir, "env_sheets", "冲锋衣裤", "冲锋衣裤_平铺_0001", "冲锋衣裤_平铺_0001_01.jpg"), 120, 160, color.RGBA{R: 140, G: 130, B: 115, A: 255})
	writeJSON(filepath.Join(packDir, "env_sheets", "冲锋衣裤", "冲锋衣裤_平铺_0001", "冲锋衣裤_平铺_0001_01.json"), flatEnv)
	envs = append(envs, flatEnv)
	writeJSON(filepath.Join(packDir, "env_sheets", "env_index.json"), envs)

	items, skipped, cErr := srv.collectAndStageVisualAssets(packDir, "v5_test")
	if cErr != nil {
		t.Fatalf("collectAndStageVisualAssets failed: %v", cErr)
	}
	if skipped != 0 {
		t.Fatalf("expected skipped=0 for v5.0 sidecar pack, got %d", skipped)
	}
	if len(items) != 7 {
		t.Fatalf("expected 7 imported items (2 poses + 5 envs), got %d", len(items))
	}

	byUID := map[string]model.JdVisualAssetItem{}
	for _, it := range items {
		byUID[it.AssetUID] = it
	}
	if it, ok := byUID["pose:pose-001"]; !ok {
		t.Fatalf("missing pose:pose-001")
	} else {
		var meta map[string]any
		_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
		if meta["placement"] != "wear_seat" || meta["requires_seating"] != true || meta["camera_pitch"] != "eye_level" {
			t.Fatalf("unexpected pose-001 meta: %+v", meta)
		}
	}
	if it, ok := byUID["env:env-002-01"]; !ok {
		t.Fatalf("missing env:env-002-01")
	} else {
		if it.SceneGroupID != "env-002" || it.EnvVariant != "single" {
			t.Fatalf("unexpected flatlay env group/variant: %+v", it)
		}
		var meta map[string]any
		_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
		if meta["space_type"] != "outdoor_nature" || meta["placement"] != "flatlay" || meta["camera_pitch"] != "high_angle_down" {
			t.Fatalf("unexpected env-002-01 meta: %+v", meta)
		}
	}
}

func TestElectStageAAnchorShotIndex_PrefersClearChestHalf(t *testing.T) {
	shots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, ShotScale: "FULL_BODY", GazeMode: "focus_detail", IncludePersonaRef: true, ActionAndHands: "抬手护领口拉链"},
		{ShotIndex: 2, ShotScale: "CHEST_HALF", GazeMode: "natural_glance", IncludePersonaRef: true, ActionAndHands: "肩部侧转轻插兜"},
		{ShotIndex: 3, ShotScale: "FULL_BODY", GazeMode: "candid_away", IncludePersonaRef: true, ActionAndHands: "户外漫步侧身回望"},
		{ShotIndex: 4, ShotScale: "CHEST_HALF", GazeMode: "focus_detail", IncludePersonaRef: true, ActionAndHands: "右手轻抚胸前颌前护领"},
	}
	if got := electStageAAnchorShotIndex(shots); got != 1 {
		t.Fatalf("expected CHEST_HALF+natural_glance shot index 1, got %d", got)
	}

	shotsMasked := []JdOrchestratorShotPlan{
		{ShotIndex: 1, ShotScale: "FULL_BODY", GazeMode: "candid_away", IncludePersonaRef: true, ActionAndHands: "户外全身步态"},
		{ShotIndex: 2, ShotScale: "HEAD_CLOSEUP", GazeMode: "candid_away", IncludePersonaRef: true, ShotLabel: "背影特写", ActionAndHands: "纯背影不露脸"},
		{ShotIndex: 3, ShotScale: "THREE_QUARTER", GazeMode: "natural_glance", IncludePersonaRef: true, ActionAndHands: "三分半身自然远望"},
	}
	if got := electStageAAnchorShotIndex(shotsMasked); got != 2 {
		t.Fatalf("expected THREE_QUARTER unoccluded shot index 2 over back closeup, got %d", got)
	}
}

func TestCropStageAIdentityAnchorJPEG_SkinToneCropAndUpscale(t *testing.T) {
	w, h := 360, 480
	panel := image.NewRGBA(image.Rect(0, 0, w, h))
	// 绿叶树林背景
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			panel.SetRGBA(x, y, color.RGBA{R: 52, G: 112, B: 48, A: 255})
		}
	}
	// 在中上部绘制一块清晰人脸肤色区（(150, 72) ~ (210, 148)）
	for y := 72; y <= 148; y++ {
		for x := 150; x <= 210; x++ {
			panel.SetRGBA(x, y, color.RGBA{R: 228, G: 178, B: 146, A: 255})
		}
	}
	var panelBuf bytes.Buffer
	_ = jpeg.Encode(&panelBuf, panel, &jpeg.Options{Quality: 92})

	anchorBytes, anchorURI := cropStageAIdentityAnchorJPEG(panelBuf.Bytes(), "", "CHEST_HALF")
	if len(anchorBytes) == 0 || !strings.HasPrefix(anchorURI, "data:image/jpeg;base64,") {
		t.Fatalf("expected valid jpeg anchor output")
	}
	outImg, _, err := image.Decode(bytes.NewReader(anchorBytes))
	if err != nil {
		t.Fatalf("decode cropped anchor failed: %v", err)
	}
	ob := outImg.Bounds()
	if ob.Dx() != 768 || ob.Dy() != 1024 {
		t.Fatalf("expected upscaled 768x1024 3:4 face anchor, got %dx%d", ob.Dx(), ob.Dy())
	}
	// 中心像素应为肤色暖调而非绿树背景
	cr, cg, cb, _ := outImg.At(ob.Dx()/2, ob.Dy()/2).RGBA()
	if cr <= cg || cr <= cb {
		t.Fatalf("expected skin tone centered in cropped anchor, got R=%d G=%d B=%d", cr>>8, cg>>8, cb>>8)
	}
}

func TestSanitizeStage2VlmSelectedEnv_LocksWearableSceneGroup(t *testing.T) {
	snap := &model.JdVisualAssetSnapshot{
		EnvSheets: []model.JdVisualAssetSnapshotEnv{
			{AssetUID: "env:ENV-DYN-GRP-0001_V1", SceneGroupID: "ENV-DYN-GRP-0001", ProductMode: "wearable", EnvVariant: "multi_angle", Title: "山林1", FilePath: "/tmp/e1.jpg", FileURL: "/e1.jpg"},
			{AssetUID: "env:ENV-DYN-GRP-0002_V1", SceneGroupID: "ENV-DYN-GRP-0002", ProductMode: "wearable", EnvVariant: "multi_angle", Title: "街景2", FilePath: "/tmp/e2.jpg", FileURL: "/e2.jpg"},
		},
	}
	out := &rawPromptOrchestratorStdout{ProductMode: "wearable"}
	shots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, EnvUID: "env:ENV-DYN-GRP-0002_V1", SceneGroupID: "ENV-DYN-GRP-0002", EnvPath: "/tmp/e2.jpg"},
	}
	enrichedSel := map[string]any{"env_uid": "env:ENV-DYN-GRP-0002_V1"}
	parsed := &vlmOrchestrateReintegrationResp{
		Decision:           "OK",
		ProductVisualFacts: "黑色连帽硬壳",
		EnvVisualFacts:     "城市天台空镜",
		SelectedEnvUID:     "env:ENV-DYN-GRP-0001_V1",
	}
	sanitizeStage2VlmSelectedEnv(parsed, out, shots)
	applyVlmReintegrationResult(parsed, "gemini-4-argon", snap, out, "multi_angle", "upper_body", false, &shots, map[string]string{}, enrichedSel)
	if shots[0].EnvUID != "env:ENV-DYN-GRP-0002_V1" || shots[0].SceneGroupID != "ENV-DYN-GRP-0002" {
		t.Fatalf("expected wearable mode to preserve balanced scene group ENV-DYN-GRP-0002, got %s (%s)", shots[0].EnvUID, shots[0].SceneGroupID)
	}
}

func TestAutoSlotConcurrencyAndComposedJPEGConversion(t *testing.T) {
	used := map[int]bool{1: true}
	var got []int
	for i := 0; i < 4; i++ {
		s := reserveAutoSlotIndex(99001, used, 5)
		if s <= 0 {
			t.Fatalf("expected available slot on step %d", i)
		}
		got = append(got, s)
	}
	defer func() {
		for _, s := range got {
			releaseAutoSlotInFlight(99001, s)
		}
	}()
	seen := map[int]bool{}
	for _, s := range got {
		if s == 1 || seen[s] {
			t.Fatalf("duplicate or already-used slot returned: %v", got)
		}
		seen[s] = true
	}

	// 验证 PNG 自动转轻量 JPEG
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 160, B: 200, A: 255})
		}
	}
	tmpPNG := filepath.Join(t.TempDir(), "shot_01_pose.png")
	createTestPNGFile(t, tmpPNG, 64, 64, color.RGBA{R: 120, G: 160, B: 200, A: 255})
	rawPNG, rErr := os.ReadFile(tmpPNG)
	if rErr != nil {
		t.Fatalf("read tmp png failed: %v", rErr)
	}
	_ = pngBuf
	jpgBytes, jpgName, ct := convertComposedImageToJPEGIfNeeded(rawPNG, "shot_01_pose.png", 88)
	if jpgName != "shot_01_pose.jpg" || ct != "image/jpeg" || len(jpgBytes) == 0 {
		t.Fatalf("expected converted jpg metadata, got name=%s ct=%s len=%d", jpgName, ct, len(jpgBytes))
	}
}

func TestEnsureJdRecipePhotographerAssetsSelfHeal(t *testing.T) {
	base := t.TempDir()
	dbPath := filepath.Join(base, "app.db")
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realPy := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"))
	testPy := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py")
	copyFileForTest(t, realPy, testPy)

	const jwtSecret = "test-jwt-selfheal-123456"
	srv := New(st, jwtSecret, "")
	srv.EnsureBuiltinCenterSkills()

	users, err := st.ListUsers()
	if err != nil {
		t.Fatalf("list users failed: %v", err)
	}
	var adminUser *model.User
	for i := range users {
		if users[i].Role == "admin" {
			adminUser = &users[i]
			break
		}
	}
	if adminUser == nil {
		t.Fatalf("expected admin user")
	}
	token, err := auth.SignTokenWithVer(jwtSecret, adminUser.ID, adminUser.Username, adminUser.Role, adminUser.BizLine, adminUser.TokenVersion)
	if err != nil {
		t.Fatalf("sign token failed: %v", err)
	}

	// 准备器物线稿与实景空镜本地资产
	vaRoot := st.JdVisualAssetsDir()
	poseFile := filepath.Join(vaRoot, "pose_single", "obj_pose_88.jpg")
	envFile := filepath.Join(vaRoot, "env_sheet", "env-obj-88", "obj_env_88.jpg")
	createTestJPEGFile(t, poseFile, 384, 512, color.RGBA{R: 35, G: 35, B: 35, A: 255})
	createTestJPEGFile(t, envFile, 384, 512, color.RGBA{R: 120, G: 135, B: 115, A: 255})
	if _, _, uErr := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "pose:pose-obj-88",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "DETAIL_POV",
			ProductMode: "object",
			BodyZone:    "object",
			ShotScale:   "OBJ_SIDE45",
			FilePath:    poseFile,
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/obj_pose_88.jpg",
			Enabled:     true,
		},
		{
			AssetUID:    "env:env-obj-88-01",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			ProductMode: "object",
			BodyZone:    "object",
			FilePath:    envFile,
			FileURL:     "/api/jd/graphic/visual-assets/files/env_sheet/env-obj-88/obj_env_88.jpg",
			Enabled:     true,
		},
	}); uErr != nil {
		t.Fatalf("seed visual assets failed: %v", uErr)
	}

	cid, cErr := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100065130876",
		ProductName: "探路蜂头灯挥手感应强光头灯",
		Title:       "夜晚进山带上头灯解放双手超安心",
		BodyText:    "正文内容测试",
		AuditStatus: "pending",
		OrgID:       1,
	})
	if cErr != nil {
		t.Fatalf("save jd content failed: %v", cErr)
	}

	cidStr := strconvInt64(cid)
	legacyRecipe := map[string]any{
		"product_mode": "object",
		"body_zone":    "object",
		"shots_plan": []map[string]any{
			{
				"shot_index":     1,
				"shot_scale":     "OBJ_HERO",
				"shot_label":     "户外木桌/石台开箱主视角中景",
				"pose_uid":       "pose:pose-obj-88",
				"env_uid":        "env:env-obj-88-01",
				"viewfinder_url": "/api/jd/files/" + cidStr + "/composed/shot_01_viewfinder.png",
			},
			{
				"shot_index":     2,
				"shot_scale":     "OBJ_SIDE45",
				"shot_label":     "单手握持与真实点亮实测",
				"pose_uid":       "pose:pose-obj-88",
				"env_uid":        "env:env-obj-88-01",
				"viewfinder_url": "/api/jd/files/" + cidStr + "/composed/shot_02_viewfinder.png",
			},
			{
				"shot_index":     3,
				"shot_scale":     "OBJ_SIDE45",
				"shot_label":     "45°~60°大侧角/高俯拍挂载场景",
				"pose_uid":       "pose:pose-obj-88",
				"env_uid":        "env:env-obj-88-01",
				"viewfinder_url": "/api/jd/files/" + cidStr + "/composed/shot_03_viewfinder.png",
			},
			{
				"shot_index":     4,
				"shot_scale":     "OBJ_SIDE45",
				"shot_label":     "光学透镜/开关红按键超近微距（占75%+）",
				"pose_uid":       "pose:pose-obj-88",
				"env_uid":        "env:env-obj-88-01",
				"viewfinder_url": "/api/jd/files/" + cidStr + "/composed/shot_04_viewfinder.png",
			},
		},
	}
	recipePath := filepath.Join(st.DataDir(), "jd", cidStr, "recipe_meta.json")
	rawLegacy, _ := json.MarshalIndent(legacyRecipe, "", "  ")
	if wErr := writeFileAtomicBytes(recipePath, rawLegacy); wErr != nil {
		t.Fatalf("write legacy recipe_meta.json failed: %v", wErr)
	}

	h := srv.Handler()
	type recipeShotsResp struct {
		Data struct {
			ShotsPlan []struct {
				ShotIndex       int    `json:"shot_index"`
				ShotScale       string `json:"shot_scale"`
				ZoomFactor      string `json:"zoom_factor"`
				FocalEquiv      string `json:"focal_equiv"`
				CompositionRule string `json:"composition_rule"`
				ViewfinderURL   string `json:"viewfinder_url"`
			} `json:"shots_plan"`
		} `json:"data"`
	}
	getRecipe := func(contentIDStr string) (recipeShotsResp, time.Duration) {
		t0 := time.Now()
		req := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/contents/"+contentIDStr+"/recipe", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		elapsed := time.Since(t0)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK from GET recipe (%s), got %d: %s", contentIDStr, rec.Code, rec.Body.String())
		}
		var out recipeShotsResp
		if dErr := json.Unmarshal(rec.Body.Bytes(), &out); dErr != nil {
			t.Fatalf("decode response failed (%s): %v", contentIDStr, dErr)
		}
		return out, elapsed
	}
	waitRecipeV2Ready := func(contentID int64, contentIDStr string, wantLen int) recipeShotsResp {
		deadline := time.Now().Add(5 * time.Second)
		var last recipeShotsResp
		for time.Now().Before(deadline) {
			last, _ = getRecipe(contentIDStr)
			if len(last.Data.ShotsPlan) == wantLen {
				allReady := true
				for _, sp := range last.Data.ShotsPlan {
					if !strings.Contains(sp.ViewfinderURL, "_viewfinder_v2.jpg") ||
						!jdLocalFileExists(srv.resolveJdLocalPathFromServeURL(contentID, sp.ViewfinderURL)) {
						allReady = false
						break
					}
				}
				if allReady {
					return last
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		return last
	}

	// 首次 GET 秒返 200 且同步补全 shot_scale/zoom_factor/focal_equiv/composition_rule，不阻塞等待后台 Python 合成
	firstParsed, firstElapsed := getRecipe(cidStr)
	if firstElapsed > 2*time.Second {
		t.Fatalf("expected first GET recipe fast non-blocking response, took %v", firstElapsed)
	}
	if len(firstParsed.Data.ShotsPlan) != 4 {
		t.Fatalf("expected 4 shots on first GET, got %d", len(firstParsed.Data.ShotsPlan))
	}
	wantScales := []string{"OBJ_HERO", "OBJ_HAND", "OBJ_SIDE45", "OBJ_MACRO"}
	wantZooms := []string{"1x", "1.5x", "1.5x", "3x"}
	for i, sp := range firstParsed.Data.ShotsPlan {
		if sp.ShotScale != wantScales[i] || sp.ZoomFactor != wantZooms[i] {
			t.Fatalf("first GET shot %d scale/zoom mismatch: got (%s, %s), want (%s, %s)", i+1, sp.ShotScale, sp.ZoomFactor, wantScales[i], wantZooms[i])
		}
		if strings.TrimSpace(sp.FocalEquiv) == "" || strings.TrimSpace(sp.CompositionRule) == "" {
			t.Fatalf("first GET shot %d expected non-empty focal_equiv & composition_rule, got (%q, %q)", i+1, sp.FocalEquiv, sp.CompositionRule)
		}
	}

	// 短轮询（最多 5s）待后台异步补绘完成后再次 GET 验证 _viewfinder_v2.jpg 与本地落盘文件
	parsed := waitRecipeV2Ready(cid, cidStr, 4)
	if len(parsed.Data.ShotsPlan) != 4 {
		t.Fatalf("expected 4 shots after async self-heal, got %d", len(parsed.Data.ShotsPlan))
	}
	for i, sp := range parsed.Data.ShotsPlan {
		if sp.ShotScale != wantScales[i] || sp.ZoomFactor != wantZooms[i] {
			t.Fatalf("shot %d scale/zoom mismatch: got (%s, %s), want (%s, %s)", i+1, sp.ShotScale, sp.ZoomFactor, wantScales[i], wantZooms[i])
		}
		if sp.ViewfinderURL == "" {
			t.Fatalf("shot %d expected non-empty viewfinder_url", i+1)
		}
		if !strings.Contains(sp.ViewfinderURL, "_viewfinder_v2.jpg") {
			t.Fatalf("shot %d expected upgraded _viewfinder_v2.jpg url, got %q", i+1, sp.ViewfinderURL)
		}
		localVf := srv.resolveJdLocalPathFromServeURL(cid, sp.ViewfinderURL)
		if !jdLocalFileExists(localVf) {
			t.Fatalf("shot %d expected readable local viewfinder file at %q (url=%q)", i+1, localVf, sp.ViewfinderURL)
		}
	}

	// 再构造一篇缺失取景器的帖子测试批量回填接口 POST /api/jd/graphic/recipes/backfill-viewfinders
	cid2, err2 := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100061561960",
		ProductName: "TCLT1000手电筒",
		Title:       "夜爬山路手电亮度太重要了",
		BodyText:    "测试批量回填",
		AuditStatus: "pending",
		OrgID:       1,
	})
	if err2 != nil {
		t.Fatalf("save content 2 failed: %v", err2)
	}
	cid2Str := strconvInt64(cid2)
	recipe2Path := filepath.Join(st.DataDir(), "jd", cid2Str, "recipe_meta.json")
	_ = writeFileAtomicBytes(recipe2Path, rawLegacy)

	bfReq := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/recipes/backfill-viewfinders", nil)
	bfReq.Header.Set("Authorization", "Bearer "+token)
	bfRec := httptest.NewRecorder()
	h.ServeHTTP(bfRec, bfReq)
	if bfRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from backfill-viewfinders, got %d: %s", bfRec.Code, bfRec.Body.String())
	}
	var bfResp struct {
		Data struct {
			Total     int `json:"total"`
			Healed    int `json:"healed"`
			AlreadyOK int `json:"already_ok"`
			Failed    int `json:"failed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bfRec.Body.Bytes(), &bfResp); err != nil {
		t.Fatalf("decode backfill response failed: %v", err)
	}
	if bfResp.Data.Total != 2 || bfResp.Data.Healed != 1 || bfResp.Data.AlreadyOK != 1 || bfResp.Data.Failed != 0 {
		t.Fatalf("unexpected backfill stats: %+v", bfResp.Data)
	}

	// 3) 测试同名文件主干回溯查找（UID 已改名，但 pose_url/env_url 文件名主干匹配）
	cid3, err3 := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100061561961",
		ProductName: "手电筒改名UID测试",
		Title:       "改名后同名主干回溯测试",
		BodyText:    "测试同名主干",
		AuditStatus: "pending",
		OrgID:       1,
	})
	if err3 != nil {
		t.Fatalf("save content 3 failed: %v", err3)
	}
	cid3Str := strconvInt64(cid3)
	renamedRecipe := map[string]any{
		"product_mode": "object",
		"body_zone":    "object",
		"shots_plan": []map[string]any{
			{
				"shot_index":     1,
				"shot_scale":     "OBJ_HERO",
				"shot_label":     "户外木桌开箱主视角",
				"pose_uid":       "pose:OLD-RENAMED-999",
				"pose_url":       "/api/jd/graphic/visual-assets/files/pose_single/obj_pose_88.png",
				"env_uid":        "env:OLD-ENV-RENAMED-999",
				"env_url":        "/api/jd/graphic/visual-assets/files/env_sheet/env-obj-88/obj_env_88.png",
				"viewfinder_url": "/api/jd/files/" + cid3Str + "/composed/shot_01_viewfinder.png",
			},
		},
	}
	rawRenamed, _ := json.MarshalIndent(renamedRecipe, "", "  ")
	_ = writeFileAtomicBytes(filepath.Join(st.DataDir(), "jd", cid3Str, "recipe_meta.json"), rawRenamed)

	parsed3 := waitRecipeV2Ready(cid3, cid3Str, 1)
	if len(parsed3.Data.ShotsPlan) != 1 || parsed3.Data.ShotsPlan[0].ViewfinderURL == "" || !jdLocalFileExists(srv.resolveJdLocalPathFromServeURL(cid3, parsed3.Data.ShotsPlan[0].ViewfinderURL)) {
		t.Fatalf("expected stem-matched shot to heal viewfinder, got %+v", parsed3.Data.ShotsPlan)
	}

	// 4) 测试底层资产彻底已被删除的历史贴：清掉失效本地路径、写 viewfinder_backfill_checked=true 且不报错
	cid4, err4 := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100061561962",
		ProductName: "无底层资产测试贴",
		Title:       "无底层资产测试",
		BodyText:    "无底层资产",
		AuditStatus: "pending",
		OrgID:       1,
	})
	if err4 != nil {
		t.Fatalf("save content 4 failed: %v", err4)
	}
	cid4Str := strconvInt64(cid4)
	deletedRecipePath := filepath.Join(st.DataDir(), "jd", cid4Str, "recipe_meta.json")
	deletedRecipe := map[string]any{
		"product_mode": "wearable",
		"body_zone":    "upper_body",
		"shots_plan": []map[string]any{
			{
				"shot_index":     1,
				"shot_scale":     "FULL_BODY",
				"shot_label":     "全身正面",
				"pose_uid":       "pose:MISSING-FOREVER",
				"env_uid":        "env:MISSING-ENV-FOREVER",
				"viewfinder_url": "/api/jd/files/" + cid4Str + "/composed/shot_01_viewfinder.png",
			},
		},
	}
	rawDeleted, _ := json.MarshalIndent(deletedRecipe, "", "  ")
	_ = writeFileAtomicBytes(deletedRecipePath, rawDeleted)

	bfReq2 := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/recipes/backfill-viewfinders", nil)
	bfReq2.Header.Set("Authorization", "Bearer "+token)
	bfRec2 := httptest.NewRecorder()
	h.ServeHTTP(bfRec2, bfReq2)
	if bfRec2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from second backfill, got %d: %s", bfRec2.Code, bfRec2.Body.String())
	}
	var bfResp2 struct {
		Data struct {
			Total  int `json:"total"`
			Failed int `json:"failed"`
		} `json:"data"`
	}
	_ = json.Unmarshal(bfRec2.Body.Bytes(), &bfResp2)
	if bfResp2.Data.Total != 4 || bfResp2.Data.Failed != 0 {
		t.Fatalf("expected 0 failed when unhealable post converges cleanly, got %+v", bfResp2.Data)
	}
	saved4Raw, _ := os.ReadFile(deletedRecipePath)
	var saved4 map[string]any
	_ = json.Unmarshal(saved4Raw, &saved4)
	if chk, _ := saved4["viewfinder_v2_checked"].(bool); !chk {
		t.Fatalf("expected viewfinder_v2_checked=true on converged recipe")
	}
	if sp4, _ := saved4["shots_plan"].([]any); len(sp4) > 0 {
		if m4, _ := sp4[0].(map[string]any); m4["viewfinder_url"] != "" {
			t.Fatalf("expected dead viewfinder_url cleared, got %v", m4["viewfinder_url"])
		}
	}

	// 5) 测试资产库已整体更换并复用 UID（文件名主干不匹配）+ 仅本地 composed/ 下保留历史 pose.png/scene.png/viewfinder.png 时：
	//    1) 拒绝被错位 UID 劫持；2) 回退 composed/ 合成 _viewfinder_v2.jpg；3) 物理删除旧 v1 viewfinder.png 与旧 _pose.png/_scene.png。
	otherPosePath := filepath.Join(vaRoot, "pose_single", "unrelated_pose_999.png")
	createTestJPEGFile(t, otherPosePath, 240, 320, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	_, _, _ = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "pose:pose-recycled-121",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "OBJ_HERO",
			ProductMode: "wearable",
			Title:       "已替换的新版动作121",
			FilePath:    otherPosePath,
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/unrelated_pose_999.png",
			Enabled:     true,
		},
	})
	cid5, err5 := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100061561963",
		ProductName: "手电筒复用UID回退composed测试",
		Title:       "复刻历史 composed 升级 v2",
		BodyText:    "测试 composed 回退",
		AuditStatus: "pending",
		OrgID:       1,
	})
	if err5 != nil {
		t.Fatalf("save content 5 failed: %v", err5)
	}
	cid5Str := strconvInt64(cid5)
	comp5Dir := filepath.Join(st.DataDir(), "jd", cid5Str, "composed")
	_ = os.MkdirAll(comp5Dir, 0o755)
	histPose5 := filepath.Join(comp5Dir, "shot_01_pose.png")
	histScene5 := filepath.Join(comp5Dir, "shot_01_scene.png")
	histVf5 := filepath.Join(comp5Dir, "shot_01_viewfinder.png")
	histPose5b := filepath.Join(comp5Dir, "shot_02_pose.png")
	histScene5b := filepath.Join(comp5Dir, "shot_02_scene.png")
	histVf5b := filepath.Join(comp5Dir, "shot_02_viewfinder.png")
	createTestJPEGFile(t, histPose5, 768, 1024, color.RGBA{R: 35, G: 35, B: 35, A: 255})
	createTestJPEGFile(t, histScene5, 768, 1024, color.RGBA{R: 92, G: 118, B: 96, A: 255})
	createTestJPEGFile(t, histVf5, 768, 1024, color.RGBA{R: 80, G: 80, B: 80, A: 255})
	createTestJPEGFile(t, histPose5b, 768, 1024, color.RGBA{R: 35, G: 35, B: 35, A: 255})
	createTestJPEGFile(t, histScene5b, 768, 1024, color.RGBA{R: 110, G: 128, B: 105, A: 255})
	createTestJPEGFile(t, histVf5b, 768, 1024, color.RGBA{R: 80, G: 80, B: 80, A: 255})
	rec5 := map[string]any{
		"product_mode": "object",
		"body_zone":    "object",
		"shots_plan": []map[string]any{
			{
				"shot_index":          1,
				"shot_scale":          "OBJ_HERO",
				"shot_label":          "户外木桌/石台开箱主视角中景",
				"pose_uid":            "pose:pose-recycled-121",
				"pose_url":            "/api/jd/graphic/visual-assets/files/pose_single/hist_obj_torch_0009.jpg",
				"env_uid":             "env:env-missing-068-01",
				"env_url":             "/api/jd/graphic/visual-assets/files/env_sheet/env-068/hist_env_torch_01.jpg",
				"recomposed_pose_url": "/api/jd/files/" + cid5Str + "/composed/shot_01_pose.png",
				"zoomed_env_url":      "/api/jd/files/" + cid5Str + "/composed/shot_01_scene.png",
				"viewfinder_url":      "/api/jd/files/" + cid5Str + "/composed/shot_01_viewfinder.png",
			},
			{
				"shot_index":          2,
				"shot_scale":          "OBJ_HERO",
				"shot_label":          "单手握持与真实点亮实测",
				"pose_uid":            "pose:pose-recycled-121",
				"pose_url":            "/api/jd/graphic/visual-assets/files/pose_single/hist_obj_torch_0009.jpg",
				"env_uid":             "env:env-missing-068-01",
				"env_url":             "/api/jd/graphic/visual-assets/files/env_sheet/env-068/hist_env_torch_01.jpg",
				"recomposed_pose_url": "/api/jd/files/" + cid5Str + "/composed/shot_02_pose.png",
				"zoomed_env_url":      "/api/jd/files/" + cid5Str + "/composed/shot_02_scene.png",
				"viewfinder_url":      "/api/jd/files/" + cid5Str + "/composed/shot_02_viewfinder.png",
			},
		},
	}
	raw5, _ := json.MarshalIndent(rec5, "", "  ")
	_ = writeFileAtomicBytes(filepath.Join(st.DataDir(), "jd", cid5Str, "recipe_meta.json"), raw5)

	firstParsed5, _ := getRecipe(cid5Str)
	if len(firstParsed5.Data.ShotsPlan) != 2 {
		t.Fatalf("expected 2 shots in cid5 on first GET, got %d", len(firstParsed5.Data.ShotsPlan))
	}
	if firstParsed5.Data.ShotsPlan[0].ShotScale != "OBJ_HERO" || firstParsed5.Data.ShotsPlan[1].ShotScale != "OBJ_HAND" || firstParsed5.Data.ShotsPlan[1].ZoomFactor != "1.5x" {
		t.Fatalf("expected first GET object scales normalized to OBJ_HERO/OBJ_HAND (1.5x), got %+v", firstParsed5.Data.ShotsPlan)
	}
	parsed5 := waitRecipeV2Ready(cid5, cid5Str, 2)
	if len(parsed5.Data.ShotsPlan) != 2 {
		t.Fatalf("expected 2 shots in cid5, got %d", len(parsed5.Data.ShotsPlan))
	}
	if parsed5.Data.ShotsPlan[0].ShotScale != "OBJ_HERO" || parsed5.Data.ShotsPlan[1].ShotScale != "OBJ_HAND" || parsed5.Data.ShotsPlan[1].ZoomFactor != "1.5x" {
		t.Fatalf("expected object scales normalized to OBJ_HERO/OBJ_HAND (1.5x), got %+v", parsed5.Data.ShotsPlan)
	}
	for i, sp := range parsed5.Data.ShotsPlan {
		if !strings.Contains(sp.ViewfinderURL, "_viewfinder_v2.jpg") {
			t.Fatalf("cid5 shot %d expected _viewfinder_v2.jpg url, got %q", i+1, sp.ViewfinderURL)
		}
		if lp := srv.resolveJdLocalPathFromServeURL(cid5, sp.ViewfinderURL); !jdLocalFileExists(lp) {
			t.Fatalf("cid5 shot %d expected v2 file on disk, got %q", i+1, lp)
		}
	}
	if jdLocalFileExists(histVf5) || jdLocalFileExists(histPose5) || jdLocalFileExists(histScene5) ||
		jdLocalFileExists(histVf5b) || jdLocalFileExists(histPose5b) || jdLocalFileExists(histScene5b) {
		t.Fatalf("expected legacy v1 png files cleaned up: vf1=%v pose1=%v scene1=%v vf2=%v pose2=%v scene2=%v",
			jdLocalFileExists(histVf5), jdLocalFileExists(histPose5), jdLocalFileExists(histScene5),
			jdLocalFileExists(histVf5b), jdLocalFileExists(histPose5b), jdLocalFileExists(histScene5b))
	}
}

func TestImportChineseFlatVisualAssetPack(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	zhRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(zhRoot, "动作"), 0o755)
	_ = os.MkdirAll(filepath.Join(zhRoot, "场景"), 0o755)
	_ = os.MkdirAll(filepath.Join(zhRoot, "色卡"), 0o755)
	_ = os.MkdirAll(filepath.Join(zhRoot, "规则"), 0o755)

	createTestJPEGFile(t, filepath.Join(zhRoot, "动作", "动作1.jpg"), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	createTestJPEGFile(t, filepath.Join(zhRoot, "动作", "静物1.jpg"), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	poseIdx := []map[string]any{
		{
			"id":               "pose-001",
			"asset_uid":        "pose:pose-001",
			"title":            "青年男性自然站姿",
			"cat_l3":           "",
			"product_mode":     "wearable",
			"pose_pool":        "WEAR_FULL",
			"placement":        "wear_stand",
			"body_zone":        "upper_body",
			"slot":             "FULL_BODY",
			"shot_scale":       "FULL_BODY",
			"gender":           "male",
			"age_group":        "young_adult",
			"action_prompt_cn": "户外放松自然站姿",
			"file_path":        "动作/动作1.jpg",
		},
		{
			"id":               "pose-002",
			"asset_uid":        "pose:pose-002",
			"title":            "静物桌面主视角",
			"cat_l3":           "",
			"product_mode":     "object",
			"pose_pool":        "STILL_ITEM",
			"placement":        "flatlay",
			"body_zone":        "object",
			"slot":             "DETAIL_POV",
			"shot_scale":       "OBJ_HERO",
			"gender":           "none",
			"age_group":        "all",
			"action_prompt_cn": "桌面主体居中构图",
			"file_path":        "动作/静物1.jpg",
		},
	}
	rawPoses, _ := json.MarshalIndent(poseIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "动作索引.json"), rawPoses, 0o644)

	createTestJPEGFile(t, filepath.Join(zhRoot, "场景", "场景1-1.jpg"), 400, 300, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	createTestJPEGFile(t, filepath.Join(zhRoot, "场景", "静物场景1-1.jpg"), 400, 300, color.RGBA{R: 90, G: 80, B: 70, A: 255})
	envIdx := []map[string]any{
		{
			"id":             "env-001-01",
			"asset_uid":      "env:env-001-01",
			"group_id":       "env-001",
			"scene_group_id": "env-001",
			"view_index":     1,
			"total_views":    1,
			"title":          "山野林间光影",
			"cat_l3":         "",
			"product_mode":   "wearable",
			"scene_usage":    "human",
			"space_env":      "outdoor",
			"season_tag":     "all_season",
			"env_variant":    "single",
			"lighting_tag":   "overcast_day",
			"suitable_zones": []string{"upper_body", "lower_body"},
			"env_prompt_cn":  "开阔山野步道空镜",
			"file_path":      "场景/场景1-1.jpg",
		},
		{
			"id":             "env-002-01",
			"asset_uid":      "env:env-002-01",
			"group_id":       "env-002",
			"scene_group_id": "env-002",
			"view_index":     1,
			"total_views":    1,
			"title":          "营地木桌桌面",
			"cat_l3":         "",
			"product_mode":   "object",
			"scene_usage":    "still",
			"space_env":      "outdoor",
			"season_tag":     "all_season",
			"env_variant":    "single",
			"lighting_tag":   "overcast_day",
			"suitable_zones": []string{"object"},
			"env_prompt_cn":  "干净户外木桌空镜",
			"file_path":      "场景/静物场景1-1.jpg",
		},
	}
	rawEnvs, _ := json.MarshalIndent(envIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "场景索引.json"), rawEnvs, 0o644)

	createTestPNGFile(t, filepath.Join(zhRoot, "色卡", "色卡1.png"), 240, 180, color.RGBA{R: 40, G: 44, B: 48, A: 255})
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "色卡矩阵.json"), []byte(`{
		"COLOR-DYN-001": {
			"id": "COLOR-DYN-001",
			"bucket": "dyn_hue_01_upper_body_001",
			"title": "深炭黑调 · 上装配色方案",
			"label": "深炭黑调 · 上装协调配色",
			"cat_l3": "通用基础",
			"body_zone": "upper_body",
			"primary_hex": "#2A2C30",
			"is_universal": true,
			"file_path": "色卡/色卡1.png",
			"zone_overrides": {"upper_body": {"upper_garment_hex": "#2A2C30"}}
		}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "素人骨相卡.json"), []byte(`[{"id":"PERSONA-ZH-1","title":"25岁青年","gender":"男","age":"25岁","age_group":"young_adult","prompt_only":true,"face_bone":"方圆骨相","hair":"短发","expression":"自然"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "机位规则.json"), []byte(`[{"id":"CAM-ZH-1","title":"26mm全身","prompt_only":true,"body_zones":["upper_body"],"shot_scales":["FULL_BODY"],"focal_length":"26mm","dof":"f/4.0"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "光影规则.json"), []byte(`[{"id":"LIGHT-ZH-1","title":"阴天自然光","prompt_only":true,"lighting_tag":"overcast_day","color_temp":"5800K"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhRoot, "规则", "资产清单.json"), []byte(`{"schema_version":"6.2.0","naming_scheme":"chinese_flat_v2"}`), 0o644)

	srv := New(st, "test-jwt-zh", "")
	_, code, err := srv.ImportVisualAssetsFromDir(zhRoot, "zh_test", true)
	if err != nil || code != http.StatusOK {
		t.Fatalf("ImportVisualAssetsFromDir(zhRoot) failed: code=%d err=%v", code, err)
	}

	items, stats, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if err != nil || len(items) != 8 || stats.Total != 8 {
		t.Fatalf("expected 8 imported zh assets, got len=%d stats=%+v err=%v", len(items), stats, err)
	}
	var colorFound, stillPoseFound, stillEnvFound bool
	for _, it := range items {
		if it.AssetUID == "color:COLOR-DYN-001" {
			colorFound = true
			if it.FileURL != "/api/jd/graphic/visual-assets/files/color_harmony/%E8%89%B2%E5%8D%A11.png" {
				t.Fatalf("expected flat color_harmony FileURL without category dir, got %s", it.FileURL)
			}
		}
		if it.AssetUID == "pose:pose-002" && it.PosePool == "STILL_ITEM" {
			stillPoseFound = true
		}
		if it.AssetUID == "env:env-002-01" && it.SceneUsage == "still" {
			stillEnvFound = true
		}
	}
	if !colorFound || !stillPoseFound || !stillEnvFound {
		t.Fatalf("missing expected zh imported flags: color=%v stillPose=%v stillEnv=%v", colorFound, stillPoseFound, stillEnvFound)
	}
}

func TestRunJdPromptRenderShotsErrorsOnMissingDeps(t *testing.T) {
	tmpDir := t.TempDir()
	fakeScript := filepath.Join(tmpDir, "fake_orchestrator.py")
	pyBody := `import json, sys
raw = sys.stdin.read()
print(json.dumps({
  "status": "OK",
  "compose_warnings": ["Pillow 或 numpy 不可用，已跳过取景器与重排线稿合成"],
  "shots_plan": [{"shot_index": 1, "shot_scale": "FULL_BODY"}]
}, ensure_ascii=False))
`
	if err := os.WriteFile(fakeScript, []byte(pyBody), 0o755); err != nil {
		t.Fatalf("write fake script failed: %v", err)
	}
	_, warnings, err := runJdPromptRenderShotsScript(context.Background(), fakeScript, map[string]any{
		"compose_out_dir": filepath.Join(tmpDir, "out"),
		"shots_plan":      []map[string]any{{"shot_index": 1}},
	})
	if err == nil {
		t.Fatalf("expected error when render-shots produces no v2 viewfinder due to missing Pillow/numpy, warnings=%v", warnings)
	}
}

func TestJdVisualAssetsImportV72FloorShapeSubSurfaceAndRecipes(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	zhV72Root := filepath.Join(base, "zh_v72_pack")
	for _, d := range []string{
		"动作/人物全身",
		"动作/手部特写/_通用形态桶",
		"动作/地面构图/扫地机器人",
		"场景/室内/地面落地",
		"场景/室内/桌面台面",
		"色卡",
		"规则",
	} {
		if mkErr := os.MkdirAll(filepath.Join(zhV72Root, d), 0o755); mkErr != nil {
			t.Fatalf("mkdir failed: %v", mkErr)
		}
	}

	// 同名 1.jpg 故意分布在两个子目录，验证托管落盘不会互相覆写
	createTestJPEGFile(t, filepath.Join(zhV72Root, "动作", "人物全身", "全身1.jpg"), 320, 480, color.RGBA{R: 245, G: 245, B: 245, A: 255})
	createTestJPEGFile(t, filepath.Join(zhV72Root, "动作", "手部特写", "_通用形态桶", "1.jpg"), 320, 480, color.RGBA{R: 230, G: 235, B: 240, A: 255})
	createTestJPEGFile(t, filepath.Join(zhV72Root, "动作", "地面构图", "扫地机器人", "1.jpg"), 320, 480, color.RGBA{R: 210, G: 215, B: 220, A: 255})

	poseIdx := []map[string]any{
		{
			"id":               "pose-001",
			"asset_uid":        "pose:pose-001",
			"title":            "日常自然站姿",
			"cat_l3":           "",
			"pose_category":    "human_full",
			"strict_cat_only":  false,
			"product_mode":     "wearable",
			"pose_pool":        "WEAR_FULL",
			"placement":        "wear_stand",
			"body_zone":        "upper_body",
			"slot":             "FULL_BODY",
			"shot_scale":       "FULL_BODY",
			"gender":           "female",
			"age_group":        "young_adult",
			"action_prompt_cn": "自然舒展站立",
			"file_path":        "动作/人物全身/全身1.jpg",
		},
		{
			"id":                 "pose-002",
			"asset_uid":          "pose:pose-002",
			"title":              "圆柱瓶罐握持",
			"cat_l3":             "_通用形态桶",
			"pose_category":      "handheld_closeup",
			"strict_cat_only":    false,
			"is_shape_archetype": true,
			"shape_archetype":    "cylinder_grip",
			"product_mode":       "object",
			"pose_pool":          "STILL_ITEM",
			"placement":          "flatlay",
			"body_zone":          "object",
			"slot":               "DETAIL_POV",
			"shot_scale":         "OBJ_HAND",
			"gender":             "none",
			"age_group":          "all",
			"action_prompt_cn":   "单手握持圆柱瓶身",
			"file_path":          "动作/手部特写/_通用形态桶/1.jpg",
		},
		{
			"id":               "pose-003",
			"asset_uid":        "pose:pose-003",
			"title":            "扫地机低机位地面构图",
			"cat_l3":           "扫地机器人",
			"pose_category":    "floor_layout",
			"strict_cat_only":  true,
			"product_mode":     "object",
			"pose_pool":        "STILL_ITEM",
			"placement":        "floor_stand",
			"body_zone":        "object",
			"slot":             "DETAIL_POV",
			"shot_scale":       "OBJ_HERO",
			"gender":           "none",
			"age_group":        "all",
			"action_prompt_cn": "低机位贴地斜俯拍",
			"file_path":        "动作/地面构图/扫地机器人/1.jpg",
		},
	}
	rawPoses, _ := json.MarshalIndent(poseIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "动作索引.json"), rawPoses, 0o644)

	createTestJPEGFile(t, filepath.Join(zhV72Root, "场景", "室内", "地面落地", "室地1-1.jpg"), 400, 300, color.RGBA{R: 165, G: 155, B: 145, A: 255})
	createTestJPEGFile(t, filepath.Join(zhV72Root, "场景", "室内", "桌面台面", "室桌1-1.jpg"), 400, 300, color.RGBA{R: 215, G: 210, B: 205, A: 255})
	envIdx := []map[string]any{
		{
			"id":             "env-001-01",
			"asset_uid":      "env:env-001-01",
			"group_id":       "env-001",
			"scene_group_id": "env-001",
			"view_index":     1,
			"total_views":    1,
			"title":          "室内实木地板落地空间",
			"product_mode":   "object",
			"scene_usage":    "still",
			"space_env":      "indoor",
			"carrier_type":   "floor_surface",
			"placement":      "floor_stand",
			"season_tag":     "all_season",
			"env_variant":    "single",
			"lighting_tag":   "indoor_window",
			"suitable_zones": []string{"object"},
			"env_prompt_cn":  "室内实木地板地面落地空间",
			"file_path":      "场景/室内/地面落地/室地1-1.jpg",
		},
		{
			"id":             "env-002-01",
			"asset_uid":      "env:env-002-01",
			"group_id":       "env-002",
			"scene_group_id": "env-002",
			"view_index":     1,
			"total_views":    1,
			"title":          "洗漱梳妆大理石台面",
			"product_mode":   "object",
			"scene_usage":    "still",
			"space_env":      "indoor",
			"carrier_type":   "tabletop",
			"sub_surface":    "vanity_bath",
			"placement":      "flatlay",
			"season_tag":     "all_season",
			"env_variant":    "single",
			"lighting_tag":   "indoor_window",
			"suitable_zones": []string{"object"},
			"env_prompt_cn":  "大理石洗漱梳妆台面空镜",
			"file_path":      "场景/室内/桌面台面/室桌1-1.jpg",
		},
	}
	rawEnvs, _ := json.MarshalIndent(envIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "场景索引.json"), rawEnvs, 0o644)

	createTestPNGFile(t, filepath.Join(zhV72Root, "色卡", "色卡1.png"), 240, 180, color.RGBA{R: 42, G: 44, B: 48, A: 255})
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "色卡矩阵.json"), []byte(`{
		"COLOR-DYN-001": {
			"id": "COLOR-DYN-001",
			"bucket": "dyn_hue_01_object_001",
			"title": "深炭黑调 · 通用配色方案",
			"label": "深炭黑调 · 通用协调配色",
			"cat_l3": "通用基础",
			"body_zone": "object",
			"primary_hex": "#2A2C30",
			"is_universal": true,
			"file_path": "色卡/色卡1.png",
			"zone_overrides": {"object": {"primary_hex": "#2A2C30"}}
		}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "素人骨相卡.json"), []byte(`[{"id":"PERSONA-V72-1","title":"25岁女性","gender":"female","age_group":"young_adult","prompt_only":true,"face_bone":"鹅蛋脸","hair":"黑发","expression":"自然"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "机位规则.json"), []byte(`[{"id":"CAM-V72-1","title":"室内地面低机位","prompt_only":true,"body_zones":["object"],"shot_scales":["OBJ_HERO"],"focal_length":"28mm","dof":"f/4.0"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "光影规则.json"), []byte(`[{"id":"LIGHT-V72-1","title":"室内自然窗光","prompt_only":true,"lighting_tag":"indoor_window","color_temp":"5500K"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "类目镜头配方.json"), []byte(`{
		"schema_version": "7.2.0",
		"recipes": {
			"扫地机器人": {
				"carrier_type": "floor_surface",
				"allowed_pose_categories": ["floor_layout"],
				"preferred_shot_scales": ["OBJ_HERO"],
				"custom_v72_marker": true
			}
		}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(zhV72Root, "规则", "资产清单.json"), []byte(`{"schema_version":"7.2.0","naming_scheme":"chinese_hierarchical_v7"}`), 0o644)

	srv := New(st, "test-jwt-v72", "")
	_, code, err := srv.ImportVisualAssetsFromDir(zhV72Root, "v72_test", true)
	if err != nil || code != http.StatusOK {
		t.Fatalf("ImportVisualAssetsFromDir(zhV72Root) failed: code=%d err=%v", code, err)
	}

	snapPath := st.JdVisualAssetsSnapshotPath()
	rawSnap, rErr := os.ReadFile(snapPath)
	if rErr != nil {
		t.Fatalf("read snapshot failed: %v", rErr)
	}
	var snap model.JdVisualAssetSnapshot
	if uErr := json.Unmarshal(rawSnap, &snap); uErr != nil {
		t.Fatalf("unmarshal snapshot failed: %v", uErr)
	}
	if snap.SchemaVersion != "7.2.0" {
		t.Fatalf("expected snapshot SchemaVersion='7.2.0', got %q", snap.SchemaVersion)
	}
	if len(snap.CategoryShotRecipes) == 0 {
		t.Fatalf("expected non-empty CategoryShotRecipes in snapshot")
	}

	var shapePose, floorPose *model.JdVisualAssetSnapshotPose
	for i := range snap.Poses {
		switch snap.Poses[i].AssetUID {
		case "pose:pose-002":
			shapePose = &snap.Poses[i]
		case "pose:pose-003":
			floorPose = &snap.Poses[i]
		}
	}
	if shapePose == nil || floorPose == nil {
		t.Fatalf("missing expected imported poses in snapshot: poses=%+v", snap.Poses)
	}
	if shapePose.FilePath == floorPose.FilePath || shapePose.FileURL == floorPose.FileURL {
		t.Fatalf("expected distinct disk FilePath/FileURL for colliding basename 1.jpg, got same path=%q url=%q", shapePose.FilePath, shapePose.FileURL)
	}
	if !shapePose.IsShapeArchetype || shapePose.StrictCatOnly || shapePose.ShapeArchetype != "cylinder_grip" {
		t.Fatalf("unexpected _通用形态桶 fields: %+v", *shapePose)
	}
	if floorPose.PoseCategory != "floor_layout" || floorPose.Placement != "floor_stand" || !floorPose.StrictCatOnly || floorPose.CatL3 != "扫地机器人" {
		t.Fatalf("unexpected floor_layout fields: %+v", *floorPose)
	}

	var floorEnv, tableEnv *model.JdVisualAssetSnapshotEnv
	for i := range snap.EnvSheets {
		switch snap.EnvSheets[i].AssetUID {
		case "env:env-001-01":
			floorEnv = &snap.EnvSheets[i]
		case "env:env-002-01":
			tableEnv = &snap.EnvSheets[i]
		}
	}
	if floorEnv == nil || tableEnv == nil {
		t.Fatalf("missing expected imported envs in snapshot: envs=%+v", snap.EnvSheets)
	}
	if floorEnv.CarrierType != "floor_surface" || floorEnv.Placement != "floor_stand" {
		t.Fatalf("unexpected floor_surface env fields: %+v", *floorEnv)
	}
	if tableEnv.CarrierType != "tabletop" || tableEnv.SubSurface != "vanity_bath" {
		t.Fatalf("unexpected tabletop sub_surface env fields: %+v", *tableEnv)
	}

	// 验证下游 03_图文提示词编排 脚本可消费 Go 生成的 index_snapshot.json（is_v7_pack=True + category_shot_recipes）
	orchScriptsDir := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts"))
	pyCmd := exec.Command(
		"python3", "-B", "-c",
		`import json, sys; from pathlib import Path; sys.path.insert(0, sys.argv[1]); import prompt_orchestrator as po; b = po.load_assets_and_defaults(Path(sys.argv[2])); print(json.dumps({"is_v7_pack": b.get("is_v7_pack"), "recipes": b.get("category_shot_recipes")}, ensure_ascii=False))`,
		orchScriptsDir, snapPath,
	)
	outBytes, pyErr := pyCmd.CombinedOutput()
	if pyErr != nil {
		t.Fatalf("prompt_orchestrator.load_assets_and_defaults failed: %v, out=%s", pyErr, string(outBytes))
	}
	var parsed map[string]any
	if jErr := json.Unmarshal(outBytes, &parsed); jErr != nil {
		t.Fatalf("unmarshal python output failed: %v, raw=%s", jErr, string(outBytes))
	}
	if parsed["is_v7_pack"] != true {
		t.Fatalf("expected is_v7_pack=true, got %#v", parsed)
	}
	recipesMap, _ := parsed["recipes"].(map[string]any)
	innerRecipes, _ := recipesMap["recipes"].(map[string]any)
	robotRecipe, _ := innerRecipes["扫地机器人"].(map[string]any)
	if robotRecipe == nil || robotRecipe["custom_v72_marker"] != true {
		t.Fatalf("expected custom_v72_marker recipe in orchestrator bundle, got %#v", parsed["recipes"])
	}
}

func TestImportV73MinimalPackPreservesRealismFieldsAndSingleEnvVlmSwitch(t *testing.T) {
	tmpRoot := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(tmpRoot, "app.db"), DataDir: tmpRoot})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	v73Root := filepath.Join(tmpRoot, "资产库_v73")
	for _, sub := range []string{
		filepath.Join("动作", "人物"),
		filepath.Join("动作", "静物"),
		"场景",
		"色卡",
		"规则",
	} {
		if err := os.MkdirAll(filepath.Join(v73Root, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s failed: %v", sub, err)
		}
	}

	createTestPNGFile(t, filepath.Join(v73Root, "动作", "人物", "人物1.jpg"), 180, 240, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	createTestPNGFile(t, filepath.Join(v73Root, "动作", "静物", "静物1.jpg"), 180, 240, color.RGBA{R: 40, G: 40, B: 40, A: 255})
	createTestPNGFile(t, filepath.Join(v73Root, "场景", "场景1-1.jpg"), 180, 240, color.RGBA{R: 185, G: 195, B: 205, A: 255})
	createTestPNGFile(t, filepath.Join(v73Root, "场景", "场景1-2.jpg"), 180, 240, color.RGBA{R: 175, G: 188, B: 198, A: 255})
	createTestPNGFile(t, filepath.Join(v73Root, "色卡", "色卡1.png"), 240, 180, color.RGBA{R: 48, G: 52, B: 58, A: 255})

	poseIdx := []map[string]any{
		{
			"id":                   "pose-001",
			"asset_uid":            "pose:pose-001",
			"title":                "室内健身训练鞋站姿",
			"cat_l3":               "训练鞋",
			"pose_category":        "human_full",
			"strict_cat_only":      false,
			"product_mode":         "wearable",
			"placement":            "wear_stand",
			"body_zone":            "upper_body",
			"slot":                 "FULL_BODY",
			"shot_scale":           "FULL_BODY",
			"gender":               "female",
			"age_group":            "young_adult",
			"camera_pitch":         "eye_level",
			"style_vibe":           "sport_energetic",
			"camera_height_mode":   "chest_eye",
			"contact_physics_cn":   "前掌鞋底紧贴地板并带2mm接触阴影",
			"scale_anchor_cn":      "头肩跨宽与鞋长严格1比1",
			"candid_micro_expr_cn": "抬眼确认呼吸节律的松弛微扬眉",
			"thirds_anchor":        "left_third",
			"subject_height_ratio": 0.64,
			"headroom_ratio":       0.24,
			"composition_cn":       "左三分偏轴构图，人物占画幅高约64%，头顶留白约24%",
			"prop_tag":             "cap_or_hat",
			"prop_generic_desc":    "头戴素色棒球帽",
			"accessory_tags":       []string{"cap_or_hat", "water_bottle_or_gear"},
			"accessory_desc_cn":    "头戴素色棒球帽并随手拿运动水壶",
			"action_prompt_cn":     "自然微迈步热身站姿",
			"pose_pool":            "WEAR_FULL",
			"file_path":            "动作/人物/人物1.jpg",
		},
		{
			"id":                 "pose-002",
			"asset_uid":          "pose:pose-002",
			"title":              "桌面保温杯摆拍",
			"cat_l3":             "保温杯",
			"pose_category":      "still_layout",
			"strict_cat_only":    true,
			"product_mode":       "object",
			"placement":          "flatlay",
			"body_zone":          "object",
			"slot":               "DETAIL_POV",
			"shot_scale":         "OBJ_HERO",
			"gender":             "none",
			"age_group":          "all",
			"style_vibe":         "desk_minimal",
			"camera_height_mode": "desk_45",
			"contact_physics_cn": "杯底稳贴桌面投下清晰接触阴影",
			"scale_anchor_cn":    "杯身高度约贴合成人掌宽1.4倍",
			"action_prompt_cn":   "木桌斜侧静置摆拍",
			"pose_pool":          "STILL_ITEM",
			"file_path":          "动作/静物/静物1.jpg",
		},
	}
	rawPoses, _ := json.MarshalIndent(poseIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "动作索引.json"), rawPoses, 0o644)

	envIdx := []map[string]any{
		{
			"id":                 "env-001-01",
			"group_id":           "env-001",
			"scene_group_id":     "env-001",
			"asset_uid":          "env:env-001-01",
			"view_index":         1,
			"total_views":        2,
			"title":              "室内健身训练场馆01",
			"env_variant":        "single",
			"is_indoor":          true,
			"space_env":          "indoor",
			"carrier_type":       "human_space",
			"scene_usage":        "human",
			"product_mode":       "wearable",
			"season_tag":         "all_season",
			"style_vibe":         "sport_energetic",
			"camera_height_mode": "chest_eye",
			"floor_y":            0.73,
			"composition_cn":     "室内三分线留白构图，地面基准线位于画面73%处",
			"lighting_tag":       "indoor_window",
			"suitable_zones":     []string{"upper_body", "footwear"},
			"env_prompt_cn":      "自然窗光室内健身房训练场地",
			"file_path":          "场景/场景1-1.jpg",
		},
		{
			"id":                 "env-001-02",
			"group_id":           "env-001",
			"scene_group_id":     "env-001",
			"asset_uid":          "env:env-001-02",
			"view_index":         2,
			"total_views":        2,
			"title":              "室内健身训练场馆02",
			"env_variant":        "single",
			"is_indoor":          true,
			"space_env":          "indoor",
			"carrier_type":       "human_space",
			"scene_usage":        "human",
			"product_mode":       "wearable",
			"season_tag":         "all_season",
			"style_vibe":         "sport_energetic",
			"camera_height_mode": "chest_eye",
			"floor_y":            0.73,
			"composition_cn":     "室内三分线留白构图，地面基准线位于画面73%处",
			"lighting_tag":       "indoor_window",
			"suitable_zones":     []string{"upper_body", "footwear"},
			"env_prompt_cn":      "自然窗光室内健身房训练场地视角2",
			"file_path":          "场景/场景1-2.jpg",
		},
	}
	rawEnvs, _ := json.MarshalIndent(envIdx, "", "  ")
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "场景索引.json"), rawEnvs, 0o644)
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "色卡矩阵.json"), []byte(`{
		"COLOR-DYN-V73": {
			"id": "COLOR-DYN-V73",
			"title": "深炭黑调",
			"label": "深炭黑调",
			"cat_l3": "通用基础",
			"body_zone": "upper_body",
			"primary_hex": "#30343A",
			"is_universal": true,
			"file_path": "色卡/色卡1.png",
			"zone_overrides": {"upper_body": {"primary_hex": "#30343A"}}
		}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "素人骨相卡.json"), []byte(`[{"id":"PERSONA-V73-1","title":"25岁女性","gender":"female","age_group":"young_adult","prompt_only":true,"face_bone":"鹅蛋脸","hair":"黑发","expression":"自然"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "机位规则.json"), []byte(`[{"id":"CAM-V73-1","title":"平视日常抓拍","prompt_only":true,"body_zones":["upper_body"],"shot_scales":["FULL_BODY"],"focal_length":"26mm","dof":"f/4.0"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "光影规则.json"), []byte(`[{"id":"LIGHT-V73-1","title":"室内自然窗光","prompt_only":true,"lighting_tag":"indoor_window","color_temp":"5500K"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(v73Root, "规则", "资产清单.json"), []byte(`{"schema_version":"7.3.0","naming_scheme":"chinese_minimal_v73"}`), 0o644)

	srv := New(st, "test-jwt-v73", "")
	_, code, err := srv.ImportVisualAssetsFromDir(v73Root, "v73_test", true)
	if err != nil || code != http.StatusOK {
		t.Fatalf("ImportVisualAssetsFromDir(v73Root) failed: code=%d err=%v", code, err)
	}

	snap, snapPath := srv.loadOrRefreshVisualAssetsSnapshot()
	if snap == nil || snapPath == "" {
		t.Fatalf("expected non-nil v7.3 snapshot")
	}
	var wearPose *model.JdVisualAssetSnapshotPose
	for i := range snap.Poses {
		if snap.Poses[i].AssetUID == "pose:pose-001" {
			wearPose = &snap.Poses[i]
			break
		}
	}
	if wearPose == nil {
		t.Fatalf("missing pose:pose-001 in snapshot")
	}
	if wearPose.StyleVibe != "sport_energetic" || wearPose.CameraHeightMode != "chest_eye" ||
		wearPose.ContactPhysicsCN == "" || wearPose.ScaleAnchorCN == "" || wearPose.CandidMicroExprCN == "" ||
		wearPose.ThirdsAnchor != "left_third" || wearPose.SubjectHeightRatio < 0.60 || wearPose.HeadroomRatio < 0.20 ||
		wearPose.CompositionCN == "" || wearPose.PropTag != "cap_or_hat" ||
		len(wearPose.AccessoryTags) != 2 || wearPose.AccessoryTags[0] != "cap_or_hat" || wearPose.AccessoryDescCN == "" {
		t.Fatalf("expected v7.3 realism, composition & accessory fields preserved in snapshot pose, got %+v", *wearPose)
	}
	if len(snap.EnvSheets) != 2 || snap.EnvSheets[0].StyleVibe != "sport_energetic" || snap.EnvSheets[0].CameraHeightMode != "chest_eye" ||
		snap.EnvSheets[0].FloorY < 0.70 || snap.EnvSheets[0].CompositionCN == "" {
		t.Fatalf("expected 2 v7.3 env sheets with style_vibe, camera_height_mode & composition fields, got %+v", snap.EnvSheets)
	}
	if len(snap.PersonaCards) == 0 || snap.PersonaCards[0]["prompt_anchor"] == "" {
		t.Fatalf("expected persona card prompt_anchor populated, got %+v", snap.PersonaCards)
	}

	// 验证 multi_angle 模式下 Stage-2 VLM 二次改选允许切换到 2 视角 single 场景组并循环铺满 4 镜
	out := &rawPromptOrchestratorStdout{ProductMode: "wearable"}
	shots := []JdOrchestratorShotPlan{
		{ShotIndex: 1, ShotScale: "FULL_BODY", EnvUID: "env:old-01", SceneGroupID: "env-old"},
		{ShotIndex: 2, ShotScale: "THREE_QUARTER", EnvUID: "env:old-01", SceneGroupID: "env-old"},
		{ShotIndex: 3, ShotScale: "CHEST_HALF", EnvUID: "env:old-01", SceneGroupID: "env-old"},
		{ShotIndex: 4, ShotScale: "MACRO_DETAIL", EnvUID: "env:old-01", SceneGroupID: "env-old"},
	}
	enriched := map[string]any{}
	_ = applyVlmReintegrationResult(
		&vlmOrchestrateReintegrationResp{SelectedEnvUID: "env:env-001-01"},
		"vlm-test",
		snap,
		out,
		"multi_angle",
		"upper_body",
		false,
		&shots,
		map[string]string{},
		enriched,
	)
	if enriched["env_uid"] != "env:env-001-01" || enriched["env_variant"] != "single" {
		t.Fatalf("expected VLM switch to 2-view single env group in multi_angle mode, got enriched=%+v", enriched)
	}
	for idx, sp := range shots {
		if sp.SceneGroupID != "env-001" {
			t.Fatalf("shot %d expected SceneGroupID=env-001, got %q", idx+1, sp.SceneGroupID)
		}
	}
}

func TestJdVisualAssetsCrossSkuConcurrencyNoCollision(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-concurrency", "")
	srv.EnsureBuiltinCenterSkills()

	// 构建 3 组同条件场景（含 1 张单图组与 4 张多视角组）与 12 个不同动作，确保两个不同 SKU 并发不会撞出相同动作
	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")
	envList := make([]map[string]any, 0, 6)
	for gi, g := range []struct {
		gid string
		cnt int
	}{{"ENV-CC-1", 1}, {"ENV-CC-2", 2}, {"ENV-CC-3", 4}} {
		for vi := 1; vi <= g.cnt; vi++ {
			fname := fmt.Sprintf("%s_V%d.png", g.gid, vi)
			createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fname), 400, 500, color.RGBA{R: uint8(70 + gi*30 + vi*5), G: 110, B: 130, A: 255})
			envList = append(envList, map[string]any{
				"asset_uid":           fmt.Sprintf("env:%s_V%d", g.gid, vi),
				"title":               fmt.Sprintf("并发场景%d", gi+1),
				"scene_group_id":      g.gid,
				"view_index":          vi,
				"lighting_tag":        "overcast_soft",
				"env_variant":         "multi_angle",
				"space_type":          "outdoor_nature",
				"suitable_categories": []string{"冲锋衣裤"},
				"product_mode":        "wearable",
				"file_path":           "env_sheets/" + fname,
				"env_prompt_cn":       "户外实景步道",
			})
		}
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	poseList := make([]map[string]any, 0, 12)
	families := []string{"stand_casual", "walk_stride", "pocket_casual", "touch_garment"}
	for pi := 1; pi <= 12; pi++ {
		fname := fmt.Sprintf("pose_cc_%02d.png", pi)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fname), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		sc := "FULL_BODY"
		slot := "FULL_BODY"
		if pi%3 == 0 {
			sc = "CHEST_HALF"
			slot = "HALF_BODY"
		}
		poseList = append(poseList, map[string]any{
			"asset_uid":        fmt.Sprintf("pose:cc-%02d", pi),
			"title":            fmt.Sprintf("女青年动作%02d", pi),
			"slot":             slot,
			"shot_scale":       sc,
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      families[pi%len(families)],
			"action_prompt_cn": "自然日常抓拍姿态",
			"file_path":        "pose_singles/" + fname,
		})
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "cc-batch"); iErr != nil {
		t.Fatalf("import concurrency pack failed: %v", iErr)
	}

	mvImg := filepath.Join(base, "mv.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 40, G: 50, B: 60, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false

	var skus [2]model.JdSkuPoolItem
	for idx := 0; idx < 2; idx++ {
		id, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:   fmt.Sprintf("SKU-CC-SAME-%d", idx+1),
			SkuName: "户外防风硬壳冲锋衣女款",
			CatL1:   "运动户外",
			CatL2:   "户外服饰",
			CatL3:   "冲锋衣裤",
			Multiview: &model.JdSkuMultiview{
				Status:         "ready",
				Summary:        "女款户外防风硬壳冲锋衣，纯素面连帽无背标设计",
				VerifiedViews:  []string{"FRONT", "SIDE45"},
				HasBack:        false,
				HasSide:        true,
				HasVisibleLogo: &hasLogo,
			},
		})
		if sErr != nil {
			t.Fatalf("save sku %d failed: %v", idx, sErr)
		}
		it, _ := st.GetJdSkuPoolItem(id)
		skus[idx] = *it
		defer releaseSkuRecipeSlot(it.ID, 1)
	}

	var results [2]jdOrchestratorResult
	var wg sync.WaitGroup
	barrier := make(chan struct{})
	for idx := 0; idx < 2; idx++ {
		idx := idx
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-barrier
			results[idx] = srv.orchestrateJdPostWithSkillOpts(
				context.Background(),
				skus[idx],
				*skus[idx].Multiview,
				mvRaw,
				"data:image/png;base64,MV",
				1,
				true,
				0,
				"single",
				"multi_angle",
				false,
				true,
			)
		}()
	}
	close(barrier)
	wg.Wait()

	for idx := 0; idx < 2; idx++ {
		if results[idx].Skipped || len(results[idx].ShotsPlan) != 4 {
			t.Fatalf("sku %d orchestrate failed or skipped: skipped=%v reason=%q shots=%d", idx, results[idx].Skipped, results[idx].SkipReason, len(results[idx].ShotsPlan))
		}
	}
	poses0 := []string{results[0].ShotsPlan[0].PoseUID, results[0].ShotsPlan[1].PoseUID, results[0].ShotsPlan[2].PoseUID, results[0].ShotsPlan[3].PoseUID}
	poses1 := []string{results[1].ShotsPlan[0].PoseUID, results[1].ShotsPlan[1].PoseUID, results[1].ShotsPlan[2].PoseUID, results[1].ShotsPlan[3].PoseUID}
	if strings.Join(poses0, ",") == strings.Join(poses1, ",") {
		t.Fatalf("concurrent different SKUs collided on exact same 4 poses: %v vs %v", poses0, poses1)
	}
	if results[0].ShotsPlan[0].SceneGroupID == results[1].ShotsPlan[0].SceneGroupID {
		t.Fatalf("concurrent different SKUs collided on same scene group %q", results[0].ShotsPlan[0].SceneGroupID)
	}
}

func TestJdVisualAssetsStrictRoundRobinRotation(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-rr", "")
	srv.EnsureBuiltinCenterSkills()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")
	envList := make([]map[string]any, 0, 12)
	groupIDs := []string{"ENV-RR-1", "ENV-RR-2", "ENV-RR-3"}
	for gi, gid := range groupIDs {
		for vi := 1; vi <= 4; vi++ {
			fname := fmt.Sprintf("%s_V%d.png", gid, vi)
			createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fname), 400, 500, color.RGBA{R: uint8(80 + gi*35 + vi*8), G: 120, B: 140, A: 255})
			envList = append(envList, map[string]any{
				"asset_uid":           fmt.Sprintf("env:%s_V%d", gid, vi),
				"title":               fmt.Sprintf("轮询户外场景%d", gi+1),
				"scene_group_id":      gid,
				"view_index":          vi,
				"lighting_tag":        "overcast_soft",
				"env_variant":         "multi_angle",
				"space_type":          "outdoor_nature",
				"suitable_categories": []string{"冲锋衣裤"},
				"product_mode":        "wearable",
				"file_path":           "env_sheets/" + fname,
				"env_prompt_cn":       "户外步道",
				"env_visual_facts":    "户外自然石板路，光线均匀。",
			})
		}
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	poseList := make([]map[string]any, 0, 8)
	families := []string{"stand_casual", "walk_stride", "pocket_casual", "touch_garment"}
	for pi := 1; pi <= 8; pi++ {
		fname := fmt.Sprintf("pose_rr_%02d.png", pi)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fname), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		sc := "FULL_BODY"
		slot := "FULL_BODY"
		if pi%2 == 0 {
			sc = "CHEST_HALF"
			slot = "HALF_BODY"
		}
		poseList = append(poseList, map[string]any{
			"asset_uid":        fmt.Sprintf("pose:rr-%02d", pi),
			"title":            fmt.Sprintf("轮询动作%02d", pi),
			"slot":             slot,
			"shot_scale":       sc,
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      families[pi%len(families)],
			"action_prompt_cn": "自然街拍动作",
			"file_path":        "pose_singles/" + fname,
		})
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "rr-batch"); iErr != nil {
		t.Fatalf("import round-robin pack failed: %v", iErr)
	}

	mvImg := filepath.Join(base, "mv.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 40, G: 50, B: 60, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false

	pickedGroups := make([]string, 0, 6)
	groupCounts := map[string]int{}
	poseCounts := map[string]int{}

	for idx := 0; idx < 6; idx++ {
		id, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:   fmt.Sprintf("SKU-RR-%02d", idx+1),
			SkuName: fmt.Sprintf("户外防风硬壳冲锋衣女款_%d", idx+1),
			CatL1:   "运动户外",
			CatL2:   "户外服饰",
			CatL3:   "冲锋衣裤",
			Multiview: &model.JdSkuMultiview{
				Status:         "ready",
				Summary:        "女款户外防风硬壳冲锋衣，纯素面连帽无背标设计",
				VerifiedViews:  []string{"FRONT", "SIDE45"},
				HasBack:        false,
				HasSide:        true,
				HasVisibleLogo: &hasLogo,
			},
		})
		if sErr != nil {
			t.Fatalf("save sku %d failed: %v", idx, sErr)
		}
		it, _ := st.GetJdSkuPoolItem(id)
		res := srv.orchestrateJdPostWithSkillOpts(
			context.Background(), *it, *it.Multiview, mvRaw, "data:image/png;base64,MV",
			1, true, 0, "single", "multi_angle", false, true,
		)
		releaseSkuRecipeSlot(it.ID, 1)
		if res.Skipped || len(res.ShotsPlan) != 4 {
			t.Fatalf("round %d orchestrate failed or skipped: skipped=%v reason=%q", idx+1, res.Skipped, res.SkipReason)
		}
		gid := res.ShotsPlan[0].SceneGroupID
		pickedGroups = append(pickedGroups, gid)
		groupCounts[gid]++

		var envUIDs, poseUIDs []string
		for _, sp := range res.ShotsPlan {
			if sp.EnvUID != "" {
				envUIDs = append(envUIDs, sp.EnvUID)
			}
			if sp.PoseUID != "" {
				poseUIDs = append(poseUIDs, sp.PoseUID)
				poseCounts[sp.PoseUID]++
			}
		}
		if err := st.RecordJdVisualAssetUsageForContent(int64(idx+100), it.ID, it.SkuID, 1, gid, envUIDs, poseUIDs, int64(1700000000+idx)); err != nil {
			t.Fatalf("record usage failed: %v", err)
		}
	}

	firstRoundSet := map[string]bool{pickedGroups[0]: true, pickedGroups[1]: true, pickedGroups[2]: true}
	if len(firstRoundSet) != 3 {
		t.Fatalf("前3次应先全轮询覆盖3个不同场景组，实际=%v", pickedGroups[:3])
	}
	for _, gid := range groupIDs {
		if groupCounts[gid] != 2 {
			t.Fatalf("6次编排后每个场景组应严格各被使用2次，实际 %s=%d (all=%v)", gid, groupCounts[gid], pickedGroups)
		}
	}
	if len(poseCounts) != 8 {
		t.Fatalf("6轮(24镜)应全轮询覆盖全部8个动作，实际仅命中 %d 个: %v", len(poseCounts), poseCounts)
	}
	for uid, cnt := range poseCounts {
		if cnt < 2 || cnt > 4 {
			t.Fatalf("动作 %s 轮询偏差过大: count=%d (all=%v)", uid, cnt, poseCounts)
		}
	}
}

func TestJdPoseWireframeDirectionAndActionStrictLock(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-pose-lock", "")
	srv.EnsureBuiltinCenterSkills()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")

	// 1) 构造非对称且明显偏右（x ≈ 0.62W，右侧伸臂宽于左侧）的人像线稿 PNG（300x400），验证重排后不搬移左右、不水平镜像翻转
	writeAsymRightPosePNG := func(dst string) {
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o755); mkErr != nil {
			t.Fatalf("mkdir failed: %v", mkErr)
		}
		img := image.NewRGBA(image.Rect(0, 0, 300, 400))
		for y := 0; y < 400; y++ {
			for x := 0; x < 300; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
		// 躯干中心在 x=186 (0.62 * 300)，头部/躯干/双腿 y∈[55,345]
		for y := 55; y <= 345; y++ {
			for x := 180; x <= 192; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 15, G: 15, B: 15, A: 255})
			}
		}
		// 仅向右上方大幅伸出手臂（x∈[192,248], y∈[125,138]），左侧无伸臂 -> 明显非对称朝向特征
		for y := 125; y <= 138; y++ {
			for x := 192; x <= 248; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 15, G: 15, B: 15, A: 255})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("encode asym pose failed: %v", err)
		}
		if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
			t.Fatalf("write asym pose failed: %v", err)
		}
	}

	writeAsymRightPosePNG(filepath.Join(packDir, "pose_singles", "pose_asym_full.png"))
	writeAsymRightPosePNG(filepath.Join(packDir, "pose_singles", "pose_asym_half.png"))
	writeAsymRightPosePNG(filepath.Join(packDir, "pose_singles", "pose_asym_tq.png"))
	writeAsymRightPosePNG(filepath.Join(packDir, "pose_singles", "pose_asym_macro.png"))

	poseList := []map[string]any{
		{
			"asset_uid":        "pose:asym-full-01",
			"title":            "偏右朝右全身站姿",
			"slot":             "FULL_BODY",
			"shot_scale":       "FULL_BODY",
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "男",
			"age_group":        "young_adult",
			"head_direction":   "微侧向右",
			"pose_family":      "stand_casual",
			"action_prompt_cn": "全身偏右自然站立右手轻抬",
			"file_path":        "pose_singles/pose_asym_full.png",
		},
		{
			"asset_uid":        "pose:asym-half-02",
			"title":            "偏右自然垂手半身",
			"slot":             "HALF_BODY",
			"shot_scale":       "CHEST_HALF",
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "男",
			"age_group":        "young_adult",
			"head_direction":   "微侧向右",
			"pose_family":      "walk_stride",
			"action_prompt_cn": "双手自然垂落微侧驻足",
			"file_path":        "pose_singles/pose_asym_half.png",
		},
		{
			"asset_uid":        "pose:asym-tq-03",
			"title":            "七分身自然站姿",
			"slot":             "FULL_BODY",
			"shot_scale":       "THREE_QUARTER",
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "男",
			"age_group":        "young_adult",
			"head_direction":   "正前方",
			"pose_family":      "pocket_casual",
			"action_prompt_cn": "七分身平视缓步",
			"file_path":        "pose_singles/pose_asym_tq.png",
		},
		{
			"asset_uid":        "pose:asym-macro-04",
			"title":            "织物袖口局部微距",
			"slot":             "DETAIL_POV",
			"shot_scale":       "MACRO_DETAIL",
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "男",
			"age_group":        "young_adult",
			"pose_family":      "touch_garment",
			"action_prompt_cn": "局部面料质感特写",
			"file_path":        "pose_singles/pose_asym_macro.png",
		},
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	envList := make([]map[string]any, 0, 4)
	for vi := 1; vi <= 4; vi++ {
		fname := fmt.Sprintf("env_asym_%02d.png", vi)
		createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fname), 400, 500, color.RGBA{R: uint8(110 + vi*10), G: 120, B: 130, A: 255})
		envList = append(envList, map[string]any{
			"asset_uid":           fmt.Sprintf("env:asym-g1-%02d", vi),
			"title":               "城市灰墙步道",
			"scene_group_id":      "ENV-ASYM-G1",
			"view_index":          vi,
			"lighting_tag":        "overcast_soft",
			"env_variant":         "multi_angle",
			"space_type":          "outdoor_street",
			"suitable_categories": []string{"卫衣/套头衫"},
			"product_mode":        "wearable",
			"file_path":           "env_sheets/" + fname,
			"env_prompt_cn":       "城市灰墙人行步道",
			"env_visual_facts":    "城市灰墙与石板路面，光线均匀。",
		})
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "asym-lock-pack"); iErr != nil {
		t.Fatalf("import asym pack failed: %v", iErr)
	}

	mvImg := filepath.Join(base, "mv.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 35, G: 38, B: 42, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false
	skuID, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-ASYM-CREW-01",
		SkuName: "官方纯黑圆领套头卫衣男款",
		CatL1:   "运动户外",
		CatL2:   "运动服饰",
		CatL3:   "卫衣/套头衫",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "男款纯黑圆领套头卫衣，无拉链无风帽",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	if sErr != nil {
		t.Fatalf("save sku failed: %v", sErr)
	}
	it, _ := st.GetJdSkuPoolItem(skuID)

	resSingle := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *it, *it.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "single", "multi_angle", false, true,
	)
	releaseSkuRecipeSlot(it.ID, 1)
	if resSingle.Skipped || len(resSingle.ShotsPlan) != 4 {
		t.Fatalf("single orchestrate failed: skipped=%v reason=%q shots=%d", resSingle.Skipped, resSingle.SkipReason, len(resSingle.ShotsPlan))
	}

	// 验证第 1 镜重排线稿（idx=0）保持偏右落位与向右伸臂非对称特征，未被强行搬移到 0.36W 或镜像翻转
	rePose1 := strings.TrimSpace(resSingle.ShotsPlan[0].RecomposedPosePath)
	if rePose1 == "" {
		t.Fatalf("expected recomposed_pose_path for shot 1")
	}
	poseBytes, rErr := os.ReadFile(rePose1)
	if rErr != nil {
		t.Fatalf("read recomposed pose failed: %v", rErr)
	}
	poseImg, _, dErr := image.Decode(bytes.NewReader(poseBytes))
	if dErr != nil {
		t.Fatalf("decode recomposed pose failed: %v", dErr)
	}
	pbnds := poseImg.Bounds()
	var sumX, cntDark int64
	minDarkX, maxDarkX := pbnds.Max.X, pbnds.Min.X
	for y := pbnds.Min.Y; y < pbnds.Max.Y; y++ {
		for x := pbnds.Min.X; x < pbnds.Max.X; x++ {
			r, g, b, _ := poseImg.At(x, y).RGBA()
			if (r>>8) < 200 && (g>>8) < 200 && (b>>8) < 200 {
				sumX += int64(x - pbnds.Min.X)
				cntDark++
				if x < minDarkX {
					minDarkX = x
				}
				if x > maxDarkX {
					maxDarkX = x
				}
			}
		}
	}
	if cntDark == 0 {
		t.Fatalf("recomposed pose image has no dark pixels")
	}
	meanXRatio := float64(sumX) / float64(cntDark) / float64(pbnds.Dx())
	if meanXRatio <= 0.54 {
		t.Fatalf("shot 1 pose was shifted left instead of preserving right-side placement: meanXRatio=%.3f", meanXRatio)
	}
	// 验证非对称向右伸臂未被镜像翻转：重心相对于包围盒中点偏左（因为主躯干在左侧，右臂向右延伸拉宽 maxDarkX）
	bboxMid := float64(minDarkX+maxDarkX) * 0.5
	meanXAbs := float64(sumX)/float64(cntDark) + float64(pbnds.Min.X)
	if meanXAbs >= bboxMid {
		t.Fatalf("asymmetric right-extending arm appears flipped: meanX=%.1f bboxMid=%.1f (min=%d max=%d)", meanXAbs, bboxMid, minDarkX, maxDarkX)
	}

	// 验证第 2 镜（no_zipper=True 且挂载半身线稿）忠实保留线稿动作“双手自然垂落微侧驻足”，不被“单手轻挽罗纹袖口”覆盖
	shot2 := resSingle.ShotsPlan[1]
	if !strings.Contains(shot2.ActionAndHands, "双手自然垂落微侧驻足") || strings.Contains(shot2.ActionAndHands, "单手轻挽罗纹袖口") {
		t.Fatalf("shot 2 action_and_hands overrode wireframe action: %q", shot2.ActionAndHands)
	}
	for label, ptxt := range map[string]string{
		"prompt":             shot2.Prompt,
		"live_origin_prompt": shot2.LiveOriginPrompt,
		"live_anchor_prompt": shot2.LiveAnchorPrompt,
	} {
		if !strings.Contains(ptxt, "双手自然垂落微侧驻足") {
			t.Fatalf("shot 2 %s lost wireframe action: %s", label, ptxt)
		}
		if strings.Contains(ptxt, "单手轻挽罗纹袖口") {
			t.Fatalf("shot 2 %s unexpectedly injected pullover sleeve override: %s", label, ptxt)
		}
		if !strings.Contains(ptxt, "禁镜像") && !strings.Contains(ptxt, "镜像翻转") {
			t.Fatalf("shot 2 %s missing anti-mirror direction lock: %s", label, ptxt)
		}
	}
	if !strings.Contains(shot2.Prompt, "无拉链") {
		t.Fatalf("shot 2 prompt lost no-zipper guard: %s", shot2.Prompt)
	}

	// 验证四宫格模式也带显式反镜像反改动作硬锁
	resGrid := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *it, *it.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "grid", "multi_angle", false, true,
	)
	releaseSkuRecipeSlot(it.ID, 1)
	if resGrid.Skipped || !strings.Contains(resGrid.Input.Prompt, "严禁水平镜像翻转") {
		t.Fatalf("grid prompt missing strict anti-mirror direction lock: %s", resGrid.Input.Prompt)
	}

	// 验证 skipStage2WhenMultiviewReady=false 走 runDeterministicReorchestrate（cached-stage2-facts）时严格继承 Stage-1 全部 EnvUID 与 PoseUID，且不丢反镜像硬锁
	for vi := 1; vi <= 4; vi++ {
		if _, fErr := st.SaveJdVisualEnvStage2Facts(fmt.Sprintf("env:asym-g1-%02d", vi), "城市灰墙与石板路面，光线均匀。", false); fErr != nil {
			t.Fatalf("SaveJdVisualEnvStage2Facts failed: %v", fErr)
		}
	}
	resReorch := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *it, *it.Multiview, mvRaw, "data:image/png;base64,MV",
		3, true, 0, "single", "multi_angle", false, false,
	)
	releaseSkuRecipeSlot(it.ID, 3)
	if resReorch.Skipped || len(resReorch.ShotsPlan) != 4 {
		t.Fatalf("deterministic reorchestrate failed: skipped=%v reason=%q shots=%d", resReorch.Skipped, resReorch.SkipReason, len(resReorch.ShotsPlan))
	}
	if resReorch.PromptGenModel != "cached-stage2-facts" {
		t.Fatalf("expected runDeterministicReorchestrate to hit cached-stage2-facts, got %q", resReorch.PromptGenModel)
	}
	for i := 0; i < 4; i++ {
		if strings.TrimSpace(resReorch.ShotsPlan[i].EnvUID) == "" || strings.TrimSpace(resReorch.ShotsPlan[i].PoseUID) == "" {
			t.Fatalf("reorchestrated shot %d missing env_uid/pose_uid: %+v", i+1, resReorch.ShotsPlan[i])
		}
		if !strings.Contains(resReorch.ShotsPlan[i].Prompt, "镜像翻转") && !strings.Contains(resReorch.ShotsPlan[i].Prompt, "禁镜像") {
			t.Fatalf("reorchestrated shot %d missing anti-mirror lock: %s", i+1, resReorch.ShotsPlan[i].Prompt)
		}
	}

	// 验证同时传 override_env_uid 与自定义顺序 locked_env_uids 时，locked_env_uids 与 locked_pose_uids 严格按 1:1 顺序生效不被 override_env_uid 屏蔽
	wantLockedEnvs := []string{"env:asym-g1-04", "env:asym-g1-02", "env:asym-g1-03", "env:asym-g1-01"}
	wantLockedPoses := []string{"pose:asym-full-01", "pose:asym-half-02", "pose:asym-tq-03", "pose:asym-macro-04"}
	pyReq := map[string]any{
		"sku_id":               it.SkuID,
		"sku_name":             it.SkuName,
		"cat_l3":               it.CatL3,
		"assets_index_path":    st.JdVisualAssetsSnapshotPath(),
		"multiview_summary":    it.Multiview.Summary,
		"product_visual_facts": it.Multiview.Summary,
		"env_visual_facts":     "城市灰墙与石板路面，光线均匀。",
		"mode":                 "single",
		"env_mode":             "multi_angle",
		"use_visual_assets":    true,
		"override_env_uid":     "env:asym-g1-01",
		"locked_env_uids":      wantLockedEnvs,
		"locked_pose_uids":     wantLockedPoses,
	}
	pyReqBytes, mErr := json.Marshal(pyReq)
	if mErr != nil {
		t.Fatalf("marshal pyReq failed: %v", mErr)
	}
	cmd := exec.Command("python3", filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"), "orchestrate", "--json-stdin")
	cmd.Stdin = bytes.NewReader(pyReqBytes)
	pyOut, pyErr := cmd.CombinedOutput()
	if pyErr != nil {
		t.Fatalf("direct orchestrate with locked_env_uids failed: %v output=%s", pyErr, string(pyOut))
	}
	var pyRes struct {
		Status    string `json:"status"`
		Skipped   bool   `json:"skipped"`
		ShotsPlan []struct {
			EnvUID  string `json:"env_uid"`
			PoseUID string `json:"pose_uid"`
		} `json:"shots_plan"`
	}
	if uErr := json.Unmarshal(pyOut, &pyRes); uErr != nil || pyRes.Status != "OK" || pyRes.Skipped || len(pyRes.ShotsPlan) != 4 {
		t.Fatalf("parse direct orchestrate output failed: err=%v status=%q skipped=%v shots=%d out=%s", uErr, pyRes.Status, pyRes.Skipped, len(pyRes.ShotsPlan), string(pyOut))
	}
	for i := 0; i < 4; i++ {
		if pyRes.ShotsPlan[i].EnvUID != wantLockedEnvs[i] {
			t.Fatalf("shot %d locked_env_uids overridden! want=%q got=%q", i+1, wantLockedEnvs[i], pyRes.ShotsPlan[i].EnvUID)
		}
		if pyRes.ShotsPlan[i].PoseUID != wantLockedPoses[i] {
			t.Fatalf("shot %d locked_pose_uids drifted! want=%q got=%q", i+1, wantLockedPoses[i], pyRes.ShotsPlan[i].PoseUID)
		}
	}
}

func TestJdSceneSemanticAdmissionBeforeRoundRobinAndIndoorMatch(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-scene-adm", "")
	srv.EnsureBuiltinCenterSkills()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")

	envList := []map[string]any{
		{
			"asset_uid":           "env:aw-1-01",
			"title":               "秋冬季山野碎石步道",
			"scene_group_id":      "ENV-AW-1",
			"view_index":          1,
			"lighting_tag":        "overcast_soft",
			"env_variant":         "multi_angle",
			"space_type":          "outdoor_nature",
			"space_env":           "outdoor",
			"season_tag":          "autumn_winter",
			"green_foliage_ratio": 0.05,
			"suitable_categories": []string{"运动羽绒服"},
			"product_mode":        "wearable",
			"file_path":           "env_sheets/aw1.png",
			"env_prompt_cn":       "秋冬林间碎石步道",
			"env_visual_facts":    "秋冬落叶山径碎石地面，光线柔和。",
		},
		{
			"asset_uid":           "env:aw-2-01",
			"title":               "秋冬季城市灰墙街景",
			"scene_group_id":      "ENV-AW-2",
			"view_index":          1,
			"lighting_tag":        "overcast_soft",
			"env_variant":         "multi_angle",
			"space_type":          "outdoor_street",
			"space_env":           "outdoor",
			"season_tag":          "autumn_winter",
			"green_foliage_ratio": 0.04,
			"suitable_categories": []string{"运动羽绒服"},
			"product_mode":        "wearable",
			"file_path":           "env_sheets/aw2.png",
			"env_prompt_cn":       "秋冬城市灰墙人行道",
			"env_visual_facts":    "秋冬城市水泥石砖地面，光线自然。",
		},
		{
			"asset_uid":           "env:summer-bad-01",
			"title":               "盛夏浓绿森林草坪",
			"scene_group_id":      "ENV-SUM-BAD",
			"view_index":          1,
			"lighting_tag":        "sunny_side",
			"env_variant":         "multi_angle",
			"space_type":          "outdoor_nature",
			"space_env":           "outdoor",
			"season_tag":          "spring_summer",
			"green_foliage_ratio": 0.65,
			"has_green_foliage_stat": true,
			"product_mode":        "wearable",
			"file_path":           "env_sheets/sumbad.png",
			"env_prompt_cn":       "盛夏浓绿森林",
			"env_visual_facts":    "盛夏浓密翠绿树冠草坪。",
		},
		{
			"asset_uid":           "env:indoor-home-01",
			"title":               "室内温馨原木窗边起居室",
			"scene_group_id":      "ENV-INDOOR-HOME",
			"view_index":          1,
			"lighting_tag":        "indoor_window",
			"env_variant":         "multi_angle",
			"space_type":          "indoor_window",
			"space_env":           "indoor",
			"is_indoor":           true,
			"season_tag":          "all_season",
			"product_mode":        "wearable",
			"file_path":           "env_sheets/indoor1.png",
			"env_prompt_cn":       "室内阳光窗边木地板房间",
			"env_visual_facts":    "室内柔和窗光木地板卧室空间。",
		},
	}
	for _, e := range envList {
		col := color.RGBA{R: 130, G: 135, B: 140, A: 255}
		if e["scene_group_id"] == "ENV-SUM-BAD" {
			col = color.RGBA{R: 40, G: 165, B: 50, A: 255}
		}
		createTestPNGFile(t, filepath.Join(packDir, e["file_path"].(string)), 400, 500, col)
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	poseList := make([]map[string]any, 0, 4)
	for i := 1; i <= 4; i++ {
		fn := fmt.Sprintf("pose_adm_%02d.png", i)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fn), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		sc := "FULL_BODY"
		if i == 2 {
			sc = "CHEST_HALF"
		} else if i == 4 {
			sc = "MACRO_DETAIL"
		}
		poseList = append(poseList, map[string]any{
			"asset_uid":        fmt.Sprintf("pose:adm-%02d", i),
			"title":            fmt.Sprintf("通用动作%02d", i),
			"slot":             "FULL_BODY",
			"shot_scale":       sc,
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      []string{"stand_casual", "walk_stride", "pocket_casual", "touch_garment"}[i-1],
			"action_prompt_cn": "自然日常穿搭动作",
			"file_path":        "pose_singles/" + fn,
		})
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "scene-adm-pack"); iErr != nil {
		t.Fatalf("import scene adm pack failed: %v", iErr)
	}

	// 预先将全部 3 个合格场景组（2 个秋冬户外 + 1 个室内居家）标记为已使用 1 次，错配的盛夏高绿植组使用次数为 0
	if err := st.RecordJdVisualAssetUsageForContent(501, 1, "PRE-1", 1, "ENV-AW-1", []string{"env:aw-1-01"}, []string{"pose:adm-01"}, 1700000001); err != nil {
		t.Fatalf("seed usage 1 failed: %v", err)
	}
	if err := st.RecordJdVisualAssetUsageForContent(502, 2, "PRE-2", 1, "ENV-AW-2", []string{"env:aw-2-01"}, []string{"pose:adm-02"}, 1700000002); err != nil {
		t.Fatalf("seed usage 2 failed: %v", err)
	}
	if err := st.RecordJdVisualAssetUsageForContent(503, 3, "PRE-3", 1, "ENV-INDOOR-HOME", []string{"env:indoor-home-01"}, []string{"pose:adm-03"}, 1700000003); err != nil {
		t.Fatalf("seed usage 3 failed: %v", err)
	}

	mvImg := filepath.Join(base, "mv.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 50, G: 55, B: 60, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false

	downID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-WINTER-DOWN-01",
		SkuName: "加厚鹅绒防寒羽绒服女款冬季保暖",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "运动羽绒服",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "女款冬季加厚长袖羽绒服",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	downSKU, _ := st.GetJdSkuPoolItem(downID)
	resDown := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *downSKU, *downSKU.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "single", "multi_angle", false, true,
	)
	releaseSkuRecipeSlot(downSKU.ID, 1)
	if resDown.Skipped || len(resDown.ShotsPlan) != 4 {
		t.Fatalf("winter down jacket orchestrate failed: skipped=%v reason=%q", resDown.Skipped, resDown.SkipReason)
	}
	gotDownGroup := resDown.ShotsPlan[0].SceneGroupID
	if gotDownGroup != "ENV-AW-1" && gotDownGroup != "ENV-AW-2" {
		t.Fatalf("winter down jacket must pick qualified autumn/winter outdoor scene even with count=1, got %q", gotDownGroup)
	}

	// 纯室内家居睡衣 SKU 必须匹配室内居家场景（即使户外场景使用次数也可竞争）
	pajamaID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-INDOOR-PAJAMA-01",
		SkuName: "纯棉长袖家居服睡衣套装女",
		CatL1:   "内衣家居",
		CatL2:   "家居服",
		CatL3:   "睡衣",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "女款浅色纯棉长袖睡衣家居服套装",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	pajamaSKU, _ := st.GetJdSkuPoolItem(pajamaID)
	resPajama := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *pajamaSKU, *pajamaSKU.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "single", "multi_angle", false, true,
	)
	releaseSkuRecipeSlot(pajamaSKU.ID, 1)
	if resPajama.Skipped || len(resPajama.ShotsPlan) != 4 {
		t.Fatalf("indoor pajama orchestrate failed: skipped=%v reason=%q", resPajama.Skipped, resPajama.SkipReason)
	}
	if resPajama.ShotsPlan[0].SceneGroupID != "ENV-INDOOR-HOME" {
		t.Fatalf("indoor pajama must pick indoor scene ENV-INDOOR-HOME, got %q", resPajama.ShotsPlan[0].SceneGroupID)
	}

	// sanitizeStage2VlmSelectedEnv 在 object 模式下同样屏蔽 VLM 跨组改景
	vlmResp := &vlmOrchestrateReintegrationResp{Decision: "OK", SelectedEnvUID: "env:other-group"}
	sanitizeStage2VlmSelectedEnv(vlmResp, &rawPromptOrchestratorStdout{ProductMode: "object"}, []JdOrchestratorShotPlan{{EnvUID: "env:locked-obj-1"}})
	if vlmResp.SelectedEnvUID != "" {
		t.Fatalf("expected SelectedEnvUID cleared in object mode, got %q", vlmResp.SelectedEnvUID)
	}
}

func TestJdStrictExhaustiveNoRepeatWithUnevenPoseFamiliesAndRegenConcurrency(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-exhaustive", "")
	srv.EnsureBuiltinCenterSkills()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")

	// 5 个合格户外无座场景组（无座时第 3 镜退回 FULL_BODY，从而全部 12 镜都从同质兼容池全轮转抽取）
	envList := make([]map[string]any, 0, 20)
	groupIDs := []string{"ENV-EX-1", "ENV-EX-2", "ENV-EX-3", "ENV-EX-4", "ENV-EX-5"}
	for gi, gid := range groupIDs {
		for vi := 1; vi <= 4; vi++ {
			fn := fmt.Sprintf("%s_V%d.png", gid, vi)
			createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fn), 400, 500, color.RGBA{R: uint8(70 + gi*25 + vi*5), G: 115, B: 130, A: 255})
			envList = append(envList, map[string]any{
				"asset_uid":           fmt.Sprintf("env:%s_V%d", gid, vi),
				"title":               fmt.Sprintf("全池轮询场景%d", gi+1),
				"scene_group_id":      gid,
				"view_index":          vi,
				"lighting_tag":        "overcast_soft",
				"env_variant":         "multi_angle",
				"space_type":          "outdoor_nature",
				"has_seating":         false,
				"suitable_categories": []string{"冲锋衣裤"},
				"product_mode":        "wearable",
				"file_path":           "env_sheets/" + fn,
				"env_prompt_cn":       "户外石板步道",
				"env_visual_facts":    "户外开阔石板步道，光线均匀。",
			})
		}
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	// 12 个家族分布严重不均的动作线稿（stand_casual=7, walk_stride=3, pocket_casual=1, touch_garment=1）
	poseSpec := []struct {
		uid    string
		scale  string
		family string
	}{
		{"pose:ex-01", "FULL_BODY", "stand_casual"},
		{"pose:ex-02", "FULL_BODY", "stand_casual"},
		{"pose:ex-03", "FULL_BODY", "stand_casual"},
		{"pose:ex-04", "THREE_QUARTER", "stand_casual"},
		{"pose:ex-05", "THREE_QUARTER", "stand_casual"},
		{"pose:ex-06", "CHEST_HALF", "stand_casual"},
		{"pose:ex-07", "CHEST_HALF", "stand_casual"},
		{"pose:ex-08", "FULL_BODY", "walk_stride"},
		{"pose:ex-09", "THREE_QUARTER", "walk_stride"},
		{"pose:ex-10", "CHEST_HALF", "walk_stride"},
		{"pose:ex-11", "FULL_BODY", "pocket_casual"},
		{"pose:ex-12", "MACRO_DETAIL", "touch_garment"},
	}
	poseList := make([]map[string]any, 0, len(poseSpec))
	for i, ps := range poseSpec {
		fn := fmt.Sprintf("pose_ex_%02d.png", i+1)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fn), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		poseList = append(poseList, map[string]any{
			"asset_uid":        ps.uid,
			"title":            fmt.Sprintf("不均家族动作%02d", i+1),
			"slot":             "FULL_BODY",
			"shot_scale":       ps.scale,
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      ps.family,
			"action_prompt_cn": "自然户外抓拍动作",
			"file_path":        "pose_singles/" + fn,
		})
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "exhaustive-pack"); iErr != nil {
		t.Fatalf("import exhaustive pack failed: %v", iErr)
	}

	mvImg := filepath.Join(base, "mv.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 45, G: 55, B: 65, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false

	seenGroups := map[string]int{}
	seenPosesFirst12 := map[string]int{}
	for idx := 0; idx < 5; idx++ {
		id, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:   fmt.Sprintf("SKU-EX-%02d", idx+1),
			SkuName: fmt.Sprintf("户外防风硬壳冲锋衣女款_%d", idx+1),
			CatL1:   "运动户外",
			CatL2:   "户外服饰",
			CatL3:   "冲锋衣裤",
			Multiview: &model.JdSkuMultiview{
				Status:         "ready",
				Summary:        "女款户外防风硬壳冲锋衣，纯素面连帽无背标",
				VerifiedViews:  []string{"FRONT", "SIDE45"},
				HasBack:        false,
				HasSide:        true,
				HasVisibleLogo: &hasLogo,
			},
		})
		if sErr != nil {
			t.Fatalf("save sku %d failed: %v", idx, sErr)
		}
		it, _ := st.GetJdSkuPoolItem(id)
		res := srv.orchestrateJdPostWithSkillOpts(
			context.Background(), *it, *it.Multiview, mvRaw, "data:image/png;base64,MV",
			1, true, 0, "single", "multi_angle", false, true,
		)
		releaseSkuRecipeSlot(it.ID, 1)
		if res.Skipped || len(res.ShotsPlan) != 4 {
			t.Fatalf("round %d failed: skipped=%v reason=%q", idx+1, res.Skipped, res.SkipReason)
		}
		gid := res.ShotsPlan[0].SceneGroupID
		seenGroups[gid]++
		var envUIDs, poseUIDs []string
		for _, sp := range res.ShotsPlan {
			if sp.EnvUID != "" {
				envUIDs = append(envUIDs, sp.EnvUID)
			}
			if sp.PoseUID != "" {
				poseUIDs = append(poseUIDs, sp.PoseUID)
				if idx < 3 {
					seenPosesFirst12[sp.PoseUID]++
				}
			}
		}
		if err := st.RecordJdVisualAssetUsageForContent(int64(700+idx), it.ID, it.SkuID, 1, gid, envUIDs, poseUIDs, int64(1700001000+idx)); err != nil {
			t.Fatalf("record usage %d failed: %v", idx, err)
		}
	}

	if len(seenGroups) != 5 {
		t.Fatalf("前 5 篇应 100%% 不重复覆盖全部 5 个场景组，实际=%v", seenGroups)
	}
	if len(seenPosesFirst12) != 12 {
		t.Fatalf("前 3 篇（12 镜）在动作家族严重不均下仍应先用完全部 12 个动作再重复，实际仅命中 %d 个: %v", len(seenPosesFirst12), seenPosesFirst12)
	}

	// 验证已有旧稿/驳回稿（jd_contents 已存在 SKU-A:1）在原地重生成内存预约期间，并发 SKU-B:1 不会撞景撞动作
	skuAID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-REGEN-A",
		SkuName: "户外防风冲锋衣女款A",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "女款户外防风冲锋衣A",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	skuBID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-REGEN-B",
		SkuName: "户外防风冲锋衣女款B",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "女款户外防风冲锋衣B",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	skuA, _ := st.GetJdSkuPoolItem(skuAID)
	skuB, _ := st.GetJdSkuPoolItem(skuBID)

	// 先在 jd_contents 中落库一篇 SKU-A 槽位 1 的历史驳回稿
	if _, cErr := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuPoolID:   skuA.ID,
		SkuID:       skuA.SkuID,
		SlotIndex:   1,
		Title:       "旧驳回稿",
		AuditStatus: "rejected",
	}); cErr != nil {
		t.Fatalf("seed rejected jd_content failed: %v", cErr)
	}
	// 等待 5ms 确保内存新预约时间戳晚于旧稿毫秒时间
	time.Sleep(5 * time.Millisecond)

	resRegenA := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *skuA, *skuA.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "single", "multi_angle", false, true,
	)
	defer releaseSkuRecipeSlot(skuA.ID, 1)
	resConcurrentB := srv.orchestrateJdPostWithSkillOpts(
		context.Background(), *skuB, *skuB.Multiview, mvRaw, "data:image/png;base64,MV",
		1, true, 0, "single", "multi_angle", false, true,
	)
	defer releaseSkuRecipeSlot(skuB.ID, 1)

	if resRegenA.Skipped || resConcurrentB.Skipped {
		t.Fatalf("regen/concurrent orchestrate skipped: A=%q B=%q", resRegenA.SkipReason, resConcurrentB.SkipReason)
	}
	if resRegenA.ShotsPlan[0].SceneGroupID == resConcurrentB.ShotsPlan[0].SceneGroupID {
		t.Fatalf("concurrent SKU-B collided with regenerating SKU-A on scene_group_id=%q", resRegenA.ShotsPlan[0].SceneGroupID)
	}
	posesA := make(map[string]bool, 4)
	for _, sp := range resRegenA.ShotsPlan {
		posesA[sp.PoseUID] = true
	}
	for _, sp := range resConcurrentB.ShotsPlan {
		if posesA[sp.PoseUID] {
			t.Fatalf("concurrent SKU-B collided with regenerating SKU-A on pose_uid=%q", sp.PoseUID)
		}
	}
}

func TestRecomposedPosePreservesJointGapAndAntiAliasing(t *testing.T) {
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	probe := exec.Command(pyBin, "-c", "import PIL, numpy")
	if pErr := probe.Run(); pErr != nil {
		t.Skipf("PIL/numpy unavailable in python3 environment: %v", pErr)
	}

	tmpDir := t.TempDir()
	posePath := filepath.Join(tmpDir, "pose_joint_aa.png")
	envPath := filepath.Join(tmpDir, "env_solid.png")
	outDir := filepath.Join(tmpDir, "composed")

	// 构造 1024x1366 线稿（触发 CHEST_HALF 下采样），包含：
	// 1) 主骨架线（中心灰度 20 + 两侧 1px 抗锯齿灰阶 155）
	// 2) 空心手腕关节方环（9x9 外框 2px 灰度 25，中心 5x5 纯白 255）
	// 3) 模拟素体水彩浅灰阴影/JPEG 振铃噪点色块（灰度 220，必须被净底为纯白）
	const srcW, srcH = 1024, 1366
	pImg := image.NewRGBA(image.Rect(0, 0, srcW, srcH))
	for y := 0; y < srcH; y++ {
		for x := 0; x < srcW; x++ {
			pImg.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	// 主躯干竖线 x∈[498,502], y∈[120,900]
	for y := 120; y <= 900; y++ {
		pImg.SetRGBA(498, y, color.RGBA{R: 155, G: 155, B: 155, A: 255})
		for x := 499; x <= 501; x++ {
			pImg.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
		pImg.SetRGBA(502, y, color.RGBA{R: 155, G: 155, B: 155, A: 255})
	}
	// 横向伸展双臂 x∈[200,900], y∈[340,344]
	for x := 200; x <= 900; x++ {
		pImg.SetRGBA(x, 340, color.RGBA{R: 155, G: 155, B: 155, A: 255})
		for y := 341; y <= 343; y++ {
			pImg.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
		pImg.SetRGBA(x, 344, color.RGBA{R: 155, G: 155, B: 155, A: 255})
	}
	// 空心手腕关节方环：外框 x∈[694,704], y∈[394,404] (2px 线宽)，内部中心 7x7 纯白 255
	for y := 394; y <= 404; y++ {
		for x := 694; x <= 704; x++ {
			isBorder := x <= 695 || x >= 703 || y <= 395 || y >= 403
			if isBorder {
				pImg.SetRGBA(x, y, color.RGBA{R: 25, G: 25, B: 25, A: 255})
			}
		}
	}
	// 浅灰水彩阴影块：x∈[300,360], y∈[460,520]，灰度 220
	for y := 460; y <= 520; y++ {
		for x := 300; x <= 360; x++ {
			pImg.SetRGBA(x, y, color.RGBA{R: 220, G: 220, B: 220, A: 255})
		}
	}

	var pBuf bytes.Buffer
	if err := png.Encode(&pBuf, pImg); err != nil {
		t.Fatalf("encode pose png failed: %v", err)
	}
	if err := os.WriteFile(posePath, pBuf.Bytes(), 0o644); err != nil {
		t.Fatalf("write pose png failed: %v", err)
	}
	createTestPNGFile(t, envPath, 768, 1024, color.RGBA{R: 140, G: 145, B: 150, A: 255})

	scriptPath := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"))
	payload := map[string]any{
		"compose_out_dir": outDir,
		"shots_plan": []map[string]any{
			{
				"shot_index": 1,
				"shot_scale": "CHEST_HALF",
				"pose_path":  posePath,
				"env_path":   envPath,
			},
		},
	}
	payloadBytes, _ := json.Marshal(payload)
	cmd := exec.Command(pyBin, scriptPath, "render-shots", "--json-stdin")
	cmd.Stdin = bytes.NewReader(payloadBytes)
	outBytes, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("render-shots failed: %v\noutput: %s", runErr, string(outBytes))
	}

	var resp struct {
		Status    string `json:"status"`
		ShotsPlan []struct {
			RecomposedPosePath string `json:"recomposed_pose_path"`
		} `json:"shots_plan"`
	}
	if err := json.Unmarshal(outBytes, &resp); err != nil {
		t.Fatalf("parse render-shots json failed: %v\nraw: %s", err, string(outBytes))
	}
	if resp.Status != "OK" || len(resp.ShotsPlan) != 1 || resp.ShotsPlan[0].RecomposedPosePath == "" {
		t.Fatalf("unexpected render-shots result: %+v", resp)
	}

	outPoseFile, oErr := os.Open(resp.ShotsPlan[0].RecomposedPosePath)
	if oErr != nil {
		t.Fatalf("open recomposed pose failed: %v", oErr)
	}
	defer outPoseFile.Close()
	outImg, _, dErr := image.Decode(outPoseFile)
	if dErr != nil {
		t.Fatalf("decode recomposed pose failed: %v", dErr)
	}

	ob := outImg.Bounds()
	var darkCoreCount, aaGrayCount int
	for y := ob.Min.Y; y < ob.Max.Y; y++ {
		for x := ob.Min.X; x < ob.Max.X; x++ {
			r, _, _, _ := outImg.At(x, y).RGBA()
			gray := int(r >> 8)
			if gray <= 24 {
				darkCoreCount++
			} else if gray >= 30 && gray <= 235 {
				aaGrayCount++
			}
		}
	}
	if darkCoreCount == 0 {
		t.Fatalf("expected #121212 dark core pixels (<=24) in recomposed pose")
	}
	if aaGrayCount == 0 {
		t.Fatalf("expected anti-aliased transition pixels (30..235) instead of hard binary output")
	}

	// 验证浅灰脏影区（原 [300..360, 460..520]）已被彻底净底为纯白（无 <245 脏黑斑）
	// 映射坐标约在 x∈[220,256], y∈[580,612]
	for y := 582; y <= 610; y++ {
		for x := 222; x <= 254; x++ {
			r, _, _, _ := outImg.At(x, y).RGBA()
			if int(r>>8) < 245 {
				t.Fatalf("expected light gray shadow to be purified to white at (%d,%d), got gray=%d", x, y, int(r>>8))
			}
		}
	}

	// 验证手腕空心环（原 [694..704, 394..404] -> 映射中心约 (530,528)）保留内部亮白空心，未被糊成实心黑团
	// 检查在 y∈[518,542] 某行上存在「黑框 -> 亮白芯(>=210) -> 黑框」的三段结构
	foundHollowCenter := false
	for y := 518; y <= 542 && !foundHollowCenter; y++ {
		leftDark := false
		whiteCore := false
		for x := 518; x <= 542; x++ {
			r, _, _, _ := outImg.At(x, y).RGBA()
			g := int(r >> 8)
			if !leftDark && g <= 60 {
				leftDark = true
			} else if leftDark && !whiteCore && g >= 210 {
				whiteCore = true
			} else if leftDark && whiteCore && g <= 60 {
				foundHollowCenter = true
				break
			}
		}
	}
	if !foundHollowCenter {
		t.Fatalf("expected hollow wrist joint ring to keep white core without morphological filling")
	}
}

func TestJdFiveSlotHeterogeneousStrategyMatrix(t *testing.T) {
	base := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(base, "app.db"), DataDir: base})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	realSkillRoot := filepath.Clean(filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator))
	testSkillRoot := filepath.Join(st.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
	copyFileForTest(t, filepath.Join(realSkillRoot, "scripts", "prompt_orchestrator.py"), filepath.Join(testSkillRoot, "scripts", "prompt_orchestrator.py"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "resources", "default_assets.json"), filepath.Join(testSkillRoot, "resources", "default_assets.json"))
	copyFileForTest(t, filepath.Join(realSkillRoot, "SKILL.md"), filepath.Join(testSkillRoot, "SKILL.md"))

	srv := New(st, "test-jwt-secret-5slot", "")
	srv.EnsureBuiltinCenterSkills()

	packRoot := buildTestVisualAssetsPackDir(t, true)
	packDir := filepath.Join(packRoot, "system_assets_pack")

	// 准备 3 组穿戴空镜（ENV-NAT-A 带同源动作、ENV-NAT-B / ENV-NAT-C 异源）+ 1 组静物桌面空镜（给 Slot 5 选用）
	envList := make([]map[string]any, 0, 16)
	wearGroups := []struct {
		gid   string
		space string
		title string
	}{
		{"ENV-NAT-A", "urban_street", "街角灰砖原帖场景A"},
		{"ENV-NAT-B", "park_trail", "公园步道异源场景B"},
		{"ENV-NAT-C", "waterfront", "水岸木栈道场景C"},
	}
	for gi, wg := range wearGroups {
		for vi := 1; vi <= 4; vi++ {
			fname := fmt.Sprintf("%s_V%d.png", wg.gid, vi)
			createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fname), 400, 500, color.RGBA{R: uint8(70 + gi*40 + vi*6), G: 115, B: 135, A: 255})
			envList = append(envList, map[string]any{
				"asset_uid":           fmt.Sprintf("env:%s_V%d", wg.gid, vi),
				"title":               wg.title,
				"scene_group_id":      wg.gid,
				"view_index":          vi,
				"lighting_tag":        "overcast_soft",
				"env_variant":         "multi_angle",
				"space_type":          wg.space,
				"scene_usage":         "human",
				"suitable_categories": []string{"冲锋衣裤"},
				"product_mode":        "wearable",
				"file_path":           "env_sheets/" + fname,
				"env_prompt_cn":       wg.title + "自然日常实景",
				"env_visual_facts":    wg.title + "，地面清晰平整，自然光线。",
			})
		}
	}
	for vi := 1; vi <= 4; vi++ {
		fname := fmt.Sprintf("ENV-STILL-TABLE_V%d.png", vi)
		createTestPNGFile(t, filepath.Join(packDir, "env_sheets", fname), 400, 500, color.RGBA{R: uint8(190 + vi*5), G: 175, B: 150, A: 255})
		envList = append(envList, map[string]any{
			"asset_uid":        fmt.Sprintf("env:ENV-STILL-TABLE_V%d", vi),
			"title":            "原木窗边开箱平铺桌面",
			"scene_group_id":   "ENV-STILL-TABLE",
			"view_index":       vi,
			"lighting_tag":     "indoor_window",
			"env_variant":      "multi_angle",
			"space_type":       "indoor_home",
			"scene_usage":      "still",
			"carrier_type":     "tabletop",
			"is_indoor":        true,
			"product_mode":     "object",
			"file_path":        "env_sheets/" + fname,
			"env_prompt_cn":    "窗边浅橡木实木桌面与米白亚麻布",
			"env_visual_facts": "室内自然窗光浅木桌面。",
		})
	}
	eb, _ := json.MarshalIndent(envList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "env_sheets", "env_index.json"), eb, 0o644)

	// 准备 4 个 ENV-NAT-A 同源动作 + 4 个跨帖动作（归属 ENV-NAT-B / 无同源键）
	poseList := make([]map[string]any, 0, 8)
	scales := []string{"FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"}
	slots := []string{"FULL_BODY", "FULL_BODY", "HALF_BODY", "DETAIL_POV"}
	families := []string{"stand_casual", "walk_stride", "pocket_casual", "touch_garment"}
	for pi := 0; pi < 4; pi++ {
		fname := fmt.Sprintf("pose_nat_a_%02d.png", pi+1)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fname), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		poseList = append(poseList, map[string]any{
			"asset_uid":        fmt.Sprintf("pose:nat-a-%02d", pi+1),
			"title":            fmt.Sprintf("同源动作A%02d", pi+1),
			"scene_group_id":   "ENV-NAT-A",
			"slot":             slots[pi],
			"shot_scale":       scales[pi],
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      families[pi],
			"action_prompt_cn": "同源街角松弛抓拍动作",
			"file_path":        "pose_singles/" + fname,
		})
	}
	for pi := 0; pi < 4; pi++ {
		fname := fmt.Sprintf("pose_cross_%02d.png", pi+1)
		createTestPNGFile(t, filepath.Join(packDir, "pose_singles", fname), 300, 400, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		poseList = append(poseList, map[string]any{
			"asset_uid":        fmt.Sprintf("pose:cross-%02d", pi+1),
			"title":            fmt.Sprintf("跨帖动作%02d", pi+1),
			"scene_group_id":   "ENV-OTHER-EXT",
			"slot":             slots[pi],
			"shot_scale":       scales[pi],
			"body_zone":        "upper_body",
			"product_mode":     "wearable",
			"gender":           "女",
			"age_group":        "young_adult",
			"pose_family":      families[(pi+1)%len(families)],
			"action_prompt_cn": "跨帖公园自然步态动作",
			"file_path":        "pose_singles/" + fname,
		})
	}
	pb, _ := json.MarshalIndent(poseList, "", "  ")
	_ = os.WriteFile(filepath.Join(packDir, "pose_singles", "pose_index.json"), pb, 0o644)

	if _, _, _, _, iErr := srv.ImportJdVisualAssetsFromLocalDir(packRoot, "five-slot-batch"); iErr != nil {
		t.Fatalf("import 5-slot pack failed: %v", iErr)
	}

	mvImg := filepath.Join(base, "mv_5slot.png")
	createTestPNGFile(t, mvImg, 640, 360, color.RGBA{R: 35, G: 48, B: 62, A: 255})
	mvRaw, _ := os.ReadFile(mvImg)
	hasLogo := false
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-5SLOT-01",
		SkuName: "户外防风硬壳冲锋衣女款五槽位测试",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Multiview: &model.JdSkuMultiview{
			Status:         "ready",
			Summary:        "女款户外防风硬壳冲锋衣，纯素面连帽无背标设计",
			VerifiedViews:  []string{"FRONT", "SIDE45"},
			HasBack:        false,
			HasSide:        true,
			HasVisibleLogo: &hasLogo,
		},
	})
	if err != nil {
		t.Fatalf("save 5-slot sku failed: %v", err)
	}
	skuItem, _ := st.GetJdSkuPoolItem(skuID)

	// Slot 1: native_paired（优先命中带同源动作的 ENV-NAT-A，并成对绑定 nat-a 动作）
	res1 := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 1, true, 0, "single", "multi_angle", true, true)
	if res1.Skipped || res1.SlotStrategy != "native_paired" || len(res1.ShotsPlan) != 4 {
		t.Fatalf("slot 1 unexpected result: skipped=%v strategy=%q shots=%d reason=%q", res1.Skipped, res1.SlotStrategy, len(res1.ShotsPlan), res1.SkipReason)
	}
	if res1.ShotsPlan[0].SceneGroupID != "ENV-NAT-A" {
		t.Fatalf("slot 1 native_paired expected paired scene_group_id=ENV-NAT-A, got %q", res1.ShotsPlan[0].SceneGroupID)
	}
	matchedNativePoses := 0
	for _, sp := range res1.ShotsPlan {
		if strings.HasPrefix(sp.PoseUID, "pose:nat-a-") {
			matchedNativePoses++
		}
	}
	if matchedNativePoses < 3 {
		t.Fatalf("slot 1 native_paired expected >=3 same-group poses from ENV-NAT-A, got %d (shots=%+v)", matchedNativePoses, res1.ShotsPlan)
	}

	// Slot 2: model_freeform（零空镜、零线稿，single 与 grid 均直出且保留人像锁脸）
	res2Single := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 2, true, 0, "single", "multi_angle", true, true)
	if res2Single.Skipped || res2Single.SlotStrategy != "model_freeform" || res2Single.PosePlanMode != "freeform_0ref" {
		t.Fatalf("slot 2 single unexpected: skipped=%v strategy=%q posePlan=%q", res2Single.Skipped, res2Single.SlotStrategy, res2Single.PosePlanMode)
	}
	for _, sp := range res2Single.ShotsPlan {
		if sp.UsePoseRef == nil || *sp.UsePoseRef || sp.PosePath != "" {
			t.Fatalf("slot 2 single must disable pose ref, got %+v", sp)
		}
		if sp.UseEnvRef == nil || *sp.UseEnvRef || sp.EnvPath != "" {
			t.Fatalf("slot 2 single must disable env ref, got %+v", sp)
		}
	}
	if electStageAAnchorShotIndex(res2Single.ShotsPlan) < 0 {
		t.Fatalf("slot 2 model_freeform should still elect a Stage-A anchor shot for face lock")
	}
	res2Grid := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 2, true, 0, "grid", "multi_angle", true, true)
	if res2Grid.Skipped || res2Grid.SlotStrategy != "model_freeform" || res2Grid.RefsCount != 1 || res2Grid.Input.RouteMode != "wearable-1ref" {
		t.Fatalf("slot 2 grid unexpected: skipped=%v strategy=%q refs=%d route=%q", res2Grid.Skipped, res2Grid.SlotStrategy, res2Grid.RefsCount, res2Grid.Input.RouteMode)
	}

	// Slot 3: cross_paired（若显式落库 Slot 1 的 ENV-NAT-A 历史，则切换异场景 + 跨帖动作）
	_ = st.RecordJdVisualAssetUsageForContent(9101, skuItem.ID, skuItem.SkuID, 1, "ENV-NAT-A", []string{"env:ENV-NAT-A_V1"}, []string{"pose:nat-a-01", "pose:nat-a-02", "pose:nat-a-03", "pose:nat-a-04"}, 1700009001)
	res3 := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 3, true, 0, "single", "multi_angle", true, true)
	if res3.Skipped || res3.SlotStrategy != "cross_paired" || res3.ShotsPlan[0].SceneGroupID == "ENV-NAT-A" {
		t.Fatalf("slot 3 cross_paired unexpected: skipped=%v strategy=%q gid=%q", res3.Skipped, res3.SlotStrategy, res3.ShotsPlan[0].SceneGroupID)
	}
	if res3.PoseCount == 0 {
		t.Fatalf("slot 3 cross_paired expected active cross-post poses, got 0")
	}

	// Slot 4: hybrid_env_free_pose（有实景空镜、零动作线稿）
	res4Grid := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 4, true, 0, "grid", "multi_angle", true, true)
	if res4Grid.Skipped || res4Grid.SlotStrategy != "hybrid_env_free_pose" || res4Grid.PosePlanMode != "hybrid_env_0pose" {
		t.Fatalf("slot 4 grid unexpected: skipped=%v strategy=%q posePlan=%q", res4Grid.Skipped, res4Grid.SlotStrategy, res4Grid.PosePlanMode)
	}
	if res4Grid.PoseCount != 0 || res4Grid.RefsCount != 5 || res4Grid.Input.RouteMode != "wearable-5ref" {
		t.Fatalf("slot 4 hybrid grid expected 0 poses + 4 env + 1 mv = 5ref (wearable-5ref), got poses=%d refs=%d route=%q", res4Grid.PoseCount, res4Grid.RefsCount, res4Grid.Input.RouteMode)
	}
	for _, sp := range res4Grid.ShotsPlan {
		if sp.UsePoseRef == nil || *sp.UsePoseRef || sp.PosePath != "" {
			t.Fatalf("slot 4 hybrid must disable pose ref, got %+v", sp)
		}
		if sp.UseEnvRef == nil || !*sp.UseEnvRef || sp.EnvPath == "" {
			t.Fatalf("slot 4 hybrid must keep env ref, got %+v", sp)
		}
	}

	// Slot 5: faceless_detail_showcase（方案 A：全 4 镜去脸实测/细节微距/平铺陈列/POV，跳过 Stage-A 锁脸直接并发）
	res5Single := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 5, true, 0, "single", "multi_angle", true, true)
	if res5Single.Skipped || res5Single.SlotStrategy != "faceless_detail_showcase" || res5Single.PosePlanMode != "faceless_detail_0pose" {
		t.Fatalf("slot 5 single unexpected: skipped=%v strategy=%q posePlan=%q", res5Single.Skipped, res5Single.SlotStrategy, res5Single.PosePlanMode)
	}
	if electStageAAnchorShotIndex(res5Single.ShotsPlan) != -1 {
		t.Fatalf("slot 5 faceless_detail_showcase must skip Stage-A anchor election (expected -1)")
	}
	wantScales := map[string]bool{"HEADLESS_FIT": false, "MACRO_DETAIL": false, "FLATLAY_STILL": false, "HAND_DETAIL": false}
	for _, sp := range res5Single.ShotsPlan {
		if sp.IncludePersonaRef {
			t.Fatalf("slot 5 shot %d must have IncludePersonaRef=false, got true", sp.ShotIndex)
		}
		if sp.UsePoseRef == nil || *sp.UsePoseRef || sp.PosePath != "" {
			t.Fatalf("slot 5 shot %d must disable pose ref, got %+v", sp.ShotIndex, sp)
		}
		if _, ok := wantScales[sp.ShotScale]; ok {
			wantScales[sp.ShotScale] = true
		}
	}
	for sc, hit := range wantScales {
		if !hit {
			t.Fatalf("slot 5 missing expected faceless detail scale %q in shots=%+v", sc, res5Single.ShotsPlan)
		}
	}
	res5Grid := srv.orchestrateJdPostWithSkillOpts(context.Background(), *skuItem, *skuItem.Multiview, mvRaw, "data:image/png;base64,MV", 5, true, 0, "grid", "multi_angle", true, true)
	if res5Grid.Skipped || res5Grid.SlotStrategy != "faceless_detail_showcase" || !strings.Contains(res5Grid.Input.Prompt, "去脸实测与细节陈列") {
		t.Fatalf("slot 5 grid expected faceless detail showcase prompt, got skipped=%v strategy=%q prompt=%q", res5Grid.Skipped, res5Grid.SlotStrategy, res5Grid.Input.Prompt)
	}
}
