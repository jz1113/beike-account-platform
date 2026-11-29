package auth_test

import (
	"context"
	"database/sql"
	"errors"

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

func TestEmailReservationCountsCommittedRecordsAndSelectsLatest(t *testing.T) {
	ctx := context.Background()
	db := authDatabase(t)
	repo := &dbauth.EmailCodes{DB: db}
	accounts := &dbauth.Accounts{DB: db}
	now := time.Now().UTC().Truncate(time.Millisecond)
	record := application.EmailCodeRecord{ID: "sample-1", Email: "sample@example.test", Purpose: "login", RequestIP: "127.0.0.1", CodeHash: "sample", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	full := errors.New("full")
	limit := func(limits application.EmailCodeEligibility) (bool, error) {
		count, err := limits.CountIP(ctx, record.RequestIP, now.Add(-time.Hour))
		if err != nil {
			return false, err
		}
		if count >= 1 {
			return false, full
		}
		return true, nil
	}
	if _, err := repo.Reserve(ctx, record, limit); err != nil {
		t.Fatal(err)
	}
	record.ID = "sample-2"
	record.CreatedAt = now.Add(time.Minute)
	if _, err := repo.Reserve(ctx, record, limit); !errors.Is(err, full) {
		t.Fatalf("unexpected reservation result: %v", err)
	}
	if _, err := repo.Reserve(ctx, record, func(application.EmailCodeEligibility) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	tx, err := accounts.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	latest, found, err := tx.LatestCode(ctx, record.Email, record.Purpose)
	if err != nil || !found || latest.ID != record.ID {
		t.Fatalf("latest reservation: %s, %v, %v", latest.ID, found, err)
	}
	if err := tx.ConsumeCode(ctx, latest.ID, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, found, err := tx.LatestCode(ctx, record.Email, record.Purpose); err != nil || found {
		t.Fatalf("consumed latest reservation: %v, %v", found, err)
	}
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
