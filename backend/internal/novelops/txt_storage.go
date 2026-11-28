package novelops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
)

// DecodeTextBytes 自动识别 UTF-8 / UTF-8 BOM / UTF-16 BOM / GB18030(GBK) 文本字节并转为标准 UTF-8 字符串
func DecodeTextBytes(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if len(raw) >= 2 && ((raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF)) {
		dec := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder()
		if out, err := io.ReadAll(transform.NewReader(bytes.NewReader(raw), dec)); err == nil {
			return strings.TrimPrefix(string(out), "\ufeff")
		}
	}
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(trimmed) {
		return string(trimmed)
	}
	if out, err := io.ReadAll(transform.NewReader(bytes.NewReader(trimmed), simplifiedchinese.GB18030.NewDecoder())); err == nil {
		return strings.TrimPrefix(string(out), "\ufeff")
	}
	return string(trimmed)
}

// ParsedChapter 解析后的标准章节结构
type ParsedChapter struct {
	ChapterName string `json:"chapterName"`
	Content     string `json:"content"`
}

// ParsedTxtBook 从 TXT 文件解析出的书头元数据与章节
type ParsedTxtBook struct {
	BookName       string          `json:"bookName"`
	AuthorName     string          `json:"authorName"`
	Introduction   string          `json:"introduction"`
	RecommendTitle string          `json:"recommendTitle"`
	Chapters       []ParsedChapter `json:"chapters"`
}

var (
	reInvalidFileChars = regexp.MustCompile(`[\\/:*?"<>|\r\n\t]+`)
	reChapterHeading   = regexp.MustCompile(`^\s*(?:(?:楔子|序章|序言|引子|尾声|番外|后记)(?:[\s：:·\-].*)?|第\s*[0-9一二三四五六七八九十百千万零两〇]+\s*[章节回卷集篇](?:[\s：:·\-].*)?|Chapter\s+\d+(?:[\s：:·\-].*)?)$`)
	reBareSectionNum   = regexp.MustCompile(`^\s*(0?[1-9]|[1-9]\d{1,2})\s*$`)
	reNumberedHeading  = regexp.MustCompile(`^\s*(0?[1-9]|[1-9]\d{1,2})[.、]\s*([^\s].{0,24})$`)
	reDividerLine      = regexp.MustCompile(`^\s*[=\-—*_]{6,}\s*$`)
)

// SanitizeFileName 清理文件名非法字符并限制长度，保持可读性
func SanitizeFileName(name string, maxRunes int) string {
	s := strings.TrimSpace(name)
	s = reInvalidFileChars.ReplaceAllString(s, "_")
	s = strings.Trim(s, " ._")
	if s == "" {
		s = "未命名小说"
	}
	if maxRunes > 0 && utf8.RuneCountInString(s) > maxRunes {
		runes := []rune(s)
		s = strings.TrimRight(string(runes[:maxRunes]), " ._")
	}
	return s
}

// BuildTxtFileName 生成对标主流阅读器的标准化 TXT 文件名：{3位序号}_{书名}_{BookID}.txt
func BuildTxtFileName(book model.Book) string {
	rank := book.Rank
	if rank <= 0 {
		rank = 999
	}
	safeName := SanitizeFileName(book.BookName, 32)
	safeID := SanitizeFileName(book.BookID, 24)
	return fmt.Sprintf("%03d_%s_%s.txt", rank, safeName, safeID)
}

func bookStatusLabel(status int) string {
	switch status {
	case 1:
		return "连载中"
	case 2:
		return "暂停"
	case 3:
		return "已完本"
	default:
		return "连载中"
	}
}

func indentParagraphs(raw string) string {
	norm := sign.NormalizeContent(raw)
	if norm == "" {
		return ""
	}
	paras := strings.Split(norm, "\n\n")
	out := make([]string, 0, len(paras))
	for _, p := range paras {
		p = strings.TrimLeft(p, " \t\u3000")
		if p != "" {
			out = append(out, "\u3000\u3000"+p)
		}
	}
	return strings.Join(out, "\n\n")
}

// FormatBookTxt 生成与起点/番茄阅读规范一致的标准 UTF-8 小说 TXT 文本
func FormatBookTxt(book model.Book, volumes []model.Volume, chapters []model.Chapter) string {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("《%s》\n", strings.TrimSpace(book.BookName)))
	author := strings.TrimSpace(book.AuthorName)
	if author == "" {
		author = "签约作者"
	}
	b.WriteString(fmt.Sprintf("作者：%s\n", author))

	cates := make([]string, 0, 3)
	for _, c := range []string{book.Cate1Name, book.Cate2Name, book.Cate3Name} {
		if tc := strings.TrimSpace(c); tc != "" {
			cates = append(cates, tc)
		}
	}
	if len(cates) > 0 {
		b.WriteString(fmt.Sprintf("分类：%s\n", strings.Join(cates, " · ")))
	}

	statusLine := fmt.Sprintf("状态：%s | 字数：%d 字", bookStatusLabel(book.BookStatus), book.WordCount)
	b.WriteString(statusLine + "\n")

	b.WriteString("\n【作品简介】\n")
	if intro := indentParagraphs(book.Introduction); intro != "" {
		b.WriteString(intro + "\n")
	} else {
		b.WriteString("\u3000\u3000暂无简介。\n")
	}
	b.WriteString("\n========================================\n")

	volNameMap := make(map[string]string, len(volumes))
	for _, v := range volumes {
		volNameMap[v.VolumeID] = v.VolumeName
	}

	sortedCh := make([]model.Chapter, len(chapters))
	copy(sortedCh, chapters)
	sort.Slice(sortedCh, func(i, j int) bool {
		return sortedCh[i].ChapterIndex < sortedCh[j].ChapterIndex
	})

	lastVolID := ""
	showVolumeHeaders := len(volumes) > 1
	for _, ch := range sortedCh {
		volID := strings.TrimSpace(ch.VolumeID)
		if volID == "" {
			volID = "-1"
		}
		if showVolumeHeaders && volID != lastVolID {
			vName := volNameMap[volID]
			if vName != "" && vName != "正文" {
				b.WriteString(fmt.Sprintf("\n【%s】\n", vName))
			}
			lastVolID = volID
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(ch.ChapterName))
		b.WriteString("\n\n")
		if body := indentParagraphs(ch.Content); body != "" {
			b.WriteString(body)
			b.WriteString("\n")
		}
	}

	return b.String()
}

// WriteBookTxt 将书籍完整标准 TXT 落盘至 novelsDir，并返回相对路径 novels/<filename>.txt
func WriteBookTxt(novelsDir string, book model.Book, volumes []model.Volume, chapters []model.Chapter) (string, error) {
	if err := os.MkdirAll(novelsDir, 0o755); err != nil {
		return "", err
	}
	fileName := BuildTxtFileName(book)
	targetPath := filepath.Join(novelsDir, fileName)

	// 若书籍 Rank 或书名变更，清理旧的同 bookId 文件，避免残留多个副本
	suffix := "_" + SanitizeFileName(book.BookID, 24) + ".txt"
	if entries, err := os.ReadDir(novelsDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), suffix) && entry.Name() != fileName {
				_ = os.Remove(filepath.Join(novelsDir, entry.Name()))
			}
		}
	}

	txt := FormatBookTxt(book, volumes, chapters)
	if err := os.WriteFile(targetPath, []byte(txt), 0o644); err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join("novels", fileName)), nil
}

// RemoveBookTxt 删除指定书籍在本地 novelsDir 下的 TXT 文件
func RemoveBookTxt(novelsDir, bookID string) {
	if novelsDir == "" || strings.TrimSpace(bookID) == "" {
		return
	}
	suffix := "_" + SanitizeFileName(bookID, 24) + ".txt"
	entries, err := os.ReadDir(novelsDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), suffix) {
			_ = os.Remove(filepath.Join(novelsDir, entry.Name()))
		}
	}
}

type manifestItem struct {
	BookID          string `json:"bookId"`
	BookName        string `json:"bookName"`
	AuthorName      string `json:"authorName"`
	Cate1Name       string `json:"cate1Name"`
	Cate2Name       string `json:"cate2Name"`
	Cate3Name       string `json:"cate3Name"`
	ChapterCount    int    `json:"chapterCount"`
	WordCount       int64  `json:"wordCount"`
	TargetWordCount int64  `json:"targetWordCount"`
	ContentStatus   string `json:"contentStatus"`
	TxtFilePath     string `json:"txtFilePath"`
}

// WriteManifest 在 novelsDir 下更新书库索引 manifest.json
func WriteManifest(novelsDir string, books []model.Book) error {
	if err := os.MkdirAll(novelsDir, 0o755); err != nil {
		return err
	}
	items := make([]manifestItem, 0, len(books))
	for _, bk := range books {
		items = append(items, manifestItem{
			BookID:          bk.BookID,
			BookName:        bk.BookName,
			AuthorName:      bk.AuthorName,
			Cate1Name:       bk.Cate1Name,
			Cate2Name:       bk.Cate2Name,
			Cate3Name:       bk.Cate3Name,
			ChapterCount:    bk.ChapterCount,
			WordCount:       bk.WordCount,
			TargetWordCount: bk.TargetWordCount,
			ContentStatus:   bk.ContentStatus,
			TxtFilePath:     bk.TxtFilePath,
		})
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(novelsDir, "manifest.json"), raw, 0o644)
}

// ParseTxtToChapters 解析上传的 TXT（兼容标准带书头格式及纯正文 TXT）为结构化章节
func ParseTxtToChapters(raw string) ParsedTxtBook {
	clean := strings.TrimPrefix(raw, "\ufeff")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	lines := strings.Split(clean, "\n")

	var out ParsedTxtBook
	var introLines []string
	var bodyStartIdx int
	inIntro := false
	seenDivider := false

	// 1. 解析顶部可选书头元信息（前 45 行内）
	maxHeaderScan := len(lines)
	if maxHeaderScan > 45 {
		maxHeaderScan = 45
	}
	for i := 0; i < maxHeaderScan; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			if inIntro {
				introLines = append(introLines, "")
			}
			continue
		}
		if reDividerLine.MatchString(trimmed) {
			seenDivider = true
			inIntro = false
			bodyStartIdx = i + 1
			break
		}
		if strings.HasPrefix(trimmed, "《") && strings.HasSuffix(trimmed, "》") && out.BookName == "" && i <= 3 {
			out.BookName = strings.TrimSuffix(strings.TrimPrefix(trimmed, "《"), "》")
			bodyStartIdx = i + 1
			continue
		}
		if strings.HasPrefix(trimmed, "作者：") || strings.HasPrefix(trimmed, "作者:") {
			out.AuthorName = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trimmed, "作者："), "作者:"))
			bodyStartIdx = i + 1
			continue
		}
		if strings.HasPrefix(trimmed, "分类：") || strings.HasPrefix(trimmed, "状态：") || strings.HasPrefix(trimmed, "标签：") {
			bodyStartIdx = i + 1
			continue
		}
		if strings.HasPrefix(trimmed, "推荐标题：") || strings.HasPrefix(trimmed, "推荐标题:") {
			out.RecommendTitle = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trimmed, "推荐标题："), "推荐标题:"))
			bodyStartIdx = i + 1
			continue
		}
		if trimmed == "【作品简介】" || trimmed == "【简介】" || trimmed == "简介：" {
			inIntro = true
			bodyStartIdx = i + 1
			continue
		}
		if inIntro {
			if reChapterHeading.MatchString(trimmed) || reBareSectionNum.MatchString(trimmed) {
				inIntro = false
				bodyStartIdx = i
				break
			}
			introLines = append(introLines, strings.TrimLeft(trimmed, " \t\u3000"))
			bodyStartIdx = i + 1
			continue
		}
		if !seenDivider {
			break
		}
	}
	if len(introLines) > 0 {
		out.Introduction = sign.NormalizeContent(strings.Join(introLines, "\n"))
	}

	// 2. 按章节标记切分正文
	type rawSection struct {
		title string
		isNum bool
		num   int
		paras []string
	}
	var sections []rawSection
	var preParas []string
	var cur *rawSection

	flushSection := func() {
		if cur == nil {
			return
		}
		// 过滤空段并修剪全角缩进
		cleanParas := make([]string, 0, len(cur.paras))
		for _, p := range cur.paras {
			tp := strings.TrimSpace(strings.TrimLeft(p, "\u3000"))
			if tp != "" {
				cleanParas = append(cleanParas, tp)
			}
		}
		if len(cleanParas) > 0 {
			cur.paras = cleanParas
			sections = append(sections, *cur)
		}
		cur = nil
	}

	for i := bodyStartIdx; i < len(lines); i++ {
		trimmed := strings.TrimSpace(strings.TrimLeft(lines[i], "\u3000"))
		if trimmed == "" || reDividerLine.MatchString(trimmed) {
			continue
		}
		if reChapterHeading.MatchString(trimmed) {
			flushSection()
			cur = &rawSection{title: trimmed}
			continue
		}
		if m := reBareSectionNum.FindStringSubmatch(trimmed); len(m) == 2 {
			num, _ := strconv.Atoi(m[1])
			if num > 0 && num < 500 {
				flushSection()
				cur = &rawSection{title: fmt.Sprintf("第%d章", num), isNum: true, num: num}
				continue
			}
		}
		if m := reNumberedHeading.FindStringSubmatch(trimmed); len(m) == 3 {
			num, _ := strconv.Atoi(m[1])
			sub := strings.TrimSpace(m[2])
			// 避免把 "1. 我..." 长句当标题，仅短句（<=16字）作为编号小标题
			if num > 0 && num < 500 && utf8.RuneCountInString(sub) <= 16 && !strings.ContainsAny(sub, "。！？") {
				flushSection()
				cur = &rawSection{title: fmt.Sprintf("第%d章 %s", num, sub)}
				continue
			}
		}
		if cur != nil {
			cur.paras = append(cur.paras, trimmed)
		} else {
			preParas = append(preParas, trimmed)
		}
	}
	flushSection()

	if len(sections) > 0 {
		// 若第一章之前还有引子正文（且非简介），将其并入第一章或作为楔子
		if len(preParas) > 0 && out.Introduction == "" {
			// 如果很短（<=8段且<=450字）作为简介，否则作为序章
			preText := strings.Join(preParas, "\n\n")
			if len(preParas) <= 8 && sign.CountWords(preText) <= 450 {
				out.Introduction = preText
			} else {
				out.Chapters = append(out.Chapters, ParsedChapter{
					ChapterName: "序章",
					Content:     preText,
				})
			}
		}
		for _, sec := range sections {
			title := sec.title
			if sec.isNum {
				if sub := deriveChapterSubtitle(sec.paras); sub != "" {
					title = fmt.Sprintf("第%d章 %s", sec.num, sub)
				}
			}
			out.Chapters = append(out.Chapters, ParsedChapter{
				ChapterName: title,
				Content:     strings.Join(sec.paras, "\n\n"),
			})
		}
		return out
	}

	// 3. 无显式章节标题时：按 2400 字左右自然段边界自动分章
	allParas := preParas
	if len(allParas) == 0 {
		return out
	}
	out.Chapters = splitParagraphsIntoChapters(allParas, 2400)
	return out
}

func splitParagraphsIntoChapters(paras []string, targetWords int64) []ParsedChapter {
	total := int64(0)
	for _, p := range paras {
		total += sign.CountWords(p)
	}
	if total <= targetWords+800 {
		title := "第1章"
		if sub := deriveChapterSubtitle(paras); sub != "" {
			title = "第1章 " + sub
		}
		return []ParsedChapter{{
			ChapterName: title,
			Content:     strings.Join(paras, "\n\n"),
		}}
	}

	var chapters []ParsedChapter
	var buf []string
	var bufWords int64
	idx := 1
	flush := func() {
		if len(buf) == 0 {
			return
		}
		title := fmt.Sprintf("第%d章", idx)
		if sub := deriveChapterSubtitle(buf); sub != "" {
			title = fmt.Sprintf("第%d章 %s", idx, sub)
		}
		chapters = append(chapters, ParsedChapter{
			ChapterName: title,
			Content:     strings.Join(buf, "\n\n"),
		})
		idx++
		buf = nil
		bufWords = 0
	}

	for i, p := range paras {
		buf = append(buf, p)
		bufWords += sign.CountWords(p)
		remain := total
		_ = remain
		if bufWords >= targetWords && i < len(paras)-2 {
			flush()
		}
	}
	flush()
	return chapters
}
