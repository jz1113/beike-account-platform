package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
)

// Resolve existing symlinks even when the final directory has not yet been created.
func credentialDirectoryPath(path string) (string, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current := full
	for {
		_, err := os.Lstat(current)
		if err == nil {
			real, err := filepath.EvalSymlinks(current)
			if err != nil {
				return "", err
			}
			tail, err := filepath.Rel(current, full)
			if err != nil {
				return "", err
			}
			canonical := filepath.Join(real, tail)
			if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
				canonical = strings.ToLower(canonical)
			}
			return canonical, nil
		}
		if !errors.Is(err, os.ErrNotExist) || current == filepath.Dir(current) {
			return "", err
		}
		current = filepath.Dir(current)
	}
}

func checkChannelVaultPath(cfg config.Config, dir string) error {
	private, err := credentialDirectoryPath(dir)
	if err != nil {
		return err
	}
	for _, served := range []string{cfg.StorageRoot(), cfg.WebDistDir} {
		if served == "" {
			continue
		}
		public, err := credentialDirectoryPath(served)
		if err != nil {
			return err
		}
		if pathInside(public, private) || pathInside(private, public) {
			return errors.New("渠道凭据目录不能与公开素材或前端目录重叠，请检查数据目录配置")
		}
	}
	return nil
}

func pathInside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}
