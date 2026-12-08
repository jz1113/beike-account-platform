package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func doAuthedJSONReq(t *testing.T, handler http.Handler, token, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request failed: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestJdAuditFeedbackTagsAndAutoFuseLoop(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	lead, err := st.CreateUser(model.User{
		Username:        "audit_fb_lead",
		Nickname:        "图文主审",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	tok := mustSignToken(t, jwtSecret, lead)

	// 1. 写入测试动作线稿与实景空镜组
	posePath := filepath.Join(st.JdVisualAssetsDir(), "pose_single", "p_fb_1.jpg")
	envPath := filepath.Join(st.JdVisualAssetsDir(), "env_sheet", "env-fb-1", "v1.jpg")
	_ = os.MkdirAll(filepath.Dir(posePath), 0o755)
	_ = os.MkdirAll(filepath.Dir(envPath), 0o755)
	_ = os.WriteFile(posePath, []byte("POSE1"), 0o644)
	_ = os.WriteFile(envPath, []byte("ENV1"), 0o644)

	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "pose:pose-fb-1",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "男",
			MetaJSON:    `{"title":"待检验站姿","pose_pool":"WEAR_FULL","asset_status":"active"}`,
			FilePath:    posePath,
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/p_fb_1.jpg",
			Enabled:     true,
		},
		{
			AssetUID:    "pose:pose-fb-del",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "男",
			MetaJSON:    `{"title":"将被删除的怪姿势","pose_pool":"WEAR_FULL","asset_status":"active"}`,
			FilePath:    posePath,
			Enabled:     true,
		},
		{
			AssetUID:    "env:env-fb-1-01",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			MetaJSON:    `{"title":"户外石阶空镜","scene_group_id":"env-fb-1","view_index":1,"scene_usage":"human","space_env":"outdoor","season_tag":"all_season","asset_status":"active"}`,
			FilePath:    envPath,
			Enabled:     true,
		},
	}); err != nil {
		t.Fatalf("UpsertJdVisualAssetsBatch failed: %v", err)
	}

	// 2. 测试 PATCH /scene-groups/{groupId}/tags 秒改空镜 3 维标签
	code, resp := doAuthedJSONReq(t, handler, tok, http.MethodPatch, "/api/jd/graphic/visual-assets/scene-groups/env-fb-1/tags", map[string]any{
		"sceneUsage": "human",
		"spaceEnv":   "outdoor",
		"seasonTag":  "autumn_winter",
	})
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("PATCH scene-group tags failed: code=%d resp=%v", code, resp)
	}
	envAsset, _ := st.GetJdVisualAssetByUID("env:env-fb-1-01")
	if envAsset == nil || envAsset.SeasonTag != "autumn_winter" {
		t.Fatalf("expected env season_tag=autumn_winter, got %+v", envAsset)
	}

	// 3. 创建测试 SKU 与 2 篇成片（含 recipe_meta.json），分别测试单图删除联动动作处置与整组驳回 + 3次自动熔断
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "99887766",
		SkuName:       "测试秋冬冲锋衣",
		CatL3:         "冲锋衣裤",
		MaxCount:      3,
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
	})
	if err != nil {
		t.Fatalf("SaveJdSkuPoolItem failed: %v", err)
	}
	makePost := func(slot int, poseUID string) int64 {
		id, cErr := st.SaveJdContent(model.JdContentItem{
			BizType:     "graphic",
			SkuPoolID:   skuID,
			SkuID:       "99887766",
			SlotIndex:   slot,
			ProductName: "测试秋冬冲锋衣",
			Title:       "测试种草标题",
			BodyText:    "\u3000\u3000实穿感受不错。",
			CoverURL:    "/api/jd/files/1/01.jpg",
			MediaFiles: []model.JdMediaFile{
				{Name: "01.jpg", StoredName: "01.jpg", URL: "/api/jd/files/1/01.jpg", MimeType: "image/jpeg"},
				{Name: "02.jpg", StoredName: "02.jpg", URL: "/api/jd/files/1/02.jpg", MimeType: "image/jpeg"},
				{Name: "03.jpg", StoredName: "03.jpg", URL: "/api/jd/files/1/03.jpg", MimeType: "image/jpeg"},
				{Name: "04.jpg", StoredName: "04.jpg", URL: "/api/jd/files/1/04.jpg", MimeType: "image/jpeg"},
			},
			AuditStatus: "pending",
		})
		if cErr != nil {
			t.Fatalf("SaveJdContent failed: %v", cErr)
		}
		recipeDir := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(id, 10))
		_ = os.MkdirAll(recipeDir, 0o755)
		rm := map[string]any{
			"selected_assets": map[string]any{"scene_group_id": "env-fb-1"},
			"shots_plan": []map[string]any{
				{"shot_index": 1, "shot_label": "全身正面", "pose_uid": poseUID, "scene_group_id": "env-fb-1"},
				{"shot_index": 2, "shot_label": "侧面", "pose_uid": "pose:pose-fb-1", "scene_group_id": "env-fb-1"},
				{"shot_index": 3, "shot_label": "半身", "pose_uid": "pose:pose-fb-1", "scene_group_id": "env-fb-1"},
				{"shot_index": 4, "shot_label": "细节", "pose_uid": "pose:pose-fb-1", "scene_group_id": "env-fb-1"},
			},
		}
		b, _ := json.Marshal(rm)
		_ = os.WriteFile(filepath.Join(recipeDir, "recipe_meta.json"), b, 0o644)
		return id
	}

	cid1 := makePost(1, "pose:pose-fb-del")
	cid2 := makePost(2, "pose:pose-fb-1")

	// 4. GET /items/{id}/recipe-assets 应精准返回空镜与 P1..P4 动作资产
	code, rResp := doAuthedJSONReq(t, handler, tok, http.MethodGet, "/api/jd/graphic/items/"+strconv.FormatInt(cid1, 10)+"/recipe-assets", nil)
	if code != http.StatusOK {
		t.Fatalf("GET recipe-assets failed: code=%d resp=%v", code, rResp)
	}
	dataMap, _ := rResp["data"].(map[string]any)
	if dataMap["sceneGroupId"] != "env-fb-1" {
		t.Fatalf("unexpected sceneGroupId: %v", dataMap["sceneGroupId"])
	}

	// 5. 测试单图删除 + 永久删除该怪姿势 pose-fb-del
	code, mResp := doAuthedJSONReq(t, handler, tok, http.MethodPatch, "/api/jd/graphic/items/"+strconv.FormatInt(cid1, 10)+"/media", map[string]any{
		"mediaFiles": []map[string]any{
			{"name": "02.jpg", "storedName": "02.jpg", "url": "/api/jd/files/1/02.jpg", "mimeType": "image/jpeg"},
			{"name": "03.jpg", "storedName": "03.jpg", "url": "/api/jd/files/1/03.jpg", "mimeType": "image/jpeg"},
			{"name": "04.jpg", "storedName": "04.jpg", "url": "/api/jd/files/1/04.jpg", "mimeType": "image/jpeg"},
		},
		"deletedPanelIndex": 1,
		"poseUid":           "pose:pose-fb-del",
		"poseDisposition":   "delete_asset",
		"adjustNote":        "单腿悬浮",
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH media with delete_asset failed: code=%d resp=%v", code, mResp)
	}
	if gone, _ := st.GetJdVisualAssetByUID("pose:pose-fb-del"); gone != nil {
		t.Fatalf("expected pose-fb-del to be deleted, still exists: %+v", gone)
	}

	// 6. 对 cid2 连续记 3 次驳回（保留动作观察） -> 验证 pose:pose-fb-1 自动熔断进入 needs_adjust 且不再写入 snapshot
	for round := 0; round < 3; round++ {
		code, aResp := doAuthedJSONReq(t, handler, tok, http.MethodPatch, "/api/jd/graphic/items/"+strconv.FormatInt(cid2, 10)+"/audit", map[string]any{
			"status":     "rejected",
			"note":       "不要背景墙穿帮",
			"reasons":    []string{"画面模糊/偏色严重或场景穿帮失真"},
			"customNote": "不要背景墙穿帮",
		})
		if code != http.StatusOK {
			t.Fatalf("audit reject failed round=%d code=%d resp=%v", round, code, aResp)
		}
	}
	fused, _ := st.GetJdVisualAssetByUID("pose:pose-fb-1")
	if fused == nil || fused.AssetStatus != "needs_adjust" || fused.Enabled {
		t.Fatalf("expected pose:pose-fb-1 auto-fused to needs_adjust+disabled, got %+v", fused)
	}
	snapRaw, err := os.ReadFile(st.JdVisualAssetsSnapshotPath())
	if err != nil {
		t.Fatalf("read snapshot failed: %v", err)
	}
	var snap model.JdVisualAssetSnapshot
	if err := json.Unmarshal(snapRaw, &snap); err != nil {
		t.Fatalf("parse snapshot failed: %v", err)
	}
	for _, p := range snap.Poses {
		if p.AssetUID == "pose:pose-fb-1" {
			t.Fatalf("needs_adjust pose should be excluded from index_snapshot.json")
		}
	}

	// 7. 编排回传建构 buildSkuAuditFeedbackPayload 必须带回历史驳回场景与文字建议
	skuObj, _ := st.GetJdSkuPoolItem(skuID)
	fbPayload := srv.buildSkuAuditFeedbackPayload(*skuObj)
	if fbPayload == nil {
		t.Fatalf("expected non-nil audit_feedback payload for rejected sku")
	}

	// 8. 删除已驳回旧稿后，GET /audit-stats 仍需保留历史驳回计数以便计算真实通过率
	_ = st.DeleteJdContent(cid2, "graphic")
	code, stResp := doAuthedJSONReq(t, handler, tok, http.MethodGet, "/api/jd/graphic/audit-stats", nil)
	if code != http.StatusOK {
		t.Fatalf("GET audit-stats failed: code=%d resp=%v", code, stResp)
	}
	stData, _ := stResp["data"].(map[string]any)
	if int(stData["needsAdjustCount"].(float64)) < 1 {
		t.Fatalf("expected needsAdjustCount >= 1, got %v", stData)
	}
	if int(stData["rejectedCount"].(float64)) != 1 {
		t.Fatalf("expected deduplicated rejectedCount == 1 after 3 rejections of same content and deletion, got %v", stData)
	}
}

func TestImportVisualAssetsFromDirPreservesPoolsThreeDimsAndAuditState(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	packParent := t.TempDir()
	packRoot := filepath.Join(packParent, "03_system_assets_pack")
	poseDir := filepath.Join(packRoot, "pose_singles")
	envDir := filepath.Join(packRoot, "env_sheets", "env-pack-01")
	_ = os.MkdirAll(poseDir, 0o755)
	_ = os.MkdirAll(envDir, 0o755)

	// 写入最小合法 1x1 PNG 图片
	tinyPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xDE, 0x00, 0x00, 0x00, 0x0C, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xD7, 0x63, 0xF8, 0xCF, 0xC0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xDD, 0x8D,
		0xB0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E,
		0x44, 0xAE, 0x42, 0x60, 0x82,
	}
	poseImg := filepath.Join(poseDir, "pose-901.png")
	envImg := filepath.Join(envDir, "v1.png")
	_ = os.WriteFile(poseImg, tinyPNG, 0o644)
	_ = os.WriteFile(envImg, tinyPNG, 0o644)

	poseIdx, _ := json.Marshal([]map[string]any{
		{
			"id":               "pose-901",
			"title":            "山脊自然迈步",
			"slot":             "FULL_BODY",
			"shot_scale":       "FULL_BODY",
			"pose_pool":        "WEAR_FULL",
			"asset_status":     "active",
			"gender":           "男",
			"file_path":        "pose_singles/pose-901.png",
			"action_prompt_cn": "自然迈步",
		},
	})
	_ = os.WriteFile(filepath.Join(poseDir, "pose_index.json"), poseIdx, 0o644)

	envIdx, _ := json.Marshal([]map[string]any{
		{
			"id":             "env-pack-01-01",
			"group_id":       "env-pack-01",
			"scene_group_id": "env-pack-01",
			"title":          "枯叶林道实景",
			"view_index":     1,
			"scene_usage":    "human",
			"space_env":      "outdoor",
			"season_tag":     "autumn_winter",
			"asset_status":   "active",
			"file_path":      "env_sheets/env-pack-01/v1.png",
			"env_prompt_cn":  "秋冬林道",
		},
	})
	_ = os.WriteFile(filepath.Join(packRoot, "env_sheets", "env_index.json"), envIdx, 0o644)

	_, code, err := srv.ImportVisualAssetsFromDir(packParent, "test_sync", false)
	if err != nil || code != http.StatusOK {
		t.Fatalf("first ImportVisualAssetsFromDir failed: code=%d err=%v", code, err)
	}
	pItem, _ := st.GetJdVisualAssetByUID("pose:pose-901")
	if pItem == nil || pItem.PosePool != "WEAR_FULL" || !pItem.Enabled {
		t.Fatalf("expected pose_pool=WEAR_FULL and enabled=true, got %+v", pItem)
	}
	eItem, _ := st.GetJdVisualAssetByUID("env:env-pack-01-01")
	if eItem == nil || eItem.SceneUsage != "human" || eItem.SpaceEnv != "outdoor" || eItem.SeasonTag != "autumn_winter" {
		t.Fatalf("expected 3-dim env tags preserved, got %+v", eItem)
	}

	// 在库内将该动作标为 needs_adjust 并累计一次 pass_count，再重新从本地目录增量同步，应保留待调整隔离与统计
	_, _ = st.RecordJdVisualAssetAuditOutcome([]string{"pose:pose-901"}, "", "approved", "")
	_, _ = st.UpdateJdVisualAssetMetaTags(pItem.ID, store.JdVisualAssetTagPatch{
		AssetStatus: "needs_adjust",
		AdjustNote:  "手部比例偏大",
		HasNote:     true,
	})
	_, code2, err2 := srv.ImportVisualAssetsFromDir(packParent, "test_sync_2", false)
	if err2 != nil || code2 != http.StatusOK {
		t.Fatalf("second ImportVisualAssetsFromDir failed: code=%d err=%v", code2, err2)
	}
	pAfter, _ := st.GetJdVisualAssetByUID("pose:pose-901")
	if pAfter == nil || pAfter.AssetStatus != "needs_adjust" || pAfter.Enabled || pAfter.PassCount != 1 || pAfter.AdjustNote != "手部比例偏大" {
		t.Fatalf("expected second sync to preserve needs_adjust/disabled/pass_count/note, got %+v", pAfter)
	}
}

type memTestObjectStore struct {
	mu      sync.Mutex
	objects map[string]bool
	dels    []string
}

func (m *memTestObjectStore) Put(_ context.Context, _ yuntuembed.ObjectStorageConfig, key, _ string, _ []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objects == nil {
		m.objects = make(map[string]bool)
	}
	m.objects[strings.TrimPrefix(key, "/")] = true
	return nil
}

func (m *memTestObjectStore) Delete(_ context.Context, _ yuntuembed.ObjectStorageConfig, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := strings.TrimPrefix(key, "/")
	delete(m.objects, k)
	m.dels = append(m.dels, k)
	return nil
}

func (m *memTestObjectStore) Has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.objects[strings.TrimPrefix(key, "/")]
}

func TestAuditImageDeletionPurgesLocalAndCloudAndLogsFeedback(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	memStore := &memTestObjectStore{objects: make(map[string]bool)}
	t.Cleanup(yuntuembed.SwapObjectStoreForTest(memStore))

	// 配置平台对象存储（火山 TOS 模型）
	if err := st.SavePlatformStorageConfig(store.PlatformStorageConfig{
		Enabled:         true,
		PersistResults:  true,
		Provider:        "tos",
		Region:          "cn-beijing",
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		BucketName:      "test-jd-bucket",
		AccessKeyID:     "test-ak",
		SecretAccessKey: "test-sk",
		JdPrefix:        "产出图文内容/",
		JdAssetsPrefix:  "资产库/",
	}); err != nil {
		t.Fatalf("SavePlatformStorageConfig failed: %v", err)
	}

	adminUser, err := st.CreateUser(model.User{
		Username:        "audit_purge_admin",
		Nickname:        "审图管理员",
		Role:            "admin",
		BizLine:         "all",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	tok := mustSignToken(t, jwtSecret, adminUser)

	// 1. 写入仅含云端 FileURL（无 meta_json.object_key）且含本地文件的动作线稿
	poseLocalPath := filepath.Join(st.JdVisualAssetsDir(), "pose_single", "pose_del_99.png")
	_ = os.MkdirAll(filepath.Dir(poseLocalPath), 0o755)
	_ = os.WriteFile(poseLocalPath, []byte("POSE_DEL_99"), 0o644)
	poseKey := "资产库/动作线稿/pose_del_99.png"
	poseCloudURL := "https://test-jd-bucket.tos-cn-beijing.volces.com/" + poseKey
	memStore.objects[poseKey] = true

	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "pose:pose-del-99",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Title:       "测试永删怪姿势",
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "男",
			MetaJSON:    `{"title":"测试永删怪姿势","pose_pool":"WEAR_FULL","asset_status":"active"}`,
			FilePath:    poseLocalPath,
			FileURL:     poseCloudURL,
			Enabled:     true,
		},
	}); err != nil {
		t.Fatalf("UpsertJdVisualAssetsBatch failed: %v", err)
	}

	// 2. 创建 SKU 与包含 4 张云端图 + 本地文件 + 四宫格母版拼图的成片
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "100200300",
		SkuName:       "测试彻底删图冲锋衣",
		CatL3:         "冲锋衣裤",
		MaxCount:      3,
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
	})
	if err != nil {
		t.Fatalf("SaveJdSkuPoolItem failed: %v", err)
	}

	postObjPrefix := "产出图文内容/2026-12-05/测试彻底删图标题"
	panelURLs := make([]string, 4)
	mediaFiles := make([]model.JdMediaFile, 0, 4)
	for i := 0; i < 4; i++ {
		fname := strconv.Itoa(i+1) + ".jpg"
		k := postObjPrefix + "/" + fname
		memStore.objects[k] = true
		u := "https://test-jd-bucket.tos-cn-beijing.volces.com/" + k
		panelURLs[i] = u
		mediaFiles = append(mediaFiles, model.JdMediaFile{
			Name:       fname,
			StoredName: fname,
			URL:        u,
			MimeType:   "image/jpeg",
			Size:       1024,
		})
	}
	txtKey := "产出图文内容/2026-12-05/测试彻底删图标题/文案.txt"
	memStore.objects[txtKey] = true

	cid, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuPoolID:   skuID,
		SkuID:       "100200300",
		SlotIndex:   1,
		AssignDate:  "2026-12-05",
		ProductName: "测试彻底删图冲锋衣",
		Title:       "测试彻底删图标题",
		BodyText:    "\u3000\u3000实穿评测。",
		CoverURL:    panelURLs[0],
		MediaFiles:  mediaFiles,
		AuditStatus: "pending",
		CreatedAt:   1796457600000, // 2026-12-05
	})
	if err != nil {
		t.Fatalf("SaveJdContent failed: %v", err)
	}
	postDir := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(cid, 10))
	composedDir := filepath.Join(postDir, "composed")
	_ = os.MkdirAll(composedDir, 0o755)
	_ = os.WriteFile(filepath.Join(postDir, "1.jpg"), []byte("P1"), 0o644)
	_ = os.WriteFile(filepath.Join(composedDir, "grid_4k_master.jpg"), []byte("GRID"), 0o644)
	_ = os.WriteFile(filepath.Join(composedDir, "shot1_viewfinder.jpg"), []byte("VF1"), 0o644)
	recipeBytes, _ := json.Marshal(map[string]any{
		"grid_master_url": "/api/jd/files/" + strconv.FormatInt(cid, 10) + "/composed/grid_4k_master.jpg",
		"shots_plan": []map[string]any{
			{
				"shot_index":     1,
				"shot_label":     "全身正面",
				"pose_uid":       "pose:pose-del-99",
				"viewfinder_url": "/api/jd/files/" + strconv.FormatInt(cid, 10) + "/composed/shot1_viewfinder.jpg",
			},
			{"shot_index": 2, "shot_label": "侧面"},
			{"shot_index": 3, "shot_label": "半身"},
			{"shot_index": 4, "shot_label": "细节"},
		},
	})
	_ = os.WriteFile(filepath.Join(postDir, "recipe_meta.json"), recipeBytes, 0o644)

	// 3. 审核单图删除第 1 张成图，并选择永删绑定动作线稿
	code, mResp := doAuthedJSONReq(t, handler, tok, http.MethodPatch, "/api/jd/graphic/items/"+strconv.FormatInt(cid, 10)+"/media", map[string]any{
		"mediaFiles": []map[string]any{
			{"name": "2.jpg", "storedName": "2.jpg", "url": panelURLs[1], "mimeType": "image/jpeg"},
			{"name": "3.jpg", "storedName": "3.jpg", "url": panelURLs[2], "mimeType": "image/jpeg"},
			{"name": "4.jpg", "storedName": "4.jpg", "url": panelURLs[3], "mimeType": "image/jpeg"},
		},
		"deletedPanelIndex": 1,
		"poseUid":           "pose:pose-del-99",
		"poseDisposition":   "delete_asset",
		"adjustNote":        "手部畸变且动作失真",
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH media failed: code=%d resp=%v", code, mResp)
	}

	// 断言：第 1 张图云端/本地均已彻底删除，四宫格母版拼图与 viewfinder 也已清除
	if memStore.Has(postObjPrefix + "/1.jpg") {
		t.Fatalf("expected panel 1.jpg deleted from cloud store")
	}
	if memStore.Has(poseKey) {
		t.Fatalf("expected pose asset %s deleted from cloud store via FileURL fallback", poseKey)
	}
	if !memStore.Has(postObjPrefix+"/2.jpg") || !memStore.Has(postObjPrefix+"/3.jpg") || !memStore.Has(postObjPrefix+"/4.jpg") {
		t.Fatalf("expected remaining panels 2..4 preserved in cloud store")
	}
	for _, shouldGone := range []string{
		filepath.Join(postDir, "1.jpg"),
		filepath.Join(composedDir, "grid_4k_master.jpg"),
		filepath.Join(composedDir, "shot1_viewfinder.jpg"),
		poseLocalPath,
	} {
		if _, statErr := os.Stat(shouldGone); !os.IsNotExist(statErr) {
			t.Fatalf("expected local file %s to be deleted", shouldGone)
		}
	}

	// 4. 查询审核删图回传日志，应包含详细删图与物理清除确认
	code, fbResp := doAuthedJSONReq(t, handler, tok, http.MethodGet, "/api/jd/graphic/audit-feedback?onlyDeleted=1", nil)
	if code != http.StatusOK {
		t.Fatalf("GET audit-feedback failed: code=%d resp=%v", code, fbResp)
	}
	fbData, _ := fbResp["data"].(map[string]any)
	fbItems, _ := fbData["items"].([]any)
	if len(fbItems) == 0 {
		t.Fatalf("expected audit-feedback deleted logs, got empty")
	}
	firstFB, _ := fbItems[0].(map[string]any)
	dmList, _ := firstFB["deletedMedia"].([]any)
	if len(dmList) < 2 {
		t.Fatalf("expected >= 2 deletedMedia entries (panel + visual_asset), got %v", dmList)
	}
	for _, rawDM := range dmList {
		dm, _ := rawDM.(map[string]any)
		if dm["purgeConfirmed"] != true {
			t.Fatalf("expected purgeConfirmed=true in feedback log, got %v", dm)
		}
	}

	// 5. 系统操作日志按 category=audit 应能检索到「审核删图」
	code, opResp := doAuthedJSONReq(t, handler, tok, http.MethodGet, "/api/admin/operation-logs?dept=jd&bizLine=jd_graphic&category=audit&keyword=100200300", nil)
	if code != http.StatusOK {
		t.Fatalf("GET operation-logs failed: code=%d resp=%v", code, opResp)
	}
	opData, _ := opResp["data"].(map[string]any)
	opItems, _ := opData["items"].([]any)
	if len(opItems) == 0 {
		t.Fatalf("expected operation-logs audit category to return 审核删图 record")
	}

	// 6. 增量从本机目录同步资产包，墓碑锁必须拦截已永删动作，绝不复活
	packParent := t.TempDir()
	packRoot := filepath.Join(packParent, "03_system_assets_pack")
	poseDir := filepath.Join(packRoot, "pose_singles")
	_ = os.MkdirAll(poseDir, 0o755)
	tinyPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xDE, 0x00, 0x00, 0x00, 0x0C, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xD7, 0x63, 0xF8, 0xCF, 0xC0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xDD, 0x8D,
		0xB0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E,
		0x44, 0xAE, 0x42, 0x60, 0x82,
	}
	_ = os.WriteFile(filepath.Join(poseDir, "pose-del-99.png"), tinyPNG, 0o644)
	poseIdxBytes, _ := json.Marshal([]map[string]any{
		{
			"id":           "pose-del-99",
			"title":        "测试永删怪姿势",
			"slot":         "FULL_BODY",
			"pose_pool":    "WEAR_FULL",
			"asset_status": "active",
			"file_path":    "pose_singles/pose-del-99.png",
		},
	})
	_ = os.WriteFile(filepath.Join(poseDir, "pose_index.json"), poseIdxBytes, 0o644)
	_, impCode, impErr := srv.ImportVisualAssetsFromDir(packParent, "tombstone_check", false)
	if impErr != nil || impCode != http.StatusOK {
		t.Fatalf("ImportVisualAssetsFromDir failed: code=%d err=%v", impCode, impErr)
	}
	if resurrected, _ := st.GetJdVisualAssetByUID("pose:pose-del-99"); resurrected != nil {
		t.Fatalf("tombstoned visual asset resurrected after incremental sync: %+v", resurrected)
	}

	// 7. 整篇删除废稿，应同步清除云端剩余 2..4.jpg 与 文案.txt，且不污染审核通过率分母
	code, delResp := doAuthedJSONReq(t, handler, tok, http.MethodDelete, "/api/jd/graphic/items/"+strconv.FormatInt(cid, 10), nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE content failed: code=%d resp=%v", code, delResp)
	}
	for _, k := range []string{
		postObjPrefix + "/2.jpg",
		postObjPrefix + "/3.jpg",
		postObjPrefix + "/4.jpg",
		txtKey,
	} {
		if memStore.Has(k) {
			t.Fatalf("expected cloud object %s deleted on content deletion", k)
		}
	}
	code, statsResp := doAuthedJSONReq(t, handler, tok, http.MethodGet, "/api/jd/graphic/audit-stats", nil)
	if code != http.StatusOK {
		t.Fatalf("GET audit-stats failed: code=%d resp=%v", code, statsResp)
	}
	statsData, _ := statsResp["data"].(map[string]any)
	if int(statsData["rejectedCount"].(float64)) != 0 {
		t.Fatalf("content_delete/single_delete must not pollute rejectedCount, got %v", statsData["rejectedCount"])
	}
	if int(statsData["deletedEventCount"].(float64)) < 2 {
		t.Fatalf("expected deletedEventCount >= 2, got %v", statsData["deletedEventCount"])
	}
}

func TestJdCoreAuditIsolationAndLifecycleFixes(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	// 创建两个供应商机构与一个内部运营账号
	orgA, err := st.SaveBizSupplier(model.QuarkOrg{Name: "供应商A", BizLine: "jd_graphic"})
	if err != nil {
		t.Fatalf("SaveBizSupplier A failed: %v", err)
	}
	orgB, err := st.SaveBizSupplier(model.QuarkOrg{Name: "供应商B", BizLine: "jd_graphic"})
	if err != nil {
		t.Fatalf("SaveBizSupplier B failed: %v", err)
	}

	supA, err := st.CreateUser(model.User{
		Username:        "sup_a_up",
		Nickname:        "供应商A运营",
		Role:            "biz_uploader",
		DeptCode:        "supplier",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           orgA,
		OrgName:         "供应商A",
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser supA failed: %v", err)
	}
	supB, err := st.CreateUser(model.User{
		Username:        "sup_b_up",
		Nickname:        "供应商B运营",
		Role:            "biz_uploader",
		DeptCode:        "supplier",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           orgB,
		OrgName:         "供应商B",
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser supB failed: %v", err)
	}
	internalAud, err := st.CreateUser(model.User{
		Username:        "internal_aud",
		Nickname:        "内部审图",
		Role:            "biz_auditor",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		OrgID:           1,
		OrgName:         "内部质检中心",
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser internalAud failed: %v", err)
	}
	tokSupA := mustSignToken(t, jwtSecret, supA)
	tokSupB := mustSignToken(t, jwtSecret, supB)
	tokInternal := mustSignToken(t, jwtSecret, internalAud)
	videoAud, err := st.CreateUser(model.User{
		Username:        "video_aud",
		Nickname:        "视频审图",
		Role:            "biz_auditor",
		DeptCode:        "jd",
		BizLine:         "jd_video",
		AllowedProjects: []string{"jd_video"},
		OrgID:           1,
		OrgName:         "内部质检中心",
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("CreateUser videoAud failed: %v", err)
	}
	tokVideoAud := mustSignToken(t, jwtSecret, videoAud)

	// 关闭内容长度/查重严格校验以便聚焦状态机与权限测试
	_ = st.SaveBizRuleConfig(model.BizRuleConfig{
		BizLine:       "jd_graphic",
		MinImageCount: 3,
		MaxImageCount: 9,
	})

	skuA, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "55500011",
		SkuName:       "测试隔离冲锋衣A",
		OrgID:         orgA,
		OrgName:       "供应商A",
		MaxCount:      5,
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
	})
	if err != nil {
		t.Fatalf("SaveJdSkuPoolItem A failed: %v", err)
	}

	cidA, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuPoolID:   skuA,
		SkuID:       "55500011",
		SlotIndex:   1,
		AssignDate:  "2026-12-05",
		ProductName: "测试隔离冲锋衣A",
		Title:       "测试供应商A稿件",
		BodyText:    "\u3000\u3000实穿评测很好。",
		OrgID:       orgA,
		OrgName:     "供应商A",
		CoverURL:    "/api/jd/files/1/a1.jpg",
		MediaFiles: []model.JdMediaFile{
			{Name: "a1.jpg", StoredName: "a1.jpg", URL: "/api/jd/files/1/a1.jpg", MimeType: "image/jpeg"},
			{Name: "a2.jpg", StoredName: "a2.jpg", URL: "/api/jd/files/1/a2.jpg", MimeType: "image/jpeg"},
			{Name: "a3.jpg", StoredName: "a3.jpg", URL: "/api/jd/files/1/a3.jpg", MimeType: "image/jpeg"},
			{Name: "a4.jpg", StoredName: "a4.jpg", URL: "/api/jd/files/1/a4.jpg", MimeType: "image/jpeg"},
		},
		AuditStatus:     "approved",
		PublishedOnline: true,
		AuditNote:       "初审备注保留",
	})
	if err != nil {
		t.Fatalf("SaveJdContent A failed: %v", err)
	}
	// 验证 insertJdContent 保留 AuditNote
	gotA, _ := st.GetJdContent(cidA)
	if gotA == nil || gotA.AuditNote != "初审备注保留" {
		t.Fatalf("expected AuditNote preserved on insert, got %+v", gotA)
	}

	// 1. handleServeJdMediaFile：内部人员（orgID > 1 且 !isSupplier）可跨机构访问；外部供应商 B 被 403 拦截
	postADir := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(cidA, 10))
	_ = os.MkdirAll(postADir, 0o755)
	_ = os.WriteFile(filepath.Join(postADir, "a1.jpg"), []byte("JPG_A1"), 0o644)

	reqInt := httptest.NewRequest(http.MethodGet, "/api/jd/files/"+strconv.FormatInt(cidA, 10)+"/a1.jpg", nil)
	reqInt.Header.Set("Authorization", "Bearer "+tokInternal)
	recInt := httptest.NewRecorder()
	handler.ServeHTTP(recInt, reqInt)
	if recInt.Code != http.StatusOK {
		t.Fatalf("internal user with orgID>1 should access supplier media, got %d", recInt.Code)
	}

	reqSupB := httptest.NewRequest(http.MethodGet, "/api/jd/files/"+strconv.FormatInt(cidA, 10)+"/a1.jpg", nil)
	reqSupB.Header.Set("Authorization", "Bearer "+tokSupB)
	recSupB := httptest.NewRecorder()
	handler.ServeHTTP(recSupB, reqSupB)
	if recSupB.Code != http.StatusForbidden {
		t.Fatalf("supplier B should be forbidden from accessing supplier A media, got %d", recSupB.Code)
	}

	// 2. 内部人员编辑已过审稿件保留 approved + publishedOnline；供应商编辑已过审稿件重置为 pending + publishedOnline=false
	code, _ := doAuthedJSONReq(t, handler, tokInternal, http.MethodPut, "/api/jd/graphic/items/"+strconv.FormatInt(cidA, 10), map[string]any{
		"skuId":       "55500011",
		"productName": "测试隔离冲锋衣A",
		"title":       "内部微调标题",
		"bodyText":    "\u3000\u3000内部微调正文。",
	})
	if code != http.StatusOK {
		t.Fatalf("internal PUT item failed: %d", code)
	}
	afterIntEdit, _ := st.GetJdContent(cidA)
	if afterIntEdit.AuditStatus != "approved" || !afterIntEdit.PublishedOnline {
		t.Fatalf("internal edit should keep approved & publishedOnline, got %+v", afterIntEdit)
	}

	code, _ = doAuthedJSONReq(t, handler, tokSupA, http.MethodPut, "/api/jd/graphic/items/"+strconv.FormatInt(cidA, 10), map[string]any{
		"skuId":       "55500011",
		"productName": "测试隔离冲锋衣A",
		"title":       "供应商修改标题",
		"bodyText":    "\u3000\u3000供应商修改正文。",
		"auditStatus": "approved",
	})
	if code != http.StatusOK {
		t.Fatalf("supplier PUT item failed: %d", code)
	}
	afterSupEdit, _ := st.GetJdContent(cidA)
	if afterSupEdit.AuditStatus != "pending" || afterSupEdit.PublishedOnline {
		t.Fatalf("supplier edit of approved item must reset to pending & unpublished, got %+v", afterSupEdit)
	}

	// 3. 跨租户审核反馈与配方资产隔离
	_, _ = st.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:   cidA,
		SkuPoolID:   skuA,
		SkuID:       "55500011",
		ActionType:  "reject",
		CustomNote:  "供应商A专属驳回",
		AuditorName: "审图员",
	})
	code, _ = doAuthedJSONReq(t, handler, tokSupB, http.MethodGet, "/api/jd/graphic/items/"+strconv.FormatInt(cidA, 10)+"/recipe-assets", nil)
	if code != http.StatusForbidden {
		t.Fatalf("supplier B must get 403 on supplier A recipe-assets, got %d", code)
	}
	code, fbListB := doAuthedJSONReq(t, handler, tokSupB, http.MethodGet, "/api/jd/graphic/audit-feedback", nil)
	if code != http.StatusOK {
		t.Fatalf("GET audit-feedback as supB failed: %d", code)
	}
	if itemsB, _ := fbListB["data"].(map[string]any)["items"].([]any); len(itemsB) != 0 {
		t.Fatalf("supplier B must see 0 feedback items from supplier A, got %v", itemsB)
	}
	code, statsB := doAuthedJSONReq(t, handler, tokSupB, http.MethodGet, "/api/jd/graphic/audit-stats", nil)
	if code != http.StatusOK {
		t.Fatalf("GET audit-stats as supB failed: %d", code)
	}
	sdB, _ := statsB["data"].(map[string]any)
	if int(sdB["deletedEventCount"].(float64)) != 0 || sdB["recentFeedbacks"] != nil && len(sdB["recentFeedbacks"].([]any)) != 0 {
		t.Fatalf("supplier B audit-stats leaked global deletedEventCount/recentFeedbacks: %v", sdB)
	}

	// 4. 京东视频过审不删 composed/raw_clean.mp4，删除视频内容同步清理 jd_video_jobs/<jobID>
	vidID, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "video",
		SkuID:       "VID-001",
		ProductName: "测试视频商品",
		Title:       "测试视频标题",
		DurationSec: 15,
		AuditStatus: "pending",
		AuditNote:   "视频入库备注",
	})
	if err != nil {
		t.Fatalf("SaveJdContent video failed: %v", err)
	}
	vidComposed := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(vidID, 10), "composed")
	_ = os.MkdirAll(vidComposed, 0o755)
	_ = os.WriteFile(filepath.Join(vidComposed, "raw_clean.mp4"), []byte("RAW_MP4"), 0o644)

	jobID, err := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode:   "JOB-VID-001",
		SkuID:     "VID-001",
		ContentID: vidID,
		Status:    "SUCCEEDED",
	})
	if err != nil {
		t.Fatalf("CreateJdVideoJob failed: %v", err)
	}
	jobDir := filepath.Join(st.DataDir(), "jd_video_jobs", strconv.FormatInt(jobID, 10))
	_ = os.MkdirAll(jobDir, 0o755)
	_ = os.WriteFile(filepath.Join(jobDir, "orphan.mp4"), []byte("ORPHAN"), 0o644)

	code, _ = doAuthedJSONReq(t, handler, tokVideoAud, http.MethodPatch, "/api/jd/video/items/"+strconv.FormatInt(vidID, 10)+"/audit", map[string]any{
		"status": "approved",
	})
	if code != http.StatusOK {
		t.Fatalf("video audit approve failed: %d", code)
	}
	if _, statErr := os.Stat(filepath.Join(vidComposed, "raw_clean.mp4")); statErr != nil {
		t.Fatalf("approved video must NOT delete composed/raw_clean.mp4: %v", statErr)
	}
	if _, dErr := srv.deleteJdContentCompletely(context.Background(), &model.JdContentItem{ID: vidID, BizType: "video", Title: "测试视频标题"}, "video", "tester", "测试删视频"); dErr != nil {
		t.Fatalf("deleteJdContentCompletely video failed: %v", dErr)
	}
	if _, statErr := os.Stat(jobDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected jd_video_jobs/%d dir removed on video content deletion", jobID)
	}

	// 5. replaceAll 导入空包不破坏已有视觉资产 + 单删 env_sheet 单视角不整组拉黑
	envPath := filepath.Join(st.JdVisualAssetsDir(), "env_sheet", "env-keep-1", "v1.jpg")
	_ = os.MkdirAll(filepath.Dir(envPath), 0o755)
	_ = os.WriteFile(envPath, []byte("ENV_KEEP"), 0o644)
	_, _, _ = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:     "env:env-keep-1-01",
			AssetKind:    model.JdVisualAssetKindEnvSheet,
			Slot:         "ENV_CLEAN",
			SceneGroupID: "env-keep-1",
			FilePath:     envPath,
			Enabled:      true,
		},
		{
			AssetUID:     "env:env-keep-1-02",
			AssetKind:    model.JdVisualAssetKindEnvSheet,
			Slot:         "ENV_CLEAN",
			SceneGroupID: "env-keep-1",
			FilePath:     envPath,
			Enabled:      true,
		},
	})
	emptyPack := t.TempDir()
	_ = os.MkdirAll(filepath.Join(emptyPack, "pose_singles"), 0o755)
	_ = os.WriteFile(filepath.Join(emptyPack, "pose_singles", "pose_index.json"), []byte("[]"), 0o644)
	if _, impCode, impErr := srv.ImportVisualAssetsFromDir(emptyPack, "empty_bad", true); impErr == nil || impCode == http.StatusOK {
		t.Fatalf("expected replaceAll with empty bundle to fail without purging existing assets")
	}
	if kept, _ := st.GetJdVisualAssetByUID("env:env-keep-1-01"); kept == nil {
		t.Fatalf("failed replaceAll import must not purge existing visual assets")
	}

	// 单删 env:env-keep-1-01，不得将 env-keep-1 写入整组拉黑
	e1, _ := st.GetJdVisualAssetByUID("env:env-keep-1-01")
	code, _ = doAuthedJSONReq(t, handler, tokInternal, http.MethodDelete, "/api/jd/graphic/visual-assets/"+strconv.FormatInt(e1.ID, 10), nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE single env asset failed: %d", code)
	}
	tombUIDs, tombGroups, _ := st.GetDeletedVisualAssetTombstones()
	if !tombUIDs["env:env-keep-1-01"] {
		t.Fatalf("expected single deleted env uid in tombUIDs")
	}
	if tombGroups["env-keep-1"] {
		t.Fatalf("single env view deletion must NOT blacklist entire sceneGroupId env-keep-1")
	}

	// 6. applySinglePanelDeleteDisposition 未传 disposition 时默认 keep 并累计 single_delete 计数
	posePath := filepath.Join(st.JdVisualAssetsDir(), "pose_single", "p_keep_fuse.jpg")
	_ = os.MkdirAll(filepath.Dir(posePath), 0o755)
	_ = os.WriteFile(posePath, []byte("POSE_KEEP"), 0o644)
	_, _, _ = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:  "pose:pose-keep-fuse",
			AssetKind: model.JdVisualAssetKindPoseSingle,
			Slot:      "FULL_BODY",
			FilePath:  posePath,
			Enabled:   true,
		},
	})
	for i := 0; i < 3; i++ {
		_, _, _ = srv.applySinglePanelDeleteDisposition(context.Background(), gotA, 1, "pose:pose-keep-fuse", "", "构图不合适", "auditor", nil)
	}
	pf, _ := st.GetJdVisualAssetByUID("pose:pose-keep-fuse")
	if pf == nil || pf.AssetStatus != "needs_adjust" || pf.Enabled {
		t.Fatalf("expected default keep disposition to accumulate single_delete and auto-fuse at 3, got %+v", pf)
	}

	// 7. resolveSkillStorageDir 对不存在旧宿主机绝对路径回退到 DataDir()/skills/<code>，且 SKILL.md 漂移刷新未锁定 PromptContent
	skillDir := filepath.Join(st.DataDir(), "skills", SkillCodeJdSeedAssetDistiller)
	_ = os.MkdirAll(skillDir, 0o755)
	resolved := srv.resolveSkillStorageDir(model.CenterSkill{
		SkillCode:  SkillCodeJdSeedAssetDistiller,
		StorageDir: "/nonexistent/old/host/path/skills/" + SkillCodeJdSeedAssetDistiller,
	})
	if resolved != filepath.Clean(skillDir) {
		t.Fatalf("expected fallback to %s, got %s", skillDir, resolved)
	}
	if _, eErr := EnsureBuiltinCenterSkills(st, "系统初始化"); eErr != nil {
		t.Fatalf("EnsureBuiltinCenterSkills failed: %v", eErr)
	}
	allSk, _ := st.ListCenterSkills()
	var distSk *model.CenterSkill
	for i := range allSk {
		if allSk[i].SkillCode == SkillCodeJdSeedAssetDistiller {
			cp := allSk[i]
			distSk = &cp
			break
		}
	}
	if distSk == nil || distSk.Version != "7.2.0" {
		t.Fatalf("expected jd-seed-asset-distiller v7.2.0, got %+v", distSk)
	}
	// 模拟磁盘旧版 SKILL.md 与未锁定的 DB PromptContent 一致时，EnsureBuiltinCenterSkills 自动刷新为最新内置正文
	oldMD := "---\nname: 视觉素材提炼\ndescription: 旧版描述\n---\nOLD_UNLOCKED_BODY"
	_ = os.WriteFile(filepath.Join(distSk.StorageDir, "SKILL.md"), []byte(oldMD), 0o644)
	distSk.PromptContent = "OLD_UNLOCKED_BODY"
	distSk.UpdatedBy = "系统初始化"
	_, _ = st.SaveCenterSkill(*distSk)
	if _, eErr := EnsureBuiltinCenterSkills(st, "系统初始化"); eErr != nil {
		t.Fatalf("EnsureBuiltinCenterSkills drift refresh failed: %v", eErr)
	}
	refreshedDist, _ := st.GetCenterSkill(distSk.ID)
	if refreshedDist.PromptContent == "OLD_UNLOCKED_BODY" || refreshedDist.PromptContent == "" {
		t.Fatalf("expected unlocked PromptContent refreshed after SKILL.md drift, got %q", refreshedDist.PromptContent)
	}
	// 若人工修改（UpdatedBy 非系统且内容不匹配），即使 SKILL.md 漂移也不覆盖
	_ = os.WriteFile(filepath.Join(distSk.StorageDir, "SKILL.md"), []byte(oldMD), 0o644)
	refreshedDist.PromptContent = "ADMIN_LOCKED_CUSTOM_PROMPT"
	refreshedDist.UpdatedBy = "管理员"
	_, _ = st.SaveCenterSkill(*refreshedDist)
	_, _ = EnsureBuiltinCenterSkills(st, "系统初始化")
	lockedDist, _ := st.GetCenterSkill(distSk.ID)
	if lockedDist.PromptContent != "ADMIN_LOCKED_CUSTOM_PROMPT" {
		t.Fatalf("locked PromptContent must not be overwritten, got %q", lockedDist.PromptContent)
	}
}
