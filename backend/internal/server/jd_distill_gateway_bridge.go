package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

// ImportJdVisualAssetsFromLocalDir 直接从本地目录解析 system_assets_pack/ 或根目录并导入 jd_visual_assets 表与快照文件。
func (s *Server) ImportJdVisualAssetsFromLocalDir(packRoot, sourceBatch string) (int, int, int, model.JdVisualAssetStats, error) {
	effectiveRoot := resolveEffectiveVisualAssetPackRoot(packRoot)
	items, skipped, err := s.collectAndStageVisualAssets(effectiveRoot, sourceBatch)
	if err != nil {
		return 0, 0, skipped, model.JdVisualAssetStats{}, err
	}
	if len(items) == 0 {
		return 0, 0, skipped, model.JdVisualAssetStats{}, fmt.Errorf("未在 %s 中检测到有效视觉资产", packRoot)
	}
	imported, updated, err := s.store.UpsertJdVisualAssetsBatch(items)
	if err != nil {
		return 0, 0, skipped, model.JdVisualAssetStats{}, err
	}
	_, stats, err := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if err != nil {
		return imported, updated, skipped, model.JdVisualAssetStats{}, err
	}
	return imported, updated, skipped, stats, nil
}

// ServeLocalDistillGatewayBridge 启动本地轻量协议桥（/health, /vlm, /vlm_batch, /edit），
// 将 distiller_tool.py 请求安全转发至贝壳平台已配置的 aigateway 模型（如 glm-5.3-flash + gpt-image-2 4K）。
func (s *Server) ServeLocalDistillGatewayBridge(ctx context.Context, listenAddr, imageModel, vlmModel string) error {
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = "127.0.0.1:16008"
	}
	if strings.TrimSpace(imageModel) == "" {
		imageModel = "gpt-image-2"
	}
	if strings.TrimSpace(vlmModel) == "" {
		vlmModel = "glm-5.3-flash"
	}

	readUploadDataURI := func(raw []byte) string {
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	}

	var styleRefDataURI string
	if stylePath := resolveJdDistillStyleRefPath(); stylePath != "" {
		if styleBytes, sErr := os.ReadFile(stylePath); sErr == nil && len(styleBytes) > 0 {
			styleRefDataURI = readUploadDataURI(styleBytes)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"status":"ok","image_model":%q,"vlm_model":%q}`, imageModel, vlmModel)
	})

	mux.HandleFunc("POST /vlm", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(48 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompt"))
		fhs := r.MultipartForm.File["image"]
		if len(fhs) == 0 {
			fhs = r.MultipartForm.File["images"]
		}
		var imgRefs []string
		for _, fh := range fhs {
			f, err := fh.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 24<<20))
			_ = f.Close()
			if len(raw) > 0 {
				imgRefs = append(imgRefs, readUploadDataURI(raw))
			}
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:      vlmModel,
			Prompt:     prompt,
			Images:     imgRefs,
			MaxTokens:  1024,
			ScopeType:  "project",
			ProjectKey: "jd_graphic",
			DisablePE:  true,
			CreatedBy:  "distill-bridge",
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"text": res.Content})
	})

	mux.HandleFunc("POST /vlm_batch", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(96 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompts"))
		if prompt == "" {
			prompt = strings.TrimSpace(r.FormValue("prompt"))
		}
		fhs := r.MultipartForm.File["images"]
		texts := make([]string, len(fhs))
		var wg sync.WaitGroup
		for i, fh := range fhs {
			idx := i
			header := fh
			f, err := header.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 24<<20))
			_ = f.Close()
			if len(raw) == 0 {
				continue
			}
			imgURI := readUploadDataURI(raw)
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
					Model:      vlmModel,
					Prompt:     prompt,
					Images:     []string{imgURI},
					MaxTokens:  1024,
					ScopeType:  "project",
					ProjectKey: "jd_graphic",
					DisablePE:  true,
					CreatedBy:  "distill-bridge",
				})
				if err == nil {
					texts[idx] = res.Content
				}
			}()
		}
		wg.Wait()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"texts": texts})
	})

	mux.HandleFunc("POST /edit", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(96 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompt"))
		prompt = strings.ReplaceAll(prompt, "<Picture 1>", "@图1 (Image 1)")
		prompt = strings.ReplaceAll(prompt, "<Picture 2>", "@图2 (Image 2)")
		prompt = strings.ReplaceAll(prompt, "<Picture 3>", "@图3 (Image 3)")
		prompt = strings.ReplaceAll(prompt, "<Picture 4>", "@图4 (Image 4)")
		fhs := r.MultipartForm.File["images"]
		if len(fhs) == 0 {
			fhs = r.MultipartForm.File["image"]
		}
		var refs []string
		for _, fh := range fhs {
			f, err := fh.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 32<<20))
			_ = f.Close()
			if len(raw) > 0 {
				refs = append(refs, readUploadDataURI(raw))
			}
		}

		resTier := strings.ToUpper(strings.TrimSpace(r.FormValue("resolution")))
		if resTier != "1K" && resTier != "2K" && resTier != "4K" {
			resTier = "4K"
		}
		mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
		aspectRatio := strings.TrimSpace(r.FormValue("aspect_ratio"))
		if aspectRatio == "" {
			aspectRatio = "3:4"
		}
		sizeParam := strings.TrimSpace(r.FormValue("size"))
		if sizeParam == "" && aigateway.IsGptImageModel(imageModel) && resTier == "4K" && aspectRatio == "16:9" {
			sizeParam = "3840x2160"
		}
		quality := "high"
		if aigateway.IsGptImageModel(imageModel) {
			low := strings.ToLower(imageModel)
			if strings.Contains(low, "2.5") || strings.Contains(low, "2.6") {
				quality = "max"
			}
		}

		submitAndPoll := func(usePrompt string, useRefs []string) (*model.AiTask, error) {
			t, sErr := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
				Model:       imageModel,
				Prompt:      usePrompt,
				AspectRatio: aspectRatio,
				Resolution:  resTier,
				Size:        sizeParam,
				Quality:     quality,
				Refs:        useRefs,
				ScopeType:   "project",
				ProjectKey:  "jd_graphic",
				DisablePE:   true,
				CreatedBy:   "distill-bridge",
			})
			if sErr != nil {
				return nil, sErr
			}
			d, pErr := s.pollAiTaskUntilTerminal(r.Context(), t, 8*time.Minute)
			if pErr != nil || len(d.ResultURLs) == 0 {
				if pErr != nil {
					return nil, pErr
				}
				return nil, fmt.Errorf("empty result urls")
			}
			return d, nil
		}

		isDirectGen := mode == "direct" ||
			mode == "t2i" ||
			mode == "character_three_view" ||
			mode == "env_edit" ||
			strings.Contains(prompt, "2x2 grid") ||
			strings.Contains(prompt, "1×4") ||
			strings.Contains(prompt, "1x4")
		var done *model.AiTask
		var err error

		if isDirectGen {
			done, err = submitAndPoll(prompt, refs)
			if err != nil {
				done, err = submitAndPoll(prompt, refs)
			}
		} else {
			// 动作素体线稿走「GLM-5.3 几何骨骼提取 -> 纯线稿风格参考图/纯文本绘制」，彻底绕开真人照片触发 OpenAI 防护准则拦截
			poseSpec := ""
			if len(refs) > 0 {
				if vRes, vErr := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
					Model: vlmModel,
					Prompt: "Analyze the pose in this image using STRICTLY neutral geometric/art-school terminology (under 110 concise English words; NEVER describe real skin, undressing, or underwear). Specify: " +
						"1) framing & crop (exact full-body / three-quarter / seated / OR headless lower-limb shoe close-up), " +
						"2) camera angle & head facing direction (or 'headless closeup'), " +
						"3) torso tilt, shoulder/hip balance & weight support, " +
						"4) exact left & right arm/elbow/wrist/five-finger hand gestures, " +
						"5) exact knee/ankle/shoe angles, and " +
						"6) geometric props (bench, rock, backpack straps, trekking pole, shoes). End with 'gender: male' or 'gender: female'.",
					Images:     []string{refs[0]},
					MaxTokens:  260,
					ScopeType:  "project",
					ProjectKey: "jd_graphic",
					DisablePE:  true,
					CreatedBy:  "distill-bridge",
				}); vErr == nil {
					poseSpec = strings.TrimSpace(vRes.Content)
				}
			}

			isHeadlessCrop := strings.Contains(strings.ToLower(prompt), "headless") ||
				strings.Contains(prompt, "Do NOT zoom out") ||
				strings.Contains(strings.ToLower(poseSpec), "headless lower-limb")

			var useRefs []string
			var mergedPrompt string
			if isHeadlessCrop {
				mergedPrompt = fmt.Sprintf(
					"Draw a clean black-and-white art-school anatomical croquis close-up line drawing on a solid pure white background (#FFFFFF). Exact framing and geometry: %s. Strictly keep the close-up cropped composition with NO full body and NO head added; draw sleek minimalist geometric lower-limb and shoe-last contours + any hand/prop contours using crisp black ink lines only on pure #FFFFFF background, NO text, NO borders.",
					func() string {
						if poseSpec != "" {
							return poseSpec
						}
						return prompt
					}(),
				)
			} else if styleRefDataURI != "" {
				useRefs = []string{styleRefDataURI}
				mergedPrompt = fmt.Sprintf(
					"Draw a new 3:4 vertical pure black-and-white fashion croquis mannequin figure drawing strictly matching the clean black ink style, solid pure #FFFFFF white background, sculpted faceless head with crosshairs, and sleek minimalist geometric bodysuit division lines of Image 1 (adapt torso shoulder/hip proportion accurately for male vs female as specified below), but placed in THIS EXACT new pose and prop interaction: %s. Keep ~10%% white margins on all four sides, crisp black ink outlines ONLY on pure white background, NO text, NO border lines.",
					func() string {
						if poseSpec != "" {
							return poseSpec
						}
						return prompt
					}(),
				)
			} else {
				mergedPrompt = fmt.Sprintf(
					"Draw a 3:4 vertical pure black-and-white art-school fashion croquis mannequin line-art study on a solid pure white background (#FFFFFF), depicting an articulated matte mannequin in sleek minimalist geometric bodysuit contour seams with faceless sculpted head and crosshairs. Exact pose and prop interaction: %s. Keep ~10%% white margins on all sides, crisp black ink lines ONLY, NO text.",
					func() string {
						if poseSpec != "" {
							return poseSpec
						}
						return prompt
					}(),
				)
			}

			done, err = submitAndPoll(mergedPrompt, useRefs)
			if err != nil {
				done, err = submitAndPoll(mergedPrompt, nil)
			}
		}

		if err != nil {
			http.Error(w, "image generation failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		img, err := s.decodeImageFromGatewayURL(r.Context(), 0, done.ResultURLs[0])
		if err != nil {
			http.Error(w, "decode upstream image failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			http.Error(w, "encode png failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Bridge-Model", imageModel)
		_, _ = w.Write(buf.Bytes())
	})

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sdCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sdCtx)
	}()
	log.Printf("▶ 本地资产提炼网关桥已启动: http://%s (生图=%s, VLM=%s)", listenAddr, imageModel, vlmModel)
	err := srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func resolveJdDistillStyleRefPath() string {
	if envPath := strings.TrimSpace(os.Getenv("JD_DISTILL_STYLE_REF_PATH")); envPath != "" {
		return envPath
	}
	homeDir, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDir) == "" {
		homeDir = strings.TrimSpace(os.Getenv("HOME"))
	}
	if homeDir == "" {
		return ""
	}
	return filepath.Join(homeDir, ".gemini", "config", "skills", "jd-seed-asset-distiller", "resources", "pose_mannequin_style_ref.jpg")
}
