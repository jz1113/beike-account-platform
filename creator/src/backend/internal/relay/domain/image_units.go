package domain

import (
	"net/url"
	"strconv"
	"strings"
)

// IsSelfHostedProtocolOrBase 判断渠道是否属于英伟达自建本地/私有 GPU 推理服务。
func IsSelfHostedProtocolOrBase(protocol, baseURL string) bool {
	p := strings.ToLower(strings.TrimSpace(protocol))
	if p == "minimax_h3" || p == "minimax-h3-selfhost" || p == "nvidia_selfhost" || p == "nvidia-selfhost" {
		return true
	}
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		return false
	}
	low := strings.ToLower(raw)
	if strings.Contains(low, "seetacloud.com") || strings.Contains(low, "autodl") {
		return true
	}
	if u, err := url.Parse(low); err == nil {
		host := u.Hostname()
		port := u.Port()
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			if port == "6006" || port == "16006" || port == "6007" || port == "16007" || strings.Contains(low, "minimax") {
				return true
			}
		}
	}
	return false
}

// ImageSpecUnits 根据生图分辨率、画质与出图张数计算规格折算单位（默认 1K=1.0，2K=1.5，4K=2.0，low=0.5）。
func ImageSpecUnits(size, resolution, quality string, count int) float64 {
	if count < 1 {
		count = 1
	}
	res := strings.ToUpper(strings.TrimSpace(resolution))
	qual := strings.ToLower(strings.TrimSpace(quality))

	mult := 1.0
	w, h := parseImageDimensions(size)
	maxSide := max(w, h)
	area := int64(w) * int64(h)

	switch {
	case strings.Contains(res, "4K") || maxSide >= 3000 || area >= 6_000_000:
		mult = 2.0
	case strings.Contains(res, "2K") || maxSide >= 1900 || area >= 2_500_000:
		mult = 1.5
	case qual == "low":
		mult = 0.5
	}
	return float64(count) * mult
}

func parseImageDimensions(size string) (int, int) {
	s := strings.ToLower(strings.TrimSpace(size))
	if s == "" {
		return 0, 0
	}
	sep := "x"
	if strings.Contains(s, "*") {
		sep = "*"
	} else if !strings.Contains(s, "x") {
		return 0, 0
	}
	parts := strings.SplitN(s, sep, 2)
	if len(parts) != 2 {
		return 0, 0
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0
	}
	return w, h
}
