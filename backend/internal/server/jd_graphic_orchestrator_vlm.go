package server

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

type vlmOrchestrateShotResp struct {
	ShotIndex        int    `json:"shot_index"`
	IntegratedPrompt string `json:"integrated_prompt"`
	HeadAndGaze      string `json:"head_and_gaze"`
	ActionAndHands   string `json:"action_and_hands"`
}

type vlmOrchestrateReintegrationResp struct {
	Decision           string                   `json:"decision"`
	SkipReason         string                   `json:"skip_reason"`
	HasVisibleLogo     *bool                    `json:"has_visible_logo"`
	LogoDesc           string                   `json:"logo_desc"`
	ProductVisualFacts string                   `json:"product_visual_facts"`
	EnvVisualFacts     string                   `json:"env_visual_facts"`
	SelectedEnvUID     string                   `json:"selected_env_uid"`
	ReplaceSeatedPoses bool                     `json:"replace_seated_poses"`
	Shots              []vlmOrchestrateShotResp `json:"shots"`
}

type vlmOrchestrateCacheFile struct {
	Model    string                          `json:"model"`
	CachedAt int64                           `json:"cached_at"`
	Response vlmOrchestrateReintegrationResp `json:"response"`
}

type vlmStage2Summary struct {
	Skipped                bool
	SkipReason             string
	MultimodalUsed         bool
	PromptGenModel         string
	HasVisibleLogo         *bool
	LogoDesc               string
	ProductVisualFacts     string
	EnvVisualFacts         string
	SelectedEnvUID         string
	ReplaceSeatedPoses     bool
	HasShotGazeOverrides   bool
	HasShotActionOverrides bool
}

func sanitizeAndAlignShotPromptRefs(prompt string, refRoles []string) string {
	out := legacyPictureTagRe.ReplaceAllString(strings.TrimSpace(prompt), "@图$1")
	maxRefs := len(refRoles)
	if maxRefs <= 0 {
		maxRefs = 1
	}
	out = atPictureRefRe.ReplaceAllStringFunc(out, func(match string) string {
		sub := atPictureRefRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		n, err := strconv.Atoi(sub[1])
		if err != nil || n < 1 || n > maxRefs {
			return ""
		}
		return fmt.Sprintf("@图%d", n)
	})
	if out != "" {
		missingHints := make([]string, 0, maxRefs)
		for idx, role := range refRoles {
			tag := fmt.Sprintf("@图%d", idx+1)
			if strings.Contains(out, tag) {
				continue
			}
			switch role {
			case "multiview":
				missingHints = append(missingHints, fmt.Sprintf("第%d张参考图（%s）锁定主品唯一外观", idx+1, tag))
			case "persona":
				missingHints = append(missingHints, fmt.Sprintf("第%d张参考图（%s）抽取同一东亚素人五官发丝与体态真值", idx+1, tag))
			case "pose":
				missingHints = append(missingHints, fmt.Sprintf("第%d张参考图（%s）1:1严格复刻动作骨骼姿态与左右朝向（严禁镜像翻转或改动作）", idx+1, tag))
			case "env":
				missingHints = append(missingHints, fmt.Sprintf("第%d张参考图（%s）1:1保留真实实景空镜地貌与天光色温", idx+1, tag))
			}
		}
		if len(missingHints) > 0 {
			out = strings.Join(missingHints, "；") + "。\n" + out
		}
	}
	return strings.TrimSpace(out)
}

func parseVlmOrchestrateResp(raw string) (*vlmOrchestrateReintegrationResp, error) {
	txt := strings.TrimSpace(raw)
	if idx := strings.LastIndex(txt, "</think>"); idx >= 0 {
		txt = strings.TrimSpace(txt[idx+len("</think>"):])
	}
	if txt == "" {
		return nil, errors.New("empty vlm orchestrator response")
	}
	start := strings.IndexByte(txt, '{')
	end := strings.LastIndexByte(txt, '}')
	if start < 0 || end <= start {
		return nil, errors.New("no json object in vlm orchestrator response")
	}
	candidate := txt[start : end+1]
	var resp vlmOrchestrateReintegrationResp
	if err := json.Unmarshal([]byte(candidate), &resp); err != nil {
		// 兼容 gemini-4-argon 等模型在 JSON 字符串字面量内输出裸换行符导致的解析失败
		sanitized := sanitizeJSONStringControlChars(candidate)
		if err2 := json.Unmarshal([]byte(sanitized), &resp); err2 != nil {
			return nil, err
		}
	}
	dec := strings.ToUpper(strings.TrimSpace(resp.Decision))
	if dec != "OK" && dec != "SKIP" {
		return nil, fmt.Errorf("unexpected vlm decision: %q", resp.Decision)
	}
	resp.Decision = dec
	return &resp, nil
}

func isSeatedPoseForReplace(sp JdOrchestratorShotPlan, poseByUID map[string]model.JdVisualAssetSnapshotPose) bool {
	if strings.EqualFold(strings.TrimSpace(sp.ShotScale), "SEATED_FULL") {
		return true
	}
	if p, ok := poseByUID[strings.TrimSpace(sp.PoseUID)]; ok {
		if p.RequiresSeating || p.HasBakedBench || strings.EqualFold(p.ShotScale, "SEATED_FULL") {
			return true
		}
		joined := p.Title + " " + p.ActionPromptCN + " " + p.PropGenericDesc
		if strings.Contains(joined, "坐") || strings.Contains(joined, "长椅") {
			return true
		}
	}
	return false
}

func (s *Server) runStage2VlmPromptReintegration(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	mvRaw []byte,
	mvRef string,
	mvLocalPath string,
	snap *model.JdVisualAssetSnapshot,
	promptSkill *model.CenterSkill,
	out *rawPromptOrchestratorStdout,
	effEnvMode string,
	slotIndex int,
	bodyZone string,
	personaImgPath string,
	shotsPlan *[]JdOrchestratorShotPlan,
	singlePrompts map[string]string,
	enrichedSel map[string]any,
) (*vlmStage2Summary, int, error) {
	if s == nil || s.store == nil || out == nil || shotsPlan == nil || len(*shotsPlan) == 0 {
		return nil, 0, nil
	}

	mvHashSrc := mvRaw
	if len(mvHashSrc) == 0 {
		mvHashSrc = []byte(mv.URL + "|" + mv.Summary)
	}
	mvSum := sha1.Sum(mvHashSrc)
	mvHash := hex.EncodeToString(mvSum[:6])

	var snapUpdated int64
	var poseCnt, envCnt int
	if snap != nil {
		snapUpdated = snap.UpdatedAt
		poseCnt = len(snap.Poses)
		envCnt = len(snap.EnvSheets)
	}
	hasPersonaFlag := 0
	if strings.TrimSpace(personaImgPath) != "" {
		hasPersonaFlag = 1
	}
	origGroupKey := strings.TrimSpace((*shotsPlan)[0].SceneGroupID)
	if origGroupKey == "" {
		origGroupKey = strings.TrimSpace((*shotsPlan)[0].EnvUID)
	}
	keySeed := fmt.Sprintf("v41|%s|%d|%s|%s|%s|%s|%s|%d|%d|%d|%d", sku.SkuID, slotIndex, out.Mode, strings.TrimSpace(out.SlotStrategy), effEnvMode, mvHash, origGroupKey, snapUpdated, poseCnt, envCnt, hasPersonaFlag)
	keySum := sha1.Sum([]byte(keySeed))
	cacheKey := hex.EncodeToString(keySum[:8])

	cachePath := ""
	if sku.ID > 0 && strings.TrimSpace(s.store.DataDir()) != "" {
		cachePath = filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(sku.ID, 10), "orchestrate_v41_cache_"+cacheKey+".json")
		if rawCache, rErr := os.ReadFile(cachePath); rErr == nil && len(rawCache) > 0 {
			var cached vlmOrchestrateCacheFile
			if json.Unmarshal(rawCache, &cached) == nil && (cached.Response.Decision == "OK" || cached.Response.Decision == "SKIP") {
				sanitizeStage2VlmSelectedEnv(&cached.Response, out, *shotsPlan)
				return applyVlmReintegrationResult(&cached.Response, cached.Model, snap, out, effEnvMode, bodyZone, mv.HasBack, shotsPlan, singlePrompts, enrichedSel), 0, nil
			}
		}
	}

	// 0 额度严格自建模式下跳过未命中缓存的商业 VLM 扩写，杜绝商业站穿透扣费
	if _, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx); isStrictSelfHost {
		return nil, 0, nil
	}

	resolved := s.resolveJdGraphicAiConfig()
	ownerSubject := jdOwnerSubjectFromContext(ctx)
	var (
		vlmStrictSelfHost bool
		vlmForcedSiteID   int64
		vlmExcludedSites  []int64
	)
	if !isJdQuotaAlreadyReserved(ctx) && ownerSubject != "" {
		gateModel := strings.TrimSpace(resolved.PromptGenModel)
		if gateModel == "" {
			gateModel = "glm-5.3-flash"
		}
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForOwnerSubject(ctx, ownerSubject, gateModel, resolved.PromptGenSiteID, nil, "")
		if qCode != 0 {
			return nil, qCode, quotaErrorForCode(qCode, qMsg)
		}
		defer releaseQuota()
		if forcedSiteID > 0 {
			vlmStrictSelfHost = true
			vlmForcedSiteID = forcedSiteID
			vlmExcludedSites = s.nonSelfHostSiteIDs()
		}
	}

	// 仅上传 2~3 张核心参考真值做看图事实提取与准入审核（使用字母样本标签 [样本A/B/C]，严禁编号以免混淆 @图1..@图4）
	refURIs := make([]string, 0, 3)
	refLabels := make([]string, 0, 3)
	sampleLetters := []string{"样本A", "样本B", "样本C"}
	seenPaths := make(map[string]bool)
	appendLocalImg := func(localPath, label string, maxSide int) {
		lp := strings.TrimSpace(localPath)
		if lp == "" || seenPaths[lp] || len(refURIs) >= len(sampleLetters) {
			return
		}
		if uri, uErr := fileToCompactVisionDataURI(lp, maxSide); uErr == nil && uri != "" {
			seenPaths[lp] = true
			refLabels = append(refLabels, fmt.Sprintf("[%s:%s]", sampleLetters[len(refURIs)], label))
			refURIs = append(refURIs, uri)
		}
	}
	if mvLocalPath != "" {
		appendLocalImg(mvLocalPath, "16:9商品多视图", 1280)
	} else if strings.HasPrefix(mvRef, "data:image/") {
		compactMV := compactDataURIForVision(mvRef, 1280)
		refLabels = append(refLabels, fmt.Sprintf("[%s:16:9商品多视图]", sampleLetters[len(refURIs)]))
		refURIs = append(refURIs, compactMV)
	}
	if out.ProductMode != "object" && personaImgPath != "" {
		appendLocalImg(personaImgPath, "人物参考锚点", 768)
	}
	mainEnvPath := strings.TrimSpace((*shotsPlan)[0].EnvPath)
	if mainEnvPath == "" {
		mainEnvPath = strings.TrimSpace(out.EnvSheetPath)
	}
	if mainEnvPath != "" {
		appendLocalImg(mainEnvPath, "当前所选主实景空镜", 768)
	}

	candEnvsBytes, _ := json.Marshal(out.CandidateEnvs)
	garmentBytes, _ := json.Marshal(out.GarmentProfile)
	hasSeatedDraft := false
	for _, sp := range *shotsPlan {
		if strings.EqualFold(sp.ShotScale, "SEATED_FULL") {
			hasSeatedDraft = true
			break
		}
	}

	refLabelsJoined := strings.Join(refLabels, "；")
	garmentStr := string(garmentBytes)
	candEnvsStr := string(candEnvsBytes)
	mvLogoFact := firstNonEmptySkillText(sanitizeJdSkuNoiseForPrompt(mv.LogoFact), "待核实")
	tpl := s.loadJdSkillResourceText(promptSkill, SkillCodeJdGraphicPromptOrchestrator, "resources/stage2_vlm_facts_prompt.md")
	if strings.TrimSpace(tpl) == "" {
		log.Printf("[jd-orchestrator] missing stage2_vlm_facts_prompt.md, skip Stage-2 VLM")
		return nil, 0, nil
	}
	vlmPrompt := strings.NewReplacer(
		"{{ref_labels}}", refLabelsJoined,
		"{{sku_id}}", sku.SkuID,
		"{{sku_name}}", sku.SkuName,
		"{{brand}}", sku.Brand,
		"{{cat_l3}}", sku.CatL3,
		"{{body_zone}}", bodyZone,
		"{{env_mode}}", effEnvMode,
		"{{slot_index}}", strconv.Itoa(slotIndex),
		"{{has_back}}", strconv.FormatBool(mv.HasBack),
		"{{has_seated_draft}}", strconv.FormatBool(hasSeatedDraft),
		"{{garment_profile}}", garmentStr,
		"{{mv_summary}}", mv.Summary,
		"{{mv_logo_fact}}", mvLogoFact,
		"{{candidate_envs}}", candEnvsStr,
	).Replace(tpl)

	type modelCand struct {
		modelID string
		siteID  int64
	}
	modelsToTry := make([]modelCand, 0, 2)
	if m := strings.TrimSpace(resolved.PromptGenModel); m != "" {
		modelsToTry = append(modelsToTry, modelCand{modelID: m, siteID: resolved.PromptGenSiteID})
	} else {
		modelsToTry = append(modelsToTry, modelCand{modelID: "glm-5.3-flash", siteID: resolved.PromptGenSiteID})
	}
	if fb := strings.TrimSpace(resolved.CopywritingModel); fb != "" && !strings.EqualFold(fb, modelsToTry[0].modelID) {
		modelsToTry = append(modelsToTry, modelCand{modelID: fb, siteID: resolved.CopywritingSiteID})
	} else if !strings.EqualFold("glm-5.3-flash", modelsToTry[0].modelID) {
		modelsToTry = append(modelsToTry, modelCand{modelID: "glm-5.3-flash", siteID: resolved.CopywritingSiteID})
	}

	var parsed *vlmOrchestrateReintegrationResp
	usedModel := ""
	for idx, cand := range modelsToTry {
		m := cand.modelID
		perModelTimeout := 25 * time.Second
		if idx > 0 || len(modelsToTry) == 1 || strings.EqualFold(m, "glm-5.3-flash") {
			perModelTimeout = 60 * time.Second
		}
		vlmCtx, cancel := context.WithTimeout(ctx, perModelTimeout)
		chatReq := aigateway.ChatInvokeRequest{
			Model:        m,
			Prompt:       vlmPrompt,
			Images:       refURIs,
			MaxTokens:    2048,
			SiteID:       cand.siteID,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			DisablePE:    true,
			CreatedBy:    "orchestrator-v40",
			OwnerSubject: ownerSubject,
		}
		if vlmStrictSelfHost {
			chatReq.SiteID = vlmForcedSiteID
			chatReq.StrictSelfHost = true
			chatReq.ExcludeSiteIDs = vlmExcludedSites
		}
		chatRes, cErr := aigateway.InvokeMultimodalChat(vlmCtx, s.store, chatReq)
		cancel()
		if cErr != nil || chatRes == nil {
			log.Printf("[jd-orchestrator-v40] stage2 VLM call failed sku=%d model=%s imgs=%d err=%v", sku.ID, m, len(refURIs), cErr)
			continue
		}
		if p, pErr := parseVlmOrchestrateResp(chatRes.Content); pErr == nil && p != nil {
			parsed = p
			usedModel = firstNonEmptySkillText(strings.TrimSpace(chatRes.Model), m)
			break
		} else {
			log.Printf("[jd-orchestrator-v40] stage2 VLM parse failed sku=%d model=%s err=%v", sku.ID, m, pErr)
		}
	}
	if parsed == nil {
		return nil, 0, nil
	}

	if cachePath != "" {
		if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err == nil {
			if rawOut, mErr := json.MarshalIndent(vlmOrchestrateCacheFile{
				Model:    usedModel,
				CachedAt: time.Now().Unix(),
				Response: *parsed,
			}, "", "  "); mErr == nil {
				tmp := cachePath + ".tmp"
				if os.WriteFile(tmp, rawOut, 0o644) == nil {
					_ = os.Rename(tmp, cachePath)
				}
			}
		}
	}

	sanitizeStage2VlmSelectedEnv(parsed, out, *shotsPlan)
	s.persistStage2VlmFactsToDB(sku, mv, strings.TrimSpace((*shotsPlan)[0].EnvUID), parsed)
	return applyVlmReintegrationResult(parsed, usedModel, snap, out, effEnvMode, bodyZone, mv.HasBack, shotsPlan, singlePrompts, enrichedSel), 0, nil
}

func (s *Server) persistStage2VlmFactsToDB(
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	origEnvUID string,
	parsed *vlmOrchestrateReintegrationResp,
) {
	if s == nil || s.store == nil || parsed == nil || parsed.Decision != "OK" {
		return
	}
	targetMV := mv
	if !strings.EqualFold(strings.TrimSpace(targetMV.Status), "ready") && sku.Multiview != nil && strings.EqualFold(strings.TrimSpace(sku.Multiview.Status), "ready") {
		targetMV = *sku.Multiview
	}
	if sku.ID > 0 && strings.EqualFold(strings.TrimSpace(targetMV.Status), "ready") {
		mvCopy := targetMV
		mvChanged := false
		pFacts := sanitizeJdSkuNoiseForPrompt(parsed.ProductVisualFacts)
		if pFacts != "" && isGenericJdMultiviewSummary(mvCopy.Summary, sku.SkuName) {
			mvCopy.Summary = pFacts
			mvChanged = true
		}
		lDesc := sanitizeJdSkuNoiseForPrompt(parsed.LogoDesc)
		if mvCopy.LogoFact == "" && lDesc != "" {
			mvCopy.LogoFact = lDesc
			mvChanged = true
		}
		if mvCopy.HasVisibleLogo == nil {
			if parsed.HasVisibleLogo != nil {
				v := *parsed.HasVisibleLogo
				mvCopy.HasVisibleLogo = &v
				mvChanged = true
			} else if lDesc == "" {
				v := false
				mvCopy.HasVisibleLogo = &v
				mvChanged = true
			}
		}
		if mvChanged {
			_ = s.store.UpdateJdSkuMultiview(sku.ID, &mvCopy)
		}
	}
	envFacts := strings.TrimSpace(parsed.EnvVisualFacts)
	selEnvUID := strings.TrimSpace(parsed.SelectedEnvUID)
	if envFacts != "" && origEnvUID != "" && (selEnvUID == "" || selEnvUID == origEnvUID) {
		_, _ = s.store.SaveJdVisualEnvStage2Facts(origEnvUID, envFacts, parsed.ReplaceSeatedPoses)
	}
}

// sanitizeStage2VlmSelectedEnv 屏蔽 Stage-2 VLM 的跨组换景指令，防止其把跨 SKU 均衡分散后的场景改回热门组。
func sanitizeStage2VlmSelectedEnv(parsed *vlmOrchestrateReintegrationResp, out *rawPromptOrchestratorStdout, shotsPlan []JdOrchestratorShotPlan) {
	if parsed == nil || out == nil {
		return
	}
	if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].EnvUID) != "" {
		parsed.SelectedEnvUID = ""
	}
}

func selectHomogeneousGroupFourViews(
	allEnvs []model.JdVisualAssetSnapshotEnv,
	anchor model.JdVisualAssetSnapshotEnv,
	seedKey string,
) []model.JdVisualAssetSnapshotEnv {
	gid := strings.TrimSpace(anchor.SceneGroupID)
	if gid == "" {
		return nil
	}
	anchorIndoor := anchor.IsIndoor != nil && *anchor.IsIndoor
	anchorMode := strings.TrimSpace(anchor.ProductMode)
	siblings := make([]model.JdVisualAssetSnapshotEnv, 0)
	for _, e := range allEnvs {
		if strings.TrimSpace(e.SceneGroupID) != gid {
			continue
		}
		if anchorMode != "" && !strings.EqualFold(strings.TrimSpace(e.ProductMode), anchorMode) {
			continue
		}
		eIndoor := e.IsIndoor != nil && *e.IsIndoor
		if eIndoor != anchorIndoor {
			continue
		}
		siblings = append(siblings, e)
	}
	sort.Slice(siblings, func(i, j int) bool {
		if siblings[i].ViewIndex != siblings[j].ViewIndex {
			return siblings[i].ViewIndex < siblings[j].ViewIndex
		}
		return siblings[i].AssetUID < siblings[j].AssetUID
	})
	distinct := make([]model.JdVisualAssetSnapshotEnv, 0, len(siblings))
	seenVI := make(map[int]bool, len(siblings))
	for _, e := range siblings {
		vi := e.ViewIndex
		if vi <= 0 {
			vi = 1
		}
		if !seenVI[vi] {
			seenVI[vi] = true
			distinct = append(distinct, e)
		}
	}
	if len(distinct) <= 4 {
		return distinct
	}
	// 大于 4 张时基于 seedKey 确定性无放回抽取 4 张不重复视角并保持 view_index 升序
	indices := make([]int, len(distinct))
	for i := range indices {
		indices[i] = i
	}
	for i := len(indices) - 1; i > 0; i-- {
		sum := sha1.Sum([]byte(fmt.Sprintf("%s:%s:%d", gid, seedKey, i)))
		v := uint32(sum[0])<<24 | uint32(sum[1])<<16 | uint32(sum[2])<<8 | uint32(sum[3])
		j := int(v) % (i + 1)
		indices[i], indices[j] = indices[j], indices[i]
	}
	pickedIdx := append([]int(nil), indices[:4]...)
	sort.Ints(pickedIdx)
	out := make([]model.JdVisualAssetSnapshotEnv, 4)
	for i, idx := range pickedIdx {
		out[i] = distinct[idx]
	}
	return out
}

func applyVlmReintegrationResult(
	parsed *vlmOrchestrateReintegrationResp,
	usedModel string,
	snap *model.JdVisualAssetSnapshot,
	out *rawPromptOrchestratorStdout,
	effEnvMode string,
	bodyZone string,
	hasBack bool,
	shotsPlan *[]JdOrchestratorShotPlan,
	singlePrompts map[string]string,
	enrichedSel map[string]any,
) *vlmStage2Summary {
	if parsed == nil || out == nil || shotsPlan == nil || len(*shotsPlan) == 0 {
		return nil
	}
	if parsed.Decision == "SKIP" {
		return &vlmStage2Summary{
			Skipped:            true,
			SkipReason:         firstNonEmptySkillText(strings.TrimSpace(parsed.SkipReason), "多模态看图核验判定当前视觉资产库暂无匹配场景"),
			MultimodalUsed:     true,
			PromptGenModel:     usedModel,
			ProductVisualFacts: strings.TrimSpace(parsed.ProductVisualFacts),
			EnvVisualFacts:     strings.TrimSpace(parsed.EnvVisualFacts),
		}
	}

	envByUID := make(map[string]model.JdVisualAssetSnapshotEnv)
	poseByUID := make(map[string]model.JdVisualAssetSnapshotPose)
	if snap != nil {
		for _, e := range snap.EnvSheets {
			envByUID[e.AssetUID] = e
		}
		for _, p := range snap.Poses {
			poseByUID[p.AssetUID] = p
		}
	}

	// 1. 若多模态改选了更匹配的空镜 UID，先校验 ProductMode 与 multi_angle >=4 张一致性，再同步刷新 shotsPlan 与 enrichedSel
	origEnvUID := strings.TrimSpace((*shotsPlan)[0].EnvUID)
	origGroupID := strings.TrimSpace((*shotsPlan)[0].SceneGroupID)
	if origGroupID == "" && origEnvUID != "" {
		if origEnv, ok := envByUID[origEnvUID]; ok {
			origGroupID = strings.TrimSpace(origEnv.SceneGroupID)
		}
	}
	envVisualFacts := strings.TrimSpace(parsed.EnvVisualFacts)
	if selEnv := strings.TrimSpace(parsed.SelectedEnvUID); selEnv != "" {
		if newEnv, ok := envByUID[selEnv]; ok && selEnv != origEnvUID {
			outMode := strings.TrimSpace(out.ProductMode)
			envModeMatch := outMode == "" || strings.EqualFold(strings.TrimSpace(newEnv.ProductMode), outMode)
			var groupViews []model.JdVisualAssetSnapshotEnv
			groupEligible := true
			if effEnvMode == "multi_angle" && strings.TrimSpace(newEnv.SceneGroupID) != "" && snap != nil {
				seedHex := ""
				if out.SampledColor != nil {
					seedHex = fmt.Sprint(out.SampledColor["hex"])
				}
				groupViews = selectHomogeneousGroupFourViews(snap.EnvSheets, newEnv, fmt.Sprintf("%s:%s", newEnv.SceneGroupID, seedHex))
				if len(groupViews) < 4 {
					if !(len(groupViews) >= 1 && strings.EqualFold(strings.TrimSpace(newEnv.EnvVariant), "single")) {
						groupEligible = false
					}
				}
			}
			if envModeMatch && groupEligible {
				newGroupID := strings.TrimSpace(newEnv.SceneGroupID)
				if newGroupID != origGroupID || (newGroupID == "" && origGroupID == "") {
					// 跨空镜组切换后，原 Stage-2 VLM 对旧空镜提取的 env_visual_facts 已失效，必须清空以防污染新 @图4
					envVisualFacts = ""
				}
				cleanedNewTitle := cleanJdEnvTitle(newEnv.Title)
				out.EnvSheetPath = newEnv.FilePath
				enrichedSel["env_uid"] = newEnv.AssetUID
				enrichedSel["env_url"] = newEnv.FileURL
				enrichedSel["env_variant"] = newEnv.EnvVariant
				enrichedSel["env_sheet"] = map[string]any{
					"assetUid":       newEnv.AssetUID,
					"title":          cleanedNewTitle,
					"sceneGroupId":   newEnv.SceneGroupID,
					"scene_group_id": newEnv.SceneGroupID,
					"viewIndex":      newEnv.ViewIndex,
					"view_index":     newEnv.ViewIndex,
					"lightingTag":    newEnv.LightingTag,
					"lighting_tag":   newEnv.LightingTag,
					"envVariant":     newEnv.EnvVariant,
					"env_variant":    newEnv.EnvVariant,
					"sceneTags":      newEnv.SceneTags,
					"scene_tags":     newEnv.SceneTags,
					"fileUrl":        newEnv.FileURL,
					"file_url":       newEnv.FileURL,
				}
				for i := range *shotsPlan {
					pick := newEnv
					if len(groupViews) > 0 {
						pick = groupViews[i%len(groupViews)]
					}
					(*shotsPlan)[i].EnvUID = pick.AssetUID
					(*shotsPlan)[i].EnvPath = pick.FilePath
					(*shotsPlan)[i].EnvURL = pick.FileURL
					(*shotsPlan)[i].EnvTitle = cleanJdEnvTitle(pick.Title)
					(*shotsPlan)[i].SceneGroupID = pick.SceneGroupID
					(*shotsPlan)[i].ViewIndex = pick.ViewIndex
					(*shotsPlan)[i].LightingTag = pick.LightingTag
					(*shotsPlan)[i].EnvVariant = pick.EnvVariant
				}
				envGroupViews, envList := buildSelectedEnvViewsFromShots(*shotsPlan, envByUID)
				if len(envGroupViews) > 0 {
					enrichedSel["env_group_views"] = envGroupViews
				}
				if len(envList) > 0 {
					enrichedSel["env_sheets"] = envList
				}
			}
		}
	}

	// 2. 若空镜无真实座椅且模型要求踢除坐姿线稿，则替换为非坐姿候选
	if parsed.ReplaceSeatedPoses && out.ProductMode != "object" && snap != nil {
		usedUIDs := make(map[string]bool)
		for _, sp := range *shotsPlan {
			if sp.PoseUID != "" && !isSeatedPoseForReplace(sp, poseByUID) {
				usedUIDs[sp.PoseUID] = true
			}
		}
		replaced := false
		for i := range *shotsPlan {
			if !isSeatedPoseForReplace((*shotsPlan)[i], poseByUID) {
				continue
			}
			for _, cand := range snap.Poses {
				if usedUIDs[cand.AssetUID] || cand.RequiresSeating || cand.HasBakedBench || strings.EqualFold(cand.ShotScale, "SEATED_FULL") {
					continue
				}
				if !hasBack && cand.HasBackPose {
					continue
				}
				if strings.EqualFold(cand.ProductMode, "object") || (bodyZone != "" && cand.BodyZone != "" && !strings.EqualFold(cand.BodyZone, bodyZone)) {
					continue
				}
				usedUIDs[cand.AssetUID] = true
				(*shotsPlan)[i].PoseUID = cand.AssetUID
				(*shotsPlan)[i].PosePath = cand.FilePath
				(*shotsPlan)[i].PoseURL = cand.FileURL
				if cand.ShotScale != "" {
					(*shotsPlan)[i].ShotScale = cand.ShotScale
				}
				if i < len(out.PosePaths) {
					out.PosePaths[i] = cand.FilePath
				}
				replaced = true
				break
			}
		}
		if replaced {
			poseUIDs := make([]string, 0, len(*shotsPlan))
			poseURLs := make([]string, 0, len(*shotsPlan))
			posesList := make([]map[string]any, 0, len(*shotsPlan))
			for _, sp := range *shotsPlan {
				if sp.PoseUID == "" {
					continue
				}
				poseUIDs = append(poseUIDs, sp.PoseUID)
				poseURLs = append(poseURLs, sp.PoseURL)
				if p, ok := poseByUID[sp.PoseUID]; ok {
					posesList = append(posesList, map[string]any{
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
			enrichedSel["pose_uids"] = poseUIDs
			enrichedSel["pose_urls"] = poseURLs
			enrichedSel["poses"] = posesList
		}
	}

	// 3. 保留视线与动作元数据细化（不再用 Stage-2 VLM 自由覆写 sp.Prompt，避免丢失 @图N 或串号）
	hasGazeOverride := false
	hasActOverride := false
	shotByIdx := make(map[int]vlmOrchestrateShotResp, len(parsed.Shots))
	for _, sItem := range parsed.Shots {
		if sItem.ShotIndex > 0 {
			shotByIdx[sItem.ShotIndex] = sItem
		}
	}
	for i := range *shotsPlan {
		sp := &(*shotsPlan)[i]
		sItem, ok := shotByIdx[sp.ShotIndex]
		if !ok && i < len(parsed.Shots) {
			sItem = parsed.Shots[i]
			ok = true
		}
		if !ok {
			continue
		}
		if hg := strings.TrimSpace(sItem.HeadAndGaze); hg != "" {
			sp.HeadAndGaze = hg
			hasGazeOverride = true
		}
		if ah := strings.TrimSpace(sItem.ActionAndHands); ah != "" {
			sp.ActionAndHands = ah
			hasActOverride = true
		}
	}

	return &vlmStage2Summary{
		Skipped:                false,
		MultimodalUsed:         true,
		PromptGenModel:         usedModel,
		HasVisibleLogo:         parsed.HasVisibleLogo,
		LogoDesc:               sanitizeJdSkuNoiseForPrompt(parsed.LogoDesc),
		ProductVisualFacts:     sanitizeJdSkuNoiseForPrompt(parsed.ProductVisualFacts),
		EnvVisualFacts:         envVisualFacts,
		SelectedEnvUID:         strings.TrimSpace(parsed.SelectedEnvUID),
		ReplaceSeatedPoses:     parsed.ReplaceSeatedPoses,
		HasShotGazeOverrides:   hasGazeOverride,
		HasShotActionOverrides: hasActOverride,
	}
}

func fileToCompactVisionDataURI(path string, maxSide int) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return compactRawImageForVision(raw, maxSide)
}

func compactDataURIForVision(uri string, maxSide int) string {
	idx := strings.Index(uri, ";base64,")
	if idx < 0 {
		return uri
	}
	raw, err := base64.StdEncoding.DecodeString(uri[idx+len(";base64,"):])
	if err != nil || len(raw) == 0 {
		return uri
	}
	compact, cErr := compactRawImageForVision(raw, maxSide)
	if cErr != nil || compact == "" {
		return uri
	}
	return compact
}

func compactRawImageForVision(raw []byte, maxSide int) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("empty image bytes")
	}
	if maxSide <= 0 {
		maxSide = 1024
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		// 保留原始格式兜底，避免 mock 测试中的非标准小图片或未知编码失败
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return "", errors.New("invalid image dimensions")
	}
	target := src
	if w > maxSide || h > maxSide {
		var dstW, dstH int
		if w >= h {
			dstW = maxSide
			dstH = int(float64(h) * float64(maxSide) / float64(w))
		} else {
			dstH = maxSide
			dstW = int(float64(w) * float64(maxSide) / float64(h))
		}
		if dstW < 1 {
			dstW = 1
		}
		if dstH < 1 {
			dstH = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
		target = dst
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, target, &jpeg.Options{Quality: 85}); err != nil {
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
