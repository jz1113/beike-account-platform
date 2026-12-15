package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
)

// HybridLibSyncSummary 记录本地 CLI 同步 H 盘剧本库、实拍空镜与 16:9 人物资产池的统计结果。
type HybridLibSyncSummary struct {
	RecipesReceived  int `json:"recipesReceived"`
	RecipesImported  int `json:"recipesImported"`
	RecipesUpdated   int `json:"recipesUpdated"`
	RecipesInvalid   int `json:"recipesInvalid"`
	ScenesUploaded   int `json:"scenesUploaded"`
	ScenesSkipped    int `json:"scenesSkipped"`
	ScenesFailed     int `json:"scenesFailed"`
	PersonasUploaded int `json:"personasUploaded"`
	PersonasSkipped  int `json:"personasSkipped"`
	PersonasFailed   int `json:"personasFailed"`
}

func resolveSceneDirLocal(rdoc map[string]any, libRoot string, sourceRoots []string) string {
	// 1. 优先读取剧本 empty_scene_assets.scene_dir_rel（如 实拍空镜库/运动户外_上衣类/冬季/咖啡馆/02_咖啡馆_4张）
	if esa, ok := rdoc["empty_scene_assets"].(map[string]any); ok {
		if srel := strings.TrimSpace(jsonStringField(esa, "scene_dir_rel")); srel != "" && libRoot != "" {
			cand := filepath.Join(libRoot, filepath.FromSlash(srel))
			if st, err := os.Stat(filepath.Join(cand, "场景母版.jpg")); err == nil && !st.IsDir() && st.Size() > 2048 {
				return cand
			}
		}
	}
	// 2. 兼容按 source_folder 直接或去性别化匹配
	rel := strings.TrimSpace(jsonStringField(rdoc, "source_folder"))
	if rel == "" {
		return ""
	}
	parts := strings.Split(strings.ReplaceAll(rel, "\\", "/"), "/")
	leaf := parts[len(parts)-1]
	flatRel := ""
	if len(parts) >= 2 {
		season := parts[0]
		pres := "有人"
		if strings.EqualFold(jsonStringField(rdoc, "presence_mode"), "no_person") {
			pres = "无人"
		}
		flatRel = filepath.Join(pres, season, leaf)
	}
	for _, root := range sourceRoots {
		for _, sub := range []string{flatRel, rel} {
			if sub == "" {
				continue
			}
			cand := filepath.Join(root, sub)
			if st, err := os.Stat(filepath.Join(cand, "场景母版.jpg")); err == nil && !st.IsDir() && st.Size() > 2048 {
				return cand
			}
		}
	}
	return ""
}

// ImportJdHybridLibraryLocal 在本机离线/CLI 场景下复用服务端真实处理器，幂等导入摄影剧本、实拍空镜与 16:9 人物多视图资产池。
func (s *Server) ImportJdHybridLibraryLocal(bundlePath string, sourceRoots []string, personasRoot string, sourceBatch string) (*HybridLibSyncSummary, error) {
	sum := &HybridLibSyncSummary{}
	rawBundle, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("读取摄影剧本汇总包失败: %w", err)
	}
	var bundle struct {
		Recipes []map[string]any `json:"recipes"`
	}
	if err := json.Unmarshal(rawBundle, &bundle); err != nil {
		return nil, fmt.Errorf("解析摄影剧本汇总包失败: %w", err)
	}
	if len(bundle.Recipes) == 0 {
		return nil, fmt.Errorf("摄影剧本汇总包为空: %s", bundlePath)
	}
	if strings.TrimSpace(sourceBatch) == "" {
		sourceBatch = "v3_hybrid_lib_sync"
	}

	// 1. 增量导入全部 V3 摄影剧本（保留线上 QA 飞轮数据）
	reqBody, _ := json.Marshal(map[string]any{
		"sourceBatch": sourceBatch,
		"recipes":     bundle.Recipes,
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	s.handleImportJdSceneRecipes(rec, req)
	if rec.Code != http.StatusOK {
		return nil, fmt.Errorf("导入摄影剧本失败 HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var impResp struct {
		Data struct {
			Received int `json:"received"`
			Imported int `json:"imported"`
			Updated  int `json:"updated"`
			Invalid  int `json:"invalid"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &impResp)
	sum.RecipesReceived = impResp.Data.Received
	sum.RecipesImported = impResp.Data.Imported
	sum.RecipesUpdated = impResp.Data.Updated
	sum.RecipesInvalid = impResp.Data.Invalid

	// 2. 增量绑定每条剧本对应的实拍空镜（场景母版.jpg + 场景01~04.jpg，按 SHA-256 幂等跳过）
	libRoot := filepath.Dir(filepath.Dir(bundlePath))
	for _, rdoc := range bundle.Recipes {
		uid := jsonStringField(rdoc, "asset_uid")
		sdir := resolveSceneDirLocal(rdoc, libRoot, sourceRoots)
		if uid == "" || sdir == "" {
			continue
		}
		gridPath := filepath.Join(sdir, "场景母版.jpg")
		gridBytes, gErr := os.ReadFile(gridPath)
		if gErr != nil || len(gridBytes) < 2048 {
			continue
		}
		gridHash := sha256.Sum256(gridBytes)
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("assetUid", uid)
		_ = mw.WriteField("gridSha256", hex.EncodeToString(gridHash[:]))
		cleanMethod := "api_grid_16px_gutter"
		if esa, ok := rdoc["empty_scene_assets"].(map[string]any); ok {
			if cm := jsonStringField(esa, "clean_method"); cm != "" {
				cleanMethod = cm
			}
		}
		_ = mw.WriteField("cleanMethod", cleanMethod)
		_ = mw.WriteField("gutterPx", "16")
		gw, _ := mw.CreateFormFile("grid", "scene_grid.jpg")
		_, _ = gw.Write(gridBytes)
		allPanels := true
		for i := 1; i <= 4; i++ {
			pb, pErr := os.ReadFile(filepath.Join(sdir, fmt.Sprintf("场景0%d.jpg", i)))
			if pErr != nil || len(pb) < 1024 {
				allPanels = false
				break
			}
			pw, _ := mw.CreateFormFile(fmt.Sprintf("panel_%d", i), fmt.Sprintf("scene_0%d.jpg", i))
			_, _ = pw.Write(pb)
		}
		_ = mw.Close()
		if !allPanels {
			continue
		}
		mRec := httptest.NewRecorder()
		mReq := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import-media", &body)
		mReq.Header.Set("Content-Type", mw.FormDataContentType())
		s.handleImportJdSceneRecipeMedia(mRec, mReq)
		if mRec.Code != http.StatusOK {
			sum.ScenesFailed++
			continue
		}
		var mOut struct {
			Data struct {
				Skipped bool `json:"skipped"`
			} `json:"data"`
		}
		_ = json.Unmarshal(mRec.Body.Bytes(), &mOut)
		if mOut.Data.Skipped {
			sum.ScenesSkipped++
		} else {
			sum.ScenesUploaded++
		}
	}

	// 3. 增量导入 16:9 V3 真实素人人物多视图资产池（优先读取 人物资产清单.json 年龄段平铺结构，兼容旧 meta.json）
	if strings.TrimSpace(personasRoot) != "" {
		importPersonaOne := func(imgBytes []byte, metaBytes []byte) {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			_ = mw.WriteField("sourceBatch", sourceBatch)
			_ = mw.WriteField("metaJson", string(metaBytes))
			iw, _ := mw.CreateFormFile("image", "persona.jpg")
			_, _ = io.Copy(iw, bytes.NewReader(imgBytes))
			_ = mw.Close()

			pRec := httptest.NewRecorder()
			pReq := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/personas/import", &body)
			pReq.Header.Set("Content-Type", mw.FormDataContentType())
			s.handleImportJdVisualPersona(pRec, pReq)
			if pRec.Code != http.StatusOK {
				sum.PersonasFailed++
				return
			}
			var pOut struct {
				Data struct {
					Skipped bool `json:"skipped"`
				} `json:"data"`
			}
			_ = json.Unmarshal(pRec.Body.Bytes(), &pOut)
			if pOut.Data.Skipped {
				sum.PersonasSkipped++
			} else {
				sum.PersonasUploaded++
			}
		}

		seenUIDs := map[string]bool{}
		manifestPath := filepath.Join(personasRoot, "人物资产清单.json")
		if rawManifest, mErr := os.ReadFile(manifestPath); mErr == nil {
			var mDoc struct {
				Personas []map[string]any `json:"personas"`
			}
			if json.Unmarshal(rawManifest, &mDoc) == nil {
				for _, pm := range mDoc.Personas {
					frel := strings.TrimSpace(jsonStringField(pm, "file_rel"))
					if frel == "" {
						continue
					}
					imgBytes, iErr := os.ReadFile(filepath.Join(personasRoot, filepath.FromSlash(frel)))
					if iErr != nil || len(imgBytes) < 1024 {
						continue
					}
					metaBytes, _ := json.Marshal(pm)
					if uid := jsonStringField(pm, "asset_uid"); uid != "" {
						seenUIDs[uid] = true
					}
					importPersonaOne(imgBytes, metaBytes)
				}
			}
		}

		_ = filepath.WalkDir(personasRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || d.Name() != "meta.json" {
				return nil
			}
			imgPath := filepath.Join(filepath.Dir(path), "人物.jpg")
			imgBytes, iErr := os.ReadFile(imgPath)
			metaBytes, mErr := os.ReadFile(path)
			if iErr != nil || mErr != nil || len(imgBytes) < 1024 {
				return nil
			}
			var tmp map[string]any
			if json.Unmarshal(metaBytes, &tmp) == nil {
				if uid := jsonStringField(tmp, "asset_uid"); uid != "" && seenUIDs[uid] {
					return nil
				}
			}
			importPersonaOne(imgBytes, metaBytes)
			return nil
		})
	}

	_, _ = s.store.RefreshJdVisualAssetsSnapshot()
	s.store.PurgeAllJdOrchestrateCaches()
	return sum, nil
}
