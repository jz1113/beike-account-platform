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
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var (
	legacyPictureTagRe    = regexp.MustCompile(`(?i)<Picture\s*(\d+)>`)
	atPictureRefRe        = regexp.MustCompile(`@图(\d+)`)
	envTitleSuffixViewRe  = regexp.MustCompile(`(?i)[·•\-—|/]*\s*[（(]?\s*(?:第\s*)?(?:视角|机位)\s*\d+(?:\s*/\s*\d+)?\s*[）)]?\s*$`)
	envTitleSuffixNthRe   = regexp.MustCompile(`[·•\-—|/]*\s*[（(]?\s*第\s*\d+\s*/\s*\d+\s*视角\s*[）)]?\s*$`)
	envTitleSuffixVRe     = regexp.MustCompile(`(?i)[·•\-—|/]+\s*V\d+\s*$`)
	envTitleSuffixRatioRe = regexp.MustCompile(`\s*[（(]\s*(?:第\s*)?\d+\s*/\s*\d+\s*(?:视角)?\s*[）)]\s*$`)
	skuPromptNoiseRe      = regexp.MustCompile(`(?i)(?:定制工作服|工作服定制|工作服|企业定制|团购定制|团建定制|刺绣定制|定制图案|定制\s*logo|logo\s*定制|印字\s*logo|印\s*logo|可印\s*logo|免费印字|免费印标|免费绣字|可印字|印字|加印|定制|班服|文化衫|京东奥莱|官方旗舰|正品保障)`)
	skuSizeBracketRe      = regexp.MustCompile(`(?i)[（(][^）)]*(?:尺码|码|建议|斤|款号|货号|S[-~/]?\d*XL|M/L|偏小|偏大)[^）)]*[）)]`)
	skuTrailingCharRe     = regexp.MustCompile(`\s+[A-Za-z]{1,2}$`)
)

// sanitizeJdSkuNoiseForPrompt 清理传入多视图与生图编排中的定制/印字/促销噪音词，避免生图模型在素面衣服上幻想乱码文字。
func sanitizeJdSkuNoiseForPrompt(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = skuSizeBracketRe.ReplaceAllString(s, " ")
	s = skuPromptNoiseRe.ReplaceAllString(s, " ")
	s = skuTrailingCharRe.ReplaceAllString(strings.TrimSpace(s), "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, " ·•-—|/")
}

func isPlainJdLogoFact(logoFact string) bool {
	lf := strings.TrimSpace(logoFact)
	if lf == "" {
		return false
	}
	return strings.Contains(lf, "纯素面") ||
		strings.Contains(lf, "无外露Logo") ||
		strings.Contains(lf, "无外露logo") ||
		strings.Contains(lf, "无外露标识") ||
		strings.Contains(lf, "无Logo") ||
		strings.Contains(lf, "无logo") ||
		strings.Contains(lf, "无商标") ||
		strings.Contains(lf, "无标志") ||
		strings.Contains(lf, "无印花")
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
		asset, err := s.store.GetJdVisualAssetByUID(uid)
		if err != nil || asset == nil {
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
			if strings.TrimSpace(it.FilePath) == "" {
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
	if out2, rErr := runJdPromptOrchestratorScript(ctx, scriptPath, payload); rErr == nil && out2 != nil && !(out2.Skipped || strings.EqualFold(strings.TrimSpace(out2.Status), "SKIPPED")) {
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
	PoseCount          int
	RefsCount          int
	SnapshotUpdatedAt  int64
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
	PosePaths           []string                 `json:"pose_paths"`
	ComposedPose2x2Path string                   `json:"composed_pose_2x2_path"`
	EnvSheetPath        string                   `json:"env_sheet_path"`
	SelectedAssets      map[string]any           `json:"selected_assets"`
	CandidateEnvs       []map[string]any         `json:"candidate_envs"`
	CandidatePoses      []map[string]any         `json:"candidate_poses"`
	VlmReintegrationCtx map[string]any           `json:"vlm_reintegration_context"`
	RecommendedLora     map[string]any           `json:"recommended_lora"`
	CopywritingInput    map[string]any           `json:"copywriting_input"`
}

func (s *Server) findJdPromptOrchestratorScriptPath(promptSkill *model.CenterSkill) string {
	candidates := make([]string, 0, 3)
	if promptSkill != nil {
		if dir := s.resolveSkillStorageDir(*promptSkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "scripts", "prompt_orchestrator.py"))
		}
	}
	if s != nil && s.store != nil {
		candidates = append(candidates, filepath.Join(s.store.DataDir(), "skills", SkillCodeJdGraphicPromptOrchestrator, "scripts", "prompt_orchestrator.py"))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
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

	cmd := exec.CommandContext(runCtx, "python3", scriptPath, "orchestrate", "--json-stdin")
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

func compileJdSingleShotFallbackPrompts(sku model.JdSkuPoolItem, mv model.JdSkuMultiview, slotIndex int, bodyZone string) ([]JdOrchestratorShotPlan, map[string]string) {
	arch := resolveJdArchetypeBySlot(slotIndex)
	itemName := strings.TrimSpace(sku.SkuName)
	if itemName == "" {
		itemName = strings.TrimSpace(sku.CollectedTitle)
	}
	if itemName == "" {
		itemName = "核心电商单品"
	}
	backRule := "仅呈现经过实证的正面、45度斜侧或侧面视角，严禁生成任何背面视角。"
	if mv.HasBack {
		backRule = "严格对齐 16:9 多视图的正面/侧面/背面实证外观，严禁新增未出现配件。"
	}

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
			{"MACRO_DETAIL", "帽檐刺绣/材质微距", false, "近距离微距实拍帽身面料针织/抓绒纹理与刺绣织唛细节（无脸局部）"},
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
			{"MACRO_DETAIL", "腰头/抽绳/面料微距", false, "局部近景微距展示裤腰抽绳/拉链袋口与加绒/防泼水面料肌理"},
		}
	case "object":
		specs = [4]shotSpec{
			{"MACRO_DETAIL", "户外桌面静物陈列", false, "主品置于户外原木桌面或天然岩石上，自然日光照亮机身完整轮廓与接口按键"},
			{"HAND_DETAIL", "户外真实挂载/手持", false, "自然亚洲成年单手轻握或挂载于无标背包织带，呈现真实便携尺寸与使用就绪状态"},
			{"MACRO_DETAIL", "工艺开关与材质微距", false, "近距特写外壳磨砂质感、透镜/五金卡扣与开关结构细节"},
			{"MACRO_DETAIL", "黄昏/室内弱光氛围实测", false, "在真实建筑或林荫黄昏环境光下展示贴近实物表面的柔和照明光斑质感"},
		}
	default: // upper_body
		specs = [4]shotSpec{
			{"THREE_QUARTER", "七分身户外自然站走", true, "七分身自然漫步，完整展示上装版型轮廓、肩线落位与正面门襟细节"},
			{"CHEST_HALF", "胸上半身立领近景", true, "胸上半身近景，聚焦领口立领高度、胸标工艺与防风拉链质感"},
			{"SEATED_FULL", "户外石阶动态坐姿", true, "户外石阶或木椅自然坐姿，展示面料折皱回弹与日常松弛氛围"},
			{"MACRO_DETAIL", "门襟拉链/袖口微距", false, "局部微距聚焦袖口魔术贴/门襟走线与面料防泼水纹理"},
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
				"- %s\n\n"+
				"【单张 3:4 满画幅实拍 · 镜头%d %s】\n"+
				"- 方向：Slot %d · %s（%s）。\n"+
				"- 生成一张完整单一画幅 3:4 真实生活照片（严禁四宫格拼图、分格线或水印）：%s。",
			itemName,
			strings.TrimSpace(mv.Summary),
			backRule,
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

// orchestrateJdPostWithSkill 联动「图文Prompt编排」脚本、系统视觉资产库快照与 Go 原生 2×2 线稿拼图，失败或无资产时自动降级回单图 Prompt。
type skuInFlightRecipeEntry struct {
	SceneGroupID string
	SpaceType    string
	LightingTag  string
	PersonaID    string
	PoseUIDs     []string
	PoseFamilies []string
	ExpiresAt    time.Time
}

var (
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
	usedGroupsMap := make(map[string]struct{})
	spaceCounts := make(map[string]int)
	lightCounts := make(map[string]int)
	globalGroupCounts := make(map[string]int)
	globalSpaceCounts := make(map[string]int)
	globalPoseCounts := make(map[string]int)
	usedPersonasMap := make(map[string]struct{})
	usedPosesMap := make(map[string]struct{})
	familyCounts := make(map[string]int)

	if s != nil && s.store != nil {
		// 1. 统计全库跨 SKU 场景组、空间地貌与动作线稿全局使用频次，防止不同 SKU 扎堆复用同一空镜组或动作线稿
		if allItems, allErr := s.store.ListJdContents("graphic", "ALL", "", "ALL", "", 240); allErr == nil {
			for _, it := range allItems {
				if currentSlot > 0 && it.SlotIndex == currentSlot &&
					((sku.ID > 0 && it.SkuPoolID == sku.ID) || (it.SkuPoolID == 0 && strings.TrimSpace(sku.SkuID) != "" && it.SkuID == sku.SkuID)) {
					continue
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
				gGroup, gSpace, _ := extractRecipeEnvGroupAndSpace(rm)
				if gGroup != "" {
					globalGroupCounts[gGroup]++
				}
				if gSpace != "" {
					globalSpaceCounts[gSpace]++
				}
				seenPostPose := make(map[string]struct{}, 4)
				if rawShots, ok := rm["shots_plan"].([]any); ok {
					for _, rs := range rawShots {
						sm, ok2 := rs.(map[string]any)
						if !ok2 {
							continue
						}
						if puid := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"])); puid != "" && puid != "<nil>" {
							if _, dup := seenPostPose[puid]; !dup {
								seenPostPose[puid] = struct{}{}
								globalPoseCounts[puid]++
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
					continue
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
				if sel, ok := rm["selected_assets"].(map[string]any); ok {
					if pc, ok2 := sel["persona_card"].(map[string]any); ok2 {
						for _, pk := range []string{"id", "asset_uid"} {
							if pid := strings.TrimSpace(fmt.Sprintf("%v", pc[pk])); pid != "" && pid != "<nil>" {
								usedPersonasMap[pid] = struct{}{}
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
		if entry.SceneGroupID != "" {
			globalGroupCounts[entry.SceneGroupID]++
		}
		if entry.SpaceType != "" {
			globalSpaceCounts[entry.SpaceType]++
		}
		for _, pu := range entry.PoseUIDs {
			if pu != "" {
				globalPoseCounts[pu]++
			}
		}
		if sku.ID <= 0 || !strings.HasPrefix(k, prefix) {
			continue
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

	return map[string]any{
		"used_scene_group_ids":     groups,
		"used_space_type_counts":   spaceCounts,
		"used_lighting_tag_counts": lightCounts,
		"global_scene_group_counts": globalGroupCounts,
		"global_space_type_counts":  globalSpaceCounts,
		"global_pose_counts":        globalPoseCounts,
		"used_persona_ids":          personas,
		"used_pose_uids":           poses,
		"used_pose_family_counts":  familyCounts,
	}
}

func reserveSkuRecipeSlot(skuID int64, slotIndex int, persona map[string]any, shotsPlan []JdOrchestratorShotPlan) {
	if skuID <= 0 || slotIndex <= 0 {
		return
	}
	var entry skuInFlightRecipeEntry
	entry.ExpiresAt = time.Now().Add(15 * time.Minute)
	if len(persona) > 0 {
		for _, k := range []string{"id", "asset_uid"} {
			if v := strings.TrimSpace(fmt.Sprintf("%v", persona[k])); v != "" && v != "<nil>" {
				entry.PersonaID = v
				break
			}
		}
	}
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
		if strings.TrimSpace(sp.PoseUID) != "" {
			entry.PoseUIDs = append(entry.PoseUIDs, strings.TrimSpace(sp.PoseUID))
		}
		if strings.TrimSpace(sp.PoseFamily) != "" {
			entry.PoseFamilies = append(entry.PoseFamilies, strings.ToLower(strings.TrimSpace(sp.PoseFamily)))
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
	mvMeta := map[string]any{
		"verified_views": mv.VerifiedViews,
		"has_back":       mv.HasBack,
		"has_side":       mv.HasSide,
		"clean_anchor":   mv.LabelMode == "" || mv.LabelMode == "none",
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
			Version:          "4.0.0",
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
	mvLogoFact := sanitizeJdSkuNoiseForPrompt(mv.LogoFact)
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
	composeOutDir := filepath.Join(s.store.JdVisualAssetsDir(), "composed_preview", composeSubDir)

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
		"use_visual_assets": useVisualAssets,
		"assets_index_path": snapPath,
		"compose_out_dir":   composeOutDir,
		"extra_skill_rules": extraRules,
		"sku_history":       s.collectSkuRecipeHistory(sku, slotIndex),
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
	if auditFB := s.buildSkuAuditFeedbackPayload(sku); auditFB != nil {
		payload["audit_feedback"] = auditFB
	}

	out, err := runJdPromptOrchestratorScript(ctx, scriptPath, payload)
	if err != nil {
		return fallbackResult(err.Error(), promptSkill)
	}
	if !skipStage2WhenMultiviewReady && !(out.Skipped || strings.EqualFold(strings.TrimSpace(out.Status), "SKIPPED")) {
		out, snap = s.ensureSelectedAssetsLocalAndRecomposeIfNeeded(ctx, scriptPath, payload, out, snap)
		if snap != nil {
			snapUpdatedAt = snap.UpdatedAt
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
			Version:           firstNonEmptySkillText(strings.TrimSpace(out.Version), "4.0.0"),
			Mode:              runMode,
			EnvMode:           firstNonEmptySkillText(strings.TrimSpace(out.EnvMode), effEnvMode),
			BodyZone:          firstNonEmptySkillText(strings.TrimSpace(out.BodyZone), bodyZone),
			TargetAgeGroup:    strings.TrimSpace(out.TargetAgeGroup),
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

	if strings.TrimSpace(out.BodyZone) != "" {
		bodyZone = strings.TrimSpace(out.BodyZone)
	}
	version := strings.TrimSpace(out.Version)
	if version == "" {
		version = "4.0.0"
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
	for idx := range shotsPlan {
		if strings.TrimSpace(shotsPlan[idx].PosePath) != "" {
			hasPerShotPose = true
		}
		if strings.TrimSpace(shotsPlan[idx].EnvPath) != "" {
			hasPerShotEnv = true
		}
	}
	usedPose := useVisualAssets && (len(out.PosePaths) >= 4 || hasPerShotPose)
	usedEnv := useVisualAssets && (strings.TrimSpace(out.EnvSheetPath) != "" || hasPerShotEnv)
	hasPersonaRef := useVisualAssets && personaImgPath != "" && out.ProductMode != "object"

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
			shotEnv := strings.TrimSpace(shotsPlan[idx].EnvPath)
			if useVisualAssets && (shotEnv != "" || strings.TrimSpace(out.EnvSheetPath) != "") {
				roles = append(roles, "env")
				originRoles = append(originRoles, "env")
				anchorRoles = append(anchorRoles, "env")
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
		if len(shotsPlan) > 0 && strings.TrimSpace(shotsPlan[0].EnvUID) != "" {
			rePayload["override_env_uid"] = strings.TrimSpace(shotsPlan[0].EnvUID)
		} else if selEnvUID != "" {
			rePayload["override_env_uid"] = selEnvUID
		}
		if disallowSeated {
			rePayload["disallow_seated"] = true
		}
		if reOut, reErr := runJdPromptOrchestratorScript(ctx, scriptPath, rePayload); reErr == nil && reOut != nil && !reOut.Skipped && len(reOut.ShotsPlan) > 0 {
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
					if keepGaze && savedGaze != "" {
						rsp.HeadAndGaze = savedGaze
					}
					if keepAction && savedAct != "" {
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
		}
		recomputeShotRefRoles()
		populateJdShotComposedPreviewURLs(shotsPlan, s.store.JdVisualAssetsDir())
	}

	if bypassStage2VLM {
		prodFacts = readyFactsSummary
		envFacts = cachedEnvFacts
	} else if (runMode == "single" || runMode == "grid") && useVisualAssets && len(shotsPlan) > 0 && skuFactsReady && cachedEnvFacts != "" {
		// 商品外观摘要 + 空镜真值均已入库持久化，直接本地确定性重排免调 Stage-2 VLM（跨槽位/跨商品省 80%+ Token 与 6~10s）
		multimodalUsed = true
		promptGenModel = "cached-stage2-facts"
		prodFacts = readyFactsSummary
		envFacts = cachedEnvFacts
		runDeterministicReorchestrate(
			prodFacts, envFacts, "", mv.HasVisibleLogo, mvLogoFact, cachedDisallowSeated, false, false,
		)
	} else if (runMode == "single" || runMode == "grid") && useVisualAssets && len(shotsPlan) > 0 {
		stage2 := s.runStage2VlmPromptReintegration(
			ctx, sku, mv, mvRaw, mvRef, mvLocalPath, snap, promptSkill,
			out, effEnvMode, slotIndex, bodyZone, personaImgPath,
			&shotsPlan, singlePrompts, enrichedSel,
		)
		if stage2 != nil {
			multimodalUsed = stage2.MultimodalUsed
			promptGenModel = stage2.PromptGenModel
			prodFacts = sanitizeJdSkuNoiseForPrompt(stage2.ProductVisualFacts)
			envFacts = stage2.EnvVisualFacts
			if stage2.Skipped {
				vlmSkipped = true
				vlmSkipReason = stage2.SkipReason
			} else {
				// 使用 Stage-2 提取的视觉真值与空镜/去坐姿裁定，在本地重新跑一次确定性 v4.1 编排，
				// 确保完整注入实图事实与 Logo/素面锁同时 100% 锁定 @图1..@图N 顺序，兼容 single 与 4K grid。
				runDeterministicReorchestrate(
					prodFacts,
					envFacts,
					stage2.SelectedEnvUID,
					stage2.HasVisibleLogo,
					stage2.LogoDesc,
					stage2.ReplaceSeatedPoses,
					stage2.HasShotGazeOverrides,
					stage2.HasShotActionOverrides,
				)
			}
		}
	}
	for k, v := range singlePrompts {
		singlePrompts[k] = legacyPictureTagRe.ReplaceAllString(v, "@图$1")
	}
	out.GridPrompt = legacyPictureTagRe.ReplaceAllString(out.GridPrompt, "@图$1")

	refs := make([]string, 0, 4)
	if mvRef != "" {
		refs = append(refs, mvRef)
	}
	if runMode == "grid" && !previewOnly {
		if usedPose {
			gridPosePaths := make([]string, 0, 4)
			for i := 0; i < len(shotsPlan) && i < 4; i++ {
				cand := strings.TrimSpace(shotsPlan[i].RecomposedPosePath)
				if cand == "" {
					cand = strings.TrimSpace(shotsPlan[i].PosePath)
				}
				if cand != "" {
					gridPosePaths = append(gridPosePaths, cand)
				}
			}
			if len(gridPosePaths) < 4 {
				gridPosePaths = out.PosePaths
			}
			poseDataURI, pErr := composePosePathsTo2x2DataURI(gridPosePaths, 2400, 3200)
			if pErr != nil || poseDataURI == "" {
				return fallbackResult("合成 2×2 动作线稿失败，安全回退单图："+fmt.Sprint(pErr), promptSkill)
			}
			refs = append(refs, poseDataURI)
		}
		if usedEnv {
			gridEnvPaths := make([]string, 0, 4)
			for i := 0; i < len(shotsPlan) && i < 4; i++ {
				cand := strings.TrimSpace(shotsPlan[i].ZoomedEnvPath)
				if cand == "" {
					cand = strings.TrimSpace(shotsPlan[i].EnvPath)
				}
				if cand != "" {
					if st, sErr := os.Stat(cand); sErr == nil && !st.IsDir() {
						gridEnvPaths = append(gridEnvPaths, cand)
					}
				}
			}
			var envDataURI string
			var eErr error
			if len(gridEnvPaths) == 4 {
				envDataURI, eErr = composeEnvPathsTo2x2JPEGDataURI(gridEnvPaths, 2400, 3200)
			}
			if envDataURI == "" {
				envDataURI, eErr = fileToImageDataURI(out.EnvSheetPath)
			}
			if eErr != nil || envDataURI == "" {
				return fallbackResult("读取空镜组图失败，安全回退单图："+fmt.Sprint(eErr), promptSkill)
			}
			refs = append(refs, envDataURI)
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
			switch {
			case usedPose && usedEnv:
				routeMode = "wearable-3ref"
			case usedPose && !usedEnv:
				routeMode = "wearable-2ref"
			case !usedPose && usedEnv && strings.EqualFold(out.ProductMode, "object"):
				routeMode = "object-2ref"
			case !usedPose && usedEnv:
				routeMode = "env-2ref"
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
			refsCount = 1
			if usedPose {
				refsCount++
			}
			if usedEnv {
				refsCount++
			}
			refs = make([]string, 0, refsCount)
			if mvRef != "" {
				refs = append(refs, mvRef)
			} else {
				refs = append(refs, "multiview")
			}
			if usedPose {
				refs = append(refs, "pose_2x2")
			}
			if usedEnv {
				refs = append(refs, "env_2x2")
			}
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
	reserveSkuRecipeSlot(sku.ID, slotIndex, out.Persona, shotsPlan)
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
		PoseCount:          len(out.PosePaths),
		RefsCount:          refsCount,
		SnapshotUpdatedAt:  snapUpdatedAt,
	}
}

// BuildJdSkuPostPreviewPayload 组装与 POST /preview-prompt 完全一致的结构化编排预演响应。
func (s *Server) BuildJdSkuPostPreviewPayload(ctx context.Context, sku model.JdSkuPoolItem, req JdAutoGeneratePostReq) map[string]any {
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
		if s.findCachedJdSkuMultiviewLocalPath(sku.ID, mv.URL) != "" || !hasSummaryFacts {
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

	res := s.orchestrateJdPostWithSkill(
		ctx,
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

	return map[string]any{
		"status": func() string {
			if res.Skipped {
				return "SKIPPED"
			}
			return "OK"
		}(),
		"version":              firstNonEmptySkillText(res.Version, "4.0.0"),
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
	}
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

	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "graphic" {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}
	writeOK(w, s.BuildJdSkuPostPreviewPayload(r.Context(), *sku, req))
}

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
				missingHints = append(missingHints, fmt.Sprintf("第%d张参考图（%s）1:1严格复刻动作骨骼姿态", idx+1, tag))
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
) *vlmStage2Summary {
	if s == nil || s.store == nil || out == nil || shotsPlan == nil || len(*shotsPlan) == 0 {
		return nil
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
	keySeed := fmt.Sprintf("v41|%s|%d|%s|%s|%s|%s|%d|%d|%d|%d", sku.SkuID, slotIndex, out.Mode, effEnvMode, mvHash, origGroupKey, snapUpdated, poseCnt, envCnt, hasPersonaFlag)
	keySum := sha1.Sum([]byte(keySeed))
	cacheKey := hex.EncodeToString(keySum[:8])

	cachePath := ""
	if sku.ID > 0 && strings.TrimSpace(s.store.DataDir()) != "" {
		cachePath = filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(sku.ID, 10), "orchestrate_v41_cache_"+cacheKey+".json")
		if rawCache, rErr := os.ReadFile(cachePath); rErr == nil && len(rawCache) > 0 {
			var cached vlmOrchestrateCacheFile
			if json.Unmarshal(rawCache, &cached) == nil && (cached.Response.Decision == "OK" || cached.Response.Decision == "SKIP") {
				sanitizeStage2VlmSelectedEnv(&cached.Response, out, *shotsPlan)
				return applyVlmReintegrationResult(&cached.Response, cached.Model, snap, out, effEnvMode, bodyZone, mv.HasBack, shotsPlan, singlePrompts, enrichedSel)
			}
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
	vlmPrompt := ""
	if tpl := s.loadJdSkillResourceText(promptSkill, SkillCodeJdGraphicPromptOrchestrator, "resources/stage2_vlm_facts_prompt.md"); tpl != "" {
		vlmPrompt = strings.NewReplacer(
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
			"{{candidate_envs}}", candEnvsStr,
		).Replace(tpl)
	}
	if strings.TrimSpace(vlmPrompt) == "" {
		vlmPrompt = fmt.Sprintf(
			"你是京东种草图文 v4.0 多模态看图核验与事实提取器（只输出核实后的客观视觉事实与准入决策，不需要重写分镜 Prompt）。\n\n"+
				"【上传检查图】%s\n"+
				"【商品信息】SKU=%s | 名称=%s | 品牌=%s | 类目=%s | body_zone=%s | env_mode=%s | slot=%d | has_back=%v | 草案含坐姿=%v\n"+
				"【初选款式画像】%s\n"+
				"【多视图摘要】%s\n"+
				"【候选空镜表】%s\n\n"+
				"【硬性核查要求】\n"+
				"1. 亲眼核对商品多视图，在 `product_visual_facts` 用一句精炼中文写出核心结构事实（包含主色调、领型/连帽、是否有拉链门襟、胸前/袖口标志位置、面料材质及是否无背面视图）。\n"+
				"2. 亲眼核对所选主实景空镜，在 `env_visual_facts` 用一句精炼中文写出真实地形、地面材质、周边植被/建筑与自然光线方向（切勿臆造图片中不存在的长椅/城市）。\n"+
				"3. 若当前商品核心使用场景在【候选空镜表】中完全无法覆盖（如 365nm 紫光鉴玉灯需要暗光翡翠鉴定桌面，户外空镜均错配），`decision` 填 `\"SKIP\"` 并写出清晰中文 `skip_reason`；否则填 `\"OK\"`。\n"+
				"4. 当前主实景空镜已由全局负载均衡器分配以保障多商品场景不重样，`selected_env_uid` 默认必须保持空字符串 `\"\"`，严禁主观改选其他户外空镜；若确认主空镜中没有真实长椅/石阶可供坐姿，且草案含坐姿=true，将 `replace_seated_poses` 设为 `true`。\n\n"+
				"请严格只输出如下紧凑 JSON（不要输出 shots 字段，也不要附加 Markdown 围栏外文字）：\n"+
				`{"decision":"OK","skip_reason":"","product_visual_facts":"","env_visual_facts":"","selected_env_uid":"","replace_seated_poses":false}`,
			refLabelsJoined,
			sku.SkuID, sku.SkuName, sku.Brand, sku.CatL3, bodyZone, effEnvMode, slotIndex, mv.HasBack, hasSeatedDraft,
			garmentStr,
			mv.Summary,
			candEnvsStr,
		)
	}

	resolved := s.resolveJdGraphicAiConfig()
	modelsToTry := make([]string, 0, 2)
	if m := strings.TrimSpace(resolved.PromptGenModel); m != "" {
		modelsToTry = append(modelsToTry, m)
	} else {
		modelsToTry = append(modelsToTry, "gemini-4-argon")
	}
	if fb := strings.TrimSpace(resolved.CopywritingModel); fb != "" && !strings.EqualFold(fb, modelsToTry[0]) {
		modelsToTry = append(modelsToTry, fb)
	} else if !strings.EqualFold("glm-5.3-flash", modelsToTry[0]) {
		modelsToTry = append(modelsToTry, "glm-5.3-flash")
	}

	var parsed *vlmOrchestrateReintegrationResp
	usedModel := ""
	for idx, m := range modelsToTry {
		perModelTimeout := 25 * time.Second
		if idx > 0 || len(modelsToTry) == 1 || strings.EqualFold(m, "glm-5.3-flash") {
			perModelTimeout = 60 * time.Second
		}
		vlmCtx, cancel := context.WithTimeout(ctx, perModelTimeout)
		chatRes, cErr := aigateway.InvokeMultimodalChat(vlmCtx, s.store, aigateway.ChatInvokeRequest{
			Model:      m,
			Prompt:     vlmPrompt,
			Images:     refURIs,
			MaxTokens:  2048,
			ScopeType:  "project",
			ProjectKey: "jd_graphic",
			DisablePE:  true,
			CreatedBy:  "orchestrator-v40",
		})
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
		return nil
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
	return applyVlmReintegrationResult(parsed, usedModel, snap, out, effEnvMode, bodyZone, mv.HasBack, shotsPlan, singlePrompts, enrichedSel)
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

// sanitizeStage2VlmSelectedEnv 在穿戴模式下屏蔽 Stage-2 VLM 的跨组换景指令，防止其把跨 SKU 均衡分散后的场景改回热门树林组。
func sanitizeStage2VlmSelectedEnv(parsed *vlmOrchestrateReintegrationResp, out *rawPromptOrchestratorStdout, shotsPlan []JdOrchestratorShotPlan) {
	if parsed == nil || out == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(out.ProductMode), "object") {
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
					groupEligible = false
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
