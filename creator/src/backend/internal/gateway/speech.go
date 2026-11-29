package gateway

import (
	"strconv"

	"beike.local/cloud/src/backend/internal/common/str"

	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
)

type SpeechRequest struct {
	Base             string
	APIKey           string
	EndpointOverride string
	Model            string
	Text             string
	Voice            string
	Format           string
	Speed            float64
	Volume           float64
}

type SpeechResult struct {
	Bytes       []byte
	ContentType string
	RemoteURL   string
	Usage       map[string]any
}

func SynthesizeSpeech(ctx context.Context, req SpeechRequest) (SpeechResult, error) {
	if strings.TrimSpace(req.APIKey) == "" || strings.TrimSpace(req.Base) == "" {
		return SpeechResult{}, errors.New("未配置音频网关")
	}
	if err := ctx.Err(); err != nil {
		return SpeechResult{}, &SpeechSubmissionError{Message: "音频提交前已取消"}
	}
	attempts := speechAttempts(req)
	if override := ResolveEndpointOverride(req.Base, req.EndpointOverride); override != "" && len(attempts) > 0 {
		custom := speechAttempt{Endpoint: override, Payload: attempts[0].Payload}
		attempts = append([]speechAttempt{custom}, attempts...)
	}
	for index, attempt := range attempts {
		status, raw, contentType, err := postSpeech(ctx, attempt.Endpoint, req.APIKey, attempt.Payload)
		if err != nil {
			return SpeechResult{}, &SpeechSubmissionError{Message: str.RedactCredential(err.Error(), req.APIKey), Unknown: true}
		}
		if status >= 200 && status < 300 {
			if len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{' {
				result, decodeErr := decodeSpeechJSON(bytes.TrimSpace(raw))
				if decodeErr != nil {
					return result, &SpeechSubmissionError{Message: decodeErr.Error(), Unknown: true}
				}
				return result, nil
			}
			if len(raw) == 0 {
				return SpeechResult{}, &SpeechSubmissionError{Message: "音频接口未返回音频数据", Unknown: true}
			}
			contentType = speechAudioType(raw, contentType, req.Format)
			if contentType == "" {
				return SpeechResult{}, &SpeechSubmissionError{Message: "音频接口未返回可识别的音频格式", Unknown: true}
			}
			return SpeechResult{Bytes: raw, ContentType: contentType}, nil
		}
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		usage := gatewaydomain.NormalizeUsage(data)
		// Only an explicit, unbilled unsupported endpoint permits a protocol fallback.
		if CanTryAnotherEndpoint(status) && usage == nil && index < len(attempts)-1 {
			continue
		}
		return SpeechResult{Usage: usage}, &SpeechSubmissionError{Message: str.RedactCredential(speechError(raw, status), req.APIKey), Unknown: status >= 500 || status == http.StatusRequestTimeout || usage != nil}
	}
	return SpeechResult{}, &SpeechSubmissionError{Message: "音频接口未返回音频数据", Unknown: true}
}

type SpeechSubmissionError struct {
	Message string
	Unknown bool
}

func (err *SpeechSubmissionError) Error() string { return err.Message }

func postSpeech(ctx context.Context, endpoint, apiKey string, payload any) (int, []byte, string, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+apiKey)
	response, err := ModelHTTP(ctx).Do(request)
	if err != nil {
		return 0, nil, "", errors.New("音频网关请求失败")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, (32<<20)+1))
	if len(raw) > 32<<20 {
		return response.StatusCode, nil, response.Header.Get("Content-Type"), errors.New("音频响应超过允许大小，提交结果待核对")
	}
	return response.StatusCode, raw, response.Header.Get("Content-Type"), err
}

func decodeSpeechJSON(raw []byte) (SpeechResult, error) {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return SpeechResult{}, errors.New("音频接口返回无法识别")
	}
	usage := gatewaydomain.NormalizeUsage(data)
	if nested, ok := data["data"].(map[string]any); ok {
		if result, ok := speechFromMap(nested); ok {
			result.Usage = usage
			return result, nil
		}
	}
	if result, ok := speechFromMap(data); ok {
		result.Usage = usage
		return result, nil
	}
	return SpeechResult{Usage: usage}, errors.New("音频接口未返回音频数据")
}

func speechFromMap(data map[string]any) (SpeechResult, bool) {
	for _, key := range []string{"url", "audio_url", "audioUrl"} {
		if value, ok := data[key].(string); ok && validSpeechURL(value) {
			return SpeechResult{RemoteURL: value, ContentType: "audio/mpeg"}, true
		}
	}
	for _, key := range []string{"audio", "audio_data", "data"} {
		value, ok := data[key].(string)
		if !ok || value == "" {
			continue
		}
		if validSpeechURL(value) {
			return SpeechResult{RemoteURL: value, ContentType: "audio/mpeg"}, true
		}
		if decoded, ok := decodeAudioPayload(value); ok {
			return SpeechResult{Bytes: decoded, ContentType: speechAudioType(decoded, "", "")}, true
		}
	}
	return SpeechResult{}, false
}

func validSpeechURL(value string) bool {
	u, err := url.ParseRequestURI(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(value, " \t\r\n")
}

// ISO base media headers are shared by video and audio. Check track handlers
// under moov/trak/mdia without scanning or decoding the potentially large mdat.
func speechMP4Tracks(data []byte, level int) (audio, video bool) {
	containers := [...]string{"moov", "trak", "mdia"}
	for len(data) >= 8 {
		size, header := uint64(binary.BigEndian.Uint32(data)), 8
		switch size {
		case 0:
			size = uint64(len(data))
		case 1:
			if len(data) < 16 {
				return false, false
			}
			size, header = binary.BigEndian.Uint64(data[8:16]), 16
		}
		if size < uint64(header) || size > uint64(len(data)) {
			return false, false
		}
		name, payload := string(data[4:8]), data[header:size]
		if level < len(containers) && name == containers[level] {
			a, v := speechMP4Tracks(payload, level+1)
			audio, video = audio || a, video || v
		} else if level == len(containers) && name == "hdlr" && len(payload) >= 12 {
			switch string(payload[8:12]) {
			case "soun":
				audio = true
			case "vide":
				video = true
			}
		}
		data = data[size:]
	}
	return audio, video
}

// Ogg begins with one identification page per logical stream. Container
// magic alone also describes Theora video, so check the stream codecs.
func speechOggAudio(data []byte) bool {
	audio := false
	for len(data) >= 27 && string(data[:4]) == "OggS" {
		if data[5]&2 == 0 {
			break
		}
		header := 27 + int(data[26])
		if len(data) < header {
			return false
		}
		bodySize := 0
		for _, size := range data[27:header] {
			bodySize += int(size)
		}
		if bodySize > len(data)-header {
			return false
		}
		packet := data[header : header+bodySize]
		switch {
		case bytes.HasPrefix(packet, []byte("OpusHead")), bytes.HasPrefix(packet, []byte("\x01vorbis")), bytes.HasPrefix(packet, []byte("Speex   ")), bytes.HasPrefix(packet, []byte("\x7fFLAC")), bytes.HasPrefix(packet, []byte("fLaC")):
			audio = true
		case bytes.HasPrefix(packet, []byte("fishead\x00")):
			// Ogg Skeleton metadata for the following streams.
		default:
			return false
		}
		data = data[header+bodySize:]
	}
	return audio
}

func decodeAudioPayload(value string) ([]byte, bool) {
	value = strings.TrimSpace(value)
	if decoded, err := hex.DecodeString(value); err == nil && speechAudioType(decoded, "", "") != "" {
		return decoded, true
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil && speechAudioType(decoded, "", "") != "" {
		return decoded, true
	}
	return nil, false
}

func speechAudioType(data []byte, contentType, format string) string {
	if len(data) >= 4 {
		switch {
		case string(data[:3]) == "ID3":
			return "audio/mpeg"
		case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
			return "audio/wav"
		case string(data[:4]) == "OggS":
			if speechOggAudio(data) {
				return "audio/ogg"
			}
			return ""
		case string(data[:4]) == "fLaC":
			return "audio/flac"
		case len(data) >= 12 && string(data[4:8]) == "ftyp":
			audio, video := speechMP4Tracks(data, 0)
			if audio && !video {
				return "audio/mp4"
			}
			return ""
		case data[0] == 0xff && data[1]&0xf6 == 0xf0:
			return "audio/aac"
		case data[0] == 0xff && data[1]&0xe0 == 0xe0 && data[1]&0x06 != 0:
			return "audio/mpeg"
		}
	}
	// Raw PCM has no container signature. Only accept it for explicit 16-bit
	// PCM requests with a binary response and whole samples.
	if strings.EqualFold(format, "pcm") && len(data) > 0 && len(data)%2 == 0 {
		switch strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0])) {
		case "audio/pcm", "audio/l16", "audio/x-pcm", "application/octet-stream":
			if !strings.HasPrefix(http.DetectContentType(data), "text/") {
				return "audio/pcm"
			}
		}
	}
	return ""
}

func speechError(raw []byte, status int) string {
	var data map[string]any
	if json.Unmarshal(raw, &data) == nil {
		if message, ok := data["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
		if nested, ok := data["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return message
			}
		}
		if message, ok := data["error"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	return "音频网关返回 HTTP " + strconv.Itoa(status)
}

type speechAttempt struct {
	Endpoint string
	Payload  map[string]any
}

func isValidOpenAIVoice(voice string) bool {
	switch strings.ToLower(strings.TrimSpace(voice)) {
	case "alloy", "ash", "ballad", "cedar", "coral", "echo", "fable", "marin", "nova", "onyx", "sage", "shimmer", "verse":
		return true
	default:
		return false
	}
}

func speechFamily(model string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(id, "eleven"):
		return "elevenlabs"
	case strings.Contains(id, "cosyvoice") || strings.Contains(id, "cosy-voice"):
		return "cosyvoice"
	case strings.Contains(id, "doubao") && strings.Contains(id, "tts"):
		return "doubao"
	case strings.Contains(id, "speech-") || strings.Contains(id, "minimax") || strings.Contains(id, "t2a"):
		return "minimax"
	default:
		return "openai"
	}
}

func speechAttempts(req SpeechRequest) []speechAttempt {
	root := strings.TrimRight(NormalizeGatewayBaseURL(req.Base), "/")
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "mp3"
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "speech-01-hd"
	}
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = "alloy"
	}
	speed := req.Speed
	if speed <= 0 {
		speed = 1
	} else if family := speechFamily(model); family == "openai" {
		if speed < 0.25 {
			speed = 0.25
		} else if speed > 4.0 {
			speed = 4.0
		}
	}
	volume := req.Volume
	if volume <= 0 {
		volume = 1
	}
	openaiVoice := voice
	if speechFamily(model) == "openai" {
		if isValidOpenAIVoice(openaiVoice) {
			openaiVoice = strings.ToLower(openaiVoice)
		} else {
			openaiVoice = "coral"
		}
	}
	openaiPayload := map[string]any{
		"model": model, "input": req.Text, "voice": openaiVoice, "speed": speed, "response_format": format,
	}
	if speechFamily(model) != "openai" {
		openaiPayload["volume"] = volume
	}
	openai := speechAttempt{
		Endpoint: root + "/v1/audio/speech",
		Payload:  openaiPayload,
	}
	switch speechFamily(model) {
	case "minimax":
		return []speechAttempt{{
			Endpoint: root + "/v1/t2a_v2",
			Payload: map[string]any{
				"model": model, "text": req.Text, "stream": false,
				"voice_setting": map[string]any{"voice_id": voice, "speed": speed, "vol": volume},
				"audio_setting": map[string]any{"format": format, "sample_rate": 32000},
			},
		}, openai}
	case "elevenlabs":
		return []speechAttempt{{
			Endpoint: root + "/v1/text-to-speech/" + voice,
			Payload:  map[string]any{"text": req.Text, "model_id": model},
		}, openai}
	case "cosyvoice":
		return []speechAttempt{{
			Endpoint: root + "/api/v1/services/aigc/text2audio/generation",
			Payload: map[string]any{
				"model":      model,
				"input":      map[string]any{"text": req.Text, "voice": voice},
				"parameters": map[string]any{"format": format, "rate": speed},
			},
		}, openai}
	case "doubao":
		return []speechAttempt{{
			Endpoint: root + "/api/v1/tts",
			Payload:  map[string]any{"model": model, "text": req.Text, "voice_type": voice, "speed_ratio": speed, "encoding": format},
		}, openai}
	default:
		return []speechAttempt{openai}
	}
}
