package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

var draftID = regexp.MustCompile(`^[0-9a-f-]{36}$`)
var errNotFound = errors.New("找不到此工作区的画布草稿")
var errConflict = errors.New("画布版本已变化，请先读取最新草稿再修改")
var errStorage = errors.New("画布草稿存储暂不可用")

type promptChange struct {
	NodeID      string `json:"nodeId"`
	Original    string `json:"original"`
	Revised     string `json:"revised"`
	Reason      string `json:"reason"`
	TargetModel string `json:"targetModel,omitempty"`
}
type draft struct {
	ID            string         `json:"id"`
	Revision      int            `json:"revision"`
	Graph         graph          `json:"graph"`
	PromptChanges []promptChange `json:"promptChanges"`
	CreatedAt     int64          `json:"createdAt"`
	UpdatedAt     int64          `json:"updatedAt"`
}
type store struct {
	cfg       config.Config
	workspace string
}

type reviseArgs struct {
	ID          string `json:"id"`
	Revision    int    `json:"revision"`
	NodeID      string `json:"nodeId"`
	Prompt      string `json:"prompt"`
	Reason      string `json:"reason"`
	TargetModel string `json:"targetModel,omitempty"`
}

func (s store) revise(ctx context.Context, a reviseArgs) (draft, error) {
	if !validText(a.Prompt, 12000) || !validText(a.Reason, 1000) || (a.TargetModel != "" && !validText(a.TargetModel, 120)) {
		return draft{}, fmt.Errorf("请提供有效的优化稿和修改理由")
	}
	d, err := s.read(ctx, a.ID)
	if err != nil {
		return draft{}, err
	}
	if d.Revision != a.Revision {
		return draft{}, errConflict
	}
	idx := -1
	for i, n := range d.Graph.Nodes {
		if n.ID == a.NodeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return draft{}, fmt.Errorf("找不到目标节点")
	}
	n := &d.Graph.Nodes[idx]
	if n.Type != "gen-video" && n.Type != "gen-image" && n.Type != "gen-speech" && (n.Type != "text-node" || n.Text != "") {
		return draft{}, fmt.Errorf("该节点不接收生成提示词")
	}
	if n.Prompt == a.Prompt {
		return d, nil
	}
	change := promptChange{n.ID, n.Prompt, a.Prompt, a.Reason, a.TargetModel}
	// Keep the original and latest revision per node; bound storage even for long-lived drafts.
	for i, old := range d.PromptChanges {
		if old.NodeID == n.ID {
			change.Original = old.Original
			d.PromptChanges = append(d.PromptChanges[:i], d.PromptChanges[i+1:]...)
			break
		}
	}
	d.PromptChanges = append(d.PromptChanges, change)
	n.Prompt = a.Prompt
	d.UpdatedAt = time.Now().UnixMilli()
	data, _ := json.Marshal(d.Graph)
	changes, _ := json.Marshal(d.PromptChanges)
	return s.updateDraft(ctx, d, a.Revision, data, changes)
}

func DraftGet(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		s := store{cfg, httpx.WorkspaceFrom(r)}
		d, err := s.read(r.Context(), r.PathValue("id"))
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, errNotFound) {
				status = http.StatusNotFound
			}
			httpx.WriteJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		id := fmt.Sprintf("cloud-canvas-%s-r%d", d.ID, d.Revision)
		scene, err := d.Graph.scene(id)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": errStorage.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"project": map[string]any{
			"id": id, "title": d.Graph.Title, "createdAt": d.CreatedAt, "updatedAt": d.UpdatedAt,
			"draft": false, "nodes": []any{}, "edges": []any{}, "studioScene": scene,
		}})
	})
}
