package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func deconstructReviewsPostHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil || len(body) > 1<<20 || strings.TrimSpace(string(body)) == "" {
			writeReviewJSONError(w)
			return
		}
		var payload any
		if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
			writeReviewJSONError(w)
			return
		}
		object, ok := payload.(map[string]any)
		id, idOK := object["id"].(string)
		action, actionOK := object["action"].(string)
		if !ok || !idOK || !actionOK || !validReviewAction(action) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "无效审核操作"})
			return
		}
		if action == "approve" || action == "replace" {
			code, body := commitDeconstructReview(r.Context(), cfg, httpx.WorkspaceFrom(r), id, action)
			httpx.WriteJSON(w, code, body)
			return
		}
		from, to := "pending", "rejected"
		if action == "restore" {
			from, to = "rejected", "pending"
		}
		store, err := openLibraryStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "服务器内部错误", "code": "internal_error"})
			return
		}
		defer store.close()
		if err := store.updateReviewStatus(r.Context(), httpx.WorkspaceFrom(r), id, from, to); err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "服务器内部错误", "code": "internal_error"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
	}
}

func validReviewAction(action string) bool {
	switch action {
	case "approve", "replace", "reject", "restore":
		return true
	default:
		return false
	}
}

func writeReviewJSONError(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{
		"success": false, "error": "请求数据格式异常", "code": "internal_error",
	})
}

var durableImageURL = regexp.MustCompile(`^https?://|^/[^/]`)

func commitDeconstructReview(ctx context.Context, cfg config.Config, workspace, id, action string) (int, map[string]any) {
	store, err := openLibraryStore(cfg)
	if err != nil {
		return reviewFailure("审核失败")
	}
	defer store.close()
	payload, status, ok, err := store.review(ctx, workspace, id)
	if err != nil {
		return reviewFailure("审核失败")
	}
	if !ok {
		return http.StatusNotFound, map[string]any{"error": "审核图集不存在"}
	}
	var stored map[string]any
	if json.Unmarshal([]byte(payload), &stored) != nil || stored == nil {
		return reviewFailure("审核失败")
	}
	if action == "replace" {
		return replaceMotherReview(ctx, store, workspace, id, status, stored)
	}
	if status == "approved" {
		return http.StatusOK, map[string]any{"success": true, "fullPromptIds": stored["fullPromptIds"]}
	}
	if status != "pending" {
		return http.StatusConflict, map[string]any{"error": "请先恢复此图集再审核"}
	}
	if stored["parsedResult"] == nil {
		return reviewFailure("审核失败")
	}
	fullOnly, _ := stored["fullPromptOnly"].(bool)
	parent := stringValue(stored["parentFullPromptId"])
	if fullOnly && parent != "" {
		err := store.verifyMotherRegistry(ctx, workspace, parent)
		if err == errLibraryNoRows {
			return http.StatusConflict, map[string]any{"error": "来源母本记录不存在，请重新选择母本后提炼"}
		}
		if err != nil {
			return reviewFailure("审核失败")
		}
	}
	drafts, draftErr := deconstructGroupDrafts(stored)
	if draftErr != nil {
		return http.StatusUnprocessableEntity, map[string]any{"error": draftErr.Error()}
	}
	ids, saveErr := store.commitDeconstructGroups(ctx, workspace, id, drafts)
	if saveErr != nil {
		return reviewFailure("参考母本入库失败，候选仍保留：" + saveErr.Error())
	}

	if source := stringValue(stored["sourceKey"]); source != "" {
		if err := store.approveSource(ctx, workspace, source); err != nil {
			logging.From(ctx).ErrorContext(ctx, "library.source_approval_write_failed", "review_id", id)
		}
	}
	return http.StatusOK, map[string]any{"success": true, "fullPromptIds": ids}
}

func replaceMotherReview(ctx context.Context, store libraryStore, workspace, reviewID, status string, stored map[string]any) (int, map[string]any) {
	if status != "pending" && status != "approved" {
		return http.StatusConflict, map[string]any{"error": "请先恢复此图集再审核"}
	}
	fullOnly, _ := stored["fullPromptOnly"].(bool)
	motherID := stringValue(stored["parentFullPromptId"])
	if !fullOnly || motherID == "" {
		return http.StatusBadRequest, map[string]any{"error": "换图候选没有关联来源母组", "code": "missing_mother"}
	}
	existingReview, err := store.existingMotherReplacement(ctx, workspace, motherID)
	if err == nil {
		if existingReview == reviewID {
			return http.StatusOK, map[string]any{"success": true, "motherId": motherID, "alreadyReplaced": true}
		}
		return http.StatusConflict, map[string]any{"error": "此母组已完成一次换图，不能再次覆盖", "code": "mother_already_replaced"}
	}
	if err != errLibraryNoRows {
		return reviewFailure("审核失败")
	}
	if status != "pending" {
		return http.StatusConflict, map[string]any{"error": "此候选已作为衍生母本入库，不能再替换来源母组", "code": "review_already_approved"}
	}
	provenance, shots, err := store.motherReplacementSource(ctx, workspace, motherID)
	if err == errLibraryNoRows {
		return http.StatusNotFound, map[string]any{"error": "来源母组不存在或不属于当前工作区", "code": "mother_not_found"}
	}
	if err != nil {
		return reviewFailure("审核失败")
	}
	if provenance == "workshop_generated" {
		return http.StatusConflict, map[string]any{"error": "生成的衍生母组已使用原创成图，无需替换", "code": "generated_mother"}
	}
	urls := stringList(stored["imageUrls"])
	images, _ := stored["perImageResults"].([]any)
	parsed, _ := stored["parsedResult"].(map[string]any)
	groups, _ := parsed["content_groups"].([]any)
	if len(urls) != 4 || len(images) != 4 || len(groups) != 1 || !durableGroup(urls, images) {
		return http.StatusUnprocessableEntity, map[string]any{"error": "换图必须是四张完整、可长期访问且已重新分析的成图", "code": "incomplete_generated_group"}
	}
	if !shotsMatch(shots, images) {
		return http.StatusUnprocessableEntity, map[string]any{"error": "新图的人物／静物镜头顺序与母组不一致，请改为新增衍生母组", "code": "shot_structure_mismatch"}
	}
	drafts, draftErr := deconstructGroupDrafts(stored)
	if draftErr != nil || len(drafts) != 1 {
		return http.StatusUnprocessableEntity, map[string]any{"error": "新图未形成完整四镜反推词，原母本未修改"}
	}
	rawShots := []byte(stringValue(drafts[0]["shotPromptsJson"]))
	summary := ""
	if parsed != nil {
		summary = stringValue(parsed["content_summary"])
	}
	snapshot, _ := json.Marshal(map[string]any{"priorPromptHash": hashText(shots)})
	generated, _ := json.Marshal(urls)
	err = store.replaceMotherImages(ctx, libraryMotherReplacement{
		Workspace: workspace, MotherID: motherID, ReviewID: reviewID, Snapshot: string(snapshot),
		Images: string(generated), Shots: string(rawShots), Summary: summary,
	})
	switch err {
	case nil:
		return http.StatusOK, map[string]any{"success": true, "motherId": motherID, "alreadyReplaced": false}
	case errMotherAlreadyReplaced:
		return http.StatusConflict, map[string]any{"error": "此母组已完成换图，或候选状态已变化", "code": "mother_already_replaced"}
	case errReplacementMotherChanged:
		return reviewFailure("母组已变化，换图未提交")
	case errReplacementReviewChanged:
		return http.StatusConflict, map[string]any{"error": "候选审核状态已变化，换图未提交", "code": "review_status_changed"}
	default:
		return reviewFailure("审核失败")
	}
}

func durableGroup(urls []string, images []any) bool {
	for _, url := range urls {
		if !durableImageURL.MatchString(url) {
			return false
		}
	}
	for index, image := range images {
		item, _ := image.(map[string]any)
		number, _ := item["image_index"].(float64)
		prompt := stringValue(item["reverse_prompt_zh"])
		if int(number) != index+1 || prompt == "" {
			return false
		}
	}
	return true
}

func shotsMatch(raw string, images []any) bool {
	var old []map[string]any
	if json.Unmarshal([]byte(raw), &old) != nil || len(old) != 4 || len(images) != 4 {
		return false
	}
	for index, image := range images {
		item, _ := image.(map[string]any)
		oldHuman, oldType := shotSubject(old[index]["has_human"], stringValue(old[index]["shot_type"]))
		action, _ := item["action"].(map[string]any)
		shotType := stringValue(action["shot_type"])
		if shotType == "" {
			shotType = stringValue(item["shot_type"])
		}
		newHuman, newType := shotSubject(item["has_human"], shotType)
		if oldHuman != newHuman || oldType != newType {
			return false
		}
	}
	return true
}

func shotSubject(hasHuman any, shotType string) (bool, string) {
	switch shotType {
	case "hand_held_only", "pure_product":
		return false, shotType
	case "model_shot":
		return true, shotType
	}
	if value, ok := hasHuman.(bool); ok {
		if value {
			return true, "model_shot"
		}
		return false, "pure_product"
	}
	return true, "model_shot"
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func reviewFailure(message string) (int, map[string]any) {
	return http.StatusInternalServerError, map[string]any{"success": false, "error": message, "code": "internal_error"}
}
