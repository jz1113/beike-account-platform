package assistant

import (
	"beike.local/cloud/src/backend/internal/common/str"
	"encoding/json"
	"strconv"
	"strings"
)

func (canvas *canvasTurnContext) parseWorkflowImageArgs(args map[string]any, action map[string]any) string {
	for _, key := range []string{"productImage", "styleImage"} {
		value, exists := args[key]
		if !exists {
			continue
		}
		number, ok := value.(float64)
		if !ok || number != float64(int(number)) || number < 1 || number > 50 {
			return key + " 需为本条消息中的图片序号（1–50）"
		}
		if canvas != nil && canvas.hasTurnImageCount {
			if canvas.turnImageCount == 0 {
				return "本条消息未附带图片，无法指定 " + key
			}
			if int(number) > canvas.turnImageCount {
				return key + " 超出本条消息附带图片数量（1–" + strconv.Itoa(canvas.turnImageCount) + "）"
			}
		}
		action[key] = int(number)
	}
	return ""
}

// runWorkflow 只校验并转交用户意图，提示词由客户端工作流内的技能/文本节点撰写。
func (canvas *canvasTurnContext) runWorkflow(args map[string]any) string {
	if canvas == nil || canvas.Workflow == nil {
		return toolJSON(false, "当前画布没有可调度的工作流")
	}
	flow := canvas.Workflow
	if canvas.dispatched {
		return toolJSON(false, "本轮已交给画布工作流一次，请等待结果后再继续")
	}
	if flow.Running || (flow.Batch != nil && flow.Batch.Running) {
		return toolJSON(false, "画布工作流正在运行，请等待完成或先停止")
	}
	stage, _ := args["stage"].(string)
	stage = strings.TrimSpace(stage)
	action := map[string]any{
		"success":     true,
		"action":      "run_canvas_workflow",
		"projectId":   canvas.ProjectID,
		"operationId": newRuntimeID("flow"),
		"kind":        flow.Kind,
	}
	if note, ok := args["note"].(string); ok && strings.TrimSpace(note) != "" {
		if len([]rune(note)) > 1000 {
			return toolJSON(false, "note 不能超过 1000 字")
		}
		action["note"] = strings.TrimSpace(note)
	}
	if errMsg := canvas.parseWorkflowImageArgs(args, action); errMsg != "" {
		return toolJSON(false, errMsg)
	}

	switch flow.Kind {
	case "poster":
		if !flow.Ready {
			return toolJSON(false, "封面工作流未就绪：请检查节点连线并在工作流节点选择提示词模型和绘图模型")
		}
		if stage == "" {
			if _, hasTitle := args["title"]; !hasTitle && flow.StagedBatch != nil {
				stage = "batch_import_and_run"
			} else {
				stage = "single"
			}
		}
		action["stage"] = stage
		switch stage {
		case "single":
			title, ok := args["title"].(string)
			if !ok || len([]rune(title)) > 200 {
				return toolJSON(false, "title 需为 200 字以内的主标题，无字封面传空字符串")
			}
			if _, exists := action["productImage"]; !exists && !flow.HasProduct {
				return toolJSON(false, "工作流还没有商品图，请让用户附上商品图后再调度")
			}
			if clear, ok := args["clearStyle"].(bool); ok && clear {
				action["clearStyle"] = true
			}
			if ratio, ok := args["ratio"].(string); ok {
				if ratio != "3:4" && ratio != "1:1" {
					return toolJSON(false, "ratio 只能是 3:4 或 1:1")
				}
				action["ratio"] = ratio
			}
			action["title"] = strings.TrimSpace(title)
			action["message"] = "已交给封面工作流，技能节点撰写提示词后自动出图；结果尚未生成。"
		case "batch_import_and_run", "batch_preflight":
			if flow.StagedBatch == nil {
				if stage == "batch_preflight" && flow.Batch != nil && flow.Batch.Total > 0 {
					action["message"] = "已交给封面工作流执行批量提示词预检；结果尚未生成。"
					break
				}
				return toolJSON(false, "当前没有待导入的文件夹或表格批次，请先让用户在输入栏拖入文件夹或表格")
			}
			batchID, _ := args["stagedBatchId"].(string)
			batchID = strings.TrimSpace(batchID)
			if batchID == "" {
				batchID = flow.StagedBatch.ID
			}
			if batchID != flow.StagedBatch.ID {
				return toolJSON(false, "stagedBatchId 与当前待导入批次不一致")
			}
			action["stagedBatchId"] = batchID
			if folderRatio, exists := args["folderRatio"]; exists {
				if flow.StagedBatch.SourceKind == "spreadsheet" {
					return toolJSON(false, "表格批次的画幅严格跟随表格各行，不能指定 folderRatio")
				}
				ratioStr, ok := folderRatio.(string)
				if !ok || (ratioStr != "3:4" && ratioStr != "4:3") {
					return toolJSON(false, "folderRatio 只能是 3:4 或 4:3")
				}
				action["folderRatio"] = ratioStr
			}
			action["title"] = flow.StagedBatch.Name
			action["message"] = "已交给封面工作流执行批量任务，由技能节点逐条撰写提示词并自动出图；结果尚未生成。"
		case "batch_generate":
			if flow.Batch == nil || flow.Batch.Total == 0 {
				return toolJSON(false, "当前画布没有已导入的封面批次")
			}
			action["title"] = flow.Batch.Name
			action["message"] = "已交给封面工作流继续批量出图；结果尚未生成。"
		case "batch_retry_failed":
			if flow.Batch == nil || flow.Batch.Failed == 0 {
				return toolJSON(false, "当前封面批次没有失败条目可重试")
			}
			action["title"] = flow.Batch.Name
			action["message"] = "已交给封面工作流重试失败条目；结果尚未生成。"
		default:
			return toolJSON(false, "poster 工作流不支持 stage: "+stage)
		}

	case "workshop":
		if stage == "" {
			stage = "all"
		}
		if stage != "all" && stage != "scene" && stage != "copy" {
			return toolJSON(false, "workshop 工作流 stage 只能是 all、scene 或 copy")
		}
		ready := flow.Ready
		if stage == "copy" {
			ready = flow.CopyReady || flow.Ready
		}
		if !ready {
			return toolJSON(false, "商品图文工作流未就绪：请检查节点连线并在画布节点启用文本与生图模型")
		}
		brief, _ := args["brief"].(string)
		brief = strings.TrimSpace(brief)
		if len([]rune(brief)) > 2000 {
			return toolJSON(false, "brief 不能超过 2000 字")
		}
		if brief == "" && !flow.HasBrief {
			return toolJSON(false, "请提供商品名称、卖点与创作要求（brief）后再调度商品图文工作流")
		}
		if stage != "copy" {
			if _, exists := action["productImage"]; !exists && !flow.HasProduct {
				return toolJSON(false, "生成商品场景图需要商品参考图，请先让用户附上商品图")
			}
		}
		if brief != "" {
			action["brief"] = brief
		}
		action["stage"] = stage
		action["title"] = str.FirstTrimmed(trimRunes(brief, 48), flow.Title, "商品图文")
		action["message"] = "已交给商品图文工作流，文本节点构建提示词后自动生成；结果尚未生成。"

	case "sales":
		if stage == "" {
			stage = "video"
		}
		if stage != "video" && stage != "all" && stage != "spoken" {
			return toolJSON(false, "sales 工作流 stage 只能是 video、all 或 spoken")
		}
		ready := flow.Ready
		if stage == "spoken" {
			ready = flow.SpokenReady || flow.Ready
		}
		if !ready {
			return toolJSON(false, "商品短片工作流未就绪：请检查节点连线并在画布节点选择可用的文本、生图与视频模型")
		}
		brief, _ := args["brief"].(string)
		brief = strings.TrimSpace(brief)
		if len([]rune(brief)) > 2000 {
			return toolJSON(false, "brief 不能超过 2000 字")
		}
		if brief == "" && !flow.HasBrief {
			return toolJSON(false, "请提供商品信息、核心卖点或时长要求（brief）后再调度商品短片工作流")
		}
		if stage != "spoken" {
			if _, exists := action["productImage"]; !exists && !flow.HasProduct {
				return toolJSON(false, "制作商品短片需要商品参考图，请先让用户附上商品图")
			}
		}
		if brief != "" {
			action["brief"] = brief
		}
		action["stage"] = stage
		action["title"] = str.FirstTrimmed(trimRunes(brief, 48), flow.Title, "商品短片")
		action["message"] = "已交给商品短片工作流，分镜节点撰写提示词后自动生成首帧与视频；结果尚未生成。"
	}

	canvas.dispatched = true
	body, _ := json.Marshal(action)
	return string(body)
}

func (canvas *canvasTurnContext) inspectWorkflow(args map[string]any) string {
	if canvas == nil || canvas.Workflow == nil {
		return toolJSON(false, "当前画布没有可查看的工作流状态")
	}
	flow := canvas.Workflow
	filter, _ := args["status"].(string)
	if filter == "" {
		filter = "all"
	}
	offset := max(0, intArg(args, "offset"))
	limit := min(100, max(1, intArgDefault(args, "limit", 50)))
	matched := make([]canvasWorkflowBatchRow, 0, len(flow.batchRows))
	for _, row := range flow.batchRows {
		if filter == "all" || row.Status == filter {
			matched = append(matched, row)
		}
	}
	start := min(offset, len(matched))
	end := min(start+limit, len(matched))
	body, _ := json.Marshal(map[string]any{
		"success":   true,
		"projectId": canvas.ProjectID,
		"workflow":  flow,
		"status":    filter,
		"totalRows": len(matched),
		"offset":    start,
		"hasMore":   end < len(matched),
		"rows":      matched[start:end],
	})
	return string(body)
}

type canvasFrameReferences struct {
	FirstNodeID string `json:"firstNodeId"`
	LastNodeID  string `json:"lastNodeId"`
}

type canvasDraftNode struct {
	Kind            string                 `json:"kind"`
	Title           string                 `json:"title"`
	Text            string                 `json:"text"`
	ReferenceIDs    []string               `json:"referenceIds,omitempty"`
	FrameReferences *canvasFrameReferences `json:"frameReferences,omitempty"`
}

func (canvas *canvasTurnContext) prepareDrafts(args map[string]any) string {
	if canvas == nil {
		return toolJSON(false, "只可在原画布项目的对话中准备节点草稿")
	}
	if canvas.proposed {
		return toolJSON(false, "本轮已经有一份草稿，请在回复中说明并等待用户确认")
	}
	raw, err := json.Marshal(args["nodes"])
	var nodes []canvasDraftNode
	if err != nil || json.Unmarshal(raw, &nodes) != nil || len(nodes) == 0 || len(nodes) > 8 {
		return toolJSON(false, "请提供 1–8 个节点草稿")
	}
	allowed := map[string]canvasContextNode{}
	for _, ref := range canvas.References {
		allowed[ref.ID] = ref
	}
	for i := range nodes {
		node := &nodes[i]
		node.Title, node.Text = strings.TrimSpace(node.Title), strings.TrimSpace(node.Text)
		if (node.Kind != "text" && node.Kind != "image" && node.Kind != "video") || node.Title == "" || node.Text == "" ||
			len([]rune(node.Title)) > 100 || len([]rune(node.Text)) > 8000 || len(node.ReferenceIDs) > 8 {
			return toolJSON(false, "草稿需要有效的类型、标题和正文")
		}
		seen := map[string]bool{}
		for _, id := range node.ReferenceIDs {
			if allowed[id].ID == "" || seen[id] {
				return toolJSON(false, "只可连接本轮已引用的节点，且引用不能重复")
			}
			seen[id] = true
		}
		if frames := node.FrameReferences; frames != nil {
			if node.Kind != "video" || frames.FirstNodeID == frames.LastNodeID ||
				allowed[frames.FirstNodeID].MediaType != "image" || allowed[frames.LastNodeID].MediaType != "image" {
				return toolJSON(false, "首尾帧需要本轮已引用的两个不同图片节点，请分别指定首帧和尾帧")
			}
			for _, id := range node.ReferenceIDs {
				if allowed[id].MediaType != "" && id != frames.FirstNodeID && id != frames.LastNodeID {
					return toolJSON(false, "首尾帧视频只能使用首帧和尾帧两张媒体素材，其他引用可使用文本节点")
				}
			}
		}
	}
	canvas.proposed = true
	body, _ := json.Marshal(map[string]any{
		"success": true, "action": "apply_canvas_drafts", "projectId": canvas.ProjectID,
		"operationId": newRuntimeID("canvas"), "nodes": nodes,
		"message": "草稿已准备，尚未写入画布或提交生成。用户可以加入画布，也可以确认生成选中的媒体项；结果会写入对应画布节点。",
	})
	return string(body)
}
