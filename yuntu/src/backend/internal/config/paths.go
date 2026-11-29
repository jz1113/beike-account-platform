package config

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ParseSQLiteFileURL 将 SQLite file: / file:// URL 解析为本地文件路径（含百分号解码），非 SQLite URL 返回空串。
func ParseSQLiteFileURL(rawURL, root string) string {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") && !strings.HasPrefix(raw, "file://") {
		return ""
	}
	filePath := strings.TrimPrefix(raw, "file:")
	if strings.HasPrefix(raw, "file://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		filePath = parsed.Path
		if parsed.Host != "" && parsed.Host != "localhost" {
			filePath = "//" + parsed.Host + filePath
		}
		// Windows file URI 形如 /C:/，转为原生路径 C:/。
		if len(filePath) >= 4 && filePath[0] == '/' && filePath[2] == ':' {
			filePath = filePath[1:]
		}
	} else if idx := strings.IndexByte(filePath, '?'); idx >= 0 {
		filePath = filePath[:idx]
	}
	if filePath == "" {
		return ""
	}
	windowsDrive := len(filePath) >= 3 && filePath[1] == ':' && (filePath[2] == '/' || filePath[2] == '\\')
	if !filepath.IsAbs(filePath) && !windowsDrive && !strings.HasPrefix(filePath, "/") {
		if root == "" {
			root, _ = os.Getwd()
		}
		filePath = filepath.Join(root, filePath)
	}
	return filepath.Clean(filePath)
}

func (c Config) SQLiteFile() string {
	return ParseSQLiteFileURL(c.DatabaseURL, c.Root)
}

// DefaultAppDataDir 返回与启动器 resolveAppDataDir 一致的跨平台应用数据目录，永不回退到临时目录。
func DefaultAppDataDir() string {
	home, _ := os.UserHomeDir()
	if strings.TrimSpace(home) == "" {
		home = strings.TrimSpace(os.Getenv("HOME"))
	}
	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Application Support", AppIdentifier)
		}
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, AppIdentifier)
		}
		if home != "" {
			return filepath.Join(home, "AppData", "Roaming", AppIdentifier)
		}
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, AppIdentifier)
		}
		if home != "" {
			return filepath.Join(home, ".local", "share", AppIdentifier)
		}
	}
	wd, _ := os.Getwd()
	return filepath.Join(wd, ".local", "app-data", AppIdentifier)
}

// ResolveDataDir 按 AZHUO_DATA_DIR -> DATABASE_URL 所在目录 -> DefaultAppDataDir 解析持久化数据目录。
func ResolveDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("AZHUO_DATA_DIR")); dir != "" {
		return dir
	}
	if dbPath := ParseSQLiteFileURL(os.Getenv("DATABASE_URL"), ""); dbPath != "" {
		return filepath.Dir(dbPath)
	}
	return DefaultAppDataDir()
}

func (c Config) DataDir() string {
	if dir := strings.TrimSpace(c.Environment("AZHUO_DATA_DIR")); dir != "" {
		return dir
	}
	if c.DatabasePath != "" {
		return filepath.Dir(c.DatabasePath)
	}
	if dbPath := c.SQLiteFile(); dbPath != "" {
		return filepath.Dir(dbPath)
	}
	return ""
}

// AppDataDir includes the system app-data fallback when no database path is configured.
func (c Config) AppDataDir() string {
	if dir := c.DataDir(); dir != "" {
		return dir
	}
	if c.values == nil {
		return ResolveDataDir()
	}
	return c.values["BEIKE_DEFAULT_DATA_DIR"]
}

// DepthPython selects the same managed runtime for the health check and inference workers.
func (c Config) DepthPython() string {
	if configured := strings.TrimSpace(c.Environment("DEPTH_VIDEO_PYTHON")); configured != "" {
		return configured
	}
	relative := filepath.Join("bin", "python")
	if runtime.GOOS == "windows" {
		relative = filepath.Join("Scripts", "python.exe")
	}
	managed := filepath.Join(c.AppDataDir(), "depth-runtime", relative)
	if info, err := os.Stat(managed); err == nil && info.Mode().IsRegular() {
		return managed
	}
	return "python3"
}

// StorageRoot 按 AZHUO_CACHE_DIR -> DataDir/storage -> 系统应用数据目录/storage 解析本地媒体存储根目录。
func (c Config) StorageRoot() string {
	if cache := strings.TrimSpace(c.Environment("AZHUO_CACHE_DIR")); cache != "" {
		return cache
	}
	return filepath.Join(c.AppDataDir(), "storage")
}

func (c Config) MediaReviewRoot() string {
	if dir := strings.TrimSpace(c.Environment("AZHUO_DATA_DIR")); dir != "" {
		return filepath.Join(dir, "media-review")
	}
	return filepath.Join(c.Root, ".local", "media-review")
}
