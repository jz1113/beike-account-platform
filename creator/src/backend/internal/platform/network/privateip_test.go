package network

import "testing"

func TestPrivateIPBlocksLocalAndMetadata(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1", "169.254.169.254", "::1", "::ffff:127.0.0.1", "::ffff:7f00:1"} {
		if !PrivateIP(ip) {
			t.Fatalf("expected private %s", ip)
		}
	}
}

func TestPrivateIPAllowsPublic(t *testing.T) {
	for _, ip := range []string{"8.8.8.8", "1.1.1.1"} {
		if PrivateIP(ip) {
			t.Fatalf("expected public %s", ip)
		}
	}
}

func TestPrivateIPv6TransitionPrefixesBlocked(t *testing.T) {
	blocked := []string{
		"64:ff9b::127.0.0.1",
		"64:ff9b::10.0.0.1",
		"64:ff9b:1::1",
		"2002:7f00:0001::1",
		"2002:0a00:0001::",
		"2001::1",
		"fd12:3456:789a::1",
		"2001:db8::1",
	}
	for _, ip := range blocked {
		if !PrivateIP(ip) {
			t.Fatalf("expected transition/private IPv6 %q to be blocked", ip)
		}
	}
	allowed := []string{
		"2606:4700:4700::1111",
		"2001:4860:4860::8888",
	}
	for _, ip := range allowed {
		if PrivateIP(ip) {
			t.Fatalf("expected public IPv6 %q to be allowed", ip)
		}
	}
}
