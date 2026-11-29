package gateway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func IsMiniMaxH3ImageBase(base string) bool {
	root := NormalizeGatewayBaseURL(base)
	u, err := url.Parse(root)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		u.Path == "" && !u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && IsMiniMaxVideoBase(root)
}

func MiniMaxH3ImageWireModel(model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "minimax-h3-image", "h3-image", "minimax/h3-image", "minimax/h3-image/text-to-image", "minimax/h3-image/edit":
		return "MiniMax-H3-Image"
	case "minimax-h3-image-highspeed", "h3-image-highspeed":
		return "MiniMax-H3-Image-Highspeed"
	default:
		return ""
	}
}

type MiniMaxH3ImageRequest struct {
	Base, Key, Model, Prompt, Size, AspectRatio, Area string
	References                                        []string
}

func (r MiniMaxH3ImageRequest) Path() string {
	if len(r.References) > 0 {
		return "/v1/images/edits"
	}
	return "/v1/images/generations"
}

func (r MiniMaxH3ImageRequest) Submit(ctx context.Context) (int, []byte, error) {
	body := map[string]any{
		"model": MiniMaxH3ImageWireModel(r.Model), "prompt": r.Prompt, "n": 1, "size": r.Size, "response_format": "url",
	}
	if r.AspectRatio != "" {
		body["aspect_ratio"] = r.AspectRatio
	}
	if r.Area != "" {
		body["area"] = r.Area
	}
	if len(r.References) > 0 {
		images := make([]map[string]string, 0, len(r.References))
		for _, ref := range r.References {
			images = append(images, map[string]string{"image_url": ref})
		}
		body["images"] = images
	}
	// MiniMax bills completed generations even if the response is lost.
	// The app owns the operation ID. Do not follow redirects or retry this POST.
	endpoint := NormalizeGatewayBaseURL(r.Base) + r.Path()
	return postModelHeaders(ctx, ModelQueueClient(ctx), http.MethodPost, endpoint, r.Key, body, 610*time.Second, nil)
}
