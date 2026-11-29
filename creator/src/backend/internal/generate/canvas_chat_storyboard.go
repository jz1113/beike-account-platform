package generate

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/system"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const canvasObservationInstruction = `你只负责原片逐镜事实核对，不改编、不设计目标人物服装场景、不写最终视频提示词。程序提供实测时长、候选切点及每镜首中尾三帧。逐镜输出且保留编号【原片镜头 01】等，每镜写：源片范围、景别机位、首态、动作的接触对象与方向、停顿、末态、光源方向与阴影证据。对照首中尾帧记录脸部可见性、眼睛可见时的视线，以及可辨的眉眼、嘴角或下颌变化，说明与哪个动作同时可见。眼睛不可见时只记录可见的头部朝向，表情不清时注明无法确认。逐帧不能证明的连续动作明确标为无法确认，不把端点姿态猜成完整动作。相邻三帧只证明可见事实；候选切点不是事实，闪光或大动作需标为疑似切点，真正切镜不能因构图相似而漏掉。只记录可见人物和物体，不将书本、相机、猫或头发等互相替换。末尾黑场不计入内容。保留每个候选编号，即便判为同镜连续动作也注明关联，禁止只输出摘要。声音未提供可听证据时写未核实，不臆造旁白或台词。`

func canvasObservationMessages(e *canvasStoryboardEvidence) []any {
	return []any{map[string]any{"role": "system", "content": canvasObservationInstruction}, map[string]any{"role": "user", "content": e.parts}}
}
func canvasObservationText(data map[string]any, e *canvasStoryboardEvidence) (string, error) {
	choices := anySlice(data["choices"])
	if len(choices) == 0 {
		return "", errors.New("05原片观察未返回内容")
	}
	choice, _ := choices[0].(map[string]any)
	message, _ := choice["message"].(map[string]any)
	text, _ := message["content"].(string)
	if reason, _ := choice["finish_reason"].(string); reason != "stop" || strings.TrimSpace(text) == "" {
		return "", errors.New("05逐镜观察未完整返回，请重试")
	}
	for _, shot := range e.Shots {
		if !strings.Contains(text, fmt.Sprintf("【原片镜头 %02d】", shot.Index)) {
			return "", errors.New("05逐镜观察遗漏镜号，已停止改编，请重试")
		}
	}
	return text, nil
}
func canvasStoryboardAdaptation(wire map[string]any, e *canvasStoryboardEvidence, observation string) {
	// The original video has already been analyzed. Keep target images and text,
	// but never forward the video to the adaptation model as a visual attachment.
	var messages []any
	for _, raw := range anySlice(wire["messages"]) {
		message, _ := raw.(map[string]any)
		if parts, ok := message["content"].([]any); ok {
			kept := make([]any, 0, len(parts))
			for _, item := range parts {
				part, _ := item.(map[string]any)
				if part["type"] != "video_url" {
					kept = append(kept, item)
				}
			}
			if len(kept) == 0 && len(parts) > 0 {
				continue
			}
			message["content"] = kept
		}
		messages = append(messages, raw)
	}
	wire["messages"] = append(messages, map[string]any{"role": "user", "content": fmt.Sprintf(`【已核实的原片逐镜观察】
程序实测全片%.3f秒，有效画面至%.3f秒，共%d个候选镜头。以下逐镜观察来自单独的首中尾帧核对，引用时保留源镜号；未确认的内容不能补成事实。
%s
【已核实的原片逐镜观察结束】
按节点指定格式简明归纳原片，再依据目标人物、服装、场景和创作要求逐镜改编。对照带时间码的连续分镜页补充可见动作，遮脸区域的神态以已核实帧为准。同镜的核验帧不构成切镜。每个成片区间注明对应源镜号，保留有证据的切点、景别和动作因果。脸部可见时写清视线、表情如何跟随动作变化及如何收势；参考人像只约束身份。按节点已选时长输出单个视频片段，内部可有多镜头。剔除黑尾、交代必要取舍，保留原有动作节奏。按节点要求输出完整的参考图制作要求与视频交接文字。`, e.Duration, e.ContentEnd, len(e.Shots), observation)})
	wire["max_tokens"] = 16384
	wire["reasoning_effort"] = "low"
}
func combineCanvasUsage(first, second map[string]any) {
	a, _ := first["usage"].(map[string]any)
	b, _ := second["usage"].(map[string]any)
	if a == nil {
		return
	}
	if b == nil {
		second["usage"] = a
		return
	}
	for _, key := range []string{"prompt_tokens", "completion_tokens", "total_tokens", "input_tokens", "output_tokens"} {
		av, aok := a[key].(float64)
		bv, bok := b[key].(float64)
		if aok || bok {
			b[key] = av + bv
		}
	}
}

// Same configured text route and protocol for both calls; no fallback to another provider.
func canvasObservationRequest(req gateway.TextRequest, e *canvasStoryboardEvidence) gateway.TextRequest {
	req.Payload = map[string]any{"model": req.Payload["model"], "messages": canvasObservationMessages(e), "max_tokens": 16384, "reasoning_effort": "low"}
	return req
}

type canvasShot struct {
	Index int     `json:"index"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}
type canvasStoryboardEvidence struct {
	Duration   float64      `json:"duration"`
	ContentEnd float64      `json:"contentEnd"`
	Shots      []canvasShot `json:"shots"`
	parts      []any
}

// Candidate boundaries remain observations to verify, rather than invented model timestamps.
func canvasShotBoundaries(duration float64, log string) (float64, []canvasShot, error) {
	end := duration
	for _, m := range canvasBlackStart.FindAllStringSubmatch(log, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		if v > duration-0.6 && v < end {
			end = v
		}
	}
	boundaries := []float64{0}
	for _, m := range canvasSceneTime.FindAllStringSubmatch(log, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		if v > 0.15 && v < end-0.15 {
			boundaries = append(boundaries, v)
		}
	}
	sort.Float64s(boundaries)
	clean := boundaries[:1]
	for _, v := range boundaries[1:] {
		if v-clean[len(clean)-1] >= 0.15 {
			clean = append(clean, v)
		}
	}
	clean = append(clean, end)
	if len(clean) > 33 {
		return 0, nil, errors.New("原片超过32个候选镜头，请先选取片段再分析")
	}
	shots := make([]canvasShot, 0, len(clean)-1)
	for i := 0; i < len(clean)-1; i++ {
		shots = append(shots, canvasShot{Index: i + 1, Start: clean[i], End: clean[i+1]})
	}
	return end, shots, nil
}

func prepareCanvasStoryboard(ctx context.Context, cfg config.Config, wire map[string]any, workspace string) (*canvasStoryboardEvidence, error) {
	var source string
	for _, raw := range anySlice(wire["messages"]) {
		m, _ := raw.(map[string]any)
		for _, raw := range anySlice(m["content"]) {
			p, _ := raw.(map[string]any)
			if p["type"] == "video_url" {
				v, _ := p["video_url"].(map[string]any)
				url, _ := v["url"].(string)
				if source != "" {
					return nil, errors.New("05逐镜分析只接受一条原片")
				}
				source = url
			}
		}
	}
	if source == "" {
		return nil, errors.New("05逐镜分析缺少原片，请连接原视频")
	}
	if !strings.HasPrefix(source, "data:video/") {
		var err error
		source, err = canvasChatVideoForWorkspace(ctx, source, workspace, cfg.Production())
		if err != nil {
			return nil, err
		}
	}
	_, encoded, ok := strings.Cut(source, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(gateway.TextVideoInlineByteLimit) {
		return nil, errors.New("原片内嵌数据无效或过大")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, errors.New("原片内嵌内容无效")
	}
	dir, err := os.MkdirTemp("", "beike-canvas-analysis-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "source.mp4")
	if err = os.WriteFile(input, data, 0600); err != nil {
		return nil, err
	}
	probe, err := system.ProbeLocalVideo(ctx, cfg.Root, input)
	if err != nil {
		return nil, errors.New("无法测量原片，请检查FFmpeg视频环境")
	}
	if probe.Duration <= 0 || probe.Duration > 60 {
		return nil, errors.New("逐镜分析支持60秒以内原片，请先裁切")
	}
	binary, ok := system.FFmpegBinary(cfg.Root)
	if !ok {
		return nil, errors.New("逐镜分析需要FFmpeg，请检查视频环境")
	}
	mediaCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	inputArgs := []string{"-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,matroska,webm", "-i", input, "-map", "0:v:0", "-an"}
	scan := "setpts=PTS-STARTPTS,blackdetect=d=0.08:pix_th=0.08,scale=320:-2,showinfo@canvas_frames,select='gt(scene,0.18)',showinfo"
	args := append(append([]string{}, inputArgs...), "-vf", scan, "-f", "null", "-")
	scanLog, err := exec.CommandContext(mediaCtx, binary, args...).CombinedOutput()
	if err != nil {
		return nil, errors.New("05 无法测量原片切点，请检查原片是否能完整解码")
	}
	times, cutLog := canvasDecodedTimeline(string(scanLog))
	if len(times) == 0 {
		return nil, errors.New("05 原片没有可解码的视频帧")
	}
	videoEnd := probe.Duration
	if probe.VideoDuration > 0 && probe.VideoDuration < videoEnd && probe.VideoDuration > times[len(times)-1] {
		videoEnd = probe.VideoDuration
	}
	end, shots, err := canvasShotBoundaries(videoEnd, cutLog)
	if err != nil {
		return nil, err
	}
	selected := make([][3]int, len(shots))
	unique := make(map[int]bool)
	for i, shot := range shots {
		first := sort.SearchFloat64s(times, shot.Start)
		limit := sort.SearchFloat64s(times, shot.End)
		if first >= limit {
			return nil, fmt.Errorf("05 原片镜头 %02d 没有可用的视频帧", shot.Index)
		}
		middle := shot.Start + (shot.End-shot.Start)/2
		mid := first + sort.SearchFloat64s(times[first:limit], middle)
		selected[i] = [3]int{first, min(mid, limit-1), limit - 1}
		for _, index := range selected[i] {
			unique[index] = true
		}
	}
	frames, err := extractCanvasEvidenceFrames(mediaCtx, binary, inputArgs, dir, unique)
	if err != nil {
		return nil, err
	}
	evidence := &canvasStoryboardEvidence{Duration: probe.Duration, ContentEnd: end, Shots: shots}
	evidence.parts = append(evidence.parts, map[string]any{"type": "text", "text": fmt.Sprintf("程序测量：全片 %.3f秒，有效画面至 %.3f秒，%d个候选镜头；末尾黑场不作为内容。逐镜核实，不合并相似构图的真实切镜。", probe.Duration, end, len(shots))})
	for i, shot := range shots {
		evidence.parts = append(evidence.parts, map[string]any{"type": "text", "text": fmt.Sprintf("【原片镜头 %02d】源片 %.3f–%.3f秒。以下依次为首态、中态、末态；核实动作、视线、接触、景别、光影及是否真实切镜。", shot.Index, shot.Start, shot.End)})
		for _, index := range selected[i] {
			evidence.parts = append(evidence.parts, map[string]any{"type": "text", "text": fmt.Sprintf("源片 %.3f秒", times[index])}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": frames[index]}})
		}
	}
	return evidence, nil
}

func canvasDecodedTimeline(scanLog string) ([]float64, string) {
	var times []float64
	var cuts strings.Builder
	for line := range strings.SplitSeq(scanLog, "\n") {
		if strings.Contains(line, "canvas_frames @") {
			if match := canvasSceneTime.FindStringSubmatch(line); match != nil {
				value, _ := strconv.ParseFloat(match[1], 64)
				times = append(times, value)
			}
			continue
		}
		cuts.WriteString(line)
		cuts.WriteByte('\n')
	}
	return times, cuts.String()
}

func extractCanvasEvidenceFrames(ctx context.Context, binary string, inputArgs []string, dir string, unique map[int]bool) (map[int]string, error) {
	indices := make([]int, 0, len(unique))
	for index := range unique {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	selectors := make([]string, 0, len(indices))
	for _, index := range indices {
		selectors = append(selectors, fmt.Sprintf("eq(n,%d)", index))
	}
	filter := "select='" + strings.Join(selectors, "+") + "',scale=480:-2"
	args := append(append([]string{"-v", "error"}, inputArgs...), "-vf", filter, "-vsync", "0", "-frames:v", strconv.Itoa(len(indices)), "-q:v", "3", filepath.Join(dir, "evidence-%03d.jpg"))
	if err := exec.CommandContext(ctx, binary, args...).Run(); err != nil {
		return nil, errors.New("05 无法提取逐镜证据帧，请检查原片是否能完整解码")
	}
	frames := make(map[int]string, len(indices))
	for i, index := range indices {
		frame, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("evidence-%03d.jpg", i+1)))
		if err != nil || len(frame) == 0 {
			return nil, fmt.Errorf("05 本地抽帧未生成第 %d 张证据图", i+1)
		}
		frames[index] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(frame)
	}
	return frames, nil
}

func anySlice(value any) []any { v, _ := value.([]any); return v }
