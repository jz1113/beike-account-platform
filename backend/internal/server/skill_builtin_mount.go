package server

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

//go:embed builtin_skills
var builtinSkillsFS embed.FS

const (
	// SkillCodeJdSeedCopywriting 京东种草标题与文案生成 Skill 编码（仅限 jd_graphic）
	SkillCodeJdSeedCopywriting = "jd-seed-copywriting"
	// SkillCodeJdSmartImageFilter 京东商品池智能筛图 Skill 编码（仅限 jd_graphic、jd_video）
	SkillCodeJdSmartImageFilter = "jd-smart-image-filter"
	// SkillCodeJdProductMultiview 京东商品 16:9 多视图生成 Skill 编码（仅限 jd_graphic、jd_video）
	SkillCodeJdProductMultiview = "wupin-duoshitu"
	// SkillCodeJdGraphicPromptOrchestrator 京东图文 Prompt 编排与视觉资产联动 Skill 编码（仅限 jd_graphic）
	SkillCodeJdGraphicPromptOrchestrator = "jd-graphic-prompt-orchestrator"
	// SkillCodeJdVideoPromptOrchestrator 京东视频 Prompt 编排与 15s MAGI-2 时间轴技能编码（仅限 jd_video）
	SkillCodeJdVideoPromptOrchestrator = "jd-video-prompt-orchestrator"
	// SkillCodeJdSeedAssetDistiller 京东种草实拍视觉素材提炼 Skill 编码（仅限 jd_graphic）
	SkillCodeJdSeedAssetDistiller = "jd-seed-asset-distiller"
	// SkillCodePhotographerComposition 摄影师构图与手机焦段总监 Skill 编码（仅限 jd_graphic、jd_video）
	SkillCodePhotographerComposition = "photographer-composition"
)

var jdSmartImageFilterAllowedProjects = []string{"jd_graphic", "jd_video"}

func mustReadEmbeddedSkillFile(skillCode, relPath string) string {
	data, err := builtinSkillsFS.ReadFile(path.Join("builtin_skills", skillCode, relPath))
	if err != nil {
		return ""
	}
	return string(data)
}

func shouldSkipSkillArtifact(name string, isDir bool) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if isDir {
		return name == "tests" || name == "__pycache__"
	}
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".pyc") || strings.HasSuffix(lower, ".pyo") || strings.HasSuffix(lower, "_bin")
}

func loadEmbeddedSkillFiles(skillCode string) (map[string]string, map[string]bool) {
	files := make(map[string]string)
	syncPaths := make(map[string]bool)
	prefix := path.Join("builtin_skills", skillCode)
	_ = fs.WalkDir(builtinSkillsFS, prefix, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if p != prefix && shouldSkipSkillArtifact(d.Name(), true) {
				return fs.SkipDir
			}
			return nil
		}
		if shouldSkipSkillArtifact(d.Name(), false) {
			return nil
		}
		raw, rErr := builtinSkillsFS.ReadFile(p)
		if rErr != nil {
			return nil
		}
		rel := strings.TrimPrefix(p, prefix+"/")
		if rel == "" || rel == p {
			return nil
		}
		files[rel] = string(raw)
		syncPaths[rel] = true
		return nil
	})
	return files, syncPaths
}

var (
	jdSmartImageFilterSkillMarkdown             = mustReadEmbeddedSkillFile(SkillCodeJdSmartImageFilter, "SKILL.md")
	jdSmartImageFilterCategoryRefMarkdown       = mustReadEmbeddedSkillFile(SkillCodeJdSmartImageFilter, "references/category-filter-rules.md")
	jdSmartImageFilterUserPromptTemplate        = mustReadEmbeddedSkillFile(SkillCodeJdSmartImageFilter, "resources/user_prompt_template.md")
	jdProductMultiviewSkillMarkdown             = mustReadEmbeddedSkillFile(SkillCodeJdProductMultiview, "SKILL.md")
	jdSeedCopywritingFallbackMarkdown           = mustReadEmbeddedSkillFile(SkillCodeJdSeedCopywriting, "SKILL.md")
	jdGraphicPromptOrchestratorFallbackMarkdown = mustReadEmbeddedSkillFile(SkillCodeJdGraphicPromptOrchestrator, "SKILL.md")
)

func defaultJdSmartImageFilterSkillBody() string {
	fm := parseSkillMarkdown(jdSmartImageFilterSkillMarkdown)
	return strings.TrimSpace(fm.Body) + "\n\n" + strings.TrimSpace(jdSmartImageFilterCategoryRefMarkdown)
}

func resolveNormalizedSkillDir(st *store.Store, code string) string {
	rawDir := filepath.Join(st.DataDir(), "skills", code)
	absDir, err := filepath.Abs(rawDir)
	if err != nil {
		return filepath.Clean(rawDir)
	}
	return absDir
}

func hasDoubleUploadsPath(p string) bool {
	s := filepath.ToSlash(strings.TrimSpace(p))
	return strings.Contains(s, "/uploads/uploads/") || strings.HasSuffix(s, "/uploads/uploads")
}

func scanSkillDirFiles(skillDir string) ([]model.SkillFileEntry, error) {
	entries := make([]model.SkillFileEntry, 0)
	err := filepath.WalkDir(skillDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != skillDir && shouldSkipSkillArtifact(d.Name(), true) {
				return filepath.SkipDir
			}
			return nil
		}
		if shouldSkipSkillArtifact(d.Name(), false) {
			return nil
		}
		rel, rErr := filepath.Rel(skillDir, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		data, rdErr := os.ReadFile(path)
		if rdErr != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		entries = append(entries, model.SkillFileEntry{
			Path:   relSlash,
			Size:   int64(len(data)),
			Sha256: hex.EncodeToString(sum[:8]),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Path == "SKILL.md" {
			return true
		}
		if entries[j].Path == "SKILL.md" {
			return false
		}
		return entries[i].Path < entries[j].Path
	})
	return entries, nil
}

func writeBuiltinSkillFilesIfMissing(skillDir string, fileMap map[string]string, force bool) ([]model.SkillFileEntry, error) {
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(fileMap))
	for k := range fileMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "SKILL.md" {
			return true
		}
		if keys[j] == "SKILL.md" {
			return false
		}
		return keys[i] < keys[j]
	})

	entries := make([]model.SkillFileEntry, 0, len(keys))
	for _, rel := range keys {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		var data []byte
		if !force {
			if existing, rErr := os.ReadFile(full); rErr == nil && len(existing) > 0 {
				data = existing
			}
		}
		if len(data) == 0 {
			data = []byte(fileMap[rel])
			mode := os.FileMode(0o644)
			if strings.HasSuffix(rel, ".py") {
				mode = 0o755
			}
			if err := os.WriteFile(full, data, mode); err != nil {
				return nil, err
			}
		}
		sum := sha256.Sum256(data)
		entries = append(entries, model.SkillFileEntry{
			Path:   rel,
			Size:   int64(len(data)),
			Sha256: hex.EncodeToString(sum[:8]),
		})
	}
	return entries, nil
}

// EnsureBuiltinCenterSkills 幂等挂载平台主控业务项目专属 Skill（智能筛图、商品多视图生成、京东种草文案、图文Prompt编排），保留同版本后台在线编辑正文不覆盖。
func EnsureBuiltinCenterSkills(st *store.Store, actor string) (int64, error) {
	if st == nil {
		return 0, nil
	}
	if strings.TrimSpace(actor) == "" {
		actor = "系统初始化"
	}

	allSkills, _ := st.ListCenterSkills()
	skillByCode := make(map[string]*model.CenterSkill, len(allSkills))
	for i := range allSkills {
		cp := allSkills[i]
		codeKey := strings.ToLower(strings.TrimSpace(cp.SkillCode))
		if codeKey != "" {
			skillByCode[codeKey] = &cp
		}
	}

	filterFiles, filterSync := loadEmbeddedSkillFiles(SkillCodeJdSmartImageFilter)
	multiviewFiles, multiviewSync := loadEmbeddedSkillFiles(SkillCodeJdProductMultiview)
	copyFiles, copySync := loadEmbeddedSkillFiles(SkillCodeJdSeedCopywriting)
	orchFiles, orchSync := loadEmbeddedSkillFiles(SkillCodeJdGraphicPromptOrchestrator)
	videoOrchFiles, videoOrchSync := loadEmbeddedSkillFiles(SkillCodeJdVideoPromptOrchestrator)
	distillerFiles, distillerSync := loadEmbeddedSkillFiles(SkillCodeJdSeedAssetDistiller)
	compFiles, compSync := loadEmbeddedSkillFiles(SkillCodePhotographerComposition)

	specs := []builtinSkillMountSpec{
		{
			SkillCode:             SkillCodeJdSmartImageFilter,
			DefaultName:           "智能筛图",
			ProjectKeys:           append([]string(nil), jdSmartImageFilterAllowedProjects...),
			Version:               "2.2.0",
			Capabilities:          []string{"multimodal", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         filterFiles,
			DriftSyncPaths:        filterSync,
			EnvLog:                "Python 3 标准库筛图裁决校验脚本（scripts/validate_filter_json.py）与分品类规则已全量内置就绪（v2.2.0），仅限京东图文与京东视频项目隔离调用。",
		},
		{
			SkillCode:             SkillCodeJdProductMultiview,
			DefaultName:           "商品多视图生成",
			ProjectKeys:           []string{"jd_graphic", "jd_video"},
			Version:               "2.3.0",
			Capabilities:          []string{"image", "multimodal"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         multiviewFiles,
			DriftSyncPaths:        multiviewSync,
			EnvLog:                "商品 16:9 多视图生成规范、16:9 主模板与多品类盘点模板已全量内置就绪（v2.3.0）；覆盖服饰/鞋靴/裤装/配饰/照明实证锚点。",
		},
		{
			SkillCode:             SkillCodeJdSeedCopywriting,
			DefaultName:           "标题文案生成",
			ProjectKeys:           []string{"jd_graphic", "jd_video"},
			Version:               "2.6.0",
			Capabilities:          []string{"multimodal", "ai_databank"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         copyFiles,
			DriftSyncPaths:        copySync,
			EnvLog:                "京东种草标题文案规范（v2.6.0 全量内置：31KB品类打法库 + 同SKU 5槽位标题防撞锁 + 15s口播字数卡尺 + 9层合规自愈脚本）已就绪。",
		},
		{
			SkillCode:             SkillCodeJdGraphicPromptOrchestrator,
			DefaultName:           "图文Prompt编排",
			ProjectKeys:           []string{"jd_graphic"},
			Version:               "4.0.0",
			Capabilities:          []string{"multimodal", "text", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         orchFiles,
			DriftSyncPaths:        orchSync,
			EnvLog:                "京东图文 Prompt 编排脚本（v4.0.0 Stage A→B 实景定妆 + 同SKU 5组全量防重 + 真实神态道具 + Apple iOS相机取景器）已就绪。",
		},
		{
			SkillCode:             SkillCodeJdVideoPromptOrchestrator,
			DefaultName:           "视频Prompt编排",
			ProjectKeys:           []string{"jd_video"},
			Version:               "1.0.0",
			Capabilities:          []string{"multimodal", "text", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         videoOrchFiles,
			DriftSyncPaths:        videoOrchSync,
			EnvLog:                "京东视频 Prompt 编排脚本（v1.0.0 9:16 底部小黄车避让首镜 + MAGI-2 15s 三段式时间轴 + 缺背禁转与画外音闭唇锁）已就绪。",
		},
		{
			SkillCode:             SkillCodeJdSeedAssetDistiller,
			DefaultName:           "视觉素材提炼",
			ProjectKeys:           []string{"jd_graphic"},
			Version:               "7.0.0",
			Capabilities:          []string{"multimodal", "image", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         distillerFiles,
			DriftSyncPaths:        distillerSync,
			EnvLog:                "视觉素材清洗与动态提炼引擎（v7.0.0 中文分层资产包 + PRO 6000 常驻 Qwen-Image-2.1-Turbo + LaMa/YOLO/VLM 双重门禁）已内置纳管。",
		},
		{
			SkillCode:             SkillCodePhotographerComposition,
			DefaultName:           "摄影机构图总监",
			ProjectKeys:           []string{"jd_graphic", "jd_video"},
			Version:               "2.1.0",
			Capabilities:          []string{"image", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles:         compFiles,
			DriftSyncPaths:        compSync,
			EnvLog:                "摄影师构图与手机焦段总监（v2.1.0 纯CPU几何测绘 + #121212粗黑线稿重排 + Apple iOS原生相机取景器）已内置纳管。",
		},
	}

	var firstSkillID int64
	for idx, spec := range specs {
		id, mErr := ensureJdProjectSkillMounted(
			st,
			skillByCode[strings.ToLower(spec.SkillCode)],
			actor,
			spec,
		)
		if idx == 0 {
			if mErr != nil {
				return 0, mErr
			}
			firstSkillID = id
		}
	}
	return firstSkillID, nil
}

type builtinSkillMountSpec struct {
	SkillCode             string
	DefaultName           string
	ProjectKeys           []string
	Version               string
	Capabilities          []string
	MountOnlyIfDiskExists bool
	FallbackFiles         map[string]string
	DriftSyncPaths        map[string]bool
	EnvLog                string
}

func skillDirHasDrift(skillDir string, fallbackFiles map[string]string, syncPaths map[string]bool) bool {
	if len(syncPaths) == 0 {
		return false
	}
	for rel := range syncPaths {
		want, ok := fallbackFiles[rel]
		if !ok || len(want) == 0 {
			continue
		}
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		diskBytes, err := os.ReadFile(full)
		if err != nil {
			return true
		}
		if sha256.Sum256([]byte(want)) != sha256.Sum256(diskBytes) {
			return true
		}
	}
	return false
}

func skillFileEntriesDiffer(a, b []model.SkillFileEntry) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i].Path != b[i].Path || a[i].Size != b[i].Size || a[i].Sha256 != b[i].Sha256 {
			return true
		}
	}
	return false
}

func syncDriftedFallbackFiles(skillDir string, fallbackFiles map[string]string, syncPaths map[string]bool) error {
	if len(syncPaths) == 0 {
		return nil
	}
	subset := make(map[string]string, len(syncPaths))
	for rel := range syncPaths {
		if content, ok := fallbackFiles[rel]; ok && len(content) > 0 {
			subset[rel] = content
		}
	}
	if len(subset) == 0 {
		return nil
	}
	_, err := writeBuiltinSkillFilesIfMissing(skillDir, subset, true)
	return err
}

func ensureJdProjectSkillMounted(st *store.Store, existing *model.CenterSkill, actor string, spec builtinSkillMountSpec) (int64, error) {
	normDir := resolveNormalizedSkillDir(st, spec.SkillCode)
	if existing != nil {
		origDir := strings.TrimSpace(existing.StorageDir)
		targetDir := origDir
		doubleUploads := hasDoubleUploadsPath(targetDir)
		missingAbsDir := false
		if targetDir != "" && filepath.IsAbs(targetDir) {
			if stInfo, sErr := os.Stat(targetDir); sErr != nil || !stInfo.IsDir() {
				missingAbsDir = true
			}
		}
		if targetDir == "" || doubleUploads || missingAbsDir {
			targetDir = normDir
		}
		prevDiskRaw, prevDiskErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md"))
		skillMDDrifted := false
		if !spec.MountOnlyIfDiskExists && spec.FallbackFiles["SKILL.md"] != "" {
			if prevDiskErr != nil || sha256.Sum256(prevDiskRaw) != sha256.Sum256([]byte(spec.FallbackFiles["SKILL.md"])) {
				skillMDDrifted = true
			}
		}
		isSystemActor := existing.UpdatedBy == "" || existing.UpdatedBy == "系统初始化" || existing.UpdatedBy == "系统启动挂载" || existing.UpdatedBy == actor
		promptUnlocked := strings.TrimSpace(existing.PromptContent) == ""
		if !promptUnlocked && isSystemActor {
			if prevDiskErr == nil {
				prevFM := parseSkillMarkdown(string(prevDiskRaw))
				curPrompt := strings.TrimSpace(existing.PromptContent)
				if curPrompt == strings.TrimSpace(prevFM.Body) || curPrompt == strings.TrimSpace(string(prevDiskRaw)) {
					promptUnlocked = true
				} else if trimmedDisk := strings.TrimSpace(strings.TrimPrefix(string(prevDiskRaw), "\uFEFF")); strings.HasPrefix(trimmedDisk, "---") {
					if parts := strings.SplitN(trimmedDisk, "---", 3); len(parts) == 3 && curPrompt == strings.TrimSpace(parts[2]) {
						promptUnlocked = true
					}
				}
			} else {
				promptUnlocked = true
			}
		}
		versionChanged := strings.TrimSpace(existing.Version) != strings.TrimSpace(spec.Version)
		driftDetected := !spec.MountOnlyIfDiskExists && skillDirHasDrift(targetDir, spec.FallbackFiles, spec.DriftSyncPaths)

		if !spec.MountOnlyIfDiskExists {
			if versionChanged || driftDetected {
				_ = syncDriftedFallbackFiles(targetDir, spec.FallbackFiles, spec.DriftSyncPaths)
			}
			_, _ = writeBuiltinSkillFilesIfMissing(targetDir, spec.FallbackFiles, false)
		}
		entries, scanErr := scanSkillDirFiles(targetDir)
		if (scanErr != nil || len(entries) == 0) && !spec.MountOnlyIfDiskExists {
			entries, _ = writeBuiltinSkillFilesIfMissing(targetDir, spec.FallbackFiles, false)
		}

		needSave := origDir == "" || doubleUploads || missingAbsDir || driftDetected || (len(entries) > 0 && skillFileEntriesDiffer(existing.Files, entries))
		if versionChanged || (skillMDDrifted && promptUnlocked) {
			var skillRaw []byte
			loadedFromDisk := false
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				skillRaw = raw
				loadedFromDisk = true
			} else {
				skillRaw = []byte(spec.FallbackFiles["SKILL.md"])
			}
			fm := parseSkillMarkdown(string(skillRaw))
			existing.Version = spec.Version
			if strings.TrimSpace(fm.Description) == "" && spec.FallbackFiles["SKILL.md"] != "" {
				fbFM := parseSkillMarkdown(spec.FallbackFiles["SKILL.md"])
				fm.Description = fbFM.Description
				fm.TriggerDesc = fbFM.TriggerDesc
			}
			shouldRefreshPrompt := !spec.MountOnlyIfDiskExists || loadedFromDisk || strings.TrimSpace(existing.PromptContent) == ""
			if spec.SkillCode == SkillCodeJdProductMultiview && strings.TrimSpace(existing.PromptContent) != "" &&
				!strings.Contains(existing.PromptContent, "# 物品多视图") {
				shouldRefreshPrompt = false
			}
			if shouldRefreshPrompt && strings.TrimSpace(fm.Body) != "" {
				existing.PromptContent = strings.TrimSpace(fm.Body)
			}
			if strings.TrimSpace(fm.Description) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(fm.Description)), "use when ") {
				existing.Description = fm.Description
			}
			if strings.TrimSpace(fm.TriggerDesc) != "" {
				existing.TriggerDesc = fm.TriggerDesc
			}
			if spec.DefaultName != "" && strings.TrimSpace(existing.Name) == "" {
				existing.Name = spec.DefaultName
			}
			if len(entries) > 0 {
				existing.Files = entries
			}
			existing.UpdatedBy = actor
			needSave = true
		} else if strings.TrimSpace(existing.PromptContent) == "" {
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				fm := parseSkillMarkdown(string(raw))
				existing.PromptContent = strings.TrimSpace(fm.Body)
				if strings.TrimSpace(existing.Description) == "" {
					existing.Description = fm.Description
				}
				if strings.TrimSpace(existing.TriggerDesc) == "" {
					existing.TriggerDesc = fm.TriggerDesc
				}
				needSave = true
			}
		}
		if needSave {
			existing.StorageDir = targetDir
			if len(entries) > 0 {
				existing.Files = entries
			}
			_, _ = st.SaveCenterSkill(*existing)
		}
		// 若存量描述仍残留英文 "Use when ..."，自动回写规范中文说明与触发条件
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(existing.Description)), "use when ") {
			var zhDesc, zhTrigger string
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				fm := parseSkillMarkdown(string(raw))
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(fm.Description)), "use when ") {
					zhDesc = strings.TrimSpace(fm.Description)
				}
				zhTrigger = strings.TrimSpace(fm.TriggerDesc)
			}
			if zhDesc == "" {
				if fbMD := spec.FallbackFiles["SKILL.md"]; fbMD != "" {
					fm := parseSkillMarkdown(fbMD)
					zhDesc = strings.TrimSpace(fm.Description)
					if zhTrigger == "" {
						zhTrigger = strings.TrimSpace(fm.TriggerDesc)
					}
				}
			}
			if zhDesc != "" {
				existing.Description = zhDesc
				if strings.TrimSpace(existing.TriggerDesc) == "" && zhTrigger != "" {
					existing.TriggerDesc = zhTrigger
				}
				existing.UpdatedBy = actor
				_, _ = st.SaveCenterSkill(*existing)
			}
		}
		if existing.EnvStatus == "" || existing.EnvStatus == "none" || versionChanged {
			_ = st.UpdateCenterSkillEnv(
				existing.ID,
				"ready",
				"",
				spec.EnvLog,
				[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
			)
		}
		return existing.ID, nil
	}

	if spec.MountOnlyIfDiskExists {
		if stInfo, err := os.Stat(filepath.Join(normDir, "SKILL.md")); err != nil || stInfo.IsDir() {
			return 0, nil
		}
	}

	// 新建挂载：优先使用磁盘已有 Skill 文件（不覆盖已部署的完整文件包），仅缺失时写兜底文件
	if _, err := writeBuiltinSkillFilesIfMissing(normDir, spec.FallbackFiles, false); err != nil {
		return 0, err
	}
	entries, scanErr := scanSkillDirFiles(normDir)
	if scanErr != nil || len(entries) == 0 {
		entries, _ = writeBuiltinSkillFilesIfMissing(normDir, spec.FallbackFiles, false)
	}
	skillRaw, _ := os.ReadFile(filepath.Join(normDir, "SKILL.md"))
	if len(skillRaw) == 0 {
		skillRaw = []byte(spec.FallbackFiles["SKILL.md"])
	}
	fm := parseSkillMarkdown(string(skillRaw))
	name := spec.DefaultName
	if strings.TrimSpace(name) == "" {
		name = fm.Name
	}
	skillID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     spec.SkillCode,
		Name:          name,
		ScopeType:     "project",
		ProjectKeys:   append([]string(nil), spec.ProjectKeys...),
		Version:       spec.Version,
		Description:   fm.Description,
		TriggerDesc:   fm.TriggerDesc,
		AutoInvoke:    true,
		PromptContent: strings.TrimSpace(fm.Body),
		BuiltinTools:  []string{"run_skill_script"},
		Capabilities:  append([]string(nil), spec.Capabilities...),
		StorageDir:    normDir,
		Files:         entries,
		Enabled:       true,
		UpdatedBy:     actor,
	})
	if err != nil {
		return 0, err
	}
	_ = st.UpdateCenterSkillEnv(
		skillID,
		"ready",
		"",
		spec.EnvLog,
		[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
	)
	return skillID, nil
}

// loadJdSkillResourceText 按 Skill 存储目录与 DataDir/skills/<skillCode> 优先读取外置模板/资源文件。
func (s *Server) loadJdSkillResourceText(sk *model.CenterSkill, skillCode, relPath string) string {
	var dirs []string
	if sk != nil && s != nil {
		if dir := s.resolveSkillStorageDir(*sk); dir != "" {
			dirs = append(dirs, dir)
		}
	}
	if s != nil && s.store != nil {
		if dd := strings.TrimSpace(s.store.DataDir()); dd != "" && strings.TrimSpace(skillCode) != "" {
			dirs = append(dirs, filepath.Join(dd, "skills", strings.TrimSpace(skillCode)))
		}
	}
	cleanRel := filepath.FromSlash(strings.TrimLeft(filepath.ToSlash(strings.TrimSpace(relPath)), "/"))
	seen := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		cleanDir := filepath.Clean(dir)
		if cleanDir == "" || cleanDir == "." || seen[cleanDir] {
			continue
		}
		seen[cleanDir] = true
		full := filepath.Clean(filepath.Join(cleanDir, cleanRel))
		if !strings.HasPrefix(full, cleanDir+string(filepath.Separator)) {
			continue
		}
		if raw, err := os.ReadFile(full); err == nil {
			if txt := strings.TrimSpace(string(raw)); txt != "" {
				return txt
			}
		}
	}
	return ""
}

// EnsureBuiltinCenterSkills 供服务启动入口幂等挂载主控内置项目级 Skill。
func (s *Server) EnsureBuiltinCenterSkills() {
	if s == nil || s.store == nil {
		return
	}
	_, _ = EnsureBuiltinCenterSkills(s.store, "系统初始化")
}

// isSkillDisabledOrForbiddenErr 判断是否为 Skill 停用或越权拦截错误（批量任务遇到时应立即停止，避免无意义重试）。
func isSkillDisabledOrForbiddenErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "当前已停用") || strings.Contains(msg, "无权调用专属 Skill")
}

// resolveProjectSkillPrompt 统一从「Skill总控（center_skills）」按编码与业务项目上下文加载完整的运行时 Skill 指令与参考库。
func (s *Server) resolveProjectSkillPrompt(projectKey, skillCode string, allowedFallbackProjects []string, fallbackBody string) (string, *model.CenterSkill, error) {
	projectKey = strings.TrimSpace(projectKey)
	skillCode = strings.TrimSpace(skillCode)
	if s == nil || s.store == nil {
		return "", nil, fmt.Errorf("服务存储未初始化")
	}

	all, err := s.store.ListCenterSkills()
	if err != nil {
		return "", nil, fmt.Errorf("读取 Skill总控 列表失败：%w", err)
	}

	var found *model.CenterSkill
	for i := range all {
		if strings.EqualFold(strings.TrimSpace(all[i].SkillCode), skillCode) {
			cp := all[i]
			found = &cp
			break
		}
	}

	if found == nil {
		allowed := false
		for _, pk := range allowedFallbackProjects {
			if pk == projectKey {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", nil, fmt.Errorf("当前项目（%s）无权调用专属 Skill「%s」", projectKey, skillCode)
		}
		if strings.TrimSpace(fallbackBody) == "" {
			return "", nil, fmt.Errorf("未找到已挂载的 Skill「%s」", skillCode)
		}
		return strings.TrimSpace(fallbackBody), nil, nil
	}

	if !skillMatchesProjectContext(*found, projectKey) {
		return "", nil, fmt.Errorf("当前项目（%s）无权调用专属 Skill「%s」（适用范围：%s）", projectKey, found.Name, found.BizScope)
	}
	if !found.Enabled {
		return "", nil, fmt.Errorf("Skill「%s」（%s）当前已停用，请先在「Skill总控」中启用", found.Name, found.SkillCode)
	}

	body := strings.TrimSpace(found.PromptContent)
	skillDir := s.resolveSkillStorageDir(*found)
	if body == "" && skillDir != "" {
		if raw, rErr := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
			body = strings.TrimSpace(parseSkillMarkdown(string(raw)).Body)
		}
	} else if strings.HasPrefix(body, "---") {
		body = strings.TrimSpace(parseSkillMarkdown(body).Body)
	}

	var sb strings.Builder
	sb.WriteString(body)

	// 自动加载包内 references/*.md 参考文档（按文件名稳定排序）
	if skillDir != "" && len(found.Files) > 0 {
		refPaths := make([]string, 0)
		for _, f := range found.Files {
			cleanRel := filepath.ToSlash(filepath.Clean(f.Path))
			if strings.HasPrefix(cleanRel, "references/") && strings.HasSuffix(strings.ToLower(cleanRel), ".md") {
				refPaths = append(refPaths, cleanRel)
			}
		}
		sort.Strings(refPaths)
		for _, rel := range refPaths {
			full := filepath.Clean(filepath.Join(skillDir, filepath.FromSlash(rel)))
			if !strings.HasPrefix(full, skillDir+string(filepath.Separator)) {
				continue
			}
			if raw, rErr := os.ReadFile(full); rErr == nil && len(strings.TrimSpace(string(raw))) > 0 {
				sb.WriteString("\n\n")
				sb.WriteString(strings.TrimSpace(string(raw)))
			}
		}
	}

	// 若在「Skill总控」中额外关联了 AI 知识库资产，同步注入授权范围内的规则摘要
	if len(found.LinkedMaterialIDs) > 0 {
		if mats, mErr := s.store.ListCenterMaterials(); mErr == nil {
			matMap := make(map[int64]model.CenterMaterial, len(mats))
			for _, m := range mats {
				matMap[m.ID] = m
			}
			for _, mid := range found.LinkedMaterialIDs {
				m, ok := matMap[mid]
				if !ok || !scopeMatchesProjectContext(m.ScopeType, m.ProjectKeys, projectKey) {
					continue
				}
				txt := strings.TrimSpace(m.Summary)
				if txt == "" {
					txt = strings.TrimSpace(m.Content)
				}
				if txt != "" {
					runes := []rune(txt)
					if len(runes) > 2000 {
						txt = string(runes[:2000]) + "…"
					}
					sb.WriteString(fmt.Sprintf("\n\n【关联 AI 知识库：%s】\n%s", m.Title, txt))
				}
			}
		}
	}

	return strings.TrimSpace(sb.String()), found, nil
}
