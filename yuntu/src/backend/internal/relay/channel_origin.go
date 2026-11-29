package relay

import (
	"errors"
	"net/url"
	"strings"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
)

var errChannelEndpoint = errors.New("模型端点覆写仅支持渠道内的路径或同源 HTTP(S) 地址")

func channelEndpointAllowed(base, override string) bool {
	override = strings.TrimSpace(override)
	if override == "" {
		return true
	}
	u, err := url.Parse(override)
	if err != nil || strings.HasPrefix(override, "//") || strings.Contains(override, `\`) || u.User != nil ||
		(u.IsAbs() && (u.Host == "" || (u.Scheme != "http" && u.Scheme != "https"))) {
		return false
	}
	return sameChannelOrigin(base, gateway.ResolveEndpointOverride(base, override))
}

// Channel credentials may be reused only with the same HTTP origin.
func sameChannelOrigin(first, second string) bool {
	a, err := network.HTTPOrigin(first)
	if err != nil {
		return false
	}
	b, err := network.HTTPOrigin(second)
	return err == nil && a == b
}
