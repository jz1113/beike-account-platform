package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"beike.local/cloud/src/backend/internal/assistant/application"
	"beike.local/cloud/src/backend/internal/catalog/collection"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbassistant "beike.local/cloud/src/backend/internal/platform/database/assistant"
	dbcatalog "beike.local/cloud/src/backend/internal/platform/database/catalog"
)

type claimResult struct {
	outcome  string
	threadID string
	status   string
	snapshot string
}

func claimTurn(ctx context.Context, cfg config.Config, workspace, turnID, threadID, fingerprint, model string) (claimResult, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return claimResult{}, err
	}
	defer db.Close()
	metadata, _ := json.Marshal(map[string]any{"_execution": map[string]any{"version": 1, "fingerprint": fingerprint}})
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := db.ExecContext(ctx, `
		INSERT INTO "AssistantTurn" ("id", "workspaceId", "threadId", "model", "status", "startedAt", "snapshotJson")
		SELECT ?, ?, ?, ?, 'running', ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ? AND "messagesJson" = ?)
		ON CONFLICT("id") DO NOTHING`, turnID, workspace, threadID, model, stamp, string(metadata), threadID, workspace, DeletedThreadMessages)
	if err != nil {
		return claimResult{}, err
	}
	inserted, _ := result.RowsAffected()
	if inserted == 1 {
		return claimResult{outcome: "claimed"}, nil
	}
	if gone, err := dbassistant.ThreadGone(ctx, db, workspace, threadID); err != nil {
		return claimResult{}, err
	} else if gone {
		return claimResult{outcome: "deleted"}, nil
	}
	var stored claimResult
	err = db.QueryRowContext(ctx, `
		SELECT "threadId", "status", "snapshotJson" FROM "AssistantTurn"
		WHERE "id" = ? AND "workspaceId" = ?`, turnID, workspace).Scan(&stored.threadID, &stored.status, &stored.snapshot)
	if err == sql.ErrNoRows {
		return claimResult{outcome: "conflict"}, nil
	}
	if err != nil {
		return claimResult{}, err
	}
	var saved map[string]any
	_ = json.Unmarshal([]byte(stored.snapshot), &saved)
	execution, _ := saved["_execution"].(map[string]any)
	savedFingerprint, _ := execution["fingerprint"].(string)
	if stored.threadID != threadID || (execution != nil && savedFingerprint != fingerprint) {
		return claimResult{outcome: "conflict"}, nil
	}
	stored.outcome = "existing"
	return stored, nil
}

var errAssistantThreadDeleted = errors.New("对话已删除")

// Seal an unclaimed ID so a delayed POST cannot begin after the user stops it.
func sealMissingTurn(ctx context.Context, cfg config.Config, workspace, turnID, threadID string) (matches, sealed bool, err error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return false, false, err
	}
	defer db.Close()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	const seal = `{"error":"用户已停止","sealedUnclaimed":true}`
	_, err = db.ExecContext(ctx, `
		INSERT INTO "AssistantTurn" ("id", "workspaceId", "threadId", "status", "startedAt", "completedAt", "snapshotJson")
		SELECT ?, ?, ?, 'interrupted', ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ? AND "messagesJson" = ?)
		ON CONFLICT("id") DO NOTHING`, turnID, workspace, threadID, stamp, stamp, seal, threadID, workspace, DeletedThreadMessages)
	if err != nil {
		return false, false, err
	}
	var owner, status, snapshot string
	err = db.QueryRowContext(ctx, `
		SELECT "threadId", "status", COALESCE("snapshotJson", '') FROM "AssistantTurn"
		WHERE "id" = ? AND "workspaceId" = ?
		AND NOT EXISTS (SELECT 1 FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ? AND "messagesJson" = ?)
	`, turnID, workspace, threadID, workspace, DeletedThreadMessages).
		Scan(&owner, &status, &snapshot)
	if err == sql.ErrNoRows {
		deleted, readErr := workspaceThreadDeleted(ctx, db, workspace, threadID)
		if deleted {
			return false, false, errAssistantThreadDeleted
		}
		return false, false, readErr
	}
	return owner == threadID, owner == threadID && status == "interrupted" && snapshot == seal, err
}

func workspaceThreadDeleted(ctx context.Context, db *sql.DB, workspace, threadID string) (bool, error) {
	var deleted bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ? AND "messagesJson" = ?)
	`, threadID, workspace, DeletedThreadMessages).Scan(&deleted)
	return deleted, err
}

func saveTurnState(ctx context.Context, cfg config.Config, workspace, turnID, status, model string, usageIn, usageOut int, snapshot map[string]any) error {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	var current string
	if err := db.QueryRowContext(ctx, `SELECT "snapshotJson" FROM "AssistantTurn" WHERE "id" = ? AND "workspaceId" = ?`, turnID, workspace).Scan(&current); err != nil {
		return err
	}
	var previous map[string]any
	_ = json.Unmarshal([]byte(current), &previous)
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	if execution, ok := previous["_execution"]; ok {
		snapshot = maps.Clone(snapshot)
		snapshot["_execution"] = execution
	}
	body, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	completed := any(nil)
	if status == "completed" || status == "failed" || status == "interrupted" {
		completed = time.Now().UTC().Format(time.RFC3339Nano)
	}
	result, err := db.ExecContext(ctx, `
		UPDATE "AssistantTurn" SET "status" = ?, "completedAt" = ?, "usageInputTokens" = ?, "usageOutputTokens" = ?, "model" = ?, "snapshotJson" = ?
		WHERE "id" = ? AND "workspaceId" = ?`, status, completed, usageIn, usageOut, model, string(body), turnID, workspace)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows == 0 {
		return sql.ErrNoRows
	}
	return err
}

func upsertTurnItem(ctx context.Context, cfg config.Config, workspace, turnID string, item map[string]any) error {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	fields := itemFields(item)
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if started, ok := item["createdAt"].(int64); ok && started > 0 {
		stamp = time.UnixMilli(started).UTC().Format(time.RFC3339Nano)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO "AssistantTurnItem"
		("id", "workspaceId", "turnId", "kind", "status", "startedAt", "content", "reasoning", "toolName", "displayName", "argsJson", "summary", "actionJson", "visualImagesJson", "metaJson")
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("id") DO UPDATE SET
		"status" = excluded."status", "content" = excluded."content", "reasoning" = excluded."reasoning",
		"toolName" = excluded."toolName", "displayName" = excluded."displayName", "argsJson" = excluded."argsJson",
		"summary" = excluded."summary", "actionJson" = excluded."actionJson", "visualImagesJson" = excluded."visualImagesJson", "metaJson" = excluded."metaJson"`,
		fields.id, workspace, turnID, fields.kind, fields.status, stamp, fields.content, fields.reasoning, database.NullIfEmpty(fields.toolName), database.NullIfEmpty(fields.displayName), fields.args, database.NullIfEmpty(fields.summary), database.NullIfEmpty(fields.action), database.NullIfEmpty(fields.visual), fields.meta)
	return err
}

type itemColumns struct {
	id, kind, status, content, reasoning, toolName, displayName, args, summary, action, visual, meta string
}

func itemFields(item map[string]any) itemColumns {
	kind, _ := item["kind"].(string)
	fields := itemColumns{id: textField(item, "id"), kind: kind, status: "done", args: "{}", meta: "{}"}
	switch kind {
	case "agentMessage":
		fields.content = textField(item, "content")
	case "agentReasoning":
		fields.reasoning = textField(item, "content")
	case "toolCall":
		fields.toolName = textField(item, "name")
		fields.displayName = textField(item, "displayName")
		fields.args = textField(item, "args")
		if fields.args == "" {
			fields.args = "{}"
		}
		meta, _ := json.Marshal(map[string]any{"callId": textField(item, "callId")})
		fields.meta = string(meta)
		fields.summary = textField(item, "summary")
		fields.status = storedToolStatus(textField(item, "status"))
		if action, ok := item["action"].(map[string]any); ok {
			encoded, _ := json.Marshal(action)
			fields.action = string(encoded)
		}
	case "approvalRequest":
		fields.toolName = textField(item, "toolName")
		fields.displayName = textField(item, "displayName")
		args, _ := json.Marshal(item["args"])
		fields.args = string(args)
		meta, _ := json.Marshal(map[string]any{"approvalId": textField(item, "approvalId"), "decision": item["decision"]})
		fields.meta = string(meta)
		switch textField(item, "status") {
		case "accepted":
			fields.status = "done"
		case "declined":
			fields.status = "error"
		case "expired":
			fields.status = "cancelled"
		default:
			fields.status = "running"
		}
	default:
		fields.content = textField(item, "content")
		fields.summary = textField(item, "summary")
	}
	return fields
}

func storedToolStatus(status string) string {
	switch status {
	case "done", "error", "declined", "cancelled":
		return status
	default:
		return "running"
	}
}

func textField(item map[string]any, key string) string {
	text, _ := item[key].(string)
	return text
}

type runtimeStore struct {
	db *sql.DB
}

func openRuntimeStore(cfg config.Config) (runtimeStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return runtimeStore{db: db}, err
}

func (s runtimeStore) close() {
	_ = s.db.Close()
}

func (s runtimeStore) collection() collection.Store {
	return dbcatalog.CollectionStore{DB: s.db}
}

func sessionOperationStore(path string) application.SessionOperationStore {
	return dbassistant.SessionOperations{Path: path}
}
func loadThreadDeletion(ctx context.Context, cfg config.Config, workspace, threadID string) (bool, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return false, err
	}
	defer db.Close()
	return workspaceThreadDeleted(ctx, db, workspace, threadID)
}
