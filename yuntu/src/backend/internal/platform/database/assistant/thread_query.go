package assistant

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/platform/database"
)

type ThreadSnapshot struct {
	ID, Title, Messages, Tools, CreatedAt, UpdatedAt string
}

func ListThreadSnapshots(ctx context.Context, path, workspace string) ([]ThreadSnapshot, error) {
	db, err := database.OpenRequired(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt"
		FROM "AssistantThread" WHERE "workspaceId" = ?
		ORDER BY "updatedAt" DESC`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	threads := []ThreadSnapshot{}
	for rows.Next() {
		var thread ThreadSnapshot
		if err := rows.Scan(&thread.ID, &thread.Title, &thread.Messages, &thread.Tools, &thread.CreatedAt, &thread.UpdatedAt); err != nil {
			return nil, err
		}
		threads = append(threads, thread)
	}
	return threads, rows.Err()
}

var ErrSessionOperationActive = errors.New("会话正在应用工具或核对原任务，请稍后重试删除")

func TombstoneThread(ctx context.Context, db *sql.DB, workspace, id, deletedMessages string, now time.Time) error {
	stamp := now.Format(time.RFC3339Nano)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var activeOp int
	if err := tx.QueryRowContext(ctx, `
		SELECT 1 FROM "AssistantSessionOperation"
		WHERE "workspaceId" = ? AND "threadId" = ? AND "expiresAt" > ? LIMIT 1`,
		workspace, id, now.UnixMilli()).Scan(&activeOp); err == nil {
		return ErrSessionOperationActive
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE "AssistantThread"
		SET "title" = ?, "messagesJson" = ?, "allowedToolsJson" = ?, "updatedAt" = ?
		WHERE "id" = ? AND "workspaceId" = ?`,
		"已删除对话", deletedMessages, `{"version":1,"tools":[]}`, stamp, id, workspace)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "AssistantThread" ("id", "workspaceId", "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt")
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, workspace, "已删除对话", deletedMessages, `{"version":1,"tools":[]}`, stamp, stamp); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM "AssistantTurnItem"
		WHERE "workspaceId" = ? AND "turnId" IN (SELECT "id" FROM "AssistantTurn" WHERE "threadId" = ? AND "workspaceId" = ?)`, workspace, id, workspace); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "AssistantTurn" WHERE "threadId" = ? AND "workspaceId" = ?`, id, workspace); err != nil {
		return err
	}
	return tx.Commit()
}
