package network

import (
	"net"
	"strings"
)

func PrivateIP(ip string) bool {
	raw := strings.ToLower(strings.Trim(ip, "[]"))
	if parsed := net.ParseIP(raw); parsed != nil {
		if v4 := parsed.To4(); v4 != nil {
			return privateDotted(v4.String())
		}
		return privateIPv6(parsed.String())
	}
	return privateDotted(raw)
}

var blockedIPv6Nets = mustParseCIDRs(
	"fc00::/7",      // 唯一本地地址（ULA）
	"2001:db8::/32", // 文档保留前缀
	"64:ff9b::/96",  // NAT64 公网映射前缀
	"64:ff9b:1::/48",
	"2002::/16", // 6to4 隧道前缀
	"2001::/32", // Teredo 隧道前缀
)

func mustParseCIDRs(cidrs ...string) []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		_, ipNet, err := net.ParseCIDR(raw)
		if err != nil {
			panic(err)
		}
		nets = append(nets, ipNet)
	}
	return nets
}

func privateIPv6(raw string) bool {
	parsed := net.ParseIP(raw)
	if parsed == nil {
		return false
	}
	if parsed.Equal(net.IPv6zero) || parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsLinkLocalMulticast() || parsed.IsMulticast() || parsed.IsInterfaceLocalMulticast() {
		return true
	}
	if v6 := parsed.To16(); v6 != nil {
		for _, ipNet := range blockedIPv6Nets {
			if ipNet.Contains(v6) {
				return true
			}
		}
	}
	return false
}

func privateDotted(mapped string) bool {
	if mapped == "::1" || mapped == "0.0.0.0" || mapped == "127.0.0.1" {
		return true
	}
	if strings.HasPrefix(mapped, "fe80:") || strings.HasPrefix(mapped, "fc") || strings.HasPrefix(mapped, "fd") {
		return true
	}
	parts := strings.Split(mapped, ".")
	if len(parts) != 4 {
		return false
	}
	numbers := make([]int, 4)
	for index, part := range parts {
		number, ok := decimalByte(part)
		if !ok {
			return false
		}
		numbers[index] = number
	}
	first, second, third := numbers[0], numbers[1], numbers[2]
	if first == 10 || first == 127 || first == 0 {
		return true
	}
	if first == 192 && second == 168 {
		return true
	}
	if first == 169 && second == 254 {
		return true
	}
	if first == 172 && second >= 16 && second <= 31 {
		return true
	}
	if first == 100 && second >= 64 && second <= 127 {
		return true
	}
	if first == 192 && second == 0 && third <= 2 {
		return true
	}
	if first == 198 && second == 51 && third == 100 {
		return true
	}
	if first == 203 && second == 0 && third == 113 {
		return true
	}
	if first == 198 && (second == 18 || second == 19) {
		return true
	}
	return first >= 224
}

func decimalByte(value string) (int, bool) {
	if value == "" || (len(value) > 1 && value[0] == '0') {
		return 0, false
	}
	number := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, false
		}
		number = number*10 + int(char-'0')
	}
	return number, number <= 255
}
