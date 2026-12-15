package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// orchestrateJdPostWithSkill 联动「图文Prompt编排」脚本、系统视觉资产库快照与 Go 原生 2×2 线稿拼图，失败或无资产时自动降级回单图 Prompt。
type skuInFlightRecipeEntry struct {
	SceneGroupID     string
	SpaceType        string
	LightingTag      string
	PersonaID        string
	RecipeUID        string
	StyleCluster     string
	SensorPreset     string
	EnvUIDs          []string
	PoseUIDs         []string
	PoseFamilies     []string
	PairKeys         []string
	ReservedAtMillis int64
	ExpiresAt        time.Time
}

func normalizeJdTsToMillis(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < 1_000_000_000_000 {
		return ts * 1000
	}
	return ts
}

var (
	globalStage1SelectMu   sync.Mutex
	skuRecipeLedgerMu      sync.Mutex
	skuInFlightSlotRecipes = make(map[string]skuInFlightRecipeEntry)
)

func extractRecipeEnvGroupAndSpace(rm map[string]any) (string, string, string) {
	var postGroup, postSpace, postLight string
	if sel, ok := rm["selected_assets"].(map[string]any); ok {
		if gid := strings.TrimSpace(fmt.Sprintf("%v", sel["scene_group_id"])); gid != "" && gid != "<nil>" {
			postGroup = gid
		}
		if st := strings.TrimSpace(fmt.Sprintf("%v", sel["space_type"])); st != "" && st != "<nil>" {
			postSpace = strings.ToLower(st)
		}
		if es, ok2 := sel["env_sheet"].(map[string]any); ok2 {
			if postGroup == "" {
				for _, gk := range []string{"scene_group_id", "sceneGroupId"} {
					if gid := strings.TrimSpace(fmt.Sprintf("%v", es[gk])); gid != "" && gid != "<nil>" {
						postGroup = gid
						break
					}
				}
			}
			if postSpace == "" {
				for _, sk := range []string{"space_type", "spaceType"} {
					if st := strings.TrimSpace(fmt.Sprintf("%v", es[sk])); st != "" && st != "<nil>" {
						postSpace = strings.ToLower(st)
						break
					}
				}
			}
			if postLight == "" {
				for _, lk := range []string{"lighting_tag", "lightingTag"} {
					if lt := strings.TrimSpace(fmt.Sprintf("%v", es[lk])); lt != "" && lt != "<nil>" {
						postLight = strings.ToLower(lt)
						break
					}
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
			if postGroup == "" {
				if g := strings.TrimSpace(fmt.Sprintf("%v", sm["scene_group_id"])); g != "" && g != "<nil>" {
					postGroup = g
				}
			}
			if postSpace == "" {
				if st := strings.TrimSpace(fmt.Sprintf("%v", sm["space_type"])); st != "" && st != "<nil>" {
					postSpace = strings.ToLower(st)
				}
			}
			if postLight == "" {
				if lt := strings.TrimSpace(fmt.Sprintf("%v", sm["lighting_tag"])); lt != "" && lt != "<nil>" {
					postLight = strings.ToLower(lt)
				}
			}
		}
	}
	return postGroup, postSpace, postLight
}

func (s *Server) collectSkuRecipeHistory(sku model.JdSkuPoolItem, currentSlot int) map[string]any {
	hist, _ := s.collectSkuRecipeHistoryWithStatus(sku, currentSlot)
	return hist
}

func (s *Server) collectSkuRecipeHistoryWithStatus(sku model.JdSkuPoolItem, currentSlot int) (map[string]any, bool) {
	usedGroupsMap := make(map[string]struct{})
	spaceCounts := make(map[string]int)
	lightCounts := make(map[string]int)
	globalGroupCounts := make(map[string]int)
	globalGroupRecent7d := make(map[string]int)
	recentCooldownGroups := make([]string, 0)
	globalEnvUIDCounts := make(map[string]int)
	globalSpaceCounts := make(map[string]int)
	globalPoseCounts := make(map[string]int)
	globalPoseRecent7d := make(map[string]int)
	globalPairCounts := make(map[string]int)
	globalRecipeCounts := make(map[string]int)
	recentCooldownRecipes := make([]string, 0)
	usedPersonasMap := make(map[string]struct{})
	usedPosesMap := make(map[string]struct{})
	usedRecipesMap := make(map[string]struct{})
	usedStylesMap := make(map[string]struct{})
	usedSensorsMap := make(map[string]struct{})
	inFlightPosesMap := make(map[string]struct{})
	inFlightRecipesMap := make(map[string]struct{})
	familyCounts := make(map[string]int)
	persistedGlobalSlotTs := make(map[string]int64)
	persistedSkuSlotTs := make(map[string]int64)
	slotHasExistingPost := false

	if s != nil && s.store != nil {
		if usageSum, uErr := s.store.GetJdVisualAssetUsageSummary(12); uErr == nil {
			for k, v := range usageSum.SceneGroupCounts {
				globalGroupCounts[k] = v
			}
			for k, v := range usageSum.SceneGroupRecent7d {
				globalGroupRecent7d[k] = v
			}
			recentCooldownGroups = append(recentCooldownGroups, usageSum.RecentCooldownGroups...)
			if len(usageSum.EnvAssetCounts) > 0 || len(usageSum.PoseAssetCounts) > 0 {
				for uid, v := range usageSum.EnvAssetCounts {
					globalEnvUIDCounts[uid] = v
				}
				for uid, v := range usageSum.PoseAssetCounts {
					globalPoseCounts[uid] = v
				}
				for uid, v := range usageSum.PoseAssetRecent7d {
					globalPoseRecent7d[uid] = v
				}
			} else {
				for uid, v := range usageSum.AssetCounts {
					if strings.HasPrefix(uid, "env:") {
						globalEnvUIDCounts[uid] = v
					} else {
						globalPoseCounts[uid] = v
					}
				}
				for uid, v := range usageSum.AssetRecent7d {
					if !strings.HasPrefix(uid, "env:") {
						globalPoseRecent7d[uid] = v
					}
				}
			}
			for pk, v := range usageSum.PairCounts {
				globalPairCounts[pk] = v
			}
			for ruid, v := range usageSum.RecipeCounts {
				globalRecipeCounts[ruid] = v
			}
			recentCooldownRecipes = append(recentCooldownRecipes, usageSum.RecentCooldownRecipes...)
		}

		// 1. 统计全库跨 SKU 场景组、空间地貌与动作线稿全局使用频次（账本已命中时仅补充 spaceCounts 与已落盘槽位时间戳）
		needLegacyGlobalFallback := len(globalGroupCounts) == 0 && len(globalPoseCounts) == 0
		if allItems, allErr := s.store.ListJdContents("graphic", "ALL", "", "ALL", "", 240); allErr == nil {
			for _, it := range allItems {
				if currentSlot > 0 && it.SlotIndex == currentSlot &&
					((sku.ID > 0 && it.SkuPoolID == sku.ID) || (it.SkuPoolID == 0 && strings.TrimSpace(sku.SkuID) != "" && it.SkuID == sku.SkuID)) {
					slotHasExistingPost = true
				}
				itemTsMs := normalizeJdTsToMillis(it.CreatedAt)
				if it.SkuPoolID > 0 && it.SlotIndex > 0 {
					sk := fmt.Sprintf("%d:%d", it.SkuPoolID, it.SlotIndex)
					if itemTsMs > persistedGlobalSlotTs[sk] {
						persistedGlobalSlotTs[sk] = itemTsMs
					}
				}
				recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(it.ID, 10), "recipe_meta.json")
				raw, rErr := os.ReadFile(recipePath)
				if rErr != nil || len(raw) == 0 {
					continue
				}
				var rm map[string]any
				if json.Unmarshal(raw, &rm) != nil {
					continue
				}
				if it.SkuPoolID > 0 && it.SlotIndex > 0 {
					if rc, ok := rm["created_at"].(float64); ok && rc > 0 {
						rmMs := normalizeJdTsToMillis(int64(rc))
						sk := fmt.Sprintf("%d:%d", it.SkuPoolID, it.SlotIndex)
						if rmMs > persistedGlobalSlotTs[sk] {
							persistedGlobalSlotTs[sk] = rmMs
						}
					}
				}
				gGroup, gSpace, _ := extractRecipeEnvGroupAndSpace(rm)
				if gSpace != "" {
					globalSpaceCounts[gSpace]++
				}
				if !needLegacyGlobalFallback {
					continue
				}
				if gGroup != "" {
					globalGroupCounts[gGroup]++
				}
				seenPostPose := make(map[string]struct{}, 4)
				seenPostEnv := make(map[string]struct{}, 4)
				if rawShots, ok := rm["shots_plan"].([]any); ok {
					for _, rs := range rawShots {
						sm, ok2 := rs.(map[string]any)
						if !ok2 {
							continue
						}
						if euid := strings.TrimSpace(fmt.Sprintf("%v", sm["env_uid"])); euid != "" && euid != "<nil>" {
							if _, dup := seenPostEnv[euid]; !dup {
								seenPostEnv[euid] = struct{}{}
								globalEnvUIDCounts[euid]++
							}
						}
						if puid := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"])); puid != "" && puid != "<nil>" {
							if _, dup := seenPostPose[puid]; !dup {
								seenPostPose[puid] = struct{}{}
								globalPoseCounts[puid]++
								if gGroup != "" {
									globalPairCounts[gGroup+"|"+puid]++
								}
							}
						}
					}
				}
				if sel, ok := rm["selected_assets"].(map[string]any); ok {
					if rawPuids, ok2 := sel["pose_uids"].([]any); ok2 {
						for _, rp := range rawPuids {
							if puid := strings.TrimSpace(fmt.Sprintf("%v", rp)); puid != "" && puid != "<nil>" {
								if _, dup := seenPostPose[puid]; !dup {
									seenPostPose[puid] = struct{}{}
									globalPoseCounts[puid]++
									if gGroup != "" {
										globalPairCounts[gGroup+"|"+puid]++
									}
								}
							}
						}
					}
				}
			}
		}
	}

	if s != nil && s.store != nil && (sku.ID > 0 || strings.TrimSpace(sku.SkuID) != "") {
		items, err := s.store.ListJdContents("graphic", "ALL", "", "ALL", strings.TrimSpace(sku.SkuID), 60)
		if err == nil {
			for _, it := range items {
				if sku.ID > 0 && it.SkuPoolID > 0 && it.SkuPoolID != sku.ID {
					continue
				}
				if it.SkuPoolID == 0 && strings.TrimSpace(sku.SkuID) != "" && it.SkuID != sku.SkuID {
					continue
				}
				if currentSlot > 0 && it.SlotIndex == currentSlot {
					// 同槽位重跑/驳回重生成时也把旧稿资产并入排重集，确保新稿换出不同模特/场景/动作
					slotHasExistingPost = true
				}
				recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(it.ID, 10), "recipe_meta.json")
				raw, rErr := os.ReadFile(recipePath)
				if rErr != nil || len(raw) == 0 {
					continue
				}
				var rm map[string]any
				if json.Unmarshal(raw, &rm) != nil {
					continue
				}
				if sku.ID > 0 && it.SlotIndex > 0 {
					sk := fmt.Sprintf("%d:%d", sku.ID, it.SlotIndex)
					tsMs := normalizeJdTsToMillis(it.CreatedAt)
					if rc, ok := rm["created_at"].(float64); ok && rc > 0 {
						if rmMs := normalizeJdTsToMillis(int64(rc)); rmMs > tsMs {
							tsMs = rmMs
						}
					}
					if tsMs > persistedSkuSlotTs[sk] || persistedSkuSlotTs[sk] == 0 {
						persistedSkuSlotTs[sk] = tsMs
					}
				}
				if sel, ok := rm["selected_assets"].(map[string]any); ok {
					if pc, ok2 := sel["persona_card"].(map[string]any); ok2 {
						for _, pk := range []string{"id", "asset_uid"} {
							if pid := strings.TrimSpace(fmt.Sprintf("%v", pc[pk])); pid != "" && pid != "<nil>" {
								usedPersonasMap[pid] = struct{}{}
							}
						}
					}
					if ruid := strings.TrimSpace(fmt.Sprintf("%v", sel["recipe_uid"])); ruid != "" && ruid != "<nil>" {
						usedRecipesMap[ruid] = struct{}{}
					}
					if sc := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", sel["style_cluster"]))); sc != "" && sc != "<nil>" {
						usedStylesMap[sc] = struct{}{}
					}
					if sp := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", sel["sensor_preset"]))); sp != "" && sp != "<nil>" {
						usedSensorsMap[sp] = struct{}{}
					}
				}
				if puid := strings.TrimSpace(fmt.Sprintf("%v", rm["persona_uid"])); puid != "" && puid != "<nil>" {
					usedPersonasMap[puid] = struct{}{}
				}
				if ruid := strings.TrimSpace(fmt.Sprintf("%v", rm["recipe_uid"])); ruid != "" && ruid != "<nil>" {
					usedRecipesMap[ruid] = struct{}{}
				}
				if rawShots, ok := rm["shots_plan"].([]any); ok {
					for _, rs := range rawShots {
						sm, ok2 := rs.(map[string]any)
						if !ok2 {
							continue
						}
						if puid := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"])); puid != "" && puid != "<nil>" {
							usedPosesMap[puid] = struct{}{}
						}
						if pf := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_family"])); pf != "" && pf != "<nil>" {
							familyCounts[strings.ToLower(pf)]++
						}
					}
				}
				postGroup, postSpace, postLight := extractRecipeEnvGroupAndSpace(rm)
				if postGroup != "" {
					usedGroupsMap[postGroup] = struct{}{}
				}
				if postSpace != "" {
					spaceCounts[postSpace]++
				}
				if postLight != "" {
					lightCounts[postLight]++
				}
			}
		}
	}

	// 叠加进程内同 SKU 与跨 SKU 尚未落库但正在并发编排/生成的预约资产
	now := time.Now()
	prefix := fmt.Sprintf("%d:", sku.ID)
	selfKey := fmt.Sprintf("%d:%d", sku.ID, currentSlot)
	skuRecipeLedgerMu.Lock()
	for k, entry := range skuInFlightSlotRecipes {
		if now.After(entry.ExpiresAt) {
			delete(skuInFlightSlotRecipes, k)
			continue
		}
		if k == selfKey {
			continue
		}
		globalAlreadyPersisted := false
		if pTs, ok := persistedGlobalSlotTs[k]; ok && entry.ReservedAtMillis > 0 && pTs >= entry.ReservedAtMillis {
			globalAlreadyPersisted = true
		}
		if !globalAlreadyPersisted {
			if entry.SceneGroupID != "" {
				globalGroupCounts[entry.SceneGroupID]++
				globalGroupRecent7d[entry.SceneGroupID]++
				recentCooldownGroups = append([]string{entry.SceneGroupID}, recentCooldownGroups...)
			}
			if entry.SpaceType != "" {
				globalSpaceCounts[entry.SpaceType]++
			}
			for _, eu := range entry.EnvUIDs {
				if eu != "" {
					globalEnvUIDCounts[eu]++
				}
			}
			for _, pu := range entry.PoseUIDs {
				if pu != "" {
					globalPoseCounts[pu]++
					globalPoseRecent7d[pu]++
					inFlightPosesMap[pu] = struct{}{}
				}
			}
			for _, pk := range entry.PairKeys {
				if pk != "" {
					globalPairCounts[pk]++
				}
			}
			if entry.RecipeUID != "" {
				globalRecipeCounts[entry.RecipeUID]++
				inFlightRecipesMap[entry.RecipeUID] = struct{}{}
				recentCooldownRecipes = append([]string{entry.RecipeUID}, recentCooldownRecipes...)
			}
		}
		skuAlreadyPersisted := false
		if pTs, ok := persistedSkuSlotTs[k]; ok && entry.ReservedAtMillis > 0 && pTs >= entry.ReservedAtMillis {
			skuAlreadyPersisted = true
		}
		if sku.ID <= 0 || !strings.HasPrefix(k, prefix) || skuAlreadyPersisted {
			continue
		}
		if entry.RecipeUID != "" {
			usedRecipesMap[entry.RecipeUID] = struct{}{}
		}
		if entry.StyleCluster != "" {
			usedStylesMap[entry.StyleCluster] = struct{}{}
		}
		if entry.SensorPreset != "" {
			usedSensorsMap[entry.SensorPreset] = struct{}{}
		}
		if entry.SceneGroupID != "" {
			usedGroupsMap[entry.SceneGroupID] = struct{}{}
		}
		if entry.SpaceType != "" {
			spaceCounts[entry.SpaceType]++
		}
		if entry.LightingTag != "" {
			lightCounts[entry.LightingTag]++
		}
		if entry.PersonaID != "" {
			usedPersonasMap[entry.PersonaID] = struct{}{}
		}
		for _, pu := range entry.PoseUIDs {
			if pu != "" {
				usedPosesMap[pu] = struct{}{}
			}
		}
		for _, pf := range entry.PoseFamilies {
			if pf != "" {
				familyCounts[pf]++
			}
		}
	}
	skuRecipeLedgerMu.Unlock()

	groups := make([]string, 0, len(usedGroupsMap))
	for k := range usedGroupsMap {
		groups = append(groups, k)
	}
	sort.Strings(groups)
	personas := make([]string, 0, len(usedPersonasMap))
	for k := range usedPersonasMap {
		personas = append(personas, k)
	}
	sort.Strings(personas)
	poses := make([]string, 0, len(usedPosesMap))
	for k := range usedPosesMap {
		poses = append(poses, k)
	}
	sort.Strings(poses)
	inFlightPoses := make([]string, 0, len(inFlightPosesMap))
	for k := range inFlightPosesMap {
		inFlightPoses = append(inFlightPoses, k)
	}
	sort.Strings(inFlightPoses)
	usedRecipes := make([]string, 0, len(usedRecipesMap))
	for k := range usedRecipesMap {
		usedRecipes = append(usedRecipes, k)
	}
	sort.Strings(usedRecipes)
	inFlightRecipes := make([]string, 0, len(inFlightRecipesMap))
	for k := range inFlightRecipesMap {
		inFlightRecipes = append(inFlightRecipes, k)
	}
	sort.Strings(inFlightRecipes)
	usedStyles := make([]string, 0, len(usedStylesMap))
	for k := range usedStylesMap {
		usedStyles = append(usedStyles, k)
	}
	sort.Strings(usedStyles)
	usedSensors := make([]string, 0, len(usedSensorsMap))
	for k := range usedSensorsMap {
		usedSensors = append(usedSensors, k)
	}
	sort.Strings(usedSensors)

	return map[string]any{
		"used_scene_group_ids":         groups,
		"used_space_type_counts":       spaceCounts,
		"used_lighting_tag_counts":     lightCounts,
		"global_scene_group_counts":    globalGroupCounts,
		"global_scene_group_recent_7d": globalGroupRecent7d,
		"recent_cooldown_scene_groups": recentCooldownGroups,
		"global_env_uid_counts":        globalEnvUIDCounts,
		"global_space_type_counts":     globalSpaceCounts,
		"global_pose_counts":           globalPoseCounts,
		"global_pose_recent_7d":        globalPoseRecent7d,
		"global_pair_counts":           globalPairCounts,
		"used_persona_ids":             personas,
		"used_pose_uids":               poses,
		"in_flight_pose_uids":          inFlightPoses,
		"used_pose_family_counts":      familyCounts,
		"used_recipe_uids":             usedRecipes,
		"in_flight_recipe_uids":        inFlightRecipes,
		"used_style_clusters":          usedStyles,
		"used_sensor_presets":          usedSensors,
		"global_recipe_counts":         globalRecipeCounts,
		"recent_cooldown_recipes":      recentCooldownRecipes,
	}, slotHasExistingPost
}

func reserveSkuRecipeSlotFromRaw(skuID int64, slotIndex int, out *rawPromptOrchestratorStdout) {
	if out == nil || out.Skipped || strings.EqualFold(strings.TrimSpace(out.Status), "SKIPPED") {
		return
	}
	reserveSkuRecipeSlot(skuID, slotIndex, out.Persona, out.ShotsPlan)
	if skuID > 0 && slotIndex > 0 && strings.TrimSpace(out.RecipeUID) != "" {
		key := fmt.Sprintf("%d:%d", skuID, slotIndex)
		skuRecipeLedgerMu.Lock()
		entry := skuInFlightSlotRecipes[key]
		entry.RecipeUID = strings.TrimSpace(out.RecipeUID)
		entry.StyleCluster = strings.ToLower(strings.TrimSpace(out.StyleCluster))
		entry.SensorPreset = strings.ToLower(strings.TrimSpace(out.SensorPreset))
		if entry.ReservedAtMillis == 0 {
			entry.ReservedAtMillis = time.Now().UnixMilli()
		}
		if entry.ExpiresAt.IsZero() {
			entry.ExpiresAt = time.Now().Add(15 * time.Minute)
		}
		skuInFlightSlotRecipes[key] = entry
		skuRecipeLedgerMu.Unlock()
	}
}

func releaseSkuRecipeSlot(skuID int64, slotIndex int) {
	if skuID <= 0 || slotIndex <= 0 {
		return
	}
	key := fmt.Sprintf("%d:%d", skuID, slotIndex)
	skuRecipeLedgerMu.Lock()
	delete(skuInFlightSlotRecipes, key)
	skuRecipeLedgerMu.Unlock()
}

func reserveSkuRecipeSlot(skuID int64, slotIndex int, persona map[string]any, shotsPlan []JdOrchestratorShotPlan) {
	if skuID <= 0 || slotIndex <= 0 {
		return
	}
	var entry skuInFlightRecipeEntry
	entry.ReservedAtMillis = time.Now().UnixMilli()
	entry.ExpiresAt = time.Now().Add(15 * time.Minute)
	if len(persona) > 0 {
		for _, k := range []string{"id", "asset_uid"} {
			if v := strings.TrimSpace(fmt.Sprintf("%v", persona[k])); v != "" && v != "<nil>" {
				entry.PersonaID = v
				break
			}
		}
	}
	seenEnv := make(map[string]struct{}, len(shotsPlan))
	seenPose := make(map[string]struct{}, len(shotsPlan))
	for _, sp := range shotsPlan {
		if entry.SceneGroupID == "" && strings.TrimSpace(sp.SceneGroupID) != "" {
			entry.SceneGroupID = strings.TrimSpace(sp.SceneGroupID)
		}
		if entry.SpaceType == "" && strings.TrimSpace(sp.SpaceType) != "" {
			entry.SpaceType = strings.ToLower(strings.TrimSpace(sp.SpaceType))
		}
		if entry.LightingTag == "" && strings.TrimSpace(sp.LightingTag) != "" {
			entry.LightingTag = strings.ToLower(strings.TrimSpace(sp.LightingTag))
		}
		if euid := strings.TrimSpace(sp.EnvUID); euid != "" {
			if _, ok := seenEnv[euid]; !ok {
				seenEnv[euid] = struct{}{}
				entry.EnvUIDs = append(entry.EnvUIDs, euid)
			}
		}
		if puid := strings.TrimSpace(sp.PoseUID); puid != "" {
			if _, ok := seenPose[puid]; !ok {
				seenPose[puid] = struct{}{}
				entry.PoseUIDs = append(entry.PoseUIDs, puid)
			}
		}
		if strings.TrimSpace(sp.PoseFamily) != "" {
			entry.PoseFamilies = append(entry.PoseFamilies, strings.ToLower(strings.TrimSpace(sp.PoseFamily)))
		}
	}
	if entry.SceneGroupID != "" {
		for _, puid := range entry.PoseUIDs {
			entry.PairKeys = append(entry.PairKeys, entry.SceneGroupID+"|"+puid)
		}
	}
	key := fmt.Sprintf("%d:%d", skuID, slotIndex)
	skuRecipeLedgerMu.Lock()
	skuInFlightSlotRecipes[key] = entry
	skuRecipeLedgerMu.Unlock()
}

func (s *Server) orchestrateJdPostWithSkill(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	mvRaw []byte,
	mvRef string,
	slotIndex int,
	useVisualAssets bool,
	promptSkillID int64,
	mode string,
	envMode string,
	previewOnly bool,
) jdOrchestratorResult {
	return s.orchestrateJdPostWithSkillOpts(ctx, sku, mv, mvRaw, mvRef, slotIndex, useVisualAssets, promptSkillID, mode, envMode, previewOnly, false)
}

type jdExcludedRecipeUIDsCtxKey struct{}

func withJdExcludedRecipeUIDs(ctx context.Context, uids []string) context.Context {
	if len(uids) == 0 {
		return ctx
	}
	copied := append([]string(nil), uids...)
	return context.WithValue(ctx, jdExcludedRecipeUIDsCtxKey{}, copied)
}

func jdExcludedRecipeUIDsFromContext(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	if v, ok := ctx.Value(jdExcludedRecipeUIDsCtxKey{}).([]string); ok && len(v) > 0 {
		return v
	}
	return nil
}

type jdPreferredRecipeUIDCtxKey struct{}

func withJdPreferredRecipeUID(ctx context.Context, uid string) context.Context {
	trimmed := strings.TrimSpace(uid)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, jdPreferredRecipeUIDCtxKey{}, trimmed)
}

func jdPreferredRecipeUIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(jdPreferredRecipeUIDCtxKey{}).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func withJdSlotStrategyOverride(ctx context.Context, strategy string) context.Context {
	s := strings.TrimSpace(strategy)
	if s == "" {
		return ctx
	}
	return context.WithValue(ctx, jdSlotStrategyCtxKey{}, s)
}

func jdSlotStrategyOverrideFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(jdSlotStrategyCtxKey{}).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

type jdSlotStrategyCtxKey struct{}

// orchestrateJdPostWithSkillOpts 支持在多视图 Visual Summary 已就绪时跳过冗余 Stage-2 VLM 调用以节省一次 API 往返。
func (s *Server) orchestrateJdPostWithSkillOpts(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	mvRaw []byte,
	mvRef string,
	slotIndex int,
	useVisualAssets bool,
	promptSkillID int64,
	mode string,
	envMode string,
	previewOnly bool,
	skipStage2WhenMultiviewReady bool,
) jdOrchestratorResult {
	if slotIndex < 1 || slotIndex > 5 {
		slotIndex = 1
	}
	runMode := strings.ToLower(strings.TrimSpace(mode))
	if runMode != "single" {
		runMode = "grid"
	}
	effEnvMode := strings.ToLower(strings.TrimSpace(envMode))
	if effEnvMode != "single" {
		effEnvMode = "multi_angle"
	}

	primaryHex := "#3A424D"
	colorBucket := "dark_tone"
	if len(mvRaw) > 0 {
		primaryHex, colorBucket = sampleJdMultiviewPrimaryColor(mvRaw)
	}
	arch := resolveJdArchetypeBySlot(slotIndex)
	recLoraFallback := buildFallbackRecommendedLora(sku)
	bodyZone := inferJdSkuBodyZone(sku)
	mvLogoFact := sanitizeJdSkuNoiseForPrompt(mv.LogoFact)
	mvMeta := map[string]any{
		"verified_views": mv.VerifiedViews,
		"has_back":       mv.HasBack,
		"has_side":       mv.HasSide,
		"clean_anchor":   mv.LabelMode == "" || mv.LabelMode == "none",
	}
	if mvLogoFact != "" {
		mvMeta["logo_fact"] = mvLogoFact
	}
	if mv.HasVisibleLogo != nil {
		mvMeta["has_visible_logo"] = *mv.HasVisibleLogo
	}

	fallbackResult := func(reason string, sk *model.CenterSkill) jdOrchestratorResult {
		refs := make([]string, 0, 1)
		if mvRef != "" {
			refs = append(refs, mvRef)
		}
		prodMode := "wearable"
		if isJdObjectSku(sku) || bodyZone == "object" {
			prodMode = "object"
		}
		var sid int64
		var sname string
		if sk != nil {
			sid = sk.ID
			sname = sk.Name
		}
		fbPlans, fbSingles := compileJdSingleShotFallbackPrompts(sku, mv, slotIndex, bodyZone)
		gridPrompt := compileJdFourGridPostPrompt(sku, mv, slotIndex)
		return jdOrchestratorResult{
			Input: jdMultimodalFourGridInput{
				Refs:        refs,
				Prompt:      gridPrompt,
				RouteMode:   "fallback-1ref",
				PrimaryHex:  primaryHex,
				ColorBucket: colorBucket,
			},
			Version:          "4.2.1",
			Mode:             runMode,
			EnvMode:          effEnvMode,
			BodyZone:         bodyZone,
			TargetAgeGroup:   "young_adult",
			UsedOrchestrator: false,
			FallbackReason:   reason,
			SkillID:          sid,
			SkillName:        sname,
			ProductMode:      prodMode,
			ArchetypeID:      arch.Code,
			ArchetypeName:    arch.Name,
			OrthogonalDir: map[string]any{
				"slot":  strconv.Itoa(arch.SlotIndex),
				"code":  arch.Code,
				"name":  arch.Name,
				"angle": arch.TitleAngle,
			},
			SampledColor: map[string]any{
				"hex":    primaryHex,
				"bucket": colorBucket,
			},
			ColorRule: map[string]any{
				"bucket":      colorBucket,
				"primary_hex": primaryHex,
			},
			SelectedAssets: map[string]any{
				"poses":          []any{},
				"env_sheet":      nil,
				"pose_uids":      []string{},
				"pose_urls":      []string{},
				"env_uid":        "",
				"env_url":        "",
				"used_pose_grid": false,
				"used_env_sheet": false,
			},
			RecommendedLora: recLoraFallback,
			MultiviewMeta:   mvMeta,
			SinglePrompts:   fbSingles,
			ShotsPlan:       fbPlans,
			RefsCount:       len(refs),
		}
	}

	extraRules, promptSkill, skillErr := s.resolveOrchestratorSkillRules(promptSkillID)
	if skillErr != "" {
		return fallbackResult(skillErr, promptSkill)
	}

	scriptPath := s.findJdPromptOrchestratorScriptPath(promptSkill)
	if scriptPath == "" {
		return fallbackResult("未在磁盘检测到 scripts/prompt_orchestrator.py，已回退内置单图提示词", promptSkill)
	}

	snap, snapPath := s.loadOrRefreshVisualAssetsSnapshot()
	var snapUpdatedAt int64
	if snap != nil {
		snapUpdatedAt = snap.UpdatedAt
	}
	readyFactsSummary := sanitizeJdSkuNoiseForPrompt(mv.Summary)
	hasLogoEvidence := mv.HasVisibleLogo != nil || mvLogoFact != ""
	skuFactsReady := strings.EqualFold(strings.TrimSpace(mv.Status), "ready") &&
		!isGenericJdMultiviewSummary(mv.Summary, sku.SkuName) &&
		hasLogoEvidence
	bypassStage2VLM := skipStage2WhenMultiviewReady && skuFactsReady
	mvLocalPath := s.findCachedJdSkuMultiviewLocalPath(sku.ID, mv.URL)
	if mvLocalPath == "" && !(skipStage2WhenMultiviewReady && bypassStage2VLM) {
		mvLocalPath = s.EnsureJdSkuMultiviewLocal(ctx, sku.ID, mv.URL)
	}
	composeSubDir := fmt.Sprintf("sku_%d_slot_%d", sku.ID, slotIndex)
	composeParentDir := "composed_preview"
	if previewOnly {
		composeParentDir = "composed_preview_tmp"
	}
	composeOutDir := filepath.Join(s.store.JdVisualAssetsDir(), composeParentDir, composeSubDir)

	resolvedGraphicCfg := s.resolveJdGraphicAiConfig()
	effectiveSnapPath := snapPath
	gModeLow := strings.ToLower(strings.TrimSpace(resolvedGraphicCfg.GraphicPipelineMode))
	if (gModeLow == "" || gModeLow == "hybrid_scene_grid" || gModeLow == "hybrid_single" || gModeLow == "recipe_grid") && snap != nil && len(snap.SceneRecipes) > 0 {
		litePath := s.store.JdSceneRecipesSnapshotPath()
		if stInfo, sErr := os.Stat(litePath); sErr == nil && !stInfo.IsDir() && stInfo.Size() > 20 {
			effectiveSnapPath = litePath
		}
	}
	payload := map[string]any{
		"sku_id":            sku.SkuID,
		"sku_name":          sku.SkuName,
		"collected_title":   sku.CollectedTitle,
		"brand":             sku.Brand,
		"cat_l1":            sku.CatL1,
		"cat_l2":            sku.CatL2,
		"cat_l3":            sku.CatL3,
		"props":             sku.Props,
		"multiview_path":    mvLocalPath,
		"multiview_summary": readyFactsSummary,
		"multiview_meta":    mvMeta,
		"slot_index":        slotIndex,
		"mode":              runMode,
		"env_mode":          effEnvMode,
		"pipeline_mode":     resolvedGraphicCfg.GraphicPipelineMode,
		"use_visual_assets": useVisualAssets,
		"assets_index_path": effectiveSnapPath,
		"compose_out_dir":   composeOutDir,
		"extra_skill_rules": extraRules,
	}
	if excl := jdExcludedRecipeUIDsFromContext(ctx); len(excl) > 0 {
		payload["excluded_recipe_uids"] = excl
		payload["regen_nonce"] = int(time.Now().UnixNano()%997) + len(excl)*13 + 1
	}
	if prefUID := jdPreferredRecipeUIDFromContext(ctx); prefUID != "" {
		payload["preferred_recipe_uid"] = prefUID
	}
	if stratOverride := jdSlotStrategyOverrideFromContext(ctx); stratOverride != "" {
		payload["slot_strategy"] = stratOverride
	}
	var skuHistory map[string]any
	var slotHasExistingPost bool
	var out *rawPromptOrchestratorStdout
	var err error
	if !previewOnly {
		// 全局轻量 Stage-1 选配预约互斥锁（仅锁历史读取 -> Python 选景选动作 -> 内存占位，不锁后续 VLM 与生图，根治跨 SKU 并发撞动作）
		globalStage1SelectMu.Lock()
		skuHistory, slotHasExistingPost = s.collectSkuRecipeHistoryWithStatus(sku, slotIndex)
	} else {
		skuHistory, slotHasExistingPost = s.collectSkuRecipeHistoryWithStatus(sku, slotIndex)
	}
	payload["sku_history"] = skuHistory
	if !previewOnly && slotHasExistingPost {
		payload["regen_nonce"] = int(time.Now().UnixNano()%997 + 1)
	}
	if mv.HasVisibleLogo != nil {
		payload["has_visible_logo"] = *mv.HasVisibleLogo
	}
	if mvLogoFact != "" {
		payload["logo_desc"] = mvLogoFact
	}
	if bypassStage2VLM && readyFactsSummary != "" {
		payload["product_visual_facts"] = readyFactsSummary
	}
	if len(mvRaw) > 0 {
		payload["primary_hex"] = primaryHex
		payload["color_bucket"] = colorBucket
	}
	if auditFB := s.buildSkuAuditFeedbackPayload(sku); auditFB != nil {
		payload["audit_feedback"] = auditFB
	}

	out, err = runJdPromptOrchestratorScript(ctx, scriptPath, payload)
	if !previewOnly {
		if err == nil && out != nil {
			reserveSkuRecipeSlotFromRaw(sku.ID, slotIndex, out)
		}
		globalStage1SelectMu.Unlock()
	}
	if err != nil {
		return fallbackResult(err.Error(), promptSkill)
	}
	if len(out.ComposeWarnings) > 0 {
		log.Printf("[jd-orchestrator] sku=%s slot=%d compose_warnings=%v", sku.SkuID, slotIndex, out.ComposeWarnings)
	}
	if !(out.Skipped || strings.EqualFold(strings.TrimSpace(out.Status), "SKIPPED")) {
		out, snap = s.ensureSelectedAssetsLocalAndRecomposeIfNeeded(ctx, scriptPath, payload, out, snap)
		if snap != nil {
			snapUpdatedAt = snap.UpdatedAt
		}
		if len(out.ComposeWarnings) > 0 {
			log.Printf("[jd-orchestrator] sku=%s slot=%d recompose_warnings=%v", sku.SkuID, slotIndex, out.ComposeWarnings)
		}
	}
	if out.Skipped || strings.EqualFold(strings.TrimSpace(out.Status), "SKIPPED") {
		var sid int64
		var sname string
		if promptSkill != nil {
			sid = promptSkill.ID
			sname = promptSkill.Name
		}
		return jdOrchestratorResult{
			Input: jdMultimodalFourGridInput{
				RouteMode:   "skipped",
				PrimaryHex:  primaryHex,
				ColorBucket: colorBucket,
			},
			Version:           firstNonEmptySkillText(strings.TrimSpace(out.Version), "4.2.1"),
			Mode:              runMode,
			EnvMode:           firstNonEmptySkillText(strings.TrimSpace(out.EnvMode), effEnvMode),
			BodyZone:          firstNonEmptySkillText(strings.TrimSpace(out.BodyZone), bodyZone),
			TargetAgeGroup:    strings.TrimSpace(out.TargetAgeGroup),
			SlotStrategy:      strings.TrimSpace(out.SlotStrategy),
			SlotStrategyLabel: strings.TrimSpace(out.SlotStrategyLabel),
			SlotStrategyDesc:  strings.TrimSpace(out.SlotStrategyDesc),
			UsedOrchestrator:  true,
			Skipped:           true,
			SkipReason:        firstNonEmptySkillText(strings.TrimSpace(out.SkipReason), "当前视觉资产库暂无匹配场景或资产，已跳过生图"),
			GarmentProfile:    out.GarmentProfile,
			SkillID:           sid,
			SkillName:         sname,
			ProductMode:       out.ProductMode,
			MultiviewMeta:     mvMeta,
			SinglePrompts:     map[string]string{},
			ShotsPlan:         []JdOrchestratorShotPlan{},
			SelectedAssets:    map[string]any{},
			SnapshotUpdatedAt: snapUpdatedAt,
		}
	}

	fusionLow := strings.ToLower(strings.TrimSpace(out.FusionMode))
	isHybridFusion := fusionLow == "hybrid-grid-3ref" || fusionLow == "hybrid-grid-2ref" || fusionLow == "hybrid-single-3ref" || fusionLow == "hybrid-single-2ref"
	if isHybridFusion && strings.TrimSpace(out.GridPrompt) != "" {
		// 实拍空镜四宫格 + 16:9 人物资产池主力路径（按需校验本地空镜/人物文件，缺失时优先回拉远端 URL 或平滑降级至 recipe-grid-1ref）
		resolveRefPathOrURL := func(localP, remoteU string) string {
			lp := strings.TrimSpace(localP)
			if lp != "" {
				if stInfo, sErr := os.Stat(lp); sErr == nil && !stInfo.IsDir() && stInfo.Size() > 512 {
					return lp
				}
			}
			ru := strings.TrimSpace(remoteU)
			if strings.HasPrefix(ru, "/api/jd/graphic/visual-assets/files/") && s.store != nil {
				rel := strings.TrimPrefix(ru, "/api/jd/graphic/visual-assets/files/")
				cand := filepath.Clean(filepath.Join(s.store.JdVisualAssetsDir(), filepath.FromSlash(rel)))
				if stInfo, sErr := os.Stat(cand); sErr == nil && !stInfo.IsDir() && stInfo.Size() > 512 {
					return cand
				}
			}
			if isHTTPURL(ru) {
				return ru
			}
			return ""
		}

		emptyGridRef := resolveRefPathOrURL(out.SelectedEmptyGridPath, out.SelectedEmptyGridURL)
		personaMap := out.SelectedPersona
		if len(personaMap) == 0 {
			personaMap = out.Persona
		}
		personaUID := strings.TrimSpace(jsonStringField(personaMap, "asset_uid"))
		personaLocalP := strings.TrimSpace(jsonStringField(personaMap, "file_path"))
		personaRemoteU := strings.TrimSpace(jsonStringField(personaMap, "file_url"))
		personaRef := resolveRefPathOrURL(personaLocalP, personaRemoteU)

		needPersona := fusionLow == "hybrid-grid-3ref" || fusionLow == "hybrid-single-3ref"
		canRunHybrid := mvRef != "" && emptyGridRef != "" && (!needPersona || personaRef != "")
		if canRunHybrid {
			refs := make([]string, 0, 3)
			refs = append(refs, mvRef, emptyGridRef)
			if needPersona {
				refs = append(refs, personaRef)
			}
			var sid int64
			var sname string
			if promptSkill != nil {
				sid = promptSkill.ID
				sname = promptSkill.Name
			}
			gridPromptClean := sanitizeJdSafetyPromptTerms(out.GridPrompt)
			repairPrompts := make([]string, 0, len(out.SingleRepairPrompts))
			for _, sp := range out.SingleRepairPrompts {
				repairPrompts = append(repairPrompts, sanitizeJdSafetyPromptTerms(sp))
			}
			singlePromptMap := make(map[string]string, len(repairPrompts))
			for i, sp := range repairPrompts {
				singlePromptMap[strconv.Itoa(i+1)] = sp
			}
			selAssets := out.SelectedAssets
			if selAssets == nil {
				selAssets = map[string]any{}
			}
			selAssets["recipe_uid"] = out.RecipeUID
			selAssets["recipe_id"] = out.RecipeID
			selAssets["recipe_title"] = out.RecipeTitle
			selAssets["style_cluster"] = out.StyleCluster
			selAssets["sensor_preset"] = out.SensorPreset
			selAssets["empty_grid_url"] = out.SelectedEmptyGridURL
			selAssets["empty_panel_urls"] = out.SelectedEmptyPanelURLs
			selAssets["persona_uid"] = personaUID
			if len(personaMap) > 0 {
				selAssets["persona_card"] = personaMap
			}
			effMode := "grid"
			if fusionLow == "hybrid-single-3ref" || fusionLow == "hybrid-single-2ref" {
				effMode = "single"
			}
			return jdOrchestratorResult{
				Input: jdMultimodalFourGridInput{
					Refs:        refs,
					Prompt:      gridPromptClean,
					RouteMode:   fusionLow,
					PrimaryHex:  primaryHex,
					ColorBucket: colorBucket,
				},
				Version:             firstNonEmptySkillText(strings.TrimSpace(out.Version), "9.0.0"),
				Mode:                effMode,
				EnvMode:             "hybrid_scene_grid",
				BodyZone:            firstNonEmptySkillText(strings.TrimSpace(out.BodyZone), bodyZone),
				TargetAgeGroup:      strings.TrimSpace(out.TargetAgeGroup),
				PersonaImagePath:    personaRef,
				UsedOrchestrator:    true,
				ProductVisualFacts:  readyFactsSummary,
				SkillID:             sid,
				SkillName:           sname,
				ProductMode:         firstNonEmptySkillText(strings.TrimSpace(out.ProductMode), "wearable"),
				SampledColor:        map[string]any{"hex": primaryHex, "bucket": colorBucket},
				SelectedAssets:      selAssets,
				RecommendedLora:     out.RecommendedLora,
				MultiviewMeta:       mvMeta,
				SinglePrompts:       singlePromptMap,
				SingleRepairPrompts: repairPrompts,
				ShotsPlan:           out.ShotsPlan,
				EnvSheetPath:        emptyGridRef,
				RefsCount:           len(refs),
				SnapshotUpdatedAt:   snapUpdatedAt,
				RecipeUID:           strings.TrimSpace(out.RecipeUID),
				RecipeID:            strings.TrimSpace(out.RecipeID),
				RecipeTitle:         strings.TrimSpace(out.RecipeTitle),
				StyleCluster:        strings.TrimSpace(out.StyleCluster),
				SensorPreset:        strings.TrimSpace(out.SensorPreset),
				ToneKey:             strings.TrimSpace(out.ToneKey),
				ColorDNA:            out.ColorDNA,
				EmptyGridPath:       emptyGridRef,
				EmptyGridURL:        strings.TrimSpace(out.SelectedEmptyGridURL),
				EmptyPanelPaths:     out.SelectedEmptyPanelPaths,
				EmptyPanelURLs:      out.SelectedEmptyPanelURLs,
				PersonaUID:          personaUID,
				SelectedPersona:     personaMap,
			}
		}
		// 空镜或人物本地/远端文件不可用时优雅降级为纯文本 1Ref，绝不阻断出图
		log.Printf("[jd-orchestrator] hybrid 资产文件暂不可用 (empty=%q persona=%q needPersona=%v)，自动降级 recipe-grid-1ref", emptyGridRef, personaRef, needPersona)
		out.FusionMode = "recipe-grid-1ref"
	}

	if strings.EqualFold(strings.TrimSpace(out.FusionMode), "recipe-grid-1ref") && strings.TrimSpace(out.GridPrompt) != "" {
		// 反商业化自然语言摄影剧本直出路径：0 原图，严格仅传 1 张商品多视图，跳过 Stage-2 VLM 与线稿重排
		refs := make([]string, 0, 1)
		if mvRef != "" {
			refs = append(refs, mvRef)
		}
		var sid int64
		var sname string
		if promptSkill != nil {
			sid = promptSkill.ID
			sname = promptSkill.Name
		}
		gridPromptClean := sanitizeJdSafetyPromptTerms(out.GridPrompt)
		selAssets := out.SelectedAssets
		if selAssets == nil {
			selAssets = map[string]any{}
		}
		selAssets["recipe_uid"] = out.RecipeUID
		selAssets["recipe_id"] = out.RecipeID
		selAssets["recipe_title"] = out.RecipeTitle
		selAssets["style_cluster"] = out.StyleCluster
		selAssets["sensor_preset"] = out.SensorPreset
		if len(out.MicroVariantApplied) > 0 {
			selAssets["micro_variant_applied"] = out.MicroVariantApplied
		}
		return jdOrchestratorResult{
			Input: jdMultimodalFourGridInput{
				Refs:        refs,
				Prompt:      gridPromptClean,
				RouteMode:   "recipe-grid-1ref",
				PrimaryHex:  primaryHex,
				ColorBucket: colorBucket,
			},
			Version:             firstNonEmptySkillText(strings.TrimSpace(out.Version), "8.0.0"),
			Mode:                "grid",
			EnvMode:             "recipe_grid",
			BodyZone:            firstNonEmptySkillText(strings.TrimSpace(out.BodyZone), bodyZone),
			TargetAgeGroup:      strings.TrimSpace(out.TargetAgeGroup),
			UsedOrchestrator:    true,
			ProductVisualFacts:  readyFactsSummary,
			SkillID:             sid,
			SkillName:           sname,
			ProductMode:         firstNonEmptySkillText(strings.TrimSpace(out.ProductMode), "wearable"),
			SampledColor:        map[string]any{"hex": primaryHex, "bucket": colorBucket},
			SelectedAssets:      selAssets,
			RecommendedLora:     out.RecommendedLora,
			MultiviewMeta:       mvMeta,
			SinglePrompts:       map[string]string{},
			ShotsPlan:           out.ShotsPlan,
			RefsCount:           len(refs),
			SnapshotUpdatedAt:   snapUpdatedAt,
			RecipeUID:           strings.TrimSpace(out.RecipeUID),
			RecipeID:            strings.TrimSpace(out.RecipeID),
			RecipeTitle:         strings.TrimSpace(out.RecipeTitle),
			StyleCluster:        strings.TrimSpace(out.StyleCluster),
			SensorPreset:        strings.TrimSpace(out.SensorPreset),
			ToneKey:             strings.TrimSpace(out.ToneKey),
			ColorDNA:            out.ColorDNA,
			MicroVariantApplied: out.MicroVariantApplied,
		}
	}

	if strings.TrimSpace(out.BodyZone) != "" {
		bodyZone = strings.TrimSpace(out.BodyZone)
	}
	version := strings.TrimSpace(out.Version)
	if version == "" {
		version = "4.2.1"
	}

	// 读取编排器测色结果（若 Go 已采集 mvRaw 也可协同保持一致）
	if hx, ok := out.SampledColor["hex"].(string); ok && strings.TrimSpace(hx) != "" {
		primaryHex = strings.TrimSpace(hx)
	}
	if bk, ok := out.SampledColor["bucket"].(string); ok && strings.TrimSpace(bk) != "" {
		colorBucket = strings.TrimSpace(bk)
	}

	camPayload := out.CameraRule
	if len(camPayload) == 0 {
		camPayload = out.CameraLighting
	}
	if len(camPayload) == 0 {
		if rawCam, ok := out.SelectedAssets["camera_rule"].(map[string]any); ok {
			camPayload = rawCam
		} else if rawCam, ok := out.SelectedAssets["camera_card"].(map[string]any); ok {
			camPayload = rawCam
		}
	}
	lightingPayload := out.LightingRule
	if len(lightingPayload) == 0 {
		if rawLight, ok := out.SelectedAssets["lighting_rule"].(map[string]any); ok {
			lightingPayload = rawLight
		}
	}

	colorRule := expandColorRuleForBodyZone(out.ColorHarmonyRule, bodyZone, colorBucket, primaryHex)
	enrichedSel := enrichSelectedAssetsFromSnapshot(out.SelectedAssets, snap, out.Persona, camPayload, lightingPayload, colorRule, colorBucket, out.ProductMode)
	if cc, ok := enrichedSel["color_card"].(map[string]any); ok {
		if furl := jsonStringField(cc, "fileUrl"); furl != "" {
			colorRule["fileUrl"] = furl
			colorRule["file_url"] = furl
		}
		if title := jsonStringField(cc, "title"); title != "" && jsonStringField(colorRule, "title") == "" {
			colorRule["title"] = title
		}
	}

	isPromptOnlyPersona := func(m map[string]any) bool {
		if len(m) == 0 {
			return false
		}
		if po, ok := m["prompt_only"].(bool); ok && po {
			return true
		}
		for _, k := range []string{"asset_uid", "assetUid", "id"} {
			if strings.HasPrefix(strings.ToUpper(jsonStringField(m, k)), "PERSONA-DYN-") ||
				strings.HasPrefix(strings.ToUpper(jsonStringField(m, k)), "PERSONA:PERSONA-DYN-") {
				return true
			}
		}
		return false
	}
	personaImgPath := strings.TrimSpace(out.PersonaImagePath)
	if isPromptOnlyPersona(out.Persona) {
		personaImgPath = ""
	}
	if personaImgPath == "" && !isPromptOnlyPersona(out.Persona) {
		if pc, ok := enrichedSel["persona_card"].(map[string]any); ok && !isPromptOnlyPersona(pc) {
			personaImgPath = strings.TrimSpace(jsonStringField(pc, "file_path"))
		}
	}
	if personaImgPath != "" {
		if st, sErr := os.Stat(personaImgPath); sErr != nil || st.IsDir() {
			personaImgPath = ""
		}
	}

	poseByUID := make(map[string]model.JdVisualAssetSnapshotPose)
	envByUID := make(map[string]model.JdVisualAssetSnapshotEnv)
	if snap != nil {
		for _, p := range snap.Poses {
			poseByUID[p.AssetUID] = p
		}
		for _, e := range snap.EnvSheets {
			envByUID[e.AssetUID] = e
		}
	}

	singlePrompts := make(map[string]string, len(out.SinglePrompts)+4)
	for k, v := range out.SinglePrompts {
		singlePrompts[k] = v
	}

	shotsPlan := make([]JdOrchestratorShotPlan, 0, 4)
	if len(out.ShotsPlan) > 0 {
		for idx, sp := range out.ShotsPlan {
			if sp.ShotIndex <= 0 {
				sp.ShotIndex = idx + 1
			}
			if sp.BodyZone == "" {
				sp.BodyZone = bodyZone
			}
			if p, ok := poseByUID[sp.PoseUID]; ok {
				if sp.PosePath == "" {
					sp.PosePath = p.FilePath
				}
				if sp.PoseURL == "" {
					sp.PoseURL = p.FileURL
				}
			}
			if sp.PosePath == "" && strings.TrimSpace(sp.PoseUID) != "" && idx < len(out.PosePaths) {
				sp.PosePath = out.PosePaths[idx]
			}
			envAllowed := sp.UseEnvRef == nil || *sp.UseEnvRef
			if !envAllowed {
				sp.EnvUID = ""
				sp.EnvPath = ""
				sp.EnvURL = ""
				sp.ZoomedEnvPath = ""
				sp.ZoomedEnvURL = ""
			} else {
				if sp.EnvUID == "" {
					sp.EnvUID, _ = enrichedSel["env_uid"].(string)
				}
				if e, ok := envByUID[strings.TrimSpace(sp.EnvUID)]; ok {
					if sp.EnvPath == "" {
						sp.EnvPath = e.FilePath
					}
					if sp.EnvURL == "" {
						sp.EnvURL = e.FileURL
					}
					if strings.TrimSpace(sp.EnvTitle) == "" {
						sp.EnvTitle = cleanJdEnvTitle(e.Title)
					}
					if sp.SceneGroupID == "" {
						sp.SceneGroupID = e.SceneGroupID
					}
					if sp.ViewIndex <= 0 {
						sp.ViewIndex = e.ViewIndex
					}
					if sp.LightingTag == "" {
						sp.LightingTag = e.LightingTag
					}
					if sp.EnvVariant == "" {
						sp.EnvVariant = e.EnvVariant
					}
				}
				if strings.TrimSpace(sp.EnvTitle) != "" {
					sp.EnvTitle = cleanJdEnvTitle(sp.EnvTitle)
				}
				if sp.EnvPath == "" {
					sp.EnvPath = strings.TrimSpace(out.EnvSheetPath)
				}
				if sp.EnvURL == "" {
					sp.EnvURL, _ = enrichedSel["env_url"].(string)
				}
			}
			if len(sp.CameraRule) == 0 && len(camPayload) > 0 {
				sp.CameraRule = camPayload
			}
			if len(sp.LightingRule) == 0 && len(lightingPayload) > 0 {
				sp.LightingRule = lightingPayload
			}
			shotKey := fmt.Sprintf("shot_%d", sp.ShotIndex)
			if strings.TrimSpace(sp.Prompt) == "" {
				sp.Prompt = singlePrompts[shotKey]
			} else if strings.TrimSpace(singlePrompts[shotKey]) == "" {
				singlePrompts[shotKey] = sp.Prompt
			}
			shotsPlan = append(shotsPlan, sp)
		}
	} else if len(singlePrompts) > 0 {
		// 兼容 v2.2 single_prompts 结构，自动组装 4 镜头 shots_plan
		orderedKeys := make([]string, 0, len(singlePrompts))
		for k := range singlePrompts {
			orderedKeys = append(orderedKeys, k)
		}
		// 若为 shot_1..shot_4 直接按序取，否则按 key 排序
		if _, ok := singlePrompts["shot_1"]; ok {
			orderedKeys = []string{"shot_1", "shot_2", "shot_3", "shot_4"}
		} else {
			// v2.2 key 如 "P1 封面视角", "P2 ...", "P3 ...", "P4 ..."
			// sort 保证 P1..P4 确定性顺序
			for i := 0; i < len(orderedKeys); i++ {
				for j := i + 1; j < len(orderedKeys); j++ {
					if orderedKeys[j] < orderedKeys[i] {
						orderedKeys[i], orderedKeys[j] = orderedKeys[j], orderedKeys[i]
					}
				}
			}
		}
		var enrichedPoses []map[string]any
		if pRaw, ok := enrichedSel["poses"].([]map[string]any); ok {
			enrichedPoses = pRaw
		}
		for idx, k := range orderedKeys {
			pTxt := strings.TrimSpace(singlePrompts[k])
			if pTxt == "" {
				continue
			}
			sp := JdOrchestratorShotPlan{
				ShotIndex:         idx + 1,
				ShotLabel:         k,
				BodyZone:          bodyZone,
				IncludePersonaRef: out.ProductMode != "object",
				Prompt:            pTxt,
			}
			if idx < len(out.PosePaths) {
				sp.PosePath = out.PosePaths[idx]
			}
			if idx < len(enrichedPoses) {
				ep := enrichedPoses[idx]
				sp.PoseUID, _ = ep["assetUid"].(string)
				sp.PoseURL, _ = ep["fileUrl"].(string)
				sp.ShotScale, _ = ep["shotScale"].(string)
			}
			if sp.ShotScale == "" {
				sp.ShotScale = "FULL_BODY"
			}
			shotKey := fmt.Sprintf("shot_%d", idx+1)
			if _, exists := singlePrompts[shotKey]; !exists {
				singlePrompts[shotKey] = pTxt
			}
			shotsPlan = append(shotsPlan, sp)
		}
	} else if runMode == "single" {
		fbPlans, fbSingles := compileJdSingleShotFallbackPrompts(sku, mv, slotIndex, bodyZone)
		shotsPlan = fbPlans
		for k, v := range fbSingles {
			singlePrompts[k] = v
		}
	}

	hasPerShotPose := false
	hasPerShotEnv := false
	anyEnvAllowed := false
	for idx := range shotsPlan {
		poseAllowed := shotsPlan[idx].UsePoseRef == nil || *shotsPlan[idx].UsePoseRef
		if poseAllowed && strings.TrimSpace(shotsPlan[idx].PosePath) != "" {
			hasPerShotPose = true
		}
		envAllowed := shotsPlan[idx].UseEnvRef == nil || *shotsPlan[idx].UseEnvRef
		if envAllowed {
			anyEnvAllowed = true
			if strings.TrimSpace(shotsPlan[idx].EnvPath) != "" {
				hasPerShotEnv = true
			}
		}
	}
	if len(shotsPlan) == 0 {
		anyEnvAllowed = strings.TrimSpace(out.SlotStrategy) != "model_freeform"
	}
	usedPose := useVisualAssets && (len(out.PosePaths) >= 4 || hasPerShotPose)
	usedEnv := useVisualAssets && anyEnvAllowed && (strings.TrimSpace(out.EnvSheetPath) != "" || hasPerShotEnv)
	hasPersonaRef := useVisualAssets && personaImgPath != "" && out.ProductMode != "object" && strings.TrimSpace(out.SlotStrategy) != "faceless_detail_showcase"

	if len(shotsPlan) > 0 {
		envGroupViews, envList := buildSelectedEnvViewsFromShots(shotsPlan, envByUID)
		if len(envGroupViews) > 0 {
			enrichedSel["env_group_views"] = envGroupViews
		}
		if len(envList) > 0 {
			enrichedSel["env_sheets"] = envList
		}
	}

	// 对齐每个单镜头计划中的 ref_roles 与实传 shotRefs 下标
	recomputeShotRefRoles := func() {
		for idx := range shotsPlan {
			roles := []string{"multiview"}
			originRoles := []string{"multiview"}
			anchorRoles := []string{"multiview"}
			if useVisualAssets {
				if out.ProductMode != "object" && shotsPlan[idx].IncludePersonaRef {
					anchorRoles = append(anchorRoles, "persona")
					if hasPersonaRef {
						roles = append(roles, "persona")
					}
				}
				poseAllowed := shotsPlan[idx].UsePoseRef == nil || *shotsPlan[idx].UsePoseRef
				if !poseAllowed {
					shotsPlan[idx].PoseUID = ""
					shotsPlan[idx].PosePath = ""
					shotsPlan[idx].PoseURL = ""
					shotsPlan[idx].RecomposedPosePath = ""
				} else {
					posePath := strings.TrimSpace(shotsPlan[idx].PosePath)
					if posePath == "" && strings.TrimSpace(shotsPlan[idx].PoseUID) != "" && idx < len(out.PosePaths) {
						posePath = strings.TrimSpace(out.PosePaths[idx])
					}
					if posePath != "" {
						roles = append(roles, "pose")
						originRoles = append(originRoles, "pose")
						anchorRoles = append(anchorRoles, "pose")
					}
				}
			}
			envAllowed := shotsPlan[idx].UseEnvRef == nil || *shotsPlan[idx].UseEnvRef
			if !envAllowed {
				shotsPlan[idx].EnvUID = ""
				shotsPlan[idx].EnvPath = ""
				shotsPlan[idx].EnvURL = ""
				shotsPlan[idx].ZoomedEnvPath = ""
				shotsPlan[idx].ZoomedEnvURL = ""
			} else {
				shotEnv := strings.TrimSpace(shotsPlan[idx].EnvPath)
				if useVisualAssets && (shotEnv != "" || strings.TrimSpace(out.EnvSheetPath) != "") {
					roles = append(roles, "env")
					originRoles = append(originRoles, "env")
					anchorRoles = append(anchorRoles, "env")
				}
			}
			shotsPlan[idx].RefRoles = roles
			// 统一将残留旧占位符归一化为 @图N 并裁剪越界引用
			shotsPlan[idx].Prompt = sanitizeAndAlignShotPromptRefs(shotsPlan[idx].Prompt, roles)
			if strings.TrimSpace(shotsPlan[idx].LiveOriginPrompt) != "" {
				shotsPlan[idx].LiveOriginPrompt = sanitizeAndAlignShotPromptRefs(shotsPlan[idx].LiveOriginPrompt, originRoles)
			}
			if strings.TrimSpace(shotsPlan[idx].LiveAnchorPrompt) != "" {
				shotsPlan[idx].LiveAnchorPrompt = sanitizeAndAlignShotPromptRefs(shotsPlan[idx].LiveAnchorPrompt, anchorRoles)
			}
			singlePrompts[fmt.Sprintf("shot_%d", shotsPlan[idx].ShotIndex)] = shotsPlan[idx].Prompt
			anchorKey := fmt.Sprintf("shot_%d_shot1_anchor", shotsPlan[idx].ShotIndex)
			if anchorPrompt := strings.TrimSpace(singlePrompts[anchorKey]); anchorPrompt != "" {
				singlePrompts[anchorKey] = sanitizeAndAlignShotPromptRefs(anchorPrompt, roles)
			}
		}
	}
	recomputeShotRefRoles()
	populateJdShotComposedPreviewURLs(shotsPlan, s.store.JdVisualAssetsDir())

	var cachedEnvFacts string
	var cachedDisallowSeated bool
	if len(shotsPlan) > 0 {
		if e, ok := envByUID[strings.TrimSpace(shotsPlan[0].EnvUID)]; ok {
			cachedEnvFacts = strings.TrimSpace(e.EnvVisualFacts)
			cachedDisallowSeated = e.DisallowSeated != nil && *e.DisallowSeated
		}
	}

	var (
		vlmSkipped     bool
		vlmSkipReason  string
		multimodalUsed bool
		promptGenModel string
		prodFacts      string
		envFacts       string
	)
	runDeterministicReorchestrate := func(
		pFacts, eFacts, selEnvUID string,
		hasLogo *bool,
		logoDesc string,
		disallowSeated bool,
		keepGaze bool,
		keepAction bool,
	) {
		if pFacts == "" && eFacts == "" && selEnvUID == "" && !disallowSeated && hasLogo == nil && logoDesc == "" {
			return
		}
		rePayload := make(map[string]any, len(payload)+6)
		for pk, pv := range payload {
			rePayload[pk] = pv
		}
		if pFacts != "" {
			rePayload["product_visual_facts"] = pFacts
		}
		if eFacts != "" {
			rePayload["env_visual_facts"] = eFacts
		}
		if hasLogo != nil {
			rePayload["has_visible_logo"] = *hasLogo
		}
		if strings.TrimSpace(logoDesc) != "" {
			rePayload["logo_desc"] = strings.TrimSpace(logoDesc)
		}
		hasLockedEnvs := false
		if disallowSeated {
			rePayload["disallow_seated"] = true
		} else if selEnvUID == "" && len(shotsPlan) > 0 {
			lockedPoses := make([]string, 0, len(shotsPlan))
			lockedPoseSlots := make([]string, len(shotsPlan))
			lockedEnvs := make([]string, 0, len(shotsPlan))
			for i, sp := range shotsPlan {
				pu := strings.TrimSpace(sp.PoseUID)
				if sp.UsePoseRef != nil && !*sp.UsePoseRef {
					pu = ""
				}
				lockedPoseSlots[i] = pu
				if pu != "" {
					lockedPoses = append(lockedPoses, pu)
				}
				if eu := strings.TrimSpace(sp.EnvUID); eu != "" {
					lockedEnvs = append(lockedEnvs, eu)
				}
			}
			rePayload["locked_pose_slots"] = lockedPoseSlots
			if len(lockedPoses) == len(shotsPlan) {
				rePayload["locked_pose_uids"] = lockedPoses
			}
			if len(lockedEnvs) == len(shotsPlan) {
				rePayload["locked_env_uids"] = lockedEnvs
				hasLockedEnvs = true
			}
		}
		// 仅在未完整锁定 4 槽位 EnvUID 时回落传 override_env_uid，避免单场景锚点覆盖 4 镜头各自精确顺序
		if !hasLockedEnvs {
			if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].EnvUID) != "" {
				rePayload["override_env_uid"] = strings.TrimSpace(shotsPlan[0].EnvUID)
			} else if selEnvUID != "" {
				rePayload["override_env_uid"] = selEnvUID
			}
		}
		var reOut *rawPromptOrchestratorStdout
		var reErr error
		if !previewOnly && (disallowSeated || selEnvUID != "") {
			globalStage1SelectMu.Lock()
			rePayload["sku_history"], _ = s.collectSkuRecipeHistoryWithStatus(sku, slotIndex)
			reOut, reErr = runJdPromptOrchestratorScript(ctx, scriptPath, rePayload)
			if reErr == nil && reOut != nil && !reOut.Skipped && len(reOut.ShotsPlan) > 0 {
				reserveSkuRecipeSlotFromRaw(sku.ID, slotIndex, reOut)
			}
			globalStage1SelectMu.Unlock()
		} else {
			reOut, reErr = runJdPromptOrchestratorScript(ctx, scriptPath, rePayload)
		}
		if reErr == nil && reOut != nil && !reOut.Skipped && len(reOut.ShotsPlan) > 0 {
			if disallowSeated {
				reOut, snap = s.ensureSelectedAssetsLocalAndRecomposeIfNeeded(ctx, scriptPath, rePayload, reOut, snap)
				if snap != nil {
					snapUpdatedAt = snap.UpdatedAt
					poseByUID = make(map[string]model.JdVisualAssetSnapshotPose, len(snap.Poses))
					for _, p := range snap.Poses {
						poseByUID[p.AssetUID] = p
					}
					envByUID = make(map[string]model.JdVisualAssetSnapshotEnv, len(snap.EnvSheets))
					for _, e := range snap.EnvSheets {
						envByUID[e.AssetUID] = e
					}
				}
			}
			out.PosePaths = reOut.PosePaths
			out.EnvSheetPath = reOut.EnvSheetPath
			if strings.TrimSpace(reOut.GridPrompt) != "" {
				out.GridPrompt = reOut.GridPrompt
			}
			if len(reOut.SinglePrompts) > 0 {
				for rk, rv := range reOut.SinglePrompts {
					singlePrompts[rk] = rv
				}
			}
			for i := range shotsPlan {
				if i < len(reOut.ShotsPlan) {
					rsp := reOut.ShotsPlan[i]
					prevPoseUID := strings.TrimSpace(shotsPlan[i].PoseUID)
					savedGaze := shotsPlan[i].HeadAndGaze
					savedAct := shotsPlan[i].ActionAndHands
					if rsp.ShotIndex <= 0 {
						rsp.ShotIndex = i + 1
					}
					if rsp.BodyZone == "" {
						rsp.BodyZone = bodyZone
					}
					if p, ok := poseByUID[rsp.PoseUID]; ok {
						if rsp.PosePath == "" {
							rsp.PosePath = p.FilePath
						}
						if rsp.PoseURL == "" {
							rsp.PoseURL = p.FileURL
						}
					}
					if e, ok := envByUID[strings.TrimSpace(rsp.EnvUID)]; ok {
						if rsp.EnvPath == "" {
							rsp.EnvPath = e.FilePath
						}
						if rsp.EnvURL == "" {
							rsp.EnvURL = e.FileURL
						}
						if strings.TrimSpace(rsp.EnvTitle) == "" {
							rsp.EnvTitle = cleanJdEnvTitle(e.Title)
						}
					}
					if len(rsp.CameraRule) == 0 && len(camPayload) > 0 {
						rsp.CameraRule = camPayload
					}
					if len(rsp.LightingRule) == 0 && len(lightingPayload) > 0 {
						rsp.LightingRule = lightingPayload
					}
					samePose := prevPoseUID != "" && strings.TrimSpace(rsp.PoseUID) == prevPoseUID
					if samePose && keepGaze && savedGaze != "" {
						rsp.HeadAndGaze = savedGaze
					}
					if samePose && keepAction && savedAct != "" {
						rsp.ActionAndHands = savedAct
					}
					shotsPlan[i] = rsp
				}
			}
			envGroupViews, envList := buildSelectedEnvViewsFromShots(shotsPlan, envByUID)
			if len(envGroupViews) > 0 {
				enrichedSel["env_group_views"] = envGroupViews
			}
			if len(envList) > 0 {
				enrichedSel["env_sheets"] = envList
			}
			if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].EnvUID) != "" {
				enrichedSel["env_uid"] = shotsPlan[0].EnvUID
				enrichedSel["env_url"] = shotsPlan[0].EnvURL
			}
			if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].SceneGroupID) != "" {
				enrichedSel["scene_group_id"] = shotsPlan[0].SceneGroupID
			}
			if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].SpaceType) != "" {
				enrichedSel["space_type"] = shotsPlan[0].SpaceType
			}
			rePoseUIDs := make([]string, 0, len(shotsPlan))
			rePoseURLs := make([]string, 0, len(shotsPlan))
			rePosesList := make([]map[string]any, 0, len(shotsPlan))
			for _, spItem := range shotsPlan {
				if strings.TrimSpace(spItem.PoseUID) == "" {
					continue
				}
				rePoseUIDs = append(rePoseUIDs, spItem.PoseUID)
				rePoseURLs = append(rePoseURLs, spItem.PoseURL)
				if p, ok := poseByUID[spItem.PoseUID]; ok {
					rePosesList = append(rePosesList, map[string]any{
						"assetUid":         p.AssetUID,
						"title":            p.Title,
						"slot":             p.Slot,
						"bodyZone":         p.BodyZone,
						"body_zone":        p.BodyZone,
						"shotScale":        p.ShotScale,
						"shot_scale":       p.ShotScale,
						"gender":           p.Gender,
						"ageGroup":         p.AgeGroup,
						"age_group":        p.AgeGroup,
						"hasBackPose":      p.HasBackPose,
						"headDirection":    p.HeadDirection,
						"head_direction":   p.HeadDirection,
						"sceneTags":        p.SceneTags,
						"scene_tags":       p.SceneTags,
						"action_prompt_cn": p.ActionPromptCN,
						"fileUrl":          p.FileURL,
						"file_url":         p.FileURL,
					})
				}
			}
			enrichedSel["pose_uids"] = rePoseUIDs
			enrichedSel["pose_urls"] = rePoseURLs
			enrichedSel["poses"] = rePosesList
			if !previewOnly {
				reserveSkuRecipeSlot(sku.ID, slotIndex, out.Persona, shotsPlan)
			}
		}
		recomputeShotRefRoles()
		populateJdShotComposedPreviewURLs(shotsPlan, s.store.JdVisualAssetsDir())
	}

	noEnvAssets := (!usedEnv) || (len(envByUID) == 0 && len(out.CandidateEnvs) == 0 && strings.TrimSpace(out.EnvSheetPath) == "")
	if bypassStage2VLM {
		prodFacts = readyFactsSummary
		envFacts = cachedEnvFacts
	} else if (runMode == "single" || runMode == "grid") && useVisualAssets && len(shotsPlan) > 0 && skuFactsReady && (cachedEnvFacts != "" || noEnvAssets) {
		// 商品外观摘要与空镜真值已就绪（或视觉资产库暂无空镜/槽位策略无需空镜参考）时，直接本地确定性重排免调 Stage-2 VLM
		multimodalUsed = true
		if noEnvAssets {
			promptGenModel = "cached-multiview-facts"
		} else {
			promptGenModel = "cached-stage2-facts"
		}
		prodFacts = readyFactsSummary
		envFacts = cachedEnvFacts
		runDeterministicReorchestrate(
			prodFacts, envFacts, "", mv.HasVisibleLogo, mvLogoFact, cachedDisallowSeated, false, false,
		)
	} else if (runMode == "single" || runMode == "grid") && useVisualAssets && len(shotsPlan) > 0 {
		stage2, qCode, qErr := s.runStage2VlmPromptReintegration(
			ctx, sku, mv, mvRaw, mvRef, mvLocalPath, snap, promptSkill,
			out, effEnvMode, slotIndex, bodyZone, personaImgPath,
			&shotsPlan, singlePrompts, enrichedSel,
		)
		if qCode != 0 {
			errMsg := ""
			if qErr != nil {
				errMsg = qErr.Error()
			}
			return jdOrchestratorResult{
				QuotaStatusCode: qCode,
				QuotaError:      errMsg,
			}
		}
		if stage2 != nil {
			multimodalUsed = stage2.MultimodalUsed
			promptGenModel = stage2.PromptGenModel
			prodFacts = sanitizeJdSkuNoiseForPrompt(stage2.ProductVisualFacts)
			envFacts = stage2.EnvVisualFacts
			if stage2.Skipped {
				vlmSkipped = true
				vlmSkipReason = stage2.SkipReason
			} else {
				// 上游高清多视图已锁定 Logo/商品文字或纯素面真值时，禁止 Stage-2 缩略图看图结果反向覆盖；仅历史缺失记录才用 Stage-2 补全
				upstreamLogoLocked := strings.EqualFold(strings.TrimSpace(mv.Status), "ready") && (mv.HasVisibleLogo != nil || mvLogoFact != "")
				effHasLogo := stage2.HasVisibleLogo
				effLogoDesc := stage2.LogoDesc
				if upstreamLogoLocked {
					if mv.HasVisibleLogo != nil {
						effHasLogo = mv.HasVisibleLogo
					}
					if mvLogoFact != "" {
						effLogoDesc = mvLogoFact
					}
				}
				// 使用视觉真值与空镜/去坐姿裁定，在本地重新跑一次确定性 v4.1 编排，
				// 确保完整注入实图事实与 Logo/素面锁同时 100% 锁定 @图1..@图N 顺序，兼容 single 与 4K grid。
				runDeterministicReorchestrate(
					prodFacts,
					envFacts,
					stage2.SelectedEnvUID,
					effHasLogo,
					effLogoDesc,
					stage2.ReplaceSeatedPoses,
					stage2.HasShotGazeOverrides,
					stage2.HasShotActionOverrides,
				)
			}
		}
	}
	for k, v := range singlePrompts {
		singlePrompts[k] = sanitizeJdSafetyPromptTerms(legacyPictureTagRe.ReplaceAllString(v, "@图$1"))
	}
	out.GridPrompt = sanitizeJdSafetyPromptTerms(legacyPictureTagRe.ReplaceAllString(out.GridPrompt, "@图$1"))

	activePoseCount := 0
	activeEnvCount := 0
	for _, sp := range shotsPlan {
		poseAllowed := sp.UsePoseRef == nil || *sp.UsePoseRef
		if useVisualAssets && poseAllowed && strings.TrimSpace(sp.PosePath) != "" {
			activePoseCount++
		}
		envAllowed := sp.UseEnvRef == nil || *sp.UseEnvRef
		if useVisualAssets && envAllowed && strings.TrimSpace(sp.EnvPath) != "" {
			activeEnvCount++
		}
	}
	if activePoseCount == 0 && useVisualAssets && len(shotsPlan) == 0 && len(out.PosePaths) > 0 {
		activePoseCount = len(out.PosePaths)
	}
	usedPose = useVisualAssets && activePoseCount > 0
	if len(shotsPlan) > 0 {
		usedEnv = useVisualAssets && activeEnvCount > 0
	}

	refs := make([]string, 0, 9)
	if mvRef != "" {
		refs = append(refs, mvRef)
	}
	if runMode == "grid" && !previewOnly {
		uriCache := make(map[string]string, 8)
		loadCachedRefURI := func(path string) (string, error) {
			trimmed := strings.TrimSpace(path)
			if trimmed == "" {
				return "", os.ErrNotExist
			}
			if cached, ok := uriCache[trimmed]; ok && cached != "" {
				return cached, nil
			}
			uri, uErr := encodeJdGridRefFileToDataURI(trimmed)
			if uErr != nil || uri == "" {
				return "", fmt.Errorf("编码参考图失败(%s): %v", trimmed, uErr)
			}
			uriCache[trimmed] = uri
			return uri, nil
		}
		firstExistingFile := func(candidates ...string) string {
			for _, cand := range candidates {
				trimmed := strings.TrimSpace(cand)
				if trimmed == "" {
					continue
				}
				if st, sErr := os.Stat(trimmed); sErr == nil && !st.IsDir() {
					return trimmed
				}
			}
			return ""
		}

		activePoseCount = 0
		if usedPose {
			gridPosePaths := make([]string, 0, 4)
			for i := 0; i < len(shotsPlan) && i < 4; i++ {
				if shotsPlan[i].UsePoseRef != nil && !*shotsPlan[i].UsePoseRef {
					continue
				}
				chosen := firstExistingFile(shotsPlan[i].RecomposedPosePath, shotsPlan[i].PosePath)
				if chosen != "" {
					gridPosePaths = append(gridPosePaths, chosen)
				}
			}
			for _, pPath := range gridPosePaths {
				pURI, pErr := loadCachedRefURI(pPath)
				if pErr != nil {
					log.Printf("[jd-orchestrator] 读取弹性动作线稿失败(%s): %v，降级跳过该线稿", pPath, pErr)
					continue
				}
				refs = append(refs, pURI)
				activePoseCount++
			}
			usedPose = activePoseCount > 0
		}
		if usedEnv {
			gridEnvPaths := make([]string, 0, 4)
			for i := 0; i < len(shotsPlan) && i < 4; i++ {
				chosen := firstExistingFile(shotsPlan[i].ZoomedEnvPath, shotsPlan[i].EnvPath, out.EnvSheetPath)
				if chosen != "" {
					gridEnvPaths = append(gridEnvPaths, chosen)
				}
			}
			for len(gridEnvPaths) < 4 {
				chosen := firstExistingFile(out.EnvSheetPath)
				if chosen == "" {
					break
				}
				gridEnvPaths = append(gridEnvPaths, chosen)
			}
			if len(gridEnvPaths) < 4 {
				return fallbackResult("读取 4 视角空镜失败，安全回退单图", promptSkill)
			}
			for _, ePath := range gridEnvPaths[:4] {
				eURI, eErr := loadCachedRefURI(ePath)
				if eErr != nil {
					return fallbackResult("读取空镜参考图失败，安全回退单图："+fmt.Sprint(eErr), promptSkill)
				}
				refs = append(refs, eURI)
			}
		}
	}

	routeMode := "clean-1ref"
	if useVisualAssets {
		if runMode == "single" {
			switch {
			case strings.EqualFold(out.ProductMode, "object") && usedPose && usedEnv:
				routeMode = "object-single-3ref"
			case strings.EqualFold(out.ProductMode, "object") && (usedPose || usedEnv):
				routeMode = "object-single-2ref"
			case strings.EqualFold(out.ProductMode, "object"):
				routeMode = "object-single-1ref"
			case hasPersonaRef && usedPose && usedEnv:
				routeMode = "wearable-single-4ref"
			case usedPose && usedEnv:
				routeMode = "wearable-single-3ref"
			case usedPose || usedEnv:
				routeMode = "wearable-single-2ref"
			default:
				routeMode = "wearable-single-1ref"
			}
		} else {
			isObj := strings.EqualFold(out.ProductMode, "object")
			prefix := "wearable"
			if isObj {
				prefix = "object"
			}
			switch {
			case usedEnv && activePoseCount >= 4:
				routeMode = prefix + "-9ref"
			case usedEnv && activePoseCount >= 1:
				routeMode = fmt.Sprintf("%s-elastic-%dref", prefix, 1+activePoseCount+4)
			case usedEnv:
				routeMode = prefix + "-5ref"
			case usedPose && !usedEnv:
				routeMode = prefix + "-5ref"
			default:
				if strings.TrimSpace(out.ProductMode) != "" {
					routeMode = strings.TrimSpace(out.ProductMode) + "-1ref"
				} else {
					routeMode = "fallback-1ref"
				}
			}
		}
	}

	recLora := out.RecommendedLora
	if len(recLora) == 0 {
		recLora = recLoraFallback
	}
	refsCount := len(refs)
	if previewOnly {
		if runMode == "single" {
			refsCount = 1
			if hasPersonaRef {
				refsCount++
			}
			if usedPose {
				refsCount++
			}
			if usedEnv {
				refsCount++
			}
		} else {
			refs = make([]string, 0, 9)
			if mvRef != "" {
				refs = append(refs, mvRef)
			} else {
				refs = append(refs, "multiview")
			}
			for i := 0; i < activePoseCount && i < 4; i++ {
				refs = append(refs, fmt.Sprintf("pose_%d", i+1))
			}
			if usedEnv {
				refs = append(refs, "env_tl", "env_tr", "env_bl", "env_br")
			}
			refsCount = len(refs)
		}
	}

	if runMode == "single" && strings.TrimSpace(out.FusionMode) != "" && !strings.EqualFold(strings.TrimSpace(out.FusionMode), "grid") {
		routeMode = strings.TrimSpace(out.FusionMode)
	}
	envVariant := strings.TrimSpace(out.EnvVariant)
	if envVariant == "" && len(shotsPlan) > 0 {
		envVariant = strings.TrimSpace(shotsPlan[0].EnvVariant)
	}
	if envVariant == "" {
		envVariant, _ = enrichedSel["env_variant"].(string)
	}
	var sid int64
	var sname string
	if promptSkill != nil {
		sid = promptSkill.ID
		sname = promptSkill.Name
	}
	if !previewOnly {
		reserveSkuRecipeSlot(sku.ID, slotIndex, out.Persona, shotsPlan)
	}
	return jdOrchestratorResult{
		Input: jdMultimodalFourGridInput{
			Refs:            refs,
			Prompt:          out.GridPrompt,
			RouteMode:       routeMode,
			PrimaryHex:      primaryHex,
			ColorBucket:     colorBucket,
			PoseCount:       len(out.PosePaths),
			EnvSelectedPath: out.EnvSheetPath,
		},
		Version:            version,
		Mode:               runMode,
		EnvMode:            firstNonEmptySkillText(strings.TrimSpace(out.EnvMode), effEnvMode),
		EnvVariant:         envVariant,
		BodyZone:           bodyZone,
		TargetAgeGroup:     strings.TrimSpace(out.TargetAgeGroup),
		PersonaImagePath:   personaImgPath,
		UsedOrchestrator:   true,
		Skipped:            vlmSkipped,
		SkipReason:         vlmSkipReason,
		MultimodalUsed:     multimodalUsed,
		PromptGenModel:     promptGenModel,
		ProductVisualFacts: prodFacts,
		EnvVisualFacts:     envFacts,
		GarmentProfile:     out.GarmentProfile,
		SkillID:            sid,
		SkillName:          sname,
		ProductMode:        out.ProductMode,
		ArchetypeID:        out.ArchetypeID,
		ArchetypeName:      out.ArchetypeName,
		OrthogonalDir:      out.OrthogonalDirection,
		SampledColor:       out.SampledColor,
		ColorRule:          colorRule,
		SelectedAssets:     enrichedSel,
		RecommendedLora:    recLora,
		CopywritingInput:   out.CopywritingInput,
		MultiviewMeta:      out.MultiviewMeta,
		SinglePrompts:      singlePrompts,
		ShotsPlan:          shotsPlan,
		PosePaths:          out.PosePaths,
		EnvSheetPath:       out.EnvSheetPath,
		PosePlanMode:       strings.TrimSpace(out.PosePlanMode),
		SlotStrategy:       strings.TrimSpace(out.SlotStrategy),
		SlotStrategyLabel:  strings.TrimSpace(out.SlotStrategyLabel),
		SlotStrategyDesc:   strings.TrimSpace(out.SlotStrategyDesc),
		PoseCount:          len(out.PosePaths),
		RefsCount:          refsCount,
		SnapshotUpdatedAt:  snapUpdatedAt,
	}
}

// BuildJdSkuPostPreviewPayload 组装与 POST /preview-prompt 完全一致的结构化编排预演响应。
func (s *Server) BuildJdSkuPostPreviewPayload(ctx context.Context, sku model.JdSkuPoolItem, req JdAutoGeneratePostReq) map[string]any {
	payload, _, _ := s.buildJdSkuPostPreviewPayloadWithStatus(ctx, sku, req)
	return payload
}

func (s *Server) buildJdSkuPostPreviewPayloadWithStatus(ctx context.Context, sku model.JdSkuPoolItem, req JdAutoGeneratePostReq) (map[string]any, int, string) {
	slotIndex := req.SlotIndex
	if slotIndex < 1 || slotIndex > 5 {
		slotIndex = 1
	}
	useVisualAssets := true
	if req.UseVisualAssets != nil {
		useVisualAssets = *req.UseVisualAssets
	}

	var mv model.JdSkuMultiview
	multiviewReady := isJdSkuMultiviewReady(sku)
	var mvRaw []byte
	var mvRef string
	if multiviewReady {
		mv = *sku.Multiview
		hasSummaryFacts := strings.TrimSpace(mv.Summary) != "" && !isGenericJdMultiviewSummary(mv.Summary, sku.SkuName)
		if cachedPath := s.findCachedJdSkuMultiviewLocalPath(sku.ID, mv.URL); cachedPath != "" {
			if raw, rErr := os.ReadFile(cachedPath); rErr == nil && len(raw) > 0 {
				mvRaw = raw
				mvRef = "multiview"
			} else if raw, _, lErr := s.loadJdCandidateImage(ctx, sku.ID, mv.URL); lErr == nil && len(raw) > 0 {
				mvRaw = raw
				mvRef = "multiview"
			}
		} else if !hasSummaryFacts {
			if raw, _, lErr := s.loadJdCandidateImage(ctx, sku.ID, mv.URL); lErr == nil && len(raw) > 0 {
				mvRaw = raw
				mvRef = "multiview"
			}
		} else {
			mvRef = "multiview"
		}
	} else {
		mv = model.JdSkuMultiview{
			Status:        "preview_virtual",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       strings.TrimSpace(sku.SkuName),
		}
	}

	previewOrchCtx := withJdSlotStrategyOverride(ctx, req.SlotStrategy)
	if prefUID := strings.TrimSpace(req.PreferredRecipeUID); prefUID != "" {
		previewOrchCtx = withJdPreferredRecipeUID(previewOrchCtx, prefUID)
	}
	res := s.orchestrateJdPostWithSkill(
		previewOrchCtx,
		sku,
		mv,
		mvRaw,
		mvRef,
		slotIndex,
		useVisualAssets,
		req.PromptSkillID,
		req.Mode,
		req.EnvMode,
		true,
	)
	if res.QuotaStatusCode != 0 {
		return nil, res.QuotaStatusCode, res.QuotaError
	}

	return map[string]any{
		"status": func() string {
			if res.Skipped {
				return "SKIPPED"
			}
			return "OK"
		}(),
		"version":              firstNonEmptySkillText(res.Version, "4.2.1"),
		"skuId":                sku.ID,
		"multiviewUrl":         mv.URL,
		"multiview_url":        mv.URL,
		"slotIndex":            slotIndex,
		"slot_index":           slotIndex,
		"mode":                 res.Mode,
		"envMode":              res.EnvMode,
		"env_mode":             res.EnvMode,
		"envVariant":           res.EnvVariant,
		"env_variant":          res.EnvVariant,
		"body_zone":            res.BodyZone,
		"bodyZone":             res.BodyZone,
		"target_age_group":     res.TargetAgeGroup,
		"multiviewReady":       multiviewReady,
		"productMode":          res.ProductMode,
		"product_mode":         res.ProductMode,
		"routeMode":            res.Input.RouteMode,
		"route_mode":           res.Input.RouteMode,
		"fusionMode":           res.Input.RouteMode,
		"fusion_mode":          res.Input.RouteMode,
		"pose_plan_mode":       res.PosePlanMode,
		"posePlanMode":         res.PosePlanMode,
		"slot_strategy":        res.SlotStrategy,
		"slotStrategy":         res.SlotStrategy,
		"slot_strategy_label":  res.SlotStrategyLabel,
		"slotStrategyLabel":    res.SlotStrategyLabel,
		"slot_strategy_desc":   res.SlotStrategyDesc,
		"slotStrategyDesc":     res.SlotStrategyDesc,
		"usedOrchestrator":     res.UsedOrchestrator,
		"used_orchestrator":    res.UsedOrchestrator,
		"skipped":              res.Skipped,
		"skipReason":           res.SkipReason,
		"skip_reason":          res.SkipReason,
		"multimodalUsed":       res.MultimodalUsed,
		"multimodal_used":      res.MultimodalUsed,
		"promptGenModel":       res.PromptGenModel,
		"prompt_gen_model":     res.PromptGenModel,
		"productVisualFacts":   res.ProductVisualFacts,
		"product_visual_facts": res.ProductVisualFacts,
		"envVisualFacts":       res.EnvVisualFacts,
		"env_visual_facts":     res.EnvVisualFacts,
		"garmentProfile":       res.GarmentProfile,
		"garment_profile":      res.GarmentProfile,
		"fallbackReason":       res.FallbackReason,
		"skillId":              res.SkillID,
		"skillName":            res.SkillName,
		"archetype_id":         res.ArchetypeID,
		"archetype_name":       res.ArchetypeName,
		"orthogonal_direction": res.OrthogonalDir,
		"sampled_color":        res.SampledColor,
		"color_rule":           res.ColorRule,
		"grid_prompt":          res.Input.Prompt,
		"single_prompts":       res.SinglePrompts,
		"shots_plan":           res.ShotsPlan,
		"selected_assets":      res.SelectedAssets,
		"recommended_lora":     res.RecommendedLora,
		"copywriting_input":    res.CopywritingInput,
		"multiview_meta":       res.MultiviewMeta,
		"pose_count":           res.PoseCount,
		"refs_count":           res.RefsCount,
		"snapshotUpdatedAt":    res.SnapshotUpdatedAt,
		"snapshot_updated_at":  res.SnapshotUpdatedAt,
	}, 0, ""
}

// POST /api/jd/graphic/skus/{id}/preview-prompt
func (s *Server) handlePreviewJdSkuPostPrompt(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	var req JdAutoGeneratePostReq
	_ = decodeJSON(r, &req)

	uid, orgID, _, _, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "graphic" {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}
	previewCtx := r.Context()
	if uid > 0 {
		previewCtx = withJdOwnerSubject(previewCtx, fmt.Sprintf("user:%d", uid))
	}
	payload, qCode, qMsg := s.buildJdSkuPostPreviewPayloadWithStatus(previewCtx, *sku, req)
	if qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	}
	writeOK(w, payload)
}
