package assets

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/media"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/system"
)

func (s assetStore) verifyExpiredImage(ctx context.Context, cfg config.Config, workspace, id, source string) (int64, error) {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.User != nil || !system.RemoteHostAllowed(cfg, u.Hostname()) {
		return 0, nil
	}
	now := time.Now()
	found, removed, old, err := s.imageExpiryState(ctx, workspace, id, source, now)
	if err != nil || !found {
		return 0, err
	}
	if removed {
		return 1, nil
	}
	if gateway.ExpiredSignedImageURL(source, now) || remoteImageGone(ctx, source, old) {
		return s.removeExpiredImageHistory(ctx, workspace, id, source)
	}
	return 0, nil
}

func remoteImageGone(ctx context.Context, source string, old bool) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return false
	}
	for key, value := range media.RemoteMediaHeaders(source, "image/*,*/*;q=0.8") {
		req.Header.Set(key, value)
	}
	if referer := gateway.ProviderMediaReferer(req.URL.Hostname()); referer != "" {
		req.Header.Set("Referer", referer)
	}
	// A login redirect or unrelated error page cannot confirm that the original disappeared.
	client := *network.MediaClient(ctx)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	// A freshly generated CDN object can take time to become readable.
	return response.StatusCode == http.StatusGone || old && response.StatusCode == http.StatusNotFound
}
