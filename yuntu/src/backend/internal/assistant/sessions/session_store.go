package sessions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbassistant "beike.local/cloud/src/backend/internal/platform/database/assistant"
)

type sessionStore struct {
	db *sql.DB
}

func openSessionStore(cfg config.Config) (sessionStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return sessionStore{db: db}, err
}

func (s sessionStore) close() {
	_ = s.db.Close()
}

var errSessionOperationActive = dbassistant.ErrSessionOperationActive

func openSessionWriteStore(cfg config.Config) (sessionStore, error) {
	db, err := database.OpenWriteImmediate(cfg.SQLiteFile())
	return sessionStore{db: db}, err
}

func listSessionSnapshots(ctx context.Context, path, workspace string) ([]dbassistant.ThreadSnapshot, error) {
	return dbassistant.ListThreadSnapshots(ctx, path, workspace)
}

func (s sessionStore) tombstone(ctx context.Context, workspace, id string, now time.Time) error {
	return dbassistant.TombstoneThread(ctx, s.db, workspace, id, assistant.DeletedThreadMessages, now)
}

type expiringSession struct {
	id, workspace string
}

func (s sessionStore) expiringSessions(ctx context.Context, now time.Time) ([]expiringSession, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT "id", "workspaceId" FROM "AssistantThread"
		WHERE "messagesJson" != ? AND "id" NOT LIKE ? AND julianday("createdAt") <= julianday(?)`,
		assistant.DeletedThreadMessages, assistant.CanvasThreadPrefix+"%", now.Add(-24*time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	var entries []expiringSession
	for rows.Next() {
		var item expiringSession
		if err = rows.Scan(&item.id, &item.workspace); err != nil {
			rows.Close()
			return nil, err
		}
		entries = append(entries, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return entries, nil
}

func workspaceHasMessages(ctx context.Context, cfg config.Config, workspace string) bool {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return false
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT "messagesJson" FROM "AssistantThread"
		WHERE "workspaceId" = ? AND "messagesJson" != ?`, workspace, assistant.DeletedThreadMessages)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		var messages []any
		if json.Unmarshal([]byte(raw), &messages) == nil && len(messages) > 0 {
			return true
		}
	}
	return rows.Err() != nil
}

func (s sessionStore) storedThreadMillis(ctx context.Context, workspace, id string) (int64, bool, bool) {
	var raw string
	err := s.db.QueryRowContext(ctx, `
		SELECT "updatedAt" FROM "AssistantThread"
		WHERE "id" = ? AND "workspaceId" = ?`, id, workspace).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, true
	}
	if err != nil {
		return 0, false, false
	}
	parsed, ok := threadMillis(raw)
	if !ok {
		return 0, false, false
	}
	return parsed, true, true
}

func (s sessionStore) saveSessionBatch(ctx context.Context, workspace string, payload map[string]any) (int, any, error) {
	currentID, _ := sessionCurrentID(payload)
	sessions, _ := payload["sessions"].([]any)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, currentID, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UnixMilli()
	saved := 0
	for _, raw := range sessions {
		session := raw.(map[string]any)
		id := strings.TrimSpace(session["id"].(string))
		var messagesJSON string
		var updatedRaw string
		err := tx.QueryRowContext(ctx, `
			SELECT "messagesJson", "updatedAt" FROM "AssistantThread"
			WHERE "id" = ? AND "workspaceId" = ?`, id, workspace).Scan(&messagesJSON, &updatedRaw)
		if err != nil && err != sql.ErrNoRows {
			return 0, currentID, err
		}
		exists := err == nil
		if messagesJSON == assistant.DeletedThreadMessages {
			continue
		}
		updatedAt := now
		if value, ok := wholeMillis(session["updatedAt"]); ok {
			updatedAt = clampedMillis(value, now)
		}
		if exists {
			stored, ok := threadMillis(updatedRaw)
			if ok && stored > updatedAt {
				continue
			}
		}
		createdAt := updatedAt
		if value, ok := wholeMillis(session["createdAt"]); ok {
			createdAt = clampedMillis(value, now)
		}
		title, _ := session["title"].(string)
		title = strings.TrimSpace(title)
		if title == "" {
			title = "新对话"
		}
		merged, err := json.Marshal(mergeSessionMessages(messagesJSON, sessionMessages(session)))
		if err != nil {
			return 0, currentID, err
		}
		tools := sessionToolsJSON(session)
		stamp := time.UnixMilli(updatedAt).UTC().Format(time.RFC3339Nano)
		created := time.UnixMilli(createdAt).UTC().Format(time.RFC3339Nano)
		if exists {
			if tools == "" {
				_, err = tx.ExecContext(ctx, `
					UPDATE "AssistantThread" SET "title" = ?, "messagesJson" = ?, "updatedAt" = ?
					WHERE "id" = ? AND "workspaceId" = ?`, title, string(merged), stamp, id, workspace)
			} else {
				_, err = tx.ExecContext(ctx, `
					UPDATE "AssistantThread" SET "title" = ?, "messagesJson" = ?, "allowedToolsJson" = ?, "updatedAt" = ?
					WHERE "id" = ? AND "workspaceId" = ?`, title, string(merged), tools, stamp, id, workspace)
			}
		} else {
			if tools == "" {
				tools = "[]"
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO "AssistantThread" ("id", "workspaceId", "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt")
				VALUES (?, ?, ?, ?, ?, ?, ?)`, id, workspace, title, string(merged), tools, created, stamp)
		}
		if err != nil {
			return 0, currentID, err
		}
		saved++
	}
	if err := tx.Commit(); err != nil {
		return 0, currentID, err
	}
	return saved, currentID, nil
}
