package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestJdVisualAssetsCRUDAndSnapshot(t *testing.T) {
	dataDir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "test.db"),
		DataDir: filepath.Join(dataDir, "uploads"),
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	items := []model.JdVisualAssetItem{
		{
			AssetUID:    "pose:p1",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "男",
			HasBackPose: false,
			PromptText:  "正面自然站姿行走",
			MetaJSON:    `{"shot_scale":"FULL_BODY","age_group":"young_adult","head_direction":"正前方","hand_gesture":"自然垂落","prop_generic_desc":"","action_prompt_cn":"正面自然站姿行走"}`,
			FilePath:    filepath.Join(st.JdVisualAssetsDir(), "pose_single", "p1.png"),
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/p1.png",
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "pose:p2_back",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "女",
			HasBackPose: true,
			PromptText:  "背影回眸站姿",
			MetaJSON:    `{"head_direction":"背对回眸","hand_gesture":"插兜","prop_generic_desc":"","action_prompt_cn":"背影回眸站姿"}`,
			FilePath:    filepath.Join(st.JdVisualAssetsDir(), "pose_single", "p2.png"),
			FileURL:     "/api/jd/graphic/visual-assets/files/pose_single/p2.png",
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "env:e1",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_2X2",
			CatL3:       "户外照明",
			ProductMode: "object",
			PromptText:  "户外石板步道",
			MetaJSON:    `{"scene_group_id":"ENV-TRAIL-001","view_index":2,"lighting_tag":"overcast_soft","palettes":[{"view":1}],"suitable_categories":["户外照明","露营灯具"],"env_prompt_cn":"户外石板步道"}`,
			FilePath:    filepath.Join(st.JdVisualAssetsDir(), "env_sheet", "e1.png"),
			FileURL:     "/api/jd/graphic/visual-assets/files/env_sheet/e1.png",
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "color:dark_tone",
			AssetKind:   model.JdVisualAssetKindColorHarmony,
			Slot:        "dark_tone",
			ProductMode: "wearable",
			PromptText:  "深暗色主品",
			MetaJSON:    `{"bucket":"dark_tone","rule":{"label":"深暗色主品","inner_layer_hex":"#F5F5F3"},"zone_overrides":{"upper_body":{"inner_layer_hex":"#F5F5F3"}}}`,
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "persona:female_01",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "女",
			PromptText:  "22岁清秀鹅蛋脸",
			MetaJSON:    `{"id":"female_01","gender":"女","age":"22岁"}`,
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "camera:cam_01",
			AssetKind:   model.JdVisualAssetKindCameraCard,
			Slot:        "CAMERA_RULE",
			ProductMode: "wearable",
			PromptText:  "iPhone 24mm 直拍",
			MetaJSON:    `{"id":"cam_01","device":"iPhone 24mm","prompt_only":true}`,
			SourceBatch: "batch-1",
			Enabled:     true,
		},
		{
			AssetUID:    "lighting:light_01",
			AssetKind:   model.JdVisualAssetKindLightingRule,
			Slot:        "LIGHTING_RULE",
			ProductMode: "wearable",
			PromptText:  "阴天漫射自然光",
			MetaJSON:    `{"id":"light_01","lighting_tag":"overcast_soft","color_temperature":"5600K","prompt_only":true}`,
			SourceBatch: "batch-1",
			Enabled:     true,
		},
	}

	imported, updated, err := st.UpsertJdVisualAssetsBatch(items)
	if err != nil {
		t.Fatalf("批量写入失败: %v", err)
	}
	if imported != 7 || updated != 0 {
		t.Fatalf("期望 imported=7 updated=0，实际 imported=%d updated=%d", imported, updated)
	}

	// 再次幂等写入应走更新分支
	imported2, updated2, err := st.UpsertJdVisualAssetsBatch(items[:2])
	if err != nil {
		t.Fatalf("幂等更新失败: %v", err)
	}
	if imported2 != 0 || updated2 != 2 {
		t.Fatalf("期望 imported=0 updated=2，实际 imported=%d updated=%d", imported2, updated2)
	}

	// 多条件筛选与聚合统计校验
	listed, stats, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:  model.JdVisualAssetKindPoseSingle,
		CatL3: "冲锋衣裤",
	})
	if err != nil {
		t.Fatalf("筛选查询失败: %v", err)
	}
	if len(listed) != 2 || stats.Total != 7 || stats.EnabledCount != 7 || stats.PoseCount != 2 || stats.EnvCount != 1 || stats.SceneGroupCount != 1 || stats.CardCount != 4 || stats.LightingCount != 1 {
		t.Fatalf("统计或筛选不符: len=%d stats=%+v", len(listed), stats)
	}

	// 验证 gender / ageGroup / shotScale 筛选
	maleFullYoung, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:      model.JdVisualAssetKindPoseSingle,
		Gender:    "male",
		AgeGroup:  "young_adult",
		ShotScale: "FULL_BODY",
	})
	if err != nil || len(maleFullYoung) != 1 || maleFullYoung[0].AssetUID != "pose:p1" {
		t.Fatalf("gender/ageGroup/shotScale 筛选失败: items=%+v err=%v", maleFullYoung, err)
	}

	// 验证 suitable_categories 多类目匹配 & zone_overrides 部位匹配
	suitedEnvs, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:  model.JdVisualAssetKindEnvSheet,
		CatL3: "露营灯具",
	})
	if err != nil || len(suitedEnvs) != 1 || suitedEnvs[0].AssetUID != "env:e1" || suitedEnvs[0].SceneGroupID != "ENV-TRAIL-001" || suitedEnvs[0].ViewIndex != 2 || suitedEnvs[0].LightingTag != "overcast_soft" {
		t.Fatalf("suitable_categories 或空镜分组派生字段异常: items=%+v err=%v", suitedEnvs, err)
	}
	zonedColors, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:     model.JdVisualAssetKindColorHarmony,
		BodyZone: "upper_body",
	})
	if err != nil || len(zonedColors) != 1 || zonedColors[0].AssetUID != "color:dark_tone" {
		t.Fatalf("zone_overrides 部位筛选未命中: items=%+v err=%v", zonedColors, err)
	}

	// 验证快照文件结构
	snapRaw, err := os.ReadFile(st.JdVisualAssetsSnapshotPath())
	if err != nil {
		t.Fatalf("读取快照文件失败: %v", err)
	}
	var snap model.JdVisualAssetSnapshot
	if err := json.Unmarshal(snapRaw, &snap); err != nil {
		t.Fatalf("解析快照 JSON 失败: %v", err)
	}
	if len(snap.Poses) != 2 || len(snap.EnvSheets) != 1 || len(snap.ColorHarmonyMatrix) != 1 || len(snap.PersonaCards) != 1 || len(snap.CameraRules) != 1 || len(snap.LightingRules) != 1 || len(snap.CameraLightingCards) != 1 {
		t.Fatalf("快照内容数量不符: %+v", snap)
	}

	// 停用 1 条动作线稿后快照应立即剔除该项
	var backID int64
	for _, it := range listed {
		if it.HasBackPose {
			backID = it.ID
			break
		}
	}
	toggled, err := st.SetJdVisualAssetEnabled(backID, false)
	if err != nil || toggled == nil || toggled.Enabled {
		t.Fatalf("停用失败: item=%+v err=%v", toggled, err)
	}
	_, statsAfterDisable, _ := st.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if statsAfterDisable.Total != 7 || statsAfterDisable.EnabledCount != 6 {
		t.Fatalf("停用后 EnabledCount 统计异常: %+v", statsAfterDisable)
	}
	snapRaw2, _ := os.ReadFile(st.JdVisualAssetsSnapshotPath())
	var snap2 model.JdVisualAssetSnapshot
	_ = json.Unmarshal(snapRaw2, &snap2)
	if len(snap2.Poses) != 1 || snap2.Poses[0].AssetUID != "pose:p1" {
		t.Fatalf("停用后快照未同步剔除: %+v", snap2.Poses)
	}

	// 删除记录并确认快照与统计同步更新
	deletedItem, shouldClean, err := st.DeleteJdVisualAsset(backID)
	if err != nil || deletedItem == nil || !shouldClean {
		t.Fatalf("删除失败: item=%+v clean=%v err=%v", deletedItem, shouldClean, err)
	}
	_, statsAfterDel, _ := st.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if statsAfterDel.Total != 6 || statsAfterDel.PoseCount != 1 {
		t.Fatalf("删除后统计异常: %+v", statsAfterDel)
	}

	// 在清空前写入 SKU 编排缓存与多视图原图，验证 PurgeAllJdVisualAssets 仅清理编排缓存而保留多视图
	skuCacheDir := filepath.Join(st.DataDir(), "jd_sku_pool", "2470")
	if mkErr := os.MkdirAll(skuCacheDir, 0o755); mkErr != nil {
		t.Fatalf("创建测试 SKU 目录失败: %v", mkErr)
	}
	cacheFile := filepath.Join(skuCacheDir, "orchestrate_v32_cache_deadbeef.json")
	mvKeepFile := filepath.Join(skuCacheDir, "multiview_keep.png")
	if wErr := os.WriteFile(cacheFile, []byte(`{"decision":"OK"}`), 0o644); wErr != nil {
		t.Fatalf("写入测试编排缓存失败: %v", wErr)
	}
	if wErr := os.WriteFile(mvKeepFile, []byte("PNG_KEEP"), 0o644); wErr != nil {
		t.Fatalf("写入测试多视图失败: %v", wErr)
	}

	// 验证 PurgeAllJdVisualAssets 清空全库、快照与 SKU 编排缓存
	purged, err := st.PurgeAllJdVisualAssets()
	if err != nil || purged != 6 {
		t.Fatalf("PurgeAllJdVisualAssets 失败: purged=%d err=%v", purged, err)
	}
	if _, statErr := os.Stat(cacheFile); !os.IsNotExist(statErr) {
		t.Fatalf("PurgeAllJdVisualAssets 应同步清理编排缓存 %s，实际 statErr=%v", cacheFile, statErr)
	}
	if _, statErr := os.Stat(mvKeepFile); statErr != nil {
		t.Fatalf("PurgeAllJdVisualAssets 不得删除商品多视图 %s: %v", mvKeepFile, statErr)
	}
	_, statsAfterPurge, _ := st.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if statsAfterPurge.Total != 0 {
		t.Fatalf("清空后统计应为 0: %+v", statsAfterPurge)
	}

	// 验证 BackupAndPurgeJdGraphicContents 在线备份并清空 jd_contents
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "1001",
		Title:       "测试在线备份后清空旧版图文记录",
		BodyText:    "测试正文带中文标点，用于校验备份与清空逻辑。",
		AuditStatus: "pending",
	}); err != nil {
		t.Fatalf("SaveJdContent 失败: %v", err)
	}
	bakPath, delCnt, err := st.BackupAndPurgeJdGraphicContents()
	if err != nil || delCnt != 1 || bakPath == "" {
		t.Fatalf("BackupAndPurgeJdGraphicContents 失败: bak=%q del=%d err=%v", bakPath, delCnt, err)
	}
	if _, statErr := os.Stat(bakPath); statErr != nil {
		t.Fatalf("备份文件不存在: %v", statErr)
	}
	rem, err := st.ListJdContents("graphic", "", "", "", "", 0)
	if err != nil || len(rem) != 0 {
		t.Fatalf("清空后 jd_contents 应为空: len=%d err=%v", len(rem), err)
	}
}

func TestJdVisualAssetsFiltersAndStats(t *testing.T) {
	dataDir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "test.db"),
		DataDir: filepath.Join(dataDir, "uploads"),
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	// 空库 stats 切片必须为非 nil 空切片
	emptyStats, err := st.GetJdVisualAssetStats()
	if err != nil {
		t.Fatalf("空库统计失败: %v", err)
	}
	if emptyStats.Categories == nil || emptyStats.PoseCategories == nil || emptyStats.EnvCategories == nil ||
		emptyStats.SceneTypes == nil || emptyStats.EnvLightingTags == nil || emptyStats.RuleLightingTags == nil ||
		emptyStats.ColorBuckets == nil || emptyStats.CameraFocalLengths == nil {
		t.Fatalf("空库 stats 新切片不可为 nil: %+v", emptyStats)
	}
	if emptyStats.CameraHasBodyZones || emptyStats.CameraHasShotScales {
		t.Fatalf("空库 camera 布尔标记应为 false: %+v", emptyStats)
	}

	// 先只写入无 body_zones / shot_scales 的 camera_card 验证布尔标记为 false
	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "camera:24",
			AssetKind:   model.JdVisualAssetKindCameraCard,
			Slot:        "CAMERA_RULE",
			ProductMode: "wearable",
			PromptText:  "iPhone 24mm 广角街头直拍",
			MetaJSON:    `{"id":"cam_24","device":"iPhone 24mm","title":"24mm 广角街头","prompt_only":true}`,
			Enabled:     true,
		},
	}); err != nil {
		t.Fatalf("写入 camera:24 失败: %v", err)
	}
	baseStats, err := st.GetJdVisualAssetStats()
	if err != nil {
		t.Fatalf("读取基础统计失败: %v", err)
	}
	if baseStats.CameraHasBodyZones || baseStats.CameraHasShotScales {
		t.Fatalf("无 zones/scales 的 camera_card 不应触发布尔标记: %+v", baseStats)
	}

	items := []model.JdVisualAssetItem{
		{
			AssetUID:    "pose:male_young",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "冲锋衣裤",
			ProductMode: "wearable",
			Gender:      "男",
			HasBackPose: false,
			MetaJSON:    `{"age_group":"young_adult","suitable_categories":["冲锋衣裤","防晒衣"]}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:female_back",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			CatL3:       "连衣裙",
			ProductMode: "wearable",
			Gender:      "女",
			HasBackPose: true,
			MetaJSON:    `{"age_group":"middle_aged"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:unisex_all",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "HALF_BODY",
			CatL3:       "户外背包",
			ProductMode: "wearable",
			Gender:      "通用",
			HasBackPose: false,
			MetaJSON:    `{"age_group":"all"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:trail",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			CatL3:       "户外照明",
			ProductMode: "object",
			MetaJSON:    `{"scene_type":"outdoor_trail","lighting_tag":"overcast_soft","suitable_categories":["户外照明","露营帐篷"]}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:cafe",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			CatL3:       "休闲衬衫",
			ProductMode: "wearable",
			MetaJSON:    `{"scene_type":"indoor_cafe","lighting_tag":"warm_indoor"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "color:dark",
			AssetKind:   model.JdVisualAssetKindColorHarmony,
			Slot:        "dark_tone",
			ProductMode: "wearable",
			MetaJSON:    `{"bucket":"dark_tone"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "color:bright",
			AssetKind:   model.JdVisualAssetKindColorHarmony,
			Slot:        "COLOR-BRIGHT-TONE",
			ProductMode: "wearable",
			MetaJSON:    `{"bucket":"COLOR-BRIGHT-TONE"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "persona:u1",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "unisex",
			MetaJSON:    `{"age_group":"通用"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "persona:m1",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "male",
			MetaJSON:    `{"age_group":"young_adult"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "camera:135",
			AssetKind:   model.JdVisualAssetKindCameraCard,
			Slot:        "CAMERA_RULE",
			ProductMode: "wearable",
			MetaJSON:    `{"id":"cam_135","focal_length":"135mm","body_zones":["upper_body"],"shot_scales":["CHEST_HALF"],"prompt_only":true}`,
			Enabled:     true,
		},
		{
			AssetUID:    "camera:35",
			AssetKind:   model.JdVisualAssetKindCameraCard,
			Slot:        "CAMERA_RULE",
			ProductMode: "wearable",
			MetaJSON:    `{"id":"cam_35","title":"35mm 人文街拍定焦","prompt_only":true}`,
			Enabled:     true,
		},
		{
			AssetUID:    "lighting:soft",
			AssetKind:   model.JdVisualAssetKindLightingRule,
			Slot:        "LIGHTING_RULE",
			ProductMode: "wearable",
			MetaJSON:    `{"id":"light_soft","lighting_tag":"overcast_soft","prompt_only":true}`,
			Enabled:     true,
		},
		{
			AssetUID:    "lighting:golden",
			AssetKind:   model.JdVisualAssetKindLightingRule,
			Slot:        "LIGHTING_RULE",
			ProductMode: "wearable",
			MetaJSON:    `{"id":"light_golden","lighting_tag":"golden_hour","prompt_only":true}`,
			Enabled:     true,
		},
	}

	if _, _, err := st.UpsertJdVisualAssetsBatch(items); err != nil {
		t.Fatalf("写入筛选测试资产失败: %v", err)
	}

	// 1. camera_lighting 合并查询
	camLight, stats, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: "camera_lighting"})
	if err != nil || len(camLight) != 5 {
		t.Fatalf("camera_lighting 合并查询期望 5 条，实际 len=%d err=%v", len(camLight), err)
	}

	// 2. unisex 严格筛选（区分 "all" 与 "unisex"/"通用"/"u"）
	for _, g := range []string{"unisex", "通用", "u"} {
		res, _, qErr := st.ListJdVisualAssets(model.JdVisualAssetFilter{
			Kind:   model.JdVisualAssetKindPoseSingle,
			Gender: g,
		})
		if qErr != nil || len(res) != 1 || res[0].AssetUID != "pose:unisex_all" {
			t.Fatalf("gender=%q 应严格匹配 unisex，实际 items=%+v err=%v", g, res, qErr)
		}
	}
	allGenders, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:   model.JdVisualAssetKindPoseSingle,
		Gender: "all",
	})
	if err != nil || len(allGenders) != 3 {
		t.Fatalf("gender=all 应返回全部 3 条动作，实际 len=%d err=%v", len(allGenders), err)
	}

	// 3. universal 年龄段严格筛选（仅匹配 age_group == all/通用，"all" 不筛选）
	univPoses, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:     model.JdVisualAssetKindPoseSingle,
		AgeGroup: "universal",
	})
	if err != nil || len(univPoses) != 1 || univPoses[0].AssetUID != "pose:unisex_all" {
		t.Fatalf("ageGroup=universal 应严格匹配通用年龄段，实际 items=%+v err=%v", univPoses, err)
	}
	univPersonas, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:     model.JdVisualAssetKindPersonaCard,
		AgeGroup: "universal",
	})
	if err != nil || len(univPersonas) != 1 || univPersonas[0].AssetUID != "persona:u1" {
		t.Fatalf("人设卡 ageGroup=universal 应严格匹配通用年龄段，实际 items=%+v err=%v", univPersonas, err)
	}
	allAges, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:     model.JdVisualAssetKindPoseSingle,
		AgeGroup: "all",
	})
	if err != nil || len(allAges) != 3 {
		t.Fatalf("ageGroup=all 应返回全部 3 条动作，实际 len=%d err=%v", len(allAges), err)
	}

	// 4. HasBackPose 正反筛选
	trueVal := true
	falseVal := false
	backOnly, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindPoseSingle,
		HasBackPose: &trueVal,
	})
	if err != nil || len(backOnly) != 1 || backOnly[0].AssetUID != "pose:female_back" {
		t.Fatalf("HasBackPose=true 筛选失败: items=%+v err=%v", backOnly, err)
	}
	frontOnly, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindPoseSingle,
		HasBackPose: &falseVal,
	})
	if err != nil || len(frontOnly) != 2 {
		t.Fatalf("HasBackPose=false 筛选失败: len=%d err=%v", len(frontOnly), err)
	}

	// 5. SceneType 筛选
	trailEnvs, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:      model.JdVisualAssetKindEnvSheet,
		SceneType: "outdoor_trail",
	})
	if err != nil || len(trailEnvs) != 1 || trailEnvs[0].AssetUID != "env:trail" {
		t.Fatalf("SceneType 筛选失败: items=%+v err=%v", trailEnvs, err)
	}

	// 6. ColorBucket 筛选（多种格式归一化匹配）
	for _, cb := range []string{"COLOR-DARK-TONE", "dark-tone", "dark_tone"} {
		colors, _, qErr := st.ListJdVisualAssets(model.JdVisualAssetFilter{
			Kind:        model.JdVisualAssetKindColorHarmony,
			ColorBucket: cb,
		})
		if qErr != nil || len(colors) != 1 || colors[0].AssetUID != "color:dark" {
			t.Fatalf("ColorBucket=%q 筛选失败: items=%+v err=%v", cb, colors, qErr)
		}
	}
	brightColors, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindColorHarmony,
		ColorBucket: "bright_tone",
	})
	if err != nil || len(brightColors) != 1 || brightColors[0].AssetUID != "color:bright" {
		t.Fatalf("ColorBucket=bright_tone 筛选失败: items=%+v err=%v", brightColors, err)
	}

	// 7. LightingTag 筛选
	softRules, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        "camera_lighting",
		LightingTag: "overcast_soft",
	})
	if err != nil || len(softRules) != 1 || softRules[0].AssetUID != "lighting:soft" {
		t.Fatalf("camera_lighting + LightingTag 筛选失败: items=%+v err=%v", softRules, err)
	}
	softAll, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		LightingTag: "overcast_soft",
	})
	if err != nil || len(softAll) != 2 {
		t.Fatalf("全库 LightingTag 筛选期望 2 条，实际 len=%d err=%v", len(softAll), err)
	}

	// 8. FocalLength 筛选（24mm / 35mm / 135mm）
	for _, tc := range []struct {
		focal string
		uid   string
	}{
		{"24mm", "camera:24"},
		{"35mm", "camera:35"},
		{"135mm", "camera:135"},
	} {
		cams, _, qErr := st.ListJdVisualAssets(model.JdVisualAssetFilter{
			Kind:        "camera_lighting",
			FocalLength: tc.focal,
		})
		if qErr != nil || len(cams) != 1 || cams[0].AssetUID != tc.uid {
			t.Fatalf("FocalLength=%q 筛选失败: items=%+v err=%v", tc.focal, cams, qErr)
		}
	}

	// 9. stats 聚合字段断言
	wantPoseCats := []string{"冲锋衣裤", "户外背包", "连衣裙", "防晒衣"}
	if !slices.Equal(stats.PoseCategories, wantPoseCats) {
		t.Fatalf("PoseCategories 不符: got=%v want=%v", stats.PoseCategories, wantPoseCats)
	}
	wantEnvCats := []string{"休闲衬衫", "户外照明", "露营帐篷"}
	if !slices.Equal(stats.EnvCategories, wantEnvCats) {
		t.Fatalf("EnvCategories 不符: got=%v want=%v", stats.EnvCategories, wantEnvCats)
	}
	wantSceneTypes := []string{"indoor_cafe", "outdoor_trail"}
	if !slices.Equal(stats.SceneTypes, wantSceneTypes) {
		t.Fatalf("SceneTypes 不符: got=%v want=%v", stats.SceneTypes, wantSceneTypes)
	}
	wantEnvLights := []string{"overcast_soft", "warm_indoor"}
	if !slices.Equal(stats.EnvLightingTags, wantEnvLights) {
		t.Fatalf("EnvLightingTags 不符: got=%v want=%v", stats.EnvLightingTags, wantEnvLights)
	}
	wantRuleLights := []string{"golden_hour", "overcast_soft"}
	if !slices.Equal(stats.RuleLightingTags, wantRuleLights) {
		t.Fatalf("RuleLightingTags 不符: got=%v want=%v", stats.RuleLightingTags, wantRuleLights)
	}
	wantBuckets := []string{"bright_tone", "dark_tone"}
	if !slices.Equal(stats.ColorBuckets, wantBuckets) {
		t.Fatalf("ColorBuckets 不符: got=%v want=%v", stats.ColorBuckets, wantBuckets)
	}
	wantFocals := []string{"24mm", "35mm", "135mm"}
	if !slices.Equal(stats.CameraFocalLengths, wantFocals) {
		t.Fatalf("CameraFocalLengths 数值升序不符: got=%v want=%v", stats.CameraFocalLengths, wantFocals)
	}
	if !stats.CameraHasBodyZones || !stats.CameraHasShotScales {
		t.Fatalf("CameraHasBodyZones / CameraHasShotScales 应为 true: %+v", stats)
	}
}

func TestUnmarshalJdSkuPropsAndSpecsBoundaries(t *testing.T) {
	nested := `{
		"品牌": "回力（Warrior）",
		"商品分类": 1318,
		"100378335648": {"尺码": "39", "颜色": "黑色【简约款】"}
	}`
	props := unmarshalJdSkuProps(nested)
	if props["品牌"] != "回力（Warrior）" || props["商品分类"] != "1318" {
		t.Fatalf("顶层属性解析异常: %+v", props)
	}
	if props["尺码"] != "39" || props["颜色"] != "黑色【简约款】" {
		t.Fatalf("嵌套变体属性提取异常: %+v", props)
	}

	if got := unmarshalJdSkuProps("null"); got == nil || len(got) != 0 {
		t.Fatalf("null props_json 应返回非 nil 空 map: %+v", got)
	}

	specs := unmarshalJdSkuSpecs(`{"100378335648":{"尺码":39,"颜色":"黑色【简约款】"},"bad":null}`)
	if specs["100378335648"]["尺码"] != "39" || specs["100378335648"]["颜色"] != "黑色【简约款】" {
		t.Fatalf("嵌套 sku_specs_json 解析异常: %+v", specs)
	}
	if got := unmarshalJdSkuSpecs("null"); got == nil || len(got) != 0 {
		t.Fatalf("null sku_specs_json 应返回非 nil 空 map: %+v", got)
	}
}

func TestBindJdVisualPersonaCardImageUpdatesDBAndSnapshot(t *testing.T) {
	dataDir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "test.db"),
		DataDir: filepath.Join(dataDir, "uploads"),
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	_, _, err = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "persona:PERSONA-DYN-M-YOUNG-001",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "male",
			PromptText:  "24岁东亚男性素人",
			MetaJSON:    `{"id":"PERSONA-DYN-M-YOUNG-001","asset_uid":"persona:PERSONA-DYN-M-YOUNG-001","gender":"male","age":"24岁","age_group":"young_adult","prompt_only":true}`,
			Enabled:     true,
		},
	})
	if err != nil {
		t.Fatalf("写入测试人设卡失败: %v", err)
	}

	targetPath := filepath.Join(st.JdVisualAssetsDir(), model.JdVisualAssetKindPersonaCard, "PERSONA-DYN-M-YOUNG-001.png")
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		t.Fatalf("创建测试人设目录失败: %v", err)
	}
	if err := os.WriteFile(targetPath, []byte("PNG_PERSONA"), 0o644); err != nil {
		t.Fatalf("写入测试人设图失败: %v", err)
	}
	fileURL := "/api/jd/graphic/visual-assets/files/persona_card/PERSONA-DYN-M-YOUNG-001.png"

	updated, err := st.BindJdVisualPersonaCardImage("persona:PERSONA-DYN-M-YOUNG-001", targetPath, fileURL)
	if err != nil {
		t.Fatalf("BindJdVisualPersonaCardImage 失败: %v", err)
	}
	if updated == nil || updated.FilePath != targetPath || updated.FileURL != fileURL || updated.PromptOnly {
		t.Fatalf("数据库回写字段异常: %+v", updated)
	}

	snapRaw, err := os.ReadFile(st.JdVisualAssetsSnapshotPath())
	if err != nil {
		t.Fatalf("读取快照失败: %v", err)
	}
	var snap model.JdVisualAssetSnapshot
	if err := json.Unmarshal(snapRaw, &snap); err != nil {
		t.Fatalf("解析快照失败: %v", err)
	}
	if len(snap.PersonaCards) != 1 {
		t.Fatalf("快照 persona_cards 数量异常: %d", len(snap.PersonaCards))
	}
	card := snap.PersonaCards[0]
	if card["file_path"] != targetPath || card["file_url"] != fileURL || card["prompt_only"] != false {
		t.Fatalf("快照 persona_card 回写异常: %+v", card)
	}
}

// TestJdSkuPoolMultiviewPreservedAcrossReopen 防止 migrateJdSkuPoolDateUnique 误判 v3 表并在重开库时清空 multiview_json / image_filter_json。
func TestJdSkuPoolMultiviewPreservedAcrossReopen(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "reopen_test.db")
	uploadDir := filepath.Join(dataDir, "uploads")

	st, err := NewWithConfig(Config{DBPath: dbPath, DataDir: uploadDir})
	if err != nil {
		t.Fatalf("首次初始化 Store 失败: %v", err)
	}
	id, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "100012345678",
		SkuName:       "测试冲锋衣",
		CatL3:         "冲锋衣裤",
		MaxCount:      3,
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("写入测试 SKU 失败: %v", err)
	}
	if err := st.UpdateJdSkuImageFilter(id, &model.JdSkuImageFilter{
		Status:  "ai_filtered",
		Model:   "glm-5.3-flash",
		Summary: "保留 4 张同款主图",
	}, ""); err != nil {
		_ = st.Close()
		t.Fatalf("写入筛图元数据失败: %v", err)
	}
	if err := st.UpdateJdSkuMultiview(id, &model.JdSkuMultiview{
		Status:        "ready",
		URL:           "/api/jd/graphic/sku-files/1/multiview_test.jpg",
		VerifiedViews: []string{"front", "back"},
		HasBack:       true,
	}); err != nil {
		_ = st.Close()
		t.Fatalf("写入多视图元数据失败: %v", err)
	}
	_ = st.Close()

	// 连续两次重开数据库，确认 v3 唯一键表结构不会被 migrateJdSkuPoolDateUnique 降级丢列。
	for round := 1; round <= 2; round++ {
		reopened, rErr := NewWithConfig(Config{DBPath: dbPath, DataDir: uploadDir})
		if rErr != nil {
			t.Fatalf("第 %d 次重开 Store 失败: %v", round, rErr)
		}
		got, gErr := reopened.GetJdSkuPoolItem(id)
		_ = reopened.Close()
		if gErr != nil || got == nil {
			t.Fatalf("第 %d 次重开读取 SKU 失败: %v", round, gErr)
		}
		if got.Multiview == nil || got.Multiview.Status != "ready" || got.Multiview.URL != "/api/jd/graphic/sku-files/1/multiview_test.jpg" {
			t.Fatalf("第 %d 次重开后 multiview_json 丢失或异常: %+v", round, got.Multiview)
		}
		if got.ImageFilter == nil || got.ImageFilter.Status != "ai_filtered" {
			t.Fatalf("第 %d 次重开后 image_filter_json 丢失或异常: %+v", round, got.ImageFilter)
		}
	}
}

func TestJdVisualAssetsPoseCategoryAndCarrierTypeFilterAndPatch(t *testing.T) {
	dataDir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "test.db"),
		DataDir: filepath.Join(dataDir, "uploads"),
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	_, _, err = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:    "pose:full",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			ProductMode: "wearable",
			MetaJSON:    `{"shot_scale":"FULL_BODY","pose_pool":"WEAR_FULL"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:seat",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "DYNAMIC_SEATED",
			ProductMode: "wearable",
			MetaJSON:    `{"shot_scale":"SEATED_FULL","requires_seating":true,"pose_pool":"WEAR_FULL"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:still",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			ProductMode: "object",
			BodyZone:    "object",
			MetaJSON:    `{"pose_pool":"STILL_ITEM","pose_category":"still_layout"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:detail",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "HALF_BODY",
			ProductMode: "wearable",
			BodyZone:    "upper_body",
			ShotScale:   "MACRO_DETAIL",
			MetaJSON:    `{"pose_pool":"WEAR_UPPER","shot_scale":"MACRO_DETAIL","pose_category":"detail_closeup"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:human",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			ProductMode: "wearable",
			MetaJSON:    `{"scene_usage":"human","space_env":"indoor","carrier_type":"human_space","scene_group_id":"eg1","view_index":1}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:table",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			ProductMode: "object",
			MetaJSON:    `{"scene_usage":"still","space_env":"outdoor","placement":"flatlay","scene_group_id":"eg2","view_index":1}`,
			Enabled:     true,
		},
	})
	if err != nil {
		t.Fatalf("UpsertJdVisualAssets 失败: %v", err)
	}

	seatedList, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:         model.JdVisualAssetKindPoseSingle,
		PoseCategory: "human_seated",
	})
	if err != nil || len(seatedList) != 1 || seatedList[0].AssetUID != "pose:seat" {
		t.Fatalf("PoseCategory=human_seated 筛选失败: items=%+v err=%v", seatedList, err)
	}

	stillList, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:         model.JdVisualAssetKindPoseSingle,
		PoseCategory: "still_layout",
	})
	if err != nil || len(stillList) != 1 || stillList[0].AssetUID != "pose:still" {
		t.Fatalf("PoseCategory=still_layout 筛选失败: items=%+v err=%v", stillList, err)
	}

	detailList, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:         model.JdVisualAssetKindPoseSingle,
		PoseCategory: "detail_closeup",
	})
	if err != nil || len(detailList) != 1 || detailList[0].AssetUID != "pose:detail" {
		t.Fatalf("PoseCategory=detail_closeup 筛选失败: items=%+v err=%v", detailList, err)
	}

	pagedPoses, totalPoses, _, _, err := st.ListJdVisualAssetsPaged(model.JdVisualAssetFilter{
		Kind:     model.JdVisualAssetKindPoseSingle,
		Page:     2,
		PageSize: 2,
	})
	if err != nil || totalPoses != 4 || len(pagedPoses) != 2 {
		t.Fatalf("ListJdVisualAssetsPaged 分页失败: total=%d len=%d err=%v", totalPoses, len(pagedPoses), err)
	}

	tableEnvs, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindEnvSheet,
		CarrierType: "tabletop",
	})
	if err != nil || len(tableEnvs) != 1 || tableEnvs[0].AssetUID != "env:table" {
		t.Fatalf("CarrierType=tabletop 筛选失败: items=%+v err=%v", tableEnvs, err)
	}

	// 将 pose:full 改标为 human_seated，确认同步写入 pose_pool / requires_seating / shot_scale / slot
	fullItem, _ := st.GetJdVisualAssetByUID("pose:full")
	patchedPose, err := st.UpdateJdVisualAssetMetaTags(fullItem.ID, JdVisualAssetTagPatch{
		PoseCategory: "human_seated",
	})
	if err != nil || patchedPose == nil || patchedPose.PoseCategory != "human_seated" || patchedPose.PosePool != "WEAR_FULL" || patchedPose.ShotScale != "SEATED_FULL" {
		t.Fatalf("更新 PoseCategory 失败: %+v err=%v", patchedPose, err)
	}
	var poseMeta map[string]any
	_ = json.Unmarshal([]byte(patchedPose.MetaJSON), &poseMeta)
	if reqSeat, _ := poseMeta["requires_seating"].(bool); !reqSeat {
		t.Fatalf("期望 requires_seating=true, meta=%+v", poseMeta)
	}

	// 将 env:human 整组改标为 floor_surface，确认同步 scene_usage=still 与 placement=floor_stand
	updated, err := st.UpdateJdVisualSceneGroupMetaTags("eg1", JdVisualAssetTagPatch{
		CarrierType: "floor_surface",
	})
	if err != nil || updated != 1 {
		t.Fatalf("UpdateJdVisualSceneGroupMetaTags 失败: updated=%d err=%v", updated, err)
	}
	envAfter, _ := st.GetJdVisualAssetByUID("env:human")
	if envAfter == nil || envAfter.CarrierType != "floor_surface" || envAfter.SceneUsage != "still" || envAfter.ProductMode != "object" {
		t.Fatalf("期望 CarrierType=floor_surface 同步 sceneUsage=still & productMode=object, got %+v", envAfter)
	}
}
