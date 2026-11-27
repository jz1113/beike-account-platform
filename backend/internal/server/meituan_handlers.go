package server

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
)

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// withMeituanSign 包装美团拉取接口：执行参数提取、日期必填校验、HMAC-SHA1+MD5 验签与调用日志记录
func (s *Server) withMeituanSign(endpoint string, handler func(w http.ResponseWriter, r *http.Request) (int, string, interface{})) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		cfg, err := s.store.GetConfig()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, model.MeituanResponse{Code: 500, Msg: "读取服务配置失败", Data: nil})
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
		if cfg.RequiredDateParam != "" && strings.TrimSpace(queryMap[cfg.RequiredDateParam]) == "" {
			msg := fmt.Sprintf("缺少必填日期参数: %s", cfg.RequiredDateParam)
			_ = s.store.InsertPullLog(model.PullLog{
				Endpoint:   endpoint,
				Query:      r.URL.RawQuery,
				ClientIP:   clientIP(r),
				SignValid:  false,
				StatusCode: 400,
				Message:    msg,
				DurationMs: time.Since(start).Milliseconds(),
			})
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 400, Msg: msg, Data: nil})
			return
		}

		signOK, _ := sign.Verify(queryMap, providedSign, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
		if cfg.StrictSignCheck && !signOK {
			msg := "sign 验签失败"
			if providedSign == "" {
				msg = "缺少 sign 签名参数"
			}
			_ = s.store.InsertPullLog(model.PullLog{
				Endpoint:   endpoint,
				Query:      r.URL.RawQuery,
				ClientIP:   clientIP(r),
				SignValid:  false,
				StatusCode: 401,
				Message:    msg,
				DurationMs: time.Since(start).Milliseconds(),
			})
			writeJSON(w, http.StatusOK, model.MeituanResponse{Code: 401, Msg: msg, Data: nil})
			return
		}

		bizCode, bizMsg, data := handler(w, r)
		httpStatus := http.StatusOK
		logStatus := 200
		if bizCode != 0 {
			logStatus = bizCode
		}
		_ = s.store.InsertPullLog(model.PullLog{
			Endpoint:   endpoint,
			Query:      r.URL.RawQuery,
			ClientIP:   clientIP(r),
			SignValid:  signOK,
			StatusCode: logStatus,
			Message:    bizMsg,
			DurationMs: time.Since(start).Milliseconds(),
		})
		writeJSON(w, httpStatus, model.MeituanResponse{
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
	if book == nil {
		return 404, "书籍不存在", nil
	}

	payload := map[string]interface{}{
		"lastChapterUpdateTime": book.LastChapterUpdateTime,
		"cate1Name":             book.Cate1Name,
		"cate2Name":             book.Cate2Name,
		"cate3Name":             book.Cate3Name,
		"introduction":          book.Introduction,
		"authorName":            book.AuthorName,
		"wordCount":             book.WordCount,
		"keyword":               book.Keyword,
		"bookStatus":            book.BookStatus,
		"coverImageUrl":         book.CoverImageURL,
		"rank":                  book.Rank,
		"grade":                 book.Grade,
		"bookTag":               book.BookTag,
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
	return 0, "success", payload
}

// 2.3 查询书籍关联卷列表信息 GET /volume/list?bookId={xxx}&sign={xxx}
func (s *Server) handleMeituanVolumeList(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	if bookID == "" {
		return 400, "缺少必填参数 bookId", []model.Volume{}
	}
	book, err := s.store.GetBook(bookID)
	if err != nil || book == nil {
		return 404, "书籍不存在", []model.Volume{}
	}

	vols, err := s.store.ListVolumes(bookID)
	if err != nil {
		return 500, "查询卷列表异常", []model.Volume{}
	}
	if len(vols) == 0 {
		vols = []model.Volume{
			{
				BookID:      bookID,
				VolumeID:    "-1",
				VolumeName:  "正文",
				VolumeIndex: 1,
			},
		}
	}
	return 0, "success", vols
}

// 2.4 查询书籍关联章节列表信息 GET /chapter/list?bookId={xxx}&sign={xxx}
func (s *Server) handleMeituanChapterList(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	if bookID == "" {
		return 400, "缺少必填参数 bookId", []struct{}{}
	}
	book, err := s.store.GetBook(bookID)
	if err != nil || book == nil {
		return 404, "书籍不存在", []struct{}{}
	}

	chapters, err := s.store.ListChapters(bookID)
	if err != nil {
		return 500, "查询章节列表异常", []struct{}{}
	}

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
		// 购买类型为按章（priceType=1），且本章收费时该字段有效，其他场景不传
		if book.IsPaid && book.PriceType != nil && *book.PriceType == 1 && c.IsPaid && c.Price != nil {
			item["price"] = *c.Price
		}
		// 当 isPaid 为 true 时 freeViewRate 生效
		if c.IsPaid && c.FreeViewRate != nil {
			item["freeViewRate"] = *c.FreeViewRate
		}
		out = append(out, item)
	}
	return 0, "success", out
}

// 2.5 查询章节内容信息 GET /chapter/content?bookId={xxx}&chapterId={xxx}&sign={xxx}
func (s *Server) handleMeituanChapterContent(_ http.ResponseWriter, r *http.Request) (int, string, interface{}) {
	bookID := strings.TrimSpace(r.URL.Query().Get("bookId"))
	chapterID := strings.TrimSpace(r.URL.Query().Get("chapterId"))
	if bookID == "" || chapterID == "" {
		return 400, "缺少必填参数 bookId 或 chapterId", nil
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
