package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// extractJdContentRecipeAssets 从成片 recipe_meta.json 提取空镜组 ID 与各分镜动作 UID。
func (s *Server) extractJdContentRecipeAssets(contentID int64) (sceneGroupID string, poseUIDs []string, panelLabels []string) {
	if s == nil || s.store == nil || contentID <= 0 {
		return "", nil, nil
	}
	recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "recipe_meta.json")
	raw, err := os.ReadFile(recipePath)
	if err != nil || len(raw) == 0 {
		return "", nil, nil
	}
	var rm map[string]any
	if json.Unmarshal(raw, &rm) != nil {
		return "", nil, nil
	}
	sceneGroupID, _, _ = extractRecipeEnvGroupAndSpace(rm)
	if sel, ok := rm["selected_assets"].(map[string]any); ok {
		if sceneGroupID == "" {
			if sg := strings.TrimSpace(fmt.Sprintf("%v", sel["scene_group_id"])); sg != "" && sg != "<nil>" {
				sceneGroupID = sg
			}
		}
	}
	if rawShots, ok := rm["shots_plan"].([]any); ok {
		for _, item := range rawShots {
			sm, ok2 := item.(map[string]any)
			if !ok2 {
				continue
			}
			pu := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"]))
			if pu == "<nil>" {
				pu = ""
			}
			lbl := strings.TrimSpace(fmt.Sprintf("%v", sm["shot_label"]))
			if lbl == "<nil>" {
				lbl = ""
			}
			poseUIDs = append(poseUIDs, pu)
			panelLabels = append(panelLabels, lbl)
		}
	}
	return sceneGroupID, poseUIDs, panelLabels
}

func (s *Server) lookupVisualAssetByAnyUID(kindPrefix, uid string) *model.JdVisualAssetItem {
	clean := strings.TrimSpace(uid)
	if clean == "" || s == nil || s.store == nil {
		return nil
	}
	if it, err := s.store.GetJdVisualAssetByUID(clean); err == nil && it != nil {
		return it
	}
	if kindPrefix != "" && !strings.HasPrefix(clean, kindPrefix+":") {
		if it, err := s.store.GetJdVisualAssetByUID(kindPrefix + ":" + clean); err == nil && it != nil {
			return it
		}
	}
	return nil
}

func (s *Server) deleteVisualAssetPhysicalFiles(item *model.JdVisualAssetItem, shouldRemoveFile bool) {
	if item == nil {
		return
	}
	if objKey := extractObjectKeyFromMetaJSON(item.MetaJSON); objKey != "" {
		if cnt, cErr := s.store.CountJdVisualAssetObjectRefs(objKey, item.FileURL); cErr == nil && cnt == 0 {
			go s.deleteJdObjectBestEffort(context.Background(), objKey)
		}
	}
	if shouldRemoveFile && strings.TrimSpace(item.FilePath) != "" {
		baseRoot := filepath.Clean(s.store.JdVisualAssetsDir())
		target := filepath.Clean(item.FilePath)
		if strings.HasPrefix(target, baseRoot+string(filepath.Separator)) {
			_ = os.Remove(target)
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(target))
		}
	}
}

func (s *Server) deleteSceneGroupWithFiles(groupID string) int64 {
	gid := strings.TrimSpace(groupID)
	if gid == "" {
		return 0
	}
	var preDeleteObjKeys []string
	if envItems, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindEnvSheet}); lErr == nil {
		seenKeys := make(map[string]struct{})
		for _, it := range envItems {
			if strings.TrimSpace(it.SceneGroupID) != gid {
				continue
			}
			if k := extractObjectKeyFromMetaJSON(it.MetaJSON); k != "" {
				if _, ok := seenKeys[k]; !ok {
					seenKeys[k] = struct{}{}
					preDeleteObjKeys = append(preDeleteObjKeys, k)
				}
			}
		}
	}
	orphanPaths, deleted, err := s.store.DeleteJdVisualSceneGroup(gid)
	if err != nil || deleted == 0 {
		return 0
	}
	for _, k := range preDeleteObjKeys {
		if cnt, cErr := s.store.CountJdVisualAssetObjectRefs(k, ""); cErr == nil && cnt == 0 {
			go s.deleteJdObjectBestEffort(context.Background(), k)
		}
	}
	baseRoot := filepath.Clean(s.store.JdVisualAssetsDir())
	for _, fp := range orphanPaths {
		target := filepath.Clean(fp)
		if strings.HasPrefix(target, baseRoot+string(filepath.Separator)) {
			_ = os.Remove(target)
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(target))
		}
	}
	if safeGroup := sanitizeVisualGroupDirName(gid); safeGroup != "" {
		cleanupEmptyEnvGroupDir(baseRoot, filepath.Join(baseRoot, model.JdVisualAssetKindEnvSheet, safeGroup))
	}
	return deleted
}

// PATCH /api/jd/graphic/visual-assets/{id}/tags
func (s *Server) handleUpdateJdVisualAssetTags(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的资产 ID")
		return
	}
	var rawMap map[string]any
	if err := decodeJSON(r, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	patch := store.JdVisualAssetTagPatch{
		PosePool:    strings.TrimSpace(fmt.Sprintf("%v", rawMap["posePool"])),
		SceneUsage:  strings.TrimSpace(fmt.Sprintf("%v", rawMap["sceneUsage"])),
		SpaceEnv:    strings.TrimSpace(fmt.Sprintf("%v", rawMap["spaceEnv"])),
		SeasonTag:   strings.TrimSpace(fmt.Sprintf("%v", rawMap["seasonTag"])),
		AssetStatus: strings.TrimSpace(fmt.Sprintf("%v", rawMap["assetStatus"])),
		AdjustNote:  strings.TrimSpace(fmt.Sprintf("%v", rawMap["adjustNote"])),
	}
	for _, k := range []string{"posePool", "sceneUsage", "spaceEnv", "seasonTag", "assetStatus", "adjustNote"} {
		if _, ok := rawMap[k]; !ok || rawMap[k] == nil {
			switch k {
			case "posePool":
				patch.PosePool = ""
			case "sceneUsage":
				patch.SceneUsage = ""
			case "spaceEnv":
				patch.SpaceEnv = ""
			case "seasonTag":
				patch.SeasonTag = ""
			case "assetStatus":
				patch.AssetStatus = ""
			case "adjustNote":
				patch.AdjustNote = ""
			}
		} else if k == "adjustNote" {
			patch.HasNote = true
		}
	}

	item, err := s.store.UpdateJdVisualAssetMetaTags(id, patch)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新视觉资产标签失败："+err.Error())
		return
	}
	if item == nil {
		writeErr(w, http.StatusNotFound, "视觉资产不存在")
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"item":  item,
		"stats": stats,
	})
}

// PATCH /api/jd/graphic/visual-assets/scene-groups/{groupId}/tags
func (s *Server) handleUpdateJdVisualSceneGroupTags(w http.ResponseWriter, r *http.Request) {
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	if groupID == "" {
		writeErr(w, http.StatusBadRequest, "无效的空镜组 ID")
		return
	}
	var rawMap map[string]any
	if err := decodeJSON(r, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	strField := func(k string) string {
		if v, ok := rawMap[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprintf("%v", v))
		}
		return ""
	}
	_, hasNote := rawMap["adjustNote"]
	patch := store.JdVisualAssetTagPatch{
		SceneUsage:  strField("sceneUsage"),
		SpaceEnv:    strField("spaceEnv"),
		SeasonTag:   strField("seasonTag"),
		AssetStatus: strField("assetStatus"),
		AdjustNote:  strField("adjustNote"),
		HasNote:     hasNote,
	}

	updated, err := s.store.UpdateJdVisualSceneGroupMetaTags(groupID, patch)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新空镜组标签失败："+err.Error())
		return
	}
	if updated == 0 {
		writeErr(w, http.StatusNotFound, "空镜组不存在")
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"sceneGroupId": groupID,
		"updated":      updated,
		"stats":        stats,
	})
}

// GET /api/jd/graphic/items/{id}/recipe-assets
func (s *Server) handleGetJdItemRecipeAssets(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	content, err := s.store.GetJdContent(id)
	if err != nil || content == nil {
		writeErr(w, http.StatusNotFound, "内容记录不存在")
		return
	}
	sceneGroupID, poseUIDs, panelLabels := s.extractJdContentRecipeAssets(id)

	var envAsset *model.JdVisualAssetItem
	if sceneGroupID != "" {
		if envItems, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindEnvSheet}); lErr == nil {
			for i := range envItems {
				if strings.TrimSpace(envItems[i].SceneGroupID) == sceneGroupID {
					it := envItems[i]
					envAsset = &it
					break
				}
			}
		}
	}

	panels := make([]map[string]any, 0, len(poseUIDs))
	for idx, pu := range poseUIDs {
		var pa *model.JdVisualAssetItem
		if pu != "" {
			pa = s.lookupVisualAssetByAnyUID("pose", pu)
		}
		lbl := ""
		if idx < len(panelLabels) {
			lbl = panelLabels[idx]
		}
		panels = append(panels, map[string]any{
			"panelIndex": idx + 1,
			"shotLabel":  lbl,
			"poseUid":    pu,
			"poseAsset":  pa,
		})
	}

	writeOK(w, map[string]any{
		"contentId":    id,
		"sceneGroupId": sceneGroupID,
		"envAsset":     envAsset,
		"panels":       panels,
	})
}

// GET /api/jd/graphic/audit-stats
func (s *Server) handleGetJdAuditStats(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	var scopeOrg int64
	if isSupplier {
		scopeOrg = orgID
	}
	stats, err := s.store.GetJdAuditQualityStats("graphic", scopeOrg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询图文审核统计失败："+err.Error())
		return
	}
	writeOK(w, stats)
}

func (s *Server) applySinglePanelDeleteDisposition(
	content *model.JdContentItem,
	deletedPanelIndex int,
	poseUID string,
	disposition string,
	adjustNote string,
	auditorName string,
) ([]string, error) {
	if s == nil || s.store == nil || content == nil {
		return nil, nil
	}
	sceneGroupID, recipePoseUIDs, _ := s.extractJdContentRecipeAssets(content.ID)
	targetPoseUID := strings.TrimSpace(poseUID)
	if targetPoseUID == "" && deletedPanelIndex >= 1 && deletedPanelIndex <= len(recipePoseUIDs) {
		targetPoseUID = strings.TrimSpace(recipePoseUIDs[deletedPanelIndex-1])
	}

	var dispList []model.JdAuditAssetDisposition
	if targetPoseUID != "" {
		disp := strings.ToLower(strings.TrimSpace(disposition))
		if disp == "" {
			disp = "keep"
		}
		var assetID int64
		if pa := s.lookupVisualAssetByAnyUID("pose", targetPoseUID); pa != nil {
			assetID = pa.ID
			switch disp {
			case "delete", "delete_asset":
				if delIt, removeFile, dErr := s.store.DeleteJdVisualAsset(pa.ID); dErr == nil && delIt != nil {
					s.deleteVisualAssetPhysicalFiles(delIt, removeFile)
					s.store.PurgeAllJdOrchestrateCaches()
				}
			case "needs_adjust":
				_, _ = s.store.UpdateJdVisualAssetMetaTags(pa.ID, store.JdVisualAssetTagPatch{
					AssetStatus: "needs_adjust",
					AdjustNote:  adjustNote,
					HasNote:     true,
				})
				s.store.PurgeAllJdOrchestrateCaches()
			}
		}
		dispList = append(dispList, model.JdAuditAssetDisposition{
			AssetID:     assetID,
			AssetUID:    targetPoseUID,
			AssetKind:   model.JdVisualAssetKindPoseSingle,
			Disposition: disp,
			AdjustNote:  strings.TrimSpace(adjustNote),
		})
	}

	var poseList []string
	if targetPoseUID != "" {
		poseList = []string{targetPoseUID}
	}
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:         content.ID,
		SkuPoolID:         content.SkuPoolID,
		SkuID:             content.SkuID,
		SlotIndex:         content.SlotIndex,
		ActionType:        "single_delete",
		Reasons:           []string{"单图删除淘汰"},
		CustomNote:        strings.TrimSpace(adjustNote),
		SceneGroupID:      sceneGroupID,
		AffectedPoseUIDs:  poseList,
		AssetDispositions: dispList,
		AuditorName:       auditorName,
	})
	if len(poseList) > 0 && strings.ToLower(strings.TrimSpace(disposition)) == "keep" {
		return s.store.RecordJdVisualAssetAuditOutcome(poseList, "", "single_delete", adjustNote)
	}
	return nil, nil
}

func (s *Server) applyAuditOutcomeAndDispositions(
	content *model.JdContentItem,
	effectiveStatus string,
	qualityGrade string,
	reasons []string,
	customNote string,
	dispositions []model.JdAuditAssetDisposition,
	auditorName string,
) (autoPaused []string) {
	if s == nil || s.store == nil || content == nil || content.BizType != "graphic" {
		return nil
	}
	sceneGroupID, poseUIDs, _ := s.extractJdContentRecipeAssets(content.ID)

	if effectiveStatus == "approved" {
		outcome := "approved"
		if strings.EqualFold(strings.TrimSpace(qualityGrade), "excellent") {
			outcome = "excellent"
		}
		paused, _ := s.store.RecordJdVisualAssetAuditOutcome(poseUIDs, sceneGroupID, outcome, "")
		return paused
	}
	if effectiveStatus != "rejected" {
		return nil
	}

	var affectedPoses []string
	handledPoses := make(map[string]bool)
	handledGroup := false

	for _, d := range dispositions {
		kind := strings.TrimSpace(d.AssetKind)
		disp := strings.ToLower(strings.TrimSpace(d.Disposition))
		if disp == "" || disp == "keep" {
			continue
		}
		if kind == model.JdVisualAssetKindEnvSheet || strings.TrimSpace(d.SceneGroupID) != "" {
			gid := strings.TrimSpace(d.SceneGroupID)
			if gid == "" {
				gid = sceneGroupID
			}
			if gid == "" {
				continue
			}
			switch disp {
			case "delete", "delete_asset":
				_ = s.deleteSceneGroupWithFiles(gid)
				s.store.PurgeAllJdOrchestrateCaches()
				handledGroup = true
			case "needs_adjust":
				_, _ = s.store.UpdateJdVisualSceneGroupMetaTags(gid, store.JdVisualAssetTagPatch{
					AssetStatus: "needs_adjust",
					AdjustNote:  d.AdjustNote,
					HasNote:     true,
				})
				s.store.PurgeAllJdOrchestrateCaches()
				handledGroup = true
			case "retag":
				_, _ = s.store.UpdateJdVisualSceneGroupMetaTags(gid, store.JdVisualAssetTagPatch{
					SceneUsage: d.SceneUsage,
					SpaceEnv:   d.SpaceEnv,
					SeasonTag:  d.SeasonTag,
				})
				s.store.PurgeAllJdOrchestrateCaches()
			}
			continue
		}

		var target *model.JdVisualAssetItem
		if d.AssetID > 0 {
			target, _ = s.store.GetJdVisualAsset(d.AssetID)
		}
		if target == nil && strings.TrimSpace(d.AssetUID) != "" {
			target = s.lookupVisualAssetByAnyUID("pose", d.AssetUID)
		}
		uidTok := strings.TrimSpace(d.AssetUID)
		if target != nil {
			uidTok = target.AssetUID
		}
		if uidTok != "" {
			affectedPoses = append(affectedPoses, uidTok)
		}
		if target == nil {
			continue
		}
		switch disp {
		case "delete", "delete_asset":
			if delIt, removeFile, dErr := s.store.DeleteJdVisualAsset(target.ID); dErr == nil && delIt != nil {
				s.deleteVisualAssetPhysicalFiles(delIt, removeFile)
				s.store.PurgeAllJdOrchestrateCaches()
				handledPoses[uidTok] = true
			}
		case "needs_adjust":
			_, _ = s.store.UpdateJdVisualAssetMetaTags(target.ID, store.JdVisualAssetTagPatch{
				AssetStatus: "needs_adjust",
				AdjustNote:  d.AdjustNote,
				HasNote:     true,
			})
			s.store.PurgeAllJdOrchestrateCaches()
			handledPoses[uidTok] = true
		}
	}

	if len(affectedPoses) == 0 {
		for _, pu := range poseUIDs {
			if strings.TrimSpace(pu) != "" {
				affectedPoses = append(affectedPoses, pu)
			}
		}
	}

	noteText := strings.TrimSpace(customNote)
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:         content.ID,
		SkuPoolID:         content.SkuPoolID,
		SkuID:             content.SkuID,
		SlotIndex:         content.SlotIndex,
		ActionType:        "reject",
		Reasons:           reasons,
		CustomNote:        noteText,
		SceneGroupID:      sceneGroupID,
		AffectedPoseUIDs:  affectedPoses,
		AssetDispositions: dispositions,
		AuditorName:       auditorName,
	})

	// 未被人工当场删除/待调整的关联资产累计一次 reject，触发健康度与自动熔断判定
	var countPoses []string
	for _, pu := range affectedPoses {
		if !handledPoses[pu] {
			countPoses = append(countPoses, pu)
		}
	}
	countGroup := sceneGroupID
	if handledGroup {
		countGroup = ""
	}
	paused, _ := s.store.RecordJdVisualAssetAuditOutcome(countPoses, countGroup, "rejected", noteText)
	return paused
}

func (s *Server) buildSkuAuditFeedbackPayload(sku model.JdSkuPoolItem) map[string]any {
	if s == nil || s.store == nil {
		return nil
	}
	fbs, err := s.store.ListJdAuditFeedbackBySku(sku.ID, sku.SkuID, 8)
	if err != nil || len(fbs) == 0 {
		return nil
	}
	sgSet := make(map[string]struct{})
	puSet := make(map[string]struct{})
	reasonSet := make(map[string]struct{})
	noteSet := make(map[string]struct{})
	var rejGroups, rejPoses, reasons, notes []string

	for _, fb := range fbs {
		if fb.ActionType == "reject" && fb.SceneGroupID != "" {
			if _, ok := sgSet[fb.SceneGroupID]; !ok {
				sgSet[fb.SceneGroupID] = struct{}{}
				rejGroups = append(rejGroups, fb.SceneGroupID)
			}
		}
		for _, pu := range fb.AffectedPoseUIDs {
			if pu == "" {
				continue
			}
			if _, ok := puSet[pu]; !ok {
				puSet[pu] = struct{}{}
				rejPoses = append(rejPoses, pu)
			}
		}
		for _, rs := range fb.Reasons {
			rs = strings.TrimSpace(rs)
			if rs != "" {
				if _, ok := reasonSet[rs]; !ok {
					reasonSet[rs] = struct{}{}
					reasons = append(reasons, rs)
				}
			}
		}
		if n := strings.TrimSpace(fb.CustomNote); n != "" {
			if _, ok := noteSet[n]; !ok {
				noteSet[n] = struct{}{}
				notes = append(notes, n)
			}
		}
	}
	if len(rejGroups) == 0 && len(rejPoses) == 0 && len(reasons) == 0 && len(notes) == 0 {
		return nil
	}
	return map[string]any{
		"rejected_scene_groups": rejGroups,
		"rejected_pose_uids":    rejPoses,
		"reasons":               reasons,
		"notes":                 notes,
	}
}
