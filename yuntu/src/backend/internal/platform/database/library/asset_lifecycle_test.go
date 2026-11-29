package library

import (
	"context"
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestUpdateDeconstructReviewStatusRespectsWorkspaceAndCurrentStatus(t *testing.T) {
	db, err := database.OpenWrite(filepath.Join(t.TempDir(), "reviews.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "DeconstructReview" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "albumName" TEXT NOT NULL,
		"payload" TEXT NOT NULL, "status" TEXT NOT NULL, "createdAt" TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "DeconstructReview" ("id","workspaceId","albumName","payload","status","createdAt") VALUES
		('new','local','新图集','{"ok":true}','pending','2026-02-01T00:00:00.000Z'),
		('old','local','旧图集','{"ok":false}','rejected','2026-01-01T00:00:00.000Z'),
		('other','elsewhere','别人的','{}','pending','2026-03-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	for _, transition := range []struct{ id, to string }{
		{"new", "rejected"}, {"old", "approved"}, {"other", "rejected"},
	} {
		if err := UpdateDeconstructReviewStatus(context.Background(), db, "local", transition.id, "pending", transition.to); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []struct{ id, workspace, payload, status string }{
		{"new", "local", `{"ok":true}`, "rejected"},
		{"old", "local", `{"ok":false}`, "rejected"},
		{"other", "elsewhere", `{}`, "pending"},
	} {
		_, payload, status, found, err := GetDeconstructReview(context.Background(), db, want.workspace, want.id)
		if err != nil || !found || status != want.status || payload != want.payload {
			t.Errorf("review %s: found=%t status=%q payload=%q error=%v", want.id, found, status, payload, err)
		}
	}
}
