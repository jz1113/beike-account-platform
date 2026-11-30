package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
)

func firstNonEmptySkillText(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mapPlatformSkillGenres(caps []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(g string) {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	for _, c := range caps {
		switch strings.TrimSpace(c) {
		case "image":
			add("图片")
		case "video":
			add("视频")
		case "multimodal", "skill_agent", "ai_databank":
			add("文本")
		}
	}
	if len(out) == 0 {
		out = append(out, "文本")
	}
	return out
}

func readPlatformSkillAttachments(storageDir string, files []model.SkillFileEntry) []map[string]any {
	if strings.TrimSpace(storageDir) == "" || len(files) == 0 {
		return nil
	}
	out := []map[string]any{}
	total := 0
	for _, entry := range files {
		rel := filepath.ToSlash(filepath.Clean(entry.Path))
		if rel == "" || strings.EqualFold(rel, "SKILL.md") || strings.HasPrefix(rel, "/") || strings.Contains(rel, "..") {
			continue
		}
		target := filepath.Join(storageDir, filepath.FromSlash(rel))
		if !strings.HasPrefix(target, storageDir) {
			continue
		}
		raw, err := os.ReadFile(target)
		if err != nil || len(raw) == 0 || len(raw) > 64*1024 || !utf8.Valid(raw) {
			continue
		}
		text := string(raw)
		if total+len(text) > 256*1024 {
			break
		}
		total += len(text)
		out = append(out, map[string]any{"path": rel, "content": text})
		if len(out) >= 12 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ListEnterpriseSkills 将管理系统 Skill总控 的启用状态、全局/项目自建技能同步下发到创作工具与 C 端工作台。
func (b *YuntuBridge) ListEnterpriseSkills(_ context.Context, r *http.Request) ([]map[string]any, []string, bool, error) {
	if b == nil || b.server == nil {
		return nil, nil, false, nil
	}
	items, err := b.server.builtinSkillControls()
	if err != nil {
		return nil, nil, false, err
	}
	disabledIDs := make([]string, 0, len(items))
	for _, item := range items {
		if !item.Enabled {
			disabledIDs = append(disabledIDs, item.ID)
		}
	}

	var currentUser *model.User
	if r != nil {
		_, u, errCode, _ := b.server.verifyAnyRequestUser(r)
		if errCode == 0 && u != nil && u.Status == 1 {
			currentUser = u
		}
	}
	canManage := currentUser != nil && (currentUser.Role == "admin" || (!currentUser.IsExternalSupplier() && currentUser.Role == "biz_lead"))

	skills, err := b.server.store.ListCenterSkills()
	if err != nil {
		return nil, disabledIDs, canManage, err
	}

	materialMap := map[int64]model.CenterMaterial{}
	if mats, mErr := b.server.store.ListCenterMaterials(); mErr == nil {
		for _, m := range mats {
			materialMap[m.ID] = m
		}
	}

	out := make([]map[string]any, 0, len(skills))
	for _, sk := range skills {
		if !sk.Enabled {
			continue
		}
		// 创作空间技能库（/skill）仅下发平台全局通用技能（scopeType == "global"）；
		// 各业务项目专属技能仅在管理中心「Skill总控」及对应业务工作台内部调用，不在创作空间展示以免界面杂乱。
		if sk.ScopeType != "global" {
			continue
		}

		title := firstNonEmptySkillText(sk.Name, sk.SkillCode)
		desc := firstNonEmptySkillText(sk.TriggerDesc, sk.Description, title)
		prompt := strings.TrimSpace(sk.PromptContent)
		if prompt == "" {
			prompt = firstNonEmptySkillText(sk.Description, sk.TriggerDesc, title)
		}

		// 若绑定了全局可见的 AI 知识库资料，则附带参考摘要供 Agent 推理调用
		var refLines []string
		for _, mid := range sk.LinkedMaterialIDs {
			mat, exists := materialMap[mid]
			if !exists || mat.ScopeType != "global" {
				continue
			}
			body := firstNonEmptySkillText(mat.Summary, mat.FullText, mat.Content)
			runes := []rune(body)
			if len(runes) > 1500 {
				body = string(runes[:1500]) + "…"
			}
			if body != "" {
				refLines = append(refLines, fmt.Sprintf("### %s\n%s", mat.Title, body))
			}
			if len(refLines) >= 4 {
				break
			}
		}
		if len(refLines) > 0 {
			prompt = prompt + "\n\n【管理后台联动 AI 知识库参考】\n" + strings.Join(refLines, "\n\n")
		}

		ver := firstNonEmptySkillText(sk.Version, "v1.0.0")
		cat := "平台全局精选"
		tags := []string{"平台统配"}
		for _, g := range mapPlatformSkillGenres(sk.Capabilities) {
			if len(tags) >= 3 {
				break
			}
			tags = append(tags, g)
		}

		item := map[string]any{
			"id":                 "platform-" + sk.SkillCode,
			"name":               title,
			"displayName":        title,
			"description":        desc,
			"displayDescription": firstNonEmptySkillText(sk.Description, sk.TriggerDesc, title),
			"prompt":             prompt,
			"markdownDoc":        prompt,
			"category":           cat,
			"author":             "贝壳AGI中台",
			"version":            ver,
			"createdAt":          sk.UpdatedAt,
			"updatedAt":          sk.UpdatedAt,
			"libraryVersion":     fmt.Sprintf("platform-%d-%d", sk.ID, sk.UpdatedAt),
			"source": map[string]any{
				"kind":     "platform",
				"url":      "/manage/datacenter/skills",
				"revision": ver,
				"license":  "管理系统统一主控",
				"files":    map[string]string{},
			},
			"meta": map[string]any{
				"kind":     "agent",
				"genres":   mapPlatformSkillGenres(sk.Capabilities),
				"tags":     tags,
				"isPublic": sk.ScopeType == "global",
			},
		}
		if files := readPlatformSkillAttachments(b.server.resolveSkillStorageDir(sk), sk.Files); len(files) > 0 {
			item["files"] = files
		}
		out = append(out, item)
	}
	return out, disabledIDs, canManage, nil
}
