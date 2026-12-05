package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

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
	if int(stData["rejectedCount"].(float64)) < 3 {
		t.Fatalf("expected rejectedCount >= 3 after content deletion, got %v", stData)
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
