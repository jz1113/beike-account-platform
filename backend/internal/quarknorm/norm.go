package quarknorm

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"
)

var (
	nonNegativeIntPattern = regexp.MustCompile(`^[0-9]+$`)
	followerPattern       = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
)

// NormalizePlatform 统一平台名称别名
func NormalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "b站", "bilibili", "哔哩哔哩":
		return "B站"
	default:
		return strings.TrimSpace(raw)
	}
}

func IsSupportedPlatform(platform string) bool {
	return platform == "抖音" || platform == "小红书" || platform == "B站"
}

func IsNonNegativeInt(raw string) bool {
	return nonNegativeIntPattern.MatchString(raw)
}

// NormalizeHomepage 严格还原夸克引入项目的主页链接截断与规范化规则：
// 1. 先从第一个 '?' 或 '#' 处截断全部分享追踪参数
// 2. 强制 https://，禁带端口与认证信息
// 3. 识别并规范化抖音、小红书、B站域名与单层达人路径；allowBilibili 控制是否允许 B 站
func NormalizeHomepage(raw string, allowBilibili bool) (platform string, canonical string, externalID string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "", errors.New("主页链接不能为空")
	}
	if len(trimmed) > 8192 {
		return "", "", "", errors.New("链接不是有效用户主页")
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	u, parseErr := url.Parse(trimmed)
	if parseErr != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", "", errors.New("需要完整 HTTPS 主页链接")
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
		if !allowBilibili {
			return "", "", "", errors.New("夸克授权仅支持抖音和小红书主页")
		}
		prefix = "/"
		site = "B站"
	default:
		return "", "", "", errors.New("仅支持抖音、小红书、B站的完整主页链接")
	}
	path := strings.TrimSuffix(u.Path, "/")
	id := strings.TrimPrefix(path, prefix)
	if !strings.HasPrefix(path, prefix) || id == "" || strings.Contains(id, "/") || strings.IndexFunc(id, unicode.IsSpace) >= 0 || len(trimmed) > 2048 {
		return "", "", "", errors.New("链接不是有效用户主页")
	}
	if site == "B站" {
		if !nonNegativeIntPattern.MatchString(id) || strings.ToLower(u.Hostname()) != host {
			return "", "", "", errors.New("B站主页须使用 space.bilibili.com/数字UID")
		}
		u.Host = host
	} else {
		u.Host = "www." + host
	}
	u.Path = path
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return site, u.String(), id, nil
}

// ContainsEmoji 检查字符串中是否包含 Emoji 表情符号或表情组合修饰符
func ContainsEmoji(s string) bool {
	for _, r := range s {
		if isEmojiRune(r) {
			return true
		}
	}
	return false
}

func isEmojiRune(r rune) bool {
	if r == 0xFE0F || r == 0x200D || r == 0x20E3 {
		return true
	}
	if r >= 0x1F000 && r <= 0x1FAFF {
		return true
	}
	if (r >= 0x2600 && r <= 0x26FF) || (r >= 0x2700 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) {
		return true
	}
	if (r >= 0x231A && r <= 0x231B) || r == 0x2328 || r == 0x23CF || (r >= 0x23E9 && r <= 0x23FA) {
		return true
	}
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

// IsValidAccountID 检查账号 ID 长度与字符格式是否合法
func IsValidAccountID(id string) bool {
	return id != "" && len(id) <= 128 && strings.IndexFunc(id, unicode.IsSpace) < 0 && !strings.ContainsRune(id, 0)
}

// NumericIDHasPrecisionRisk 检查数字单元格形式的 ID 是否存在 Excel 15 位精度截断或科学计数法风险
func NumericIDHasPrecisionRisk(id string) bool {
	return id != "" && (len(id) > 15 || strings.ContainsAny(id, ".eE"))
}

// ParseFollowers 解析粉丝量（支持 48W、1.2万 精确换算，拒绝无单位小数）
func ParseFollowers(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	mult := int64(1)
	for _, suffix := range []string{"万", "W", "w"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			mult = 10000
			break
		}
	}
	if mult == 1 && strings.Contains(s, ".") {
		return nil, errors.New("粉丝量为无单位小数，请补全人数或万/W单位")
	}
	if !followerPattern.MatchString(s) {
		return nil, errors.New("粉丝量格式无效")
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok || n.Sign() < 0 {
		return nil, errors.New("粉丝量格式无效")
	}
	n.Mul(n, new(big.Rat).SetInt64(mult))
	if !n.IsInt() || !n.Num().IsInt64() {
		return nil, errors.New("粉丝量必须能转换为整数人数")
	}
	v := n.Num().Int64()
	return &v, nil
}

type RowFlags struct {
	NumericID bool
	Formula   bool
}

type cellXML struct {
	Ref     string  `xml:"r,attr"`
	Type    string  `xml:"t,attr"`
	Formula *string `xml:"f"`
}

type rowXML struct {
	No    int       `xml:"r,attr"`
	Cells []cellXML `xml:"c"`
}

// InspectXlsxSheet1Flags 扫描首个工作表 XML，拦截公式单元格与数字格式的超长 ID 风险，并校验唯一可见工作表与总解压大小
func InspectXlsxSheet1Flags(rawBytes []byte, idColName string) (map[int]RowFlags, error) {
	z, err := zip.NewReader(bytes.NewReader(rawBytes), int64(len(rawBytes)))
	if err != nil {
		return nil, errors.New("无法解析工作簿结构")
	}
	var expanded uint64
	var sheetFiles []string
	hasSheet1 := false
	for _, f := range z.File {
		expanded += f.UncompressedSize64
		if expanded > 256<<20 || strings.Contains(strings.ToLower(f.Name), "vbaproject") {
			return nil, errors.New("文件解压后过大或包含宏")
		}
		if strings.HasPrefix(f.Name, "xl/worksheets/") && strings.HasSuffix(f.Name, ".xml") {
			sheetFiles = append(sheetFiles, f.Name)
			if f.Name == "xl/worksheets/sheet1.xml" {
				hasSheet1 = true
			}
		}
	}
	if len(sheetFiles) == 0 {
		return nil, errors.New("工作簿缺少工作表")
	}
	targetSheet := sheetFiles[0]
	if hasSheet1 {
		targetSheet = "xl/worksheets/sheet1.xml"
	}
	flags := map[int]RowFlags{}
	for _, f := range z.File {
		if f.Name != targetSheet {
			continue
		}
		rc, openErr := f.Open()
		if openErr != nil {
			return nil, openErr
		}
		dec := xml.NewDecoder(io.LimitReader(rc, 64<<20))
		for {
			tok, tokErr := dec.Token()
			if tokErr == io.EOF {
				break
			}
			if tokErr != nil {
				rc.Close()
				return nil, tokErr
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "row" {
				var rx rowXML
				if decErr := dec.DecodeElement(&rx, &se); decErr != nil {
					rc.Close()
					return nil, decErr
				}
				rf := RowFlags{}
				for _, c := range rx.Cells {
					if c.Formula != nil {
						rf.Formula = true
					}
					if idColName != "" && c.Ref == idColName+strconv.Itoa(rx.No) {
						rf.NumericID = c.Type == "" || c.Type == "n"
					}
				}
				if rf.NumericID || rf.Formula {
					flags[rx.No] = rf
				}
			}
		}
		rc.Close()
	}
	return flags, nil
}

// BeijingLocation 返回北京时间（Asia/Shanghai）时区
func BeijingLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// ParseBeijingTime 解析多种日期时间格式及 Excel 序列号为北京时间
func ParseBeijingTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	loc := BeijingLocation()
	for _, layout := range []string{
		"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02",
		"2006-1-2 15:04:05", "2006-1-2 15:04", "2006-1-2",
		"2006-01-02T15:04:05", "2006-01-02T15:04",
		"2006/01/02 15:04:05", "2006/01/02 15:04", "2006/01/02",
		"2006/1/2 15:04:05", "2006/1/2 15:04", "2006/1/2",
	} {
		if parsed, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return parsed, true
		}
	}
	serial, err := strconv.ParseFloat(raw, 64)
	if err != nil || serial < 20000 || serial > 80000 {
		return time.Time{}, false
	}
	parsed, err := excelize.ExcelDateToTime(serial, false)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, loc), true
}

// NormalizeBeijingDateTime 将常见日期/时间或 Excel 序列号归一化为 YYYY-MM-DD HH:MM:SS（纯日期保留 YYYY-MM-DD）
func NormalizeBeijingDateTime(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	t, ok := ParseBeijingTime(trimmed)
	if !ok {
		return "", false
	}
	if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && !strings.Contains(trimmed, ":") {
		return t.Format("2006-01-02"), true
	}
	return t.Format("2006-01-02 15:04:05"), true
}

// ValidateImageBytes 严格解码校验上传文件是否为真实图片（JPG/PNG/GIF/WEBP），防 SVG/HTML 存储型 XSS 与恶意超大图片
func ValidateImageBytes(raw []byte) (ext string, mimeType string, err error) {
	if len(raw) == 0 {
		return "", "", errors.New("图片内容不能为空")
	}
	if len(raw) > 10<<20 {
		return "", "", errors.New("私信截图大小不能超过 10MB")
	}
	// 先校验 WEBP（标准库未注册 WEBP 解码器）
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return ".webp", "image/webp", nil
	}
	cfg, format, decErr := image.DecodeConfig(bytes.NewReader(raw))
	if decErr != nil {
		return "", "", errors.New("私信截图仅支持 JPG、PNG、GIF 或 WEBP 真实图片文件")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 25000000 {
		return "", "", errors.New("图片分辨率异常或超过 2500 万像素限制")
	}
	switch strings.ToLower(format) {
	case "jpeg":
		return ".jpg", "image/jpeg", nil
	case "png":
		return ".png", "image/png", nil
	case "gif":
		return ".gif", "image/gif", nil
	default:
		return "", "", errors.New("不支持的图片格式：" + format)
	}
}
