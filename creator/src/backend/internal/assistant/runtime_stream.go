package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

func (loop *agentLoop) emitTextDelta(kind, text string) {
	if text == "" || loop.send == nil {
		return
	}
	var id *string
	itemKind := ""
	deltaType := ""
	switch kind {
	case "reasoning":
		id = &loop.reasonItemID
		itemKind = "agentReasoning"
		deltaType = "item/agentReasoning/delta"
	case "content":
		id = &loop.messageItemID
		itemKind = "agentMessage"
		deltaType = "item/agentMessage/delta"
	default:
		return
	}
	if *id == "" {
		*id = newRuntimeID(kind)
		loop.send(map[string]any{"type": "item/started", "turnId": loop.turnID, "itemId": *id, "kind": itemKind})
	}
	loop.send(map[string]any{"type": deltaType, "turnId": loop.turnID, "itemId": *id, "delta": text})
}

func (loop *agentLoop) noteMessage(round modelRound) {
	defer func() {
		loop.reasonItemID = ""
		loop.messageItemID = ""
	}()
	if strings.TrimSpace(round.content) == "" && round.reasoning == "" {
		return
	}
	if round.reasoning != "" {
		id := loop.ensureTextItem(&loop.reasonItemID, "reason", "agentReasoning")
		item := map[string]any{"id": id, "kind": "agentReasoning", "content": round.reasoning, "createdAt": time.Now().UnixMilli()}
		loop.items = append(loop.items, item)
		if loop.persist != nil {
			loop.persist(item)
		}
		loop.send(map[string]any{"type": "thinking", "content": round.reasoning})
		loop.send(map[string]any{"type": "item/agentReasoning/completed", "turnId": loop.turnID, "itemId": id, "content": round.reasoning})
	}
	if strings.TrimSpace(round.content) != "" {
		id := loop.ensureTextItem(&loop.messageItemID, "msg", "agentMessage")
		item := map[string]any{"id": id, "kind": "agentMessage", "content": round.content, "createdAt": time.Now().UnixMilli()}
		loop.items = append(loop.items, item)
		if loop.persist != nil {
			loop.persist(item)
		}
		loop.send(map[string]any{"type": "item/agentMessage/completed", "turnId": loop.turnID, "itemId": id, "content": round.content})
	}
}

func (loop *agentLoop) ensureTextItem(id *string, prefix, kind string) string {
	if *id != "" {
		return *id
	}
	*id = newRuntimeID(prefix)
	loop.send(map[string]any{"type": "item/started", "turnId": loop.turnID, "itemId": *id, "kind": kind})
	return *id
}

func clientAction(raw string) map[string]any {
	var parsed map[string]any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return nil
	}
	action, _ := parsed["action"].(string)
	if strings.TrimSpace(action) == "" {
		return nil
	}
	if id, ok := parsed["archId"].(string); ok && parsed["arch_id"] == nil {
		parsed["arch_id"] = id
	}
	return parsed
}

// Heartbeats cover frame preparation and silent model reasoning. All writes,
// including parallel tool events, share one lock to keep SSE records intact.
func turnEventStream(ctx context.Context, w http.ResponseWriter, interval time.Duration) (func(map[string]any), func()) {
	var mu sync.Mutex
	connected := true
	flusher, _ := w.(http.Flusher)
	send := func(event map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		if connected {
			// Bound a blocked socket write without changing the model deadline.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Second))
			connected = writeSSE(w, flusher, event) == nil
		}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				send(map[string]any{"type": "ping"})
			}
		}
	}()
	return send, func() { close(stop); <-done }
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, events ...map[string]any) error {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
	}
	for _, event := range events {
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil {
			return err
		}
	}
	if flusher != nil {
		return http.NewResponseController(w).Flush()
	}
	return nil
}

var telemetrySensitive = regexp.MustCompile(`(?i)secret|password|prompt|cookie|credential|authorization|(api)?[_-]?key$|^token$`)

type telemetryEvent struct {
	Timestamp  int64  `json:"ts"`
	Phase      string `json:"phase"`
	TurnID     string `json:"turnId,omitempty"`
	ThreadID   string `json:"threadId,omitempty"`
	Model      string `json:"model,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Workspace  string `json:"workspace,omitempty"`
}

var (
	telemetryMu   sync.Mutex
	telemetryWait sync.WaitGroup
)

func recordAgentEvent(dataDir, workspace string, event telemetryEvent) {
	event.Timestamp = time.Now().UnixMilli()
	event.Workspace = workspace
	if telemetrySensitive.MatchString(event.Reason) || telemetrySensitive.MatchString(event.ToolName) {
		event.Reason = ""
	}
	telemetryWait.Add(1)
	go func() {
		defer telemetryWait.Done()
		dir := filepath.Join(dataDir, "agent-telemetry", sanitizeSegment(workspace))
		_ = os.MkdirAll(dir, 0o755)
		path := filepath.Join(dir, "turns-"+time.Now().Format("20060102")+".jsonl")
		telemetryMu.Lock()
		defer telemetryMu.Unlock()
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer file.Close()
		body, err := json.Marshal(event)
		if err != nil {
			return
		}
		_, _ = file.Write(append(body, '\n'))
	}()
}

func FlushTelemetry() { telemetryWait.Wait() }

func sanitizeSegment(value string) string {
	if value == "" {
		return "local"
	}
	out := make([]rune, 0, len(value))
	for _, char := range value {
		if char == '/' || char == '\\' || char == '.' {
			continue
		}
		out = append(out, char)
	}
	if len(out) == 0 {
		return "local"
	}
	return string(out)
}

func noteTurnEvent(dataDir, workspace, phase, turnID, threadID, model, tool, reason string, started time.Time) {
	if dataDir == "" {
		return
	}
	recordAgentEvent(dataDir, workspace, telemetryEvent{
		Phase: phase, TurnID: turnID, ThreadID: threadID, Model: model, ToolName: tool,
		Reason: reason, DurationMs: time.Since(started).Milliseconds(),
	})
}
