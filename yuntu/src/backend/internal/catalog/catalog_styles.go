package catalog

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
)

func CreateStyle(cfg config.Config) http.Handler  { return styleRecipesPostHandler(cfg) }
func DeleteStyle(cfg config.Config) http.Handler  { return styleRecipesDeleteHandler(cfg) }
func ExtractStyle(cfg config.Config) http.Handler { return extractStyleHandler(cfg) }

func styleRecipesDeleteHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id 参数"})
			return
		}
		store, err := openCatalogStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "架构操作失败，请稍后重试。"})
			return
		}
		defer store.close()
		if err := store.deleteStyleRecipe(r.Context(), httpx.WorkspaceFrom(r), id, r.URL.Query().Get("version")); err != nil {
			if err == errCatalogSkillConflict {
				writeSkillError(w, http.StatusConflict, "技能已更新，请刷新后重试")
				return
			}
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "架构操作失败，请稍后重试。"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
	}
}

func styleRecipesPostHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("action")
		if action != "" && action != "restore" {
			writeSkillError(w, http.StatusNotFound, "接口不存在")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil || len(body) > 1<<20 {
			writeStyleFailure(w)
			return
		}
		if action == "restore" {
			restoreStyleRecipe(cfg, w, r, body)
			return
		}
		createStyleRecipe(cfg, w, r, body)
	}
}

func restoreStyleRecipe(cfg config.Config, w http.ResponseWriter, r *http.Request, body []byte) {
	var object map[string]any
	if json.Unmarshal(body, &object) != nil {
		writeStyleFailure(w)
		return
	}
	id, _ := object["id"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "code": "invalid_id", "error": "缺少官方架构 id"})
		return
	}
	store, err := openCatalogStore(cfg)
	if err != nil {
		writeStyleFailure(w)
		return
	}
	defer store.close()
	status, err := store.restoreOfficialStyleRecipe(r.Context(), httpx.WorkspaceFrom(r), id)
	if err != nil {
		writeStyleFailure(w)
		return
	}
	switch status {
	case "not_found":
		httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"success": false, "code": status, "error": "官方架构不存在"})
	case "not_official":
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "code": status, "error": "只能恢复官方架构"})
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "id": id, "status": status})
	}
}

func createStyleRecipe(cfg config.Config, w http.ResponseWriter, r *http.Request, body []byte) {
	input, status, message := parseStyleCreate(body)
	if message != "" {
		if status == http.StatusInternalServerError {
			writeStyleFailure(w)
			return
		}
		httpx.WriteJSON(w, status, map[string]any{"error": message})
		return
	}
	store, err := openCatalogStore(cfg)
	if err != nil {
		writeStyleFailure(w)
		return
	}
	defer store.close()
	recipe, err := store.createStyleRecipe(r.Context(), httpx.WorkspaceFrom(r), input)
	if err != nil {
		writeStyleFailure(w)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "recipe": recipe})
}

func parseStyleCreate(body []byte) (styleRecipeInput, int, string) {
	var object map[string]any
	if json.Unmarshal(body, &object) != nil {
		return styleRecipeInput{}, http.StatusInternalServerError, "架构操作失败，请稍后重试。"
	}
	name, _ := object["name"].(string)
	snippet, _ := object["promptSnippet"].(string)
	if name == "" || snippet == "" {
		return styleRecipeInput{}, http.StatusBadRequest, "缺少风格名称或提示词配方内容"
	}
	category := "general"
	if text, ok := object["category"].(string); ok {
		category = text
	}
	return styleRecipeInput{
		Name: name, Category: category, Tag: stringOrEmpty(object["tag"]), Desc: stringOrEmpty(object["desc"]),
		PromptSnippet: snippet, CoverURL: stringOrEmpty(object["coverUrl"]),
		SampleImages: sampleImagesValue(object["sampleImages"]), SourceURL: stringOrEmpty(object["sourceUrl"]),
	}, http.StatusOK, ""
}

func stringOrEmpty(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

func sampleImagesValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if value == nil {
		return "[]"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func writeStyleFailure(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "架构操作失败，请稍后重试。"})
}

func extractStyleHandler(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil || !json.Valid(body) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求体必须为有效的 JSON"})
			return
		}
		var payload any
		if json.Unmarshal(body, &payload) != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求体必须为有效的 JSON"})
			return
		}
		input, ok := payload.(map[string]any)
		if !ok {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求体必须为 JSON 对象"})
			return
		}
		if message := deepseekStyleError(r, input); message != "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": message, "code": "gateway_base_url"})
			return
		}
		extractStyle(cfg, w, r, input)
	})
}

func deepseekStyleError(r *http.Request, payload map[string]any) string {
	model, _ := payload["model"].(string)
	model = strings.TrimSpace(model)
	id, official := gateway.SplitDeepSeekOfficialModel(model)
	if !official {
		return ""
	}
	if !gateway.SupportsDeepSeekOfficialModel(id) {
		return "此 DeepSeek 官方模型尚未适配"
	}
	base, _ := payload["customBaseUrl"].(string)
	base = strings.TrimSpace(base)
	if base == "" {
		base = strings.TrimSpace(r.Header.Get("x-custom-base-url"))
	}
	if base != "" && !gateway.IsDeepSeekOfficialBase(base) {
		return "DeepSeek 官方模型只能使用官方接口地址"
	}
	return ""
}
