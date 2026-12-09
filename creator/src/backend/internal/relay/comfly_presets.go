package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"errors"
	"math"
	"regexp"
	"strings"
)

type comflyPresetEntry struct {
	ModelID     string
	Name        string
	Vendor      string
	Modality    string
	Description string
	Badge       string
	InMicros    int64
	OutMicros   int64
	UnitMicros  int64
	InPoints    int64
	OutPoints   int64
	UnitPoints  int64
}

var tokenBoundaryOSeriesRe = regexp.MustCompile(`(?:^|[^a-z0-9])o[134](?:$|[^a-z0-9])`)
var tokenBoundaryYiRe = regexp.MustCompile(`(?:^|[^a-z0-9])yi(?:[-_]|$)`)
var tokenBoundaryMjRe = regexp.MustCompile(`(?:^|[^a-z0-9])mj(?:[-_]|v\d|$)`)
var tokenBoundaryWanRe = regexp.MustCompile(`(?:^|[^a-z0-9])wan(?:x|[-_.]?\d)`)

// InferVendorByModel 根据模型 ID 与可选厂商提示推断归属厂商 ID（与前端 modelSorting 保持一致）。
func InferVendorByModel(modelID, hint string) string {
	clean := strings.TrimSpace(modelID)
	if trimmedHint := strings.ToLower(strings.TrimSpace(hint)); trimmedHint != "" && trimmedHint != "custom" && trimmedHint != "other" {
		switch trimmedHint {
		case "gpt":
			return "openai"
		case "claude":
			return "anthropic"
		case "gemini":
			return "google"
		case "grok":
			return "xai"
		case "kling":
			return "kuaishou"
		case "qwen":
			return "alibaba"
		case "doubao", "jimeng":
			return "bytedance"
		case "bfl":
			return "flux"
		case "shengshu":
			return "vidu"
		case "kimi":
			return "moonshot"
		case "muse", "llama":
			return "meta"
		case "glm", "chatglm":
			return "zhipu"
		default:
			return trimmedHint
		}
	}
	lower := strings.ToLower(clean)
	lower = strings.TrimPrefix(lower, "cloud:")
	lower = strings.TrimPrefix(lower, "net-")
	lower = strings.TrimPrefix(lower, "fal-ai/")
	lower = strings.TrimPrefix(lower, "openai/")

	switch {
	case lower == "magi-2":
		return "sandai"
	case strings.Contains(lower, "claude") || strings.Contains(lower, "anthropic"):
		return "anthropic"
	case strings.Contains(lower, "gemini") || strings.Contains(lower, "imagen") || strings.Contains(lower, "veo") || strings.Contains(lower, "banana") || strings.Contains(lower, "omni_flash") || strings.Contains(lower, "omni-flash") || strings.Contains(lower, "gemma") || strings.Contains(lower, "palm"):
		return "google"
	case strings.Contains(lower, "gpt") || strings.Contains(lower, "dall") || strings.Contains(lower, "sora") || strings.Contains(lower, "whisper") || strings.HasPrefix(lower, "tts-") || strings.Contains(lower, "chatgpt") || tokenBoundaryOSeriesRe.MatchString(lower):
		return "openai"
	case strings.Contains(lower, "grok") || strings.Contains(lower, "xai"):
		return "xai"
	case strings.Contains(lower, "deepseek"):
		return "deepseek"
	case strings.Contains(lower, "kimi") || strings.Contains(lower, "moonshot"):
		return "moonshot"
	case strings.Contains(lower, "seedream") || strings.Contains(lower, "seedance") || strings.Contains(lower, "doubao") || strings.Contains(lower, "jimeng") || strings.Contains(lower, "bytedance"):
		return "bytedance"
	case strings.Contains(lower, "qwen") || strings.Contains(lower, "qwq") || strings.Contains(lower, "tongyi") || strings.Contains(lower, "cosyvoice") || strings.Contains(lower, "sambert") || strings.Contains(lower, "z-image") || tokenBoundaryWanRe.MatchString(lower):
		return "alibaba"
	case strings.Contains(lower, "flux") || strings.Contains(lower, "bfl"):
		return "flux"
	case strings.Contains(lower, "midjourney") || strings.Contains(lower, "niji") || tokenBoundaryMjRe.MatchString(lower):
		return "midjourney"
	case strings.Contains(lower, "kling") || strings.Contains(lower, "kolors") || strings.Contains(lower, "keling") || strings.Contains(lower, "kuaishou"):
		return "kuaishou"
	case strings.Contains(lower, "minimax") || strings.Contains(lower, "hailuo") || strings.Contains(lower, "abab") || strings.HasPrefix(lower, "speech-") || strings.HasPrefix(lower, "music-0"):
		return "minimax"
	case strings.Contains(lower, "vidu") || strings.Contains(lower, "shengshu"):
		return "vidu"
	case strings.Contains(lower, "glm") || strings.Contains(lower, "cogview") || strings.Contains(lower, "cogvideo") || strings.Contains(lower, "cogagent") || strings.Contains(lower, "zhipu"):
		return "zhipu"
	case strings.Contains(lower, "llama") || strings.Contains(lower, "muse") || strings.Contains(lower, "meta"):
		return "meta"
	case strings.Contains(lower, "mimo") || strings.Contains(lower, "xiaomi"):
		return "xiaomi"
	case strings.Contains(lower, "suno") || strings.Contains(lower, "chirp"):
		return "suno"
	case strings.Contains(lower, "runway") || strings.Contains(lower, "gen-3") || strings.Contains(lower, "gen-4") || strings.Contains(lower, "gen3") || strings.Contains(lower, "gen4"):
		return "runway"
	case strings.Contains(lower, "luma") || strings.Contains(lower, "dream-machine") || strings.Contains(lower, "ray-2") || strings.Contains(lower, "ray2"):
		return "luma"
	case strings.Contains(lower, "pika"):
		return "pika"
	case strings.Contains(lower, "ideogram"):
		return "ideogram"
	case strings.Contains(lower, "recraft"):
		return "recraft"
	case strings.Contains(lower, "sd3") || strings.Contains(lower, "sd-3") || strings.Contains(lower, "sdxl") || strings.Contains(lower, "stable-diffusion") || strings.Contains(lower, "stability"):
		return "stability"
	case strings.Contains(lower, "hunyuan"):
		return "hunyuan"
	case strings.Contains(lower, "eleven"):
		return "elevenlabs"
	case strings.Contains(lower, "mistral") || strings.Contains(lower, "pixtral") || strings.Contains(lower, "codestral"):
		return "mistral"
	case strings.Contains(lower, "stepfun") || strings.HasPrefix(lower, "step-"):
		return "stepfun"
	case strings.Contains(lower, "ernie") || strings.Contains(lower, "wenxin") || strings.Contains(lower, "baidu"):
		return "baidu"
	case strings.Contains(lower, "baichuan"):
		return "baichuan"
	case strings.Contains(lower, "sensenova") || strings.Contains(lower, "sensechat") || strings.Contains(lower, "intern"):
		return "sensenova"
	case tokenBoundaryYiRe.MatchString(lower):
		return "yi"
	case strings.Contains(lower, "topaz"):
		return "topaz"
	case strings.Contains(lower, "tripo"):
		return "tripo"
	case strings.Contains(lower, "meshy"):
		return "meshy"
	default:
		return "other"
	}
}

// ComflyPresetCatalog 返回平台全部 45 款主力模型预置目录，Comfly 在售模型按「1 算力 = 1.2 元人民币」精准折算采购成本。
func ComflyPresetCatalog() []comflyPresetEntry {
	chat := func(id, name, vendor, desc, badge string, inYuan, outYuan float64, inPts, outPts int64) comflyPresetEntry {
		return comflyPresetEntry{
			ModelID: id, Name: name, Vendor: vendor, Modality: "multimodal",
			Description: desc, Badge: badge,
			InMicros:  int64(math.Round(inYuan * float64(relaydomain.MicrosPerYuan))),
			OutMicros: int64(math.Round(outYuan * float64(relaydomain.MicrosPerYuan))),
			InPoints:  inPts, OutPoints: outPts,
		}
	}
	unit := func(id, name, vendor, modality, desc, badge string, costYuan float64, pts int64) comflyPresetEntry {
		return comflyPresetEntry{
			ModelID: id, Name: name, Vendor: vendor, Modality: modality,
			Description: desc, Badge: badge,
			UnitMicros: int64(math.Round(costYuan * float64(relaydomain.MicrosPerYuan))),
			UnitPoints: pts,
		}
	}
	return []comflyPresetEntry{
		// ── 多模态对话（15）：Comfly 报价(฿/K) × 1200 = ¥/1M tokens
		chat("gpt-6.2-sol", "GPT-6.2 Sol", "openai", "OpenAI GPT-6.2 Sol 旗舰多模态推理", "旗舰主力", 2.40, 12.00, 38, 225),
		chat("gpt-6.1-terra", "GPT-6.1 Terra", "openai", "OpenAI GPT-6.1 Terra 均衡推理多模态", "", 1.20, 6.00, 18, 90),
		chat("gpt-6.1-sol", "GPT-6.1 Sol", "openai", "OpenAI GPT-6.1 Sol 高性能多模态", "", 2.40, 12.00, 36, 180),
		chat("gemini-4-neon", "Gemini 4 Neon", "google", "Google Gemini 4 Neon 高速全模态（Comfly t3 组）", "多模态推理", 14.40, 72.00, 210, 1030),
		chat("gemini-4-hydrogen", "Gemini 4 Hydrogen", "google", "Google Gemini 4 Hydrogen 均衡深度思考", "", 3.60, 18.00, 55, 260),
		chat("gemini-4-argon", "Gemini 4 Argon", "google", "Google Gemini 4 Argon 旗舰长上下文推理", "", 9.60, 48.00, 140, 690),
		chat("claude-fable-5-2", "Claude Fable 5.2", "anthropic", "Anthropic Claude Fable 5.2 长程创作与编程旗舰", "创作编程", 19.20, 96.00, 280, 1380),
		chat("claude-haiku-5-5", "Claude Haiku 5.5", "anthropic", "Anthropic Claude Haiku 5.5 极速响应", "", 0.24, 1.20, 15, 75),
		chat("grok-4.7", "Grok 4.7", "xai", "xAI Grok 4.7 多模态", "多模态", 2.40, 7.20, 36, 108),
		chat("muse-wonder-1.0", "Muse Wonder 1.0", "meta", "Meta Muse Wonder 1.0 多模态", "", 33.60, 168.00, 485, 2420),
		chat("deepseek-v4.1-flash-1017", "DeepSeek V4.1 Flash", "deepseek", "DeepSeek V4.1 Flash (1017) 深度思考与高性价比推理", "高性价比", 2.40, 9.60, 36, 140),
		chat("kimi-k3.1-pro", "Kimi K3.1 Pro", "moonshot", "月之暗面 Kimi K3.1 Pro 长上下文思考", "", 15.60, 81.588, 225, 1170),
		chat("qwen3.8-max", "Qwen 3.8 Max", "alibaba", "通义千问 3.8 Max 旗舰中文与视觉推理", "通义旗舰", 14.40, 43.20, 210, 620),
		chat("glm-5.3-flash", "GLM-5.3-Flash", "zhipu", "智谱 AI GLM-5.3-Flash 高速多模态", "", 0.48, 1.68, 12, 45),
		chat("glm-5.3", "GLM-5.3", "zhipu", "智谱 AI GLM-5.3 旗舰全能多模态", "", 9.60, 33.60, 140, 485),

		// ── 图像生成（18）
		unit("gpt-image-2.6-flare", "GPT-Image-2.6 Flare", "openai", "image", "OpenAI GPT-Image-2.6 Flare 高速商业生图与最多 16 图编辑", "2.6 旗舰", 0.12, 2),
		unit("gpt-image-2.6-sunburst", "GPT-Image-2.6 Sunburst", "openai", "image", "OpenAI GPT-Image-2.6 Sunburst 高精度生图与编辑（≤4K）", "2.6 精绘", 0.12, 2),
		unit("gpt-image-2.5-flare", "GPT-Image-2.5 Flare", "openai", "image", "OpenAI GPT-Image-2.5 Flare，支持 low~max 画质与多参考图编辑", "2.5 旗舰", 0.18, 3),
		unit("gpt-image-2.5-sunburst", "GPT-Image-2.5 Sunburst", "openai", "image", "OpenAI GPT-Image-2.5 Sunburst，支持高精度生图与编辑", "2.5", 0.18, 3),
		unit("gpt-image-2", "GPT-Image-2", "openai", "image", "OpenAI GPT-Image-2 标准商业生图与多图编辑模型", "", 0.072, 2),
		unit("gemini-nano-banana-3-4k", "Nano Banana 3 4K", "google", "image", "Google Gemini Nano Banana 3 4K 超清生图与智能修图", "3.0 4K", 0.36, 6),
		unit("gemini-nano-banana-3-2k", "Nano Banana 3 2K", "google", "image", "Google Gemini Nano Banana 3 2K 高清生图与智能修图", "3.0 2K", 0.24, 4),
		unit("gemini-nano-banana-3", "Nano Banana 3", "google", "image", "Google Gemini Nano Banana 3 新一代高精度生图（1K/2K/4K）", "3.0 新一代", 0.24, 4),
		unit("gemini-nano-banana-2.1", "Nano Banana 2.1", "google", "image", "Google Gemini Nano Banana 2.1 高效主力生图（1K/2K/4K）", "2.1 主力", 0.24, 4),
		unit("gemini-nano-banana-2.1-4k", "Nano Banana 2.1 4K", "google", "image", "Google Gemini Nano Banana 2.1 4K 超清固定档位通道", "", 0.24, 4),
		unit("gemini-nano-banana-2.1-2k", "Nano Banana 2.1 2K", "google", "image", "Google Gemini Nano Banana 2.1 2K 高清固定档位通道", "", 0.24, 4),
		unit("minimax-h3-image", "MiniMax-H3-Image", "minimax", "image", "MiniMax H3 生图与最多 16 张参考图编辑", "", 0.10, 2),
		unit("moss-image-sft", "MOSS-Image-SFT", "openmoss", "image", "MOSS-Image-SFT 精确中英文渲染、JSON Layout 排版与多图指令编辑", "云卡精排", 0.05, 1),
		unit("seedream-v5.5", "Seedream 5.5", "bytedance", "image", "字节即梦 Seedream 5.5 旗舰生图与多图参考（含 PE 优化）", "即梦旗舰", 0.190332, 3),
		unit("doubao-seedream-5-0-flash-260915", "Seedream 5.0 Flash", "bytedance", "image", "火山方舟 Seedream 5.0 Flash 高速生图与编辑模型", "", 0.156744, 3),
		unit("qwen-image-3", "Qwen Image 3", "alibaba", "image", "通义千问 Qwen Image 3 文生图与多参考图编辑", "", 0.15, 3),
		unit("qwen-image-2.1-turbo", "Qwen-Image-2.1-Turbo", "alibaba", "image", "开源通义千问 Qwen-Image-2.1-Turbo 4步极速文生图与多图编辑", "云卡极速", 0.05, 1),
		unit("flux.2-klein-4b", "FLUX.2-klein-4B", "bfl", "image", "Black Forest Labs FLUX.2-klein-4B 4步高速轻量化文生图与局部编辑", "云卡4步", 0.04, 1),

		// ── 视频生成（12）
		unit("gemini-omni-1.2-flash", "Gemini Omni 1.2 Flash", "google", "video", "全模态视频生成 · 文生/首尾帧/全能参考/编辑/延长", "", 0.60, 10),
		unit("wan3.0-video", "Wan 3.0", "alibaba", "video", "通义万相 3.0 旗舰音画视频，支持 prompt_extend", "万相旗舰", 0.72, 14),
		unit("wan3.0-video-prime", "Wan 3.0 Prime", "alibaba", "video", "通义万相 3.0 高速版，支持文生、图生与参考生视频", "", 1.08, 17),
		unit("magi-2", "MAGI-2", "sandai", "video", "Sand AI MAGI-2 原生音画同步视频（4-30s 1080P，含 enhancePrompt）", "音画同步", 0.80, 12),
		unit("kling-4.0", "Kling 4.0", "kuaishou", "video", "可灵 4.0 文生、图生、全能参考与视频编辑", "", 1.20, 18),
		unit("minimax-h3-max", "MiniMax-H3-Max", "minimax", "video", "MiniMax H3 Max 高质感视频，支持 prompt_optimizer", "", 0.96, 15),
		unit("doubao-seedance-2.5-flash", "Seedance 2.5 Flash", "bytedance", "video", "即梦 Seedance 2.5 Flash，支持首尾帧与多模态参考", "", 0.80, 12),
		unit("doubao-seedance-2.5", "Seedance 2.5", "bytedance", "video", "即梦 Seedance 2.5 旗舰视频", "最强模型", 1.20, 18),
		unit("doubao-seedance-2-0-260128", "Seedance 2.0", "bytedance", "video", "即梦 Seedance 2.0 标准全模态视频", "全模态", 1.20, 18),
		unit("doubao-seedance-2-0-fast-260128", "Seedance 2.0 Fast", "bytedance", "video", "即梦 Seedance 2.0 Fast 高速全模态视频", "极速", 1.20, 18),
		unit("doubao-seedance-2.0-mini", "Seedance 2.0 Mini", "bytedance", "video", "即梦 Seedance 2.0 Mini 高性价比全模态视频", "性价比", 1.20, 18),
		unit("viduq4-preview", "Vidu Q4", "vidu", "video", "生数 Vidu Q4 首帧、首尾帧与多图参考生视频（含 is_rec 优化）", "新世代", 0.8439, 13),
	}
}

// ComflyPresetByID 返回预置目录的快速索引表（键为小写模型 ID）。
func ComflyPresetByID() map[string]comflyPresetEntry {
	out := map[string]comflyPresetEntry{}
	for _, entry := range ComflyPresetCatalog() {
		out[strings.ToLower(entry.ModelID)] = entry
	}
	return out
}

// legacyPlaceholderMatchSQL 返回判定 ModelPrice 行是否仍处于早期 DefaultPriceForModel 占位价格的 SQL 条件。
func legacyPlaceholderMatchSQL() string {
	return `(COALESCE("ModelPrice"."source", 'system') IN ('system', 'comfly') AND (
		("ModelPrice"."modality" = 'image' AND "ModelPrice"."officialCostMicros" = 200000 AND "ModelPrice"."priceMicros" = 4000000)
		OR ("ModelPrice"."modality" = 'multimodal' AND "ModelPrice"."officialCostMicros" = 5000000 AND "ModelPrice"."priceInMicros" = 80000000 AND "ModelPrice"."priceOutMicros" = 240000000)
		OR ("ModelPrice"."modality" = 'video' AND "ModelPrice"."officialCostMicros" = 500000 AND "ModelPrice"."priceMicros" = 10000000)
	))`
}

const comflyPresetSeedVersion = 2

// SeedComflyPresetsIfNeeded 仅在首次启用或版本号升级时幂等校准预置定价，允许后台删除后不复活。
func SeedComflyPresetsIfNeeded(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var seeded int
	err := db.QueryRowContext(ctx, `SELECT COALESCE("comflySeeded", 0) FROM "PricingSetting" WHERE "id" = 1`).Scan(&seeded)
	ts := nowTS()
	if errors.Is(err, sql.ErrNoRows) {
		_, insErr := db.ExecContext(ctx, `
			INSERT OR IGNORE INTO "PricingSetting" (
				"id", "pointsPerYuan", "usdToCnyRate", "minMarginBp", "strategy", "costAveragingMode", "lowBalanceCents", "comflySeeded", "updatedAt"
			) VALUES (1, ?, ?, ?, 'cost_first', ?, 5000, 0, ?)
		`, relaydomain.DefaultPointsPerYuan, relaydomain.DefaultUSDToCNYRate, relaydomain.DefaultMinMarginBp, relaydomain.DefaultCostAveragingMode, ts)
		if insErr != nil {
			return nil
		}
		seeded = 0
	} else if err != nil {
		// 测试内存库可能未调用过 schema 默认设置或未运行迁移时，安全忽略
		return nil
	}
	if seeded >= comflyPresetSeedVersion {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	upgradeExisting := seeded > 0 && seeded < comflyPresetSeedVersion
	for _, item := range ComflyPresetCatalog() {
		billing := "unit"
		unit := "image"
		switch item.Modality {
		case "multimodal":
			billing = "token"
			unit = "million_tokens"
		case "video":
			billing = "unit"
			unit = "second"
		case "voice":
			billing = "unit"
			unit = "request"
		}
		costIn := item.UnitMicros
		if billing == "token" {
			costIn = item.InMicros
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO "ModelPrice" (
				"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
				"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
				"description", "badge", "archived", "source", "enabled", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, 'CNY', ?, ?, ?, ?, ?, ?, ?, 0, 'comfly', 1, ?)
		`,
			item.ModelID, item.Name, item.Vendor, item.Modality, billing, unit,
			costIn, item.OutMicros,
			item.UnitPoints*relaydomain.MicrosPerPoint,
			item.InPoints*relaydomain.MicrosPerPoint,
			item.OutPoints*relaydomain.MicrosPerPoint,
			item.Description, item.Badge, ts,
		); err != nil {
			return err
		}
		if upgradeExisting {
			if _, err := tx.ExecContext(ctx, `
				UPDATE "ModelPrice"
				SET "officialCostCurrency" = 'CNY',
				    "officialCostMicros" = ?,
				    "officialCostOutMicros" = ?,
				    "priceMicros" = ?,
				    "priceInMicros" = ?,
				    "priceOutMicros" = ?,
				    "updatedAt" = ?
				WHERE LOWER("modelId") = LOWER(?)
				  AND COALESCE("archived", 0) = 0
				  AND COALESCE("source", 'system') IN ('system', 'comfly')
			`,
				costIn, item.OutMicros,
				item.UnitPoints*relaydomain.MicrosPerPoint,
				item.InPoints*relaydomain.MicrosPerPoint,
				item.OutPoints*relaydomain.MicrosPerPoint,
				ts, item.ModelID,
			); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "PricingSetting" SET "comflySeeded" = ? WHERE "id" = 1`, comflyPresetSeedVersion); err != nil {
		return err
	}
	return tx.Commit()
}
