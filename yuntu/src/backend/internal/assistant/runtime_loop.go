package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

func newRuntimeID(prefix string) string {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(buf[:]))
}

type agentLoop struct {
	ctx            context.Context
	dataDir        string
	creds          gatewayCreds
	models         []string
	effort         string
	generationMode string
	messages       []map[string]any
	tools          []map[string]any
	names          []string
	budget         *execBudget
	plan           *taskPlan
	results        *resultStore
	box            *toolBox
	send           func(map[string]any)
	persist        func(map[string]any)
	granted        map[string]bool
	turnID         string
	threadID       string
	space          string
	items          []map[string]any
	toolNotes      []string
	toolVisuals    []map[string]any
	maxRounds      int
	depth          int
	mu             *sync.Mutex
	reasonItemID   string
	messageItemID  string
	creation       bool
}

func (loop *agentLoop) run() (string, string, bool, error) {
	if len(loop.tools) == 0 {
		round, err := loop.complete(true, false)
		if err != nil {
			return loop.models[0], "", false, err
		}
		loop.noteMessage(round)
		loop.pushAssistant(round)
		return loop.currentModel(round), loop.plan.incomplete(), true, nil
	}
	actual := loop.models[0]
	usedTools := false
	streamed := false
	rounds := loop.maxRounds
	if rounds <= 0 {
		rounds = maxAgentRounds
	}
	for round := 0; round < rounds; round++ {
		if err := loop.ctx.Err(); err != nil {
			return actual, "", streamed, err
		}
		if !loop.budget.canContinue() {
			break
		}
		if containsTool(loop.names, "read_tool_result") && compactToolContext(loop.messages, loop.results) > 0 {
			loop.send(map[string]any{"type": "status", "phase": "planning", "message": "已收起较早的工具输出，保留执行记录与完整结果索引…"})
		}
		loop.send(map[string]any{"type": "status", "phase": "connecting", "message": roundText(round)})
		result, err := loop.complete(false, true)
		if err != nil {
			return actual, "", streamed, err
		}
		actual = loop.currentModel(result)
		loop.noteMessage(result)
		if len(result.toolCalls) == 0 {
			streamed = strings.TrimSpace(result.content) != ""
			if streamed {
				loop.pushAssistant(result)
			}
			if reminder := loop.plan.reminder(); reminder != "" && loop.budget.canContinue() {
				loop.messages = append(loop.messages, map[string]any{"role": "system", "content": reminder})
				continue
			}
			return actual, loop.plan.incomplete(), streamed, nil
		}
		usedTools = true
		loop.pushToolMessage(result)
		loop.runToolCalls(result.toolCalls)
	}
	stop := ""
	if loop.ctx.Err() == nil && usedTools {
		stop = loop.budget.stopReason
		if stop == "" {
			stop = "已到本轮执行上限"
		}
		loop.send(map[string]any{"type": "status", "phase": "generating", "message": stop + "，正在整理已有结果…"})
		loop.messages = append(loop.messages, map[string]any{"role": "system", "content": stop + "。本轮不再调用工具。根据已有结果交付可确认内容，明确未完成部分；不要声称未执行的操作成功。"})
	}
	return actual, stop, streamed, nil
}

func (loop *agentLoop) spawnSubagent(skillID, prompt string) string {
	if loop.depth > 0 {
		return toolJSON(false, "子任务不能再拆分子任务")
	}
	if strings.TrimSpace(prompt) == "" {
		return toolJSON(false, "缺少 prompt")
	}
	child := *loop
	child.depth = 1
	child.maxRounds = 2
	child.mu = &sync.Mutex{}
	child.plan = &taskPlan{}
	child.send = func(map[string]any) {}
	child.persist = nil
	child.items = nil
	child.messages = []map[string]any{{"role": "user", "content": strings.TrimSpace(skillID + "\n" + prompt)}}
	names := filterChildTools(loop.names, loop.box.mcp)
	allowedName := map[string]bool{}
	for _, name := range names {
		allowedName[name] = true
	}
	tools := []map[string]any{}
	for _, tool := range loop.tools {
		fn, _ := tool["function"].(map[string]any)
		name, _ := fn["name"].(string)
		if allowedName[name] {
			tools = append(tools, tool)
		}
	}
	child.names = names
	child.tools = tools
	child.box = &toolBox{
		ctx: child.ctx, db: loop.box.db, cfg: loop.box.cfg, workspace: loop.box.workspace,
		documents: loop.box.documents, client: loop.box.client, plan: child.plan, results: loop.results,
		budget: loop.budget, allowed: names, mcp: loop.box.mcp, visual: loop.box.visual,
	}
	_, stop, streamed, err := child.run()
	if err == nil && stop != "" && !streamed && child.ctx.Err() == nil {
		_, err = child.finalReply()
	}
	if err != nil {
		stop = redactTurnError(err.Error(), child.creds.apiKey)
	}
	var replies []string
	for _, item := range child.items {
		if item["kind"] == "agentMessage" {
			replies = append(replies, textField(item, "content"))
		}
	}
	output := strings.TrimSpace(strings.Join(replies, "\n\n"))
	if output == "" && stop == "" {
		stop = "子任务未返回结果"
	}
	status := "completed"
	summary := output
	if stop != "" {
		status, summary = "failed", stop
	}
	body, _ := json.Marshal(map[string]any{"success": status == "completed", "status": status, "subTurnId": newRuntimeID("sub"), "skillId": skillID, "summary": summary, "output": output})
	return string(body)
}

func filterChildTools(names []string, mcp map[string]mcpBinding) []string {
	out := []string{}
	for _, name := range names {
		if childToolAllowed(name, mcp) {
			out = append(out, name)
		}
	}
	return out
}

func childToolAllowed(name string, mcp map[string]mcpBinding) bool {
	switch name {
	case "spawn_subagent", "read_skill", "read_skill_file", "load_mcp_tool", "search_mcp_tools", "prepare_canvas_drafts", "run_canvas_workflow", "inspect_canvas_workflow":
		return false
	}
	binding, known := mcp[name]
	if !known {
		return true
	}
	return binding.readOnly && !binding.destructive && !binding.openWorld
}

func (loop *agentLoop) applyAllowed(allowed []string) {
	next := turnTools(allowed, true, loop.creation, loop.box.canvas != nil)
	for _, tool := range loop.tools {
		fn, _ := tool["function"].(map[string]any)
		name, _ := fn["name"].(string)
		if strings.HasPrefix(name, "mcp_") && containsTool(allowed, name) {
			next = append(next, tool)
		}
	}
	loop.tools = next
	loop.names = toolNames(next)
	loop.box.allowed = append([]string{}, loop.names...)
}

func toolNames(tools []map[string]any) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		fn, _ := tool["function"].(map[string]any)
		if name, ok := fn["name"].(string); ok {
			names = append(names, name)
		}
	}
	return names
}

func turnTools(allowed []string, restricted, creation, canvas bool) []map[string]any {
	if restricted && len(allowed) == 0 {
		return nil
	}
	tools := openAITools(allowed)
	filtered := tools[:0]
	for _, tool := range tools {
		fn, _ := tool["function"].(map[string]any)
		switch fn["name"] {
		case "prepare_canvas_drafts", "run_canvas_workflow", "inspect_canvas_workflow":
			if !canvas {
				continue
			}
		case "trigger_generate_batch":
			if canvas {
				continue
			}
		case "workspace_navigate", "workspace_load_workshop_product", "trigger_generate":
			if creation || canvas {
				continue
			}
		}
		filtered = append(filtered, tool)
	}
	return filtered
}

func (loop *agentLoop) activateMCPTool(name string) string {
	binding, ok := loop.box.mcp[name]
	if !ok {
		return toolJSON(false, unknownMCP(name, loop.box))
	}
	if binding.exposed {
		body, _ := json.Marshal(map[string]any{"success": true, "name": name, "server": binding.serverLabel(), "remote": binding.remote, "message": "工具已在本轮函数列表中，可直接调用 " + name})
		return string(body)
	}
	schema := binding.schema
	if schema == nil {
		schema = map[string]any{"type": "object"}
	}
	loop.tools = append(loop.tools, mcpFunctionSpec(name, binding.description, schema))
	if !containsTool(loop.names, name) {
		loop.names = append(loop.names, name)
	}
	if !containsTool(loop.box.allowed, name) {
		loop.box.allowed = append(loop.box.allowed, name)
	}
	if !containsTool(loop.box.exposedMCP, name) {
		loop.box.exposedMCP = append(loop.box.exposedMCP, name)
	}
	binding.exposed = true
	loop.box.mcp[name] = binding
	if len(loop.box.skillTools) > 0 {
		loop.box.noteSkillTools(nil)
	}
	message := "已加入后续轮次的函数列表。下一轮可以调用 " + name + "。"
	if binding.schemaBytes > mcpSchemaLimit {
		message = "schema 较大，已加入后续轮次的函数列表。下一轮可以调用 " + name + "。"
	}
	body, _ := json.Marshal(map[string]any{"success": true, "name": name, "server": binding.serverLabel(), "remote": binding.remote, "message": message})
	return string(body)
}

func roundText(round int) string {
	if round == 0 {
		return "正在请求模型，等待首段响应…"
	}
	return fmt.Sprintf("正在结合工具结果继续处理（第 %d 轮）…", round+1)
}

func (loop *agentLoop) currentModel(round modelRound) string {
	if round.model != "" {
		return round.model
	}
	if len(loop.models) > 0 {
		return loop.models[0]
	}
	return ""
}

func (loop *agentLoop) complete(final, withTools bool) (modelRound, error) {
	if err := loop.budget.consumeModel(final); err != nil {
		return modelRound{}, err
	}
	loop.reasonItemID = ""
	loop.messageItemID = ""
	if len(loop.models) == 0 {
		return modelRound{}, errors.New("模型请求失败，未获得有效响应")
	}
	model := loop.models[0]
	tools := loop.tools
	if !withTools {
		tools = nil
	}
	body, err := completionBody(model, loop.messages, tools, loop.effort, true)
	if err != nil {
		return modelRound{}, err
	}
	round, err := loop.streamModel(body)
	if err != nil {
		if round.content != "" || round.reasoning != "" {
			// Keep observed text without executing calls from a truncated response.
			loop.noteMessage(round)
			loop.budget.recordUsage(round.prompt, round.completion, round.usageOK)
		}
		return modelRound{}, err
	}
	if !withTools && len(round.toolCalls) > 0 {
		return modelRound{}, errors.New("模型返回了本轮未开放的工具调用")
	}
	round.model = model
	loop.budget.recordUsage(round.prompt, round.completion, round.usageOK)
	return round, nil
}

func (loop *agentLoop) executeCall(call modelToolCall) string {
	started := time.Now()
	display := toolDisplayName(call.name)
	noteTurnEvent(loop.dataDir, loop.space, "item/started", loop.turnID, loop.threadID, loop.models[0], call.name, "", started)
	itemID := newRuntimeID("tool")
	item := map[string]any{"id": itemID, "kind": "toolCall", "name": call.name, "displayName": display, "args": call.arguments, "callId": call.id, "status": "running", "createdAt": time.Now().UnixMilli()}
	loop.mu.Lock()
	loop.send(map[string]any{"type": "item/started", "turnId": loop.turnID, "itemId": itemID, "kind": "toolCall"})
	loop.send(map[string]any{"type": "item/toolCall/started", "turnId": loop.turnID, "itemId": itemID, "name": call.name, "displayName": display, "args": call.arguments})
	loop.send(map[string]any{"type": "tool_call", "name": call.name, "displayName": display, "status": "running"})
	if !containsTool(loop.names, call.name) {
		defer loop.mu.Unlock()
		return loop.finishCall(item, toolJSON(false, "当前轮次未开放此工具"), "error")
	}
	args, err := parseToolArguments(call.name, call.arguments)
	if err != nil {
		defer loop.mu.Unlock()
		return loop.finishCall(item, toolJSON(false, err.Error()), "error")
	}
	if message := loop.budget.consumeTool(call.name, args); message != "" {
		defer loop.mu.Unlock()
		return loop.finishCall(item, toolJSON(false, message), "error")
	}
	needsApproval := false
	if loop.generationMode != "auto" {
		needsApproval = needsToolApproval(call.name, loop.granted)
	}
	loop.mu.Unlock()
	if needsApproval {
		approvalID := newRuntimeID("appr")
		loop.mu.Lock()
		loop.send(map[string]any{"type": "item/approval/request", "turnId": loop.turnID, "approvalId": approvalID, "toolName": call.name, "displayName": display, "args": args})
		_ = saveTurnState(loop.ctx, loop.box.cfg, loop.space, loop.turnID, "awaiting_approval", loop.models[0], loop.budget.inputTokens, loop.budget.outputTokens, nil)
		loop.mu.Unlock()
		decision := waitForApproval(loop.ctx, loop.space, loop.turnID, approvalID)
		loop.mu.Lock()
		loop.send(map[string]any{"type": "item/approval/resolved", "turnId": loop.turnID, "approvalId": approvalID, "decision": decision})
		approval := map[string]any{"id": "appr_" + approvalID, "kind": "approvalRequest", "approvalId": approvalID, "toolName": call.name, "displayName": display, "args": args, "decision": decision, "createdAt": time.Now().UnixMilli()}
		switch decision {
		case "accept", "acceptForSession":
			approval["status"] = "accepted"
		case "decline":
			approval["status"] = "declined"
		default:
			approval["status"] = "expired"
		}
		loop.items = append(loop.items, approval)
		if loop.persist != nil {
			loop.persist(approval)
		}
		if decision == "acceptForSession" {
			if def, ok := toolByName(call.name); ok && def.Approval == "per_session" {
				loop.granted[call.name] = true
				rememberSessionTool(loop.space, loop.threadID, call.name)
			}
		}
		if decision == "decline" || decision == "cancel" {
			message := "用户拒绝了此操作"
			outcome := "declined"
			callStatus := "declined"
			if decision == "cancel" {
				message = "审批已取消或任务已停止"
				outcome = "cancelled"
				callStatus = "cancelled"
			}
			defer loop.mu.Unlock()
			return loop.finishCall(item, toolOutcome(false, outcome, message), callStatus)
		}
		_ = saveTurnState(loop.ctx, loop.box.cfg, loop.space, loop.turnID, "running", loop.models[0], loop.budget.inputTokens, loop.budget.outputTokens, nil)
		loop.mu.Unlock()
	}
	result := loop.box.run(call.name, args)
	loop.mu.Lock()
	defer loop.mu.Unlock()
	return loop.finishCall(item, result, "")
}

func (loop *agentLoop) finishCall(item map[string]any, result, status string) string {
	if status == "" {
		status = "done"
		if toolFailed(result) {
			status = "error"
		}
	}
	item["status"] = status
	item["summary"] = summarizeToolResult(result)
	if action := clientAction(result); action != nil {
		item["action"] = action
	}
	loop.items = append(loop.items, item)
	if loop.persist != nil {
		loop.persist(item)
	}
	completed := map[string]any{
		"type": "item/toolCall/completed", "turnId": loop.turnID, "itemId": item["id"],
		"name": item["name"], "displayName": item["displayName"], "status": status, "summary": item["summary"],
	}
	if action, ok := item["action"].(map[string]any); ok {
		completed["action"] = action
	}
	loop.send(completed)
	loop.send(map[string]any{"type": "tool_result", "name": item["name"], "displayName": item["displayName"], "status": status, "detail": item["summary"], "action": completed["action"]})
	if created, ok := item["createdAt"].(int64); ok {
		noteTurnEvent(loop.dataDir, loop.space, "item/completed", loop.turnID, loop.threadID, loop.models[0], fmt.Sprint(item["name"]), "", time.UnixMilli(created))
	}
	return result
}

func (loop *agentLoop) finalReply() (string, error) {
	if !loop.budget.canContinue() && loop.budget.modelRequests >= maxModelRequests {
		return "", nil
	}
	round, err := loop.complete(true, false)
	if err != nil {
		return "", err
	}
	loop.noteMessage(round)
	loop.pushAssistant(round)
	return loop.currentModel(round), nil
}
