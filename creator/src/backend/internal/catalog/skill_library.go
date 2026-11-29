package catalog

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func Skills(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store, err := openCatalogStore(cfg)
		if err != nil {
			writeSkillError(w, http.StatusInternalServerError, "技能库加载失败")
			return
		}
		defer store.close()
		workspace := httpx.WorkspaceFrom(r)
		if r.Method == http.MethodGet {
			documents, err := store.listSkillDocuments(r.Context(), workspace)
			if err != nil {
				writeSkillError(w, 500, "技能库加载失败")
				return
			}
			page, err := store.listStyleRecipes(r.Context(), workspace, "", 1, 10000)
			if err != nil {
				writeSkillError(w, 500, "电商图文技能加载失败")
				return
			}
			items := []map[string]any{}
			disabledBuiltinIDs := []string{}
			canManagePlatform := false
			if cfg.Enterprise != nil {
				if pSkills, pDisabled, pCanManage, pErr := cfg.Enterprise.ListEnterpriseSkills(r.Context(), r); pErr == nil {
					for _, content := range pSkills {
						items = append(items, map[string]any{"kind": "assistant", "content": content})
					}
					if pDisabled != nil {
						disabledBuiltinIDs = pDisabled
					}
					canManagePlatform = pCanManage
				}
			}
			for _, content := range documents {
				items = append(items, map[string]any{"kind": "assistant", "content": content})
			}
			for _, content := range page.Recipes {
				id, _ := content["id"].(string)
				version, err := store.rememberSkillRevision(r.Context(), workspace, "workshop", id, content)
				if err != nil {
					writeSkillError(w, 500, "技能版本保存失败")
					return
				}
				content["libraryVersion"] = version
				items = append(items, map[string]any{"kind": "workshop", "content": content})
			}
			favorites, err := store.skillFavorites(r.Context(), workspace)
			if err != nil {
				writeSkillError(w, 500, "技能收藏加载失败")
				return
			}
			for _, item := range items {
				content := item["content"].(map[string]any)
				key := item["kind"].(string) + ":" + content["id"].(string)
				if favorite, exists := favorites[key]; exists {
					content["isFavorite"] = favorite
				}
			}
			httpx.WriteJSON(w, 200, map[string]any{
				"success":                 true,
				"skills":                  items,
				"hiddenOfficialRecipes":   page.HiddenOfficialRecipes,
				"disabledBuiltinIds":      disabledBuiltinIDs,
				"canManagePlatformSkills": canManagePlatform,
			})
			return
		}
		if r.Method == http.MethodDelete {
			deleteID := r.URL.Query().Get("id")
			if strings.HasPrefix(deleteID, "platform-") {
				writeSkillError(w, http.StatusForbidden, "平台统配技能由管理系统统一维护，请前往管理后台 Skill总控 操作")
				return
			}
			if err := store.deleteSkillDocument(r.Context(), workspace, deleteID, r.URL.Query().Get("version")); err != nil {
				writeSkillError(w, 409, "技能已更新或删除，请刷新后重试")
				return
			}
			httpx.WriteJSON(w, 200, map[string]any{"success": true})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, (8<<20)+1))
		if err != nil || len(body) > 8<<20 {
			writeSkillError(w, 400, "技能内容过大或格式无效")
			return
		}
		var payload struct {
			Skill           map[string]any   `json:"skill"`
			Skills          []map[string]any `json:"skills"`
			ExpectedVersion string           `json:"expectedVersion"`
			Kind            string           `json:"kind"`
			ID              string           `json:"id"`
			IsFavorite      bool             `json:"isFavorite"`
		}
		if json.Unmarshal(body, &payload) != nil {
			writeSkillError(w, 400, "技能格式无效")
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("action") == "favorite" {
			err := store.setSkillFavorite(r.Context(), workspace, payload.Kind, payload.ID, payload.IsFavorite)
			if err != nil && payload.Kind == "assistant" && strings.HasPrefix(payload.ID, "platform-") && cfg.Enterprise != nil {
				if pSkills, _, _, pErr := cfg.Enterprise.ListEnterpriseSkills(r.Context(), r); pErr == nil {
					for _, ps := range pSkills {
						if ps["id"] == payload.ID {
							err = store.setExternalSkillFavorite(r.Context(), workspace, payload.Kind, payload.ID, payload.IsFavorite)
							break
						}
					}
				}
			}
			if err != nil {
				writeSkillError(w, 400, "技能不存在或无法收藏")
				return
			}
			httpx.WriteJSON(w, 200, map[string]any{"success": true})
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("action") == "import" {
			if len(payload.Skills) > 100 {
				writeSkillError(w, 400, "每次最多导入 100 个技能")
				return
			}
			for _, content := range payload.Skills {
				if !validAssistantSkill(content) {
					writeSkillError(w, 400, "导入技能缺少有效名称、正文或 ID")
					return
				}
			}
			if err := store.importSkillDocuments(r.Context(), workspace, payload.Skills); err != nil {
				writeSkillError(w, 500, "技能导入失败，原件已保留")
				return
			}
			httpx.WriteJSON(w, 200, map[string]any{"success": true})
			return
		}
		if !validAssistantSkill(payload.Skill) {
			writeSkillError(w, 400, "技能缺少有效名称、正文或 ID")
			return
		}
		if skillID, _ := payload.Skill["id"].(string); strings.HasPrefix(skillID, "platform-") {
			writeSkillError(w, http.StatusForbidden, "平台统配技能由管理系统统一维护，请前往管理后台 Skill总控 修改")
			return
		}
		content, err := store.saveSkillDocument(r.Context(), workspace, payload.Skill, payload.ExpectedVersion, r.Method == http.MethodPost)
		if err == errCatalogSkillConflict {
			writeSkillError(w, 409, "技能已更新或 ID 已存在，请刷新后重试；编辑内容已保留")
			return
		}
		if err != nil {
			writeSkillError(w, 500, "技能保存失败，编辑内容已保留")
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"success": true, "skill": content})
	})
}

func validAssistantSkill(content map[string]any) bool {
	for _, key := range []string{"id", "name", "prompt"} {
		text, ok := content[key].(string)
		if !ok || strings.TrimSpace(text) == "" || len(text) > 4<<20 {
			return false
		}
	}
	id, _ := content["id"].(string)
	if len(id) > 200 || content["isBuiltin"] == true {
		return false
	}
	// Preserve packages and metadata verbatim; optional runtime declarations must
	// retain their types instead of becoming malformed tool permissions.
	for _, key := range []string{"tools", "requires"} {
		if value, exists := content[key]; exists && value != nil {
			list, ok := value.([]any)
			if !ok {
				return false
			}
			for _, value := range list {
				if _, ok := value.(string); !ok {
					return false
				}
			}
		}
	}
	return validSkillPackage(content)
}

func writeSkillError(w http.ResponseWriter, status int, message string) {
	httpx.WriteJSON(w, status, map[string]any{"success": false, "error": message})
}

func validSkillPackage(content map[string]any) bool {
	for _, key := range []string{"description", "markdownDoc", "displayName", "author", "version", "icon", "colorTheme"} {
		if value, exists := content[key]; exists && value != nil {
			if _, ok := value.(string); !ok {
				return false
			}
		}
	}
	if value, exists := content["files"]; exists && value != nil {
		files, ok := value.([]any)
		if !ok || len(files) > 40 {
			return false
		}
		total := 0
		seen := map[string]bool{}
		for _, value := range files {
			file, ok := value.(map[string]any)
			if !ok {
				return false
			}
			path, pathOK := file["path"].(string)
			body, bodyOK := file["content"].(string)
			if !pathOK || !bodyOK || path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "\\") || seen[path] || skillTextUnits(body) > 256*1024 {
				return false
			}
			for _, part := range strings.Split(path, "/") {
				if part == "" || part == "." || part == ".." {
					return false
				}
			}
			total += skillTextUnits(body)
			if total > 1024*1024 {
				return false
			}
			seen[path] = true
		}
	}
	if value, exists := content["meta"]; exists && value != nil {
		meta, ok := value.(map[string]any)
		if !ok {
			return false
		}
		for _, key := range []string{"genres", "tags", "showcaseUrls"} {
			if value, exists := meta[key]; exists && value != nil {
				if !skillStringList(value) {
					return false
				}
			}
		}
		for _, key := range []string{"coverUrl", "promptGuide", "assetGuide", "defaultVideoModel", "defaultImageModel"} {
			if value, exists := meta[key]; exists && value != nil {
				if _, ok := value.(string); !ok {
					return false
				}
			}
		}
	}
	for _, key := range []string{"references", "steps"} {
		if value, exists := content[key]; exists && value != nil {
			list, ok := value.([]any)
			if !ok {
				return false
			}
			for _, value := range list {
				item, ok := value.(map[string]any)
				if !ok {
					return false
				}
				field := "path"
				if key == "steps" {
					field = "label"
				}
				if _, ok := item[field].(string); !ok {
					return false
				}
			}
		}
	}
	return true
}

// Match the browser vault's UTF-16 character limits, including Chinese text.
func skillTextUnits(text string) int {
	units := 0
	for _, char := range text {
		units++
		if char > 0xFFFF {
			units++
		}
	}
	return units
}

func skillStringList(value any) bool {
	list, ok := value.([]any)
	if !ok {
		return false
	}
	for _, value := range list {
		if _, ok := value.(string); !ok {
			return false
		}
	}
	return true
}
