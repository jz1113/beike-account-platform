package novelops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"meituan-novel-backend/internal/sign"
)

// UCStoryResult 抓取并清洗整改后的单本 UC 小说结构化数据
type UCStoryResult struct {
	SourceURL          string          `json:"sourceUrl"`
	SourceBookID       string          `json:"sourceBookId"`
	BookName           string          `json:"bookName"`
	AuthorName         string          `json:"authorName"`
	CoverImageURL      string          `json:"coverImageUrl"`
	Introduction       string          `json:"introduction"`
	Cate1Name          string          `json:"cate1Name"`
	Cate2Name          string          `json:"cate2Name"`
	Cate3Name          string          `json:"cate3Name"`
	Keyword            string          `json:"keyword"`
	BookTag            string          `json:"bookTag"`
	RecommendTitle     string          `json:"recommendTitle"`
	WordCount          int64           `json:"wordCount"`
	RemainLockedWords  int64           `json:"remainLockedWords"`
	IsPreviewTruncated bool            `json:"isPreviewTruncated"`
	Chapters           []ParsedChapter `json:"chapters"`
	RawParagraphCount  int             `json:"rawParagraphCount"`
	RepairedJoinCount  int             `json:"repairedJoinCount"`
}

var (
	rePTag       = regexp.MustCompile(`(?is)<p[^>]*>(.*?)</p>`)
	reBrTag      = regexp.MustCompile(`(?is)<br\s*/?>`)
	reHTMLTag    = regexp.MustCompile(`<[^>]+>`)
	reNoiseLine  = regexp.MustCompile(`(?i)^(点击|打开|下载|立即).{0,16}(UC|uc|App|客户端|阅读全文|看全本)|^(全文完|未完待续|本文完)$`)
	reQuotePair  = regexp.MustCompile(`"([^"\n]{1,360})"`)
	reSecNumOnly = regexp.MustCompile(`^(?:0?[1-9]|[1-9]\d{1,2})$`)
	reSecCN      = regexp.MustCompile(`^(?:第\s*[0-9一二三四五六七八九十百千万零两〇]+\s*[章节回卷集篇](?:[\s：:·\-].*)?|楔子.*|序章.*)$`)
)

// ParseUCStoryURL 从 UC 链接的 Query 或 #! Hash 中提取文章 ID（cid / aid）及作者 wm_id
func ParseUCStoryURL(rawURL string) (idVal string, idType string, wmID string, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", "", errors.New("链接为空")
	}
	u, parseErr := url.Parse(trimmed)
	if parseErr != nil {
		return "", "", "", fmt.Errorf("无效 URL: %w", parseErr)
	}
	q := u.Query()
	wmID = strings.TrimSpace(q.Get("wm_id"))
	if cid := strings.TrimSpace(q.Get("wm_cid")); cid != "" {
		return cid, "cid", wmID, nil
	}
	if aid := strings.TrimSpace(q.Get("wm_aid")); aid != "" {
		return aid, "aid", wmID, nil
	}

	// 解析 #!wm_aid=xxx!!wm_id=yyy 形态
	frag := strings.TrimPrefix(u.Fragment, "!")
	if frag != "" {
		sep := "&"
		if strings.Contains(frag, "!!") {
			sep = "!!"
		}
		kv := map[string]string{}
		for _, part := range strings.Split(frag, sep) {
			if k, v, ok := strings.Cut(part, "="); ok {
				kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if wmID == "" {
			wmID = kv["wm_id"]
		}
		if cid := kv["wm_cid"]; cid != "" {
			return cid, "cid", wmID, nil
		}
		if aid := kv["wm_aid"]; aid != "" {
			return aid, "aid", wmID, nil
		}
	}
	return "", "", wmID, errors.New("未在链接中检测到 wm_cid 或 wm_aid")
}

// EnsureHTTPSCover 将 UC http://image.uc.cn 封面统一转为 https:// 防止混合内容拦截
func EnsureHTTPSCover(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "http://image.uc.cn") || strings.HasPrefix(s, "http://images.uc.cn") {
		return "https://" + strings.TrimPrefix(s, "http://")
	}
	return s
}

// MapMeituanCategory 将原表频道与故事分类映射为美团小说 2.2 标准三级类目（男频/女频/出版）
func MapMeituanCategory(channel, rawStoryCate, titleAndSample string) (cate1, cate2, cate3, keyword, bookTag string) {
	ch := strings.TrimSpace(channel)
	switch {
	case strings.Contains(ch, "女"):
		cate1 = "女频"
	case strings.Contains(ch, "出版"):
		cate1 = "出版"
	default:
		cate1 = "男频"
	}

	raw := strings.TrimSpace(rawStoryCate)
	if raw == "" {
		raw = "世情故事"
	}
	cate3 = raw

	// 明显包含玄幻/古武/修仙元素时归入奇幻玄幻
	if strings.Contains(titleAndSample, "帝兵") || strings.Contains(titleAndSample, "鉴器师") || strings.Contains(titleAndSample, "宗门") {
		cate2 = "奇幻玄幻"
	} else {
		switch raw {
		case "都市生活":
			if cate1 == "女频" {
				cate2 = "现代言情"
			} else {
				cate2 = "都市生活"
				cate3 = "都市百态"
			}
		case "世情故事", "民生民情", "热点故事":
			if cate1 == "女频" {
				cate2 = "现代言情"
			} else {
				cate2 = "都市生活"
			}
		case "家庭伦理", "情感伦理", "婚姻生活":
			if cate1 == "女频" {
				cate2 = "婚姻家庭"
			} else {
				cate2 = "现实百态"
			}
		case "情感复仇", "成长逆袭":
			if cate1 == "女频" {
				cate2 = "现言逆袭"
			} else {
				cate2 = "都市逆袭"
			}
		case "商战职场", "真实职业故事":
			cate2 = "职场商战"
		case "真实事件改编":
			cate2 = "现实纪实"
		default:
			if cate1 == "女频" {
				cate2 = "现代言情"
			} else {
				cate2 = "都市生活"
			}
		}
	}

	tags := []string{raw}
	if cate2 != "" && cate2 != raw {
		tags = append(tags, cate2)
	}
	if strings.Contains(titleAndSample, "总裁") || strings.Contains(titleAndSample, "董事长") || strings.Contains(titleAndSample, "集团") {
		tags = append(tags, "豪门总裁")
	}
	if strings.Contains(titleAndSample, "离婚") || strings.Contains(titleAndSample, "妻子") || strings.Contains(titleAndSample, "婚姻") {
		tags = append(tags, "婚姻情感")
	}
	if strings.Contains(titleAndSample, "复仇") || strings.Contains(titleAndSample, "打脸") || strings.Contains(titleAndSample, "反击") {
		tags = append(tags, "爽文逆袭")
	}
	if strings.Contains(titleAndSample, "79年") || strings.Contains(titleAndSample, "78年") {
		tags = append(tags, "年代故事")
	}

	// 去重保序
	seen := map[string]bool{}
	uniq := make([]string, 0, len(tags))
	for _, t := range tags {
		if t != "" && !seen[t] {
			seen[t] = true
			uniq = append(uniq, t)
		}
	}
	bookTag = strings.Join(uniq, ",")
	keyword = strings.Join(uniq, ",")
	return cate1, cate2, cate3, keyword, bookTag
}

type ucPreviewResp struct {
	Code int `json:"code"`
	Data struct {
		Title       string `json:"title"`
		SubTitle    string `json:"sub_title"`
		ContentID   string `json:"content_id"`
		OriginID    string `json:"origin_id"`
		CoverURL    string `json:"cover_url"`
		Category    string `json:"category"`
		PublishedAt string `json:"published_at"`
		Body        struct {
			Text string `json:"text"`
		} `json:"body"`
		Author struct {
			AuthorID   string `json:"author_id"`
			AuthorName string `json:"author_name"`
		} `json:"_author"`
		Extra struct {
			VerticalCoverURL string `json:"vertical_cover_url"`
			PaymentType      int    `json:"payment_type"`
			RelatedBook      struct {
				BookID       string `json:"book_id"`
				OrigBookID   string `json:"orig_book_id"`
				BookName     string `json:"book_name"`
				Introduction string `json:"introduction"`
				Extra        struct {
					AuthorName   string  `json:"author_name"`
					ClassName    string  `json:"class_name"`
					BookCover    string  `json:"book_cover"`
					TotalPrice   float64 `json:"total_price"`
					Desc         string  `json:"desc"`
					RemainCount  int64   `json:"inline_last_chapter_remain_count"`
				} `json:"extra"`
			} `json:"related_book"`
		} `json:"_extra"`
	} `json:"data"`
}

// FetchUCStory 请求 UC story-api（失败时对 aid 回退 articleinfo），并完成排版清洗与分章整改
func FetchUCStory(ctx context.Context, client *http.Client, rawURL, fallbackTitle, fallbackChannel, fallbackCate, recommendTitle string) (*UCStoryResult, error) {
	idVal, idType, _, err := ParseUCStoryURL(rawURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	endpoints := []string{
		fmt.Sprintf("https://story-api.uc.cn/api/v1/article/preview?biz_id=1002&_fetch_author=1&id=%s&id_type=%s", url.QueryEscape(idVal), idType),
	}
	if idType == "aid" {
		endpoints = append(endpoints, fmt.Sprintf("https://mparticle.uc.cn/api/articleinfo?aid=%s&source=2", url.QueryEscape(idVal)))
	}

	var parsed ucPreviewResp
	var lastErr error
	for _, ep := range endpoints {
		for attempt := 0; attempt < 2; attempt++ {
			req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
			if rErr != nil {
				lastErr = rErr
				continue
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148")
			req.Header.Set("Referer", "https://mparticle.uc.cn/")
			req.Header.Set("Accept", "application/json, text/plain, */*")

			resp, dErr := client.Do(req)
			if dErr != nil {
				lastErr = dErr
				time.Sleep(250 * time.Millisecond)
				continue
			}
			bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
				continue
			}
			if resp.StatusCode != http.StatusOK {
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
				time.Sleep(250 * time.Millisecond)
				continue
			}
			if jErr := json.Unmarshal(bodyBytes, &parsed); jErr != nil {
				lastErr = jErr
				continue
			}
			if strings.TrimSpace(parsed.Data.Body.Text) != "" {
				lastErr = nil
				break
			}
			lastErr = errors.New("返回正文为空")
		}
		if lastErr == nil && strings.TrimSpace(parsed.Data.Body.Text) != "" {
			break
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}

	d := parsed.Data
	bookName := strings.TrimSpace(fallbackTitle)
	remoteName := strings.TrimSpace(d.Extra.RelatedBook.BookName)
	if bookName == "" {
		bookName = remoteName
	} else if remoteName != "" && strings.Contains(bookName, "给给") && !strings.Contains(remoteName, "给给") {
		// 修正原表明显叠字笔误（例如 "每年给给爸妈260万" -> "每年给爸妈260万"）
		bookName = remoteName
	}
	if bookName == "" {
		bookName = strings.TrimSpace(d.Title)
	}

	authorName := strings.TrimSpace(d.Extra.RelatedBook.Extra.AuthorName)
	if authorName == "" {
		authorName = strings.TrimSpace(d.Author.AuthorName)
	}
	if authorName == "" {
		authorName = "签约作者"
	}

	cover := EnsureHTTPSCover(d.Extra.RelatedBook.Extra.BookCover)
	if cover == "" {
		cover = EnsureHTTPSCover(d.Extra.VerticalCoverURL)
	}
	if cover == "" {
		cover = EnsureHTTPSCover(d.CoverURL)
	}

	sourceBookID := strings.TrimSpace(d.Extra.RelatedBook.BookID)
	if sourceBookID == "" {
		sourceBookID = fmt.Sprintf("%s:%s", idType, idVal)
	}

	rawCate := strings.TrimSpace(fallbackCate)
	if rawCate == "" {
		rawCate = strings.TrimSpace(d.Extra.RelatedBook.Extra.ClassName)
	}

	recTitle := strings.TrimSpace(recommendTitle)
	if recTitle == "" {
		recTitle = strings.TrimSpace(d.Title)
	}

	intro, chapters, totalWords, rawCount, joinedCount := RectifyUCStoryHTML(d.Body.Text, d.SubTitle, recTitle)
	cate1, cate2, cate3, kw, tags := MapMeituanCategory(fallbackChannel, rawCate, bookName+" "+recTitle+" "+intro)

	remainWords := d.Extra.RelatedBook.Extra.RemainCount
	return &UCStoryResult{
		SourceURL:          rawURL,
		SourceBookID:       sourceBookID,
		BookName:           bookName,
		AuthorName:         authorName,
		CoverImageURL:      cover,
		Introduction:       intro,
		Cate1Name:          cate1,
		Cate2Name:          cate2,
		Cate3Name:          cate3,
		Keyword:            kw,
		BookTag:            tags,
		RecommendTitle:     recTitle,
		WordCount:          totalWords,
		RemainLockedWords:  remainWords,
		IsPreviewTruncated: remainWords > 0,
		Chapters:           chapters,
		RawParagraphCount:  rawCount,
		RepairedJoinCount:  joinedCount,
	}, nil
}

// RectifyUCStoryHTML 清洗 UC <p> 富文本，修复断句与直引号，抽取精修简介与起点/番茄风标准章节
func RectifyUCStoryHTML(bodyHTML, subTitle, recommendTitle string) (intro string, chapters []ParsedChapter, totalWords int64, rawParaCount int, repairedCount int) {
	rawParas := extractHTMLParagraphs(bodyHTML)
	rawParaCount = len(rawParas)

	// 1. 基础清洗：规范引号、剔除杂讯行
	cleaned := make([]string, 0, len(rawParas))
	for _, p := range rawParas {
		p = normalizeQuotes(p)
		p = strings.TrimSpace(strings.TrimLeft(p, "\u3000"))
		if p == "" || reNoiseLine.MatchString(p) {
			continue
		}
		cleaned = append(cleaned, p)
	}

	// 2. 合并硬断行残句（仅在段尾无终结标点、且下一段非章节号/左引号时合并）
	paras, joins := repairBrokenLines(cleaned)
	repairedCount = joins

	// 3. 识别章节分隔标记
	type secBlock struct {
		isNum bool
		num   int
		title string
		paras []string
	}
	var leadParas []string
	var sections []secBlock
	var cur *secBlock

	flush := func() {
		if cur != nil && len(cur.paras) > 0 {
			sections = append(sections, *cur)
		}
		cur = nil
	}

	for _, p := range paras {
		if reSecNumOnly.MatchString(p) {
			n, _ := strconv.Atoi(p)
			if n > 0 && n < 500 {
				flush()
				cur = &secBlock{isNum: true, num: n}
				continue
			}
		}
		if reSecCN.MatchString(p) {
			flush()
			cur = &secBlock{title: p}
			continue
		}
		if cur != nil {
			cur.paras = append(cur.paras, p)
		} else {
			leadParas = append(leadParas, p)
		}
	}
	flush()

	// 4. 构建精修简介：优先提取首个章节标记前的导语钩子；确保在完整句末收尾
	if len(sections) > 0 && len(leadParas) > 0 {
		intro = buildCleanIntro(leadParas, 380)
	}
	if intro == "" {
		if len(sections) > 0 && len(sections[0].paras) > 0 {
			intro = buildCleanIntro(sections[0].paras, 240)
		} else if len(leadParas) > 0 {
			intro = buildCleanIntro(leadParas, 240)
		} else if st := strings.TrimSpace(subTitle); st != "" {
			intro = buildCleanIntro([]string{normalizeQuotes(st)}, 240)
		} else {
			intro = strings.TrimSpace(recommendTitle)
		}
	}

	// 5. 生成最终章节列表（不保留裸 "01"/"02"，统一规范为 "第X章 副标题"）
	if len(sections) > 0 {
		if len(leadParas) > 8 && sign.CountWords(strings.Join(leadParas, "\n\n")) > 600 {
			chapters = append(chapters, ParsedChapter{
				ChapterName: "楔子",
				Content:     strings.Join(leadParas, "\n\n"),
			})
		}
		for _, sec := range sections {
			title := sec.title
			if sec.isNum {
				if sub := deriveChapterSubtitle(sec.paras); sub != "" {
					title = fmt.Sprintf("第%d章 %s", sec.num, sub)
				} else {
					title = fmt.Sprintf("第%d章", sec.num)
				}
			}
			chapters = append(chapters, ParsedChapter{
				ChapterName: title,
				Content:     strings.Join(sec.paras, "\n\n"),
			})
		}
	} else {
		chapters = splitParagraphsIntoChapters(paras, 2400)
	}

	for _, ch := range chapters {
		totalWords += sign.CountWords(ch.Content)
	}
	return intro, chapters, totalWords, rawParaCount, repairedCount
}

func extractHTMLParagraphs(rawHTML string) []string {
	matches := rePTag.FindAllStringSubmatch(rawHTML, -1)
	var out []string
	if len(matches) > 0 {
		for _, m := range matches {
			inner := reBrTag.ReplaceAllString(m[1], "\n")
			inner = reHTMLTag.ReplaceAllString(inner, "")
			inner = html.UnescapeString(inner)
			for _, sub := range strings.Split(inner, "\n") {
				if ts := strings.TrimSpace(sub); ts != "" {
					out = append(out, ts)
				}
			}
		}
		return out
	}
	plain := reBrTag.ReplaceAllString(rawHTML, "\n")
	plain = reHTMLTag.ReplaceAllString(plain, "\n")
	plain = html.UnescapeString(plain)
	for _, line := range strings.Split(plain, "\n") {
		if ts := strings.TrimSpace(line); ts != "" {
			out = append(out, ts)
		}
	}
	return out
}

func normalizeQuotes(s string) string {
	// 将成对英文双引号转化为中文弯引号，避免中西文混排割裂感
	if !strings.Contains(s, `"`) {
		return s
	}
	return reQuotePair.ReplaceAllString(s, "“$1”")
}

func isSectionMarkerLine(s string) bool {
	return reSecNumOnly.MatchString(s) || reSecCN.MatchString(s)
}

func endsWithTerminalPunct(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	if r == utf8.RuneError {
		return true
	}
	switch r {
	case '。', '！', '？', '…', '；', '：', '”', '’', '」', '』', '）', '】', '.', '!', '?', ';', ':', '"', '\'', '—', '~', '～':
		return true
	default:
		return false
	}
}

func startsWithQuoteOrMarker(s string) bool {
	if isSectionMarkerLine(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s)
	switch r {
	case '“', '‘', '「', '『', '"', '【', '（':
		return true
	default:
		return false
	}
}

func repairBrokenLines(paras []string) ([]string, int) {
	if len(paras) <= 1 {
		return paras, 0
	}
	var out []string
	joins := 0
	for i := 0; i < len(paras); i++ {
		cur := paras[i]
		for !isSectionMarkerLine(cur) && !endsWithTerminalPunct(cur) && i+1 < len(paras) {
			next := paras[i+1]
			// 仅当下一段不是章节标记、不是独立引语段且合并后不构成超长块时拼接
			if isSectionMarkerLine(next) || startsWithQuoteOrMarker(next) {
				break
			}
			// 短标题/人名独立行除外，但截断断行通常较短或以逗号结尾
			if utf8.RuneCountInString(cur) <= 12 && !strings.ContainsAny(cur, "，,、") && utf8.RuneCountInString(next) > 25 {
				break
			}
			cur += next
			i++
			joins++
		}
		out = append(out, cur)
	}
	return out, joins
}

func buildCleanIntro(paras []string, maxRunes int) string {
	var joined []string
	curRunes := 0
	for _, p := range paras {
		rCount := utf8.RuneCountInString(p)
		if curRunes > 0 && curRunes+rCount > maxRunes {
			break
		}
		joined = append(joined, p)
		curRunes += rCount
		if curRunes >= maxRunes-40 {
			break
		}
	}
	if len(joined) == 0 && len(paras) > 0 {
		// 单段过长时回退到句末标点截断
		runes := []rune(paras[0])
		if len(runes) <= maxRunes {
			return paras[0]
		}
		cut := maxRunes
		for k := maxRunes; k >= maxRunes/2; k-- {
			switch runes[k-1] {
			case '。', '！', '？', '”', '…':
				cut = k
				goto done
			}
		}
	done:
		return string(runes[:cut])
	}
	return strings.Join(joined, "\n\n")
}

// deriveChapterSubtitle 从章节前几段提炼 5~14 字的干净短分句作为起点/番茄风章节副标题
func deriveChapterSubtitle(paras []string) string {
	limit := len(paras)
	if limit > 4 {
		limit = 4
	}
	for i := 0; i < limit; i++ {
		p := paras[i]
		// 优先尝试剥离引号内的对白或叙事短句
		clauses := strings.FieldsFunc(p, func(r rune) bool {
			return r == '。' || r == '！' || r == '？' || r == '，' || r == '；' || r == '：' || r == '“' || r == '”' || r == '"'
		})
		for _, c := range clauses {
			tc := strings.TrimSpace(c)
			tc = strings.Trim(tc, "、…—~～.!?()（）【】")
			rc := utf8.RuneCountInString(tc)
			if rc >= 5 && rc <= 13 {
				// 避免纯时间词或代词碎片
				if strings.HasPrefix(tc, "第二天") || strings.HasPrefix(tc, "半小时后") || strings.HasPrefix(tc, "这一刻") {
					continue
				}
				return tc
			}
		}
	}
	return ""
}
