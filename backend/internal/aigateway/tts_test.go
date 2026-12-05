package aigateway

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestJdVideoVoicePoolNoDuplicateAcrossFiveSlots(t *testing.T) {
	pool := BuiltinJdVideoVoicePool()
	if len(pool) != 14 {
		t.Fatalf("期望 14 人混编素人音色池，实际=%d", len(pool))
	}
	seenMM := map[string]bool{}
	seenDB := map[string]bool{}
	for _, p := range pool {
		if p.MiniMaxVoiceID == "" || p.DoubaoVoiceType == "" {
			t.Fatalf("音色槽位 %s 必须双绑 MiniMax 与豆包音色 ID", p.ID)
		}
		if seenMM[p.MiniMaxVoiceID] {
			t.Fatalf("MiniMax voice_id 重复: %s", p.MiniMaxVoiceID)
		}
		if seenDB[p.DoubaoVoiceType] {
			t.Fatalf("豆包 voice_type 重复: %s", p.DoubaoVoiceType)
		}
		seenMM[p.MiniMaxVoiceID] = true
		seenDB[p.DoubaoVoiceType] = true
	}

	var used []string
	for slot := 1; slot <= 5; slot++ {
		chosen := SelectJdVideoVoice("female", "", "100012345", slot, used, "")
		if chosen.Gender != "female" {
			t.Fatalf("女性人设应匹配女性音色，实际=%s", chosen.Gender)
		}
		for _, prev := range used {
			if prev == chosen.ID {
				t.Fatalf("同 SKU 第 %d 槽位出现重复音色 %s", slot, chosen.ID)
			}
		}
		used = append(used, chosen.ID)
	}
}

func TestSynthesizeJdSpeechComflyMiniMaxWithSubtitleFileAndFallback(t *testing.T) {
	st := openTestStore(t)
	var calledPaths []string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calledPaths = append(calledPaths, r.URL.Path)
		switch r.URL.Path {
		case "/minimax/v1/t2a_v2":
			w.Header().Set("Content-Type", "application/json")
			audioHex := hex.EncodeToString([]byte("ID3MOCKMP3DATA"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"audio":         audioHex,
					"status":        2,
					"subtitle_file": srv.URL + "/subs/123.json",
				},
				"extra_info": map[string]any{"audio_length": 14200},
				"base_resp":  map[string]any{"status_code": 0, "status_msg": "success"},
			})
		case "/subs/123.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"text": "风大出门总抓这件冲锋衣", "start_time": 120, "end_time": 4200},
				{"text": "立领一拉直接护住脖子", "start_time": 4350, "end_time": 8900},
				{"text": "日常通勤穿真的很省心", "start_time": 9050, "end_time": 14000},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 配置一个模拟 Comfly 站点（不含 volc_tts，测试 V-F02 首选 doubao 自动回退到其专属 MiniMax 音色 danya_xuejie）
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "ComflyMock",
		BaseURL:         srv.URL,
		APIKey:          "sk-comfly-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"speech-2.8-hd"},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("保存测试站点失败: %v", err)
	}

	res, err := SynthesizeJdSpeech(context.Background(), st, TTSInvokeRequest{
		VoicePoolID: "V-F02", // V-F02 首选 doubao，未配豆包时自动回退至 danya_xuejie
		Text:        "风大出门总抓这件冲锋衣，立领一拉直接护住脖子，日常通勤穿真的很省心",
		Segments:    []string{"风大出门总抓这件冲锋衣", "立领一拉直接护住脖子", "日常通勤穿真的很省心"},
	})
	if err != nil {
		t.Fatalf("SynthesizeJdSpeech 失败: %v", err)
	}
	if res.EngineUsed != "minimax" || res.ProviderVoiceID != "danya_xuejie" {
		t.Fatalf("未配豆包时应无缝回退至 V-F02 专属 MiniMax 音色 danya_xuejie，实际=%s/%s", res.EngineUsed, res.ProviderVoiceID)
	}
	if string(res.AudioBytes) != "ID3MOCKMP3DATA" {
		t.Fatalf("hex 音频解码异常: %q", string(res.AudioBytes))
	}
	if res.DurationMs != 14200 || len(res.Cues) != 3 || !strings.Contains(res.WebVTT, "WEBVTT") {
		t.Fatalf("字幕解析失败: dur=%d cues=%+v vtt=%q", res.DurationMs, res.Cues, res.WebVTT)
	}
	if len(calledPaths) < 2 || calledPaths[0] != "/minimax/v1/t2a_v2" {
		t.Fatalf("预期优先命中 Comfly /minimax/v1/t2a_v2 路径，实际=%v", calledPaths)
	}
}

func TestSynthesizeJdSpeechVolcTTSV1AndV3(t *testing.T) {
	st := openTestStore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/tts/unidirectional":
			if r.Header.Get("X-Api-App-Id") != "app123" || r.Header.Get("X-Api-Access-Key") != "tok456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusNotFound) // 触发回退 V1 /api/v1/tts
		case "/api/v1/tts":
			if r.Header.Get("Authorization") != "Bearer;tok456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    3000,
				"message": "Success",
				"data":    base64.StdEncoding.EncodeToString([]byte("VOLCMP3BYTES")),
				"addition": map[string]any{
					"duration": "14100",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "火山豆包语音 TTS",
		BaseURL:         srv.URL,
		APIKey:          "app123:tok456",
		ProtocolMode:    "volc_tts",
		SupportedModels: []string{"doubao-seed-tts-2.0"},
		Priority:        90,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("保存火山站点失败: %v", err)
	}

	res, err := SynthesizeJdSpeech(context.Background(), st, TTSInvokeRequest{
		VoicePoolID: "V-M02",
		Text:        "鞋底踩下去回弹很干脆，早晚跑五公里脚踝不累，灰黑配色配卫裤很顺眼",
	})
	if err != nil {
		t.Fatalf("豆包 TTS 合成失败: %v", err)
	}
	if res.EngineUsed != "doubao" || res.ProviderVoiceID != "BV120_streaming" || string(res.AudioBytes) != "VOLCMP3BYTES" {
		t.Fatalf("豆包回退异常: %+v", res)
	}
	if res.DurationMs != 14100 || len(res.Cues) < 3 {
		t.Fatalf("豆包字幕与时长异常: dur=%d cues=%+v", res.DurationMs, res.Cues)
	}
}
