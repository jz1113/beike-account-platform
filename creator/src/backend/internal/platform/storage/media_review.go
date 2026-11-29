package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MediaReviewQueue persists review receipts separately from database writes.
func MediaReviewQueue(root, workspace string) func(urls, ids []string) error {
	return func(urls, ids []string) error {
		dir := filepath.Join(root, workspace)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		seen := map[string]struct{}{}
		for _, item := range urls {
			if _, ok := seen[item]; ok || strings.HasPrefix(item, "data:") || strings.HasPrefix(item, "blob:") {
				continue
			}
			seen[item] = struct{}{}
			sum := sha256.Sum256([]byte(item))
			body, err := json.Marshal(map[string]any{
				"url":      item,
				"source":   map[string]any{"assetType": "imageTask", "ids": ids},
				"state":    "retained-reference-check-required",
				"queuedAt": time.Now().UTC().Format(time.RFC3339Nano),
			})
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, hex.EncodeToString(sum[:])+".json"), body, 0o600); err != nil {
				return err
			}
		}
		return nil
	}
}
