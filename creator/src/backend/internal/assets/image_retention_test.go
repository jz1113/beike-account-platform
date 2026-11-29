package assets

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestImageRetentionPreviewAndExpiry(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	now := time.Now().UTC()
	old := now.Add(-25 * time.Hour)
	for _, rel := range []string{"orphan.png", "scene-cover.png", "official/seed.png", "local/ws/assistant-attachments/old.jpg", "old.mp4", "fresh.jpg"} {
		filePath := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filePath, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if rel != "fresh.jpg" {
			if err := os.Chtimes(filePath, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(root, "test.db")
	if err := migrate.Run(path, "../../../..", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO "ImageTask" (id,prompt,mediaType,status,resultUrl,updatedAt) VALUES
		('old-image','','image','SUCCESS','/storage/orphan.png',?), ('fresh-image','','image','SUCCESS','',?),
		('old-video','','video','SUCCESS','',?), ('pending-image','','image','IN_PROGRESS','',?)`,
		old.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), old.Format(time.RFC3339Nano), old.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "SceneAsset" (id,title,description,lighting,coverUrl,createdAt,updatedAt)
		VALUES ('old-scene','scene','','','/storage/scene-cover.png',?,?)`, old.Format(time.RFC3339Nano), old.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DatabaseURL: "file:" + path}
	for _, preview := range []bool{true, false} {
		files, records, err := ExpireImages(context.Background(), cfg, now, preview)
		if err != nil || files != 1 || records != 1 {
			t.Fatalf("preview=%v: files=%d records=%d err=%v", preview, files, records, err)
		}
		var images, scenes int
		if err := db.QueryRow(`SELECT COUNT(*) FROM "ImageTask" WHERE id = 'old-image'`).Scan(&images); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM "SceneAsset" WHERE id = 'old-scene'`).Scan(&scenes); err != nil {
			t.Fatal(err)
		}
		if scenes != 1 {
			t.Fatalf("preview=%v: SceneAsset should be preserved, got %d", preview, scenes)
		}
		_, orphanErr := os.Stat(filepath.Join(root, "orphan.png"))
		if preview && (images != 1 || orphanErr != nil) || !preview && (images != 0 || !os.IsNotExist(orphanErr)) {
			t.Fatalf("preview=%v: history=%d orphan=%v", preview, images, orphanErr)
		}
	}
	for _, rel := range []string{"scene-cover.png", "official/seed.png", "local/ws/assistant-attachments/old.jpg", "old.mp4", "fresh.jpg"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected %s to be preserved: %v", rel, err)
		}
	}
	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "ImageTask"`).Scan(&remaining); err != nil || remaining != 3 {
		t.Fatalf("remaining tasks=%d err=%v", remaining, err)
	}
}

func TestCleanupTempReceiptsRemovesExpiredVideoExtensions(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Now().UTC()
	old := now.Add(-25 * time.Hour)
	oldDir := filepath.Join(dataDir, "submission-receipts", "video-extension", "old-job")
	freshDir := filepath.Join(dataDir, "submission-receipts", "video-extension", "fresh-job")
	for _, dir := range []string{oldDir, freshDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldFile := filepath.Join(oldDir, "source.mp4")
	freshFile := filepath.Join(freshDir, "source.mp4")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshFile, []byte("fresh"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldFile, old, old); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{NodeEnv: "production", DatabaseURL: "file:" + filepath.Join(dataDir, "app.db")}
	removed := CleanupTempReceipts(cfg, now)
	if removed != 1 {
		t.Fatalf("removed=%d want=1", removed)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("oldDir should be removed: %v", err)
	}
	if _, err := os.Stat(freshFile); err != nil {
		t.Fatalf("freshFile should remain: %v", err)
	}
}
