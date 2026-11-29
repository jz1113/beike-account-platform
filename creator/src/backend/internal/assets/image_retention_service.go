package assets

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
)

// ExpireImages applies the production retention window to transient image tasks
// and unreferenced image files while preserving official seeds and user assets.
// Preview rolls back database changes and counts files without unlinking them.
func ExpireImages(ctx context.Context, cfg config.Config, now time.Time, preview bool) (files, records int64, err error) {
	cutoff := now.Add(-24 * time.Hour)
	store, err := openImageRetentionStore(cfg, preview)
	if err != nil {
		return 0, 0, err
	}
	defer store.close()
	tx, err := store.beginImageRetention(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.rollback()

	records, err = tx.deleteExpiredImages(ctx, cutoff)
	if err != nil {
		return 0, 0, err
	}

	root, staleFiles, err := collectExpiredStoredImages(ctx, cfg.StorageRoot(), tx, cutoff)
	if err != nil {
		return 0, 0, err
	}
	if root != nil {
		defer root.Close()
	}
	if preview {
		return int64(len(staleFiles)), records, nil
	}
	// 先提交数据库删除，再删除磁盘上的孤儿图片，避免提交失败造成库在文件丢。
	if err := tx.commit(); err != nil {
		return 0, 0, err
	}
	for _, rel := range staleFiles {
		if err := ctx.Err(); err != nil {
			return files, records, err
		}
		if err := root.Remove(rel); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return files, records, err
		}
		files++
	}
	return files, records, nil
}

func collectExpiredStoredImages(ctx context.Context, storageRoot string, tx imageRetentionTx, cutoff time.Time) (*os.Root, []string, error) {
	root, err := os.OpenRoot(storageRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var candidates []string
	err = fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if entry.IsDir() {
			if slash != "." && isProtectedStoragePath(slash) {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || isProtectedStoragePath(slash) {
			return nil
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif", ".bmp", ".tif", ".tiff", ".heic", ".heif", ".svg", ".ico", ".jxl":
		default:
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || info.ModTime().After(cutoff) {
			return err
		}
		candidates = append(candidates, rel)
		return nil
	})
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	if len(candidates) == 0 {
		return root, nil, nil
	}
	referenced, err := tx.storageReferences(ctx)
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	stale := make([]string, 0, len(candidates))
	for _, rel := range candidates {
		slash := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
		if _, ok := referenced[slash]; ok {
			continue
		}
		stale = append(stale, rel)
	}
	return root, stale, nil
}

func isProtectedStoragePath(slash string) bool {
	cleaned := strings.TrimPrefix(path.Clean("/"+slash), "/")
	if cleaned == "" || cleaned == "." {
		return false
	}
	segments := strings.Split(cleaned, "/")
	switch segments[0] {
	case "official", "assistant-attachments", "pets":
		return true
	}
	for _, seg := range segments {
		if seg == "assistant-attachments" || seg == "official" {
			return true
		}
	}
	return false
}
