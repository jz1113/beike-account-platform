package auth_test

import (
	"context"
	"database/sql"

	"path/filepath"
	"sync"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/auth/application"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func authDatabase(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "auth.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAdminAttemptUpdatesUseCommittedCount(t *testing.T) {
	ctx := context.Background()
	repo := dbauth.AdminSessions{DB: authDatabase(t)}
	now := time.Now().UTC()
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			_, err := repo.UpdateAttempt(ctx, "local-test", now, func(a application.LoginAttempt) application.LoginAttempt { a.Failures++; return a })
			if err != nil {
				t.Errorf("update attempt: %v", err)
			}
		})
	}
	group.Wait()
	row, err := repo.Attempt(ctx, "local-test")
	if err != nil || row.Failures != 4 {
		t.Fatalf("stored increments = %d, %v", row.Failures, err)
	}
}
