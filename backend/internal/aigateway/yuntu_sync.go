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

// SyncFromBeikeYuntu 从本地贝壳云图项目与 ~/.gemini/config/ai-media.env 读取模型渠道配置（仅只读来源）
func SyncFromBeikeYuntu(st *store.Store, overwriteExisting bool) (YuntuSyncReport, error) {
	var rep YuntuSyncReport
	home, _ := os.UserHomeDir()

	yuntuRoot := strings.TrimSpace(os.Getenv("BEIKE_YUNTU_ROOT"))
	if yuntuRoot == "" {
		yuntuRoot = filepath.Join(home, "Downloads", "贝壳云图")
	}
	workbenchDir := strings.TrimSpace(os.Getenv("BEIKE_WORKBENCH_DIR"))
	if workbenchDir == "" {
		workbenchDir = filepath.Join(home, "Library", "Application Support", "com.azhuo.workbench")
	}

	yuntuEnv := parseSimpleEnvFile(filepath.Join(yuntuRoot, ".env"))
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
	return rep, nil
}
