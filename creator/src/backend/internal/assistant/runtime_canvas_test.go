package assistant

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type canvasTestTransport func(*http.Request) (*http.Response, error)

func (f canvasTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCanvasAssistantProvidesReferencedContentAndReturnsUnappliedDraft(t *testing.T) {
	cfg := deliveryConfig(t)
	calls := 0
	testCtx := gateway.WithModelHTTP(t.Context(), &http.Client{Transport: canvasTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		content := string(body)
		var stream string
		if calls == 1 {
			for _, expected := range []string{"当前画布快照", "保留海面反光", "以下图片对应 @节点2", "prepare_canvas_drafts", "实际镜头"} {
				if !strings.Contains(content, expected) {
					t.Errorf("model request missing %s", expected)
				}
			}
			if strings.Contains(content, "未引用正文") || strings.Contains(content, "trigger_generate_batch") {
				t.Error("canvas turn leaked unrelated content or offered direct generation")
			}
			stream = responsesTestStream(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"canvas_draft","name":"prepare_canvas_drafts","arguments":"{\"nodes\":[{\"kind\":\"video\",\"title\":\"海岸首镜\",\"text\":\"缓慢横移\",\"referenceIds\":[\"note\",\"photo\"]}]}"}]}}`)
		} else {
			if !strings.Contains(content, "尚未写入画布") {
				t.Error("tool feedback did not tell the model that application is pending")
			}
			stream = responsesTestText("海岸首镜草稿等你确认")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(stream))}, nil
	})})
	request := httptest.NewRequestWithContext(testCtx, "POST", "/api/assistant/turn/start", strings.NewReader(`{
	  "threadId":"asst-canvas:coast:session","turnId":"canvas-turn","model":"fixture-chat","textProtocol":"openai",
	  "customBaseUrl":"https://model.example/v1","customApiKey":"test-key","allowedTools":["prepare_canvas_drafts"],
	  "messages":[{"role":"user","content":"基于 @节点1 和 @节点2 生成一个视频节点","attachments":[
	    {"type":"image","url":"https://media.example/coast.png","mentionName":"节点2"}]}],
	  "clientContext":{"currentView":"canvas","workspaceSnapshot":{
	    "projectId":"coast","title":"海岸画布","nodeCount":3,
	    "references":[{"id":"note","type":"prompt","title":"实际镜头","text":"保留海面反光","mentionName":"节点1"},
	      {"id":"photo","type":"image","mentionName":"节点2"}],
	    "nodes":[{"id":"other","type":"prompt","title":"未选中的草稿","text":"未引用正文"}],
	    "connections":[{"from":"photo","to":"note"}]
	  }}
	}`))
	response := httptest.NewRecorder()
	StartTurn(cfg).ServeHTTP(response, request)
	wire := response.Body.String()
	if response.Code != 200 || calls != 2 || !strings.Contains(wire, `"action":"apply_canvas_drafts"`) ||
		!strings.Contains(wire, `"projectId":"coast"`) || !strings.Contains(wire, `"referenceIds":["note","photo"]`) ||
		!strings.Contains(wire, "海岸首镜草稿等你确认") || !strings.Contains(wire, "turn/completed") {
		t.Fatalf("canvas turn status %d, calls %d: %s", response.Code, calls, wire)
	}
}

func TestCanvasAssistantRejectsDraftReferencesOutsideTurnAndOtherProjects(t *testing.T) {
	client := map[string]any{"currentView": "canvas", "workspaceSnapshot": map[string]any{
		"projectId": "coast", "references": []any{map[string]any{"id": "note", "type": "prompt", "mentionName": "节点1"}},
	}}
	if readCanvasTurnContext(client, "asst-canvas:elsewhere:session") != nil {
		t.Fatal("accepted context from another project's thread")
	}
	if containsTool(toolNames(turnTools(nil, false, false, false)), "prepare_canvas_drafts") {
		t.Fatal("exposed canvas tool outside canvas")
	}
	canvas := readCanvasTurnContext(client, "asst-canvas:coast:session")
	args := func(id string) map[string]any {
		return map[string]any{"nodes": []any{map[string]any{"kind": "text", "title": "镜头", "text": "海面", "referenceIds": []string{id}}}}
	}
	if result := canvas.prepareDrafts(args("not-referenced")); clientAction(result) != nil || !toolFailed(result) {
		t.Fatalf("unexpected result for unreferenced id: %s", result)
	}
	if result := canvas.prepareDrafts(args("note")); clientAction(result) == nil || toolFailed(result) {
		t.Fatalf("valid reference rejected: %s", result)
	}
	if result := canvas.prepareDrafts(args("note")); clientAction(result) != nil {
		t.Fatalf("duplicate proposal generated an action: %s", result)
	}
}

func TestCanvasAssistantValidatesExplicitVideoFrames(t *testing.T) {
	canvas := readCanvasTurnContext(map[string]any{"currentView": "canvas", "workspaceSnapshot": map[string]any{
		"projectId": "coast", "references": []any{
			map[string]any{"id": "tail", "type": "drawing", "mediaType": "image", "mentionName": "节点1"},
			map[string]any{"id": "head", "type": "drawing", "mediaType": "image", "mentionName": "节点2"},
			map[string]any{"id": "clip", "type": "drawing", "mediaType": "video", "mentionName": "节点3"},
		},
		"nodes": []any{map[string]any{"id": "unmentioned", "type": "drawing", "mediaType": "image"}},
	}}, "asst-canvas:coast:session")
	args := func(kind, first, last string, refs ...string) map[string]any {
		return map[string]any{"nodes": []any{map[string]any{
			"kind": kind, "title": "海岸运镜", "text": "从首帧推进到尾帧", "referenceIds": refs,
			"frameReferences": map[string]string{"firstNodeId": first, "lastNodeId": last},
		}}}
	}
	for _, rejected := range []map[string]any{
		args("image", "head", "tail"), args("video", "head", "head"), args("video", "head", "clip"),
		args("video", "head", "unmentioned"), args("video", "head", "tail", "clip"),
	} {
		if result := canvas.prepareDrafts(rejected); !toolFailed(result) {
			t.Fatalf("accepted invalid frame references: %s", result)
		}
	}
	result := canvas.prepareDrafts(args("video", "head", "tail"))
	if !strings.Contains(result, `"frameReferences":{"firstNodeId":"head","lastNodeId":"tail"}`) {
		t.Fatalf("did not preserve explicit roles: %s", result)
	}
}

func commerceWorkflowClient(workflow map[string]any) map[string]any {
	return map[string]any{"currentView": "canvas", "workspaceSnapshot": map[string]any{"projectId": "commerce", "workflow": workflow}}
}

func TestRetiredCoverWorkflowCannotDispatch(t *testing.T) {
	canvas := readCanvasTurnContext(commerceWorkflowClient(map[string]any{"kind": "poster", "ready": true}), "asst-canvas:commerce:session")
	if canvas.Workflow != nil || !toolFailed(canvas.runWorkflow(map[string]any{"stage": "single"})) {
		t.Fatal("已退役的封面工作流不应进入本轮调度")
	}
}

func TestCanvasWorkflowRejectsBusyUnreadyOrUnknownWorkflow(t *testing.T) {
	for _, workflow := range []map[string]any{
		{"kind": "workshop", "ready": false, "running": false, "ratio": "3:4", "hasProduct": true, "hasStyle": false},
		{"kind": "workshop", "ready": true, "running": true, "ratio": "3:4", "hasProduct": true, "hasStyle": false},
	} {
		canvas := readCanvasTurnContext(commerceWorkflowClient(workflow), "asst-canvas:commerce:session")
		if result := canvas.runWorkflow(map[string]any{"title": "标题"}); !toolFailed(result) {
			t.Fatalf("dispatched while workflow unavailable %v: %s", workflow, result)
		}
	}
	unknown := readCanvasTurnContext(commerceWorkflowClient(map[string]any{"kind": "video", "ready": true, "ratio": "3:4"}), "asst-canvas:commerce:session")
	if unknown.Workflow != nil || !toolFailed(unknown.runWorkflow(map[string]any{"title": "标题"})) {
		t.Fatal("accepted an unknown workflow kind")
	}
	if containsTool(toolNames(turnTools(nil, false, false, false)), "run_canvas_workflow") {
		t.Fatal("exposed workflow tool outside canvas")
	}
	if !containsTool(toolNames(turnTools(nil, false, false, true)), "run_canvas_workflow") || isParallelSafe("run_canvas_workflow") ||
		!needsToolApproval("run_canvas_workflow", map[string]bool{}) {
		t.Fatal("workflow tool must be canvas-only, sequential and approval-gated")
	}
	if containsTool(toolNames(turnTools(nil, false, false, false)), "inspect_canvas_workflow") ||
		!containsTool(toolNames(turnTools(nil, false, false, true)), "inspect_canvas_workflow") ||
		!isParallelSafe("inspect_canvas_workflow") || needsToolApproval("inspect_canvas_workflow", map[string]bool{}) {
		t.Fatal("inspect_canvas_workflow must be canvas-only, parallel-safe and read-only without approval")
	}
}

func TestCanvasWorkflowCommerceKinds(t *testing.T) {
	workshop := readCanvasTurnContext(commerceWorkflowClient(map[string]any{
		"kind": "workshop", "ready": true, "copyReady": true, "running": false, "hasProduct": false, "hasBrief": false,
	}), "asst-canvas:commerce:session")
	if !toolFailed(workshop.runWorkflow(map[string]any{"stage": "all", "brief": "新款机械键盘，三模热插拔"})) {
		t.Fatal("workshop scene branch must require product image")
	}
	copyAction := clientAction(workshop.runWorkflow(map[string]any{"stage": "copy", "brief": "新款机械键盘，三模热插拔"}))
	if copyAction == nil || copyAction["kind"] != "workshop" || copyAction["stage"] != "copy" || copyAction["brief"] != "新款机械键盘，三模热插拔" {
		t.Fatalf("unexpected workshop copy dispatch: %v", copyAction)
	}

	sales := readCanvasTurnContext(commerceWorkflowClient(map[string]any{
		"kind": "sales", "ready": true, "spokenReady": true, "running": false, "hasProduct": true, "hasBrief": false,
	}), "asst-canvas:commerce:session")
	videoAction := clientAction(sales.runWorkflow(map[string]any{"brief": "便携咖啡机，5秒竖屏特写萃取油脂"}))
	if videoAction == nil || videoAction["kind"] != "sales" || videoAction["stage"] != "video" || videoAction["brief"] != "便携咖啡机，5秒竖屏特写萃取油脂" {
		t.Fatalf("unexpected sales video dispatch: %v", videoAction)
	}
}
