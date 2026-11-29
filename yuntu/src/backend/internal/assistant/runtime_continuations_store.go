package assistant

import (
	"context"
	"encoding/json"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func writeNativeContinuation(ctx context.Context, cfg config.Config, workspace, turnID string, raw []byte) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return
	}
	defer db.Close()
	// The private value is stored separately from snapshots sent to the client.
	_, _ = db.ExecContext(ctx, `UPDATE "AssistantTurn" SET "snapshotJson" = json_set("snapshotJson", '$._nativeContinuation', json(?)) WHERE "id" = ? AND "workspaceId" = ? AND "status" = 'completed'`, string(raw), turnID, workspace)
}

func scanNativeContinuations(ctx context.Context, cfg config.Config, workspace, threadID string, visit func(nativeContinuation)) error {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT json_extract("snapshotJson", '$._nativeContinuation') FROM "AssistantTurn" WHERE "workspaceId" = ? AND "threadId" = ? AND "status" = 'completed' AND json_extract("snapshotJson", '$._nativeContinuation') IS NOT NULL ORDER BY "startedAt" DESC LIMIT 20`, workspace, threadID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var item nativeContinuation
		if rows.Scan(&raw) != nil || json.Unmarshal([]byte(raw), &item) != nil {
			continue
		}
		visit(item)
	}
	return rows.Err()
}
