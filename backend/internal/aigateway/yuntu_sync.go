package aigateway

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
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
	channels, err := readWorkbenchChannels(filepath.Join(workbenchDir, "azhuo.db"))
	if err != nil {
		return rep, err
	}
	for _, c := range channels {
		if strings.EqualFold(c.protocol, "fal") {
			continue // 与 Comfly 同域名的 Fal 通道不在本网关重复导入
		}
		apiKey, decErr := decryptVaultRef(secretMaterial, workbenchDir, c.keyRef)
		if decErr != nil || apiKey == "" {
			// 若为 AI_DRAWING_BASE_URL 同域名则回退 env key
			if strings.EqualFold(strings.TrimRight(c.baseURL, "/"), strings.TrimRight(yuntuEnv["AI_DRAWING_BASE_URL"], "/")) {
				apiKey = yuntuEnv["AI_DRAWING_API_KEY"]
				if apiKey == "" {
					apiKey = wbEnv["AI_DRAWING_API_KEY"]
				}
			}
		}
		protoMode := "openai_relay"
		region := "relay"
		if strings.Contains(strings.ToLower(c.baseURL), "api.openai.com") {
			protoMode = "auto"
			region = "global"
		}
		cleanBaseURL := strings.TrimRight(c.baseURL, "/")
		candidates = append(candidates, model.AiProviderSite{
			Name:            store.NormalizeDefaultSiteName(c.name, cleanBaseURL),
			BaseURL:         cleanBaseURL,
			APIKey:          store.SanitizeAPIKey(apiKey),
			ProtocolMode:    protoMode,
			Region:          region,
			SupportedModels: c.models,
			AllowAnyModel:   true,
			Priority:        c.priority,
			Enabled:         c.status == "enabled" && store.SanitizeAPIKey(apiKey) != "",
			Source:          "beike_yuntu",
			Remark:          "默认聚合接入渠道，支持全模型路由与换站直调",
		})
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

	// 3.5 AutoDL 云卡统一绘图 API 通道（显式配置了 CLOUD_BASE_URL / NVIDIA_SELFHOST_URL / MINIMAX_H3_BASE_URL 时同步写入）
	h3Base := ""
	for _, k := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL", "MINIMAX_H3_BASE_URL"} {
		if v := strings.TrimRight(strings.TrimSpace(os.Getenv(k)), "/"); v != "" {
			h3Base = v
			break
		}
	}
	if h3Base == "" {
		for _, k := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL", "MINIMAX_H3_BASE_URL"} {
			if v := strings.TrimRight(strings.TrimSpace(mediaEnv[k]), "/"); v != "" {
				h3Base = v
				break
			}
		}
	}
	h3Key := ""
	for _, k := range []string{"CLOUD_API_KEY", "MINIMAX_H3_API_KEY"} {
		if v := store.SanitizeAPIKey(os.Getenv(k)); v != "" {
			h3Key = v
			break
		}
		if v := store.SanitizeAPIKey(mediaEnv[k]); v != "" {
			h3Key = v
			break
		}
	}
	if h3Base != "" {
		candidates = append(candidates, model.AiProviderSite{
			Name:            "英伟达自建",
			BaseURL:         h3Base,
			APIKey:          h3Key,
			ProtocolMode:    "minimax_h3",
			Region:          "cn",
			SupportedModels: DefaultSelfHostModels(),
			AllowAnyModel:   false,
			Priority:        135,
			Enabled:         true,
			Source:          "beike_yuntu",
			Remark:          "AutoDL 云卡统一绘图 API 网关（:6006 / :8443），支持 MiniMax-H3-Image、MOSS-Image-SFT、Qwen-Image-2.1-Turbo、FLUX.2-klein-4B 四模型与 /v1/loras，支持 Bearer Key 鉴权",
		})
	}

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

	existingSites, err := st.ListAiProviderSites(false)
	if err != nil {
		return rep, err
	}
	byKey := map[string]model.AiProviderSite{}
	for _, s := range existingSites {
		// 用户显式配置的分组锁定或项目专属站点，绝不被自动同步默认渠道覆盖
		if strings.EqualFold(strings.TrimSpace(s.ScopeType), "project") || strings.TrimSpace(s.GroupName) != "" || s.LockModels {
			continue
		}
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
				cand.Enabled = old.Enabled
			}
			if _, sErr := st.SaveAiProviderSite(cand); sErr != nil {
				return rep, sErr
			} else {
				rep.UpdatedSites++
				rep.SiteNames = append(rep.SiteNames, cand.Name)
			}
			continue
		}
		if _, sErr := st.SaveAiProviderSite(cand); sErr != nil {
			return rep, sErr
		} else {
			rep.ImportedSites++
			rep.SiteNames = append(rep.SiteNames, cand.Name)
		}
	}
	_ = CalibrateProviderSites(st)
	return rep, nil
}

// EnsureMiniMaxH3DefaultSite 确保平台存在至少一条 AutoDL 云卡统一绘图 API 站点（已存在旧站时自动迁移名称、4模型清单与描述）
func EnsureMiniMaxH3DefaultSite(st *store.Store) error {
	if st == nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	mediaEnv := parseSimpleEnvFile(filepath.Join(home, ".gemini", "config", "ai-media.env"))
	explicitBase := ""
	for _, k := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL", "MINIMAX_H3_BASE_URL"} {
		if v := strings.TrimRight(strings.TrimSpace(os.Getenv(k)), "/"); v != "" {
			explicitBase = v
			break
		}
	}
	if explicitBase == "" {
		for _, k := range []string{"CLOUD_BASE_URL", "CLOUD_GPU_BASE_URL", "NVIDIA_SELFHOST_URL", "MINIMAX_H3_BASE_URL"} {
			if v := strings.TrimRight(strings.TrimSpace(mediaEnv[k]), "/"); v != "" {
				explicitBase = v
				break
			}
		}
	}
	explicitKey := ""
	for _, k := range []string{"CLOUD_API_KEY", "MINIMAX_H3_API_KEY"} {
		if v := store.SanitizeAPIKey(os.Getenv(k)); v != "" {
			explicitKey = v
			break
		}
		if v := store.SanitizeAPIKey(mediaEnv[k]); v != "" {
			explicitKey = v
			break
		}
	}

	sites, err := st.ListAiProviderSites(false)
	if err != nil {
		return err
	}
	defaultSelfHostModels := DefaultSelfHostModels()
	updatedRemark := "AutoDL 云卡统一绘图 API 网关（:6006 / :8443），支持 MiniMax-H3-Image、MOSS-Image-SFT、Qwen-Image-2.1-Turbo、FLUX.2-klein-4B 四模型与 /v1/loras，支持 Bearer Key 鉴权"
	for _, s := range sites {
		if ResolveProtocol(s) == "minimax_h3" {
			curBase := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
			needSave := false
			resetCheck := false
			if explicitBase != "" && (curBase == "http://127.0.0.1:6006" || IsMiniMaxH3SelfHostBase(curBase)) && explicitBase != curBase {
				s.BaseURL = explicitBase
				s.Enabled = true
				needSave = true
				resetCheck = true
			}
			if explicitKey != "" && !s.HasAPIKey {
				s.APIKey = explicitKey
				needSave = true
			}
			trimmedName := strings.TrimSpace(s.Name)
			if trimmedName == "" || trimmedName == "MiniMax-H3 自建推理" || trimmedName == "MiniMax-H3 自建" {
				s.Name = "英伟达自建"
				needSave = true
			}
			if strings.Contains(s.Remark, "MiniMax-H3-Image v2.0 推理服务") || strings.Contains(s.Remark, "自建双模型推理服务") {
				s.Remark = updatedRemark
				needSave = true
			}
			merged := mergeUniqueModelIDs(s.SupportedModels, defaultSelfHostModels)
			if len(merged) != len(s.SupportedModels) {
				s.SupportedModels = merged
				needSave = true
			}
			if needSave {
				_, saveErr := st.SaveAiProviderSite(s)
				if saveErr == nil && resetCheck {
					_ = st.UpdateAiSiteCheck(s.ID, "", "", s.SupportedModels)
				}
				return saveErr
			}
			return nil
		}
	}
	h3Base := explicitBase
	enabled := explicitBase != ""
	if h3Base == "" {
		h3Base = "http://127.0.0.1:6006"
	}
	_, err = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "英伟达自建",
		BaseURL:         h3Base,
		APIKey:          explicitKey,
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: defaultSelfHostModels,
		AllowAnyModel:   false,
		Priority:        135,
		Enabled:         enabled,
		Source:          "beike_yuntu",
		Remark:          updatedRemark,
	})
	return err
}

// HasExplicitSelfHostConfig 判断环境变量或 ~/.gemini/config/ai-media.env 中是否显式配置了自建推理地址
func HasExplicitSelfHostConfig() bool {
	keys := []string{
		"CLOUD_BASE_URL",
		"CLOUD_GPU_BASE_URL",
		"NVIDIA_SELFHOST_URL",
		"MINIMAX_H3_BASE_URL",
		"MINIMAX_H3_SELFHOST_URL",
		"QWEN_IMAGE_SELFHOST_URL",
		"QWEN_IMAGE_BASE_URL",
	}
	for _, k := range keys {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	home, _ := os.UserHomeDir()
	mediaEnv := parseSimpleEnvFile(filepath.Join(home, ".gemini", "config", "ai-media.env"))
	for _, k := range keys {
		if strings.TrimSpace(mediaEnv[k]) != "" {
			return true
		}
	}
	return false
}

// EnsureOfficialVendorSites 幂等补齐平台在用全部 15 家模型厂商的官方直连接口配置（已有站点保留不动，未配置密钥的官方接口以待配密钥停用态入库）
func EnsureOfficialVendorSites(st *store.Store) error {
	if st == nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	mediaEnv := parseSimpleEnvFile(filepath.Join(home, ".gemini", "config", "ai-media.env"))

	extractHost := func(rawURL string) string {
		u, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil {
			return ""
		}
		return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	}

	existingSites, err := st.ListAiProviderSites(false)
	if err != nil {
		return err
	}
	existingByHost := make(map[string]model.AiProviderSite, len(existingSites))
	for _, s := range existingSites {
		if h := extractHost(s.BaseURL); h != "" {
			if _, exists := existingByHost[h]; !exists {
				existingByHost[h] = s
			}
		}
	}

	type officialVendorSpec struct {
		hosts   []string
		envKeys []string
		site    model.AiProviderSite
	}
	specs := []officialVendorSpec{
		{
			hosts:   []string{"api.openai.com"},
			envKeys: []string{"OPENAI_API_KEY"},
			site: model.AiProviderSite{
				Name:            "OpenAI",
				BaseURL:         "https://api.openai.com",
				ProtocolMode:    "auto",
				Region:          "global",
				SupportedModels: []string{"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "gpt-image-2"},
				Priority:        85,
				Remark:          "OpenAI 官方直连网关（对话与 GPT-Image 系列）",
			},
		},
		{
			hosts:   []string{"api.sandai.cn", "api.sand.ai"},
			envKeys: []string{"SAND_API_KEY"},
			site: model.AiProviderSite{
				Name:            "Sand AI",
				BaseURL:         "https://api.sandai.cn",
				ProtocolMode:    "sandai_cn",
				Region:          "cn",
				SupportedModels: []string{"magi-2"},
				Priority:        120,
				Remark:          "Sand AI 中国官方站，专用于 MAGI-2 视频生成与素材上传",
			},
		},
		{
			hosts:   []string{"api.anthropic.com"},
			envKeys: []string{"ANTHROPIC_API_KEY"},
			site: model.AiProviderSite{
				Name:            "Anthropic",
				BaseURL:         "https://api.anthropic.com",
				ProtocolMode:    "anthropic",
				Region:          "global",
				SupportedModels: []string{"claude-fable-5-2", "claude-haiku-5-5"},
				Priority:        80,
				Remark:          "Anthropic Messages 官方直连通道（Claude 系列）",
			},
		},
		{
			hosts:   []string{"generativelanguage.googleapis.com", "aiplatform.googleapis.com"},
			envKeys: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"},
			site: model.AiProviderSite{
				Name:            "Google Gemini",
				BaseURL:         "https://generativelanguage.googleapis.com",
				ProtocolMode:    "gemini",
				Region:          "global",
				SupportedModels: []string{"gemini-4-neon", "gemini-4-hydrogen", "gemini-4-argon", "gemini-nano-banana-3", "gemini-nano-banana-3-2k", "gemini-nano-banana-3-4k", "gemini-nano-banana-3-8k", "gemini-nano-banana-2.1", "gemini-nano-banana-2.1-2k", "gemini-nano-banana-2.1-4k", "gemini-3.1-flash-image-preview", "gemini-omni-1.2-flash"},
				Priority:        80,
				Remark:          "Google Gemini 官方直连通道（对话 / Nano Banana / Omni 视频）",
			},
		},
		{
			hosts:   []string{"dashscope.aliyuncs.com", "dashscope-intl.aliyuncs.com", "dashscope-us.aliyuncs.com"},
			envKeys: []string{"DASHSCOPE_API_KEY"},
			site: model.AiProviderSite{
				Name:            "阿里云百炼",
				BaseURL:         "https://dashscope.aliyuncs.com",
				ProtocolMode:    "dashscope",
				Region:          "cn",
				SupportedModels: []string{"qwen3.8-max", "qwen-image-3", "qwen-image-2.1-turbo", "wan3.0-video", "wan3.0-video-prime"},
				Priority:        80,
				Remark:          "阿里云百炼通义千问 / Qwen Image / Wan 视频官方直连通道",
			},
		},
		{
			hosts:   []string{"ark.cn-beijing.volces.com", "ark.cn-shanghai.volces.com", "ark.ap-southeast.volces.com"},
			envKeys: []string{"ARK_API_KEY", "VOLC_ARK_API_KEY"},
			site: model.AiProviderSite{
				Name:            "火山方舟 Ark",
				BaseURL:         "https://ark.cn-beijing.volces.com/api/v3",
				ProtocolMode:    "volc_ark",
				Region:          "cn",
				SupportedModels: []string{"seedream-v5.5", "doubao-seedream-5-0-flash-260915", "doubao-seedance-2.5-flash", "doubao-seedance-2.5", "doubao-seedance-2-0-260128", "doubao-seedance-2-0-fast-260128", "doubao-seedance-2.0-mini"},
				Priority:        80,
				Remark:          "字节跳动火山方舟豆包 Seedream 生图与 Seedance 视频官方通道",
			},
		},
		{
			hosts:   []string{"api.deepseek.com"},
			envKeys: []string{"DEEPSEEK_API_KEY"},
			site: model.AiProviderSite{
				Name:            "DeepSeek",
				BaseURL:         "https://api.deepseek.com",
				ProtocolMode:    "auto",
				Region:          "cn",
				SupportedModels: []string{"deepseek-v4.1-flash-1017"},
				Priority:        80,
				Remark:          "DeepSeek 官方直连对话接口",
			},
		},
		{
			hosts:   []string{"api.minimaxi.com", "api.minimax.cn", "api.minimax.io"},
			envKeys: []string{"MINIMAX_API_KEY"},
			site: model.AiProviderSite{
				Name:            "MiniMax",
				BaseURL:         "https://api.minimaxi.com",
				ProtocolMode:    "minimax_cn",
				Region:          "cn",
				SupportedModels: []string{"minimax-h3-image", "minimax-h3-max", "speech-2.8-hd"},
				Priority:        80,
				Remark:          "MiniMax 生图、视频与语音合成官方直连通道",
			},
		},
		{
			hosts:   []string{"openspeech.bytedance.com"},
			envKeys: []string{"VOLC_TTS_TOKEN", "VOLC_TTS_API_KEY"},
			site: model.AiProviderSite{
				Name:            "火山豆包语音 TTS",
				BaseURL:         "https://openspeech.bytedance.com",
				ProtocolMode:    "volc_tts",
				Region:          "cn",
				SupportedModels: []string{"doubao-seed-tts-2.0"},
				Priority:        85,
				Remark:          "字节跳动火山引擎豆包语音合成官方通道（api_key 填写 AppID:AccessToken 或配合 VOLC_TTS_APPID/VOLC_TTS_TOKEN）",
			},
		},
		{
			hosts:   []string{"api.x.ai"},
			envKeys: []string{"XAI_API_KEY"},
			site: model.AiProviderSite{
				Name:            "xAI",
				BaseURL:         "https://api.x.ai",
				ProtocolMode:    "auto",
				Region:          "global",
				SupportedModels: []string{"grok-4.7"},
				Priority:        80,
				Remark:          "xAI Grok 官方直连通道",
			},
		},
		{
			hosts:   []string{"api-beijing.klingai.com", "api.klingai.com", "api-singapore.klingai.com"},
			envKeys: []string{"KLING_API_KEY"},
			site: model.AiProviderSite{
				Name:            "快手可灵",
				BaseURL:         "https://api-beijing.klingai.com",
				ProtocolMode:    "kling",
				Region:          "cn",
				SupportedModels: []string{"kling-4.0"},
				Priority:        80,
				Remark:          "快手可灵 Kling 视频生成官方直连通道",
			},
		},
		{
			hosts:   []string{"api.vidu.cn", "api.vidu.com"},
			envKeys: []string{"VIDU_API_KEY"},
			site: model.AiProviderSite{
				Name:            "生数 Vidu",
				BaseURL:         "https://api.vidu.cn",
				ProtocolMode:    "vidu",
				Region:          "cn",
				SupportedModels: []string{"viduq4-preview"},
				Priority:        80,
				Remark:          "生数科技 Vidu 视频生成官方直连通道",
			},
		},
		{
			hosts:   []string{"open.bigmodel.cn"},
			envKeys: []string{"ZHIPU_API_KEY", "BIGMODEL_API_KEY"},
			site: model.AiProviderSite{
				Name:            "智谱 AI",
				BaseURL:         "https://open.bigmodel.cn/api/paas/v4",
				ProtocolMode:    "zhipu",
				Region:          "cn",
				SupportedModels: []string{"glm-5.3-flash", "glm-5.3"},
				Priority:        80,
				Remark:          "智谱 BigModel v4 官方直连通道",
			},
		},
		{
			hosts:   []string{"api.moonshot.cn", "api.moonshot.ai"},
			envKeys: []string{"MOONSHOT_API_KEY", "KIMI_API_KEY"},
			site: model.AiProviderSite{
				Name:            "月之暗面 Kimi",
				BaseURL:         "https://api.moonshot.cn",
				ProtocolMode:    "auto",
				Region:          "cn",
				SupportedModels: []string{"kimi-k3.1-pro"},
				Priority:        80,
				Remark:          "月之暗面 Moonshot Kimi 官方直连通道",
			},
		},
		{
			hosts:   []string{"api.llama.com"},
			envKeys: []string{"LLAMA_API_KEY", "META_API_KEY"},
			site: model.AiProviderSite{
				Name:            "Meta AI",
				BaseURL:         "https://api.llama.com/compat/v1",
				ProtocolMode:    "auto",
				Region:          "global",
				SupportedModels: []string{"muse-wonder-1.0"},
				Priority:        80,
				Remark:          "Meta Llama / Muse 官方兼容直连通道",
			},
		},
	}

	resolveEnvKey := func(keys []string) string {
		for _, k := range keys {
			if v := store.SanitizeAPIKey(os.Getenv(k)); v != "" {
				return v
			}
			if v := store.SanitizeAPIKey(mediaEnv[k]); v != "" {
				return v
			}
		}
		return ""
	}

	for _, spec := range specs {
		var matched *model.AiProviderSite
		for _, h := range spec.hosts {
			if s, ok := existingByHost[h]; ok {
				copied := s
				matched = &copied
				break
			}
		}
		if matched != nil {
			if strings.EqualFold(strings.TrimSpace(matched.Source), "official_preset") && !matched.LockModels {
				seen := make(map[string]bool, len(matched.SupportedModels))
				merged := append([]string(nil), matched.SupportedModels...)
				for _, m := range matched.SupportedModels {
					seen[strings.ToLower(strings.TrimSpace(m))] = true
				}
				added := false
				for _, m := range spec.site.SupportedModels {
					key := strings.ToLower(strings.TrimSpace(m))
					if key != "" && !seen[key] {
						seen[key] = true
						merged = append(merged, m)
						added = true
					}
				}
				if added {
					matched.SupportedModels = merged
					if _, saveErr := st.SaveAiProviderSite(*matched); saveErr != nil {
						return saveErr
					}
				}
			}
			continue
		}
		cand := spec.site
		cand.APIKey = resolveEnvKey(spec.envKeys)
		cand.Enabled = cand.APIKey != ""
		cand.AllowAnyModel = false
		cand.Source = "official_preset"
		if _, saveErr := st.SaveAiProviderSite(cand); saveErr != nil {
			return saveErr
		}
		if h := extractHost(cand.BaseURL); h != "" {
			existingByHost[h] = cand
		}
	}
	return nil
}

// FilterDiscoveredModelsForCatalog 将上游返回的原始模型列表收敛并映射为平台 43 标准模型 ID 清单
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
	sites, err := st.ListAiProviderSites(false)
	if err != nil {
		return err
	}
	catalog, _ := st.ListAiModels()
	allowed := make(map[string]string, len(catalog))
	for _, m := range catalog {
		allowed[strings.ToLower(strings.TrimSpace(m.ModelID))] = m.ModelID
	}

	comflyModels := []string{
		"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol", "gemini-4-neon", "gemini-4-hydrogen", "gemini-4-argon",
		"claude-fable-5-2", "claude-haiku-5-5", "grok-4.7", "muse-wonder-1.0",
		"deepseek-v4.1-flash-1017", "kimi-k3.1-pro", "qwen3.8-max", "glm-5.3-flash", "glm-5.3",
		"wan3.0-video", "wan3.0-video-prime", "kling-4.0", "minimax-h3-max", "doubao-seedance-2.5", "doubao-seedance-2-0-260128",
		"doubao-seedance-2-0-fast-260128", "doubao-seedance-2.0-mini", "viduq4-preview",
		"gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst",
		"gpt-image-2", "gemini-nano-banana-3", "gemini-nano-banana-3-2k", "gemini-nano-banana-3-4k", "gemini-nano-banana-3-8k",
		"gemini-nano-banana-2.1", "gemini-nano-banana-2.1-2k", "gemini-nano-banana-2.1-4k",
		"gemini-3.1-flash-image-preview", "seedream-v5.5", "doubao-seedream-5-0-flash-260915", "speech-2.8-hd",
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
		isGroupOrProjectLocked := site.LockModels || strings.TrimSpace(site.GroupName) != "" || strings.EqualFold(strings.TrimSpace(site.ScopeType), "project")
		changed := false
		switch {
		case ResolveProtocol(site) == "minimax_h3":
			if len(site.SupportedModels) == 0 {
				site.SupportedModels = filterModels(DefaultSelfHostModels())
				if len(site.SupportedModels) == 0 {
					site.SupportedModels = DefaultSelfHostModels()
				}
			} else if len(allowed) > 0 {
				cleaned, _ := FilterDiscoveredModelsForCatalog(site.SupportedModels, catalog)
				if len(cleaned) > 0 {
					site.SupportedModels = cleaned
				}
			}
			site.AllowAnyModel = false
			if site.Priority <= 0 {
				site.Priority = 135
			}
			changed = true
		case isGroupOrProjectLocked:
			// 已配置分组/项目隔离的站点严禁被全站模型清单覆写；Gemini 生图组同步追加 Nano Banana 3 三档型号后规范化
			if isComflyHost(site.BaseURL) && strings.TrimSpace(site.GroupName) == "Gemini生图组" {
				hasBanana := false
				seen := make(map[string]bool, len(site.SupportedModels))
				for _, m := range site.SupportedModels {
					low := strings.ToLower(strings.TrimSpace(m))
					seen[low] = true
					if strings.Contains(low, "gemini-nano-banana-2.1") {
						hasBanana = true
					}
				}
				if hasBanana {
					for _, nb3 := range []string{"gemini-nano-banana-3", "gemini-nano-banana-3-2k", "gemini-nano-banana-3-4k"} {
						if !seen[nb3] {
							site.SupportedModels = append(site.SupportedModels, nb3)
						}
					}
				}
			}
			if len(allowed) > 0 && len(site.SupportedModels) > 0 {
				cleaned, _ := FilterDiscoveredModelsForCatalog(site.SupportedModels, catalog)
				if len(cleaned) > 0 {
					site.SupportedModels = cleaned
				}
			}
			if site.LockModels {
				site.AllowAnyModel = false
			}
			if isComflyHost(site.BaseURL) {
				if site.ModelMapping == nil {
					site.ModelMapping = map[string]string{}
				}
				if _, ok := site.ModelMapping["doubao-seedream-5-0-flash-260915"]; !ok {
					site.ModelMapping["doubao-seedream-5-0-flash-260915"] = "seedream-v5-flash"
				}
				if _, ok := site.ModelMapping["kling-4.0"]; !ok {
					site.ModelMapping["kling-4.0"] = "kling-video-4.0"
				}
				if _, ok := site.ModelMapping["minimax-h3-max"]; !ok {
					site.ModelMapping["minimax-h3-max"] = "MiniMax-H3"
				}
			} else if isSoonStudioHost(site.BaseURL) {
				if site.ModelMapping == nil {
					site.ModelMapping = map[string]string{}
				}
				if _, ok := site.ModelMapping["doubao-seedream-5-0-flash-260915"]; !ok {
					site.ModelMapping["doubao-seedream-5-0-flash-260915"] = "Dola-Seedream-5.0-Flash"
				}
				if _, ok := site.ModelMapping["minimax-h3-max"]; !ok {
					site.ModelMapping["minimax-h3-max"] = "MiniMax-H3-Max"
				}
				if _, ok := site.ModelMapping["minimax-h3-image"]; !ok {
					site.ModelMapping["minimax-h3-image"] = "MiniMax-h3-image"
				}
			}
			changed = true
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
			site.ModelMapping["kling-4.0"] = "kling-video-4.0"
			site.ModelMapping["minimax-h3-max"] = "MiniMax-H3"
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
			if err := st.CalibrateAiSiteModels(site); err != nil {
				return err
			}
		}
	}
	return nil
}
