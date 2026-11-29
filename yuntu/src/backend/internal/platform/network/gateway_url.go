package network

import (
	"net/url"
	"strings"
)

func SafeHTTPSGateway(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return !PrivateIP(parsed.Hostname()) && !strings.EqualFold(parsed.Hostname(), "localhost")
}
