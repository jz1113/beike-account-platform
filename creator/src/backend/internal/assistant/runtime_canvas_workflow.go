package assistant

import (
	"beike.local/cloud/src/backend/internal/common/str"
	"encoding/json"
	"strconv"
	"strings"
)

func (canvas *canvasTurnContext) parseWorkflowImageArgs(args map[string]any, action map[string]any) string {
	const key = "productImage"
	value, exists := args[key]
	if !exists {
		return ""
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
	return ""
}

// runWorkflow 只校验并转交用户意图，提示词由客户端工作流内的文本节点撰写。
func (canvas *canvasTurnContext) runWorkflow(args map[string]any) string {
	if canvas == nil || canvas.Workflow == nil {
		return toolJSON(false, "当前画布没有可调度的工作流")
	}
	flow := canvas.Workflow
	if canvas.dispatched {
		return toolJSON(false, "本轮已交给画布工作流一次，请等待结果后再继续")
	}
	if flow.Running {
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

func (canvas *canvasTurnContext) inspectWorkflow() string {
	if canvas == nil || canvas.Workflow == nil {
		return toolJSON(false, "当前画布没有可查看的工作流状态")
	}
	body, _ := json.Marshal(map[string]any{"success": true, "projectId": canvas.ProjectID, "workflow": canvas.Workflow})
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
