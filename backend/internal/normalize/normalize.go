// Package normalize 提供无状态的平台名称、主页链接、账号 ID 与表格单元格规范化函数。
package normalize

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var nonNegativeIntPattern = regexp.MustCompile(`^[0-9]+$`)

// Platform 把常见平台别名统一为标准中文名称。
func Platform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "b站", "bilibili", "哔哩哔哩":
		return "B站"
	default:
		return strings.TrimSpace(raw)
	}
}

// IsSupportedPlatform 判断平台名称是否属于系统支持的导入平台。
func IsSupportedPlatform(platform string) bool {
	return platform == "抖音" || platform == "小红书" || platform == "B站"
}

// IsNonNegativeInt 判断字符串是否只包含 ASCII 非负整数数字。
func IsNonNegativeInt(raw string) bool {
	return nonNegativeIntPattern.MatchString(raw)
}

// HomepageURL 校验并规范化抖音、小红书、B站用户主页 HTTPS 链接，返回（平台, 规范链接, 错误）。
// 解析前先截断首个 ? 或 # 及其后参数，避免超长或含特殊字符的分享参数影响校验与落库展示。
func HomepageURL(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 8192 {
		return "", "", errors.New("链接不是有效用户主页")
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	u, e := url.Parse(trimmed)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", errors.New("需要完整 HTTPS 主页链接")
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	prefix, site := "", ""
	switch host {
	case "douyin.com":
		prefix = "/user/"
		site = "抖音"
	case "xiaohongshu.com":
		prefix = "/user/profile/"
		site = "小红书"
	case "space.bilibili.com":
		prefix, site = "/", "B站"
	default:
		return "", "", errors.New("仅支持抖音、小红书、B站的完整主页链接")
	}
	path := strings.TrimSuffix(u.Path, "/")
	id := strings.TrimPrefix(path, prefix)
	if !strings.HasPrefix(path, prefix) || id == "" || strings.Contains(id, "/") || strings.IndexFunc(id, unicode.IsSpace) >= 0 || len(trimmed) > 2048 {
		return "", "", errors.New("链接不是有效用户主页")
	}
	if site == "B站" {
		if !nonNegativeIntPattern.MatchString(id) || strings.ToLower(u.Hostname()) != host {
			return "", "", errors.New("B站主页须使用 space.bilibili.com/数字UID")
		}
		u.Host = host
	} else {
		u.Host = "www." + host
	}
	u.Path = path
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return site, u.String(), nil
}

// ContainsEmoji 检查字符串中是否包含 Emoji 表情符号或表情组合修饰符。
func ContainsEmoji(s string) bool {
	for _, r := range s {
		if isEmojiRune(r) {
			return true
		}
	}
	return false
}

func isEmojiRune(r rune) bool {
	// 表情变体选择符、零宽连接符、组合按键框。
	if r == 0xFE0F || r == 0x200D || r == 0x20E3 {
		return true
	}
	// SMP 全部表情符号、象形符号、国旗与肤色修饰符区间。
	if r >= 0x1F000 && r <= 0x1FAFF {
		return true
	}
	// BMP 杂项符号、装饰符号（含 ❤ U+2764）、杂项符号和箭头（含 ⭐）。
	if (r >= 0x2600 && r <= 0x26FF) || (r >= 0x2700 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) {
		return true
	}
	// 杂项技术符号中的常见表情码点。
	if (r >= 0x231A && r <= 0x231B) || r == 0x2328 || r == 0x23CF || (r >= 0x23E9 && r <= 0x23FA) {
		return true
	}
	// 其他常见 BMP 表情码点（不含裸露 ©/®/™ 以免误伤常规符号，若附带 U+FE0F 会被上方捕获）。
	switch {
	case r == 0x203C || r == 0x2049 || r == 0x2139 || r == 0x21A9 || r == 0x21AA:
		return true
	case r >= 0x2194 && r <= 0x2199:
		return true
	case r == 0x24C2 || r == 0x25AA || r == 0x25AB || r == 0x25B6 || r == 0x25C0:
		return true
	case r >= 0x25FB && r <= 0x25FE:
		return true
	case r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	}
	return false
}

// IsValidAccountID 检查账号 ID 长度与字符格式是否合法（不含空白符与 NUL 字符，且不超过 128 字节）。
func IsValidAccountID(id string) bool {
	return len(id) <= 128 && strings.IndexFunc(id, unicode.IsSpace) < 0 && !strings.ContainsRune(id, 0)
}

// NumericIDHasPrecisionRisk 检查数字单元格形式的 ID 是否存在 Excel 15 位精度截断或科学计数法风险。
func NumericIDHasPrecisionRisk(id string) bool {
	return id != "" && (len(id) > 15 || strings.ContainsAny(id, ".eE"))
}

// Cell 安全读取表格行的原始单元格值，越界返回空串。
func Cell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return row[idx]
}

// TrimCell 安全读取并裁剪表格行单元格的首尾空白。
func TrimCell(row []string, idx int) string {
	return strings.TrimSpace(Cell(row, idx))
}

// RowEmpty 判断整行单元格裁剪空白后是否全为空。
func RowEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
