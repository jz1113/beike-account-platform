package novelops

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

// ExcelBookRow 解析自 Excel/CSV 的单条书单记录
type ExcelBookRow struct {
	RowNo           int    `json:"rowNo"`
	Seq             int    `json:"seq"`
	ExternalBookID  string `json:"externalBookId"`
	BookName        string `json:"bookName"`
	AuthorName      string `json:"authorName"`
	RawCategory     string `json:"rawCategory"`
	Channel         string `json:"channel"`
	Cate2Name       string `json:"cate2Name"`
	Cate3Name       string `json:"cate3Name"`
	TargetWordCount int64  `json:"targetWordCount"`
	SourceURL       string `json:"sourceUrl"`
	RecommendTitle  string `json:"recommendTitle"`
	Introduction    string `json:"introduction"`
	Keyword         string `json:"keyword"`
	BookTag         string `json:"bookTag"`
}

// ParseBookSheetBytes 自动识别 .xlsx 或 .csv 书单文件并解析为统一结构
func ParseBookSheetBytes(filename string, raw []byte) ([]ExcelBookRow, error) {
	return ParseBookSheetBytesWithMapper(filename, raw, nil)
}

// ParseBookSheetBytesWithMapper 支持传入自定义模板列映射回调函数，按治理中心发布表头解析书单
func ParseBookSheetBytesWithMapper(filename string, raw []byte, customMapper func(headers []string) ([]int, bool)) ([]ExcelBookRow, error) {
	lower := strings.ToLower(strings.TrimSpace(filename))
	var rows [][]string
	if strings.HasSuffix(lower, ".csv") {
		clean := DecodeTextBytes(raw)
		r := csv.NewReader(strings.NewReader(clean))
		r.FieldsPerRecord = -1
		for {
			rec, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			rows = append(rows, rec)
		}
	} else {
		f, err := excelize.OpenReader(bytes.NewReader(raw), excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20})
		if err != nil {
			return nil, fmt.Errorf("解析 Excel 失败: %w", err)
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("Excel 无有效工作表")
		}
		allRows, err := f.GetRows(sheets[0])
		if err != nil {
			return nil, err
		}
		rows = allRows
	}

	if len(rows) < 2 {
		return nil, fmt.Errorf("表格数据为空（至少需要表头与一行数据）")
	}

	colIdx := map[string]int{
		"seq": -1, "bookId": -1, "bookName": -1, "author": -1,
		"rawCate": -1, "channel": -1, "cate2": -1, "cate3": -1,
		"words": -1, "url": -1, "recTitle": -1, "intro": -1,
		"keyword": -1, "tag": -1,
	}
	if customMapper != nil {
		if pos, ok := customMapper(rows[0]); ok && len(pos) >= 9 {
			tplKeys := []string{"seq", "bookName", "author", "channel", "cate2", "words", "url", "recTitle", "intro"}
			for i, k := range tplKeys {
				if pos[i] >= 0 {
					colIdx[k] = pos[i]
				}
			}
		}
	}
	for idx, h := range rows[0] {
		th := strings.TrimSpace(strings.TrimSuffix(h, "*"))
		switch {
		case th == "序号" && colIdx["seq"] < 0:
			colIdx["seq"] = idx
		case (th == "外部书号" || strings.EqualFold(th, "bookId")) && colIdx["bookId"] < 0:
			colIdx["bookId"] = idx
		case (th == "书名" || th == "书籍名称" || strings.EqualFold(th, "bookName")) && colIdx["bookName"] < 0:
			colIdx["bookName"] = idx
		case (th == "作者" || th == "作者名" || strings.EqualFold(th, "authorName")) && colIdx["author"] < 0:
			colIdx["author"] = idx
		case (th == "故事分类" || th == "分类") && colIdx["rawCate"] < 0:
			colIdx["rawCate"] = idx
		case (th == "频道" || th == "一级分类" || strings.EqualFold(th, "cate1Name")) && colIdx["channel"] < 0:
			colIdx["channel"] = idx
		case (th == "二级分类" || strings.EqualFold(th, "cate2Name")) && colIdx["cate2"] < 0:
			colIdx["cate2"] = idx
		case (th == "三级分类" || strings.EqualFold(th, "cate3Name")) && colIdx["cate3"] < 0:
			colIdx["cate3"] = idx
		case (th == "字数" || th == "原表字数" || strings.EqualFold(th, "wordCount")) && colIdx["words"] < 0:
			colIdx["words"] = idx
		case (th == "链接" || th == "源站链接" || strings.EqualFold(th, "sourceUrl")) && colIdx["url"] < 0:
			colIdx["url"] = idx
		case (th == "标题" || th == "推荐标题" || strings.EqualFold(th, "recommendTitle")) && colIdx["recTitle"] < 0:
			colIdx["recTitle"] = idx
		case (th == "简介" || th == "书籍简介" || strings.EqualFold(th, "introduction")) && colIdx["intro"] < 0:
			colIdx["intro"] = idx
		case (th == "关键词" || strings.EqualFold(th, "keyword")) && colIdx["keyword"] < 0:
			colIdx["keyword"] = idx
		case (th == "标签" || strings.EqualFold(th, "bookTag")) && colIdx["tag"] < 0:
			colIdx["tag"] = idx
		}
	}

	// 兜底适配 7 列固定顺序：序号,书名,故事分类,频道,字数,链接,标题
	if colIdx["bookName"] < 0 && len(rows[0]) >= 6 {
		colIdx["seq"] = 0
		colIdx["bookName"] = 1
		colIdx["rawCate"] = 2
		colIdx["channel"] = 3
		colIdx["words"] = 4
		colIdx["url"] = 5
		if len(rows[0]) >= 7 {
			colIdx["recTitle"] = 6
		}
	}

	cell := func(row []string, key string) string {
		idx := colIdx[key]
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	var out []ExcelBookRow
	for i := 1; i < len(rows); i++ {
		r := rows[i]
		name := cell(r, "bookName")
		urlStr := cell(r, "url")
		if name == "" && urlStr == "" {
			continue
		}
		seq, _ := strconv.Atoi(cell(r, "seq"))
		if seq <= 0 {
			seq = i
		}
		wordsStr := strings.ReplaceAll(cell(r, "words"), ",", "")
		words, _ := strconv.ParseInt(wordsStr, 10, 64)
		out = append(out, ExcelBookRow{
			RowNo:           i + 1,
			Seq:             seq,
			ExternalBookID:  cell(r, "bookId"),
			BookName:        name,
			AuthorName:      cell(r, "author"),
			RawCategory:     cell(r, "rawCate"),
			Channel:         cell(r, "channel"),
			Cate2Name:       cell(r, "cate2"),
			Cate3Name:       cell(r, "cate3"),
			TargetWordCount: words,
			SourceURL:       urlStr,
			RecommendTitle:  cell(r, "recTitle"),
			Introduction:    cell(r, "intro"),
			Keyword:         cell(r, "keyword"),
			BookTag:         cell(r, "tag"),
		})
	}
	return out, nil
}

// ScrapeJobResult 单行并发抓取结果
type ScrapeJobResult struct {
	Row    ExcelBookRow
	Story  *UCStoryResult
	Err    error
	Source string // "uc" | "none"
}

func isBlockedUCScrapeIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		if ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127 {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

var sharedUCScrapeTransport = func() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedUCScrapeIP(ip) {
					return nil, fmt.Errorf("禁止抓取内网或保留 IP 地址: %s", host)
				}
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("域名 %s DNS 解析失败: %v", host, err)
			}
			allowed := make([]string, 0, len(ips))
			for _, ipAddr := range ips {
				if isBlockedUCScrapeIP(ipAddr.IP) {
					return nil, fmt.Errorf("域名 %s 解析命中内网或受限 IP 地址，已阻止连接", host)
				}
				allowed = append(allowed, net.JoinHostPort(ipAddr.IP.String(), port))
			}
			var lastErr error
			for _, target := range allowed {
				conn, dErr := dialer.DialContext(ctx, network, target)
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			return nil, lastErr
		},
	}
}()

var sharedUCScrapeClient = &http.Client{
	Timeout:   16 * time.Second,
	Transport: sharedUCScrapeTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("重定向次数过多")
		}
		if req == nil || req.URL == nil {
			return errors.New("无效的重定向地址")
		}
		scheme := strings.ToLower(req.URL.Scheme)
		if scheme != "http" && scheme != "https" {
			return errors.New("重定向协议不受支持")
		}
		if parsed, err := url.Parse(req.URL.String()); err != nil || parsed.Hostname() == "" {
			return errors.New("重定向目标主机无效")
		}
		return nil
	},
}

// BatchFetchUCStores 并发抓取书单中的 UC 链接，返回按原序号排列的结果
func BatchFetchUCStores(ctx context.Context, rows []ExcelBookRow, workers int) []ScrapeJobResult {
	if workers <= 0 {
		workers = 6
	}
	results := make([]ScrapeJobResult, len(rows))
	client := sharedUCScrapeClient

	type job struct {
		idx int
		row ExcelBookRow
	}
	jobs := make(chan job, len(rows))
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				r := j.row
				if !strings.Contains(r.SourceURL, "mparticle.uc.cn") {
					results[j.idx] = ScrapeJobResult{Row: r, Source: "none"}
					continue
				}
				story, err := FetchUCStory(ctx, client, r.SourceURL, r.BookName, r.Channel, r.RawCategory, r.RecommendTitle)
				results[j.idx] = ScrapeJobResult{
					Row:    r,
					Story:  story,
					Err:    err,
					Source: "uc",
				}
			}
		}()
	}

	for i, r := range rows {
		jobs <- job{idx: i, row: r}
	}
	close(jobs)
	wg.Wait()
	return results
}
