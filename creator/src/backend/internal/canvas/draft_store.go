package canvas

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"time"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func (s store) create(ctx context.Context, g graph) (draft, error) {
	now := time.Now().UnixMilli()
	d := draft{ID: uuid.NewString(), Revision: 1, Graph: g, PromptChanges: []promptChange{}, CreatedAt: now, UpdatedAt: now}
	if _, err := g.scene(d.ID); err != nil {
		return draft{}, err
	}
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return draft{}, errStorage
	}
	defer db.Close()
	data, _ := json.Marshal(g)
	if _, err = db.ExecContext(ctx, `INSERT INTO canvas_drafts (workspace,id,revision,graph,prompt_changes,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`, s.workspace, d.ID, 1, string(data), "[]", now, now); err != nil {
		return draft{}, errStorage
	}
	return d, nil
}

func (s store) read(ctx context.Context, id string) (draft, error) {
	if !draftID.MatchString(id) {
		return draft{}, errNotFound
	}
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return draft{}, errStorage
	}
	defer db.Close()
	d := draft{ID: id}
	var graphData, changes string
	err = db.QueryRowContext(ctx, `SELECT revision,graph,prompt_changes,created_at,updated_at FROM canvas_drafts WHERE workspace=? AND id=?`, s.workspace, id).Scan(&d.Revision, &graphData, &changes, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return draft{}, errNotFound
	}
	if err != nil || json.Unmarshal([]byte(graphData), &d.Graph) != nil || json.Unmarshal([]byte(changes), &d.PromptChanges) != nil {
		return draft{}, errStorage
	}
	return d, nil
}

func (s store) updateDraft(ctx context.Context, d draft, revision int, data, changes []byte) (draft, error) {
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return draft{}, errStorage
	}
	defer db.Close()
	result, err := db.ExecContext(ctx, `UPDATE canvas_drafts SET revision=revision+1,graph=?,prompt_changes=?,updated_at=? WHERE workspace=? AND id=? AND revision=?`, string(data), string(changes), d.UpdatedAt, s.workspace, d.ID, revision)
	if err != nil {
		return draft{}, errStorage
	}
	count, err := result.RowsAffected()
	if err != nil {
		return draft{}, errStorage
	}
	if count != 1 {
		return draft{}, errConflict
	}
	d.Revision++
	return d, nil
}
