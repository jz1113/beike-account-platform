package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	imagedraw "image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"meituan-novel-backend/internal/model"
)

const defaultJdSeedAssetLibDir = "/Volumes/H/运动户外_实拍资产库"

type jdAssetPoseItem struct {
	ID              string `json:"id"`
	PoseID          string `json:"pose_id"`
	Slot            string `json:"slot"`
	CatL3           string `json:"cat_l3"`
	Cate3           string `json:"cate3"`
	SourceTier      string `json:"source_tier"`
	WireframePath   string `json:"wireframe_path"`
	FilePath        string `json:"file_path"`
	Gender          string `json:"gender"`
	BodyBuild       string `json:"body_build"`
	ShotScale       string `json:"shot_scale"`
	CameraAngle     string `json:"camera_angle"`
	HeadDirection   string `json:"head_direction"`
	HandGesture     string `json:"hand_gesture"`
	HasProp         bool   `json:"has_prop"`
	PropGenericDesc string `json:"prop_generic_desc"`
	SceneEnv        string `json:"scene_env"`
	IsIndoor        bool   `json:"is_indoor"`
	ActionPromptCN  string `json:"action_prompt_cn"`
}

type jdAssetEnvItem struct {
	Path        string `json:"path"`
	FilePath    string `json:"file_path"`
	PostID      string `json:"post_id"`
	CatL3       string `json:"cat_l3"`
	Cate3       string `json:"cate3"`
	EnvPromptCN string `json:"env_prompt_cn"`
}

type jdAssetColorRule struct {
	Label                string   `json:"label"`
	InnerLayerHex        string   `json:"inner_layer_hex"`
	InnerLayerDesc       string   `json:"inner_layer_desc"`
	SecondaryGarmentHex  string   `json:"secondary_garment_hex"`
	SecondaryGarmentDesc string   `json:"secondary_garment_desc"`
	FootwearHex          string   `json:"footwear_hex"`
	FootwearDesc         string   `json:"footwear_desc"`
	BackgroundHex        string   `json:"background_hex"`
	BackgroundDesc       string   `json:"background_desc"`
	ObservedBGExamples   []string `json:"observed_bg_examples"`
}

type jdAssetPersonaCard struct {
	ID          string `json:"id"`
	Gender      string `json:"gender"`
	Age         string `json:"age"`
	FaceBone    string `json:"face_bone"`
	Hair        string `json:"hair"`
	Expression  string `json:"expression"`
	Accessories string `json:"accessories"`
}

type jdAssetCameraLightingCard struct {
	ID        string `json:"id"`
	Device    string `json:"device"`
	DOF       string `json:"dof"`
	Light     string `json:"light"`
	ColorRule string `json:"color_rule"`
}

type jdSeedAssetSnapshot struct {
	Dir         string
	LoadedAt    time.Time
	PoseModUnix int64
	EnvModUnix  int64
	Poses       []jdAssetPoseItem
	Envs        []jdAssetEnvItem
	ColorMatrix map[string]jdAssetColorRule
	Personas    []jdAssetPersonaCard
	CameraCards []jdAssetCameraLightingCard
}

type jdMultimodalFourGridInput struct {
	Refs            []string
	Prompt          string
	RouteMode       string // wearable-3ref | object-2ref | object-1ref | fallback-1ref
	PrimaryHex      string
	ColorBucket     string
	PoseCount       int
	EnvSelectedPath string
}

var (
	jdAssetCacheMu sync.RWMutex
	jdAssetCache   *jdSeedAssetSnapshot
)

func resolveJdSeedAssetLibDir() string {
	if v := strings.TrimSpace(os.Getenv("JD_SEED_ASSET_LIB_DIR")); v != "" {
		return v
	}
	return defaultJdSeedAssetLibDir
}

func fileModUnix(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.ModTime().UnixNano()
}

func loadJdSeedAssetSnapshot() *jdSeedAssetSnapshot {
	dir := resolveJdSeedAssetLibDir()
	posePath := resolveFirstExistingVisualPackFile(
		dir,
		filepath.Join("规则", "动作索引.json"),
		filepath.Join("动作", "动作索引.json"),
		filepath.Join("pose_singles", "pose_index.json"),
	)
	envPath := resolveFirstExistingVisualPackFile(
		dir,
		filepath.Join("规则", "场景索引.json"),
		filepath.Join("场景", "场景索引.json"),
		filepath.Join("env_sheets", "env_index.json"),
	)
	poseMod := fileModUnix(posePath)
	envMod := fileModUnix(envPath)

	jdAssetCacheMu.RLock()
	cached := jdAssetCache
	jdAssetCacheMu.RUnlock()
	if cached != nil && cached.Dir == dir && cached.PoseModUnix == poseMod && cached.EnvModUnix == envMod && time.Since(cached.LoadedAt) < 2*time.Minute {
		return cached
	}

	snap := &jdSeedAssetSnapshot{
		Dir:         dir,
		LoadedAt:    time.Now(),
		PoseModUnix: poseMod,
		EnvModUnix:  envMod,
		ColorMatrix: map[string]jdAssetColorRule{},
	}

	if raw, err := os.ReadFile(posePath); err == nil {
		var list []jdAssetPoseItem
		if json.Unmarshal(raw, &list) == nil {
			for _, it := range list {
				if strings.TrimSpace(it.WireframePath) == "" {
					it.WireframePath = strings.TrimSpace(it.FilePath)
				}
				if strings.TrimSpace(it.PoseID) == "" {
					it.PoseID = strings.TrimSpace(it.ID)
				}
				if strings.TrimSpace(it.Cate3) == "" {
					it.Cate3 = strings.TrimSpace(it.CatL3)
				}
				if strings.TrimSpace(it.WireframePath) != "" {
					snap.Poses = append(snap.Poses, it)
				}
			}
		}
	}
	if raw, err := os.ReadFile(envPath); err == nil {
		var list []jdAssetEnvItem
		if json.Unmarshal(raw, &list) == nil {
			for _, it := range list {
				if strings.TrimSpace(it.Path) == "" {
					it.Path = strings.TrimSpace(it.FilePath)
				}
				if strings.TrimSpace(it.Cate3) == "" {
					it.Cate3 = strings.TrimSpace(it.CatL3)
				}
				if strings.TrimSpace(it.Path) != "" {
					snap.Envs = append(snap.Envs, it)
				}
			}
		}
	}
	colorMatrixPath := resolveFirstExistingVisualPackFile(
		dir,
		filepath.Join("规则", "色卡矩阵.json"),
		filepath.Join("色卡", "色卡矩阵.json"),
		filepath.Join("color_harmony", "color_harmony_matrix.json"),
	)
	if raw, err := os.ReadFile(colorMatrixPath); err == nil {
		_ = json.Unmarshal(raw, &snap.ColorMatrix)
	}
	personaPath := filepath.Join(dir, "规则", "素人骨相卡.json")
	if _, err := os.Stat(personaPath); err != nil {
		personaPath = filepath.Join(dir, "cards", "persona_cards.json")
	}
	if raw, err := os.ReadFile(personaPath); err == nil {
		_ = json.Unmarshal(raw, &snap.Personas)
	}
	cameraPath := filepath.Join(dir, "规则", "机位规则.json")
	if _, err := os.Stat(cameraPath); err != nil {
		cameraPath = filepath.Join(dir, "cards", "camera_lighting_cards.json")
	}
	if raw, err := os.ReadFile(cameraPath); err == nil {
		_ = json.Unmarshal(raw, &snap.CameraCards)
	}

	jdAssetCacheMu.Lock()
	jdAssetCache = snap
	jdAssetCacheMu.Unlock()
	return snap
}

func isJdObjectSku(sku model.JdSkuPoolItem) bool {
	joined := strings.ToLower(strings.TrimSpace(sku.CatL3 + " " + sku.CatL2 + " " + sku.SkuName + " " + sku.CollectedTitle))
	objectKeys := []string{
		"户外照明", "露营桌椅", "户外工具", "帐篷", "垫子",
		"头灯", "手电", "营地灯", "强光灯", "探照灯", "露营灯", "野营灯",
	}
	for _, kw := range objectKeys {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func isJdFootwearSku(sku model.JdSkuPoolItem) bool {
	joined := strings.TrimSpace(sku.CatL3 + " " + sku.CatL2 + " " + sku.SkuName)
	for _, kw := range []string{"鞋", "跑鞋", "板鞋", "运动鞋"} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

// inferJdSkuBodyZone 精准识别 6 大商品部位域：headwear | handwear | upper_body | lower_body | footwear | object。
func inferJdSkuBodyZone(sku model.JdSkuPoolItem) string {
	if isJdObjectSku(sku) {
		return "object"
	}
	joined := strings.ToLower(strings.TrimSpace(sku.CatL3 + " " + sku.CatL2 + " " + sku.SkuName + " " + sku.CollectedTitle))
	for _, kw := range []string{"冷帽", "针织帽", "渔夫帽", "棒球帽", "鸭舌帽", "雷锋帽", "防晒帽", "遮阳帽", "毛线帽", "帽", "头巾", "面罩", "护耳"} {
		if strings.Contains(joined, kw) {
			return "headwear"
		}
	}
	for _, kw := range []string{"手套", "护腕", "冰袖", "袖套"} {
		if strings.Contains(joined, kw) {
			return "handwear"
		}
	}
	if isJdFootwearSku(sku) {
		return "footwear"
	}
	for _, kw := range []string{"长裤", "卫裤", "冲锋裤", "速干裤", "休闲裤", "束脚裤", "运动裤", "裤"} {
		if strings.Contains(joined, kw) && !strings.Contains(joined, "冲锋衣裤") {
			return "lower_body"
		}
	}
	return "upper_body"
}

// expandColorRuleForBodyZone 保留 zone_overrides，并将当前 bodyZone 生效的协调配色字段展开到色卡顶层以兼容前后端消费。
func expandColorRuleForBodyZone(rawRule map[string]any, bodyZone, colorBucket, primaryHex string) map[string]any {
	out := make(map[string]any, len(rawRule)+10)
	for k, v := range rawRule {
		out[k] = v
	}
	if colorBucket != "" && jsonStringField(out, "bucket") == "" {
		out["bucket"] = colorBucket
	}
	if primaryHex != "" && jsonStringField(out, "primary_hex") == "" {
		out["primary_hex"] = primaryHex
	}
	if zOverrides, ok := out["zone_overrides"].(map[string]any); ok && bodyZone != "" {
		if activeRaw, ok2 := zOverrides[bodyZone].(map[string]any); ok2 {
			for k, v := range activeRaw {
				if v != nil {
					out[k] = v
				}
			}
		}
	}
	return out
}

func sampleJdMultiviewPrimaryColor(mvRaw []byte) (string, string) {
	img, _, err := image.Decode(bytes.NewReader(mvRaw))
	if err != nil {
		return "#3A424D", "dark_tone"
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return "#3A424D", "dark_tone"
	}
	stepX := w / 80
	if stepX < 1 {
		stepX = 1
	}
	stepY := h / 48
	if stepY < 1 {
		stepY = 1
	}
	var sumR, sumG, sumB, cnt int64
	var whiteCnt int64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r32, g32, b32, a32 := img.At(x, y).RGBA()
			if a32 < 0x8000 {
				continue
			}
			r, g, bl := int64(r32>>8), int64(g32>>8), int64(b32>>8)
			// 过滤白底或近白高光背景
			if r > 236 && g > 236 && bl > 236 {
				whiteCnt++
				continue
			}
			// 过滤纯黑极暗噪点
			if r < 14 && g < 14 && bl < 14 {
				continue
			}
			sumR += r
			sumG += g
			sumB += bl
			cnt++
		}
	}
	if cnt < 20 {
		if whiteCnt > 0 {
			return "#F2F1EC", "light_white"
		}
		return "#3A424D", "dark_tone"
	}
	avgR := float64(sumR) / float64(cnt)
	avgG := float64(sumG) / float64(cnt)
	avgB := float64(sumB) / float64(cnt)
	hexStr := fmt.Sprintf("#%02X%02X%02X", int(avgR+0.5), int(avgG+0.5), int(avgB+0.5))

	luma := (avgR*0.299 + avgG*0.587 + avgB*0.114) / 255.0
	maxC := avgR
	if avgG > maxC {
		maxC = avgG
	}
	if avgB > maxC {
		maxC = avgB
	}
	minC := avgR
	if avgG < minC {
		minC = avgG
	}
	if avgB < minC {
		minC = avgB
	}
	sat := 0.0
	if maxC > 1 {
		sat = (maxC - minC) / maxC
	}
	switch {
	case luma < 0.28:
		return hexStr, "dark_tone"
	case luma > 0.78 && sat < 0.22:
		return hexStr, "light_white"
	case sat >= 0.42:
		return hexStr, "vivid_accent"
	case (avgB-avgR)/255.0 > 0.06 || (avgG-avgR)/255.0 > 0.05:
		return hexStr, "cool_outdoor"
	default:
		return hexStr, "earth_neutral"
	}
}

func isBackPoseItem(p jdAssetPoseItem) bool {
	joined := p.CameraAngle + " " + p.HeadDirection + " " + p.ActionPromptCN
	for _, kw := range []string{"背影", "背面", "后背", "后视图", "从后", "后方俯拍"} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func normalizeCateMatchKey(s string) string {
	r := strings.NewReplacer("/", "_", " ", "", "-", "")
	return r.Replace(strings.TrimSpace(s))
}

func inferSkuGenderPreference(sku model.JdSkuPoolItem) string {
	txt := sku.SkuName + " " + sku.CollectedTitle
	hasMale := strings.Contains(txt, "男款") || strings.Contains(txt, "男士") || strings.Contains(txt, "男生")
	hasFemale := strings.Contains(txt, "女款") || strings.Contains(txt, "女士") || strings.Contains(txt, "女生")
	if hasMale && !hasFemale {
		return "男"
	}
	if hasFemale && !hasMale {
		return "女"
	}
	return ""
}

func selectJdAssetPoses(snap *jdSeedAssetSnapshot, sku model.JdSkuPoolItem, hasBack bool, slotIndex int) []jdAssetPoseItem {
	if snap == nil || len(snap.Poses) == 0 {
		return nil
	}
	targetCat := normalizeCateMatchKey(sku.CatL3)
	if targetCat == "" {
		targetCat = normalizeCateMatchKey(sku.CatL2)
	}
	isShoe := isJdFootwearSku(sku)
	prefGender := inferSkuGenderPreference(sku)

	slotPrefs := map[int][]string{
		1: {"FULL_BODY", "HALF_BODY", "DYNAMIC_SEATED", "FULL_BODY"},
		2: {"DYNAMIC_SEATED", "FULL_BODY", "HALF_BODY", "DYNAMIC_SEATED"},
		3: {"DETAIL_POV", "HALF_BODY", "DETAIL_POV", "FULL_BODY"},
		4: {"FULL_BODY", "DYNAMIC_SEATED", "HALF_BODY", "DETAIL_POV"},
		5: {"FULL_BODY", "HALF_BODY", "FULL_BODY", "DYNAMIC_SEATED"},
	}[slotIndex]
	if len(slotPrefs) == 0 {
		slotPrefs = []string{"FULL_BODY", "HALF_BODY", "DYNAMIC_SEATED", "DETAIL_POV"}
	}
	if isShoe {
		slotPrefs = []string{"FULL_BODY", "DYNAMIC_SEATED", "DETAIL_POV", "FULL_BODY"}
	}

	candidates := make([]jdAssetPoseItem, 0, len(snap.Poses))
	for _, p := range snap.Poses {
		if !hasBack && isBackPoseItem(p) {
			continue
		}
		if _, err := os.Stat(p.WireframePath); err != nil {
			continue
		}
		candidates = append(candidates, p)
	}
	if len(candidates) == 0 {
		return nil
	}

	scoreItem := func(p jdAssetPoseItem, desiredSlot string) int {
		score := 0
		if strings.EqualFold(p.Slot, desiredSlot) {
			score += 50
		}
		pc := normalizeCateMatchKey(p.Cate3)
		if targetCat != "" && pc == targetCat {
			score += 40
		} else if isShoe && strings.Contains(pc, "鞋") {
			score += 25
		} else if !isShoe && !strings.Contains(pc, "鞋") {
			score += 15
		}
		if prefGender != "" && strings.Contains(p.Gender, prefGender) {
			score += 18
		}
		if p.HasProp {
			score += 6
		}
		return score
	}

	picked := make([]jdAssetPoseItem, 0, 4)
	used := make(map[string]bool, 4)
	seedOffset := int(sku.ID+int64(slotIndex)*7) % len(candidates)
	for panelIdx := 0; panelIdx < 4; panelIdx++ {
		desired := slotPrefs[panelIdx]
		ordered := make([]jdAssetPoseItem, 0, len(candidates))
		for i := 0; i < len(candidates); i++ {
			ordered = append(ordered, candidates[(seedOffset+i)%len(candidates)])
		}
		sort.SliceStable(ordered, func(i, j int) bool {
			return scoreItem(ordered[i], desired) > scoreItem(ordered[j], desired)
		})
		for _, c := range ordered {
			if !used[c.PoseID] {
				used[c.PoseID] = true
				picked = append(picked, c)
				break
			}
		}
	}
	for len(picked) < 4 && len(candidates) > 0 {
		picked = append(picked, candidates[(seedOffset+len(picked))%len(candidates)])
	}
	return picked
}

func selectJdAssetEnv(snap *jdSeedAssetSnapshot, sku model.JdSkuPoolItem, slotIndex int, isObject bool) *jdAssetEnvItem {
	if snap == nil || len(snap.Envs) == 0 {
		return nil
	}
	targetCat := normalizeCateMatchKey(sku.CatL3)
	valid := make([]jdAssetEnvItem, 0, len(snap.Envs))
	for _, e := range snap.Envs {
		if _, err := os.Stat(e.Path); err == nil {
			valid = append(valid, e)
		}
	}
	if len(valid) == 0 {
		return nil
	}
	scoreEnv := func(e jdAssetEnvItem) int {
		sc := 0
		ec := normalizeCateMatchKey(e.Cate3)
		if targetCat != "" && ec == targetCat {
			sc += 50
		} else if isObject {
			for _, kw := range []string{"照明", "露营", "工具", "帐篷", "冲锋衣", "户外"} {
				if strings.Contains(ec, kw) || strings.Contains(e.EnvPromptCN, kw) {
					sc += 30
					break
				}
			}
		} else if !strings.Contains(ec, "照明") {
			sc += 15
		}
		if strings.Contains(e.EnvPromptCN, "户外") || strings.Contains(e.EnvPromptCN, "公园") || strings.Contains(e.EnvPromptCN, "街") {
			sc += 8
		}
		return sc
	}
	offset := int(sku.ID+int64(slotIndex)*3) % len(valid)
	ordered := make([]jdAssetEnvItem, 0, len(valid))
	for i := 0; i < len(valid); i++ {
		ordered = append(ordered, valid[(offset+i)%len(valid)])
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return scoreEnv(ordered[i]) > scoreEnv(ordered[j])
	})
	chosen := ordered[0]
	return &chosen
}

// composeFourWireframesTo2x2DataURI 将 4 张单人解剖线稿无损缩放居中拼接成一张 2400×3200 2×2 PNG DataURI。
func composeFourWireframesTo2x2DataURI(poses []jdAssetPoseItem) (string, error) {
	paths := make([]string, 0, len(poses))
	for _, p := range poses {
		paths = append(paths, p.WireframePath)
	}
	return composePosePathsTo2x2DataURI(paths, 2400, 3200)
}

// composePosePathsTo2x2DataURI 使用 Go 标准库 image + xdraw.CatmullRom 将 4 张单张动作线稿无缝拼接为指定分辨率（默认 2400×3200）纯白底 2×2 PNG DataURI。
func composePosePathsTo2x2DataURI(posePaths []string, totalW, totalH int) (string, error) {
	if len(posePaths) < 4 {
		return "", fmt.Errorf("动作线稿不足 4 张（实际 %d）", len(posePaths))
	}
	if totalW <= 0 || totalH <= 0 {
		totalW, totalH = 2400, 3200
	}
	cellW := totalW / 2
	cellH := totalH / 2
	canvas := image.NewRGBA(image.Rect(0, 0, cellW*2, cellH*2))
	imagedraw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, image.Point{}, imagedraw.Src)

	for i := 0; i < 4; i++ {
		p := strings.TrimSpace(posePaths[i])
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("读取动作线稿 %s 失败: %w", p, err)
		}
		srcImg, _, decErr := image.Decode(bytes.NewReader(raw))
		if decErr != nil {
			return "", fmt.Errorf("解码动作线稿 %s 失败: %w", p, decErr)
		}
		sb := srcImg.Bounds()
		sw, sh := sb.Dx(), sb.Dy()
		if sw <= 0 || sh <= 0 {
			continue
		}
		scaleX := float64(cellW) / float64(sw)
		scaleY := float64(cellH) / float64(sh)
		scale := scaleX
		if scaleY < scale {
			scale = scaleY
		}
		nw := int(float64(sw)*scale + 0.5)
		nh := int(float64(sh)*scale + 0.5)
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		col := i % 2
		row := i / 2
		ox := col*cellW + (cellW-nw)/2
		oy := row*cellH + (cellH-nh)/2
		dstRect := image.Rect(ox, oy, ox+nw, oy+nh)
		xdraw.CatmullRom.Scale(canvas, dstRect, srcImg, sb, imagedraw.Over, nil)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// composeEnvPathsTo2x2JPEGDataURI 将 4 张实景空镜按 3:4 无缝紧贴拼接为 2400×3200（每象限 1200×1600）2×2 实景参考大图（零白边/零网格线）。
func composeEnvPathsTo2x2JPEGDataURI(envPaths []string, totalW, totalH int) (string, error) {
	if len(envPaths) < 4 {
		return "", fmt.Errorf("实景空镜不足 4 张（实际 %d）", len(envPaths))
	}
	if totalW <= 0 || totalH <= 0 {
		totalW, totalH = 2400, 3200
	}
	cellW := totalW / 2
	cellH := totalH / 2
	canvas := image.NewRGBA(image.Rect(0, 0, cellW*2, cellH*2))
	for i := 0; i < 4; i++ {
		p := strings.TrimSpace(envPaths[i])
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("读取实景空镜 %s 失败: %w", p, err)
		}
		srcImg, _, decErr := image.Decode(bytes.NewReader(raw))
		if decErr != nil {
			return "", fmt.Errorf("解码实景空镜 %s 失败: %w", p, decErr)
		}
		cropRect := cropToExact3x4Aspect(srcImg.Bounds())
		col := i % 2
		row := i / 2
		dstRect := image.Rect(col*cellW, row*cellH, (col+1)*cellW, (row+1)*cellH)
		xdraw.CatmullRom.Scale(canvas, dstRect, srcImg, cropRect, xdraw.Over, nil)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 92}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func fileToImageDataURI(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	mime := http.DetectContentType(raw)
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
}

// encodeJdGridRefFileToDataURI 编码四宫格 1～9 独立参考图为紧凑 DataURI（<= 900KB 直接透传，超出时等比缩放到长边 <= 1600 并编码为 Quality 90 JPEG）。
func encodeJdGridRefFileToDataURI(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	const maxDirectBytes = 900 * 1024
	if len(raw) <= maxDirectBytes {
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}
	src, _, decErr := image.Decode(bytes.NewReader(raw))
	if decErr != nil || src == nil {
		return fileToImageDataURI(path)
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return fileToImageDataURI(path)
	}
	const maxLongEdge = 1600
	targetImg := src
	if sw > maxLongEdge || sh > maxLongEdge {
		var nw, nh int
		if sw >= sh {
			nw = maxLongEdge
			nh = max(1, int(float64(sh)*float64(maxLongEdge)/float64(sw)))
		} else {
			nh = maxLongEdge
			nw = max(1, int(float64(sw)*float64(maxLongEdge)/float64(sh)))
		}
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, sb, xdraw.Over, nil)
		targetImg = dst
	}
	var buf bytes.Buffer
	if jErr := jpeg.Encode(&buf, targetImg, &jpeg.Options{Quality: 90}); jErr != nil {
		return fileToImageDataURI(path)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func pickPersonaCard(snap *jdSeedAssetSnapshot, sku model.JdSkuPoolItem, slotIndex int) jdAssetPersonaCard {
	if snap != nil && len(snap.Personas) > 0 {
		pref := inferSkuGenderPreference(sku)
		for idx := range snap.Personas {
			p := snap.Personas[(int(sku.ID)+slotIndex+idx)%len(snap.Personas)]
			if pref == "" || p.Gender == pref {
				return p
			}
		}
		return snap.Personas[int(sku.ID+int64(slotIndex))%len(snap.Personas)]
	}
	return jdAssetPersonaCard{
		Gender:      "女",
		Age:         "25岁",
		FaceBone:    "自然东亚骨相面部轮廓，肤质保留真实毛孔与自然微肌理",
		Hair:        "自然日常高颅顶黑茶色碎发",
		Expression:  "自然看向侧前方，神态松弛真实",
		Accessories: "简洁无标日常配饰",
	}
}

func pickCameraCard(snap *jdSeedAssetSnapshot, sku model.JdSkuPoolItem, slotIndex int) jdAssetCameraLightingCard {
	if snap != nil && len(snap.CameraCards) > 0 {
		return snap.CameraCards[int(sku.ID+int64(slotIndex))%len(snap.CameraCards)]
	}
	return jdAssetCameraLightingCard{
		Device:    "35mm / iPhone 原生广角直拍",
		DOF:       "真实自然景深，地面与墙面纹理清晰",
		Light:     "自然漫射天光，保留真实物理投影与材质肌理",
		ColorRule: "白平衡自然写实，严禁重滤镜偏色",
	}
}

// BuildJdMultimodalFourGridInput 依据商品属性自动分流「穿搭三图融合」与「器物无人体双图融合」，资产库不可用时自动优雅降级为单图兜底。
func (s *Server) BuildJdMultimodalFourGridInput(sku model.JdSkuPoolItem, mv model.JdSkuMultiview, mvRaw []byte, mvRef string, slotIndex int) jdMultimodalFourGridInput {
	arch := resolveJdArchetypeBySlot(slotIndex)
	itemName := strings.TrimSpace(sku.SkuName)
	if itemName == "" {
		itemName = strings.TrimSpace(sku.CollectedTitle)
	}
	if itemName == "" {
		itemName = "核心电商单品"
	}

	snap := loadJdSeedAssetSnapshot()
	primaryHex, colorBucket := sampleJdMultiviewPrimaryColor(mvRaw)
	colorRule, hasColorRule := snap.ColorMatrix[colorBucket]

	isObject := isJdObjectSku(sku)
	if isObject {
		envItem := selectJdAssetEnv(snap, sku, slotIndex, true)
		refs := []string{mvRef}
		routeMode := "object-1ref"
		envRefDesc := "户外营地木质桌面、深灰岩石或林荫步道真实环境光影"
		envPicClause := ""
		envPath := ""
		if envItem != nil {
			if envDataURI, err := fileToImageDataURI(envItem.Path); err == nil && envDataURI != "" {
				refs = append(refs, envDataURI)
				routeMode = "object-2ref"
				envPath = envItem.Path
				envRefDesc = envItem.EnvPromptCN
				envPicClause = "- @图2：纯净户外/桌面空镜空间透视与环境光影锚点（禁止出现多余人物或拼图裂隙）\n"
			}
		}

		backRule := "严格保持 @图1 实物外观、灯头结构、绑带印字、开关按键与配色比例 100% 一致，禁止幻觉新增未出现的配件。"
		if !mv.HasBack {
			backRule += " 缺背视角锁定（has_back=false）：4 格仅展示正面、45度侧俯拍、细节按键与挂载正面，严禁脑补或生成背面视角。"
		}

		cam := pickCameraCard(snap, sku, slotIndex)
		prompt := fmt.Sprintf(
			"【参考图定序】\n- %s（唯一商品物理真值：%s；摘要：%s；主品采样固有色：%s）\n%s\n"+
				"【方向定位】Slot %d · %s：%s。\n\n"+
				"【2×2 四宫格实拍分镜（器物路由，禁止全身摆拍模特，仅微距握持可局部露手）】\n"+
				"- 左上格（营地静物陈列）：商品自然置于户外原木营地桌或干燥花岗岩面上，旁置无标露营杯或折叠帆布包角衬托真实体积感；\n"+
				"- 右上格（真实环境挂载）：商品稳固挂载于深色户外帽檐或无标登山包织带前侧，呈现户外使用就绪状态；\n"+
				"- 左下格（局部手持与工艺微距）：一只自然写实亚洲成年手部轻握机身（五指比例真实），食指轻按功能开关按键，近距展示外壳磨砂肌理、灯杯或卡扣五金工艺；\n"+
				"- 右下格（黄昏/室内弱光氛围实测）：保留环境真实建筑地面纹理下展示贴近实物表面（约0.5米近距）的柔和真实照明光斑质感，严禁浮夸科幻激光光束或大字发光海报特效。\n\n"+
				"【防污染铁律】\n"+
				"1. 严禁把 @图1 的白底展板边框、白底灰字、图框隔断带入成片；4 格之间必须零白边、零黑线、零文字标签、零水印、零UI角标。\n"+
				"2. %s\n"+
				"3. 摄影参数：%s；%s；%s。",
			strings.Join(func() []string {
				tags := make([]string, len(refs))
				for i := range refs {
					tags[i] = fmt.Sprintf("@图%d", i+1)
				}
				return tags
			}(), " "),
			itemName,
			strings.TrimSpace(mv.Summary),
			primaryHex,
			envPicClause,
			arch.SlotIndex,
			arch.Name,
			envRefDesc,
			backRule,
			cam.Device,
			cam.DOF,
			cam.Light,
		)

		return jdMultimodalFourGridInput{
			Refs:            refs,
			Prompt:          prompt,
			RouteMode:       routeMode,
			PrimaryHex:      primaryHex,
			ColorBucket:     colorBucket,
			EnvSelectedPath: envPath,
		}
	}

	poses := selectJdAssetPoses(snap, sku, mv.HasBack, slotIndex)
	envItem := selectJdAssetEnv(snap, sku, slotIndex, false)
	if len(poses) < 4 || envItem == nil {
		return jdMultimodalFourGridInput{
			Refs:        []string{mvRef},
			Prompt:      compileJdFourGridPostPrompt(sku, mv, slotIndex),
			RouteMode:   "fallback-1ref",
			PrimaryHex:  primaryHex,
			ColorBucket: colorBucket,
		}
	}

	poseDataURI, pErr := composeFourWireframesTo2x2DataURI(poses)
	envDataURI, eErr := fileToImageDataURI(envItem.Path)
	if pErr != nil || eErr != nil || poseDataURI == "" || envDataURI == "" {
		return jdMultimodalFourGridInput{
			Refs:        []string{mvRef},
			Prompt:      compileJdFourGridPostPrompt(sku, mv, slotIndex),
			RouteMode:   "fallback-1ref",
			PrimaryHex:  primaryHex,
			ColorBucket: colorBucket,
		}
	}

	persona := pickPersonaCard(snap, sku, slotIndex)
	cam := pickCameraCard(snap, sku, slotIndex)
	colorDesc := ""
	if hasColorRule {
		colorDesc = fmt.Sprintf("【%s穿搭矩阵】内搭%s（%s），下装%s（%s），鞋履%s（%s），场景基调%s（%s）",
			colorRule.Label,
			colorRule.InnerLayerHex, colorRule.InnerLayerDesc,
			colorRule.SecondaryGarmentHex, colorRule.SecondaryGarmentDesc,
			colorRule.FootwearHex, colorRule.FootwearDesc,
			colorRule.BackgroundHex, colorRule.BackgroundDesc,
		)
	} else {
		colorDesc = fmt.Sprintf("主品实测固有色 %s，搭配低饱和燕麦米、浅灰或深炭无标基础单品形成克制层次对比", primaryHex)
	}

	backRule := "4 格整体穿搭需保持 @图1 已验证的正面/侧面/背面版型、拉链、印花与裁剪细节 100% 一致，禁止凭空添加未出现的口袋或标徽。"
	if !mv.HasBack {
		backRule = "CRITICAL 缺背视角锁定（has_back=false）：@图1 未包含经过验证的背面图，所有 4 个分镜格只允许出现正面、45度斜侧或侧面动作与细节特写，严禁生成任何背影、后背印花或脑补背面结构！"
	}

	gridLabels := [4]string{"左上格", "右上格", "左下格", "右下格"}
	var poseLines strings.Builder
	for i := 0; i < 4; i++ {
		propClause := ""
		if poses[i].HasProp && strings.TrimSpace(poses[i].PropGenericDesc) != "" {
			propClause = fmt.Sprintf("；环境道具：%s", strings.TrimSpace(poses[i].PropGenericDesc))
		}
		poseLines.WriteString(fmt.Sprintf("- %s：%s；手部：%s%s。\n",
			gridLabels[i],
			strings.TrimSpace(poses[i].ActionPromptCN),
			strings.TrimSpace(poses[i].HandGesture),
			propClause,
		))
	}

	prompt := fmt.Sprintf(
		"【参考图定序】\n"+
			"- @图1（唯一商品物理事实锚点）：[%s]（Verified summary: %s；实测主品色 %s）。4 格内目标单品颜色、版型、走线与材质必须 100%% 复刻 @图1。\n"+
			"- @图2（2×2 人体动作与手势构图参考）：严格对齐 @图2 四格肢体动作与重心，严禁把黑白线稿、关节点或石膏人台画入成片，必须渲染为真人实拍。\n"+
			"- @图3（真实物理空间与光影锚点）：参照 @图3 的真实生活空间材质与光影（%s），同人同景连拍。\n\n"+
			"【种草方向】Slot %d · %s（%s）。\n"+
			"【唯一人物外貌锁定】%s，%s，%s，%s，%s，%s。\n"+
			"【配色穿搭秩序】%s。\n\n"+
			"【逐格动作与手势指令】\n%s\n"+
			"【硬性防污染门禁】\n"+
			"1. 严禁把 @图1 的白底展板背景、白框格子或文字标签带入成片；4 格之间必须零白边、零黑框、零分割线、零文字与水印。\n"+
			"2. %s\n"+
			"3. 摄影参数：%s；%s；%s；%s。",
		itemName,
		strings.TrimSpace(mv.Summary),
		primaryHex,
		strings.TrimSpace(envItem.EnvPromptCN),
		arch.SlotIndex,
		arch.Name,
		arch.CopyFocus,
		persona.Gender,
		persona.Age,
		persona.FaceBone,
		persona.Hair,
		persona.Expression,
		persona.Accessories,
		colorDesc,
		poseLines.String(),
		backRule,
		cam.Device,
		cam.DOF,
		cam.Light,
		cam.ColorRule,
	)

	return jdMultimodalFourGridInput{
		Refs:            []string{mvRef, poseDataURI, envDataURI},
		Prompt:          prompt,
		RouteMode:       "wearable-3ref",
		PrimaryHex:      primaryHex,
		ColorBucket:     colorBucket,
		PoseCount:       len(poses),
		EnvSelectedPath: envItem.Path,
	}
}
