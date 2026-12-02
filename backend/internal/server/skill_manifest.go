package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
)

type skillBuiltinToolMeta struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type skillToolManifestMaterial struct {
	AssetCode string `json:"assetCode"`
	Title     string `json:"title"`
	Category  string `json:"category"`
}

type skillToolManifestRuntimeDeps struct {
	SystemBins    []string              `json:"systemBins"`
	PipPackages   []string              `json:"pipPackages"`
	NpmPackages   []string              `json:"npmPackages"`
	RequiredTools []model.SkillToolSpec `json:"requiredTools"`
}

type skillToolManifestDoc struct {
	SchemaVersion       string                       `json:"schemaVersion"`
	SkillType           string                       `json:"skillType"` // center | builtin
	SkillCode           string                       `json:"skillCode"`
	Name                string                       `json:"name"`
	Version             string                       `json:"version"`
	ScopeType           string                       `json:"scopeType"`
	ProjectKeys         []string                     `json:"projectKeys"`
	BizScope            string                       `json:"bizScope"`
	Capabilities        []string                     `json:"capabilities"`
	AutoInvoke          bool                         `json:"autoInvoke"`
	TriggerDesc         string                       `json:"triggerDesc"`
	BuiltinTools        []skillBuiltinToolMeta       `json:"builtinTools"`
	RuntimeDependencies skillToolManifestRuntimeDeps `json:"runtimeDependencies"`
	Scripts             []string                     `json:"scripts"`
	LinkedMaterials     []skillToolManifestMaterial  `json:"linkedMaterials"`
}

var knownSkillBuiltinTools = map[string]skillBuiltinToolMeta{
	"search_ai_database": {
		Name:        "search_ai_database",
		Label:       "AI 知识库检索",
		Description: "在当前授权项目与全局 AI 知识库中全文检索 SOP、规则、词包与参考样本",
	},
	"run_skill_script": {
		Name:        "run_skill_script",
		Label:       "隔离脚本执行",
		Description: "在服务器隔离沙箱中运行 Skill 包内的 Python / Node.js 脚本",
	},
	"query_business_snapshot": {
		Name:        "query_business_snapshot",
		Label:       "业务快照只读查询",
		Description: "读取当前授权业务线脱敏统计摘要与近期样本文案",
	},
	"generate_image": {
		Name:        "generate_image",
		Label:       "AI 图像生成",
		Description: "调用项目已配置的图片模型生成商业参考图或封面配图",
	},
	"generate_video": {
		Name:        "generate_video",
		Label:       "AI 视频生成",
		Description: "调用项目已配置的视频模型生成短视频成片",
	},
	"update_plan": {
		Name:        "update_plan",
		Label:       "任务步骤规划",
		Description: "向创作助手界面实时汇报多阶段执行步骤进度",
	},
	"read_skill_file": {
		Name:        "read_skill_file",
		Label:       "读取技能参考文档",
		Description: "按需读取内置技能包内 references/ 下的母版与规范文档",
	},
	"read_tool_result": {
		Name:        "read_tool_result",
		Label:       "回读长工具结果",
		Description: "读取被宿主截断的长工具输出全文",
	},
	"read_attached_document": {
		Name:        "read_attached_document",
		Label:       "解析上传文档",
		Description: "解析用户在对话中附带的文本或文档素材",
	},
	"parse_product_url": {
		Name:        "parse_product_url",
		Label:       "商品链接解析",
		Description: "解析电商商品链接并提取名称、规格参数与多角度参考图",
	},
	"list_user_products": {
		Name:        "list_user_products",
		Label:       "商品库检索",
		Description: "列出用户当前已入库的商品卡片与参考图资产",
	},
	"prepare_canvas_drafts": {
		Name:        "prepare_canvas_drafts",
		Label:       "画布草稿装配",
		Description: "将整理好的提示词与参考图绑定参数一键写入创作画布节点",
	},
}

func describeSkillBuiltinTool(name string) skillBuiltinToolMeta {
	key := strings.TrimSpace(name)
	if meta, ok := knownSkillBuiltinTools[key]; ok {
		return meta
	}
	return skillBuiltinToolMeta{
		Name:        key,
		Label:       key,
		Description: "宿主运行时声明工具（按具体运行环境映射绑定）",
	}
}

func formatManifestToolsMarkdown(
	title string,
	code string,
	version string,
	scopeLabel string,
	triggerDesc string,
	caps []string,
	toolMetas []skillBuiltinToolMeta,
	deps skillToolManifestRuntimeDeps,
	scripts []string,
	mats []skillToolManifestMaterial,
) []byte {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s — Tools 工具与运行环境清单\n\n", title))
	sb.WriteString("## 1. 基本信息与适用范围\n\n")
	sb.WriteString(fmt.Sprintf("- **Skill 编码**：`%s`\n", code))
	sb.WriteString(fmt.Sprintf("- **版本号**：`%s`\n", version))
	sb.WriteString(fmt.Sprintf("- **适用范围**：%s\n", scopeLabel))
	if len(caps) > 0 {
		sb.WriteString(fmt.Sprintf("- **涉及 AI 能力**：`%s`\n", strings.Join(caps, "`, `")))
	}
	if strings.TrimSpace(triggerDesc) != "" {
		sb.WriteString(fmt.Sprintf("- **触发条件**：%s\n", strings.TrimSpace(triggerDesc)))
	}

	sb.WriteString("\n## 2. 宿主内置 Tools 权限清单\n\n")
	if len(toolMetas) == 0 {
		sb.WriteString("本技能未声明宿主内置 Tool（纯指令模板或由业务流水线直调执行）。\n")
	} else {
		sb.WriteString("| Tool 标识 | 中文名称 | 用途说明 |\n")
		sb.WriteString("| --- | --- | --- |\n")
		for _, tm := range toolMetas {
			sb.WriteString(fmt.Sprintf("| `%s` | %s | %s |\n", tm.Name, tm.Label, tm.Description))
		}
	}

	sb.WriteString("\n## 3. 系统运行时与第三方包依赖\n\n")
	if len(deps.RequiredTools) == 0 {
		sb.WriteString("免外部系统命令行或第三方依赖包（标准库 / 纯提示词即可运行）。\n")
	} else {
		sb.WriteString("| 类型 | 依赖名称 | 来源 | 当前状态 |\n")
		sb.WriteString("| --- | --- | --- | --- |\n")
		for _, rt := range deps.RequiredTools {
			src := rt.Source
			if src == "" {
				src = "skill"
			}
			st := rt.Status
			if st == "" {
				st = "declared"
			}
			sb.WriteString(fmt.Sprintf("| `%s` | `%s` | %s | %s |\n", rt.Kind, rt.Name, src, st))
		}
		if len(deps.PipPackages) > 0 {
			sb.WriteString(fmt.Sprintf("\n- **Python 依赖安装**：`pip install %s`（压缩包内已自动附带 `requirements.txt`）\n", strings.Join(deps.PipPackages, " ")))
		}
		if len(deps.NpmPackages) > 0 {
			sb.WriteString(fmt.Sprintf("- **Node.js 依赖安装**：`npm install %s`\n", strings.Join(deps.NpmPackages, " ")))
		}
	}

	sb.WriteString("\n## 4. 包内可执行脚本与关联 AI 知识库\n\n")
	if len(scripts) == 0 {
		sb.WriteString("- **包内脚本**：无\n")
	} else {
		sb.WriteString("- **包内脚本**：`" + strings.Join(scripts, "`, `") + "`\n")
	}
	if len(mats) == 0 {
		sb.WriteString("- **关联 AI 知识库**：无\n")
	} else {
		sb.WriteString("- **关联 AI 知识库**：\n")
		for _, m := range mats {
			sb.WriteString(fmt.Sprintf("  - `%s` · %s（%s）\n", m.AssetCode, m.Title, m.Category))
		}
	}
	return []byte(sb.String())
}

// buildCenterSkillManifestFiles 为平台主控 Skill 生成 TOOLS_MANIFEST.json、TOOLS_CHECKLIST.md 与可选 requirements.txt。
func buildCenterSkillManifestFiles(sk model.CenterSkill, linkedMats []model.CenterMaterial) (manifestJSON []byte, checklistMD []byte, autoRequirementsTxt []byte) {
	toolMetas := make([]skillBuiltinToolMeta, 0, len(sk.BuiltinTools))
	for _, t := range sk.BuiltinTools {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			toolMetas = append(toolMetas, describeSkillBuiltinTool(trimmed))
		}
	}

	deps := skillToolManifestRuntimeDeps{
		SystemBins:    []string{},
		PipPackages:   []string{},
		NpmPackages:   []string{},
		RequiredTools: append([]model.SkillToolSpec(nil), sk.RequiredTools...),
	}
	if deps.RequiredTools == nil {
		deps.RequiredTools = []model.SkillToolSpec{}
	}
	for _, rt := range sk.RequiredTools {
		switch strings.ToLower(strings.TrimSpace(rt.Kind)) {
		case "bin":
			deps.SystemBins = append(deps.SystemBins, rt.Name)
		case "pip":
			deps.PipPackages = append(deps.PipPackages, rt.Name)
		case "npm":
			deps.NpmPackages = append(deps.NpmPackages, rt.Name)
		}
	}
	if len(deps.PipPackages) > 0 {
		autoRequirementsTxt = []byte(strings.Join(deps.PipPackages, "\n") + "\n")
	}

	scripts := make([]string, 0)
	for _, f := range sk.Files {
		low := strings.ToLower(filepath.ToSlash(f.Path))
		if strings.HasSuffix(low, ".py") || strings.HasSuffix(low, ".js") || strings.HasSuffix(low, ".mjs") || strings.HasSuffix(low, ".sh") {
			scripts = append(scripts, filepath.ToSlash(f.Path))
		}
	}

	mats := make([]skillToolManifestMaterial, 0, len(linkedMats))
	for _, m := range linkedMats {
		mats = append(mats, skillToolManifestMaterial{
			AssetCode: m.AssetCode,
			Title:     m.Title,
			Category:  m.Category,
		})
	}

	caps := append([]string(nil), sk.Capabilities...)
	if caps == nil {
		caps = []string{}
	}
	pKeys := append([]string(nil), sk.ProjectKeys...)
	if pKeys == nil {
		pKeys = []string{}
	}

	doc := skillToolManifestDoc{
		SchemaVersion:       "1.0",
		SkillType:           "center",
		SkillCode:           sk.SkillCode,
		Name:                sk.Name,
		Version:             sk.Version,
		ScopeType:           sk.ScopeType,
		ProjectKeys:         pKeys,
		BizScope:            sk.BizScope,
		Capabilities:        caps,
		AutoInvoke:          sk.AutoInvoke,
		TriggerDesc:         sk.TriggerDesc,
		BuiltinTools:        toolMetas,
		RuntimeDependencies: deps,
		Scripts:             scripts,
		LinkedMaterials:     mats,
	}
	manifestJSON, _ = json.MarshalIndent(doc, "", "  ")
	manifestJSON = append(manifestJSON, '\n')

	scopeLabel := sk.BizScope
	if scopeLabel == "" {
		if sk.ScopeType == "global" {
			scopeLabel = "全局通用"
		} else {
			scopeLabel = strings.Join(pKeys, " / ")
		}
	}
	checklistMD = formatManifestToolsMarkdown(
		sk.Name, sk.SkillCode, sk.Version, scopeLabel, sk.TriggerDesc,
		caps, toolMetas, deps, scripts, mats,
	)
	return manifestJSON, checklistMD, autoRequirementsTxt
}

// buildBuiltinSkillManifestFiles 为系统内置创作模板 Skill 生成 TOOLS_MANIFEST.json 与 TOOLS_CHECKLIST.md。
func buildBuiltinSkillManifestFiles(pkg yuntuembed.BuiltinSkillPackageSummary) (manifestJSON []byte, checklistMD []byte) {
	toolMetas := make([]skillBuiltinToolMeta, 0, len(pkg.Tools))
	for _, t := range pkg.Tools {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			toolMetas = append(toolMetas, describeSkillBuiltinTool(trimmed))
		}
	}
	caps := []string{"skill_agent"}
	if len(pkg.Genres) > 0 {
		for _, g := range pkg.Genres {
			if g == "图片" {
				caps = append(caps, "image")
			} else if g == "视频" {
				caps = append(caps, "video")
			}
		}
	}
	deps := skillToolManifestRuntimeDeps{
		SystemBins:    []string{},
		PipPackages:   []string{},
		NpmPackages:   []string{},
		RequiredTools: []model.SkillToolSpec{},
	}
	title := strings.TrimSpace(pkg.DisplayName)
	if title == "" {
		title = pkg.Name
	}
	doc := skillToolManifestDoc{
		SchemaVersion:       "1.0",
		SkillType:           "builtin",
		SkillCode:           pkg.ID,
		Name:                title,
		Version:             pkg.Version,
		ScopeType:           "global",
		ProjectKeys:         []string{},
		BizScope:            "全局（含 C 端创作空间）",
		Capabilities:        caps,
		AutoInvoke:          true,
		TriggerDesc:         pkg.Description,
		BuiltinTools:        toolMetas,
		RuntimeDependencies: deps,
		Scripts:             []string{},
		LinkedMaterials:     []skillToolManifestMaterial{},
	}
	manifestJSON, _ = json.MarshalIndent(doc, "", "  ")
	manifestJSON = append(manifestJSON, '\n')
	checklistMD = formatManifestToolsMarkdown(
		title, pkg.ID, pkg.Version, "全局（含 C 端创作空间）", pkg.Description,
		caps, toolMetas, deps, nil, nil,
	)
	return manifestJSON, checklistMD
}

// handleDownloadBuiltinSkillZip 打包下载系统内置技能（包含 SKILL.md、参考文档及 Tools 工具清单）。
func (s *Server) handleDownloadBuiltinSkillZip(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "缺少内置技能 ID")
		return
	}
	items := yuntuembed.ListBuiltinSkillPackages()
	var target *yuntuembed.BuiltinSkillPackageSummary
	for i := range items {
		if items[i].ID == id {
			cp := items[i]
			target = &cp
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, "未找到对应的系统内置技能")
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	skillMD := strings.TrimSpace(target.MarkdownDoc)
	if skillMD == "" {
		skillMD = target.Prompt
	}
	if fw, err := zw.Create(target.ID + "/SKILL.md"); err == nil {
		_, _ = fw.Write([]byte(skillMD))
	}
	for _, f := range target.Files {
		rel := filepath.ToSlash(filepath.Clean(f.Path))
		if rel == "" || rel == "." || strings.HasPrefix(rel, "..") || strings.EqualFold(rel, "SKILL.md") {
			continue
		}
		if fw, err := zw.Create(target.ID + "/" + rel); err == nil {
			_, _ = fw.Write([]byte(f.Content))
		}
	}
	manifestJSON, checklistMD := buildBuiltinSkillManifestFiles(*target)
	if fw, err := zw.Create(target.ID + "/TOOLS_CHECKLIST.md"); err == nil {
		_, _ = fw.Write(checklistMD)
	}
	if fw, err := zw.Create(target.ID + "/TOOLS_MANIFEST.json"); err == nil {
		_, _ = fw.Write(manifestJSON)
	}
	_ = zw.Close()

	ver := strings.TrimSpace(target.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.zip"`, target.ID, ver))
	_, _ = w.Write(buf.Bytes())
}
