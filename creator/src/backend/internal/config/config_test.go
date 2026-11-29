package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStartupAndHandlersUseTheSameDatabase(t *testing.T) {
	for _, value := range []string{`file:C:\Users\Example\AppData\azhuo.db`, "file:./dev.db", "file:/tmp/azhuo.db"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("DATABASE_URL", value)
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.DatabasePath == "" || cfg.DatabasePath != cfg.SQLiteFile() {
				t.Fatalf("startup=%q handler=%q", cfg.DatabasePath, cfg.SQLiteFile())
			}
		})
	}
}

func TestSQLiteFileResolvesNativePathsAndFileURIs(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"":                                   "",
		"file:./dev.db":                      filepath.Join(root, "dev.db"),
		"file:./dev.db?mode=ro&cache=shared": filepath.Join(root, "dev.db"),
		"file:./native%3F.db?mode=ro":        filepath.Join(root, "native%3F.db"),
		"file:///tmp/name%20%23%20%253F%20%3F.db?mode=ro": filepath.Clean("/tmp/name # %3F ?.db"),
		"file:?mode=ro": "",

		"file:///tmp/data%20file.db": filepath.Clean("/tmp/data file.db"),
		"file://localhost/tmp/a.db":  filepath.Clean("/tmp/a.db"),
	}
	if runtime.GOOS == "windows" {
		cases["file:C:\\data\\azhuo.db"] = `C:\data\azhuo.db`
		cases["file:///C:/data/azhuo.db"] = `C:\data\azhuo.db`
	}
	for raw, want := range cases {
		if got := (Config{Root: root, DatabaseURL: raw}).SQLiteFile(); got != want {
			t.Errorf("%q: got %q want %q", raw, got, want)
		}
	}
}

func TestValidateProductionRejectsPlaceholders(t *testing.T) {
	if err := (Config{NodeEnv: "development", AccessToken: "请改成随机长令牌"}).ValidateProduction(); err != nil {
		t.Fatalf("dev should allow placeholder: %v", err)
	}
	for _, cfg := range []Config{
		{NodeEnv: "production", AccessToken: ""},
		{NodeEnv: "production", AccessToken: "请改成随机长令牌"},
		{NodeEnv: "production", AccessToken: "azhuo-local-dev"},
		{NodeEnv: "production", AccessToken: "  AZHUO-LOCAL-DEV  "},
		{NodeEnv: "production", AccessToken: "valid-token", AdminToken: "azhuo-local-dev"},
		{NodeEnv: "production", AccessToken: "valid-token", AdminToken: "请改成随机长令牌"},
		{NodeEnv: "production", AccessToken: "valid-token", AdminToken: "changeme"},
	} {
		if err := cfg.ValidateProduction(); err == nil {
			t.Fatalf("expected error for invalid production config %+v", cfg)
		}
	}
	if err := (Config{NodeEnv: "production", AccessToken: "strong-access-token", AdminToken: "strong-admin-token"}).ValidateProduction(); err != nil {
		t.Fatalf("valid prod config rejected: %v", err)
	}
}

func TestDevelopmentDefaultTokenStaysLocal(t *testing.T) {
	t.Setenv("LOCAL_ACCESS_TOKEN", "")
	t.Setenv("NODE_ENV", "development")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AccessToken != "azhuo-local-dev" {
		t.Fatalf("unexpected development default: %q", cfg.AccessToken)
	}
	if err := cfg.ValidateProduction(); err != nil {
		t.Fatalf("development default should remain usable: %v", err)
	}
	cfg.NodeEnv = "production"
	if err := cfg.ValidateProduction(); err == nil {
		t.Fatal("the development default must be rejected when switching to production")
	}
}

func TestResolveDataDirAndStorageRootNeverFallbackToTempDir(t *testing.T) {
	t.Setenv("AZHUO_CACHE_DIR", "")
	t.Setenv("AZHUO_DATA_DIR", "")
	t.Setenv("DATABASE_URL", "")
	defDir := DefaultAppDataDir()
	if defDir == "" || strings.HasPrefix(filepath.Clean(defDir), filepath.Clean(os.TempDir())+string(filepath.Separator)) {
		t.Fatalf("DefaultAppDataDir must not fallback to temp dir: %q", defDir)
	}
	if got := ResolveDataDir(); got != defDir {
		t.Fatalf("ResolveDataDir fallback=%q want %q", got, defDir)
	}

	t.Setenv("DATABASE_URL", "file:///tmp/dir%20with%20space/azhuo.db")
	wantDBDir := filepath.Clean("/tmp/dir with space")
	if got := ResolveDataDir(); got != wantDBDir {
		t.Fatalf("ResolveDataDir URL decode=%q want %q", got, wantDBDir)
	}

	explicitData := filepath.Join(t.TempDir(), "custom-data")
	t.Setenv("AZHUO_DATA_DIR", explicitData)
	if got := ResolveDataDir(); got != explicitData {
		t.Fatalf("ResolveDataDir AZHUO_DATA_DIR=%q want %q", got, explicitData)
	}
	cfg := Config{}
	if got := cfg.StorageRoot(); got != filepath.Join(explicitData, "storage") {
		t.Fatalf("StorageRoot from AZHUO_DATA_DIR=%q", got)
	}

	explicitCache := filepath.Join(t.TempDir(), "custom-cache")
	t.Setenv("AZHUO_CACHE_DIR", explicitCache)
	if got := cfg.StorageRoot(); got != explicitCache {
		t.Fatalf("StorageRoot from AZHUO_CACHE_DIR=%q want %q", got, explicitCache)
	}
}

func TestDepthWorkerAndHealthUseInstalledEnvironment(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{values: map[string]string{"AZHUO_DATA_DIR": dir}}
	if got := cfg.DepthPython(); got != "python3" {
		t.Fatal(got)
	}
	executable := filepath.Join(dir, "depth-runtime", "bin", "python")
	if runtime.GOOS == "windows" {
		executable = filepath.Join(dir, "depth-runtime", "Scripts", "python.exe")
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := cfg.DepthPython(); got != executable {
		t.Fatal(got)
	}
	cfg.values["DEPTH_VIDEO_PYTHON"] = "custom-python"
	if got := cfg.DepthPython(); got != "custom-python" {
		t.Fatal(got)
	}
}
