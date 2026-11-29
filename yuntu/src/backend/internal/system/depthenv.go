package system

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

const depthSetupCommand = "pnpm run setup:depth-model"

type depthEnvDetails struct {
	OpenCV          bool `json:"opencv"`
	Numpy           bool `json:"numpy"`
	Scipy           bool `json:"scipy"`
	Torch           bool `json:"torch"`
	Transformers    bool `json:"transformers"`
	DepthModelReady bool `json:"depthModelReady"`
}

func depthEnvHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ffmpegPath, ffmpegOK := binaryReady(cfg.Root, "ffmpeg")
		ffprobePath, ffprobeOK := binaryReady(cfg.Root, "ffprobe")
		depth := checkDepthEnv(r.Context(), cfg)
		if r.Context().Err() != nil {
			return
		}
		ready := ffmpegOK && ffprobeOK && depth.DepthModelReady
		message := "深度动作捕捉环境已就绪"
		if !ffmpegOK || !ffprobeOK {
			message = ffmpegDetail(ffmpegOK, ffprobeOK)
		} else if !depth.DepthModelReady {
			message = depth.detail
		}
		httpx.WriteJSON(w, 200, map[string]any{
			"success": true, "ffmpeg": ffmpegOK, "ffprobe": ffprobeOK,
			"ffmpegPath": ffmpegPath, "ffprobePath": ffprobePath,
			"opencv": depth.OpenCV, "numpy": depth.Numpy, "scipy": depth.Scipy,
			"torch": depth.Torch, "transformers": depth.Transformers,
			"depthModelReady": depth.DepthModelReady, "pythonDepth": depth.DepthModelReady,
			"pythonDetail": depth.detail, "setupCommand": depthSetupCommand,
			"forceStub": false, "ready": ready, "message": message,
		})
	}
}

type depthStatus struct {
	depthEnvDetails
	detail string
}

type depthProbeKey struct{ root, python, models string }
type depthProbeFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result  depthStatus
}

var depthEnvCache = struct {
	sync.Mutex
	key       depthProbeKey
	status    depthStatus
	expiresAt time.Time
	flights   map[depthProbeKey]*depthProbeFlight
}{flights: make(map[depthProbeKey]*depthProbeFlight)}

func FFmpegReady(root string) bool {
	_, ok := binaryReady(root, "ffmpeg")
	return ok
}

func FFmpegBinary(root string) (string, bool) {
	return binaryReady(root, "ffmpeg")
}

func DepthModelReady(ctx context.Context, cfg config.Config) bool {
	return checkDepthEnv(ctx, cfg).DepthModelReady
}

func checkDepthEnv(ctx context.Context, cfg config.Config) depthStatus {
	if err := ctx.Err(); err != nil {
		return depthStatus{detail: err.Error()}
	}
	key := depthProbeKey{cfg.Root, cfg.DepthPython(), cfg.Environment("BEIKE_MODELS_DIR")}
	depthEnvCache.Lock()
	if depthEnvCache.key == key && time.Now().Before(depthEnvCache.expiresAt) {
		status := depthEnvCache.status
		depthEnvCache.Unlock()
		return status
	}
	flight := depthEnvCache.flights[key]
	if flight == nil {
		probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Budget("BEIKE_DEPTH_ENV_TIMEOUT"))
		flight = &depthProbeFlight{done: make(chan struct{}), cancel: cancel}
		depthEnvCache.flights[key] = flight
		go runDepthProbe(probeCtx, key, flight)
	}
	flight.waiters++
	depthEnvCache.Unlock()
	select {
	case <-flight.done:
		return flight.result
	case <-ctx.Done():
		depthEnvCache.Lock()
		flight.waiters--
		if flight.waiters == 0 && depthEnvCache.flights[key] == flight {
			delete(depthEnvCache.flights, key)
			flight.cancel()
		}
		depthEnvCache.Unlock()
		return depthStatus{detail: ctx.Err().Error()}
	}
}

func runDepthProbe(ctx context.Context, key depthProbeKey, flight *depthProbeFlight) {
	result := probeDepthRuntime(ctx, key)
	depthEnvCache.Lock()
	defer depthEnvCache.Unlock()
	if depthEnvCache.flights[key] == flight {
		delete(depthEnvCache.flights, key)
		ttl := 10 * time.Second
		if result.DepthModelReady {
			ttl = 10 * time.Minute
		}
		depthEnvCache.key, depthEnvCache.status, depthEnvCache.expiresAt = key, result, time.Now().Add(ttl)
	}
	flight.result = result
	close(flight.done)
	flight.cancel()
}

func probeDepthRuntime(ctx context.Context, key depthProbeKey) depthStatus {
	root, python := key.root, key.python
	script := filepath.Join(root, "tools/scripts/depth/infer_video_depth.py")
	fallback := depthStatus{detail: "Python 深度环境未检测"}
	if _, err := os.Stat(script); err != nil {
		fallback.detail = "推理脚本缺失"
		return fallback
	}
	cmd := exec.CommandContext(ctx, python, script, "--check-env")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PYTHONWARNINGS=ignore")
	if key.models != "" {
		cmd.Env = append(cmd.Env, "BEIKE_MODELS_DIR="+key.models)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return depthStatus{detail: "深度环境检查超时，请稍后重试或调整 BEIKE_DEPTH_ENV_TIMEOUT"}
	}
	if parsed, ok := parseDepthStdout(string(out)); ok {
		return parsed
	}
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		if len(text) > 300 {
			text = text[:300]
		}
		fallback.detail = text
	}
	return fallback
}

func parseDepthStdout(stdout string) (depthStatus, bool) {
	jsonLine := ""
	lines := strings.Split(stdout, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			jsonLine = line
			break
		}
	}
	if jsonLine == "" {
		return depthStatus{}, false
	}
	var parsed depthEnvDetails
	if err := json.Unmarshal([]byte(jsonLine), &parsed); err != nil {
		return depthStatus{}, false
	}
	detail := "深度模型已就绪"
	if !parsed.DepthModelReady {
		detail = "深度模型未就绪，请执行 " + depthSetupCommand
	}
	return depthStatus{depthEnvDetails: parsed, detail: detail}, true
}

func ffmpegDetail(ffmpeg, ffprobe bool) string {
	if !ffmpeg && !ffprobe {
		return "内置 FFmpeg 不可用，请重启 API 后重试，或执行 pnpm run setup:depth-env"
	}
	if !ffmpeg {
		return "FFmpeg 不可用，但 ffprobe 正常"
	}
	return "FFmpeg 可用，但 ffprobe 不可用"
}
