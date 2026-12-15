package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
)

var (
	legacyPictureTagRe    = regexp.MustCompile(`(?i)<Picture\s*(\d+)>`)
	atPictureRefRe        = regexp.MustCompile(`@图(\d+)`)
	envTitleSuffixViewRe  = regexp.MustCompile(`(?i)[·•\-—|/]*\s*[（(]?\s*(?:第\s*)?(?:视角|机位)\s*\d+(?:\s*/\s*\d+)?\s*[）)]?\s*$`)
	envTitleSuffixNthRe   = regexp.MustCompile(`[·•\-—|/]*\s*[（(]?\s*第\s*\d+\s*/\s*\d+\s*视角\s*[）)]?\s*$`)
	envTitleSuffixVRe     = regexp.MustCompile(`(?i)[·•\-—|/]+\s*V\d+\s*$`)
	envTitleSuffixRatioRe = regexp.MustCompile(`\s*[（(]\s*(?:第\s*)?\d+\s*/\s*\d+\s*(?:视角)?\s*[）)]\s*$`)
	skuPromptNoiseRe      = regexp.MustCompile(`(?i)(?:定制工作服|工作服定制|工作服|企业定制|团购定制|团建定制|刺绣定制|定制图案|定制\s*logo|logo\s*定制|印字\s*logo|印\s*logo|可印\s*logo|免费印字|免费印标|免费绣字|可印字|印字|加印|定制|班服|文化衫|京东奥莱|官方旗舰|正品保障)`)
	skuSizeBracketRe      = regexp.MustCompile(`(?i)[（(][^）)]*(?:尺码|均码|大码|码数|选码|建议|斤|款号|货号|S[-~/]?\d*XL|M/L|偏小|偏大)[^）)]*[）)]`)
	skuTrailingSizeRe     = regexp.MustCompile(`(?i)^(?:[2-6]?XL|XXXL|XXL|XS|均码|[SML]码?)$`)
)

func stripTrailingApparelSize(s string) string {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return s
	}
	last := fields[len(fields)-1]
	if !skuTrailingSizeRe.MatchString(last) {
		return s
	}
	prev := fields[len(fields)-2]
	for _, keepCtx := range []string{"字母", "印有", "刺绣", "标识", "徽标", "型号", "款号", "系列", "字样", "编号"} {
		if strings.HasSuffix(prev, keepCtx) {
			return s
		}
	}
	return strings.Join(fields[:len(fields)-1], " ")
}

// sanitizeJdSafetyPromptTerms 对触发海外模型内容安全误杀的未成年人字面/战术/无头等词汇做脱敏替身处理，仅在生图 Prompt 发出阶段调用，不影响商品库分类与年龄路由判定。
func sanitizeJdSafetyPromptTerms(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"初中生", "校园日常",
		"高中生", "校园日常",
		"小学生", "日常便携",
		"男童", "轻量便携",
		"女童", "轻量便携",
		"儿童", "轻量小巧",
		"青少年", "青年日常",
		"少女", "日常感",
		"作战", "功能户外",
		"无头局部特写", "贴近局部细节特写",
		"无头局部", "贴近局部细节",
	)
	s = replacer.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// sanitizeJdSkuNoiseForPrompt 清理传入多视图与生图编排中的定制/印字/促销噪音词，避免生图模型在素面衣服上幻想乱码文字，同时保护真实字母标（如 N / NY / B5）。
func sanitizeJdSkuNoiseForPrompt(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = skuSizeBracketRe.ReplaceAllString(s, " ")
	s = skuPromptNoiseRe.ReplaceAllString(s, " ")
	s = stripTrailingApparelSize(strings.TrimSpace(s))
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, " ·•-—|/")
}

func isPlainJdLogoFact(logoFact string) bool {
	lf := strings.TrimSpace(logoFact)
	if lf == "" {
		return false
	}
	positiveMarkers := []string{
		"带有", "印有", "绣有", "配有", "饰有", "刻有", "贴有",
		"丝印", "刺绣", "胶印", "压印", "浮雕", "织唛", "皮牌",
		"铭牌", "徽章", "胸标", "袖标", "鞋舌标", "鞋侧标", "字样", "字母",
	}
	negWords := []string{"无", "不含", "没有", "未见", "非"}
	for _, marker := range positiveMarkers {
		start := 0
		for {
			rel := strings.Index(lf[start:], marker)
			if rel < 0 {
				break
			}
			abs := start + rel
			prefixRunes := []rune(lf[:abs])
			if len(prefixRunes) > 12 {
				prefixRunes = prefixRunes[len(prefixRunes)-12:]
			}
			clause := string(prefixRunes)
			for _, sep := range []string{"，", ",", "。", "；", ";", "（", "(", "\n"} {
				if sIdx := strings.LastIndex(clause, sep); sIdx >= 0 {
					clause = clause[sIdx+len(sep):]
				}
			}
			negated := false
			for _, nw := range negWords {
				if strings.Contains(clause, nw) {
					negated = true
					break
				}
			}
			if !negated {
				return false
			}
			start = abs + len(marker)
		}
	}
	for _, plainKw := range []string{
		"纯素面", "无外露Logo", "无外露logo", "无外露标识",
		"无Logo", "无logo", "无商标", "无标志", "无印花", "无任何标识",
	} {
		if strings.Contains(lf, plainKw) {
			return true
		}
	}
	return false
}

func isGenericJdMultiviewSummary(summary string, rawSkuName string) bool {
	s := strings.TrimSpace(summary)
	if s == "" {
		return true
	}
	if strings.Contains(s, "编译 16:9 多视图") || strings.Contains(s, "编译16:9多视图") {
		return true
	}
	if skuPromptNoiseRe.MatchString(s) {
		return true
	}
	norm := strings.TrimSpace(strings.TrimSuffix(s, "；无背面实证，已锁定禁造背面"))
	if raw := strings.TrimSpace(rawSkuName); raw != "" && norm == raw {
		return true
	}
	return false
}

func buildRichJdMultiviewSummary(spec *jdMultiviewSpec, logoFact string) string {
	if spec == nil {
		return ""
	}
	parts := make([]string, 0, 4)
	for _, item := range []string{
		sanitizeJdSkuNoiseForPrompt(spec.Colors),
		sanitizeJdSkuNoiseForPrompt(spec.Structure),
		sanitizeJdSkuNoiseForPrompt(spec.Materials),
		sanitizeJdSkuNoiseForPrompt(logoFact),
		sanitizeJdSkuNoiseForPrompt(spec.ProductTextFact),
	} {
		item = strings.TrimSpace(item)
		if item != "" && !strings.Contains(item, "严格锁定参考图") {
			parts = append(parts, item)
		}
	}
	return strings.Join(parts, "；")
}

func cleanJdEnvTitle(title string) string {
	s := strings.TrimSpace(title)
	if s == "" {
		return ""
	}
	for _, re := range []*regexp.Regexp{envTitleSuffixViewRe, envTitleSuffixNthRe, envTitleSuffixVRe, envTitleSuffixRatioRe} {
		s = re.ReplaceAllString(s, "")
	}
	return strings.Trim(strings.TrimSpace(s), "·•-—|/")
}

func buildSelectedEnvViewsFromShots(shotsPlan []JdOrchestratorShotPlan, envByUID map[string]model.JdVisualAssetSnapshotEnv) ([]map[string]any, []map[string]any) {
	if len(shotsPlan) == 0 {
		return nil, nil
	}
	envGroupViews := make([]map[string]any, 0, 4)
	envList := make([]map[string]any, 0, len(shotsPlan))
	seenEnv := make(map[string]bool, len(shotsPlan))
	for _, sp := range shotsPlan {
		eUID := strings.TrimSpace(sp.EnvUID)
		if eUID == "" {
			continue
		}
		var item map[string]any
		if e, ok := envByUID[eUID]; ok {
			title := firstNonEmptySkillText(cleanJdEnvTitle(sp.EnvTitle), cleanJdEnvTitle(e.Title), strings.TrimSpace(e.Title))
			item = map[string]any{
				"assetUid":       e.AssetUID,
				"asset_uid":      e.AssetUID,
				"title":          title,
				"sceneGroupId":   e.SceneGroupID,
				"scene_group_id": e.SceneGroupID,
				"viewIndex":      e.ViewIndex,
				"view_index":     e.ViewIndex,
				"lightingTag":    e.LightingTag,
				"lighting_tag":   e.LightingTag,
				"envVariant":     e.EnvVariant,
				"env_variant":    e.EnvVariant,
				"sceneTags":      e.SceneTags,
				"scene_tags":     e.SceneTags,
				"fileUrl":        e.FileURL,
				"file_url":       e.FileURL,
			}
		} else {
			title := cleanJdEnvTitle(sp.EnvTitle)
			item = map[string]any{
				"assetUid":       eUID,
				"asset_uid":      eUID,
				"title":          title,
				"sceneGroupId":   sp.SceneGroupID,
				"scene_group_id": sp.SceneGroupID,
				"viewIndex":      sp.ViewIndex,
				"view_index":     sp.ViewIndex,
				"lightingTag":    sp.LightingTag,
				"lighting_tag":   sp.LightingTag,
				"envVariant":     sp.EnvVariant,
				"env_variant":    sp.EnvVariant,
				"fileUrl":        sp.EnvURL,
				"file_url":       sp.EnvURL,
			}
		}
		if len(envGroupViews) < 4 {
			envGroupViews = append(envGroupViews, item)
		}
		if !seenEnv[eUID] {
			seenEnv[eUID] = true
			envList = append(envList, item)
		}
	}
	if origLen := len(envGroupViews); origLen > 0 && origLen < 4 {
		for len(envGroupViews) < 4 {
			envGroupViews = append(envGroupViews, envGroupViews[len(envGroupViews)%origLen])
		}
	}
	return envGroupViews, envList
}

func defaultPhotographerZoomByScale(shotScale string) (string, string, string) {
	switch strings.ToUpper(strings.TrimSpace(shotScale)) {
	case "LOW_ANGLE_SHOE":
		return "0.7x", "18mm f/2.8", "贴地微仰三分鞋型"
	case "FULL_BODY":
		return "1x", "26mm f/4.0", "左/右三分全身 + 30%顶留白"
	case "SEATED_FULL":
		return "1.2x", "30mm f/2.8", "三分坐姿 + 对角线显腿长"
	case "THREE_QUARTER":
		return "1.5x", "35mm f/2.2", "三分站位 + 视线侧留白"
	case "CHEST_HALF", "HEAD_CLOSEUP":
		return "2x", "50mm f/2.2", "黄金人像半身 + 柔和虚化"
	case "HAND_DETAIL":
		return "2.5x", "60mm f/2.0", "手部交互微距斜构图"
	case "OBJ_HERO":
		return "1x", "26mm f/2.8", "三分台面居中留白"
	case "OBJ_HAND":
		return "1.5x", "35mm f/2.2", "单手近景特写斜构图"
	case "OBJ_SIDE45":
		return "1.5x", "35mm f/2.4", "45°侧角挂载实拍"
	case "MACRO_DETAIL", "OBJ_MACRO":
		return "3x", "75mm f/2.0", "局部质感微距压缩"
	default:
		return "1.5x", "35mm f/2.4", "三分法自然呼吸留白"
	}
}

func resolveComposedPreviewFileURL(localPath, visualAssetsRoot string) string {
	cleanPath := filepath.Clean(strings.TrimSpace(localPath))
	if cleanPath == "" || cleanPath == "." {
		return ""
	}
	st, err := os.Stat(cleanPath)
	if err != nil || st.IsDir() {
		return ""
	}
	previewRoot := filepath.Clean(filepath.Join(visualAssetsRoot, "composed_preview"))
	rel, err := filepath.Rel(previewRoot, cleanPath)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
		return ""
	}
	slashRel := filepath.ToSlash(rel)
	segs := strings.Split(slashRel, "/")
	if len(segs) == 1 {
		return buildVisualAssetFileURL("composed_preview", segs[0])
	}
	if len(segs) == 2 {
		return buildVisualAssetGroupFileURL("composed_preview", segs[0], segs[1])
	}
	return ""
}

// ensureSelectedAssetsLocalAndRecomposeIfNeeded 检查首轮编排选中的资产是否在本地热缓存；若存在已淘汰冷资产则并发回源后重跑一次确定性编排。
func (s *Server) ensureSelectedAssetsLocalAndRecomposeIfNeeded(
	ctx context.Context,
	scriptPath string,
	payload map[string]any,
	out *rawPromptOrchestratorStdout,
	snap *model.JdVisualAssetSnapshot,
) (*rawPromptOrchestratorStdout, *model.JdVisualAssetSnapshot) {
	if s == nil || s.store == nil || out == nil {
		return out, snap
	}
	uids := make([]string, 0, 12)
	seen := make(map[string]struct{}, 12)
	addUID := func(u string) {
		t := strings.TrimSpace(u)
		if t == "" {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		uids = append(uids, t)
	}
	if len(out.Persona) > 0 {
		if po, ok := out.Persona["prompt_only"].(bool); !ok || !po {
			addUID(jsonStringField(out.Persona, "asset_uid"))
		}
	}
	if len(out.SelectedAssets) > 0 {
		addUID(jsonStringField(out.SelectedAssets, "env_uid"))
		if rawList, ok := out.SelectedAssets["pose_uids"].([]any); ok {
			for _, v := range rawList {
				if sv, ok2 := v.(string); ok2 {
					addUID(sv)
				}
			}
		}
	}
	for _, sp := range out.ShotsPlan {
		addUID(sp.PoseUID)
		addUID(sp.EnvUID)
	}
	if len(uids) == 0 {
		return out, snap
	}

	var (
		needRecompose   bool
		needSnapRefresh bool
		mu              sync.Mutex
		wg              sync.WaitGroup
	)
	for _, uid := range uids {
		var asset *model.JdVisualAssetItem
		if it, err := s.store.GetJdVisualAssetByUID(uid); err == nil && it != nil {
			asset = it
		} else {
			for _, prefix := range []string{"pose", "env", "persona", "color"} {
				if it := s.lookupVisualAssetByAnyUID(prefix, uid); it != nil {
					asset = it
					break
				}
			}
		}
		if asset == nil {
			continue
		}
		fp := strings.TrimSpace(asset.FilePath)
		if fp != "" {
			if st, sErr := os.Stat(fp); sErr == nil && !st.IsDir() && st.Size() > 0 {
				s.touchJdLocalAssetCache(fp)
				continue
			}
		}
		if !isHTTPURL(asset.FileURL) && extractObjectKeyFromMetaJSON(asset.MetaJSON) == "" {
			continue
		}
		wg.Add(1)
		go func(it model.JdVisualAssetItem) {
			defer wg.Done()
			localPath, lErr := s.EnsureVisualAssetLocal(ctx, it)
			if lErr != nil || localPath == "" {
				return
			}
			mu.Lock()
			needRecompose = true
			meta := map[string]any{}
			if strings.TrimSpace(it.MetaJSON) != "" {
				_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			}
			meta["file_path"] = localPath
			if mb, mErr := json.Marshal(meta); mErr == nil {
				if s.store.UpdateJdVisualAssetStorageMeta(it.ID, localPath, it.FileURL, string(mb)) == nil {
					needSnapRefresh = true
				}
			}
			mu.Unlock()
		}(*asset)
	}
	wg.Wait()

	if needSnapRefresh {
		if refreshed, rErr := s.store.RefreshJdVisualAssetsSnapshot(); rErr == nil && refreshed != nil {
			snap = refreshed
		}
	}
	if !needRecompose {
		return out, snap
	}
	rePayload := make(map[string]any, len(payload)+2)
	for pk, pv := range payload {
		rePayload[pk] = pv
	}
	if len(out.ShotsPlan) > 0 {
		lockedPoses := make([]string, 0, len(out.ShotsPlan))
		lockedPoseSlots := make([]string, len(out.ShotsPlan))
		lockedEnvs := make([]string, 0, len(out.ShotsPlan))
		for i, sp := range out.ShotsPlan {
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
		if len(lockedPoses) == len(out.ShotsPlan) {
			rePayload["locked_pose_uids"] = lockedPoses
		}
		if len(lockedEnvs) == len(out.ShotsPlan) {
			rePayload["locked_env_uids"] = lockedEnvs
		}
	}
	out2, rErr := runJdPromptOrchestratorScript(ctx, scriptPath, rePayload)
	if rErr != nil {
		log.Printf("[jd-orchestrator] 冷资产回源后二次重排失败: sku=%v err=%v", payload["sku_id"], rErr)
		return out, snap
	}
	if out2 != nil && !(out2.Skipped || strings.EqualFold(strings.TrimSpace(out2.Status), "SKIPPED")) {
		return out2, snap
	}
	return out, snap
}

func populateJdShotComposedPreviewURLs(shotsPlan []JdOrchestratorShotPlan, visualAssetsRoot string) {
	for i := range shotsPlan {
		sp := &shotsPlan[i]
		if strings.TrimSpace(sp.ZoomFactor) == "" {
			zf, feq, comp := defaultPhotographerZoomByScale(sp.ShotScale)
			sp.ZoomFactor = zf
			if strings.TrimSpace(sp.FocalEquiv) == "" {
				sp.FocalEquiv = feq
			}
			if strings.TrimSpace(sp.CompositionRule) == "" {
				sp.CompositionRule = comp
			}
		}
		if sp.RecomposedPoseURL == "" && sp.RecomposedPosePath != "" {
			sp.RecomposedPoseURL = resolveComposedPreviewFileURL(sp.RecomposedPosePath, visualAssetsRoot)
		}
		if sp.ZoomedEnvURL == "" && sp.ZoomedEnvPath != "" {
			sp.ZoomedEnvURL = resolveComposedPreviewFileURL(sp.ZoomedEnvPath, visualAssetsRoot)
		}
		if sp.ViewfinderURL == "" && sp.ViewfinderPath != "" {
			sp.ViewfinderURL = resolveComposedPreviewFileURL(sp.ViewfinderPath, visualAssetsRoot)
		}
	}
}

type JdOrchestratorShotPlan struct {
	ShotIndex          int            `json:"shot_index"`
	ShotScale          string         `json:"shot_scale"`
	ShotLabel          string         `json:"shot_label"`
	CameraPitch        string         `json:"camera_pitch,omitempty"`
	CameraPitchLabel   string         `json:"camera_pitch_label,omitempty"`
	ZoomFactor         string         `json:"zoom_factor,omitempty"`
	FocalEquiv         string         `json:"focal_equiv,omitempty"`
	CompositionRule    string         `json:"composition_rule,omitempty"`
	AntiDefectGuards   []string       `json:"anti_defect_guards,omitempty"`
	BodyZone           string         `json:"body_zone,omitempty"`
	PoseUID            string         `json:"pose_uid,omitempty"`
	PosePath           string         `json:"pose_path,omitempty"`
	PoseURL            string         `json:"pose_url,omitempty"`
	RecomposedPosePath string         `json:"recomposed_pose_path,omitempty"`
	RecomposedPoseURL  string         `json:"recomposed_pose_url,omitempty"`
	EnvUID             string         `json:"env_uid,omitempty"`
	EnvPath            string         `json:"env_path,omitempty"`
	EnvURL             string         `json:"env_url,omitempty"`
	ZoomedEnvPath      string         `json:"zoomed_env_path,omitempty"`
	ZoomedEnvURL       string         `json:"zoomed_env_url,omitempty"`
	ViewfinderPath     string         `json:"viewfinder_path,omitempty"`
	ViewfinderURL      string         `json:"viewfinder_url,omitempty"`
	EnvTitle           string         `json:"env_title,omitempty"`
	SceneGroupID       string         `json:"scene_group_id,omitempty"`
	SpaceType          string         `json:"space_type,omitempty"`
	PoseFamily         string         `json:"pose_family,omitempty"`
	GazeMode           string         `json:"gaze_mode,omitempty"`
	ExpressionVibe     string         `json:"expression_vibe,omitempty"`
	PropTag            string         `json:"prop_tag,omitempty"`
	PropGenericDesc    string         `json:"prop_generic_desc,omitempty"`
	ViewIndex          int            `json:"view_index,omitempty"`
	LightingTag        string         `json:"lighting_tag,omitempty"`
	EnvVariant         string         `json:"env_variant,omitempty"`
	CameraRule         map[string]any `json:"camera_rule,omitempty"`
	LightingRule       map[string]any `json:"lighting_rule,omitempty"`
	HeadAndGaze        string         `json:"head_and_gaze,omitempty"`
	ActionAndHands     string         `json:"action_and_hands,omitempty"`
	UsePoseRef         *bool          `json:"use_pose_ref,omitempty"`
	UseEnvRef          *bool          `json:"use_env_ref,omitempty"`
	SlotStrategy       string         `json:"slot_strategy,omitempty"`
	IncludePersonaRef  bool           `json:"include_persona_ref"`
	RefRoles           []string       `json:"ref_roles,omitempty"`
	Prompt             string         `json:"prompt"`
	LiveOriginPrompt   string         `json:"live_origin_prompt,omitempty"`
	LiveAnchorPrompt   string         `json:"live_anchor_prompt,omitempty"`
}

type jdOrchestratorResult struct {
	Input              jdMultimodalFourGridInput
	Version            string
	Mode               string
	EnvMode            string
	EnvVariant         string
	BodyZone           string
	TargetAgeGroup     string
	PersonaImagePath   string
	UsedOrchestrator   bool
	Skipped            bool
	SkipReason         string
	MultimodalUsed     bool
	PromptGenModel     string
	ProductVisualFacts string
	EnvVisualFacts     string
	GarmentProfile     map[string]any
	FallbackReason     string
	SkillID            int64
	SkillName          string
	ProductMode        string
	ArchetypeID        string
	ArchetypeName      string
	OrthogonalDir      map[string]any
	SampledColor       map[string]any
	ColorRule          map[string]any
	SelectedAssets     map[string]any
	RecommendedLora    map[string]any
	CopywritingInput   map[string]any
	MultiviewMeta      map[string]any
	SinglePrompts      map[string]string
	ShotsPlan          []JdOrchestratorShotPlan
	PosePaths          []string
	EnvSheetPath       string
	PosePlanMode       string
	SlotStrategy       string
	SlotStrategyLabel  string
	SlotStrategyDesc   string
	PoseCount           int
	RefsCount           int
	QuotaStatusCode     int
	QuotaError          string
	SnapshotUpdatedAt   int64
	RecipeUID           string
	RecipeID            string
	RecipeTitle         string
	StyleCluster        string
	SensorPreset        string
	ToneKey             string
	ColorDNA            *RecipeColorDNA
	MicroVariantApplied map[string]string
	EmptyGridPath       string
	EmptyGridURL        string
	EmptyPanelPaths     []string
	EmptyPanelURLs      []string
	PersonaUID          string
	SelectedPersona     map[string]any
	SingleRepairPrompts []string
}

type rawPromptOrchestratorStdout struct {
	Status              string                   `json:"status"`
	Skipped             bool                     `json:"skipped"`
	SkipReason          string                   `json:"skip_reason"`
	Version             string                   `json:"version"`
	Mode                string                   `json:"mode"`
	EnvMode             string                   `json:"env_mode"`
	EnvVariant          string                   `json:"env_variant"`
	FusionMode          string                   `json:"fusion_mode"`
	PosePlanMode        string                   `json:"pose_plan_mode"`
	SlotStrategy        string                   `json:"slot_strategy"`
	SlotStrategyLabel   string                   `json:"slot_strategy_label"`
	SlotStrategyDesc    string                   `json:"slot_strategy_desc"`
	SlotIndex           int                      `json:"slot_index"`
	ProductMode         string                   `json:"product_mode"`
	BodyZone            string                   `json:"body_zone"`
	TargetAgeGroup      string                   `json:"target_age_group"`
	GarmentProfile      map[string]any           `json:"garment_profile"`
	PersonaImagePath    string                   `json:"persona_image_path"`
	OrthogonalDirection map[string]any           `json:"orthogonal_direction"`
	ArchetypeID         string                   `json:"archetype_id"`
	ArchetypeName       string                   `json:"archetype_name"`
	SampledColor        map[string]any           `json:"sampled_color"`
	ColorHarmonyRule    map[string]any           `json:"color_harmony_rule"`
	Persona             map[string]any           `json:"persona"`
	CameraLighting      map[string]any           `json:"camera_lighting"`
	CameraRule          map[string]any           `json:"camera_rule"`
	LightingRule        map[string]any           `json:"lighting_rule"`
	MultiviewMeta       map[string]any           `json:"multiview_meta"`
	GridPrompt          string                   `json:"grid_prompt"`
	SinglePrompts       map[string]string        `json:"single_prompts"`
	ShotsPlan           []JdOrchestratorShotPlan `json:"shots_plan"`
	ComposeWarnings     []string                 `json:"compose_warnings"`
	PosePaths           []string                 `json:"pose_paths"`
	ComposedPose2x2Path string                   `json:"composed_pose_2x2_path"`
	EnvSheetPath        string                   `json:"env_sheet_path"`
	SelectedAssets      map[string]any           `json:"selected_assets"`
	CandidateEnvs       []map[string]any         `json:"candidate_envs"`
	CandidatePoses      []map[string]any         `json:"candidate_poses"`
	VlmReintegrationCtx map[string]any           `json:"vlm_reintegration_context"`
	RecommendedLora     map[string]any           `json:"recommended_lora"`
	CopywritingInput    map[string]any           `json:"copywriting_input"`
	RecipeUID           string                   `json:"recipe_uid"`
	RecipeID            string                   `json:"recipe_id"`
	RecipeTitle         string                   `json:"recipe_title"`
	CategoryDomain      string                   `json:"category_domain"`
	StyleCluster        string                   `json:"style_cluster"`
	SensorPreset        string                   `json:"sensor_preset"`
	ToneKey                 string            `json:"tone_key"`
	ColorDNA                *RecipeColorDNA   `json:"color_dna"`
	MicroVariantApplied     map[string]string `json:"micro_variant_applied"`
	SingleRepairPrompts     []string          `json:"single_repair_prompts"`
	SelectedEmptyGridPath   string            `json:"selected_empty_grid_path"`
	SelectedEmptyGridURL    string            `json:"selected_empty_grid_url"`
	SelectedEmptyPanelPaths []string          `json:"selected_empty_panel_paths"`
	SelectedEmptyPanelURLs  []string          `json:"selected_empty_panel_urls"`
	SelectedPersona         map[string]any    `json:"selected_persona"`
}

func (s *Server) findJdPromptOrchestratorScriptPath(promptSkill *model.CenterSkill) string {
	if promptSkill != nil {
		if dir := s.resolveSkillStorageDir(*promptSkill); dir != "" {
			p := filepath.Join(dir, "scripts", "prompt_orchestrator.py")
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
			// 绑定了专属 StorageDir 但缺失脚本时直接返回空串触发 fallback-1ref，避免误落到仓库内置脚本
			return ""
		}
	}
	candidates := make([]string, 0, 6)
	if s != nil && s.store != nil {
		candidates = append(candidates,
			filepath.Join(s.store.DataDir(), "uploads", "skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"),
			filepath.Join(s.store.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"),
		)
	}
	if promptSkill == nil {
		candidates = append(candidates,
			filepath.Join("builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"),
			filepath.Join("internal", "server", "builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"),
			filepath.Join("backend", "internal", "server", "builtin_skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"),
		)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// 若运行时尚未挂载技能文件，仅在未指定专属 Skill 时从内置 embed.FS 兜底释放脚本及默认资产库到 DataDir
	if promptSkill == nil && s != nil && s.store != nil {
		if raw := mustReadEmbeddedSkillFile(SkillCodeJdGraphicPromptOrchestrator, "scripts/prompt_orchestrator.py"); raw != "" {
			baseDir := filepath.Join(s.store.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator)
			dst := filepath.Join(baseDir, "scripts", "prompt_orchestrator.py")
			if defAssets := mustReadEmbeddedSkillFile(SkillCodeJdGraphicPromptOrchestrator, "resources/default_assets.json"); defAssets != "" {
				defDst := filepath.Join(baseDir, "resources", "default_assets.json")
				if _, sErr := os.Stat(defDst); sErr != nil {
					_ = os.MkdirAll(filepath.Dir(defDst), 0o755)
					_ = os.WriteFile(defDst, []byte(defAssets), 0o644)
				}
			}
			if os.MkdirAll(filepath.Dir(dst), 0o755) == nil && os.WriteFile(dst, []byte(raw), 0o755) == nil {
				return dst
			}
		}
	}
	return ""
}

func (s *Server) resolveJdSkuMultiviewLocalPath(skuID int64, mvURL string) string {
	u := strings.TrimSpace(mvURL)
	if u == "" || s == nil || s.store == nil {
		return ""
	}
	if strings.HasPrefix(u, "/api/jd/graphic/sku-files/") {
		rel := strings.TrimPrefix(u, "/api/jd/graphic/sku-files/")
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		parts := strings.SplitN(rel, "/", 2)
		if len(parts) != 2 {
			return ""
		}
		idPart := strings.TrimSpace(parts[0])
		if idPart == "" && skuID > 0 {
			idPart = strconv.FormatInt(skuID, 10)
		}
		safeName := filepath.Base(parts[1])
		root := filepath.Clean(filepath.Join(s.store.DataDir(), "jd_sku_pool"))
		full := filepath.Clean(filepath.Join(root, idPart, safeName))
		if !strings.HasPrefix(full, root+string(filepath.Separator)) {
			return ""
		}
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			return full
		}
	}
	return ""
}

// findCachedJdSkuMultiviewLocalPath 仅检查本地磁盘缓存中是否已存在多视图文件（绝不触发网络回源）。
func (s *Server) findCachedJdSkuMultiviewLocalPath(skuID int64, mvURL string) string {
	if p := s.resolveJdSkuMultiviewLocalPath(skuID, mvURL); p != "" {
		return p
	}
	u := strings.TrimSpace(mvURL)
	if skuID <= 0 || !isHTTPURL(u) || s == nil || s.store == nil {
		return ""
	}
	baseName := filepath.Base(remoteBaseNameFromURL(u, ""))
	if baseName == "" || baseName == "." || baseName == ".." {
		return ""
	}
	skuRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(skuID, 10)))
	full := filepath.Clean(filepath.Join(skuRoot, baseName))
	if !strings.HasPrefix(full, skuRoot+string(filepath.Separator)) {
		return ""
	}
	if st, err := os.Stat(full); err == nil && !st.IsDir() && st.Size() > 0 {
		return full
	}
	return ""
}

func (s *Server) loadOrRefreshVisualAssetsSnapshot() (*model.JdVisualAssetSnapshot, string) {
	if s == nil || s.store == nil {
		return nil, ""
	}
	snapPath := s.store.JdVisualAssetsSnapshotPath()
	raw, err := os.ReadFile(snapPath)
	if err != nil {
		snap, rErr := s.store.RefreshJdVisualAssetsSnapshot()
		if rErr != nil {
			return nil, snapPath
		}
		return snap, snapPath
	}
	var snap model.JdVisualAssetSnapshot
	if json.Unmarshal(raw, &snap) != nil {
		return nil, snapPath
	}
	return &snap, snapPath
}

func runJdPromptOrchestratorScript(ctx context.Context, scriptPath string, payload map[string]any) (*rawPromptOrchestratorStdout, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return nil, errors.New("未找到 prompt_orchestrator.py 脚本")
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "python3", "-B", scriptPath, "orchestrate", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	outBytes := bytes.TrimSpace(stdout.Bytes())
	if len(outBytes) == 0 {
		if runErr != nil {
			return nil, fmt.Errorf("prompt_orchestrator.py 执行失败：%v (%s)", runErr, strings.TrimSpace(stderr.String()))
		}
		return nil, errors.New("prompt_orchestrator.py 未返回任何输出")
	}
	var out rawPromptOrchestratorStdout
	if err := json.Unmarshal(outBytes, &out); err != nil {
		return nil, fmt.Errorf("解析 prompt_orchestrator.py 输出 JSON 失败：%w", err)
	}
	if strings.EqualFold(strings.TrimSpace(out.Status), "SKIPPED") || out.Skipped {
		out.Skipped = true
		return &out, nil
	}
	if !strings.EqualFold(strings.TrimSpace(out.Status), "OK") || (strings.TrimSpace(out.GridPrompt) == "" && len(out.SinglePrompts) == 0 && len(out.ShotsPlan) == 0) {
		return nil, fmt.Errorf("prompt_orchestrator.py 返回非 OK 状态（status=%s）", out.Status)
	}
	return &out, nil
}

func runJdPromptRenderShotsScript(ctx context.Context, scriptPath string, payload map[string]any) ([]map[string]any, []string, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return nil, nil, errors.New("未找到 prompt_orchestrator.py 脚本")
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "python3", "-B", scriptPath, "render-shots", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	outBytes := bytes.TrimSpace(stdout.Bytes())
	if len(outBytes) == 0 {
		if runErr != nil {
			return nil, nil, fmt.Errorf("prompt_orchestrator.py render-shots 执行失败：%v (%s)", runErr, strings.TrimSpace(stderr.String()))
		}
		return nil, nil, errors.New("prompt_orchestrator.py render-shots 未返回任何输出")
	}
	var out struct {
		Status          string           `json:"status"`
		ShotsPlan       []map[string]any `json:"shots_plan"`
		ComposeWarnings []string         `json:"compose_warnings"`
	}
	if err := json.Unmarshal(outBytes, &out); err != nil {
		return nil, nil, fmt.Errorf("解析 render-shots 输出 JSON 失败：%w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(out.Status), "OK") {
		return nil, out.ComposeWarnings, fmt.Errorf("render-shots 返回非 OK 状态（status=%s）", out.Status)
	}
	composeDir := strings.TrimSpace(fmt.Sprint(payload["compose_out_dir"]))
	if composeDir != "" && composeDir != "<nil>" && len(out.ComposeWarnings) > 0 {
		hasV2 := false
		for _, sp := range out.ShotsPlan {
			if vp := strings.TrimSpace(fmt.Sprint(sp["viewfinder_path"])); vp != "" && vp != "<nil>" {
				hasV2 = true
				break
			}
		}
		if !hasV2 {
			return nil, out.ComposeWarnings, fmt.Errorf("render-shots 因缺少依赖或合成异常未产出 v2 取景图：%s", strings.Join(out.ComposeWarnings, "；"))
		}
	}
	return out.ShotsPlan, out.ComposeWarnings, nil
}

func matchSnapshotCardByID(cards []map[string]any, raw map[string]any) map[string]any {
	if len(cards) == 0 {
		return raw
	}
	targetID := strings.TrimSpace(jsonStringField(raw, "id"))
	targetUID := strings.TrimSpace(jsonStringField(raw, "asset_uid"))
	for _, c := range cards {
		cid := strings.TrimSpace(jsonStringField(c, "id"))
		cuid := strings.TrimSpace(jsonStringField(c, "asset_uid"))
		if (targetID != "" && cid == targetID) || (targetUID != "" && cuid == targetUID) {
			merged := make(map[string]any, len(c)+len(raw))
			for k, v := range c {
				merged[k] = v
			}
			for k, v := range raw {
				if v != nil && fmt.Sprint(v) != "" {
					merged[k] = v
				}
			}
			return merged
		}
	}
	return raw
}

func normalizeCardFileURLs(card map[string]any) map[string]any {
	if len(card) == 0 {
		return nil
	}
	out := make(map[string]any, len(card)+2)
	for k, v := range card {
		out[k] = v
	}
	furl := strings.TrimSpace(jsonStringField(out, "fileUrl"))
	if furl == "" {
		furl = strings.TrimSpace(jsonStringField(out, "file_url"))
	}
	if furl != "" {
		out["fileUrl"] = furl
		out["file_url"] = furl
	}
	return out
}

func enrichSelectedAssetsFromSnapshot(
	rawSel map[string]any,
	snap *model.JdVisualAssetSnapshot,
	persona, cam, lighting, colorRule map[string]any,
	colorBucket, prodMode string,
) map[string]any {
	sel := make(map[string]any, len(rawSel)+6)
	for k, v := range rawSel {
		sel[k] = v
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

	var poseUIDs []string
	if rawUIDs, ok := sel["pose_uids"].([]any); ok {
		for _, u := range rawUIDs {
			if s, ok2 := u.(string); ok2 && strings.TrimSpace(s) != "" {
				poseUIDs = append(poseUIDs, strings.TrimSpace(s))
			}
		}
	}
	var poseURLs []string
	if rawURLs, ok := sel["pose_urls"].([]any); ok {
		for _, u := range rawURLs {
			if s, ok2 := u.(string); ok2 {
				poseURLs = append(poseURLs, strings.TrimSpace(s))
			}
		}
	}

	posesList := make([]map[string]any, 0, len(poseUIDs))
	for i, uid := range poseUIDs {
		item := map[string]any{
			"assetUid": uid,
		}
		if p, ok := poseByUID[uid]; ok {
			item["title"] = p.Title
			item["slot"] = p.Slot
			item["bodyZone"] = p.BodyZone
			item["body_zone"] = p.BodyZone
			item["shotScale"] = p.ShotScale
			item["shot_scale"] = p.ShotScale
			item["catL3"] = p.CatL3
			item["cate3"] = p.CatL3
			item["productMode"] = p.ProductMode
			item["gender"] = p.Gender
			item["ageGroup"] = p.AgeGroup
			item["age_group"] = p.AgeGroup
			item["hasBackPose"] = p.HasBackPose
			item["headDirection"] = p.HeadDirection
			item["head_direction"] = p.HeadDirection
			item["sceneTags"] = p.SceneTags
			item["scene_tags"] = p.SceneTags
			item["expressionCue"] = p.ExpressionCue
			item["microActionCue"] = p.MicroActionCue
			item["promptText"] = p.ActionPromptCN
			item["action_prompt_cn"] = p.ActionPromptCN
			item["fileUrl"] = p.FileURL
			item["file_url"] = p.FileURL
		} else if i < len(poseURLs) {
			item["fileUrl"] = poseURLs[i]
			item["file_url"] = poseURLs[i]
		}
		posesList = append(posesList, item)
	}
	sel["poses"] = posesList

	envUID, _ := sel["env_uid"].(string)
	envURL, _ := sel["env_url"].(string)
	if strings.TrimSpace(envUID) != "" {
		if e, ok := envByUID[strings.TrimSpace(envUID)]; ok {
			sel["env_sheet"] = map[string]any{
				"assetUid":       e.AssetUID,
				"title":          e.Title,
				"slot":           e.Slot,
				"sceneGroupId":   e.SceneGroupID,
				"scene_group_id": e.SceneGroupID,
				"viewIndex":      e.ViewIndex,
				"view_index":     e.ViewIndex,
				"lightingTag":    e.LightingTag,
				"lighting_tag":   e.LightingTag,
				"envVariant":     e.EnvVariant,
				"env_variant":    e.EnvVariant,
				"sceneTags":      e.SceneTags,
				"scene_tags":     e.SceneTags,
				"bodyZone":       e.BodyZone,
				"suitable_zones": e.SuitableZones,
				"scene_type":     e.SceneType,
				"catL3":          e.CatL3,
				"cate3":          e.CatL3,
				"productMode":    e.ProductMode,
				"palettes":       e.Palettes,
				"promptText":     e.EnvPromptCN,
				"env_prompt_cn":  e.EnvPromptCN,
				"fileUrl":        e.FileURL,
				"file_url":       e.FileURL,
			}
		} else {
			sel["env_sheet"] = map[string]any{
				"assetUid": envUID,
				"fileUrl":  envURL,
				"file_url": envURL,
			}
		}
	} else {
		sel["env_sheet"] = nil
	}

	if prodMode == "object" {
		sel["persona_card"] = nil
	} else if len(persona) > 0 {
		var cards []map[string]any
		if snap != nil {
			cards = snap.PersonaCards
		}
		matchedPersona := matchSnapshotCardByID(cards, persona)
		sel["persona_card"] = normalizeCardFileURLs(matchedPersona)
	}
	if len(cam) > 0 {
		var cards []map[string]any
		if snap != nil {
			if len(snap.CameraRules) > 0 {
				cards = snap.CameraRules
			} else {
				cards = snap.CameraLightingCards
			}
		}
		matchedCam := normalizeCardFileURLs(matchSnapshotCardByID(cards, cam))
		sel["camera_card"] = matchedCam
		sel["camera_rule"] = matchedCam
	}
	if len(lighting) > 0 {
		var rules []map[string]any
		if snap != nil {
			rules = snap.LightingRules
		}
		matchedLight := normalizeCardFileURLs(matchSnapshotCardByID(rules, lighting))
		sel["lighting_rule"] = matchedLight
	}
	if len(colorRule) > 0 {
		colorCard := make(map[string]any, len(colorRule)+6)
		if snap != nil && len(snap.ColorHarmonyMatrix) > 0 {
			lookupKeys := []string{
				jsonStringField(colorRule, "bucket"),
				strings.TrimPrefix(jsonStringField(colorRule, "asset_uid"), "color:"),
				jsonStringField(colorRule, "id"),
				jsonStringField(colorRule, "base_bucket"),
				colorBucket,
			}
			if colorBucket != "" {
				lookupKeys = append(lookupKeys, "COLOR-"+strings.ToUpper(strings.ReplaceAll(colorBucket, "_", "-")))
			}
			for _, lk := range lookupKeys {
				lk = strings.TrimSpace(lk)
				if lk == "" {
					continue
				}
				if rawSnapRule, ok := snap.ColorHarmonyMatrix[lk].(map[string]any); ok {
					for k, v := range rawSnapRule {
						colorCard[k] = v
					}
					break
				}
			}
		}
		for k, v := range colorRule {
			if v != nil {
				colorCard[k] = v
			}
		}
		if jsonStringField(colorCard, "asset_uid") == "" {
			if cid := jsonStringField(colorCard, "id"); cid != "" {
				colorCard["asset_uid"] = "color:" + cid
			} else if bk := jsonStringField(colorCard, "bucket"); bk != "" {
				colorCard["asset_uid"] = "color:" + bk
			} else if colorBucket != "" {
				colorCard["asset_uid"] = "color:" + colorBucket
			}
		}
		if colorBucket != "" {
			if jsonStringField(colorCard, "base_bucket") == "" {
				colorCard["base_bucket"] = colorBucket
			}
			if jsonStringField(colorCard, "bucket") == "" {
				colorCard["bucket"] = colorBucket
			}
		}
		sel["color_card"] = normalizeCardFileURLs(colorCard)
	}
	return sel
}

func buildJdFallbackLogoLockLine(mv model.JdSkuMultiview) string {
	lf := sanitizeJdSkuNoiseForPrompt(mv.LogoFact)
	if mv.HasVisibleLogo != nil {
		if !*mv.HasVisibleLogo {
			return "【纯素面零字硬锁】：经上游多视图核实商品表面纯素面无任何外露Logo或文字，全图严禁凭空造字或印制商标印花。"
		}
		if lf != "" {
			return fmt.Sprintf("【固有Logo原位保真锁】：严格按 @图1 原位、原色、原比例 1:1 保留固有标识与商品文字（%s），不漏画、不错拼、不镜像、不跨面克隆。", lf)
		}
		return "【固有Logo原位保真锁】：严格按 @图1 原位、原色、原比例 1:1 保留商品固有Logo与文字。"
	}
	if lf != "" {
		if isPlainJdLogoFact(lf) {
			return "【纯素面零字硬锁】：经上游多视图核实商品表面纯素面无任何外露Logo或文字，全图严禁凭空造字或印制商标印花。"
		}
		return fmt.Sprintf("【固有Logo原位保真锁】：严格按 @图1 原位、原色、原比例 1:1 保留固有标识与商品文字（%s），不漏画、不错拼、不镜像、不跨面克隆。", lf)
	}
	return "严格保持 @图1 的款式、固有标识与配色细节，不凭空添字。"
}

func compileJdSingleShotFallbackPrompts(sku model.JdSkuPoolItem, mv model.JdSkuMultiview, slotIndex int, bodyZone string) ([]JdOrchestratorShotPlan, map[string]string) {
	arch := resolveJdArchetypeBySlot(slotIndex)
	itemName := sanitizeJdSkuNoiseForPrompt(sku.SkuName)
	if itemName == "" {
		itemName = sanitizeJdSkuNoiseForPrompt(sku.CollectedTitle)
	}
	if itemName == "" {
		itemName = "核心电商单品"
	}
	backRule := "仅呈现经过实证的正面、45度斜侧或侧面视角，严禁生成任何背面视角。"
	if mv.HasBack {
		backRule = "严格对齐 16:9 多视图的正面/侧面/背面实证外观，严禁新增未出现配件。"
	}
	logoRule := buildJdFallbackLogoLockLine(mv)

	type shotSpec struct {
		scale string
		label string
		incP  bool
		desc  string
	}
	var specs [4]shotSpec
	switch bodyZone {
	case "headwear":
		specs = [4]shotSpec{
			{"HEAD_CLOSEUP", "头肩45°封面大特写", true, "头肩45°近景实拍，模特自然戴好帽饰占据视觉核心，清晰展示帽型轮廓、织纹与帽檐弧度"},
			{"CHEST_HALF", "胸上半身扶帽互动", true, "胸上正侧半身构图，一手轻触帽檐自然调整，体现贴合头围与防风保暖质感"},
			{"THREE_QUARTER", "七分身户外松弛氛围", true, "七分身日常户外站姿，低饱和中性协调外套衬托帽饰主品色"},
			{"MACRO_DETAIL", "帽檐刺绣/材质微距", false, "近距离微距实拍帽身面料针织/抓绒纹理与固有细节（无脸局部）"},
		}
	case "handwear":
		specs = [4]shotSpec{
			{"CHEST_HALF", "胸上半身抬手展示手套", true, "胸上半身自然抬手至胸前，清晰展示手套手背版型、腕口松紧与完整配色"},
			{"HAND_DETAIL", "握持登山杖/拉链实测", false, "第一/第三人称手持实测（握持登山杖或轻拉外套拉链），展现防滑掌心与灵活指节"},
			{"THREE_QUARTER", "半身户外穿戴氛围", true, "七分半身户外步态或驻足，双手佩戴手套自然呈现在画面中，严禁插兜遮挡"},
			{"MACRO_DETAIL", "掌心防滑/腕口锁温微距", false, "手部局部微距特写，清晰呈现掌心防滑纹理、腕口防风锁温与车线走线"},
		}
	case "footwear":
		specs = [4]shotSpec{
			{"LOW_ANGLE_SHOE", "低机位双脚迈步特写", false, "低机位路面实拍双脚迈步姿态，鞋面鞋头、鞋带扣具与中底弧度清晰锐利"},
			{"FULL_BODY", "全身户外动态步态", true, "全身完整入画不裁切双脚，自然步态展示整鞋上脚比例与下装搭配"},
			{"SEATED_FULL", "台阶坐姿侧展鞋型", true, "户外石阶自然坐姿，屈膝微侧展现鞋侧轮廓与大底纹理"},
			{"MACRO_DETAIL", "鞋面网布/大底纹路微距", false, "超近距实拍鞋面透气网布/皮革走线与防滑大底咬花纹路"},
		}
	case "lower_body":
		specs = [4]shotSpec{
			{"FULL_BODY", "全身直立腿型轮廓", true, "全身正面微侧站姿，完整展示裤装垂坠腿型、裤长与腰臀剪裁"},
			{"THREE_QUARTER", "户外迈步裤型动态", true, "户外自然迈步抓拍，突出裤腿活动空间与防风抗皱质感"},
			{"SEATED_FULL", "坐姿屈膝版型实测", true, "户外长椅或石阶自然坐姿，展现膝部余量与裤脚收口细节"},
			{"MACRO_DETAIL", "腰头/抽绳/面料微距", false, "局部近景微距展示裤腰抽绳/拉链袋口与面料肌理"},
		}
	case "object":
		specs = [4]shotSpec{
			{"MACRO_DETAIL", "桌面静物陈列", false, "主品置于原木桌面或天然岩石上，自然日光照亮机身完整轮廓与接口按键"},
			{"HAND_DETAIL", "户外真实挂载/手持", false, "自然亚洲成年单手轻握或挂载于无标背包织带，呈现真实便携尺寸与使用就绪状态"},
			{"MACRO_DETAIL", "工艺开关与材质微距", false, "近距特写外壳磨砂质感、五金卡扣与开关结构及正面标识细节"},
			{"MACRO_DETAIL", "黄昏/室内弱光氛围实测", false, "在真实室内桌面或林荫自然环境光下展示贴近实物的立体质感"},
		}
	default: // upper_body
		specs = [4]shotSpec{
			{"THREE_QUARTER", "七分身户外自然站走", true, "七分身自然漫步，完整展示上装版型轮廓、肩线落位与正面设计细节"},
			{"CHEST_HALF", "胸上半身近景实拍", true, "胸上半身近景，聚焦领口剪裁轮廓、前幅走线与面料肌理细节"},
			{"SEATED_FULL", "实景石阶动态坐姿", true, "户外石阶或木椅自然坐姿，展示面料折皱回弹与日常松弛氛围"},
			{"MACRO_DETAIL", "前幅走线/袖口面料微距", false, "局部微距聚焦袖口走线、织物纹理与正侧工艺细节"},
		}
	}

	plans := make([]JdOrchestratorShotPlan, 0, 4)
	prompts := make(map[string]string, 4)
	for i := 0; i < 4; i++ {
		sp := specs[i]
		pTxt := fmt.Sprintf(
			"【参考图定序】\n"+
				"- @图1：16:9 商品多视图锚点（【%s】唯一外形与材质真值；摘要：%s）\n\n"+
				"【商品解包与防展板污染】\n"+
				"- 严格保持 @图1 的款式、配色与纹理细节，严禁将 @图1 的纯白展板边框、灰线或说明文字带入成片。\n"+
				"- %s\n"+
				"- %s\n\n"+
				"【单张 3:4 满画幅实拍 · 镜头%d %s】\n"+
				"- 方向：Slot %d · %s（%s）。\n"+
				"- 生成一张完整单一画幅 3:4 真实生活照片（严禁四宫格拼图、分格线或水印）：%s。",
			itemName,
			sanitizeJdSkuNoiseForPrompt(mv.Summary),
			backRule,
			logoRule,
			i+1, sp.label,
			arch.SlotIndex, arch.Name, arch.CopyFocus,
			sp.desc,
		)
		key := fmt.Sprintf("shot_%d", i+1)
		prompts[key] = pTxt
		zf, feq, comp := defaultPhotographerZoomByScale(sp.scale)
		plans = append(plans, JdOrchestratorShotPlan{
			ShotIndex:         i + 1,
			ShotScale:         sp.scale,
			ShotLabel:         sp.label,
			ZoomFactor:        zf,
			FocalEquiv:        feq,
			CompositionRule:   comp,
			BodyZone:          bodyZone,
			IncludePersonaRef: sp.incP && bodyZone != "object",
			RefRoles:          []string{"multiview"},
			Prompt:            pTxt,
		})
	}
	return plans, prompts
}

func buildFallbackRecommendedLora(sku model.JdSkuPoolItem) map[string]any {
	if isJdObjectSku(sku) {
		return map[string]any{
			"role":              "stilllife",
			"trigger_word":      "real_seed_stilllife",
			"recommended_scale": 0.6,
		}
	}
	return map[string]any{
		"role":              "ootd",
		"trigger_word":      "real_seed_ootd",
		"recommended_scale": 0.6,
	}
}

func (s *Server) collectSkillLinkedMaterialRules(sk *model.CenterSkill) string {
	if s == nil || s.store == nil || sk == nil || len(sk.LinkedMaterialIDs) == 0 {
		return ""
	}
	mats, err := s.store.ListCenterMaterials()
	if err != nil {
		return ""
	}
	matMap := make(map[int64]model.CenterMaterial, len(mats))
	for _, m := range mats {
		matMap[m.ID] = m
	}
	var parts []string
	for _, mid := range sk.LinkedMaterialIDs {
		m, ok := matMap[mid]
		if !ok || !scopeMatchesProjectContext(m.ScopeType, m.ProjectKeys, "jd_graphic") {
			continue
		}
		txt := strings.TrimSpace(m.Summary)
		if txt == "" {
			txt = strings.TrimSpace(m.Content)
		}
		if txt != "" {
			runes := []rune(txt)
			if len(runes) > 800 {
				txt = string(runes[:800]) + "…"
			}
			parts = append(parts, fmt.Sprintf("[%s] %s", m.Title, txt))
		}
	}
	return strings.Join(parts, "；")
}

func (s *Server) resolveOrchestratorSkillRules(promptSkillID int64) (string, *model.CenterSkill, string) {
	if s == nil || s.store == nil {
		return "", nil, "store 未初始化"
	}
	if promptSkillID > 0 {
		sk, err := s.store.GetCenterSkill(promptSkillID)
		if err != nil || sk == nil {
			return "", nil, fmt.Sprintf("指定的编排 Skill(id=%d) 不存在", promptSkillID)
		}
		if !sk.Enabled {
			return "", sk, fmt.Sprintf("Skill「%s」当前已停用", sk.Name)
		}
		if !skillMatchesProjectContext(*sk, "jd_graphic") {
			return "", sk, fmt.Sprintf("Skill「%s」未授权给 jd_graphic", sk.Name)
		}
		linked := s.collectSkillLinkedMaterialRules(sk)
		if strings.EqualFold(strings.TrimSpace(sk.SkillCode), SkillCodeJdGraphicPromptOrchestrator) {
			return linked, sk, ""
		}
		customRule := strings.TrimSpace(sk.PromptContent)
		if strings.HasPrefix(customRule, "---") {
			customRule = strings.TrimSpace(parseSkillMarkdown(customRule).Body)
		}
		if runes := []rune(customRule); len(runes) > 800 {
			customRule = string(runes[:800]) + "…"
		}
		combined := strings.Trim(strings.Join([]string{customRule, linked}, "；"), "；")
		return combined, sk, ""
	}
	_, sk, err := s.resolveProjectSkillPrompt(
		"jd_graphic",
		SkillCodeJdGraphicPromptOrchestrator,
		[]string{"jd_graphic"},
		jdGraphicPromptOrchestratorFallbackMarkdown,
	)
	if err != nil {
		return "", sk, err.Error()
	}
	return s.collectSkillLinkedMaterialRules(sk), sk, ""
}
