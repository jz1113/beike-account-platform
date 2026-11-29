package depth

import (
	"beike.local/cloud/src/backend/internal/config"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type depthProfile struct {
	modelID    string
	maxWidthPx int
	videoCrf   int
	preset     string
}

func resolveDepthStyle(style, colormap string) string {
	switch style {
	case "mocap", "turbo", "raw":
		return style
	}
	if colormap == "turbo" {
		return "turbo"
	}
	return "mocap"
}

func resolveDepthQuality(value string) string {
	switch value {
	case "fast", "standard", "high":
		return value
	}
	return "standard"
}

func depthQualityProfile(quality string) depthProfile {
	switch resolveDepthQuality(quality) {
	case "fast":
		return depthProfile{modelID: "depth-anything/Depth-Anything-V2-Small-hf", maxWidthPx: 960, videoCrf: 23, preset: "veryfast"}
	case "high":
		return depthProfile{modelID: "depth-anything/Depth-Anything-V2-Large-hf", maxWidthPx: 2560, videoCrf: 15, preset: "slow"}
	default:
		return depthProfile{modelID: "depth-anything/Depth-Anything-V2-Small-hf", maxWidthPx: 960, videoCrf: 21, preset: "veryfast"}
	}
}

func formatDepthProgress(frame, total int) string {
	if total <= 0 {
		return "5%"
	}
	pct := int(float64(frame)/float64(total)*90) + 5
	if pct < 5 {
		pct = 5
	}
	if pct > 99 {
		pct = 99
	}
	return strconv.Itoa(pct) + "%"
}

type depthMeta struct {
	ModelID         string
	InferenceSizePx int
	Device          string
	Quality         string
}

func runDepthPython(parent context.Context, cfg config.Config, mode, style, quality string, paths map[string]string, onProgress func(frame, total int), onMeta func(depthMeta)) (depthMeta, error) {
	script := filepath.Join(cfg.Root, "tools/scripts/depth/infer_video_depth.py")
	if _, err := os.Stat(script); err != nil {
		return depthMeta{}, errors.New("深度推理脚本缺失")
	}
	for label, path := range paths {
		if err := assertDepthPath(cfg, path); err != nil {
			return depthMeta{}, errors.New(label + " 路径不在白名单根目录下")
		}
	}
	profile := depthQualityProfile(quality)
	python := cfg.DepthPython()
	args := []string{script, "--style", style, "--quality", resolveDepthQuality(quality), "--model", profile.modelID, "--device", "auto", "--inference-size", "0"}
	if mode == "image" {
		args = append(args, "--input-image", paths["input"], "--output-image", paths["output"])
	} else {
		args = append(args, "--input-dir", paths["frames"], "--output-dir", paths["depth"])
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, args...)
	cmd.Dir = cfg.Root
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return depthMeta{}, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return depthMeta{}, err
	}
	var meta depthMeta
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		parsed, progress, ok := parseDepthLine(scanner.Text())
		if !ok {
			continue
		}
		if progress {
			if onProgress != nil {
				onProgress(parsed.InferenceSizePx, parsed.DeviceN)
			}
			continue
		}
		meta = depthMeta{ModelID: parsed.ModelID, InferenceSizePx: parsed.InferenceSizePx, Device: parsed.Device, Quality: parsed.Quality}
		if onMeta != nil {
			onMeta(meta)
		}
	}
	if err := cmd.Wait(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = "Python 推理失败"
		}
		if strings.Contains(detail, "setup:depth-model") {
			detail = "深度模型未就绪，请执行 " + depthSetupCommand
		}
		return depthMeta{}, errors.New(detail)
	}
	return meta, nil
}

type depthLine struct {
	ModelID         string
	InferenceSizePx int
	Device          string
	Quality         string
	DeviceN         int
}

func parseDepthLine(line string) (depthLine, bool, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return depthLine{}, false, false
	}
	var payload struct {
		Type            string `json:"type"`
		Frame           int    `json:"frame"`
		Total           int    `json:"total"`
		ModelID         string `json:"modelId"`
		InferenceSizePx int    `json:"inferenceSizePx"`
		Device          string `json:"device"`
		Quality         string `json:"quality"`
	}
	if json.Unmarshal([]byte(line), &payload) != nil {
		return depthLine{}, false, false
	}
	if payload.Type == "progress" && payload.Frame > 0 && payload.Total > 0 {
		return depthLine{InferenceSizePx: payload.Frame, DeviceN: payload.Total}, true, true
	}
	if payload.Type == "meta" && payload.ModelID != "" && payload.InferenceSizePx > 0 && payload.Device != "" {
		return depthLine{ModelID: payload.ModelID, InferenceSizePx: payload.InferenceSizePx, Device: payload.Device, Quality: payload.Quality}, false, true
	}
	return depthLine{}, false, false
}

func assertDepthPath(cfg config.Config, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("empty")
	}
	resolved, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	real := resolved
	if info, statErr := os.Stat(resolved); statErr == nil {
		_ = info
		if linked, linkErr := filepath.EvalSymlinks(resolved); linkErr == nil {
			real = linked
		}
	}
	roots := []string{cfg.Root, os.TempDir(), "/tmp", "/private/tmp", "/var", "/private/var"}
	for _, key := range []string{"AZHUO_STORAGE_DIR", "AZHUO_TMP_DIR", "AZHUO_CACHE_DIR", "AZHUO_DATA_DIR", "TMPDIR"} {
		if value := strings.TrimSpace(cfg.Environment(key)); value != "" {
			roots = append(roots, value)
		}
	}
	for _, allowed := range roots {
		base, absErr := filepath.Abs(allowed)
		if absErr != nil {
			continue
		}
		if withinPath(resolved, base) || withinPath(real, base) {
			return nil
		}
	}
	return errors.New("outside")
}

func withinPath(path, root string) bool {
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	return path == root || strings.HasPrefix(path, root+string(os.PathSeparator))
}

// holdDepthTerminalBlackFrames keeps an abrupt, short, static end card from
// becoming invented scene geometry during depth inference. Only extracted
// temporary frames are changed; the original video and duration are preserved.
func holdDepthTerminalBlackFrames(dir string, fps float64) (int, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil {
		return 0, err
	}
	sort.Strings(files)
	maxTail := min(int(math.Ceil(fps)), len(files)/10)
	if maxTail < 2 {
		return 0, nil
	}
	last, err := depthFrameLuma(files[len(files)-1])
	if err != nil || !isDepthBlackCard(last) {
		return 0, err
	}
	start := len(files) - 1
	for start > 0 && len(files)-start <= maxTail {
		previous, readErr := depthFrameLuma(files[start-1])
		if readErr != nil {
			return 0, readErr
		}
		if !isDepthBlackCard(previous) || depthLumaDifference(previous, last) > 1.5 {
			break
		}
		start--
	}
	count := len(files) - start
	if count < 2 || count > maxTail || start == 0 {
		return 0, nil
	}
	before, err := depthFrameLuma(files[start-1])
	if err != nil {
		return 0, err
	}
	// An abrupt transition from a visible scene is required. Dark footage and
	// gradual fades are left intact instead of being mistaken for an end card.
	if depthLumaMean(before) < 40 || depthLumaDifference(before, last) < 40 {
		return 0, nil
	}
	frame, err := os.ReadFile(files[start-1])
	if err != nil {
		return 0, err
	}
	for _, path := range files[start:] {
		if err := os.WriteFile(path, frame, 0o600); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func depthFrameLuma(path string) ([]float64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	frame, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	bounds := frame.Bounds()
	const samples = 64
	values := make([]float64, 0, samples*samples)
	for y := range samples {
		for x := range samples {
			r, g, b, _ := frame.At(bounds.Min.X+x*bounds.Dx()/samples, bounds.Min.Y+y*bounds.Dy()/samples).RGBA()
			values = append(values, (0.299*float64(r)+0.587*float64(g)+0.114*float64(b))/257)
		}
	}
	return values, nil
}

func isDepthBlackCard(values []float64) bool {
	if len(values) == 0 || depthLumaMean(values) > 8 {
		return false
	}
	dark := 0
	for _, value := range values {
		if value < 24 {
			dark++
		}
	}
	return float64(dark)/float64(len(values)) >= 0.985
}

func depthLumaMean(values []float64) float64 {
	var total float64
	for _, value := range values {
		total += value
	}
	return total / float64(max(1, len(values)))
}

func depthLumaDifference(a, b []float64) float64 {
	var total float64
	for index, value := range a {
		total += math.Abs(value - b[index])
	}
	return total / float64(max(1, len(a)))
}
