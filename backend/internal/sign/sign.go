package sign

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"net"
	"sort"
	"strings"
	"unicode"
)

// DebugSteps 验签分步计算详情，便于前后端与美团研发逐项核对
type DebugSteps struct {
	SortedParams     map[string]string `json:"sortedParams"`
	JoinedStr        string            `json:"joinedStr"`
	Base64EncodedStr string            `json:"base64EncodedStr"`
	Sha1Key          string            `json:"sha1Key"`
	HmacSha1Hex      string            `json:"hmacSha1Hex"`
	Sign             string            `json:"sign"`
}

// Compute 严格复刻美团《三方接口文档》Java sign(Map<String, Object> map) 方法：
// 1. 按 key 字典序升序排列（TreeMap）
// 2. 拼接为 key1=val1&key2=val2...（去除末尾 &）
// 3. 对拼接后的 UTF-8 字符串做 Base64 编码 -> base64EncodedStr
// 4. sha1Key = APP_SECRET + appSeverAuthStaticKey
// 5. 使用 sha1Key 对 base64EncodedStr 计算 HMAC-SHA1 得到原始 20 字节数组
// 6. 对该原始字节数组计算 MD5，输出 32 位小写十六进制字符串
func Compute(params map[string]string, appSecret, staticKey string) DebugSteps {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	sortedMap := make(map[string]string, len(keys))
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		val := params[k]
		sortedMap[k] = val
		pairs = append(pairs, k+"="+val)
	}

	joinedStr := strings.Join(pairs, "&")
	base64EncodedStr := base64.StdEncoding.EncodeToString([]byte(joinedStr))
	sha1Key := appSecret + staticKey

	mac := hmac.New(sha1.New, []byte(sha1Key))
	mac.Write([]byte(base64EncodedStr))
	hmacBytes := mac.Sum(nil)

	md5Sum := md5.Sum(hmacBytes)
	finalSign := hex.EncodeToString(md5Sum[:])

	return DebugSteps{
		SortedParams:     sortedMap,
		JoinedStr:        joinedStr,
		Base64EncodedStr: base64EncodedStr,
		Sha1Key:          sha1Key,
		HmacSha1Hex:      hex.EncodeToString(hmacBytes),
		Sign:             finalSign,
	}
}

// Verify 常量时间比对传入的 sign 是否合法（忽略大小写差异）
func Verify(params map[string]string, providedSign, appSecret, staticKey string) (bool, DebugSteps) {
	steps := Compute(params, appSecret, staticKey)
	cleanProvided := strings.ToLower(strings.TrimSpace(providedSign))
	ok := hmac.Equal([]byte(steps.Sign), []byte(cleanProvided))
	return ok, steps
}

// NormalizeContent 将任意换行规范化为美团 2.5 接口要求的 \n\n 段落分隔符
func NormalizeContent(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	paragraphs := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			paragraphs = append(paragraphs, trimmed)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// CountWords 统计去除空白字符后的实际字数（按 Unicode 字符计数）
func CountWords(content string) int64 {
	var count int64
	for _, r := range content {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}

// MatchIPWhitelist 校验客户端 IP 是否在白名单内；白名单留空时默认放行
func MatchIPWhitelist(clientIP, whitelistRaw string) bool {
	trimmed := strings.TrimSpace(whitelistRaw)
	if trimmed == "" {
		return true
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil {
		return false
	}
	tokens := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	if len(tokens) == 0 {
		return true
	}
	for _, tok := range tokens {
		entry := strings.TrimSpace(tok)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
				return true
			}
			continue
		}
		if allowIP := net.ParseIP(entry); allowIP != nil && allowIP.Equal(ip) {
			return true
		}
	}
	return false
}
