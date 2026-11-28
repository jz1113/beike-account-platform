package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
)

const legacyDemoMeituanAppSecret = "7231efeff1776f10663a8c7bf7a624e5"

func clientIP(r *http.Request) string {
	return extractClientIP(r)
}

func isProductionEnv() bool {
	envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
	if envMode == "" {
		envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	}
	return envMode == "production"
}

// withMeituanSign 包装美团拉取接口：执行网关开关、IP 白名单、日期必填、生产密钥校验、HMAC-SHA1+MD5 验签与调用日志记录
func (s *Server) withMeituanSign(endpoint string, handler func(w http.ResponseWriter, r *http.Request) (int, string, interface{})) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ip := extractClientIP(r)
		if ip == "" {
			ip = clientIP(r)
		}

		pullCfg, cfgErr := s.store.GetPlatformPullConfig("meituan_novel")
		if cfgErr != nil || pullCfg == nil {
			baseCfg, err := s.store.GetConfig()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, model.MeituanResponse{Code: 500, Msg: "读取服务配置失败", Data: nil})
				return
			}
			pullCfg = &model.PlatformPullConfig{
				BizLine:               "meituan_novel",
				Enabled:               true,
				SupplierName:          baseCfg.SupplierName,
				Protocol:              baseCfg.Protocol,
				Host:                  baseCfg.Host,
				AppSecret:             baseCfg.AppSecret,
				AppSeverAuthStaticKey: baseCfg.AppSeverAuthStaticKey,
				StrictSignCheck:       baseCfg.StrictSignCheck,
				RequiredDateParam:     baseCfg.RequiredDateParam,
			}
		}

		recordPullLog := func(signValid bool, statusCode int, msg string) {
			// 对验签失败或异常扫描流量按 IP 节流写入 pull_logs，防止伪造请求洪泛打爆数据库存储
			if (!signValid || statusCode >= 400) && !s.guard.AllowPullErrorLog(ip) {
				return
			}
			_ = s.store.InsertPullLog(model.PullLog{
				Direction:  "inbound",
				ScopeType:  "project",
				Channel:    "美团-小说业务",
				Endpoint:   endpoint,
				Query:      r.URL.RawQuery,
				ClientIP:   ip,
				SignValid:  signValid,
				StatusCode: statusCode,
				Message:    msg,
				DurationMs: time.Since(start).Milliseconds(),
			})
		}

		maxPullPerMin := 600
		if pullCfg.RateLimitQps > 0 {
			maxPullPerMin = pullCfg.RateLimitQps * 60
		}
		if allowed, waitSec := s.guard.AllowMeituanPull(ip, maxPullPerMin); !allowed {
			msg := fmt.Sprintf("来源 IP 请求过于频繁，请 %d 秒后再试", waitSec)
			recordPullLog(false, 429, msg)
			w.Header().Set("Retry-After", fmt.Sprintf("%d", waitSec))
			writeJSON(w, http.StatusTooManyRequests, model.MeituanResponse{Code: 429, Msg: msg, Data: nil})
			return
		}

		if !pullCfg.Enabled {
			msg := "美团小说拉取网关当前已暂停开放"
			recordPullLog(false, 503, msg)
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 503, Msg: msg, Data: nil})
			return
		}

		if !sign.MatchIPWhitelist(ip, pullCfg.IPWhitelist) {
			msg := "来源 IP 未在允许白名单内"
			recordPullLog(false, 403, msg)
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 403, Msg: msg, Data: nil})
			return
		}

		queryMap := make(map[string]string)
		for k, vals := range r.URL.Query() {
			if len(vals) > 0 {
				queryMap[k] = vals[0]
			}
		}
		providedSign := queryMap["sign"]

		// 检查可选必填日期参数（对应美团文档“需要拼接日期”）
		if pullCfg.RequiredDateParam != "" && strings.TrimSpace(queryMap[pullCfg.RequiredDateParam]) == "" {
			msg := fmt.Sprintf("缺少必填日期参数: %s", pullCfg.RequiredDateParam)
			recordPullLog(false, 400, msg)
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 400, Msg: msg, Data: nil})
			return
		}

		trimmedSecret := strings.TrimSpace(pullCfg.AppSecret)
		if pullCfg.StrictSignCheck && (trimmedSecret == "" || (isProductionEnv() && trimmedSecret == legacyDemoMeituanAppSecret)) {
			msg := "服务端尚未配置正式生产验签密钥"
			recordPullLog(false, 401, msg)
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 401, Msg: msg, Data: nil})
			return
		}

		signOK, _ := sign.Verify(queryMap, providedSign, pullCfg.AppSecret, pullCfg.AppSeverAuthStaticKey)
		if pullCfg.StrictSignCheck && !signOK {
			msg := "sign 验签失败"
			if providedSign == "" {
				msg = "缺少 sign 签名参数"
			}
			recordPullLog(false, 401, msg)
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 401, Msg: msg, Data: nil})
			return
		}

		bizCode, bizMsg, data := handler(w, r)
		logStatus := 200
		if bizCode != 0 {
			logStatus = bizCode
		}
		recordPullLog(signOK, logStatus, bizMsg)
		writeJSON(w, http.StatusOK, model.MeituanResponse{
			Code: bizCode,
			Msg:  bizMsg,
			Data: data,
		})
	}
}

// 2.1 查询供应商提供的书籍列表信息 GET /sign/book/list?sign={xxx}
func (s *Server) handleMeituanBookList(_ http.ResponseWriter, _ *http.Request) (int, string, interface{}) {
	books, err := s.store.ListBooks(true)
	if err != nil {
		return 500, "查询书籍列表异常", []struct{}{}
	}
	type item struct {
		BookID   string `json:"bookId"`
		BookName string `json:"bookName"`
	}
	out := make([]item, 0, len(books))
	for _, b := range books {
		out = append(out, item{BookID: b.BookID, BookName: b.BookName})
	}
	return 0, "success", out
}

func normalizeCommaTags(raw string) string {
	s := strings.ReplaceAll(raw, "，", ",")
	s = strings.ReplaceAll(s, "、", ",")
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if tp := strings.TrimSpace(p); tp != "" {
			out = append(out, tp)
		}
	}
	return strings.Join(out, ",")
}

func buildMeituanBookInfoPayload(book *model.Book) map[string]interface{} {
	payload := map[string]interface{}{
		"lastChapterUpdateTime": book.LastChapterUpdateTime,
		"cate1Name":             book.Cate1Name,
		"cate2Name":             book.Cate2Name,
		"cate3Name":             book.Cate3Name,
		"introduction":          book.Introduction,
		"authorName":            book.AuthorName,
		"wordCount":             book.WordCount,
		"keyword":               normalizeCommaTags(book.Keyword),
		"bookStatus":            book.BookStatus,
		"coverImageUrl":         book.CoverImageURL,
		"rank":                  book.Rank,
		"grade":                 book.Grade,
		"bookTag":               normalizeCommaTags(book.BookTag),
		"isShort":               book.IsShort,
		"bookName":              book.BookName,
		"isPaid":                book.IsPaid,
	}
	if book.IsPaid && book.PriceType != nil {
		payload["priceType"] = *book.PriceType
		if *book.PriceType == 2 && book.Price != nil {
			payload["price"] = *book.Price
		}
	}
	return payload
}

func buildMeituanVolumeListPayload(bookID string, vols []model.Volume) []model.Volume {
	if len(vols) == 0 {
		return []model.Volume{
			{
				BookID:      bookID,
				VolumeID:    "-1",
				VolumeName:  "正文",
				VolumeIndex: 1,
			},
		}
	}
	return vols
}

func buildMeituanChapterListPayload(book *model.Book, chapters []model.Chapter) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(chapters))
	for _, c := range chapters {
		volID := c.VolumeID
		if volID == "" {
			volID = "-1"
		}
		item := map[string]interface{}{
			"bookId":       c.BookID,
			"chapterId":    c.ChapterID,
			"volumeId":     volID,
			"chapterName":  c.ChapterName,
			"chapterIndex": c.ChapterIndex,
			"wordCount":    c.WordCount,
			"updateTime":   c.UpdateTime,
			"isPaid":       c.IsPaid,
		}
		if c.IsPaid {
			// 购买类型为按章（priceType=1），且本章收费时 price 必传
			if book.IsPaid && book.PriceType != nil && *book.PriceType == 1 && c.Price != nil {
				item["price"] = *c.Price
			}
			// 当 isPaid 为 true 时 freeViewRate 生效（0~100，未配置默认 0）
			rate := 0
			if c.FreeViewRate != nil {
				rate = *c.FreeViewRate
				if rate < 0 {
					rate = 0
				} else if rate > 100 {
					rate = 100
				}
			}
			item["freeViewRate"] = rate
		}
		out = append(out, item)
	}
	return out
}

// 2.2 查询书籍详情信息 GET /book/info?bookId={xxx}&sign={xxx}
func (s *Server) handleMeituanBookInfo(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	if bookID == "" {
		return 400, "缺少必填参数 bookId", nil
	}
	book, err := s.store.GetBook(bookID)
	if err != nil {
		return 500, "查询书籍详情异常", nil
	}
	if book == nil || !book.PublishedToMeituan {
		return 404, "书籍未上架或不存在", nil
	}
	return 0, "success", buildMeituanBookInfoPayload(book)
}

// 2.3 查询书籍关联卷列表信息 GET /volume/list?bookId={xxx}&sign={xxx}
func (s *Server) handleMeituanVolumeList(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	if bookID == "" {
		return 400, "缺少必填参数 bookId", []model.Volume{}
	}
	book, err := s.store.GetBook(bookID)
	if err != nil || book == nil || !book.PublishedToMeituan {
		return 404, "书籍未上架或不存在", []model.Volume{}
	}

	vols, err := s.store.ListVolumes(bookID)
	if err != nil {
		return 500, "查询卷列表异常", []model.Volume{}
	}
	return 0, "success", buildMeituanVolumeListPayload(bookID, vols)
}

// 2.4 查询书籍关联章节列表信息 GET /chapter/list?bookId={xxx}&sign={xxx}
func (s *Server) handleMeituanChapterList(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	if bookID == "" {
		return 400, "缺少必填参数 bookId", []map[string]interface{}{}
	}
	book, err := s.store.GetBook(bookID)
	if err != nil || book == nil || !book.PublishedToMeituan {
		return 404, "书籍未上架或不存在", []map[string]interface{}{}
	}

	chapters, err := s.store.ListChapters(bookID)
	if err != nil {
		return 500, "查询章节列表异常", []map[string]interface{}{}
	}
	return 0, "success", buildMeituanChapterListPayload(book, chapters)
}

// 2.5 查询章节内容信息 GET /chapter/content?bookId={xxx}&chapterId={xxx}&sign={xxx}
func (s *Server) handleMeituanChapterContent(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	chapterID := strings.TrimSpace(r.URL.Query().Get("chapterId"))
	if bookID == "" || chapterID == "" {
		return 400, "缺少必填参数 bookId 或 chapterId", nil
	}
	book, err := s.store.GetBook(bookID)
	if err != nil {
		return 500, "查询书籍状态异常", nil
	}
	if book == nil || !book.PublishedToMeituan {
		return 404, "书籍未上架或不存在", nil
	}
	ch, err := s.store.GetChapter(bookID, chapterID)
	if err != nil {
		return 500, "查询章节内容异常", nil
	}
	if ch == nil {
		return 404, "章节不存在", nil
	}
	return 0, "success", map[string]interface{}{
		"bookId":    ch.BookID,
		"chapterId": ch.ChapterID,
		"content":   sign.NormalizeContent(ch.Content),
	}
}
