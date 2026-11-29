package gateway

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ComflyFalPoolRejected recognizes a pre-dispatch rejection from the relay.
// The caller must first rule out a provider task ID or usage.
func ComflyFalPoolRejected(status int, host, path, message string) bool {
	return status == http.StatusServiceUnavailable &&
		IsComflyRootOrAIHost(strings.ToLower(host)) && strings.HasPrefix(path, "/fal/") &&
		IsComflyFalPoolMessage(message)
}

func IsComflyFalPoolMessage(message string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(message), "."), "No fal API key is available in the pool")
}

// FalQueueBase returns the queue origin and its authorization scheme.
// A bare Comfly host only denotes the relay when the caller selected Fal explicitly.
func FalQueueBase(base string, allowComflyRoot bool) (root, auth string) {
	u, err := url.Parse(NormalizeGatewayBaseURL(base))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", ""
	}
	host, path := strings.ToLower(u.Hostname()), u.EscapedPath()
	switch host {
	case "fal.run", "queue.fal.run":
		if path == "" {
			return FalQueueDefaultURL, "Key"
		}
	case "comfly.org", "ai.comfly.org":
		if path == "/fal" || path == "" && allowComflyRoot {
			return "https://" + host + "/fal", "Bearer"
		}
	}
	return "", ""
}

const falVideoQuerySuffix = "/requests/{taskId}"

var falQueuePathSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// IsFalVideoQueryForApp keeps the pinned URL on the selected origin and app.
func IsFalVideoQueryForApp(candidate, fallback string) bool {
	app, ok := strings.CutSuffix(fallback, falVideoQuerySuffix)
	root, isQuery := strings.CutSuffix(candidate, falVideoQuerySuffix)
	if !ok || !isQuery {
		return false
	}
	if root == app {
		return true
	}
	suffix, sameApp := strings.CutPrefix(root, app+"/")
	if !sameApp {
		return false
	}
	for _, part := range strings.Split(suffix, "/") {
		if !falQueuePathSegment.MatchString(part) {
			return false
		}
	}
	return true
}

// FalVideoQueryFromReceipt translates Fal queue URLs to the selected relay.
// It keeps the existing query when the receipt omits URLs or points outside the original app.
func FalVideoQueryFromReceipt(fallback, taskID string, receipt map[string]any) string {
	if taskID == "" {
		return fallback
	}
	app, _ := strings.CutSuffix(fallback, falVideoQuerySuffix)
	selected, err := url.Parse(app)
	if err != nil || selected.Scheme != "https" || selected.Host == "" {
		return fallback
	}
	relay := IsComflyRootOrAIHost(selected.Host) && strings.HasPrefix(selected.Path, "/fal/")
	for _, field := range []struct{ name, suffix string }{{"response_url", ""}, {"status_url", "/status"}} {
		raw, _ := receipt[field.name].(string)
		received, err := url.Parse(raw)
		if err != nil || received.Scheme != "https" || received.User != nil || received.RawQuery != "" ||
			received.Fragment != "" || received.ForceQuery ||
			(!strings.EqualFold(received.Host, selected.Host) && !(relay && strings.EqualFold(received.Host, "queue.fal.run"))) {
			continue
		}
		path, match := strings.CutSuffix(received.EscapedPath(), "/requests/"+url.PathEscape(taskID)+field.suffix)
		if !match {
			continue
		}
		if relay && !strings.HasPrefix(path, "/fal/") {
			path = "/fal" + path
		}
		candidate := "https://" + selected.Host + path + falVideoQuerySuffix
		if IsFalVideoQueryForApp(candidate, fallback) {
			return candidate
		}
	}
	return fallback
}

const Seedance25FlashModel = "doubao-seedance-2.5-flash"

type FalVideoRoute struct {
	Model, Path string
	Edit        bool
}

var FalVideoRoutes = []FalVideoRoute{
	{Seedance25FlashModel, "bytedance/seedance-2.5/flash", true},
	{"minimax-h3-max", "minimax/h3-max", false},
	{"kling-4.0", "kling/v4", true},
	{"wan3.0-video", "alibaba/wan-3.0", false},
	{"wan3.0-video-prime", "alibaba/wan-3.0-prime", false},
	{"gemini-omni-1.1-flash", "google/gemini-omni-flash/v1.1", true},
}

func FalVideoModelRoute(model string) (FalVideoRoute, bool) {
	if VideoCapabilityModelID(model) == Seedance25FlashModel {
		model = Seedance25FlashModel
	}
	for _, route := range FalVideoRoutes {
		if strings.EqualFold(route.Model, model) {
			return route, true
		}
	}
	return FalVideoRoute{}, false
}

func (r FalVideoRoute) SubmitPath(mode string) string {
	if r.Model == Seedance25FlashModel && (mode == "edit" || mode == "extend") {
		mode = "omni"
	}
	switch mode {
	case "first_frame", "first_last_frame":
		return "/" + r.Path + "/image-to-video"
	case "omni":
		return "/" + r.Path + "/reference-to-video"
	case "edit":
		if r.Model == "kling-4.0" {
			return "/" + r.Path + "/video-to-video/edit"
		}
		return "/" + r.Path + "/edit"
	default:
		return "/" + r.Path + "/text-to-video"
	}
}

func (r FalVideoRoute) QueuePath() string {
	parts := strings.SplitN(r.Path, "/", 3)
	return "/" + parts[0] + "/" + parts[1]
}

func (r FalVideoRoute) Published(endpoints map[string]bool) bool {
	for _, mode := range []string{"text", "first_frame", "omni"} {
		if !endpoints[strings.TrimPrefix(r.SubmitPath(mode), "/")] {
			return false
		}
	}
	return !r.Edit || endpoints[strings.TrimPrefix(r.SubmitPath("edit"), "/")]
}
