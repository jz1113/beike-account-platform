package aigateway

import (
	"hash/fnv"
	"os"
	"strings"

	"meituan-novel-backend/internal/store"
)

// JdVoicePersona 描述京东种草短视频 14 人男女素人音色池中的单个音色档案。
type JdVoicePersona struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Gender          string  `json:"gender"`          // female | male
	AgeGroup        string  `json:"ageGroup"`        // youth | adult | mature
	Style           string  `json:"style"`           // 声线与人设风格
	CategoryHint    string  `json:"categoryHint"`    // 适配类目提示
	PreferredEngine string  `json:"preferredEngine"` // minimax | doubao
	MiniMaxVoiceID  string  `json:"minimaxVoiceId"`
	DoubaoVoiceType string  `json:"doubaoVoiceType"`
	DefaultSpeed    float64 `json:"defaultSpeed"`
}

// BuiltinJdVideoVoicePool 返回 MiniMax 2.8 + 豆包 Seed-TTS 2.0 混编的 14 人男女素人音色池（8 女 + 6 男）。
// 每个槽位均绑定互不重复的 MiniMax voice_id 与豆包 voice_type，单边未配密钥时无缝回退至另一边专属音色。
func BuiltinJdVideoVoicePool() []JdVoicePersona {
	return []JdVoicePersona{
		{
			ID: "V-F01", Name: "元气运动学姐", Gender: "female", AgeGroup: "youth",
			Style: "语速轻快、有自然呼吸感", CategoryHint: "跑步鞋、卫衣、运动板鞋、冷帽",
			PreferredEngine: "minimax", MiniMaxVoiceID: "female-shaonv-jingpin", DoubaoVoiceType: "BV700_V2_streaming", DefaultSpeed: 1.04,
		},
		{
			ID: "V-F02", Name: "清冷分享学姐", Gender: "female", AgeGroup: "youth",
			Style: "真实克制、干净通透", CategoryHint: "轻量防晒衣、瑜伽服、日常卫衣",
			PreferredEngine: "doubao", MiniMaxVoiceID: "danya_xuejie", DoubaoVoiceType: "BV406_V2_streaming", DefaultSpeed: 1.0,
		},
		{
			ID: "V-F03", Name: "松弛通勤白领", Gender: "female", AgeGroup: "adult",
			Style: "生活化分享、无推销腔", CategoryHint: "冲锋衣、风衣夹克、羽绒服、包袋",
			PreferredEngine: "minimax", MiniMaxVoiceID: "female-chengshu-jingpin", DoubaoVoiceType: "BV009_streaming", DefaultSpeed: 1.0,
		},
		{
			ID: "V-F04", Name: "邻家实测女孩", Gender: "female", AgeGroup: "youth",
			Style: "亲和自然、贴近朋友安利", CategoryHint: "日常休闲鞋、保暖配饰、卫衣套装",
			PreferredEngine: "doubao", MiniMaxVoiceID: "female-tianmei-jingpin", DoubaoVoiceType: "BV405_streaming", DefaultSpeed: 1.02,
		},
		{
			ID: "V-F05", Name: "干脆户外玩家", Gender: "female", AgeGroup: "adult",
			Style: "干脆利落、重音清晰", CategoryHint: "软壳衣裤、徒步鞋、防风外套",
			PreferredEngine: "minimax", MiniMaxVoiceID: "female-yujie-jingpin", DoubaoVoiceType: "BV407_V2_streaming", DefaultSpeed: 1.03,
		},
		{
			ID: "V-F06", Name: "轻快好物种草妹", Gender: "female", AgeGroup: "youth",
			Style: "节奏灵动、生活切片感强", CategoryHint: "帽子围巾、运动袜、轻量背包",
			PreferredEngine: "doubao", MiniMaxVoiceID: "tianxin_xiaoling", DoubaoVoiceType: "BV007_streaming", DefaultSpeed: 1.05,
		},
		{
			ID: "V-F07", Name: "温和品质买手", Gender: "female", AgeGroup: "mature",
			Style: "温和耐听、细节控语气", CategoryHint: "长款羽绒服、棉服、居家好物",
			PreferredEngine: "minimax", MiniMaxVoiceID: "presenter_female", DoubaoVoiceType: "BV001_V2_streaming", DefaultSpeed: 0.98,
		},
		{
			ID: "V-F08", Name: "直率穿搭博主", Gender: "female", AgeGroup: "youth",
			Style: "有话直说、带真实感叹", CategoryHint: "抓绒卫衣、运动长裤、板鞋",
			PreferredEngine: "doubao", MiniMaxVoiceID: "qiaopi_mengmei", DoubaoVoiceType: "BV419_streaming", DefaultSpeed: 1.04,
		},
		{
			ID: "V-M01", Name: "阳光运动男生", Gender: "male", AgeGroup: "youth",
			Style: "干净利索、充满少年感", CategoryHint: "跑步鞋、篮球鞋、运动长裤、卫衣",
			PreferredEngine: "minimax", MiniMaxVoiceID: "male-qn-daxuesheng-jingpin", DoubaoVoiceType: "BV123_streaming", DefaultSpeed: 1.04,
		},
		{
			ID: "V-M02", Name: "清爽直白男生", Gender: "male", AgeGroup: "youth",
			Style: "不端不装、自然碎碎念", CategoryHint: "板鞋、防风夹克、连帽卫衣",
			PreferredEngine: "doubao", MiniMaxVoiceID: "chunzhen_xuedi", DoubaoVoiceType: "BV120_streaming", DefaultSpeed: 1.02,
		},
		{
			ID: "V-M03", Name: "硬核装备测评", Gender: "male", AgeGroup: "adult",
			Style: "沉稳可信、参数表达清晰", CategoryHint: "三合一冲锋衣、户外照明头灯、3C数码",
			PreferredEngine: "minimax", MiniMaxVoiceID: "male-qn-jingying-jingpin", DoubaoVoiceType: "BV701_V2_streaming", DefaultSpeed: 1.0,
		},
		{
			ID: "V-M04", Name: "沉稳户外老友", Gender: "male", AgeGroup: "adult",
			Style: "娓娓道来、真实体验口吻", CategoryHint: "徒步鞋、冲锋裤、露营工具",
			PreferredEngine: "doubao", MiniMaxVoiceID: "junlang_nanyou", DoubaoVoiceType: "BV008_streaming", DefaultSpeed: 0.99,
		},
		{
			ID: "V-M05", Name: "真诚通勤理工男", Gender: "male", AgeGroup: "adult",
			Style: "实话实说、去修饰感", CategoryHint: "男士羽绒服、工装长裤、通勤夹克",
			PreferredEngine: "minimax", MiniMaxVoiceID: "male-qn-qingse-jingpin", DoubaoVoiceType: "BV002_streaming", DefaultSpeed: 1.01,
		},
		{
			ID: "V-M06", Name: "稳重器物评测人", Gender: "male", AgeGroup: "mature",
			Style: "低沉厚实、有实操说服力", CategoryHint: "强光手电、户外电源、专业穿戴装备",
			PreferredEngine: "doubao", MiniMaxVoiceID: "presenter_male", DoubaoVoiceType: "BV107_streaming", DefaultSpeed: 0.98,
		},
	}
}

// FindJdVideoVoice 按音色槽位 ID 查找素人音色配置。
func FindJdVideoVoice(id string) (JdVoicePersona, bool) {
	target := strings.ToUpper(strings.TrimSpace(id))
	for _, p := range BuiltinJdVideoVoicePool() {
		if strings.ToUpper(p.ID) == target {
			return p, true
		}
	}
	return JdVoicePersona{}, false
}

// SelectJdVideoVoice 从 14 人音色池中按性别、年龄及同 SKU 历史防撞声策略挑选音色。
func SelectJdVideoVoice(gender string, ageGroup string, skuID string, slotIndex int, usedVoiceIDs []string, explicitVoicePoolID string) JdVoicePersona {
	if strings.TrimSpace(explicitVoicePoolID) != "" {
		if found, ok := FindJdVideoVoice(explicitVoicePoolID); ok {
			return found
		}
	}

	pool := BuiltinJdVideoVoicePool()
	normGender := strings.ToLower(strings.TrimSpace(gender))
	switch normGender {
	case "男", "male", "m":
		normGender = "male"
	case "女", "female", "f":
		normGender = "female"
	default:
		normGender = ""
	}

	usedSet := make(map[string]bool, len(usedVoiceIDs))
	for _, u := range usedVoiceIDs {
		if k := strings.ToUpper(strings.TrimSpace(u)); k != "" {
			usedSet[k] = true
		}
	}

	candidates := make([]JdVoicePersona, 0, len(pool))
	for _, p := range pool {
		if normGender != "" && p.Gender != normGender {
			continue
		}
		if !usedSet[strings.ToUpper(p.ID)] {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		for _, p := range pool {
			if !usedSet[strings.ToUpper(p.ID)] {
				candidates = append(candidates, p)
			}
		}
	}
	if len(candidates) == 0 && normGender != "" {
		for _, p := range pool {
			if p.Gender == normGender {
				candidates = append(candidates, p)
			}
		}
	}
	if len(candidates) == 0 {
		candidates = pool
	}

	normAge := strings.ToLower(strings.TrimSpace(ageGroup))
	if normAge != "" {
		ageFiltered := make([]JdVoicePersona, 0, len(candidates))
		for _, p := range candidates {
			if p.AgeGroup == normAge {
				ageFiltered = append(ageFiltered, p)
			}
		}
		if len(ageFiltered) > 0 {
			candidates = ageFiltered
		}
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(skuID)))
	if slotIndex < 1 {
		slotIndex = 1
	}
	idx := int(h.Sum32()+uint32(slotIndex-1)) % len(candidates)
	return candidates[idx]
}

// CheckTTSEngineAvailability 检查当前平台 MiniMax（Comfly/官方）与豆包 Seed-TTS 2.0 渠道是否已具备可用凭证。
func CheckTTSEngineAvailability(st *store.Store) (minimaxReady bool, doubaoReady bool) {
	if strings.TrimSpace(os.Getenv("VOLC_TTS_APPID")) != "" &&
		(strings.TrimSpace(os.Getenv("VOLC_TTS_TOKEN")) != "" || strings.TrimSpace(os.Getenv("VOLC_TTS_API_KEY")) != "") {
		doubaoReady = true
	}
	if st == nil {
		return minimaxReady, doubaoReady
	}
	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		return minimaxReady, doubaoReady
	}
	for _, s := range sites {
		if !s.Enabled {
			continue
		}
		proto := ResolveProtocol(s)
		if proto == "volc_tts" {
			if appID, tok, _ := parseVolcTTSCredentials(s.APIKey); appID != "" && tok != "" {
				doubaoReady = true
			}
			continue
		}
		if strings.TrimSpace(s.APIKey) == "" {
			continue
		}
		if proto == "minimax_cn" || isComflyHost(s.BaseURL) || siteSupportsExplicitModel(s, "speech-2.8-hd", []string{"speech-2.6-hd", "speech-02-hd"}) {
			minimaxReady = true
		}
	}
	return minimaxReady, doubaoReady
}
