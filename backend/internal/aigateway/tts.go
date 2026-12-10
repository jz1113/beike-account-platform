package aigateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// TTSInvokeRequest 统一定义双引擎（Comfly/MiniMax T2A v2 + 火山豆包 Seed-TTS 2.0）语音合成入参。
type TTSInvokeRequest struct {
	VoicePoolID     string   `json:"voicePoolId"`
	Text            string   `json:"text"`
	Segments        []string `json:"segments,omitempty"`
	Gender          string   `json:"gender,omitempty"`
	AgeGroup        string   `json:"ageGroup,omitempty"`
	SkuID           string   `json:"skuId,omitempty"`
	SlotIndex       int      `json:"slotIndex,omitempty"`
	UsedVoiceIDs    []string `json:"usedVoiceIds,omitempty"`
	Speed           float64  `json:"speed,omitempty"`
	Format          string   `json:"format,omitempty"`
	PreferredEngine string   `json:"preferredEngine,omitempty"` // minimax | doubao | ""
}

// SubtitleCue 表示单条屏幕口播字幕的毫秒时间轴区间。
type SubtitleCue struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
}

// TTSInvokeResult 返回合成后的音频字节、时长及标准化字幕轨。
type TTSInvokeResult struct {
	AudioBytes      []byte        `json:"-"`
	Format          string        `json:"format"`
	DurationMs      int64         `json:"durationMs"`
	Cues            []SubtitleCue `json:"cues"`
	WebVTT          string        `json:"webVtt"`
	EngineUsed      string        `json:"engineUsed"` // minimax | doubao
	ModelUsed       string        `json:"modelUsed"`
	VoicePoolID     string        `json:"voicePoolId"`
	VoiceName       string        `json:"voiceName"`
	ProviderVoiceID string        `json:"providerVoiceId"`
	SiteID          int64         `json:"siteId"`
	SiteName        string        `json:"siteName"`
}

// SynthesizeJdSpeech 按 14 人混编音色池调用 MiniMax 2.8（Comfly/官方）或火山豆包 Seed-TTS 2.0，单边不可用时自动无缝热备回退。
func SynthesizeJdSpeech(ctx context.Context, st *store.Store, req TTSInvokeRequest) (*TTSInvokeResult, error) {
	if st == nil {
		return nil, errors.New("数据库未初始化，无法读取 TTS 渠道")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" && len(req.Segments) > 0 {
		text = strings.Join(req.Segments, "。")
	}
	if text == "" {
		return nil, errors.New("口播文本不能为空")
	}

	persona := SelectJdVideoVoice(req.Gender, req.AgeGroup, req.SkuID, req.SlotIndex, req.UsedVoiceIDs, req.VoicePoolID)
	speed := req.Speed
	if speed <= 0 {
		speed = persona.DefaultSpeed
	}
	if speed <= 0 {
		speed = 1.0
	}
	if speed < 0.7 {
		speed = 0.7
	}
	if speed > 1.35 {
		speed = 1.35
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "mp3"
	}

	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		return nil, err
	}

	firstEngine := strings.ToLower(strings.TrimSpace(req.PreferredEngine))
	if firstEngine == "" {
		firstEngine = persona.PreferredEngine
	}
	var order []string
	if firstEngine == "doubao" {
		order = []string{"doubao", "minimax"}
	} else {
		order = []string{"minimax", "doubao"}
	}

	var lastErr error
	for _, engine := range order {
		switch engine {
		case "doubao":
			res, err := invokeDoubaoTTS(ctx, sites, persona, text, req.Segments, speed, format)
			if err == nil && res != nil && len(res.AudioBytes) > 0 {
				return res, nil
			}
			if err != nil {
				lastErr = err
			}
		case "minimax":
			res, err := invokeMiniMaxTTS(ctx, sites, persona, text, req.Segments, speed, format)
			if err == nil && res != nil && len(res.AudioBytes) > 0 {
				return res, nil
			}
			if err != nil {
				lastErr = err
			}
		}
	}
	if lastErr == nil {
		lastErr = errors.New("未找到可用的 MiniMax（Comfly）或火山豆包语音合成站点")
	}
	return nil, lastErr
}

func findMiniMaxTTSSites(sites []model.AiProviderSite) []model.AiProviderSite {
	var comflySites, officialSites, relaySites []model.AiProviderSite
	for _, s := range sites {
		if !s.Enabled || strings.TrimSpace(s.APIKey) == "" {
			continue
		}
		proto := ResolveProtocol(s)
		switch {
		case isComflyHost(s.BaseURL):
			comflySites = append(comflySites, s)
		case proto == "minimax_cn":
			officialSites = append(officialSites, s)
		case proto == "openai_relay" && (s.AllowAnyModel || siteSupportsExplicitModel(s, "speech-2.8-hd", []string{"speech-2.6-hd", "speech-02-hd"})):
			relaySites = append(relaySites, s)
		}
	}
	out := make([]model.AiProviderSite, 0, len(comflySites)+len(officialSites)+len(relaySites))
	out = append(out, comflySites...)
	out = append(out, officialSites...)
	out = append(out, relaySites...)
	return out
}

func invokeMiniMaxTTS(ctx context.Context, sites []model.AiProviderSite, persona JdVoicePersona, text string, segments []string, speed float64, format string) (*TTSInvokeResult, error) {
	candidates := findMiniMaxTTSSites(sites)
	if len(candidates) == 0 {
		return nil, errors.New("未配置已启用的 Comfly 或 MiniMax 语音合成站点")
	}
	voiceID := strings.TrimSpace(persona.MiniMaxVoiceID)
	if voiceID == "" {
		voiceID = "female-chengshu-jingpin"
	}

	var errs []string
	for _, site := range candidates {
		root := normalizeRootURL(site.BaseURL)
		var endpoints []string
		if isComflyHost(site.BaseURL) || ResolveProtocol(site) == "openai_relay" {
			endpoints = []string{root + "/minimax/v1/t2a_v2", root + "/minimaxi/v1/t2a_v2"}
		} else {
			endpoints = []string{root + "/v1/t2a_v2"}
		}

		for _, modelID := range []string{"speech-2.8-hd", "speech-2.6-hd", "speech-02-hd"} {
			modelRejected := false
			for _, ep := range endpoints {
				payload := map[string]any{
					"model":  modelID,
					"text":   text,
					"stream": false,
					"voice_setting": map[string]any{
						"voice_id": voiceID,
						"speed":    speed,
						"vol":      1.0,
						"pitch":    0,
					},
					"audio_setting": map[string]any{
						"sample_rate": 32000,
						"bitrate":     128000,
						"format":      format,
						"channel":     1,
					},
					"subtitle_enable": true,
					"output_format":   "hex",
				}
				status, raw, err := doHTTPJSON(ctx, http.MethodPost, ep, map[string]string{
					"Authorization": "Bearer " + strings.TrimSpace(site.APIKey),
				}, payload, 45*time.Second)
				if err != nil {
					errs = append(errs, fmt.Sprintf("%s %s 请求失败: %v", site.Name, ep, err))
					continue
				}
				if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
					errs = append(errs, fmt.Sprintf("%s %s HTTP %d", site.Name, ep, status))
					continue
				}
				var parsed map[string]any
				if json.Unmarshal(raw, &parsed) != nil {
					errs = append(errs, fmt.Sprintf("%s %s 非法 JSON (HTTP %d)", site.Name, ep, status))
					if status >= 400 {
						break
					}
					continue
				}
				if status >= 400 {
					msg := ExtractUpstreamError(parsed, raw, status)
					errs = append(errs, fmt.Sprintf("%s %s(%s): %s", site.Name, ep, modelID, msg))
					if isMiniMaxModelUnsupported(msg) {
						modelRejected = true
						break
					}
					continue
				}
				if baseResp, ok := parsed["base_resp"].(map[string]any); ok {
					if code := extractAnyInt64(baseResp, "status_code"); code != 0 {
						msg := firstNonEmptyString(baseResp, "status_msg")
						if msg == "" {
							msg = fmt.Sprintf("status_code=%d", code)
						}
						errs = append(errs, fmt.Sprintf("%s %s(%s): %s", site.Name, ep, modelID, msg))
						if isMiniMaxModelUnsupported(msg) {
							modelRejected = true
							break
						}
						continue
					}
				}

				dataNode, _ := parsed["data"].(map[string]any)
				if dataNode == nil {
					errs = append(errs, fmt.Sprintf("%s %s 缺少 data 字段", site.Name, ep))
					continue
				}
				audioField := firstNonEmptyString(dataNode, "audio", "audio_url")
				audioBytes, dlErr := resolveMiniMaxAudioBytes(ctx, audioField, site.BaseURL)
				if dlErr != nil || len(audioBytes) == 0 {
					errs = append(errs, fmt.Sprintf("%s %s 解码音频失败: %v", site.Name, ep, dlErr))
					continue
				}

				var durationMs int64
				if extra, ok := parsed["extra_info"].(map[string]any); ok {
					durationMs = extractAnyInt64(extra, "audio_length", "duration_ms")
				}
				upstreamCues := parseMiniMaxSubtitleNode(ctx, dataNode, site.BaseURL)
				if durationMs <= 0 && len(upstreamCues) > 0 {
					durationMs = upstreamCues[len(upstreamCues)-1].EndMs + 120
				}
				if durationMs <= 0 {
					durationMs = estimateSpeechDurationMs(text, speed)
				}

				cues, vtt := BuildNormalizedSubtitleCues(text, segments, upstreamCues, durationMs)
				return &TTSInvokeResult{
					AudioBytes:      audioBytes,
					Format:          format,
					DurationMs:      durationMs,
					Cues:            cues,
					WebVTT:          vtt,
					EngineUsed:      "minimax",
					ModelUsed:       modelID,
					VoicePoolID:     persona.ID,
					VoiceName:       persona.Name,
					ProviderVoiceID: voiceID,
					SiteID:          site.ID,
					SiteName:        site.Name,
				}, nil
			}
			if !modelRejected {
				break
			}
		}
	}
	if len(errs) == 0 {
		return nil, errors.New("MiniMax TTS 调用未命中可用端点")
	}
	return nil, errors.New(strings.Join(errs, "；"))
}

func isMiniMaxModelUnsupported(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	return strings.Contains(lower, "model") &&
		(strings.Contains(lower, "not support") || strings.Contains(lower, "not found") ||
			strings.Contains(lower, "invalid") || strings.Contains(lower, "不支持") || strings.Contains(lower, "不存在"))
}

func isSameOriginLoopbackURL(targetURL, siteBaseURL string) bool {
	tu, tErr := url.Parse(strings.TrimSpace(targetURL))
	su, sErr := url.Parse(strings.TrimSpace(siteBaseURL))
	if tErr != nil || sErr != nil || tu == nil || su == nil {
		return false
	}
	return sameOriginURL(tu, su) && isLoopbackHost(su.Hostname())
}

func resolveMiniMaxAudioBytes(ctx context.Context, audioField, siteBaseURL string) ([]byte, error) {
	v := strings.TrimSpace(audioField)
	if v == "" {
		return nil, errors.New("audio 字段为空")
	}
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		allowLoopback := isSameOriginLoopbackURL(v, siteBaseURL)
		if err := ValidateSafeExternalEndpoint(v, allowLoopback); err != nil {
			return nil, fmt.Errorf("音频下载地址未通过安全校验: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, v, nil)
		if err != nil {
			return nil, err
		}
		client := NewSafeExternalHTTPClient(30*time.Second, allowLoopback, true)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("下载音频 HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	}
	if rawHex, err := hex.DecodeString(v); err == nil && len(rawHex) > 0 {
		return rawHex, nil
	}
	if rawB64, err := base64.StdEncoding.DecodeString(v); err == nil && len(rawB64) > 0 {
		return rawB64, nil
	}
	return nil, errors.New("无法识别 hex/base64 音频载荷")
}

func parseMiniMaxSubtitleNode(ctx context.Context, dataNode map[string]any, siteBaseURL string) []SubtitleCue {
	if rawList, ok := dataNode["subtitles"].([]any); ok && len(rawList) > 0 {
		if cues := parseSubtitleArray(rawList); len(cues) > 0 {
			return cues
		}
	}
	subURL := firstNonEmptyString(dataNode, "subtitle_file")
	if strings.HasPrefix(subURL, "http://") || strings.HasPrefix(subURL, "https://") {
		allowLoopback := isSameOriginLoopbackURL(subURL, siteBaseURL)
		if ValidateSafeExternalEndpoint(subURL, allowLoopback) == nil {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
			if err == nil {
				client := NewSafeExternalHTTPClient(15*time.Second, allowLoopback, true)
				if resp, gErr := client.Do(req); gErr == nil {
					defer resp.Body.Close()
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
						var arr []any
						if json.Unmarshal(body, &arr) == nil {
							return parseSubtitleArray(arr)
						}
						var obj map[string]any
						if json.Unmarshal(body, &obj) == nil {
							if subArr, ok := obj["subtitles"].([]any); ok {
								return parseSubtitleArray(subArr)
							}
						}
					}
				}
			}
		}
	}
	return nil
}

func parseSubtitleArray(arr []any) []SubtitleCue {
	out := make([]SubtitleCue, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		txt := strings.TrimSpace(firstNonEmptyString(m, "text", "sentence", "word"))
		if txt == "" {
			continue
		}
		st := extractAnyInt64(m, "start_time", "time_begin", "begin_time", "start")
		ed := extractAnyInt64(m, "end_time", "time_end", "end")
		if ed > st {
			out = append(out, SubtitleCue{StartMs: st, EndMs: ed, Text: txt})
		}
	}
	return out
}

func parseVolcTTSCredentials(rawKey string) (appID, token, resourceID string) {
	trimmed := strings.TrimSpace(rawKey)
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var obj struct {
			AppID      string `json:"appid"`
			AppIDCamel string `json:"appId"`
			Token      string `json:"token"`
			AccessKey  string `json:"accessKey"`
			ResourceID string `json:"resource_id"`
		}
		if json.Unmarshal([]byte(trimmed), &obj) == nil {
			appID = firstStr(obj.AppID, obj.AppIDCamel)
			token = firstStr(obj.Token, obj.AccessKey)
			resourceID = strings.TrimSpace(obj.ResourceID)
		}
	}
	if appID == "" && strings.Contains(trimmed, ":") {
		parts := strings.SplitN(trimmed, ":", 2)
		appID = strings.TrimSpace(parts[0])
		token = strings.TrimSpace(parts[1])
	}
	if token == "" && trimmed != "" && !strings.Contains(trimmed, ":") {
		token = trimmed
	}
	if appID == "" {
		appID = strings.TrimSpace(os.Getenv("VOLC_TTS_APPID"))
	}
	if token == "" {
		token = firstStr(os.Getenv("VOLC_TTS_TOKEN"), os.Getenv("VOLC_TTS_API_KEY"))
	}
	if resourceID == "" {
		resourceID = firstStr(os.Getenv("VOLC_TTS_RESOURCE_ID"), "volc.service_type.10029")
	}
	return appID, token, resourceID
}

func firstStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func invokeDoubaoTTS(ctx context.Context, sites []model.AiProviderSite, persona JdVoicePersona, text string, segments []string, speed float64, format string) (*TTSInvokeResult, error) {
	var targetSite *model.AiProviderSite
	for i := range sites {
		s := &sites[i]
		if !s.Enabled || ResolveProtocol(*s) != "volc_tts" {
			continue
		}
		targetSite = s
		break
	}
	var rawKey, baseURL, siteName string
	var siteID int64
	if targetSite != nil {
		rawKey = targetSite.APIKey
		baseURL = targetSite.BaseURL
		siteID = targetSite.ID
		siteName = targetSite.Name
	} else if os.Getenv("VOLC_TTS_APPID") != "" && (os.Getenv("VOLC_TTS_TOKEN") != "" || os.Getenv("VOLC_TTS_API_KEY") != "") {
		baseURL = "https://openspeech.bytedance.com"
		siteName = "火山豆包语音 TTS（环境变量）"
	} else {
		return nil, errors.New("未启用火山豆包语音 TTS 站点且未配置 VOLC_TTS_APPID/VOLC_TTS_TOKEN")
	}

	appID, token, resourceID := parseVolcTTSCredentials(rawKey)
	if appID == "" || token == "" {
		return nil, errors.New("火山豆包 TTS 凭证需为 AppID:AccessToken 格式")
	}
	root := normalizeRootURL(baseURL)
	if root == "" {
		root = "https://openspeech.bytedance.com"
	}
	voiceType := strings.TrimSpace(persona.DoubaoVoiceType)
	if voiceType == "" {
		voiceType = "BV700_V2_streaming"
	}

	// 1. 优先尝试火山引擎官方 V3 单向流式 HTTP 端点（支持 Seed-TTS 2.0 与字级时间戳）
	v3Payload := map[string]any{
		"user": map[string]any{"uid": "beike-jd-video"},
		"req_params": map[string]any{
			"text":    text,
			"speaker": voiceType,
			"audio_params": map[string]any{
				"format":      format,
				"sample_rate": 24000,
				"speech_rate": int((speed - 1.0) * 100),
			},
			"additions": `{"enable_timestamp":true}`,
		},
	}
	v3URL := root + "/api/v3/tts/unidirectional"
	if audioBytes, v3Cues, durMs, v3Err := callVolcV3Unidirectional(ctx, v3URL, appID, token, resourceID, v3Payload); v3Err == nil && len(audioBytes) > 0 {
		if durMs <= 0 {
			durMs = estimateSpeechDurationMs(text, speed)
		}
		cues, vtt := BuildNormalizedSubtitleCues(text, segments, v3Cues, durMs)
		return &TTSInvokeResult{
			AudioBytes:      audioBytes,
			Format:          format,
			DurationMs:      durMs,
			Cues:            cues,
			WebVTT:          vtt,
			EngineUsed:      "doubao",
			ModelUsed:       "doubao-seed-tts-2.0",
			VoicePoolID:     persona.ID,
			VoiceName:       persona.Name,
			ProviderVoiceID: voiceType,
			SiteID:          siteID,
			SiteName:        siteName,
		}, nil
	}

	// 2. 回退火山引擎官方 V1 HTTP REST 接口 (/api/v1/tts)
	v1URL := root + "/api/v1/tts"
	v1Payload := map[string]any{
		"app": map[string]any{
			"appid":   appID,
			"token":   "access_token",
			"cluster": "volcano_tts",
		},
		"user": map[string]any{"uid": "beike-jd-video"},
		"audio": map[string]any{
			"voice_type":  voiceType,
			"encoding":    format,
			"speed_ratio": speed,
		},
		"request": map[string]any{
			"reqid":          NewTaskID("vtts"),
			"text":           text,
			"operation":      "query",
			"with_timestamp": 1,
		},
	}
	status, raw, err := doHTTPJSON(ctx, http.MethodPost, v1URL, map[string]string{
		"Authorization": "Bearer;" + token,
	}, v1Payload, 45*time.Second)
	if err != nil {
		return nil, fmt.Errorf("豆包 TTS 请求失败: %w", err)
	}
	var resp struct {
		Code     int    `json:"code"`
		Message  string `json:"message"`
		Data     string `json:"data"`
		Addition *struct {
			Duration string `json:"duration"`
			Frontend string `json:"frontend"`
		} `json:"addition"`
	}
	if status >= 400 || json.Unmarshal(raw, &resp) != nil {
		return nil, fmt.Errorf("豆包 TTS 返回 HTTP %d: %s", status, truncateString(string(raw), 240))
	}
	if resp.Code != 3000 && resp.Code != 0 {
		return nil, fmt.Errorf("豆包 TTS 错误 (%d): %s", resp.Code, resp.Message)
	}
	audioBytes, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(resp.Data))
	if decErr != nil || len(audioBytes) == 0 {
		return nil, errors.New("豆包 TTS Base64 音频解码失败")
	}
	var durMs int64
	var upstreamCues []SubtitleCue
	if resp.Addition != nil {
		if d, dErr := strconv.ParseInt(strings.TrimSpace(resp.Addition.Duration), 10, 64); dErr == nil && d > 0 {
			durMs = d
		}
		if strings.TrimSpace(resp.Addition.Frontend) != "" {
			upstreamCues = parseVolcFrontendTimestamps(resp.Addition.Frontend)
		}
	}
	if durMs <= 0 {
		durMs = estimateSpeechDurationMs(text, speed)
	}
	cues, vtt := BuildNormalizedSubtitleCues(text, segments, upstreamCues, durMs)
	return &TTSInvokeResult{
		AudioBytes:      audioBytes,
		Format:          format,
		DurationMs:      durMs,
		Cues:            cues,
		WebVTT:          vtt,
		EngineUsed:      "doubao",
		ModelUsed:       "doubao-seed-tts-2.0",
		VoicePoolID:     persona.ID,
		VoiceName:       persona.Name,
		ProviderVoiceID: voiceType,
		SiteID:          siteID,
		SiteName:        siteName,
	}, nil
}

func callVolcV3Unidirectional(ctx context.Context, endpoint, appID, token, resourceID string, payload any) ([]byte, []SubtitleCue, int64, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-App-Id", appID)
	req.Header.Set("X-Api-Access-Key", token)
	req.Header.Set("X-Api-Resource-Id", resourceID)

	client := &http.Client{Timeout: 45 * time.Second, Transport: sharedGatewayTransport}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var audioBuf bytes.Buffer
	var cues []SubtitleCue
	var maxEndMs int64
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 32<<20))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "data:")
		line = strings.TrimSpace(line)
		var chunk map[string]any
		if json.Unmarshal([]byte(line), &chunk) != nil {
			continue
		}
		if code := extractAnyInt64(chunk, "code"); code != 0 && code != 20000000 {
			return nil, nil, 0, fmt.Errorf("volc v3 error %d", code)
		}
		if b64 := firstNonEmptyString(chunk, "data"); b64 != "" {
			if dec, decErr := base64.StdEncoding.DecodeString(b64); decErr == nil {
				audioBuf.Write(dec)
			}
		}
		if sent, ok := chunk["sentence"].(map[string]any); ok {
			txt := firstNonEmptyString(sent, "text")
			st := extractSecOrMsToMs(sent, "start_time", "begin_time")
			ed := extractSecOrMsToMs(sent, "end_time")
			if txt != "" && ed > st {
				cues = append(cues, SubtitleCue{StartMs: st, EndMs: ed, Text: txt})
				if ed > maxEndMs {
					maxEndMs = ed
				}
			}
		}
	}
	if audioBuf.Len() == 0 {
		return nil, nil, 0, errors.New("volc v3 empty audio")
	}
	return audioBuf.Bytes(), cues, maxEndMs, nil
}

func parseVolcFrontendTimestamps(rawJSON string) []SubtitleCue {
	var parsed map[string]any
	if json.Unmarshal([]byte(rawJSON), &parsed) != nil {
		return nil
	}
	words, ok := parsed["words"].([]any)
	if !ok || len(words) == 0 {
		return nil
	}
	out := make([]SubtitleCue, 0, len(words))
	for _, w := range words {
		m, ok := w.(map[string]any)
		if !ok {
			continue
		}
		txt := firstNonEmptyString(m, "word", "text")
		st := extractSecOrMsToMs(m, "start_time", "start")
		ed := extractSecOrMsToMs(m, "end_time", "end")
		if txt != "" && ed > st {
			out = append(out, SubtitleCue{StartMs: st, EndMs: ed, Text: txt})
		}
	}
	return out
}

func extractSecOrMsToMs(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if raw, exists := m[k]; exists {
			switch v := raw.(type) {
			case float64:
				if v > 0 && v < 120 {
					return int64(v * 1000)
				}
				return int64(v)
			case int64:
				return v
			}
		}
	}
	return 0
}

func extractAnyInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if raw, exists := m[k]; exists {
			switch v := raw.(type) {
			case float64:
				return int64(v)
			case int64:
				return v
			case int:
				return int64(v)
			case string:
				if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func estimateSpeechDurationMs(text string, speed float64) int64 {
	n := 0
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			n++
		}
	}
	if n == 0 {
		n = utf8.RuneCountInString(text)
	}
	if speed <= 0 {
		speed = 1.0
	}
	ms := int64(float64(n) / (4.3 * speed) * 1000)
	if ms < 1800 {
		ms = 1800
	}
	return ms + 240
}

// BuildNormalizedSubtitleCues 将口播文本切分为每屏不超过 11 字的短字幕卡，并生成标准 WebVTT。
func BuildNormalizedSubtitleCues(fullText string, segments []string, upstreamCues []SubtitleCue, totalDurationMs int64) ([]SubtitleCue, string) {
	cards := splitVoiceoverToSubtitleCards(fullText, segments, 11)
	if len(cards) == 0 {
		return nil, "WEBVTT\n\n"
	}
	if totalDurationMs <= 0 {
		totalDurationMs = estimateSpeechDurationMs(fullText, 1.0)
	}

	cues := make([]SubtitleCue, 0, len(cards))
	// 若上游返回了与分段数一致且时间区间有效的字幕，则直接沿用其时间戳
	if len(upstreamCues) == len(cards) {
		valid := true
		for i, uc := range upstreamCues {
			if uc.EndMs <= uc.StartMs || (i > 0 && uc.StartMs < upstreamCues[i-1].StartMs) {
				valid = false
				break
			}
		}
		if valid {
			for i, card := range cards {
				cues = append(cues, SubtitleCue{
					StartMs: upstreamCues[i].StartMs,
					EndMs:   upstreamCues[i].EndMs,
					Text:    card,
				})
			}
			return cues, formatWebVTT(cues)
		}
	}

	// 兜底时间轴分布：首尾各留 120ms 气口，屏间留 120ms 停顿，按字数权重分配
	headMargin := int64(120)
	tailMargin := int64(120)
	if totalDurationMs <= headMargin+tailMargin+int64(len(cards)*250) {
		headMargin = 0
		tailMargin = 0
	}
	usable := totalDurationMs - headMargin - tailMargin
	gap := int64(120)
	totalGap := gap * int64(len(cards)-1)
	if totalGap >= usable/2 {
		gap = 40
		totalGap = gap * int64(len(cards)-1)
	}
	speechSpan := usable - totalGap
	totalRunes := 0
	weights := make([]int, len(cards))
	for i, c := range cards {
		w := utf8.RuneCountInString(c)
		if w < 2 {
			w = 2
		}
		weights[i] = w
		totalRunes += w
	}

	cursor := headMargin
	for i, c := range cards {
		dur := speechSpan * int64(weights[i]) / int64(totalRunes)
		if i == len(cards)-1 {
			dur = (totalDurationMs - tailMargin) - cursor
		}
		if dur < 350 {
			dur = 350
		}
		end := cursor + dur
		if end > totalDurationMs {
			end = totalDurationMs
		}
		cues = append(cues, SubtitleCue{
			StartMs: cursor,
			EndMs:   end,
			Text:    c,
		})
		cursor = end + gap
	}
	return cues, formatWebVTT(cues)
}

func splitVoiceoverToSubtitleCards(fullText string, segments []string, maxRunes int) []string {
	var sourceParts []string
	if len(segments) > 0 {
		sourceParts = segments
	} else {
		sourceParts = []string{fullText}
	}
	var cards []string
	for _, part := range sourceParts {
		clauses := strings.FieldsFunc(part, func(r rune) bool {
			return r == '，' || r == '。' || r == '！' || r == '？' || r == '；' || r == ',' || r == ';' || r == '\n'
		})
		for _, cl := range clauses {
			clean := strings.TrimSpace(strings.Trim(cl, "、：:\"“”'"))
			if clean == "" {
				continue
			}
			rs := []rune(clean)
			for len(rs) > maxRunes {
				cut := maxRunes
				if len(rs)-cut < 3 && len(rs) > 5 {
					cut = len(rs) / 2
				}
				cards = append(cards, string(rs[:cut]))
				rs = rs[cut:]
			}
			if len(rs) > 0 {
				cards = append(cards, string(rs))
			}
		}
	}
	return cards
}

func formatWebVTT(cues []SubtitleCue) string {
	var sb strings.Builder
	sb.WriteString("WEBVTT\n\n")
	for i, c := range cues {
		sb.WriteString(fmt.Sprintf("%d\n%s --> %s\n%s\n\n",
			i+1, formatVTTTimestamp(c.StartMs), formatVTTTimestamp(c.EndMs), c.Text))
	}
	return sb.String()
}

func formatVTTTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
}
