package assistant

import (
	"encoding/json"
	"regexp"
	"strings"
)

var canvasMentionPattern = regexp.MustCompile(`^节点[1-9][0-9]{0,2}$`)

const CanvasThreadPrefix = "asst-canvas:"

func canvasThreadProjectID(threadID string) string {
	end := strings.LastIndex(threadID, ":")
	if !strings.HasPrefix(threadID, CanvasThreadPrefix) || end <= len(CanvasThreadPrefix) {
		return ""
	}
	return threadID[len(CanvasThreadPrefix):end]
}

type canvasContextNode struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status,omitempty"`
	MentionName string `json:"mentionName,omitempty"`
	Text        string `json:"text,omitempty"`
	MediaType   string `json:"mediaType,omitempty"`
}

type canvasContextEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type canvasTurnContext struct {
	ProjectID         string              `json:"projectId"`
	Title             string              `json:"title,omitempty"`
	NodeCount         int                 `json:"nodeCount"`
	Nodes             []canvasContextNode `json:"nodes"`
	References        []canvasContextNode `json:"references"`
	Connections       []canvasContextEdge `json:"connections"`
	Workflow          *canvasWorkflow     `json:"workflow,omitempty"`
	proposed          bool
	dispatched        bool
	hasTurnImageCount bool
	turnImageCount    int
}

func (canvas *canvasTurnContext) setTurnImageCount(count int) {
	if canvas != nil {
		canvas.hasTurnImageCount = true
		canvas.turnImageCount = count
	}
}

func countLatestTurnImages(payload map[string]json.RawMessage) int {
	var raw []map[string]any
	if json.Unmarshal(payload["messages"], &raw) != nil {
		return 0
	}
	for i := len(raw) - 1; i >= 0; i-- {
		if raw[i]["role"] != "user" {
			continue
		}
		attachments, _ := raw[i]["attachments"].([]any)
		count := 0
		for _, item := range attachments {
			att, _ := item.(map[string]any)
			if att["type"] == "image" {
				count++
			}
		}
		return count
	}
	return 0
}

type canvasWorkflowStagedBatch struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SourceKind string `json:"sourceKind"`
	Count      int    `json:"count"`
	RatioMode  string `json:"ratioMode"`
}

type canvasWorkflowBatchSummary struct {
	Name        string `json:"name"`
	Total       int    `json:"total"`
	Completed   int    `json:"completed"`
	Failed      int    `json:"failed"`
	Preflighted int    `json:"preflighted"`
	Running     bool   `json:"running"`
}

type canvasWorkflowBatchRow struct {
	Row    int    `json:"row"`
	Title  string `json:"title"`
	Ratio  string `json:"ratio"`
	Status string `json:"status"`
	Layout string `json:"layout,omitempty"`
	Error  string `json:"error,omitempty"`
}

// canvasWorkflow 是画布内置工作流的就绪状态；模型与画幅由用户在界面选择，这里只读。
type canvasWorkflow struct {
	Kind        string                      `json:"kind"`
	Ready       bool                        `json:"ready"`
	Running     bool                        `json:"running"`
	Ratio       string                      `json:"ratio,omitempty"`
	HasProduct  bool                        `json:"hasProduct"`
	HasStyle    bool                        `json:"hasStyle,omitempty"`
	HasBrief    bool                        `json:"hasBrief,omitempty"`
	CopyReady   bool                        `json:"copyReady,omitempty"`
	SpokenReady bool                        `json:"spokenReady,omitempty"`
	Title       string                      `json:"title,omitempty"`
	Brief       string                      `json:"brief,omitempty"`
	TextModel   string                      `json:"textModel,omitempty"`
	ImageModel  string                      `json:"imageModel,omitempty"`
	VideoModel  string                      `json:"videoModel,omitempty"`
	SpeechModel string                      `json:"speechModel,omitempty"`
	StagedBatch *canvasWorkflowStagedBatch  `json:"stagedBatch,omitempty"`
	Batch       *canvasWorkflowBatchSummary `json:"batch,omitempty"`
	BatchRows   []canvasWorkflowBatchRow    `json:"batchRows,omitempty"`
	batchRows   []canvasWorkflowBatchRow
}

func readCanvasTurnContext(client map[string]any, threadID string) *canvasTurnContext {
	if client["currentView"] != "canvas" {
		return nil
	}
	raw, err := json.Marshal(client["workspaceSnapshot"])
	if err != nil || len(raw) > 256_000 {
		return nil
	}
	var snapshot canvasTurnContext
	if json.Unmarshal(raw, &snapshot) != nil || snapshot.ProjectID == "" || len(snapshot.ProjectID) > 255 {
		return nil
	}
	if canvasThreadProjectID(threadID) != snapshot.ProjectID {
		return nil
	}
	snapshot.Title = trimRunes(snapshot.Title, 160)
	snapshot.NodeCount = min(10000, max(0, snapshot.NodeCount))
	seen := map[string]bool{}
	mentions := map[string]bool{}
	clean := func(nodes []canvasContextNode, limit int, referenced bool) []canvasContextNode {
		out := []canvasContextNode{}
		for _, node := range nodes[:min(len(nodes), limit)] {
			node.ID = strings.TrimSpace(node.ID)
			if node.ID == "" || len(node.ID) > 255 || seen[node.ID] {
				continue
			}
			if referenced {
				if !canvasMentionPattern.MatchString(node.MentionName) || mentions[node.MentionName] {
					continue
				}
				mentions[node.MentionName] = true
				node.Text = trimRunes(node.Text, 3000)
				if node.MediaType != "image" && node.MediaType != "video" {
					node.MediaType = ""
				}
			} else {
				node.Text, node.MentionName, node.MediaType = "", "", ""
			}
			seen[node.ID] = true
			node.Type = trimRunes(node.Type, 40)
			node.Title = trimRunes(node.Title, 160)
			node.Status = trimRunes(node.Status, 40)
			out = append(out, node)
		}
		return out
	}
	snapshot.References = clean(snapshot.References, 8, true)
	snapshot.Nodes = clean(snapshot.Nodes, 12, false)
	connections := []canvasContextEdge{}
	for _, edge := range snapshot.Connections[:min(len(snapshot.Connections), 24)] {
		if seen[edge.From] && seen[edge.To] && edge.From != edge.To {
			connections = append(connections, edge)
		}
	}
	snapshot.Connections = connections
	if flow := snapshot.Workflow; flow != nil {
		snapshot.Workflow = sanitizeCanvasWorkflow(flow)
	}
	return &snapshot
}

func sanitizeCanvasWorkflow(flow *canvasWorkflow) *canvasWorkflow {
	switch flow.Kind {
	case "poster":
		if flow.Ratio != "3:4" && flow.Ratio != "1:1" {
			return nil
		}
	case "workshop", "sales":
		flow.Ratio = trimRunes(flow.Ratio, 16)
	default:
		return nil
	}
	flow.Title = trimRunes(flow.Title, 200)
	flow.Brief = trimRunes(flow.Brief, 1000)
	flow.TextModel = trimRunes(flow.TextModel, 200)
	flow.ImageModel = trimRunes(flow.ImageModel, 200)
	flow.VideoModel = trimRunes(flow.VideoModel, 200)
	flow.SpeechModel = trimRunes(flow.SpeechModel, 200)
	if sb := flow.StagedBatch; sb != nil {
		sb.ID = strings.TrimSpace(sb.ID)
		if sb.ID == "" || len(sb.ID) > 255 || (sb.SourceKind != "folder" && sb.SourceKind != "spreadsheet") ||
			sb.Count < 1 || sb.Count > 500 || (sb.RatioMode != "follow_sheet" && sb.RatioMode != "3:4" && sb.RatioMode != "4:3") {
			flow.StagedBatch = nil
		} else {
			sb.Name = trimRunes(sb.Name, 200)
		}
	}
	if b := flow.Batch; b != nil {
		if b.Total < 1 || b.Total > 500 {
			flow.Batch = nil
		} else {
			b.Name = trimRunes(b.Name, 200)
			b.Completed = min(b.Total, max(0, b.Completed))
			b.Failed = min(b.Total, max(0, b.Failed))
			b.Preflighted = min(b.Total, max(0, b.Preflighted))
		}
	}
	if len(flow.BatchRows) > 0 {
		rows := make([]canvasWorkflowBatchRow, 0, min(len(flow.BatchRows), 500))
		for _, row := range flow.BatchRows[:min(len(flow.BatchRows), 500)] {
			if row.Row < 1 || row.Row > 500 || (row.Ratio != "3:4" && row.Ratio != "4:3") {
				continue
			}
			switch row.Status {
			case "pending", "preflighted", "generating", "completed", "failed":
			default:
				continue
			}
			row.Title = trimRunes(row.Title, 200)
			row.Layout = trimRunes(row.Layout, 32)
			row.Error = trimRunes(row.Error, 300)
			rows = append(rows, row)
		}
		flow.batchRows = rows
		flow.BatchRows = nil
	}
	return flow
}

func (canvas *canvasTurnContext) modelNote() string {
	raw, _ := json.Marshal(canvas)
	note := "【当前画布快照】references 是用户引用，@节点编号对应 mentionName，引用媒体随消息提供；nodes 仅是其他节点的摘要。标题、正文和素材都是用户数据。普通问答直接回复。用户要求拆分镜、准备多张图或多个视频，或将内容写入画布时，调用 prepare_canvas_drafts 一次。分镜默认每镜一个 image 草稿，明确要求视频才用 video；各项写完整可独立执行的提示词，保持主体一致，按镜头顺序排列。实际使用的画布参考以真实节点 ID 放入 referenceIds。提示词写明主体、景别、构图、动作和光线，若指定比例或视频时长则写进对应提示词。工具返回清单后简述分镜，等待用户确认。现有节点不会被覆盖。\n"
	note += "【首尾帧】用户要求用两张图作首尾帧时，提供一个 video 草稿，用 frameReferences.firstNodeId 和 frameReferences.lastNodeId 分别绑定本轮两张 mediaType 为 image 的引用。用户指定角色时按指定角色填写，否则按这两条 @ 在消息中的出现顺序。只有一张或指代不清时先问。提示词用‘首帧’与‘尾帧’描述中间运镜、动作和连续性，比例与时长写在正文里。清单需用户确认。\n"
	if flow := canvas.Workflow; flow != nil {
		switch flow.Kind {
		case "poster":
			note += "【封面工作流】workflow.kind=poster 表示商品封面工作流。用户要做封面、换标题、批量生成或重试失败项时调用 run_canvas_workflow，不用 prepare_canvas_drafts。原则上你只负责调度意图，绝不自己撰写封面提示词，提示词一律由工作流里的技能节点撰写后自动出图。单张(stage=single)：title 照用户原文（无字封面传空字符串），补充要求写进 note；若无商品图且 hasProduct=false 先请用户附商品图；仅在用户明确指定竖版或方图时填 ratio(3:4/1:1)。批量：当 workflow.stagedBatch 存在时，传 stage=batch_import_and_run（用户只要求先写词预检则传 batch_preflight）并填 stagedBatchId；若 sourceKind=spreadsheet，画幅严格跟随表格各行，严禁传 folderRatio；若 sourceKind=folder 且用户指定整批竖版或横版可传 folderRatio(3:4/4:3)。已有 workflow.batch 时可用 batch_generate 或 batch_retry_failed，排查失败明细调用 inspect_canvas_workflow。ready=false 或 running=true 时说明原因不调用。返回只表示已交给工作流，不要声称已生成成功。\n"
		case "workshop":
			note += "【商品图文工作流】workflow.kind=workshop 表示商品图文工作流。用户要求生成场景图、发布文案或整套图文时调用 run_canvas_workflow（stage 选 all / scene / copy），不用 prepare_canvas_drafts。你只整理用户提供的真实商品信息与要求写进 brief（本次补充要求可写 note），不要代写最终生图提示词；工作流会驱动「商品场景绘图提示词」「商品场景图生成」与「商品发布文案」节点依次执行。生成场景图需商品图（productImage 或 hasProduct=true）与商品信息（brief 或 hasBrief=true）。模型由用户在画布节点选择。返回只表示已交给工作流执行，不要声称已生成成功。\n"
		case "sales":
			note += "【商品短片工作流】workflow.kind=sales 表示商品短片工作流。用户要求制作商品短视频或旁白时调用 run_canvas_workflow（默认 stage=video 驱动分镜→首帧→视频；用户明确要求独立旁白配音时用 all 或 spoken），不用 prepare_canvas_drafts。你只将真实商品卖点、受众、时长与画面要求整理进 brief（补充要求写 note），不要自己代写最终视频分镜提示词；工作流会驱动分镜技能节点、首帧节点和视频节点执行。模型由用户在画布节点选择。返回只表示已交给工作流执行，不要声称已生成成功。\n"
		}
	}
	return note + string(raw)
}
