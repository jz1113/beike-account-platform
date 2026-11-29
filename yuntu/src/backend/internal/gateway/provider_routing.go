package gateway

import (
	"net/url"
	"regexp"
	"strings"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
)

const (
	DeepSeekOfficialBaseURL   = "https://" + deepSeekOfficialHost
	DeepSeekOfficialModelsURL = DeepSeekOfficialBaseURL + "/models"
	OpenAIOfficialBaseURL     = "https://" + openAIOfficialHost
	ComflyPricingURL          = gatewaydomain.DefaultComflyBaseURL + "/api/pricing"
	FalDirectoryURL           = "https://fal.ai/api/models"
	FalQueueDefaultURL        = "https://queue.fal.run"
	GrokOfficialBaseURL       = "https://" + grokOfficialHost + "/v1"
	RunningHubBaseURL         = "https://www.runninghub.cn"
	MeshyBaseURL              = "https://api.meshy.ai"
	JimengVisualHost          = "visual.volcengineapi.com"

	deepSeekOfficialHost   = "api.deepseek.com"
	deepSeekOfficialPrefix = "deepseek-official:"
	deepSeekFlashModel     = "deepseek-flash"
	deepSeekProModel       = "deepseek-v4-pro"
	openAIOfficialHost     = "api.openai.com"
	anthropicOfficialHost  = "api.anthropic.com"
	geminiOfficialHost     = "generativelanguage.googleapis.com"
	grokOfficialHost       = "api.x.ai"
	comflyAIHost           = "ai.comfly.org"
	comflyRootHost         = "comfly.org"
	openAIResponsesPrefix  = "openai-responses:"
	aiProxyMediaHost       = "aiproxy.vip"
)

// SplitDeepSeekOfficialModel preserves the case-sensitive public route prefix.
func SplitDeepSeekOfficialModel(model string) (id string, official bool) {
	return strings.CutPrefix(model, deepSeekOfficialPrefix)
}

func IsDeepSeekOfficialModel(model string) bool {
	return strings.HasPrefix(model, deepSeekOfficialPrefix)
}

func SupportsDeepSeekOfficialModel(id string) bool {
	return id == deepSeekFlashModel || id == deepSeekProModel
}

func IsDeepSeekOfficialFlash(model string) bool {
	return model == deepSeekOfficialPrefix+deepSeekFlashModel
}

func IsDeepSeekOfficialBase(base string) bool {
	return NormalizeGatewayBaseURL(base) == DeepSeekOfficialBaseURL
}

// UsesDeepSeekBYOKDefault also recognizes the historical Flash aliases in relay.
func UsesDeepSeekBYOKDefault(model string) bool {
	model = strings.ToLower(model)
	return IsDeepSeekOfficialModel(model) || strings.HasPrefix(model, deepSeekFlashModel)
}

func IsDeepSeekWireModel(model string) bool {
	return strings.HasPrefix(model, "deepseek-")
}

func IsGeminiWireModel(model string) bool {
	return strings.HasPrefix(model, "gemini-")
}

func StripResponsesModelPrefix(model string) string {
	return strings.TrimPrefix(model, openAIResponsesPrefix)
}

var catalogModelPrefix = regexp.MustCompile(`(?i)^(?:cloud:|openai-responses:|deepseek(?:-official)?:)`)

// StripCatalogModelPrefix removes one route alias without changing the catalog model's case.
func StripCatalogModelPrefix(model string) string {
	return catalogModelPrefix.ReplaceAllString(model, "")
}

// NativeCatalogProtocol recognizes only the two official hosts for native discovery.
func NativeCatalogProtocol(base string) string {
	parsed, _ := url.Parse(base)
	if parsed != nil {
		switch strings.ToLower(parsed.Hostname()) {
		case geminiOfficialHost:
			return "gemini"
		case anthropicOfficialHost:
			return "anthropic"
		}
	}
	return ""
}

func isGeminiAPIHost(host string) bool {
	return host == geminiOfficialHost || strings.HasSuffix(host, ".googleapis.com")
}

func IsGeminiImageBase(base string) bool {
	parsed, err := url.Parse(strings.TrimSpace(base))
	return err == nil && parsed.Host != "" && isGeminiAPIHost(strings.ToLower(parsed.Hostname()))
}

// IsComflyRootOrAIHost matches the exact host names used by native video routes.
func IsComflyRootOrAIHost(host string) bool {
	return host == comflyAIHost || host == comflyRootHost
}

func IsComflyVideoBase(base string) bool {
	parsed, err := url.Parse(base)
	return err == nil && (strings.EqualFold(parsed.Hostname(), comflyAIHost) || strings.EqualFold(parsed.Hostname(), comflyRootHost))
}

func isComflyTextHost(host string) bool {
	return host == comflyAIHost || host == "ai.comfly.chat" || host == "shop.comfly.chat"
}

func IsProviderMediaResultHost(host string) bool {
	return host == "files.metaso.cn" || host == "oss-us.file-download.life" || host == "cdn.sandai.cn"
}

func ProviderMediaRefererOptional(host string) bool {
	return strings.Contains(host, aiProxyMediaHost) || strings.Contains(host, comflyRootHost)
}

func ProviderMediaReferer(host string) string {
	if hostMatches(host, aiProxyMediaHost) || hostMatches(host, comflyRootHost) {
		return "https://api.aiproxy.vip/"
	}
	return ""
}

func IsComflyImageBase(base string) bool {
	return baseHostMatches(base, comflyRootHost)
}

func IsOpenAIImageBase(base string) bool {
	return baseHostMatches(base, openAIOfficialHost)
}

func IsOpenAIHost(host string) bool {
	return host == openAIOfficialHost
}

func IsOpenAIImageOrigin(base string) bool {
	u, err := url.Parse(NormalizeGatewayBaseURL(base))
	return err == nil && u.Scheme == "https" && (strings.EqualFold(u.Host, openAIOfficialHost) || strings.EqualFold(u.Host, openAIOfficialHost+":443")) &&
		u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func IsGrokImageBase(base string) bool {
	return baseHostMatches(base, grokOfficialHost)
}

func IsGrokVideoBase(base string) bool {
	return baseHostMatches(strings.TrimSpace(base), grokOfficialHost)
}

func IsGrokUSVideoBase(base string) bool {
	parsed, _ := url.Parse(strings.TrimSpace(base))
	return parsed != nil && strings.EqualFold(parsed.Hostname(), "us."+grokOfficialHost)
}

func baseHostMatches(base, root string) bool {
	parsed, err := url.Parse(base)
	if err != nil {
		return false
	}
	return hostMatches(strings.ToLower(parsed.Hostname()), root)
}

func hostMatches(host, root string) bool {
	return host == root || strings.HasSuffix(host, "."+root)
}

func IsFalQueueHost(host string) bool {
	return strings.EqualFold(host, "queue.fal.run") || strings.EqualFold(host, "fal.run")
}

func IsMiniMaxVideoBase(base string) bool {
	parsed, err := url.Parse(base)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "api.minimax.cn", "api.minimaxi.com", "api.minimax.io":
		return true
	default:
		return false
	}
}

func IsSoonStudioVideoBase(base string) bool {
	return baseHostMatches(strings.TrimSpace(base), "soonstudio.ai")
}

func IsMetasoVideoBase(base string) bool {
	parsed, err := url.Parse(strings.TrimSpace(base))
	return err == nil && strings.EqualFold(parsed.Hostname(), "metaso.cn")
}

func IsVertexAIHost(host string) bool {
	return strings.HasSuffix(host, ".aiplatform.googleapis.com") || host == "aiplatform.googleapis.com"
}

func GoogleStorageMediaURL(bucket, object string) string {
	return "https://storage.googleapis.com/storage/v1/b/" + url.PathEscape(bucket) + "/o/" + url.PathEscape(object) + "?alt=media"
}

func NativeVideoProvider(base string) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "api.vidu.cn", "api.vidu.com":
		return "vidu"
	case "api.klingai.com", "api-beijing.klingai.com", "api-singapore.klingai.com":
		return "kling"
	}
	if strings.HasPrefix(host, "ark.") && strings.HasSuffix(host, ".volces.com") && strings.Count(host, ".") == 3 {
		return "seedance"
	}
	return ""
}
