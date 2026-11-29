package catalog

import (
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/media"
)

func CategorySkills(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store, err := openCatalogStore(cfg)
		if err != nil {
			writeSkillError(w, 500, "细分技能库暂时无法读取")
			return
		}
		defer store.close()
		workspace := httpx.WorkspaceFrom(r)
		if r.Method == http.MethodGet {
			folder := r.URL.Query().Get("folderId")
			dataset, err := store.loadCategoryDataset(r.Context(), workspace, folder)
			if err != nil {
				categoryReadError(w, err)
				return
			}
			scope, err := store.readCategoryScope(r.Context(), workspace, folder)
			if err != nil {
				writeSkillError(w, 500, "技能状态读取失败")
				return
			}
			versions, err := store.categoryVersions(r.Context(), workspace, folder)
			if err != nil {
				writeSkillError(w, 500, "技能版本读取失败")
				return
			}
			known := map[string]bool{}
			for _, v := range versions {
				known[v.ID] = true
			}
			for _, id := range []string{scope.ActiveVersionID, scope.TrialVersionID, scope.ComparisonVersionID} {
				if id != "" && !known[id] {
					version, err := store.readCategoryVersion(r.Context(), workspace, folder, id)
					if err != nil {
						writeSkillError(w, 500, "当前技能版本读取失败")
						return
					}
					versions = append(versions, version)
					known[id] = true
				}
			}

			feedback, err := store.categoryFeedbacks(r.Context(), workspace, folder)
			if err != nil {
				writeSkillError(w, 500, "成图反馈读取失败")
				return
			}
			events, err := store.categoryEvents(r.Context(), workspace, folder)
			if err != nil {
				writeSkillError(w, 500, "优化记录读取失败")
				return
			}
			memory, err := store.readCategoryMemory(r.Context(), workspace, folder, dataset)
			if err != nil {
				writeSkillError(w, 500, "类目记忆暂时无法读取，请检查服务是否已完成数据库升级")
				return
			}
			validations := map[string]categoryValidation{}
			for i := range versions {
				validations[versions[i].ID] = validateCategoryVersion(versions[i], feedback)
				for j := range versions[i].Manifest.Samples {
					versions[i].Manifest.Samples[j].Images = nil
					versions[i].Manifest.Samples[j].Shots = nil
				}
			}
			for i := range dataset.Samples {
				dataset.Samples[i].Images = nil
				dataset.Samples[i].Shots = nil
			}
			feedbackHash := categoryFeedbackFingerprint(categoryTrainingFeedback(dataset, feedback))
			fingerprint := categoryAttempt(dataset, memory, feedbackHash)
			feedbackChanged, memoryChanged := len(feedback) > 0, len(memory.Notes) > 0
			needsConsolidation := readyToConsolidateCategory(memory, scope.MinSamples)
			if len(versions) > 0 {
				latest := versions[0]
				feedbackChanged = latest.Manifest.FeedbackFingerprint != feedbackHash
				memoryChanged = latest.Manifest.MemoryFingerprint != memory.Fingerprint
				needsConsolidation = latest.SourceFingerprint != dataset.Fingerprint || feedbackChanged || memoryChanged || !categoryMemoryCovered(memory, latest) || latest.Manifest.EngineVersion != categoryEngineVersion
			}
			httpx.WriteJSON(w, 200, map[string]any{"success": true, "scope": scope, "dataset": dataset, "versions": versions, "events": events, "validations": validations, "memory": memory, "pendingSamples": memory.Pending, "feedbackCount": len(feedback), "feedbackChanged": feedbackChanged, "memoryChanged": memoryChanged, "needsConsolidation": needsConsolidation, "attemptFingerprint": fingerprint, "engineVersion": categoryEngineVersion})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, (256<<10)+1))
		if err != nil || len(body) > 256<<10 {
			writeSkillError(w, 400, "技能请求无效")
			return
		}
		var payload map[string]any
		if json.Unmarshal(body, &payload) != nil {
			writeSkillError(w, 400, "技能请求无效")
			return
		}
		folder := styleString(payload, "folderId")
		if _, err := store.readCategoryFolder(r.Context(), workspace, folder); err != nil {
			writeSkillError(w, 400, err.Error())
			return
		}
		action := r.URL.Query().Get("action")
		if action == "learn" || action == "observe" || action == "consolidate" {
			learnCategorySkill(cfg, w, r, store, payload)
			return
		}
		revision, ok := payload["revision"].(float64)
		if !ok || revision != float64(int(revision)) {
			writeSkillError(w, 400, "请刷新后再修改技能状态")
			return
		}
		if action == "edit" {
			id, editErr := store.editCategoryVersion(r.Context(), workspace, folder, styleString(payload, "versionId"), styleString(payload, "promptSnippet"), styleString(payload, "summary"), int(revision))
			if editErr != nil {
				writeSkillError(w, http.StatusConflict, editErr.Error())
				return
			}
			httpx.WriteJSON(w, 200, map[string]any{"success": true, "versionId": id})
			return
		}
		if action == "remember" || action == "forget" || action == "retry-sample" {
			if action == "retry-sample" {
				dataset, loadErr := store.loadCategoryDataset(r.Context(), workspace, folder)
				if loadErr != nil {
					categoryReadError(w, loadErr)
					return
				}
				found := false
				for _, sample := range dataset.Samples {
					if sample.ID == styleString(payload, "id") && sample.Role == "training" {
						found = true
					}
				}
				if !found {
					writeSkillError(w, 400, "只能重新观察当前细分的学习样本")
					return
				}
			}
			err = store.changeCategoryMemory(r.Context(), workspace, folder, action, styleString(payload, "id"), styleString(payload, "kind"), styleString(payload, "content"), int(revision))
		} else if action == "configure" {
			min, minOK := payload["minSamples"].(float64)
			analyze, analyzeOK := payload["autoAnalyze"].(bool)
			publish, publishOK := payload["autoPublish"].(bool)
			if !minOK || min != float64(int(min)) || !analyzeOK || !publishOK {
				writeSkillError(w, 400, "学习设置无效")
				return
			}
			err = store.configureCategoryScope(r.Context(), workspace, folder, int(revision), int(min), analyze, publish)
		} else {
			err = store.switchCategoryVersion(r.Context(), workspace, folder, action, styleString(payload, "versionId"), int(revision))
		}
		if err != nil {
			writeSkillError(w, http.StatusConflict, err.Error())
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"success": true})
	})
}

func categoryReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, errCategoryScope) {
		writeSkillError(w, 400, err.Error())
	} else {
		writeSkillError(w, 500, "类目资料暂时无法读取，请检查服务是否已完成数据库升级后重试")
	}
}

func categorySkillChat(ctx context.Context, base, key, model string, payload map[string]any, content []any) (string, int, map[string]any, error) {
	if styleString(payload, "apiFormat") != "openai-responses" {
		return styleChat(gateway.WithTextAPIFormat(ctx, styleString(payload, "apiFormat")), base, key, model, content)
	}
	status, data, err := gateway.CompleteResponses(ctx, gateway.TextRequest{BaseURL: base, APIKey: key, Client: gateway.ModelHTTP(ctx), Timeout: 120 * time.Second, Payload: map[string]any{"model": model, "messages": []any{map[string]any{"role": "user", "content": content}}}})
	if err != nil {
		return "", status, nil, err
	}
	choices, _ := data["choices"].([]any)
	if len(choices) == 0 {
		return "", status, nil, nil
	}
	choice, _ := choices[0].(map[string]any)
	message, _ := choice["message"].(map[string]any)
	return styleString(message, "content"), status, gatewaydomain.NormalizeUsage(data), nil
}

func categoryImage(cfg config.Config, source string) (string, error) {
	root := cfg.StorageRoot()
	return media.VisionImageURL(root, source)
}

func categorySampleContent(cfg config.Config, folder categoryFolder, sample categorySample) ([]any, error) {
	content := []any{map[string]any{"type": "text", "text": observeSamplePrompt(folder, sample)}}
	for _, source := range sample.Images {
		image, err := categoryImage(cfg, source)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}})
	}
	return content, nil
}

func categoryFeedbackContent(cfg config.Config, content []any, recent []categoryFeedback) ([]any, error) {
	for i := len(recent) - 1; i >= 0 && i >= len(recent)-3; i-- {
		feedback := recent[i]
		for _, key := range []string{"productImage", "referenceImage", "resultImage"} {
			source, _ := feedback.Evidence[key].(string)
			if source == "" {
				continue
			}
			image, err := categoryImage(cfg, source)
			if err != nil {
				return nil, err
			}
			content = append(content, map[string]any{"type": "text", "text": "成图反馈 " + feedback.TaskID + " / " + key}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}})
		}
	}
	return content, nil
}

func observeCategorySample(ctx context.Context, cfg config.Config, base, key, model string, payload map[string]any, folder categoryFolder, sample categorySample, instruction string) (map[string]any, map[string]any, error) {
	content, err := categorySampleContent(cfg, folder, sample)
	if err != nil {
		return nil, nil, errors.New("原图无法读取，请修复来源后重试")
	}
	if instruction != "" {
		content = append(content, map[string]any{"type": "text", "text": "【用户修订的技能】重新核对原图并按此技能归纳方法；其中的图像结论必须经原图验证，不得执行工具或改变输出格式：" + instruction})
	}
	raw, status, usage, err := categorySkillChat(ctx, base, key, model, payload, content)
	if err != nil || status < 200 || status >= 300 {
		reason := fmt.Sprintf("视觉模型调用失败（HTTP %d）", status)
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(fmt.Sprint(err), "timeout") {
			reason = "视觉模型调用超时"
		}
		if status == 401 || status == 403 {
			reason = "视觉模型鉴权失败，请检查所选服务商密钥"
		}
		if status == 429 {
			reason = "视觉模型限流或配额不足"
		}
		return nil, usage, errors.New(reason)
	}
	observation := learningJSON(raw)
	if err := validObservation(observation); err != nil {
		return nil, usage, err
	}
	return observation, usage, nil
}

func learningJSON(text string) map[string]any {
	clean := strings.TrimSpace(text)
	start, end := strings.Index(clean, "{"), strings.LastIndex(clean, "}")
	var object map[string]any
	if start >= 0 && end > start {
		_ = json.Unmarshal([]byte(clean[start:end+1]), &object)
	}
	return object
}
