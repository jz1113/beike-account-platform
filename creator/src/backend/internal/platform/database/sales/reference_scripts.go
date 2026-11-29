package sales

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

type ReferenceScript struct {
	DepthVideoURL    string         `json:"depthVideoUrl"`
	DepthTaskID      string         `json:"depthTaskId"`
	DepthOperationID string         `json:"depthOperationId"`
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	VideoURL         string         `json:"videoUrl"`
	VideoHash        string         `json:"videoHash"`
	DurationSec      float64        `json:"durationSec"`
	Format           string         `json:"format"`
	VoiceMode        string         `json:"voiceMode"`
	Status           string         `json:"status"`
	Script           map[string]any `json:"script"`
	Model            string         `json:"model"`
	PromptVersion    string         `json:"promptVersion"`
	Version          int            `json:"version"`
	UseCount         int            `json:"useCount"`
	LastUsedAt       string         `json:"lastUsedAt"`
	CreatedAt        string         `json:"createdAt"`
	UpdatedAt        string         `json:"updatedAt"`
}

func scanReferenceScript(scanner interface{ Scan(...any) error }) (ReferenceScript, error) {
	var item ReferenceScript
	var raw string
	err := scanner.Scan(&item.ID, &item.Title, &item.VideoURL, &item.VideoHash, &item.DurationSec, &item.Format, &item.VoiceMode, &item.Status, &raw, &item.Model, &item.PromptVersion, &item.Version, &item.UseCount, &item.LastUsedAt, &item.CreatedAt, &item.UpdatedAt, &item.DepthVideoURL, &item.DepthTaskID, &item.DepthOperationID)
	if err != nil {
		return item, err
	}
	_ = json.Unmarshal([]byte(raw), &item.Script)
	if item.Script == nil {
		item.Script = map[string]any{}
	}
	return item, nil
}

const selectReferenceScriptCols = `SELECT "id","title","videoUrl","videoHash","durationSec","format","voiceMode","status","scriptJson","model","promptVersion","version","useCount","lastUsedAt","createdAt","updatedAt","depthVideoUrl","depthTaskId","depthOperationId" FROM "SalesReferenceScript"`

var ErrReferenceScriptScan = errors.New("failed to decode reference script")

type ReferenceScriptFilter struct {
	Workspace, Status, Format, Search string
}

func ReferenceScripts(ctx context.Context, db *sql.DB, f ReferenceScriptFilter) ([]ReferenceScript, error) {
	statement := selectReferenceScriptCols + ` WHERE "workspaceId"=? AND (?='' OR "status"=?) AND ((?='' AND "status"!='archived') OR ?='archived' OR (?<>'' AND "status"=?)) AND (?='' OR "format"=?) AND (?='' OR instr(lower("title" || ' ' || "scriptJson"), lower(?)) > 0) ORDER BY "updatedAt" DESC, "id" DESC LIMIT 200`
	rows, err := db.QueryContext(ctx, statement, f.Workspace, f.Status, f.Status, f.Status, f.Status, f.Status, f.Status, f.Format, f.Format, f.Search, f.Search)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ReferenceScript{}
	for rows.Next() {
		item, err := scanReferenceScript(rows)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrReferenceScriptScan, err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func DeleteReferenceScript(ctx context.Context, db *sql.DB, workspace, id string) (bool, error) {
	result, err := db.ExecContext(ctx, `DELETE FROM "SalesReferenceScript" WHERE "workspaceId"=? AND "id"=?`, workspace, id)
	if err != nil {
		return false, err
	}
	affected, _ := result.RowsAffected()
	return affected > 0, nil
}
