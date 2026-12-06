package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
)

// VideoQAResult 描述 ffprobe 与抽帧像素探针对原始视频的硬质检结论。
type VideoQAResult struct {
	DurationSec float64 `json:"durationSec"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	HasAudio    bool    `json:"hasAudio"`
	MinLuma     float64 `json:"minLuma"`
	MaxFrameMAD float64 `json:"maxFrameMad"`
}

// JdVideoMuxOptions 定义 FFmpeg 混流与安全区字幕压制的完整参数。
type JdVideoMuxOptions struct {
	RawVideoPath      string
	AudioMode         string // voiceover | ambient_bgm
	TTSAudioBytes     []byte
	TTSFormat         string
	TTSDurationMs     int64
	Cues              []aigateway.SubtitleCue
	WebVTT            string
	OverlayBadges     []string
	BgmTrackPath      string
	OutVideoPath      string
	OutVttPath        string
	TargetDurationSec float64 // 默认收束在 14.0～15.0s 甜区
}

// JdVideoMuxResult 记录合成后 MP4 的实测元数据。
type JdVideoMuxResult struct {
	DurationSec int    `json:"durationSec"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	FileSize    int64  `json:"fileSize"`
	VttPath     string `json:"vttPath,omitempty"`
}

func resolveMediaBin(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil && strings.TrimSpace(p) != "" {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", name),
		"/opt/homebrew/bin/" + name,
		"/usr/local/bin/" + name,
		"/usr/bin/" + name,
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("未找到系统媒体工具 %s，请确认已安装 ffmpeg/ffprobe", name)
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Duration  string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
}

func probeVideoMetadata(ctx context.Context, videoPath string) (*ffprobeOutput, error) {
	ffprobeBin, err := resolveMediaBin("ffprobe")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, ffprobeBin, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", videoPath)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe 探测视频失败: %w", err)
	}
	var parsed ffprobeOutput
	if jErr := json.Unmarshal(out, &parsed); jErr != nil {
		return nil, fmt.Errorf("ffprobe 输出解析失败: %w", jErr)
	}
	return &parsed, nil
}

// inspectRawVideoQA 执行流媒体硬探针校验：时长 >= 12.0s、9:16 竖屏、非全黑、非静态假视频，并提取清晰封面帧。
func inspectRawVideoQA(ctx context.Context, mp4Path, coverOutPath string) (*VideoQAResult, error) {
	ffmpegBin, err := resolveMediaBin("ffmpeg")
	if err != nil {
		return nil, err
	}
	meta, err := probeVideoMetadata(ctx, mp4Path)
	if err != nil {
		return nil, err
	}

	var vw, vh int
	var hasVideo, hasAudio bool
	var dur float64
	if d, pErr := strconv.ParseFloat(strings.TrimSpace(meta.Format.Duration), 64); pErr == nil {
		dur = d
	}
	for _, s := range meta.Streams {
		switch s.CodecType {
		case "video":
			hasVideo = true
			if s.Width > 0 && s.Height > 0 {
				vw, vh = s.Width, s.Height
			}
			if dur <= 0 {
				if d, pErr := strconv.ParseFloat(strings.TrimSpace(s.Duration), 64); pErr == nil {
					dur = d
				}
			}
		case "audio":
			hasAudio = true
		}
	}
	if !hasVideo || vw <= 0 || vh <= 0 {
		return nil, errors.New("成片缺少有效视频轨")
	}
	if dur < 12.0 {
		return nil, fmt.Errorf("生成视频时长 %.2fs 低于 12 秒准入门槛", dur)
	}
	if vh <= vw {
		return nil, fmt.Errorf("生成视频分辨率 %dx%d 非 9:16 竖版比例", vw, vh)
	}

	tmpDir, err := os.MkdirTemp("", "jd-video-qa-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	sampleTimes := []float64{
		math.Min(1.0, dur*0.15),
		math.Min(7.0, dur*0.50),
		math.Max(1.5, dur-1.0),
	}
	frames := make([]image.Image, 0, len(sampleTimes))
	minLuma := 255.0

	for idx, ts := range sampleTimes {
		framePath := filepath.Join(tmpDir, fmt.Sprintf("frame_%d.jpg", idx))
		cmd := exec.CommandContext(ctx, ffmpegBin, "-y", "-ss", fmt.Sprintf("%.2f", ts), "-i", mp4Path, "-vframes", "1", "-q:v", "2", framePath)
		if runErr := cmd.Run(); runErr != nil {
			return nil, fmt.Errorf("抽帧 QA 失败 (t=%.2fs): %w", ts, runErr)
		}
		if idx == 0 && strings.TrimSpace(coverOutPath) != "" {
			if rawCover, rErr := os.ReadFile(framePath); rErr == nil && len(rawCover) > 0 {
				_ = os.MkdirAll(filepath.Dir(coverOutPath), 0o755)
				_ = os.WriteFile(coverOutPath, rawCover, 0o644)
			}
		}
		rawBytes, rErr := os.ReadFile(framePath)
		if rErr != nil {
			continue
		}
		img, _, dErr := image.Decode(bytes.NewReader(rawBytes))
		if dErr != nil {
			continue
		}
		luma := meanImageLuma(img)
		if luma < minLuma {
			minLuma = luma
		}
		frames = append(frames, img)
	}

	if len(frames) == 0 {
		return nil, errors.New("无法解码成片抽样帧")
	}
	if minLuma < 8.0 {
		return nil, fmt.Errorf("检测到黑场坏片（最小帧亮度 %.1f < 8.0）", minLuma)
	}

	var maxMAD float64
	for i := 0; i < len(frames); i++ {
		for j := i + 1; j < len(frames); j++ {
			mad := framePairMAD(frames[i], frames[j])
			if mad > maxMAD {
				maxMAD = mad
			}
		}
	}
	if len(frames) >= 2 && maxMAD < 1.0 {
		return nil, fmt.Errorf("检测到静止假视频（三帧间平均像素差 %.2f < 1.0）", maxMAD)
	}

	return &VideoQAResult{
		DurationSec: dur,
		Width:       vw,
		Height:      vh,
		HasAudio:    hasAudio,
		MinLuma:     minLuma,
		MaxFrameMAD: maxMAD,
	}, nil
}

func meanImageLuma(img image.Image) float64 {
	b := img.Bounds()
	stepX := max(1, b.Dx()/48)
	stepY := max(1, b.Dy()/64)
	var sum float64
	var cnt int
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			yVal := 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
			sum += yVal
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

func framePairMAD(a, b image.Image) float64 {
	ba, bb := a.Bounds(), b.Bounds()
	w := min(ba.Dx(), bb.Dx())
	h := min(ba.Dy(), bb.Dy())
	if w <= 0 || h <= 0 {
		return 0
	}
	stepX := max(1, w/48)
	stepY := max(1, h/64)
	var diff float64
	var cnt int
	for y := 0; y < h; y += stepY {
		for x := 0; x < w; x += stepX {
			ra, ga, bla, _ := a.At(ba.Min.X+x, ba.Min.Y+y).RGBA()
			rb, gb, blb, _ := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			da := math.Abs(float64(ra>>8) - float64(rb>>8))
			dg := math.Abs(float64(ga>>8) - float64(gb>>8))
			db := math.Abs(float64(bla>>8) - float64(blb>>8))
			diff += (da + dg + db) / 3.0
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return diff / float64(cnt)
}

// ensureDefaultJdVideoBgmTracks 在本地缓存生成 3 首零版权轻快立体声纯音乐（WAV，0.0秒立即进歌），避免依赖外部曲库文件。
func ensureDefaultJdVideoBgmTracks(dataDir string) ([]string, error) {
	bgmDir := filepath.Join(dataDir, "jd_video_bgm")
	if err := os.MkdirAll(bgmDir, 0o755); err != nil {
		return nil, err
	}
	type trackSpec struct {
		filename string
		chords   [][]float64
		bpm      float64
	}
	specs := []trackSpec{
		{
			filename: "bgm_bright_sport.wav",
			bpm:      108,
			chords: [][]float64{
				{261.63, 329.63, 392.00, 493.88}, // Cmaj7
				{220.00, 261.63, 329.63, 392.00}, // Am7
				{174.61, 220.00, 261.63, 349.23}, // Fmaj7
				{196.00, 246.94, 293.66, 392.00}, // G6
			},
		},
		{
			filename: "bgm_warm_city.wav",
			bpm:      96,
			chords: [][]float64{
				{293.66, 349.23, 440.00, 523.25}, // Dm7
				{196.00, 246.94, 293.66, 349.23}, // G7
				{261.63, 329.63, 392.00, 493.88}, // Cmaj7
				{220.00, 261.63, 329.63, 440.00}, // Am9
			},
		},
		{
			filename: "bgm_fresh_outdoor.wav",
			bpm:      102,
			chords: [][]float64{
				{196.00, 246.94, 293.66, 392.00}, // G
				{164.81, 196.00, 246.94, 293.66}, // Em7
				{261.63, 329.63, 392.00, 493.88}, // Cmaj7
				{293.66, 369.99, 440.00, 523.25}, // D7
			},
		},
	}

	paths := make([]string, 0, len(specs))
	for _, sp := range specs {
		p := filepath.Join(bgmDir, sp.filename)
		if st, err := os.Stat(p); err != nil || st.Size() < 1024 {
			if wErr := writeWarmChordGrooveWAV(p, 16.0, sp.bpm, sp.chords); wErr != nil {
				return nil, wErr
			}
		}
		paths = append(paths, p)
	}
	return paths, nil
}

func writeWarmChordGrooveWAV(outPath string, durationSec, bpm float64, chords [][]float64) error {
	const sampleRate = 24000
	const channels = 2
	totalFrames := int(durationSec * sampleRate)
	beatSec := 60.0 / bpm
	barSec := beatSec * 2.0

	pcm := make([]byte, totalFrames*channels*2)
	for i := 0; i < totalFrames; i++ {
		t := float64(i) / sampleRate
		chordIdx := int(t/barSec) % len(chords)
		chord := chords[chordIdx]

		// 柔和和弦垫音 + 轻快八分音符拨弦，0.0 秒立即平滑进入无静音前奏
		var pad float64
		for _, f := range chord {
			pad += math.Sin(2*math.Pi*f*t) * 0.10
		}
		beatPos := math.Mod(t, beatSec*0.5)
		env := math.Exp(-beatPos * 7.5)
		arpFreq := chord[int(t/(beatSec*0.5))%len(chord)] * 2.0
		pluck := math.Sin(2*math.Pi*arpFreq*t) * env * 0.11

		fadeIn := 1.0
		if t < 0.08 {
			fadeIn = t / 0.08
		}
		fadeOut := 1.0
		if t > durationSec-0.4 {
			fadeOut = math.Max(0, (durationSec-t)/0.4)
		}
		l := (pad + pluck*0.95) * fadeIn * fadeOut
		r := (pad + pluck*1.05) * fadeIn * fadeOut

		clampSample := func(v float64) int16 {
			if v > 0.92 {
				v = 0.92
			} else if v < -0.92 {
				v = -0.92
			}
			return int16(v * 32767)
		}
		offset := i * 4
		binary.LittleEndian.PutUint16(pcm[offset:], uint16(clampSample(l)))
		binary.LittleEndian.PutUint16(pcm[offset+2:], uint16(clampSample(r)))
	}

	var hdr bytes.Buffer
	dataSize := uint32(len(pcm))
	hdr.WriteString("RIFF")
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(36+dataSize))
	hdr.WriteString("WAVE")
	hdr.WriteString("fmt ")
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(16))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(channels))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(sampleRate*channels*2))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(channels*2))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(16))
	hdr.WriteString("data")
	_ = binary.Write(&hdr, binary.LittleEndian, dataSize)

	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(hdr.Bytes()); err != nil {
		return err
	}
	_, err = f.Write(pcm)
	return err
}

func pickBgmTrackPath(dataDir string, slotIndex int) (string, error) {
	tracks, err := ensureDefaultJdVideoBgmTracks(dataDir)
	if err != nil || len(tracks) == 0 {
		return "", err
	}
	if slotIndex < 1 {
		slotIndex = 1
	}
	return tracks[(slotIndex-1)%len(tracks)], nil
}

func resolveAssChineseFontName() string {
	candidates := []struct {
		path string
		name string
	}{
		{"/System/Library/Fonts/PingFang.ttc", "PingFang SC"},
		{"/System/Library/Fonts/Hiragino Sans GB.ttc", "Hiragino Sans GB"},
		{"/System/Library/Fonts/STHeiti Medium.ttc", "STHeiti"},
		{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "Noto Sans CJK SC"},
	}
	for _, c := range candidates {
		if _, err := os.Stat(c.path); err == nil {
			return c.name
		}
	}
	return "Sans"
}

func formatAssTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	cs := (ms % 1000) / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func escapeAssText(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "{", "｛")
	s = strings.ReplaceAll(s, "}", "｝")
	s = strings.ReplaceAll(s, "\n", "\\N")
	return strings.TrimSpace(s)
}

// buildJdVideoAssSubtitles 生成避开京东底部 20% 小黄车及右侧栏的安全区 ASS 字幕（Y≈1440px 居中）。
func buildJdVideoAssSubtitles(cues []aigateway.SubtitleCue, badges []string, totalDurSec float64, audioMode string) string {
	fontName := resolveAssChineseFontName()
	var sb strings.Builder
	sb.WriteString("[Script Info]\n")
	sb.WriteString("ScriptType: v4.00+\n")
	sb.WriteString("PlayResX: 1080\n")
	sb.WriteString("PlayResY: 1920\n")
	sb.WriteString("WrapStyle: 2\n")
	sb.WriteString("ScaledBorderAndShadow: yes\n\n")
	sb.WriteString("[V4+ Styles]\n")
	sb.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	// MarginV=480 => 字幕基线位于 Y=1440px，稳稳处于底部 380px 小黄车遮挡区上方
	sb.WriteString(fmt.Sprintf("Style: VoiceSub,%s,52,&H00FFFFFF,&H000000FF,&H00121212,&H66000000,-1,0,0,0,100,100,1,0,1,3.5,1.5,2,70,150,480,1\n", fontName))
	// 顶部安全区卖点标签
	sb.WriteString(fmt.Sprintf("Style: TopBadge,%s,40,&H00FFFFFF,&H000000FF,&H001A1A1A,&H99101010,-1,0,0,0,100,100,1,0,3,10,0,8,70,150,210,1\n\n", fontName))
	sb.WriteString("[Events]\n")
	sb.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	totalMs := int64(totalDurSec * 1000)
	if audioMode == "voiceover" {
		for _, c := range cues {
			txt := escapeAssText(c.Text)
			if txt == "" {
				continue
			}
			ed := c.EndMs
			if ed > totalMs-80 {
				ed = totalMs - 80
			}
			if ed <= c.StartMs {
				continue
			}
			sb.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,VoiceSub,,0,0,0,,%s\n",
				formatAssTimestamp(c.StartMs), formatAssTimestamp(ed), txt))
		}
		if len(badges) > 0 && strings.TrimSpace(badges[0]) != "" {
			topEnd := min(int64(3400), totalMs-500)
			if topEnd > 300 {
				sb.WriteString(fmt.Sprintf("Dialogue: 1,%s,%s,TopBadge,,0,0,0,,%s\n",
					formatAssTimestamp(200), formatAssTimestamp(topEnd), escapeAssText(badges[0])))
			}
		}
	} else {
		// 无口播模式：安全区轮播 2~3 条极简卖点花字
		cleanBadges := make([]string, 0, len(badges))
		for _, b := range badges {
			if t := escapeAssText(b); t != "" {
				cleanBadges = append(cleanBadges, t)
			}
		}
		if len(cleanBadges) > 0 && totalMs > 1200 {
			usable := totalMs - 600
			step := usable / int64(len(cleanBadges))
			for i, t := range cleanBadges {
				st := 300 + int64(i)*step
				ed := st + step - 120
				if ed > totalMs-200 {
					ed = totalMs - 200
				}
				if ed > st {
					sb.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,VoiceSub,,0,0,0,,%s\n",
						formatAssTimestamp(st), formatAssTimestamp(ed), t))
				}
			}
		}
	}
	return sb.String()
}

// muxJdSeedVideo 使用 FFmpeg 将原始 MAGI-2 净片、TTS 干声 / BGM 与安全区 ASS 字幕合成为 14～15s 1080×1920 MP4。
func muxJdSeedVideo(ctx context.Context, opts JdVideoMuxOptions) (*JdVideoMuxResult, error) {
	ffmpegBin, err := resolveMediaBin("ffmpeg")
	if err != nil {
		return nil, err
	}
	meta, err := probeVideoMetadata(ctx, opts.RawVideoPath)
	if err != nil {
		return nil, err
	}
	var rawDur float64
	if d, pErr := strconv.ParseFloat(strings.TrimSpace(meta.Format.Duration), 64); pErr == nil {
		rawDur = d
	}
	var hasRawAudio bool
	for _, s := range meta.Streams {
		if s.CodecType == "audio" {
			hasRawAudio = true
		}
		if rawDur <= 0 && s.CodecType == "video" {
			if d, pErr := strconv.ParseFloat(strings.TrimSpace(s.Duration), 64); pErr == nil {
				rawDur = d
			}
		}
	}
	if rawDur <= 0 {
		rawDur = 15.0
	}

	targetDur := opts.TargetDurationSec
	if targetDur <= 0 {
		targetDur = rawDur
	}
	// 控制成片稳定落在 14.0～15.0s 甜区（若源片略短于 14s，则保持源片长度不强行黑屏拉长）
	if rawDur >= 14.0 {
		if targetDur < 14.0 {
			targetDur = 14.0
		}
		if targetDur > rawDur {
			targetDur = rawDur
		}
		if targetDur > 15.0 {
			targetDur = 15.0
		}
	} else {
		targetDur = rawDur
	}
	if opts.AudioMode == "voiceover" && opts.TTSDurationMs > 0 {
		voEndSec := float64(opts.TTSDurationMs)/1000.0 + 0.45
		if voEndSec > targetDur && voEndSec <= rawDur {
			targetDur = math.Min(15.0, voEndSec)
		}
	}

	// 超长口播防 15s 硬截断安全网：若配音总长仍超出成片有效区间，等比温和加速口播音轨与字幕时间轴
	ttsTempo := 1.0
	effectiveCues := opts.Cues
	effectiveWebVTT := opts.WebVTT
	if opts.AudioMode == "voiceover" && opts.TTSDurationMs > 0 {
		voSec := float64(opts.TTSDurationMs) / 1000.0
		safeMaxAudio := math.Max(1.0, targetDur-0.20)
		if voSec > safeMaxAudio {
			ttsTempo = voSec / safeMaxAudio
			if ttsTempo < 1.01 {
				ttsTempo = 1.01
			}
			if ttsTempo > 1.45 {
				ttsTempo = 1.45
			}
			if len(opts.Cues) > 0 {
				scaled := make([]aigateway.SubtitleCue, len(opts.Cues))
				for i, c := range opts.Cues {
					scaled[i] = aigateway.SubtitleCue{
						StartMs: int64(math.Round(float64(c.StartMs) / ttsTempo)),
						EndMs:   int64(math.Round(float64(c.EndMs) / ttsTempo)),
						Text:    c.Text,
					}
					if scaled[i].EndMs <= scaled[i].StartMs {
						scaled[i].EndMs = scaled[i].StartMs + 150
					}
				}
				effectiveCues = scaled
				effectiveWebVTT = buildScaledWebVTT(scaled)
			}
		}
	}

	tmpDir, err := os.MkdirTemp("", "jd-video-mux-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	assContent := buildJdVideoAssSubtitles(effectiveCues, opts.OverlayBadges, targetDur, opts.AudioMode)
	assPath := filepath.Join(tmpDir, "subtitles.ass")
	if wErr := os.WriteFile(assPath, []byte(assContent), 0o644); wErr != nil {
		return nil, wErr
	}
	escapedAss := strings.ReplaceAll(assPath, "\\", "/")
	escapedAss = strings.ReplaceAll(escapedAss, ":", "\\:")

	vf := fmt.Sprintf("scale=1080:1920:force_original_aspect_ratio=decrease,pad=1080:1920:(ow-iw)/2:(oh-ih)/2,setsar=1,ass='%s'", escapedAss)

	args := []string{"-y", "-i", opts.RawVideoPath}
	inputIdx := 1
	ttsIdx := -1
	bgmIdx := -1

	if opts.AudioMode == "voiceover" && len(opts.TTSAudioBytes) > 0 {
		ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(opts.TTSFormat)), ".")
		if ext == "" {
			ext = "mp3"
		}
		ttsPath := filepath.Join(tmpDir, "voiceover."+ext)
		if wErr := os.WriteFile(ttsPath, opts.TTSAudioBytes, 0o644); wErr != nil {
			return nil, wErr
		}
		args = append(args, "-i", ttsPath)
		ttsIdx = inputIdx
		inputIdx++
	}
	if strings.TrimSpace(opts.BgmTrackPath) != "" {
		if _, sErr := os.Stat(opts.BgmTrackPath); sErr == nil {
			args = append(args, "-stream_loop", "-1", "-i", opts.BgmTrackPath)
			bgmIdx = inputIdx
			inputIdx++
		}
	}

	durStr := fmt.Sprintf("%.2f", targetDur)
	fadeStart := fmt.Sprintf("%.2f", math.Max(0.2, targetDur-0.45))
	var filterParts []string
	var audioMap string

	ttsFilterPrefix := ""
	if ttsTempo > 1.005 {
		ttsFilterPrefix = fmt.Sprintf("atempo=%.4f,", ttsTempo)
	}

	switch {
	case ttsIdx > 0 && bgmIdx > 0:
		// 有口播模式：TTS(0dB) + BGM(闪避压低) + 原生环境声(-18dB)
		filterParts = append(filterParts,
			fmt.Sprintf("[%d:a]%saresample=44100,apad,atrim=0:%s,asetpts=PTS-STARTPTS,volume=1.08[vo_raw]", ttsIdx, ttsFilterPrefix, durStr),
			"[vo_raw]asplit=2[vo_sc][vo_mix]",
			fmt.Sprintf("[%d:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.22[bg_raw]", bgmIdx, durStr),
			"[bg_raw][vo_sc]sidechaincompress=threshold=0.025:ratio=4:attack=25:release=320[bg_duck]",
		)
		if hasRawAudio {
			filterParts = append(filterParts,
				fmt.Sprintf("[0:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.14[amb]", durStr),
				"[vo_mix][bg_duck][amb]amix=inputs=3:duration=first:normalize=0,afade=t=out:st="+fadeStart+":d=0.45[aout]",
			)
		} else {
			filterParts = append(filterParts,
				"[vo_mix][bg_duck]amix=inputs=2:duration=first:normalize=0,afade=t=out:st="+fadeStart+":d=0.45[aout]",
			)
		}
		audioMap = "[aout]"
	case ttsIdx > 0:
		if hasRawAudio {
			filterParts = append(filterParts,
				fmt.Sprintf("[%d:a]%saresample=44100,apad,atrim=0:%s,asetpts=PTS-STARTPTS,volume=1.08[vo]", ttsIdx, ttsFilterPrefix, durStr),
				fmt.Sprintf("[0:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.18[amb]", durStr),
				"[vo][amb]amix=inputs=2:duration=first:normalize=0,afade=t=out:st="+fadeStart+":d=0.45[aout]",
			)
		} else {
			filterParts = append(filterParts,
				fmt.Sprintf("[%d:a]%saresample=44100,apad,atrim=0:%s,asetpts=PTS-STARTPTS,afade=t=out:st=%s:d=0.45[aout]", ttsIdx, ttsFilterPrefix, durStr, fadeStart),
			)
		}
		audioMap = "[aout]"
	case bgmIdx > 0:
		// 无口播模式：保留 MAGI-2 物理同期声 + 0.0秒直进纯音乐
		if hasRawAudio {
			filterParts = append(filterParts,
				fmt.Sprintf("[0:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.55[amb]", durStr),
				fmt.Sprintf("[%d:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.35[bg]", bgmIdx, durStr),
				"[amb][bg]amix=inputs=2:duration=first:normalize=0,afade=t=out:st="+fadeStart+":d=0.45[aout]",
			)
		} else {
			filterParts = append(filterParts,
				fmt.Sprintf("[%d:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,volume=0.42,afade=t=out:st=%s:d=0.45[aout]", bgmIdx, durStr, fadeStart),
			)
		}
		audioMap = "[aout]"
	default:
		if hasRawAudio {
			filterParts = append(filterParts, fmt.Sprintf("[0:a]aresample=44100,atrim=0:%s,asetpts=PTS-STARTPTS,afade=t=out:st=%s:d=0.45[aout]", durStr, fadeStart))
			audioMap = "[aout]"
		}
	}

	if err := os.MkdirAll(filepath.Dir(opts.OutVideoPath), 0o755); err != nil {
		return nil, err
	}
	filterParts = append(filterParts, fmt.Sprintf("[0:v:0]%s[vout]", vf))
	args = append(args, "-filter_complex", strings.Join(filterParts, ";"), "-map", "[vout]")
	if audioMap != "" {
		args = append(args, "-map", audioMap)
	}
	args = append(args,
		"-t", durStr,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		opts.OutVideoPath,
	)

	muxCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(muxCtx, ffmpegBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		return nil, fmt.Errorf("FFmpeg 合成视频失败: %v (%s)", runErr, truncateMuxLog(stderr.String(), 400))
	}

	var savedVtt string
	if strings.TrimSpace(opts.OutVttPath) != "" && strings.TrimSpace(effectiveWebVTT) != "" {
		_ = os.MkdirAll(filepath.Dir(opts.OutVttPath), 0o755)
		if wErr := os.WriteFile(opts.OutVttPath, []byte(effectiveWebVTT), 0o644); wErr == nil {
			savedVtt = opts.OutVttPath
		}
	}

	outMeta, pErr := probeVideoMetadata(ctx, opts.OutVideoPath)
	outStat, _ := os.Stat(opts.OutVideoPath)
	res := &JdVideoMuxResult{
		DurationSec: int(math.Round(targetDur)),
		Width:       1080,
		Height:      1920,
		VttPath:     savedVtt,
	}
	if outStat != nil {
		res.FileSize = outStat.Size()
	}
	if pErr == nil && outMeta != nil {
		if d, dErr := strconv.ParseFloat(strings.TrimSpace(outMeta.Format.Duration), 64); dErr == nil && d > 0 {
			res.DurationSec = int(math.Round(d))
		}
		for _, s := range outMeta.Streams {
			if s.CodecType == "video" && s.Width > 0 && s.Height > 0 {
				res.Width = s.Width
				res.Height = s.Height
				break
			}
		}
	}
	return res, nil
}

func truncateMuxLog(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[len(s)-maxLen:]
}

func buildScaledWebVTT(cues []aigateway.SubtitleCue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	formatVttTime := func(ms int64) string {
		if ms < 0 {
			ms = 0
		}
		h := ms / 3600000
		m := (ms % 3600000) / 60000
		s := (ms % 60000) / 1000
		rem := ms % 1000
		return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
	}
	for idx, c := range cues {
		txt := strings.TrimSpace(c.Text)
		if txt == "" {
			continue
		}
		b.WriteString(fmt.Sprintf("%d\n%s --> %s\n%s\n\n", idx+1, formatVttTime(c.StartMs), formatVttTime(c.EndMs), txt))
	}
	return b.String()
}
