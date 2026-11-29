package gateway

import "strings"

// FalImageRoute maps a product model to the published Fal submit endpoints.
// Both submit modes use the owner/app queue root for status and result reads.
type FalImageRoute struct {
	Model, Path, TextSuffix, Format string
}

func (r FalImageRoute) Published(endpoints map[string]bool) bool {
	return endpoints[r.Path+r.TextSuffix] && endpoints[r.Path+"/edit"]
}

func (r FalImageRoute) QueuePath() string {
	parts := strings.SplitN(r.Path, "/", 3)
	return "/" + parts[0] + "/" + parts[1]
}

var FalImageRoutes = []FalImageRoute{
	{"seedream-v5.5", "bytedance/seedream/v5.5", "/text-to-image", "seedream"},
	{"gemini-3.1-flash-image", "fal-ai/nano-banana-2", "", "banana"},
	{"gemini-nano-banana-2.1", "google/nano-banana-2.1", "", "banana"},
	{"gemini-3-pro-image", "fal-ai/nano-banana-pro", "", "banana"},
	{"gemini-3.1-flash-lite-image", "google/nano-banana-lite", "", "lite"},
	{"qwen-image-3", "alibaba/qwen-image-3", "/text-to-image", "qwen"},
	{"gpt-image-2", "openai/gpt-image-2", "", "gpt"},
	{"gpt-image-2.5-sunburst", "openai/gpt-image-2.5/sunburst", "/text-to-image", "gpt"},
	{"gpt-image-2.5-flare", "openai/gpt-image-2.5/flare", "/text-to-image", "gpt"},
	{"muse-image", "meta/muse-image", "/text-to-image", "muse"},
	{"minimax-h3-image", "minimax/h3-image", "/text-to-image", "h3"},
	{"gpt-image-2.6-sunburst", "openai/gpt-image-2.6/sunburst", "/text-to-image", "gpt"},
	{"gpt-image-2.6-flare", "openai/gpt-image-2.6/flare", "/text-to-image", "gpt"},
	{"doubao-seedream-5-0-pro-260628", "bytedance/seedream/v5/pro", "/text-to-image", "seedream"},
	{"doubao-seedream-5-0-flash-260915", "bytedance/seedream/v5/flash", "/text-to-image", "seedream"},
}

func FalImageModelRoute(model string) (FalImageRoute, bool) {
	id := strings.ToLower(strings.TrimSpace(model))
	for _, route := range FalImageRoutes {
		if id == route.Path || id == route.Path+"/edit" || id == route.Path+route.TextSuffix {
			return route, true
		}
	}
	for _, suffix := range []string{"-4k", "-2k", "-1k", "-hd", "-preview"} {
		id = strings.TrimSuffix(id, suffix)
	}
	switch id {
	case "fal-ai/muse-image", "fal-ai/muse-image/edit", "fal-ai/muse-image/text-to-image", "meta/muse-image":
		id = "muse-image"
	case "google/nano-banana-2-lite", "nano-banana-2-lite", "nano-banana-lite":
		id = "gemini-3.1-flash-lite-image"
	case "h3-image":
		id = "minimax-h3-image"
	case "fal-ai/gemini-3.1-flash-image", "fal-ai/gemini-3.1-flash-image-preview/edit":
		id = "gemini-3.1-flash-image"
	case "nano-banana-2":
		id = "gemini-3.1-flash-image"
	case "nano-banana-2.1":
		id = "gemini-nano-banana-2.1"
	case "nano-banana-pro":
		id = "gemini-3-pro-image"
	case "alibaba/qwen-image-3", "qwen-image-3/edit", "qwen-image-3/text-to-image":
		id = "qwen-image-3"
	case "doubao-seedream-5-5", "doubao-seedream-5-5-261028":
		id = "seedream-v5.5"
	case "seedream-v5-pro":
		id = "doubao-seedream-5-0-pro-260628"
	case "seedream-v5-flash":
		id = "doubao-seedream-5-0-flash-260915"
	}
	for _, route := range FalImageRoutes {
		if id == route.Model {
			return route, true
		}
	}
	return FalImageRoute{}, false
}
