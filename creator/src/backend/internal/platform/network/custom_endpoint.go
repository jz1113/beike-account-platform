package network

import (
	"net/netip"
	"net/url"
	"strings"
)

// CustomEndpointAllowed 校验自定义 HTTP(S) 地址，云元数据地址始终禁止访问。
func CustomEndpointAllowed(raw string, publicOnly bool) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return !metadataHost(host) && (!publicOnly || !blockedHost(host))
}

func metadataHost(host string) bool {
	switch host {
	case "metadata", "metadata.google.internal", "instance-data", "instance-data.ec2.internal":
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	switch ip.WithZone("").Unmap().String() {
	case "169.254.169.254", "169.254.170.2", "100.100.100.200", "168.63.129.16", "fd00:ec2::254":
		return true
	}
	return false
}
