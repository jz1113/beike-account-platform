package assistant

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/assistant/application"
	"beike.local/cloud/src/backend/internal/assistant/domain"
	"beike.local/cloud/src/backend/internal/platform/database"
)

type SessionOperations struct{ Path string }

func (s SessionOperations) Acquire(ctx context.Context, command application.SessionOperation, now, expiry time.Time) (application.SessionOperationState, error) {
	db, err := database.OpenRequired(s.Path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `DELETE FROM "AssistantSessionOperation" WHERE "expiresAt" <= ?`, now.UnixMilli()); err != nil {
		return 0, err
	}
	result, err := db.ExecContext(ctx, `
		INSERT INTO "AssistantSessionOperation" ("token", "workspaceId", "threadId", "expiresAt")
		SELECT ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ? AND "messagesJson" = ?)
		ON CONFLICT("token") DO UPDATE SET "expiresAt" = excluded."expiresAt"
		WHERE "AssistantSessionOperation"."workspaceId" = excluded."workspaceId"
		  AND "AssistantSessionOperation"."threadId" = excluded."threadId"
	`, command.Token, command.Workspace, command.ThreadID, expiry.UnixMilli(), command.ThreadID, command.Workspace, domain.DeletedThreadMessages)
	if err != nil {
		return 0, err
	}
	if count, err := result.RowsAffected(); err != nil {
		return 0, err
	} else if count != 0 {
		return application.SessionOperationAcquired, nil
	}
	deleted, err := ThreadGone(ctx, db, command.Workspace, command.ThreadID)
	if err != nil {
		return 0, err
	}
	if deleted {
		return application.SessionOperationDeleted, nil
	}
	return application.SessionOperationConflict, nil
}

func (s SessionOperations) Release(ctx context.Context, command application.SessionOperation) error {
	db, err := database.OpenRequired(s.Path)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `DELETE FROM "AssistantSessionOperation" WHERE "token" = ? AND "workspaceId" = ? AND "threadId" = ?`, command.Token, command.Workspace, command.ThreadID)
	return err
}

func ThreadGone(ctx context.Context, db *sql.DB, workspace, threadID string) (bool, error) {
	var messages string
	err := db.QueryRowContext(ctx, `SELECT "messagesJson" FROM "AssistantThread" WHERE "id" = ? AND "workspaceId" = ?`, threadID, workspace).Scan(&messages)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return messages == domain.DeletedThreadMessages, err
}
