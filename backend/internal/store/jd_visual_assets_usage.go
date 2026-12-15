package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// JdVisualAssetUsageSummary 汇总视觉资产与场景组的持久化使用频次、近 7 日活跃度、冷却队列及组合配对频次。
type JdVisualAssetUsageSummary struct {
	AssetCounts          map[string]int
	AssetRecent7d        map[string]int
	EnvAssetCounts       map[string]int
	PoseAssetCounts      map[string]int
	PoseAssetRecent7d    map[string]int
	AssetLastUsed        map[string]int64
	SceneGroupCounts     map[string]int
	SceneGroupRecent7d   map[string]int
	SceneGroupLastUsed    map[string]int64
	RecentCooldownGroups  []string
	PairCounts            map[string]int
	RecipeCounts          map[string]int
	RecipeRecent7d        map[string]int
	RecipeLastUsed        map[string]int64
	RecentCooldownRecipes []string
}

func newEmptyJdVisualAssetUsageSummary() JdVisualAssetUsageSummary {
	return JdVisualAssetUsageSummary{
		AssetCounts:           make(map[string]int),
		AssetRecent7d:         make(map[string]int),
		EnvAssetCounts:        make(map[string]int),
		PoseAssetCounts:       make(map[string]int),
		PoseAssetRecent7d:     make(map[string]int),
		AssetLastUsed:         make(map[string]int64),
		SceneGroupCounts:      make(map[string]int),
		SceneGroupRecent7d:    make(map[string]int),
		SceneGroupLastUsed:    make(map[string]int64),
		RecentCooldownGroups:  make([]string, 0),
		PairCounts:            make(map[string]int),
		RecipeCounts:          make(map[string]int),
		RecipeRecent7d:        make(map[string]int),
		RecipeLastUsed:        make(map[string]int64),
		RecentCooldownRecipes: make([]string, 0),
	}
}

func normalizeUsageStringSlice(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" || s == "<nil>" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func recordJdVisualAssetUsageInTx(
	tx *txAdapter,
	contentID int64,
	skuPoolID int64,
	skuID string,
	slotIndex int,
	sceneGroupID string,
	envUIDs []string,
	poseUIDs []string,
	usedAt int64,
) error {
	if tx == nil {
		return nil
	}
	cleanGroup := strings.TrimSpace(sceneGroupID)
	if cleanGroup == "<nil>" {
		cleanGroup = ""
	}
	cleanEnvs := normalizeUsageStringSlice(envUIDs)
	cleanPoses := normalizeUsageStringSlice(poseUIDs)
	if cleanGroup == "" && len(cleanEnvs) == 0 && len(cleanPoses) == 0 {
		return nil
	}
	if usedAt <= 0 {
		usedAt = time.Now().Unix()
	} else if usedAt > 1_000_000_000_000 {
		usedAt = usedAt / 1000
	}
	cleanSkuID := strings.TrimSpace(skuID)
	if contentID > 0 {
		if _, err := tx.Exec(`DELETE FROM jd_visual_asset_usage_events WHERE content_id = ?`, contentID); err != nil {
			return err
		}
	}
	const insertSQL = `INSERT INTO jd_visual_asset_usage_events (
		content_id, sku_pool_id, sku_id, slot_index,
		asset_uid, asset_kind, scene_group_id, paired_scene_group_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if cleanGroup != "" {
		if _, err := tx.Exec(
			insertSQL,
			contentID, skuPoolID, cleanSkuID, slotIndex,
			"group:"+cleanGroup, "scene_group", cleanGroup, "", usedAt,
		); err != nil {
			return err
		}
	}
	for _, euid := range cleanEnvs {
		if _, err := tx.Exec(
			insertSQL,
			contentID, skuPoolID, cleanSkuID, slotIndex,
			euid, model.JdVisualAssetKindEnvSheet, cleanGroup, "", usedAt,
		); err != nil {
			return err
		}
	}
	for _, puid := range cleanPoses {
		if _, err := tx.Exec(
			insertSQL,
			contentID, skuPoolID, cleanSkuID, slotIndex,
			puid, model.JdVisualAssetKindPoseSingle, "", cleanGroup, usedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

// RecordJdVisualAssetUsageForContent 幂等记录单篇成片的场景组、空镜视角与动作线稿使用事件。
func (s *Store) RecordJdVisualAssetUsageForContent(
	contentID int64,
	skuPoolID int64,
	skuID string,
	slotIndex int,
	sceneGroupID string,
	envUIDs []string,
	poseUIDs []string,
	usedAt int64,
) error {
	if s == nil || s.db == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = recordJdVisualAssetUsageInTx(tx, contentID, skuPoolID, skuID, slotIndex, sceneGroupID, envUIDs, poseUIDs, usedAt); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.jdUsageBackfillMu.Lock()
	s.jdUsageChecked = true
	s.jdUsageBackfillMu.Unlock()
	s.InvalidateJdVisualAssetStatsCache()
	return nil
}

// RecordJdSceneRecipeUsageForContent 幂等记录单篇成片使用的摄影剧本 (scene_recipe) 使用事件，支撑全局 LFU 与冷却统计。
func (s *Store) RecordJdSceneRecipeUsageForContent(
	contentID int64,
	skuPoolID int64,
	skuID string,
	slotIndex int,
	recipeUID string,
	usedAt int64,
) error {
	if s == nil || s.db == nil {
		return nil
	}
	cleanUID := strings.TrimSpace(recipeUID)
	if cleanUID == "" || cleanUID == "<nil>" {
		return nil
	}
	if !strings.HasPrefix(cleanUID, "recipe:") {
		cleanUID = "recipe:" + cleanUID
	}
	if usedAt <= 0 {
		usedAt = time.Now().Unix()
	} else if usedAt > 1_000_000_000_000 {
		usedAt = usedAt / 1000
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if contentID > 0 {
		if _, err = tx.Exec(`DELETE FROM jd_visual_asset_usage_events WHERE content_id = ?`, contentID); err != nil {
			return err
		}
	}
	const insertSQL = `INSERT INTO jd_visual_asset_usage_events (
		content_id, sku_pool_id, sku_id, slot_index,
		asset_uid, asset_kind, scene_group_id, paired_scene_group_id, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err = tx.Exec(
		insertSQL,
		contentID, skuPoolID, strings.TrimSpace(skuID), slotIndex,
		cleanUID, model.JdVisualAssetKindSceneRecipe, "", "", usedAt,
	); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.jdUsageBackfillMu.Lock()
	s.jdUsageChecked = true
	s.jdUsageBackfillMu.Unlock()
	s.InvalidateJdVisualAssetStatsCache()
	return nil
}

func extractRecipeUsageFromMap(rm map[string]any) (skuID string, slotIndex int, sceneGroupID string, envUIDs, poseUIDs []string, usedAt int64) {
	if len(rm) == 0 {
		return "", 0, "", nil, nil, 0
	}
	if v := strings.TrimSpace(fmt.Sprintf("%v", rm["sku_id"])); v != "" && v != "<nil>" {
		skuID = v
	}
	switch sv := rm["slot_index"].(type) {
	case float64:
		slotIndex = int(sv)
	case int:
		slotIndex = sv
	}
	switch cv := rm["created_at"].(type) {
	case float64:
		usedAt = int64(cv)
	case int64:
		usedAt = cv
	}
	if sel, ok := rm["selected_assets"].(map[string]any); ok {
		if gid := strings.TrimSpace(fmt.Sprintf("%v", sel["scene_group_id"])); gid != "" && gid != "<nil>" {
			sceneGroupID = gid
		}
		if es, ok2 := sel["env_sheet"].(map[string]any); ok2 && sceneGroupID == "" {
			for _, gk := range []string{"scene_group_id", "sceneGroupId"} {
				if gid := strings.TrimSpace(fmt.Sprintf("%v", es[gk])); gid != "" && gid != "<nil>" {
					sceneGroupID = gid
					break
				}
			}
		}
		if rawPuids, ok2 := sel["pose_uids"].([]any); ok2 {
			for _, rp := range rawPuids {
				if p := strings.TrimSpace(fmt.Sprintf("%v", rp)); p != "" && p != "<nil>" {
					poseUIDs = append(poseUIDs, p)
				}
			}
		}
	}
	if rawShots, ok := rm["shots_plan"].([]any); ok {
		for _, rs := range rawShots {
			sm, ok2 := rs.(map[string]any)
			if !ok2 {
				continue
			}
			if sceneGroupID == "" {
				if g := strings.TrimSpace(fmt.Sprintf("%v", sm["scene_group_id"])); g != "" && g != "<nil>" {
					sceneGroupID = g
				}
			}
			for _, ek := range []string{"env_uid", "env_asset_uid"} {
				if eu := strings.TrimSpace(fmt.Sprintf("%v", sm[ek])); eu != "" && eu != "<nil>" {
					envUIDs = append(envUIDs, eu)
					break
				}
			}
			if pu := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"])); pu != "" && pu != "<nil>" {
				poseUIDs = append(poseUIDs, pu)
			}
		}
	}
	if len(envUIDs) == 0 {
		if sel, ok := rm["selected_assets"].(map[string]any); ok {
			if eu := strings.TrimSpace(fmt.Sprintf("%v", sel["env_uid"])); eu != "" && eu != "<nil>" {
				envUIDs = append(envUIDs, eu)
			}
		}
	}
	return skuID, slotIndex, sceneGroupID, normalizeUsageStringSlice(envUIDs), normalizeUsageStringSlice(poseUIDs), usedAt
}

// EnsureJdVisualAssetUsageBackfilled 仅当账本表为空时扫描历史 <DataDir>/jd/*/recipe_meta.json 并幂等回填。
func (s *Store) EnsureJdVisualAssetUsageBackfilled() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.jdUsageBackfillMu.Lock()
	defer s.jdUsageBackfillMu.Unlock()
	if s.jdUsageChecked {
		return nil
	}
	var cnt int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM jd_visual_asset_usage_events`).Scan(&cnt); err != nil {
		return err
	}
	if cnt > 0 {
		s.jdUsageChecked = true
		return nil
	}

	jdRoot := filepath.Join(s.DataDir(), "jd")
	entries, err := os.ReadDir(jdRoot)
	if err != nil {
		s.jdUsageChecked = true
		return nil
	}

	type backfillRow struct {
		contentID    int64
		skuPoolID    int64
		skuID        string
		slotIndex    int
		sceneGroupID string
		envUIDs      []string
		poseUIDs     []string
		usedAt       int64
	}
	contentMeta := make(map[int64]struct {
		skuPoolID int64
		skuID     string
		slotIndex int
		createdAt int64
	})
	if cRows, cErr := s.db.Query(`SELECT id, sku_pool_id, sku_id, slot_index, created_at FROM jd_contents WHERE biz_type = 'graphic'`); cErr == nil {
		for cRows.Next() {
			var cid, spid, cat int64
			var sid string
			var sidx int
			if cRows.Scan(&cid, &spid, &sid, &sidx, &cat) == nil {
				contentMeta[cid] = struct {
					skuPoolID int64
					skuID     string
					slotIndex int
					createdAt int64
				}{skuPoolID: spid, skuID: sid, slotIndex: sidx, createdAt: cat}
			}
		}
		_ = cRows.Close()
	}

	pending := make([]backfillRow, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		cid, pErr := strconv.ParseInt(strings.TrimSpace(ent.Name()), 10, 64)
		if pErr != nil || cid <= 0 {
			continue
		}
		recipePath := filepath.Join(jdRoot, ent.Name(), "recipe_meta.json")
		raw, rErr := os.ReadFile(recipePath)
		if rErr != nil || len(raw) == 0 {
			continue
		}
		var rm map[string]any
		if json.Unmarshal(raw, &rm) != nil {
			continue
		}
		skuID, slotIdx, sgID, envs, poses, usedAt := extractRecipeUsageFromMap(rm)
		if sgID == "" && len(envs) == 0 && len(poses) == 0 {
			continue
		}
		var skuPoolID int64
		if cm, ok := contentMeta[cid]; ok {
			skuPoolID = cm.skuPoolID
			if skuID == "" {
				skuID = cm.skuID
			}
			if slotIdx == 0 {
				slotIdx = cm.slotIndex
			}
			if usedAt <= 0 {
				usedAt = cm.createdAt
			}
		}
		if usedAt <= 0 {
			if st, sErr := os.Stat(recipePath); sErr == nil {
				usedAt = st.ModTime().Unix()
			}
		}
		pending = append(pending, backfillRow{
			contentID:    cid,
			skuPoolID:    skuPoolID,
			skuID:        skuID,
			slotIndex:    slotIdx,
			sceneGroupID: sgID,
			envUIDs:      envs,
			poseUIDs:     poses,
			usedAt:       usedAt,
		})
	}
	if len(pending) == 0 {
		s.jdUsageChecked = true
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	for _, item := range pending {
		if err = recordJdVisualAssetUsageInTx(
			tx, item.contentID, item.skuPoolID, item.skuID, item.slotIndex,
			item.sceneGroupID, item.envUIDs, item.poseUIDs, item.usedAt,
		); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.jdUsageChecked = true
	return nil
}

// GetJdVisualAssetUsageSummary 聚合全部资产与场景组的使用频次、近 7 日活跃度、最近冷却组与组合配对次数。
func (s *Store) GetJdVisualAssetUsageSummary(cooldownPosts int) (JdVisualAssetUsageSummary, error) {
	summary := newEmptyJdVisualAssetUsageSummary()
	if s == nil || s.db == nil {
		return summary, nil
	}
	_ = s.EnsureJdVisualAssetUsageBackfilled()

	rows, err := s.db.Query(
		`SELECT asset_uid, asset_kind, scene_group_id, paired_scene_group_id, created_at
		 FROM jd_visual_asset_usage_events
		 ORDER BY created_at DESC, id DESC`,
	)
	if err != nil {
		return summary, err
	}
	defer rows.Close()

	cutoff7d := time.Now().Unix() - 7*86400
	seenCooldown := make(map[string]struct{})
	seenCooldownRecipe := make(map[string]struct{})
	for rows.Next() {
		var uid, kind, sg, pairedSG string
		var createdAt int64
		if sErr := rows.Scan(&uid, &kind, &sg, &pairedSG, &createdAt); sErr != nil {
			return summary, sErr
		}
		uid = strings.TrimSpace(uid)
		kind = strings.TrimSpace(kind)
		sg = strings.TrimSpace(sg)
		pairedSG = strings.TrimSpace(pairedSG)
		if createdAt > 1_000_000_000_000 {
			createdAt = createdAt / 1000
		}

		if kind == "scene_group" {
			if sg == "" {
				sg = strings.TrimPrefix(uid, "group:")
			}
			if sg != "" {
				summary.SceneGroupCounts[sg]++
				if createdAt >= cutoff7d {
					summary.SceneGroupRecent7d[sg]++
				}
				if createdAt > summary.SceneGroupLastUsed[sg] {
					summary.SceneGroupLastUsed[sg] = createdAt
				}
				if cooldownPosts > 0 && len(summary.RecentCooldownGroups) < cooldownPosts {
					if _, dup := seenCooldown[sg]; !dup {
						seenCooldown[sg] = struct{}{}
						summary.RecentCooldownGroups = append(summary.RecentCooldownGroups, sg)
					}
				}
			}
			continue
		}

		if uid != "" {
			summary.AssetCounts[uid]++
			if createdAt >= cutoff7d {
				summary.AssetRecent7d[uid]++
			}
			if kind == model.JdVisualAssetKindEnvSheet {
				summary.EnvAssetCounts[uid]++
			} else if kind == model.JdVisualAssetKindPoseSingle {
				summary.PoseAssetCounts[uid]++
				if createdAt >= cutoff7d {
					summary.PoseAssetRecent7d[uid]++
				}
			} else if kind == model.JdVisualAssetKindSceneRecipe {
				summary.RecipeCounts[uid]++
				if createdAt >= cutoff7d {
					summary.RecipeRecent7d[uid]++
				}
				if createdAt > summary.RecipeLastUsed[uid] {
					summary.RecipeLastUsed[uid] = createdAt
				}
				if cooldownPosts > 0 && len(summary.RecentCooldownRecipes) < cooldownPosts {
					if _, dup := seenCooldownRecipe[uid]; !dup {
						seenCooldownRecipe[uid] = struct{}{}
						summary.RecentCooldownRecipes = append(summary.RecentCooldownRecipes, uid)
					}
				}
			}
			if createdAt > summary.AssetLastUsed[uid] {
				summary.AssetLastUsed[uid] = createdAt
			}
			if kind == model.JdVisualAssetKindPoseSingle && pairedSG != "" {
				summary.PairCounts[pairedSG+"|"+uid]++
			}
		}
	}
	return summary, nil
}
