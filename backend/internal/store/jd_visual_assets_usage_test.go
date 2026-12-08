package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestJdVisualAssetUsageLedgerAndFilters(t *testing.T) {
	dataDir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "usage.db"),
		DataDir: filepath.Join(dataDir, "uploads"),
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	assets := []model.JdVisualAssetItem{
		{
			AssetUID:    "pose:p1",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			ProductMode: "wearable",
			Gender:      "女",
			PromptText:  "站姿1",
			MetaJSON:    `{"shot_scale":"FULL_BODY","asset_status":"active"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:p2",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			ProductMode: "wearable",
			Gender:      "男",
			PromptText:  "站姿2",
			MetaJSON:    `{"shot_scale":"FULL_BODY","asset_status":"active"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "pose:p3",
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Slot:        "FULL_BODY",
			ProductMode: "wearable",
			Gender:      "女",
			PromptText:  "闲置站姿3",
			MetaJSON:    `{"shot_scale":"FULL_BODY","asset_status":"active"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:g1_v1",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			ProductMode: "wearable",
			PromptText:  "山野1",
			MetaJSON:    `{"scene_group_id":"g1","view_index":1,"asset_status":"active"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:g1_v2",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			ProductMode: "wearable",
			PromptText:  "山野2",
			MetaJSON:    `{"scene_group_id":"g1","view_index":2,"asset_status":"active"}`,
			Enabled:     true,
		},
		{
			AssetUID:    "env:g2_v1",
			AssetKind:   model.JdVisualAssetKindEnvSheet,
			Slot:        "ENV_CLEAN",
			ProductMode: "wearable",
			PromptText:  "闲置街景1",
			MetaJSON:    `{"scene_group_id":"g2","view_index":1,"asset_status":"active"}`,
			Enabled:     true,
		},
	}
	if _, _, err := st.UpsertJdVisualAssetsBatch(assets); err != nil {
		t.Fatalf("入库测试资产失败: %v", err)
	}

	now := time.Now().Unix()
	oldTs := now - 10*86400
	// 记录 3 篇历史（其中 2 篇在 7 天内，1 篇在 10 天前；含重复 UID 传参验证自动去重）
	if err := st.RecordJdVisualAssetUsageForContent(101, 1, "sku-1", 1, "g1", []string{"env:g1_v1", "env:g1_v1"}, []string{"pose:p1", "pose:p1"}, oldTs); err != nil {
		t.Fatalf("记录 101 失败: %v", err)
	}
	if err := st.RecordJdVisualAssetUsageForContent(102, 1, "sku-1", 2, "g1", []string{"env:g1_v1", "env:g1_v2"}, []string{"pose:p1", "pose:p2"}, now-3600); err != nil {
		t.Fatalf("记录 102 失败: %v", err)
	}
	if err := st.RecordJdVisualAssetUsageForContent(103, 2, "sku-2", 1, "g1", []string{"env:g1_v1"}, []string{"pose:p1"}, now-600); err != nil {
		t.Fatalf("记录 103 失败: %v", err)
	}
	// 幂等覆盖 contentID=103 不应重复叠加
	if err := st.RecordJdVisualAssetUsageForContent(103, 2, "sku-2", 1, "g1", []string{"env:g1_v1"}, []string{"pose:p1"}, now-500); err != nil {
		t.Fatalf("幂等更新 103 失败: %v", err)
	}

	sum, err := st.GetJdVisualAssetUsageSummary(5)
	if err != nil {
		t.Fatalf("汇总使用账本失败: %v", err)
	}
	if sum.AssetCounts["pose:p1"] != 3 || sum.AssetRecent7d["pose:p1"] != 2 {
		t.Fatalf("pose:p1 计数异常: total=%d recent7d=%d", sum.AssetCounts["pose:p1"], sum.AssetRecent7d["pose:p1"])
	}
	if sum.AssetCounts["pose:p2"] != 1 || sum.AssetCounts["env:g1_v1"] != 3 || sum.AssetCounts["env:g1_v2"] != 1 {
		t.Fatalf("其它资产计数异常: %+v", sum.AssetCounts)
	}
	if sum.SceneGroupCounts["g1"] != 3 || sum.SceneGroupRecent7d["g1"] != 2 {
		t.Fatalf("场景组 g1 计数异常: total=%d recent7d=%d", sum.SceneGroupCounts["g1"], sum.SceneGroupRecent7d["g1"])
	}
	if sum.PairCounts["g1|pose:p1"] != 3 || sum.PairCounts["g1|pose:p2"] != 1 {
		t.Fatalf("组合配对计数异常: %+v", sum.PairCounts)
	}
	if len(sum.RecentCooldownGroups) != 1 || sum.RecentCooldownGroups[0] != "g1" {
		t.Fatalf("冷却组异常: %+v", sum.RecentCooldownGroups)
	}

	// 验证 ListJdVisualAssets 与 UsageFilter
	unusedPoses, stats, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindPoseSingle,
		UsageFilter: "unused",
	})
	if err != nil || len(unusedPoses) != 1 || unusedPoses[0].AssetUID != "pose:p3" {
		t.Fatalf("unused 动作筛选异常: items=%+v err=%v", unusedPoses, err)
	}
	if stats.PoseUsedCount != 2 || stats.PoseUnusedCount != 1 || stats.SceneGroupUsedCount != 1 || stats.SceneGroupUnusedCount != 1 {
		t.Fatalf("覆盖率统计异常: %+v", stats)
	}
	hotPoses, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindPoseSingle,
		UsageFilter: "hot",
	})
	if err != nil || len(hotPoses) != 1 || hotPoses[0].AssetUID != "pose:p1" {
		t.Fatalf("hot 动作筛选异常: items=%+v err=%v", hotPoses, err)
	}
	unusedEnvs, _, err := st.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind:        model.JdVisualAssetKindEnvSheet,
		UsageFilter: "unused",
	})
	if err != nil || len(unusedEnvs) != 1 || unusedEnvs[0].AssetUID != "env:g2_v1" {
		t.Fatalf("unused 场景筛选异常: items=%+v err=%v", unusedEnvs, err)
	}
}

func TestJdVisualAssetUsageBackfillFromRecipeMeta(t *testing.T) {
	dataDir := t.TempDir()
	uploadsDir := filepath.Join(dataDir, "uploads")
	postDir := filepath.Join(uploadsDir, "jd", "9001")
	if err := os.MkdirAll(postDir, 0o755); err != nil {
		t.Fatalf("创建测试成片目录失败: %v", err)
	}
	recipe := map[string]any{
		"sku_id":     "88001",
		"slot_index": 2,
		"created_at": time.Now().UnixMilli(),
		"shots_plan": []map[string]any{
			{"scene_group_id": "env-backfill-1", "env_uid": "env:env-backfill-1-01", "pose_uid": "pose:pose-bf-1"},
			{"scene_group_id": "env-backfill-1", "env_uid": "env:env-backfill-1-02", "pose_uid": "pose:pose-bf-2"},
		},
	}
	raw, _ := json.Marshal(recipe)
	if err := os.WriteFile(filepath.Join(postDir, "recipe_meta.json"), raw, 0o644); err != nil {
		t.Fatalf("写入 recipe_meta.json 失败: %v", err)
	}

	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataDir, "backfill.db"),
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	sum, err := st.GetJdVisualAssetUsageSummary(5)
	if err != nil {
		t.Fatalf("读取回填账本失败: %v", err)
	}
	if sum.SceneGroupCounts["env-backfill-1"] != 1 || sum.AssetCounts["pose:pose-bf-1"] != 1 || sum.AssetCounts["env:env-backfill-1-02"] != 1 {
		t.Fatalf("历史 recipe_meta.json 回填结果异常: %+v", sum)
	}
}
