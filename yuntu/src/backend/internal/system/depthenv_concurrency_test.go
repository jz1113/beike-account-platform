package system

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
)

func TestConcurrentDepthChecksShareProbeAndRespectEachCaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture runs using a POSIX shell")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "tools", "scripts", "depth")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	code := `echo run >> calls
while [ ! -f finish ]; do sleep 0.05; done
echo '{"depthModelReady":true}'
`
	if err := os.WriteFile(filepath.Join(dir, "infer_video_depth.py"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEPTH_VIDEO_PYTHON", "/bin/sh")
	cfg := config.Config{Root: root}
	one, stop := context.WithCancel(t.Context())
	defer stop()
	first, second := make(chan depthStatus, 1), make(chan depthStatus, 1)
	go func() { first <- checkDepthEnv(one, cfg) }()
	go func() { second <- checkDepthEnv(t.Context(), cfg) }()
	key := depthProbeKey{root, cfg.DepthPython(), cfg.Environment("BEIKE_MODELS_DIR")}
	deadline := time.Now().Add(5 * time.Second)
	for {
		depthEnvCache.Lock()
		f := depthEnvCache.flights[key]
		joined := f != nil && f.waiters == 2
		depthEnvCache.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("concurrent callers did not join the probe")
		}
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	if status := <-first; status.DepthModelReady || status.detail != context.Canceled.Error() {
		t.Fatalf("canceled waiter: %+v", status)
	}
	if err := os.WriteFile(filepath.Join(root, "finish"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !(<-second).DepthModelReady || !DepthModelReady(t.Context(), cfg) {
		t.Fatal("remaining caller or cached success lost")
	}
	calls, err := os.ReadFile(filepath.Join(root, "calls"))
	if err != nil || strings.Count(string(calls), "run") != 1 {
		t.Fatalf("probe count %q: %v", calls, err)
	}
}

func TestDepthCheckRespectsConfiguredBudget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture runs using a POSIX shell")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "tools", "scripts", "depth")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "infer_video_depth.py"), []byte("exec sleep 30\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEPTH_VIDEO_PYTHON", "/bin/sh")
	t.Setenv("BEIKE_DEPTH_ENV_TIMEOUT", "100ms")
	started := time.Now()
	status := checkDepthEnv(t.Context(), config.Config{Root: root})
	if status.DepthModelReady || !strings.Contains(status.detail, "超时") || time.Since(started) > 10*time.Second {
		t.Fatalf("probe did not respect the configured budget: %+v", status)
	}
}
