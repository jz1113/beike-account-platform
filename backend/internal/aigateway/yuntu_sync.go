package aigateway

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type YuntuSyncReport struct {
	ImportedSites int      `json:"importedSites"`
	UpdatedSites  int      `json:"updatedSites"`
	SkippedSites  int      `json:"skippedSites"`
	SiteNames     []string `json:"siteNames"`
}

func parseSimpleEnvFile(path string) map[string]string {
	out := map[string]string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		s = strings.TrimPrefix(s, "export ")
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func decryptVaultRef(secretMaterial, workbenchDir, ref string) (string, error) {
	if !strings.HasPrefix(ref, "vault:v1:") || strings.TrimSpace(secretMaterial) == "" {
		return "", errors.New("无法解密渠道凭据引用")
	}
	fileID := strings.TrimPrefix(ref, "vault:v1:")
	sealedBytes, err := os.ReadFile(filepath.Join(workbenchDir, "channel-secrets", fileID))
	if err != nil {
		return "", err
	}
	sealed := strings.TrimSpace(string(sealedBytes))
	if !strings.HasPrefix(sealed, "v2:") {
		return "", errors.New("不支持的凭据版本")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "v2:"))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte("beike-cloud-graph:" + strings.TrimSpace(secretMaterial)))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("凭据密文长度无效")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	var env struct {
		Value string `json:"Value"`
	}
	if err := json.Unmarshal(plain, &env); err != nil {
		return "", err
	}
	// 渠道密钥池可能存储为 JSON 数组或换行/逗号分隔多把密钥，统一清洗提取首把有效 Key
	if clean := store.SanitizeAPIKey(env.Value); clean != "" {
		return clean, nil
	}
	return "", errors.New("凭据内容为空")
}

// SyncFromBeikeYuntu 从 ~/.gemini/config/ai-media.env 及环境变量读取并校准核心 AI 渠道配置
func SyncFromBeikeYuntu(st *store.Store, overwriteExisting bool) (YuntuSyncReport, error) {
	var rep YuntuSyncReport
	home, _ := os.UserHomeDir()

	yuntuRoot := strings.TrimSpace(os.Getenv("BEIKE_CREATOR_ROOT"))
	if yuntuRoot == "" {
		yuntuRoot = strings.TrimSpace(os.Getenv("BEIKE_YUNTU_ROOT"))
	}
	if yuntuRoot == "" {
		for _, candidate := range []string{"../creator", "./creator", "../yuntu", "./yuntu"} {
			if info, statErr := os.Stat(filepath.Join(candidate, ".env")); statErr == nil && !info.IsDir() {
				yuntuRoot = candidate
				break
			}
		}
	}
	workbenchDir := strings.TrimSpace(os.Getenv("BEIKE_WORKBENCH_DIR"))
	if workbenchDir == "" {
		workbenchDir = filepath.Join(home, "Library", "Application Support", "com.azhuo.workbench")
	}

	yuntuEnv := map[string]string{}
	if yuntuRoot != "" {
		yuntuEnv = parseSimpleEnvFile(filepath.Join(yuntuRoot, ".env"))
	}
	wbEnv := parseSimpleEnvFile(filepath.Join(workbenchDir, ".env"))
	mediaEnv := parseSimpleEnvFile(filepath.Join(home, ".gemini", "config", "ai-media.env"))

	secretMaterial := strings.TrimSpace(yuntuEnv["BEIKE_RELAY_SECRET"])
	if secretMaterial == "" {
		secretMaterial = strings.TrimSpace(yuntuEnv["LOCAL_ACCESS_TOKEN"])
	}

	var candidates []model.AiProviderSite

	// 1. 从贝壳云图 azhuo.db 只读提取 RelayChannel + ChannelModelBinding
	azhuoDB := filepath.Join(workbenchDir, "azhuo.db")
	if _, err := os.Stat(azhuoDB); err == nil {
		if db, oErr := sql.Open("sqlite3", "file:"+azhuoDB+"?mode=ro"); oErr == nil {
			defer db.Close()
			bindingMap := map[string][]string{}
			if bRows, bErr := db.Query(`SELECT channelId, canonicalModelId FROM ChannelModelBinding WHERE enabled = 1`); bErr == nil {
				for bRows.Next() {
					var cid, mid string
					if bRows.Scan(&cid, &mid) == nil && mid != "" {
						bindingMap[cid] = append(bindingMap[cid], mid)
					}
				}
				bRows.Close()
			}
			if cRows, cErr := db.Query(`SELECT id, name, protocol, baseUrl, apiKeysEncrypted, priority, status FROM RelayChannel ORDER BY priority DESC`); cErr == nil {
				for cRows.Next() {
					var cid, name, proto, baseURL, keyRef, status string
					var prio int
					if cRows.Scan(&cid, &name, &proto, &baseURL, &keyRef, &prio, &status) != nil {
						continue
					}
					if strings.EqualFold(proto, "fal") {
						continue // 与 Comfly 同域名的 Fal 通道不在本网关重复导入
					}
					apiKey, decErr := decryptVaultRef(secretMaterial, workbenchDir, keyRef)
					if decErr != nil || apiKey == "" {
						// 若为 AI_DRAWING_BASE_URL 同域名则回退 env key
						if strings.EqualFold(strings.TrimRight(baseURL, "/"), strings.TrimRight(yuntuEnv["AI_DRAWING_BASE_URL"], "/")) {
							apiKey = yuntuEnv["AI_DRAWING_API_KEY"]
							if apiKey == "" {
								apiKey = wbEnv["AI_DRAWING_API_KEY"]
							}
						}
					}
					protoMode := "openai_relay"
					region := "relay"
					if strings.Contains(strings.ToLower(baseURL), "api.openai.com") {
						protoMode = "auto"
						region = "global"
					}
					cleanBaseURL := strings.TrimRight(baseURL, "/")
					candidates = append(candidates, model.AiProviderSite{
						Name:            store.NormalizeDefaultSiteName(name, cleanBaseURL),
						BaseURL:         cleanBaseURL,
						APIKey:          store.SanitizeAPIKey(apiKey),
						ProtocolMode:    protoMode,
						Region:          region,
						SupportedModels: bindingMap[cid],
						AllowAnyModel:   true,
						Priority:        prio,
						Enabled:         status == "enabled" && store.SanitizeAPIKey(apiKey) != "",
						Source:          "beike_yuntu",
						Remark:          "默认聚合接入渠道，支持全模型路由与换站直调",
					})
				}
				cRows.Close()
			}
		}
	}

	// 2. 若未从 azhuo.db 读到 AI_DRAWING_BASE_URL，补充读取 .env 绘图网关
	if envBase := strings.TrimRight(strings.TrimSpace(yuntuEnv["AI_DRAWING_BASE_URL"]), "/"); envBase != "" {
		envKey := store.SanitizeAPIKey(yuntuEnv["AI_DRAWING_API_KEY"])
		exists := false
		for _, c := range candidates {
			if strings.EqualFold(c.BaseURL, envBase) {
				exists = true
				break
			}
		}
		if !exists && envKey != "" {
			candidates = append(candidates, model.AiProviderSite{
				Name:          store.NormalizeDefaultSiteName("AI Drawing", envBase),
				BaseURL:       envBase,
				APIKey:        envKey,
				ProtocolMode:  "openai_relay",
				Region:        "relay",
				AllowAnyModel: true,
				Priority:      100,
				Enabled:       true,
				Source:        "beike_yuntu",
				Remark:        "源自贝壳云图 .env AI_DRAWING_BASE_URL",
			})
		}
	}

	// 3. Sand AI 中国站（来自 ~/.gemini/config/ai-media.env）
	sandKey := store.SanitizeAPIKey(mediaEnv["SAND_API_KEY"])
	if sandKey == "" {
		sandKey = store.SanitizeAPIKey(os.Getenv("SAND_API_KEY"))
	}
	sandBase := strings.TrimRight(strings.TrimSpace(mediaEnv["SAND_BASE_URL"]), "/")
	if sandBase == "" {
		sandBase = "https://api.sandai.cn"
	}
	candidates = append(candidates, model.AiProviderSite{
		Name:            "Sand AI",
		BaseURL:         sandBase,
		APIKey:          sandKey,
		ProtocolMode:    "sandai_cn",
		Region:          "cn",
		SupportedModels: []string{"magi-2"},
		AllowAnyModel:   false,
		Priority:        120,
		Enabled:         sandKey != "",
		Source:          "beike_yuntu",
		Remark:          "Sand AI 中国官方站，专用于 MAGI-2 视频生成与素材上传",
	})

	// 4. 兜底默认 4 大核心地址（若本地未同步到对应主机，确保仅存在这 4 个默认地址且不多建其它模板）
	defaultFour := []model.AiProviderSite{
		{
			Name:          "Comfly",
			BaseURL:       "https://ai.comfly.org",
			ProtocolMode:  "openai_relay",
			Region:        "relay",
			AllowAnyModel: true,
			Priority:      100,
			Enabled:       false,
			Source:        "beike_yuntu",
			Remark:        "默认聚合接入渠道，支持全模型路由",
		},
		{
			Name:          "Soon Studio",
			BaseURL:       "https://api.soonstudio.ai",
			ProtocolMode:  "openai_relay",
			Region:        "relay",
			AllowAnyModel: true,
			Priority:      90,
			Enabled:       false,
			Source:        "beike_yuntu",
			Remark:        "默认聚合接入渠道，支持全模型路由",
		},
		{
			Name:          "OpenAI",
			BaseURL:       "https://api.openai.com",
			ProtocolMode:  "auto",
			Region:        "global",
			AllowAnyModel: true,
			Priority:      85,
			Enabled:       false,
			Source:        "beike_yuntu",
			Remark:        "OpenAI 官方直连地址",
		},
	}
	for _, def := range defaultFour {
		found := false
		for _, c := range candidates {
			if strings.EqualFold(strings.TrimRight(c.BaseURL, "/"), def.BaseURL) {
				found = true
				break
			}
		}
		if !found {
			candidates = append(candidates, def)
		}
	}

	existingSites, err := st.ListAiProviderSites(true)
	if err != nil {
		return rep, err
	}
	byKey := map[string]model.AiProviderSite{}
	for _, s := range existingSites {
		k := strings.ToLower(strings.TrimRight(s.BaseURL, "/") + "|" + s.ProtocolMode)
		byKey[k] = s
	}

	for _, cand := range candidates {
		k := strings.ToLower(strings.TrimRight(cand.BaseURL, "/") + "|" + cand.ProtocolMode)
		if old, ok := byKey[k]; ok {
			if !overwriteExisting {
				rep.SkippedSites++
				continue
			}
			cand.ID = old.ID
			if cand.APIKey == "" {
				cand.APIKey = old.APIKey
				cand.Enabled = old.Enabled
			}
			if _, sErr := st.SaveAiProviderSite(cand); sErr == nil {
				rep.UpdatedSites++
				rep.SiteNames = append(rep.SiteNames, cand.Name)
			}
			continue
		}
		if _, sErr := st.SaveAiProviderSite(cand); sErr == nil {
			rep.ImportedSites++
			rep.SiteNames = append(rep.SiteNames, cand.Name)
		}
	}
	_ = CalibrateProviderSites(st)
	return rep, nil
}

// FilterDiscoveredModelsForCatalog 将上游返回的原始模型列表收敛并映射为平台 37 标准模型 ID 清单
func FilterDiscoveredModelsForCatalog(discovered []string, catalog []model.AiModelCatalogItem) ([]string, string) {
	if len(discovered) == 0 {
		return nil, ""
	}
	allowed := make(map[string]model.AiModelCatalogItem, len(catalog))
	for _, m := range catalog {
		allowed[strings.ToLower(strings.TrimSpace(m.ModelID))] = m
	}
	seen := map[string]bool{}
	matched := make([]string, 0, len(catalog))
	for _, raw := range discovered {
		canonical, _ := CanonicalizeModelInput(raw, catalog)
		key := strings.ToLower(strings.TrimSpace(canonical))
		if item, ok := allowed[key]; ok && !seen[key] {
			seen[key] = true
			matched = append(matched, item.ModelID)
		}
	}
	slices.Sort(matched)
	return matched, "ok"
}

// CalibrateProviderSites 根据实时探测与 Wire ID 差异校准 4 大渠道（Sand AI / Comfly / Soon Studio / OpenAI）的模型白名单、映射与通配符权限
func CalibrateProviderSites(st *store.Store) error {
	if st == nil {
		return nil
	}
	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		return err
	}
	catalog, _ := st.ListAiModels()
	allowed := make(map[string]string, len(catalog))
	for _, m := range catalog {
		allowed[strings.ToLower(strings.TrimSpace(m.ModelID))] = m.ModelID
	}

	comflyModels := []string{
		"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol", "gemini-4-hydrogen", "gemini-4-argon",
		"claude-fable-5-2", "claude-haiku-5-5", "grok-4.7", "muse-wonder-1.0",
		"deepseek-v4.1-flash-1017", "kimi-k3.1-pro", "qwen3.8-max", "glm-5.3-flash", "glm-5.3",
		"wan3.0-video", "wan3.0-video-prime", "doubao-seedance-2.5", "doubao-seedance-2-0-260128",
		"doubao-seedance-2-0-fast-260128", "doubao-seedance-2.0-mini", "viduq4-preview",
		"gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst",
		"gpt-image-2", "gemini-nano-banana-2.1", "seedream-v5.5", "doubao-seedream-5-0-flash-260915",
	}
	soonModels := []string{
		"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol", "gemini-4-neon", "gemini-4-hydrogen", "gemini-4-argon",
		"claude-fable-5-2", "claude-haiku-5-5", "grok-4.7", "muse-wonder-1.0",
		"deepseek-v4.1-flash-1017", "kimi-k3.1-pro", "qwen3.8-max", "glm-5.3-flash", "glm-5.3",
		"gemini-omni-1.2-flash", "wan3.0-video", "wan3.0-video-prime", "kling-4.0", "minimax-h3-max",
		"doubao-seedance-2.5-flash", "doubao-seedance-2.5", "doubao-seedance-2-0-260128",
		"doubao-seedance-2-0-fast-260128", "doubao-seedance-2.0-mini", "viduq4-preview",
		"gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst",
		"gpt-image-2", "gemini-nano-banana-2.1", "minimax-h3-image", "seedream-v5.5",
		"doubao-seedream-5-0-flash-260915", "qwen-image-3",
	}
	openaiModels := []string{
		"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol",
		"gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "gpt-image-2",
	}

	filterModels := func(list []string) []string {
		if len(allowed) == 0 {
			return list
		}
		out := make([]string, 0, len(list))
		for _, id := range list {
			if canon, ok := allowed[strings.ToLower(strings.TrimSpace(id))]; ok {
				out = append(out, canon)
			}
		}
		return out
	}

	for _, site := range sites {
		baseLower := strings.ToLower(strings.TrimSpace(site.BaseURL))
		changed := false
		switch {
		case strings.Contains(baseLower, "sandai.cn") || strings.Contains(baseLower, "sand.ai"):
			site.SupportedModels = []string{"magi-2"}
			site.AllowAnyModel = false
			if site.Priority <= 0 {
				site.Priority = 120
			}
			changed = true
		case isComflyHost(site.BaseURL):
			site.SupportedModels = filterModels(comflyModels)
			if site.ModelMapping == nil {
				site.ModelMapping = map[string]string{}
			}
			site.ModelMapping["doubao-seedream-5-0-flash-260915"] = "seedream-v5-flash"
			site.AllowAnyModel = false
			if site.Priority <= 0 {
				site.Priority = 100
			}
			changed = true
		case isSoonStudioHost(site.BaseURL):
			site.SupportedModels = filterModels(soonModels)
			if site.ModelMapping == nil {
				site.ModelMapping = map[string]string{}
			}
			site.ModelMapping["doubao-seedream-5-0-flash-260915"] = "Dola-Seedream-5.0-Flash"
			site.ModelMapping["minimax-h3-max"] = "MiniMax-H3-Max"
			site.ModelMapping["minimax-h3-image"] = "MiniMax-h3-image"
			site.AllowAnyModel = false
			if site.Priority <= 0 {
				site.Priority = 90
			}
			changed = true
		case strings.Contains(baseLower, "api.openai.com"):
			site.SupportedModels = filterModels(openaiModels)
			site.AllowAnyModel = false
			if site.Priority <= 0 {
				site.Priority = 85
			}
			changed = true
		default:
			if len(allowed) > 0 && len(site.SupportedModels) > 0 {
				cleaned, _ := FilterDiscoveredModelsForCatalog(site.SupportedModels, catalog)
				site.SupportedModels = cleaned
				changed = true
			}
		}
		if changed {
			_, _ = st.SaveAiProviderSite(site)
		}
	}
	return nil
}
