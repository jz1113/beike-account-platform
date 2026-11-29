package assistant

import (
	"context"
	"database/sql"
	"encoding/json"

	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbassistant "beike.local/cloud/src/backend/internal/platform/database/assistant"
)

func readTurnSnapshot(ctx context.Context, cfg config.Config, workspace, turnID string) (map[string]any, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var threadID, status, snapshotJSON, started string
	var model, completed sql.NullString
	var input, output sql.NullInt64
	err = db.QueryRowContext(ctx, `
		SELECT "threadId", "status", "model", "startedAt", "completedAt", "usageInputTokens", "usageOutputTokens", "snapshotJson"
		FROM "AssistantTurn" WHERE "id" = ? AND "workspaceId" = ?`, turnID, workspace).Scan(&threadID, &status, &model, &started, &completed, &input, &output, &snapshotJSON)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	gone, err := dbassistant.ThreadGone(ctx, db, workspace, threadID)
	if err != nil || gone {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "kind", "status", "startedAt", "content", "reasoning", "toolName", "displayName", "argsJson", "summary", "actionJson", "visualImagesJson", "metaJson"
		FROM "AssistantTurnItem" WHERE "turnId" = ? AND "workspaceId" = ? ORDER BY "startedAt" ASC`, turnID, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []any{}
	for rows.Next() {
		item, err := scanSnapshotItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	effective := effectiveTurnStatus(workspace, turnID, status)
	orphaned := (status == "running" || status == "awaiting_approval") && effective == "interrupted"
	if orphaned {
		items = markOrphaned(items)
	}
	var stored map[string]any
	_ = json.Unmarshal([]byte(snapshotJSON), &stored)
	if terminal, ok := stored["items"].([]any); ok && len(terminal) > 0 && !orphaned && effective != "running" && effective != "awaiting_approval" {
		items = terminal
	}
	task := normalizeTask(stored["task"])
	if task != nil {
		if taskStatus, _ := task["status"].(string); taskStatus == "running" && (effective == "completed" || effective == "failed" || effective == "interrupted") {
			mapped := "failed"
			if effective == "completed" {
				mapped = "completed"
			}
			if effective == "interrupted" {
				mapped = "cancelled"
			}
			task["status"] = mapped
		}
		if orphaned && task["status"] == "running" {
			task["status"] = "cancelled"
			task["stage"] = "执行连接已结束，已有结果已保留"
		}
	}
	gone, err = dbassistant.ThreadGone(ctx, db, workspace, threadID)
	if err != nil || gone {
		return nil, err
	}
	snapshot := map[string]any{
		"id": turnID, "threadId": threadID, "status": effective, "items": items,
		"usage": map[string]any{"inputTokens": zeroInt(input), "outputTokens": zeroInt(output)},
	}
	if model.Valid {
		snapshot["modelUsed"] = model.String
	}
	if message, ok := stored["error"].(string); ok && message != "" {
		snapshot["error"] = message
	}
	if task != nil {
		snapshot["task"] = task
	}
	if widget, ok := stored["productWidget"].(map[string]any); ok {
		snapshot["productWidget"] = widget
	}
	return snapshot, nil
}

func scanSnapshotItem(rows *sql.Rows) (map[string]any, error) {
	var id, kind, status, started, content, reasoning, args string
	var toolName, displayName, summary, action, visual, meta sql.NullString
	if err := rows.Scan(&id, &kind, &status, &started, &content, &reasoning, &toolName, &displayName, &args, &summary, &action, &visual, &meta); err != nil {
		return nil, err
	}
	base := map[string]any{"id": id, "kind": kind, "createdAt": ThreadTime(started)}
	metaMap := map[string]any{}
	if meta.Valid {
		_ = json.Unmarshal([]byte(meta.String), &metaMap)
	}
	switch kind {
	case "agentMessage":
		base["content"] = content
	case "agentReasoning":
		base["content"] = reasoning
	case "toolCall":
		callID, _ := metaMap["callId"].(string)
		if callID == "" {
			callID = id
		}
		base["name"] = toolName.String
		base["displayName"] = str.FirstNonEmpty(displayName.String, toolName.String)
		base["args"] = args
		base["callId"] = callID
		base["status"] = storedToolStatus(status)
		if summary.Valid && summary.String != "" {
			base["summary"] = summary.String
		}
		var actionData map[string]any
		if action.Valid && json.Unmarshal([]byte(action.String), &actionData) == nil && actionData != nil {
			base["action"] = actionData
		}
	case "approvalRequest":
		approvalID, _ := metaMap["approvalId"].(string)
		if approvalID == "" {
			approvalID = id
		}
		approvalStatus := "pending"
		switch status {
		case "done":
			approvalStatus = "accepted"
		case "cancelled":
			approvalStatus = "expired"
		case "error":
			approvalStatus = "declined"
		}
		argsMap := map[string]any{}
		_ = json.Unmarshal([]byte(args), &argsMap)
		base["approvalId"] = approvalID
		base["toolName"] = toolName.String
		base["displayName"] = str.FirstNonEmpty(displayName.String, toolName.String)
		base["args"] = argsMap
		base["status"] = approvalStatus
		if decision, _ := metaMap["decision"].(string); decision != "" {
			base["decision"] = decision
		}
	default:
		base["content"] = content
	}
	return base, nil
}

func markOrphaned(items []any) []any {
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		switch item["kind"] {
		case "toolCall":
			if item["status"] == "running" {
				item["status"] = "error"
			}
		case "approvalRequest":
			if item["status"] == "pending" {
				item["status"] = "expired"
				item["decision"] = "cancel"
			}
		}
	}
	return items
}

func normalizeTask(value any) map[string]any {
	task, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	mode, _ := task["mode"].(string)
	if mode != "plan" && mode != "act" {
		return nil
	}
	return task
}

func zeroInt(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}
