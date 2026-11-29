package sessions

import (
	"context"
	"errors"
	"os"
	"time"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/config"
)

// ExpireSessions removes ordinary conversation content after 24 hours from creation.
func ExpireSessions(ctx context.Context, cfg config.Config, now time.Time) (int, error) {
	store, err := openSessionStore(cfg)
	if err != nil {
		return 0, err
	}
	defer store.close()
	entries, err := store.expiringSessions(ctx, now)
	if err != nil {
		return 0, err
	}
	expired := 0
	for _, item := range entries {
		if err = tombstoneSession(ctx, store, item.workspace, item.id); err != nil {
			if errors.Is(err, errSessionOperationActive) {
				continue
			}
			return expired, err
		}
		expired++
		_ = os.Remove(assistant.MemoryPath(cfg, item.workspace, item.id))
	}
	return expired, nil
}
