package gateway

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSynthesizeSpeechBinaryJSONAndFailure(t *testing.T) {
	audio := []byte("ID3unit-test-audio")
	var mode string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "binary":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(audio)
		case "json":
			_, _ = w.Write([]byte(`{"data":{"audio":"` + hex.EncodeToString(audio) + `"}}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"message":"quota exceeded"}`))
		}
	}))
	defer server.Close()

	modelClient := server.Client()

	req := SpeechRequest{Base: server.URL, APIKey: "secret", Model: "speech-01-hd", Text: "你好", Voice: "alloy", Format: "mp3"}
	mode = "binary"
	binary, err := SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), req)
	if err != nil || string(binary.Bytes) != string(audio) {
		t.Fatalf("binary %#v %v", binary, err)
	}
	mode = "json"
	encoded, err := SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), req)
	if err != nil || string(encoded.Bytes) != string(audio) {
		t.Fatalf("json %#v %v", encoded, err)
	}
	mode = "fail"
	_, err = SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), req)
	if err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("failure %v", err)
	}
}
func TestSynthesizeSpeechFallbackOnlyForUnsupportedEndpoint(t *testing.T) {
	audio := []byte("ID3fallback-audio")
	var hits []string
	status := http.StatusNotFound
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		if r.URL.Path == "/v1/t2a_v2" {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"upstream down"}`))
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(audio)
	}))
	defer server.Close()

	modelClient := server.Client()

	for _, firstStatus := range []int{http.StatusNotFound, http.StatusBadGateway} {
		status = firstStatus
		hits = nil
		result, err := SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), SpeechRequest{
			Base: server.URL, APIKey: "secret", Model: "speech-2.8-hd", Text: "你好", Voice: "alloy", Format: "mp3",
		})
		if firstStatus == http.StatusBadGateway {
			var submissionErr *SpeechSubmissionError
			if !errors.As(err, &submissionErr) || !submissionErr.Unknown || len(result.Bytes) != 0 || len(hits) != 1 {
				t.Fatalf("uncertain submission retried or accepted: %#v %v hits %v", result, err, hits)
			}
			continue
		}
		if err != nil || string(result.Bytes) != string(audio) {
			t.Fatalf("fallback %#v %v hits %v", result, err, hits)
		}
		if len(hits) != 2 || hits[0] != "/v1/t2a_v2" || hits[1] != "/v1/audio/speech" {
			t.Fatalf("hits %v", hits)
		}
	}
}
func TestSpeechFamilyRouting(t *testing.T) {
	if speechFamily("speech-2.8-hd") != "minimax" || speechFamily("eleven_multilingual_v2") != "elevenlabs" {
		t.Fatal("family names")
	}
	if speechFamily("cosyvoice-v2") != "cosyvoice" || speechFamily("doubao-tts") != "doubao" || speechFamily("tts-1") != "openai" {
		t.Fatal("family names")
	}
	attempts := speechAttempts(SpeechRequest{Base: "https://gw.example", Model: "speech-2.8-hd", Text: "你好", Voice: "female"})
	if len(attempts) != 2 || !strings.Contains(attempts[0].Endpoint, "/v1/t2a_v2") || !strings.Contains(attempts[1].Endpoint, "/v1/audio/speech") {
		t.Fatalf("minimax attempts %#v", attempts)
	}
	eleven := speechAttempts(SpeechRequest{Base: "https://gw.example", Model: "eleven_multilingual_v2", Text: "hi", Voice: "voice_1"})
	if !strings.Contains(eleven[0].Endpoint, "/v1/text-to-speech/voice_1") {
		t.Fatalf("eleven endpoint %s", eleven[0].Endpoint)
	}
}
func TestOpenAISpeechOmitsVolumeAndNormalizesVoiceAndSpeed(t *testing.T) {
	audio := []byte("ID3openai-tts")
	var bodies []map[string]any
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(audio)
	}))
	defer server.Close()

	modelClient := server.Client()

	_, err := SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), SpeechRequest{
		Base: server.URL, APIKey: "sk-test", Model: "gpt-4o-mini-tts-2025-12-15",
		Text: "hello world", Voice: "male-qn-qingse", Format: "mp3", Speed: 8.5, Volume: 1.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = SynthesizeSpeech(WithModelHTTP(context.Background(), modelClient), SpeechRequest{
		Base: server.URL, APIKey: "sk-test", Model: "gpt-4o-mini-tts",
		Text: "second clip", Voice: "ASH", Format: "mp3", Speed: 0.1, Volume: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || paths[0] != "/v1/audio/speech" || paths[1] != "/v1/audio/speech" {
		t.Fatalf("unexpected paths/calls: %v %#v", paths, bodies)
	}
	if _, hasVolume := bodies[0]["volume"]; hasVolume {
		t.Fatalf("openai /v1/audio/speech must omit volume parameter: %#v", bodies[0])
	}
	if bodies[0]["voice"] != "coral" || bodies[0]["speed"] != float64(4) {
		t.Fatalf("expected invalid voice fallback=coral and speed clamped=4, got %#v", bodies[0])
	}
	if bodies[1]["voice"] != "ash" || bodies[1]["speed"] != 0.25 {
		t.Fatalf("expected valid voice preserved as ash and speed clamped=0.25, got %#v", bodies[1])
	}
}
func TestSpeechBinaryResponseRequiresAudio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("audio unavailable"))
	}))
	defer server.Close()
	result, err := SynthesizeSpeech(WithModelHTTP(t.Context(), server.Client()), SpeechRequest{Base: server.URL, APIKey: "test", Model: "tts", Format: "mp3", Text: "hello"})
	var submissionErr *SpeechSubmissionError
	if !errors.As(err, &submissionErr) || !submissionErr.Unknown || len(result.Bytes) != 0 {
		t.Fatalf("expected unknown result without audio bytes, got %+v %v", result, err)
	}
	if got := speechAudioType([]byte{0, 0, 0, 1}, "audio/pcm", "pcm"); got != "audio/pcm" {
		t.Errorf("explicit raw PCM got %q", got)
	}
}
func TestSpeechMP4UsesTrackTypeAndValidatesRemoteAddress(t *testing.T) {
	box := func(name string, payload []byte) []byte {
		b := make([]byte, 8)
		binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
		copy(b[4:], name)
		return append(b, payload...)
	}
	ftyp := box("ftyp", []byte("isom\x00\x00\x00\x00"))
	track := func(kind string) []byte {
		return box("trak", box("mdia", box("hdlr", append(make([]byte, 8), kind...))))
	}
	for _, row := range []struct {
		tracks []byte
		want   string
	}{
		{track("soun"), "audio/mp4"},
		{track("vide"), ""},
		{append(track("soun"), track("vide")...), ""},
		{nil, ""},
	} {
		if got := speechAudioType(append(ftyp, box("moov", row.tracks)...), "audio/mp4", "aac"); got != row.want {
			t.Fatalf("MP4 track type: got %q, want %q", got, row.want)
		}
	}
	for _, field := range []string{"url", "audio"} {
		if _, ok := speechFromMap(map[string]any{field: "http is unavailable"}); ok {
			t.Fatalf("invalid %s was accepted", field)
		}
		const valid = "https://media.example/speech.m4a?token=unit-test"
		if got, ok := speechFromMap(map[string]any{field: valid}); !ok || got.RemoteURL != valid {
			t.Fatalf("valid %s was lost", field)
		}
	}
}
func TestSpeechOggIdentifiesAudioStreams(t *testing.T) {
	page := func(codec string) []byte {
		head := make([]byte, 28)
		copy(head, "OggS")
		head[5], head[26], head[27] = 2, 1, byte(len(codec))
		return append(head, codec...)
	}
	for _, tc := range []struct {
		body []byte
		want string
	}{
		{page("OpusHead"), "audio/ogg"},
		{page("\x01vorbis"), "audio/ogg"},
		{page("\x80theora"), ""},
		{append(page("OpusHead"), page("\x80theora")...), ""},
	} {
		if got := speechAudioType(tc.body, "audio/ogg", "opus"); got != tc.want {
			t.Errorf("Ogg codec: got %q want %q", got, tc.want)
		}
	}
}
