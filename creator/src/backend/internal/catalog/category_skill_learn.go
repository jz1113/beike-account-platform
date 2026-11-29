package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/generate"
	"beike.local/cloud/src/backend/internal/httpx"
)

func learnCategorySkill(cfg config.Config, w http.ResponseWriter, r *http.Request, store catalogStore, payload map[string]any) {
	var ok bool
	r, ok = generate.BindTextProtocol(w, r, payload)
	if !ok {
		return
	}
	workspace, folder := httpx.WorkspaceFrom(r), styleString(payload, "folderId")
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
	memory, err := store.readCategoryMemory(r.Context(), workspace, folder, dataset)
	if err != nil {
		writeSkillError(w, 500, "类目记忆读取失败，请检查数据库升级状态")
		return
	}
	versions, err := store.categoryVersions(r.Context(), workspace, folder)
	if err != nil {
		writeSkillError(w, 500, "技能版本读取失败")
		return
	}
	feedback, err := store.categoryFeedbacks(r.Context(), workspace, folder)
	if err != nil {
		writeSkillError(w, 500, "成图反馈读取失败")
		return
	}
	feedback = categoryTrainingFeedback(dataset, feedback)
	feedbackHash := categoryFeedbackFingerprint(feedback)
	action := r.URL.Query().Get("action")
	observeOnly := action == "observe"
	consolidateOnly := action == "consolidate"
	limit := 5
	if value, exists := payload["maxNewSamples"]; exists {
		number, valid := value.(float64)
		if !valid || number != float64(int(number)) || number < 1 || number > 30 {
			writeSkillError(w, 400, "每轮读图数量应为 1–30 套")
			return
		}
		limit = int(number)
	}
	if (memory.Pending == 0 || consolidateOnly) && (observeOnly || len(versions) > 0 && versions[0].SourceFingerprint == dataset.Fingerprint && versions[0].Manifest.FeedbackFingerprint == feedbackHash && versions[0].Manifest.MemoryFingerprint == memory.Fingerprint && versions[0].Manifest.EngineVersion == categoryEngineVersion && categoryMemoryCovered(memory, versions[0])) {
		writeSkillError(w, 409, "没有新增样本、经验或反馈，无需重复调用模型")
		return
	}
	if consolidateOnly && !readyToConsolidateCategory(memory, scope.MinSamples) {
		writeSkillError(w, 400, "尚无已学观察或手动经验，请先读图或记录经验")
		return
	}
	if !consolidateOnly && memory.Pending == 0 && !readyToConsolidateCategory(memory, scope.MinSamples) {
		writeSkillError(w, 400, "有效学习样本不足，请继续投喂同类目参考图")
		return
	}
	if styleUnsafeBase(cfg, r, payload) {
		writeSkillError(w, 400, "当前接口地址与服务器允许的视觉网关不一致。请在设置 → 服务接口配置中改为服务器配置的网关地址，或联系管理员配置该网关；密钥未发送到其他网关。")
		return
	}
	base, key, model := styleCredentials(cfg, r, payload)
	if key == "" || model == "" {
		writeSkillError(w, 400, "请先选择并配置可用的多模态分析模型")
		return
	}
	force, _ := payload["force"].(bool)
	fingerprint := categoryAttempt(dataset, memory, feedbackHash)
	token, err := store.beginCategoryRun(r.Context(), workspace, folder, fingerprint, force)
	if err != nil {
		writeSkillError(w, 409, err.Error())
		return
	}
	run := categorySkillRun{cfg: cfg, workspace: workspace, folder: folder, token: token, base: base, key: key, model: model,
		payload: payload, dataset: dataset, scope: scope, memory: memory, versions: versions, feedback: feedback,
		feedbackHash: feedbackHash, observeOnly: observeOnly, consolidateOnly: consolidateOnly, limit: limit}
	if background, _ := payload["background"].(bool); background {
		go runCategorySkillInBackground(context.WithoutCancel(r.Context()), run)
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"success": true, "stage": "running", "analyzedGroups": 0, "remaining": memory.Pending, "model": model})
		return
	}
	result := executeCategorySkillRun(r.Context(), store, run)
	if result.message != "" {
		writeSkillError(w, result.status, result.message)
	} else if result.status != 0 {
		httpx.WriteJSON(w, result.status, result.body)
	}
}

func runCategorySkillInBackground(parent context.Context, run categorySkillRun) {
	ctx, cancel := context.WithTimeout(parent, run.cfg.Budget("BEIKE_CATEGORY_SKILL_TIMEOUT"))
	defer cancel()
	store, err := openCatalogStore(run.cfg)
	if err != nil {
		logging.From(ctx).WarnContext(ctx, "catalog.skill_run_open_failed", "workspace_id", run.workspace)
		store, err = openCatalogStore(run.cfg)
		if err != nil {
			return
		}
		defer store.close()
		finishCategorySkillRun(ctx, store, run, "后台分析无法打开数据库，请稍后重试")
		return
	}
	defer store.close()
	executeCategorySkillRun(ctx, store, run)
}

type categorySkillRun struct {
	cfg                                        config.Config
	workspace, folder, token, base, key, model string
	payload                                    map[string]any
	dataset                                    categoryDataset
	scope                                      categoryScope
	memory                                     categoryMemory
	versions                                   []categoryVersion
	feedback                                   []categoryFeedback
	feedbackHash                               string
	observeOnly, consolidateOnly               bool
	limit                                      int
}

type categorySkillResult struct {
	status  int
	message string
	body    map[string]any
}

func finishCategorySkillRun(parent context.Context, store catalogStore, run categorySkillRun, message string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	log := logging.From(ctx).With("workspace_id", run.workspace)
	if err := store.finishCategoryRun(ctx, run.workspace, run.folder, run.token, message); err != nil {
		log.WarnContext(ctx, "catalog.skill_run_finish_failed")
	}
	if message != "" {
		if err := store.logCategoryRun(ctx, run.workspace, run.folder, "", "failed", message); err != nil {
			log.WarnContext(ctx, "catalog.skill_run_record_failed")
		}
	}
}

func executeCategorySkillRun(ctx context.Context, store catalogStore, run categorySkillRun) categorySkillResult {
	failure := "分析中断，已完成的逐组观察保留；可手动重试"
	defer func() { finishCategorySkillRun(ctx, store, run, failure) }()
	fail := func(status int, message string) categorySkillResult {
		failure = message
		return categorySkillResult{status: status, message: message}
	}
	if err := store.saveCategoryRoles(ctx, run.workspace, run.folder, run.dataset.Samples); err != nil {
		return fail(500, "样本分工保存失败")
	}
	pendingIDs := map[string]bool{}
	for _, entry := range run.memory.Entries {
		if entry.State == "pending" || entry.State == "stale" || entry.State == "failed" {
			pendingIDs[entry.GroupID] = true
		}
	}
	analyzed, attempted := 0, 0
	failedSamples := []string{}
	usage := map[string]any{}
	for _, sample := range run.dataset.Samples {
		if run.consolidateOnly || !pendingIDs[sample.ID] || attempted >= run.limit {
			continue
		}
		attempted++
		// Remove only a cached failure when the user explicitly retries this run.
		observation, tokens, err := observeCategorySample(ctx, run.cfg, run.base, run.key, run.model, run.payload, run.dataset.Folder, sample, run.dataset.LearningInstruction)
		addLearningUsage(usage, tokens)
		if err != nil {
			if ctx.Err() != nil {
				return categorySkillResult{}
			}
			message := fmt.Sprintf("图组「%s」：%s", sample.Title, err)
			failedSamples = append(failedSamples, message)
			observation = map[string]any{"error": message}
		} else {
			analyzed++
		}
		encoded, _ := json.Marshal(observation)
		if err := store.saveCategoryObservation(ctx, run.workspace, run.folder, run.model, sample, encoded); err != nil {
			return fail(500, "逐组观察保存失败")
		}
		if err := store.updateCategoryProgress(ctx, run.workspace, run.folder, run.token, attempted); err != nil {
			return fail(409, err.Error())
		}
	}
	memory, err := store.readCategoryMemory(ctx, run.workspace, run.folder, run.dataset)
	if err != nil {
		return fail(500, "观察记忆读取失败")
	}
	if len(failedSamples) > 0 {
		failure = strings.Join(failedSamples, "；")
		return fail(502, fmt.Sprintf("本轮完成 %d 套，失败 %d 套。%s；已完成观察保留，可重试未成功图组", analyzed, len(failedSamples), failure))
	}
	if run.observeOnly || (!run.consolidateOnly && !readyToConsolidateCategory(memory, run.scope.MinSamples)) {
		failure = ""
		_ = store.logCategoryRun(ctx, run.workspace, run.folder, "", "observed", fmt.Sprintf("本轮读取 %d 套；累计记住 %d 套，待学习 %d 套，不适用 %d 套", analyzed, memory.Learned, memory.Pending, memory.Rejected))
		return categorySkillResult{status: 200, body: map[string]any{"success": true, "stage": "observed", "analyzedGroups": analyzed, "remaining": memory.Pending, "usage": usage, "model": run.model}}
	}
	result := consolidateCategorySkill(ctx, store, run, memory, analyzed, usage)
	failure = result.message
	return result
}

func consolidateCategorySkill(ctx context.Context, store catalogStore, run categorySkillRun, memory categoryMemory, analyzed int, usage map[string]any) categorySkillResult {
	// Continue the newest usable draft, so unpublished improvements are remembered.
	previous, inherited := categoryParent(run.versions, run.scope.ActiveVersionID, run.dataset, memory)
	if run.dataset.LearningInstruction != "" {
		previous = run.dataset.LearningInstruction + "\n【此前已整理规则】\n" + previous
	}
	observations := selectCategorySources(memory.Sources, inherited)
	recent := run.feedback
	if len(recent) > 20 {
		recent = recent[len(recent)-20:]
	}
	content := []any{map[string]any{"type": "text", "text": categoryNotesPrompt(memory.Notes) + consolidatePrompt(run.dataset.Folder, observations, previous, recent)}}
	content, err := categoryFeedbackContent(run.cfg, content, recent)
	if err != nil {
		return categorySkillResult{status: 400, message: "评分反馈的原图无法读取，请修复图片来源后重试；观察记忆已保留"}
	}
	raw, status, tokens, err := categorySkillChat(ctx, run.base, run.key, run.model, run.payload, content)
	addLearningUsage(usage, tokens)
	if err != nil || status < 200 || status >= 300 {
		return categorySkillResult{status: 502, message: "技能整理失败，逐组观察已保留，可重试整理"}
	}
	candidate := learningJSON(raw)
	prompt, summary := styleString(candidate, "promptSnippet"), styleString(candidate, "summary")
	if utf8.RuneCountInString(prompt) < 300 || utf8.RuneCountInString(prompt) > 12000 || summary == "" || !validLearningEvidence(candidate, observations, len(memory.Notes) > 0) {
		return categorySkillResult{status: 502, message: "模型没有返回完整规则与可核对的样本依据，未保存候选"}
	}
	fresh, err := store.loadCategoryDataset(ctx, run.workspace, run.folder)
	notes, noteErr := store.categoryNotes(ctx, run.workspace, run.folder)
	if err != nil || noteErr != nil || fresh.Fingerprint != run.dataset.Fingerprint || fresh.LearningFingerprint != run.dataset.LearningFingerprint || hashCategoryLearningValue(notes) != memory.Fingerprint {
		return categorySkillResult{status: 409, message: "分析期间样本或经验发生变化，观察记忆已保留，请重新整理"}
	}
	used := map[string]bool{}
	for _, observation := range observations {
		used[styleString(observation, "groupId")] = true
	}
	for _, sample := range inherited {
		used[sample.ID] = true
	}
	samples := []categorySample{}
	for _, sample := range run.dataset.Samples {
		if used[sample.ID] {
			sample.ObservationDigest = categoryMemoryDigest(memory, sample.ID)
			samples = append(samples, sample)
		}
	}
	evidence := []map[string]any{}
	if list, ok := candidate["evidence"].([]any); ok {
		for _, raw := range list {
			if entry, ok := raw.(map[string]any); ok {
				evidence = append(evidence, entry)
			}
		}
	}
	manifest := categoryManifest{Samples: samples, FeedbackFingerprint: run.feedbackHash, RuleEvidence: evidence, MemoryFingerprint: memory.Fingerprint, Notes: memory.Notes, EngineVersion: categoryEngineVersion}
	id, err := store.saveCategoryVersion(ctx, run.workspace, run.folder, run.token, categoryVersion{ParentVersionID: run.scope.ActiveVersionID, SourceFingerprint: run.dataset.Fingerprint, Manifest: manifest, PromptSnippet: prompt, Summary: summary, Model: run.model})
	if err != nil {
		return categorySkillResult{status: 409, message: "候选保存失败或正式版本已变化，请刷新重试"}
	}
	_ = store.logCategoryRun(ctx, run.workspace, run.folder, id, "candidate", fmt.Sprintf("基于 %d 套新旧观察整理候选，保留历史经验；可直接设为正式技能或先试用对比", len(observations)))
	return categorySkillResult{status: 200, body: map[string]any{"success": true, "stage": "candidate", "versionId": id, "usage": usage, "model": run.model, "analyzedGroups": analyzed, "remaining": memory.Pending}}
}

func addLearningUsage(total, usage map[string]any) {
	for key, value := range usage {
		if number, ok := value.(float64); ok {
			old, _ := total[key].(float64)
			total[key] = old + number
		} else if number, ok := value.(int); ok {
			old, _ := total[key].(float64)
			total[key] = old + float64(number)
		}
	}
}

func validLearningEvidence(candidate map[string]any, observations []map[string]any, notesOnly ...bool) bool {
	if len(observations) == 0 && len(notesOnly) > 0 && notesOnly[0] {
		list, ok := candidate["evidence"].([]any)
		return ok && len(list) == 0
	}
	allowed := map[string]bool{}
	for _, o := range observations {
		allowed[styleString(o, "groupId")] = true
	}
	list, ok := candidate["evidence"].([]any)
	if !ok || len(list) == 0 {
		return false
	}
	for _, value := range list {
		item, ok := value.(map[string]any)
		if !ok || !allowed[styleString(item, "groupId")] || styleString(item, "rule") == "" || styleString(item, "condition") == "" {
			return false
		}
	}
	return true
}
