package generate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func SaveWorkspaceBytes(ctx context.Context, cfg config.Config, workspace, folder, filename, contentType string, data []byte) (string, string, error) {
	if strings.TrimSpace(workspace) == "" {
		workspace = "local"
	}
	rel := workspace + "/" + strings.Trim(folder, "/") + "/" + filename
	target := storage.SafeWithin(cfg.StorageRoot(), rel)
	if target == "" {
		return "", "", errors.New("存储路径无效")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", "", err
	}
	localURL := "/storage/" + rel
	publicURL := ""
	if obj := storage.ResolveObjectConfig(cfg, nil); obj != nil && obj.Enabled && obj.PersistResults {
		key := strings.Trim(strings.Trim(obj.ApiPrefix, "/"), "") + "/" + rel
		key = strings.TrimPrefix(key, "/")
		putCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := storage.Objects.Put(putCtx, *obj, key, contentType, data); err == nil {
			publicURL = storage.PermanentObjectURL(*obj, key)
		}
	}
	return localURL, publicURL, nil
}
