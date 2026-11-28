package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/novelops"
	"meituan-novel-backend/internal/sign"
	"meituan-novel-backend/internal/store"
)

func (s *Server) nextAutoBookID(existingBooks []model.Book, preferredSeq int) (string, map[string]bool) {
	used := make(map[string]bool, len(existingBooks))
	for _, b := range existingBooks {
		used[b.BookID] = true
	}
	if preferredSeq > 0 {
		cand := fmt.Sprintf("MT%04d", preferredSeq)
		if !used[cand] {
			return cand, used
		}
	}
	for n := 1; ; n++ {
		cand := fmt.Sprintf("MT%04d", n)
		if !used[cand] {
			return cand, used
		}
	}
}

func inferBookGrade(targetWords, actualWords int64) string {
	w := targetWords
	if w <= 0 {
		w = actualWords
	}
	switch {
	case w >= 30000:
		return "S"
	case w >= 20000:
		return "A"
	case w >= 10000:
		return "B"
	default:
		return "C"
	}
}

func (s *Server) persistScrapedBook(
	bookID string,
	row novelops.ExcelBookRow,
	story *novelops.UCStoryResult,
	orgID int64,
	orgName, actorName string,
	autoPublish bool,
) (*model.Book, int, error) {
	now := time.Now().UnixMilli()
	var bk model.Book
	bk.BookID = bookID
	bk.Rank = row.Seq
	if bk.Rank <= 0 {
		bk.Rank = 1
	}
	bk.OrgID = orgID
	bk.OrgName = orgName
	bk.UploaderName = actorName
	bk.BookStatus = 3
	bk.TargetWordCount = row.TargetWordCount
	bk.SourceURL = row.SourceURL
	bk.RecommendTitle = row.RecommendTitle
	bk.PublishedToMeituan = autoPublish
	if autoPublish {
		bk.AuditStatus = "approved"
	} else {
		bk.AuditStatus = "pending"
	}

	if story != nil {
		bk.BookName = story.BookName
		bk.AuthorName = story.AuthorName
		bk.CoverImageURL = story.CoverImageURL
		bk.Introduction = story.Introduction
		bk.Cate1Name = story.Cate1Name
		bk.Cate2Name = story.Cate2Name
		bk.Cate3Name = story.Cate3Name
		bk.Keyword = story.Keyword
		bk.BookTag = story.BookTag
		bk.SourceBookID = story.SourceBookID
		if bk.RecommendTitle == "" {
			bk.RecommendTitle = story.RecommendTitle
		}
		bk.WordCount = story.WordCount
		bk.IsShort = (row.TargetWordCount <= 80000 || story.WordCount <= 80000)
		bk.Grade = inferBookGrade(row.TargetWordCount, story.WordCount)
		if story.IsPreviewTruncated || (row.TargetWordCount > 0 && float64(story.WordCount) < float64(row.TargetWordCount)*0.85) {
			bk.ContentStatus = "partial_preview"
		} else {
			bk.ContentStatus = "complete"
		}
	} else {
		c1, c2, c3, kw, tag := novelops.MapMeituanCategory(row.Channel, row.RawCategory, row.BookName+" "+row.RecommendTitle)
		bk.BookName = row.BookName
		bk.AuthorName = row.AuthorName
		if bk.AuthorName == "" {
			bk.AuthorName = "签约作者"
		}
		bk.Cate1Name = c1
		bk.Cate2Name = c2
		if row.Cate2Name != "" {
			bk.Cate2Name = row.Cate2Name
		}
		bk.Cate3Name = c3
		if row.Cate3Name != "" {
			bk.Cate3Name = row.Cate3Name
		}
		bk.Introduction = row.Introduction
		if bk.Introduction == "" {
			bk.Introduction = row.RecommendTitle
		}
		bk.Keyword = row.Keyword
		if bk.Keyword == "" {
			bk.Keyword = kw
		}
		bk.BookTag = row.BookTag
		if bk.BookTag == "" {
			bk.BookTag = tag
		}
		if idVal, idType, _, err := novelops.ParseUCStoryURL(row.SourceURL); err == nil {
			bk.SourceBookID = idType + ":" + idVal
		}
		bk.IsShort = row.TargetWordCount <= 80000
		bk.Grade = inferBookGrade(row.TargetWordCount, 0)
		bk.ContentStatus = "empty"
	}
	bk.LastChapterUpdateTime = now

	if err := s.store.SaveBook(bk); err != nil {
		return nil, 0, err
	}

	importedChapters := 0
	if story != nil && len(story.Chapters) > 0 {
		n, err := s.store.ReplaceBookChapters(bk.BookID, "-1", story.Chapters)
		if err != nil {
			return nil, 0, err
		}
		importedChapters = n
	}
	saved, _ := s.store.GetBook(bk.BookID)
	return saved, importedChapters, nil
}

// POST /api/books/import-excel 上传并解析 Excel/CSV 书单（可选并发抓取 UC 链接）
func (s *Server) handleImportBooksExcel(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 或 .csv 书单文件")
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取上传文件失败")
		return
	}

	rows, err := novelops.ParseBookSheetBytesWithMapper(header.Filename, raw, func(headers []string) ([]int, bool) {
		return s.store.MapBizRowByTemplate("meituan_novel", "MEITUAN_BOOK_BATCH", headers)
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	scrapeUC := r.FormValue("scrapeUc") != "0" && r.FormValue("scrapeUc") != "false"
	autoPublishFlag := r.FormValue("autoPublish") == "1" || r.FormValue("autoPublish") == "true"

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		autoPublishFlag = false
	}

	var results []novelops.ScrapeJobResult
	if scrapeUC {
		results = novelops.BatchFetchUCStores(r.Context(), rows, 8)
	} else {
		results = make([]novelops.ScrapeJobResult, len(rows))
		for i, row := range rows {
			results[i] = novelops.ScrapeJobResult{Row: row, Source: "none"}
		}
	}

	rules, rulesErr := s.store.GetBizRuleConfig("meituan_novel")
	existingBooks, _ := s.store.ListBooks(false)
	_, usedIDs := s.nextAutoBookID(existingBooks, 0)
	seenSource := make(map[string]string)
	seenName := make(map[string]string)
	for _, b := range existingBooks {
		if b.SourceBookID != "" {
			seenSource[b.SourceBookID] = b.BookName
		}
		if b.BookName != "" {
			seenName[b.BookName] = b.BookID
		}
	}

	var importedBooks, skippedDuplicates, failedScrapes, totalChapters, previewOnlyBooks int
	var totalWords int64
	var anomalies []string

	seqCounter := len(existingBooks) + 1
	for _, res := range results {
		row := res.Row
		if res.Err != nil {
			failedScrapes++
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》抓取失败: %v", row.Seq, row.BookName, res.Err))
		}

		finalName := row.BookName
		authorName := row.AuthorName
		intro := row.Introduction
		kw := row.Keyword
		sourceKey := ""
		if res.Story != nil {
			if res.Story.BookName != "" && res.Story.BookName != row.BookName {
				anomalies = append(anomalies, fmt.Sprintf("第%d行书名纠偏: 「%s」→「%s」", row.Seq, row.BookName, res.Story.BookName))
				finalName = res.Story.BookName
			}
			if res.Story.AuthorName != "" {
				authorName = res.Story.AuthorName
			}
			if res.Story.Introduction != "" {
				intro = res.Story.Introduction
			}
			if res.Story.Keyword != "" {
				kw = res.Story.Keyword
			}
			sourceKey = res.Story.SourceBookID
		} else if idVal, idType, _, pErr := novelops.ParseUCStoryURL(row.SourceURL); pErr == nil {
			sourceKey = idType + ":" + idVal
		}

		if sourceKey != "" {
			if dupName, ok := seenSource[sourceKey]; ok {
				skippedDuplicates++
				if isSupplier {
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》与历史书库同源重复，已自动去重跳过", row.Seq, finalName))
				} else {
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》与已入库《%s》同源(%s)，已自动去重跳过", row.Seq, finalName, dupName, sourceKey))
				}
				continue
			}
		}
		if _, ok := seenName[finalName]; ok {
			skippedDuplicates++
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》书名重复，已自动跳过", row.Seq, finalName))
			continue
		}

		if rulesErr == nil {
			if hit := store.CheckForbiddenWords(rules.ForbiddenWords, finalName, intro, row.RecommendTitle, kw); hit != "" {
				anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》命中业务违禁词「%s」，已拦截跳过", row.Seq, finalName, hit))
				continue
			}
			if res.Story != nil {
				chHit := ""
				for _, ch := range res.Story.Chapters {
					if hit := store.CheckForbiddenWords(rules.ForbiddenWords, ch.ChapterName, ch.Content); hit != "" {
						chHit = hit
						break
					}
				}
				if chHit != "" {
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》正文命中业务违禁词「%s」，已拦截跳过", row.Seq, finalName, chHit))
					continue
				}
			}
			if rules.EnableDatabankDedup {
				if dup, detail := s.store.CheckBizDatabankSubmission("meituan_novel", row.ExternalBookID, finalName, authorName, row.SourceURL, sourceKey); dup {
					skippedDuplicates++
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》命中历史查重底库（%s），已自动跳过", row.Seq, finalName, detail))
					continue
				}
			}
		}

		bookID := strings.TrimSpace(row.ExternalBookID)
		if bookID == "" || usedIDs[bookID] {
			cand := fmt.Sprintf("MT%04d", row.Seq)
			for usedIDs[cand] {
				seqCounter++
				cand = fmt.Sprintf("MT%04d", seqCounter)
			}
			bookID = cand
		}
		usedIDs[bookID] = true

		// 严禁将 0 章节空书或不满足上架规则的书籍自动设为已上架
		rowAutoPublish := autoPublishFlag
		if rowAutoPublish {
			if res.Story == nil || len(res.Story.Chapters) == 0 {
				rowAutoPublish = false
				anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》无正文或抓取失败，已保留为待审核未上架状态", row.Seq, finalName))
			} else if rulesErr == nil {
				if rules.RequireCoverOnPublish && strings.TrimSpace(res.Story.CoverImageURL) == "" {
					rowAutoPublish = false
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》缺少封面图，已保留为待审核未上架状态", row.Seq, finalName))
				} else if rules.MinPublishChapters > 0 && len(res.Story.Chapters) < rules.MinPublishChapters {
					rowAutoPublish = false
					anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》章节数不足 %d 章，已保留为待审核未上架状态", row.Seq, finalName, rules.MinPublishChapters))
				}
			}
		}

		saved, chCount, pErr := s.persistScrapedBook(bookID, row, res.Story, orgID, orgName, actorName, rowAutoPublish)
		if pErr != nil {
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》入库失败: %v", row.Seq, finalName, pErr))
			continue
		}

		if sourceKey != "" {
			seenSource[sourceKey] = finalName
		}
		seenName[finalName] = bookID
		importedBooks++
		totalChapters += chCount
		if saved != nil {
			totalWords += saved.WordCount
			if saved.ContentStatus == "partial_preview" {
				previewOnlyBooks++
			}
		}
	}

	_ = s.store.SyncAllBookTxtManifest()
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "批量导入书单并抓取", header.Filename,
		fmt.Sprintf("总行=%d, 入库=%d, 去重=%d, 章节=%d, 字数=%d", len(rows), importedBooks, skippedDuplicates, totalChapters, totalWords))

	writeOK(w, map[string]any{
		"totalRows":         len(rows),
		"importedBooks":     importedBooks,
		"skippedDuplicates": skippedDuplicates,
		"failedScrapes":     failedScrapes,
		"scrapedChapters":   totalChapters,
		"totalWords":        totalWords,
		"previewOnlyBooks":  previewOnlyBooks,
		"anomalies":         anomalies,
	})
}

// POST /api/books/scrape-url 抓取单个 UC 小说链接并入库
func (s *Server) handleScrapeBookURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SourceURL       string `json:"sourceUrl"`
		BookName        string `json:"bookName"`
		Channel         string `json:"channel"`
		RawCategory     string `json:"rawCategory"`
		TargetWordCount int64  `json:"targetWordCount"`
		RecommendTitle  string `json:"recommendTitle"`
		AutoPublish     bool   `json:"autoPublish"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if strings.TrimSpace(req.SourceURL) == "" {
		writeErr(w, http.StatusBadRequest, "请填写源站小说链接")
		return
	}

	story, err := novelops.FetchUCStory(r.Context(), nil, req.SourceURL, req.BookName, req.Channel, req.RawCategory, req.RecommendTitle)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "抓取源站链接失败: "+err.Error())
		return
	}

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	autoPublish := req.AutoPublish
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		autoPublish = false
	}

	if rules, rErr := s.store.GetBizRuleConfig("meituan_novel"); rErr == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, story.BookName, story.Introduction, req.RecommendTitle, story.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "书籍内容命中业务违禁词规则：「"+hit+"」")
			return
		}
		for _, ch := range story.Chapters {
			if hit := store.CheckForbiddenWords(rules.ForbiddenWords, ch.ChapterName, ch.Content); hit != "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("章节《%s》命中业务违禁词规则：「%s」", ch.ChapterName, hit))
				return
			}
		}
		if rules.EnableDatabankDedup {
			if dup, detail := s.store.CheckBizDatabankSubmission("meituan_novel", "", story.BookName, story.AuthorName, req.SourceURL, story.SourceBookID); dup {
				writeErr(w, http.StatusBadRequest, "该书目命中美团小说历史查重底库（「"+detail+"」），已自动拦截")
				return
			}
		}
		if autoPublish {
			if len(story.Chapters) == 0 || (rules.RequireCoverOnPublish && strings.TrimSpace(story.CoverImageURL) == "") || (rules.MinPublishChapters > 0 && len(story.Chapters) < rules.MinPublishChapters) {
				autoPublish = false
			}
		}
	} else if len(story.Chapters) == 0 {
		autoPublish = false
	}

	if dup, _ := s.store.FindBookBySourceOrName(story.SourceBookID, req.SourceURL, story.BookName); dup != nil {
		if isSupplier {
			writeErr(w, http.StatusConflict, "该书目与库内已有书目重名或同源，不可重复入库")
		} else {
			writeErr(w, http.StatusConflict, fmt.Sprintf("该书已存在（%s / %s），请在详情中点击更新或重新抓取", dup.BookID, dup.BookName))
		}
		return
	}

	existingBooks, _ := s.store.ListBooks(false)
	bookID, _ := s.nextAutoBookID(existingBooks, len(existingBooks)+1)
	row := novelops.ExcelBookRow{
		Seq:             len(existingBooks) + 1,
		BookName:        story.BookName,
		Channel:         req.Channel,
		RawCategory:     req.RawCategory,
		TargetWordCount: req.TargetWordCount,
		SourceURL:       req.SourceURL,
		RecommendTitle:  req.RecommendTitle,
	}
	saved, chCount, err := s.persistScrapedBook(bookID, row, story, orgID, orgName, actorName, autoPublish)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "入库失败: "+err.Error())
		return
	}
	_ = s.store.SyncAllBookTxtManifest()
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "单链抓取入库", story.BookName,
		fmt.Sprintf("bookId=%s, 章节=%d, 字数=%d", bookID, chCount, story.WordCount))
	writeOK(w, map[string]any{
		"book":     saved,
		"chapters": chCount,
		"repaired": story.RepairedJoinCount,
	})
}

// POST /api/books/{bookId}/rescrape 根据既有 sourceUrl 重新抓取清洗
func (s *Server) handleRescrapeBook(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他供应商名下的书籍")
		return
	}
	if strings.TrimSpace(existing.SourceURL) == "" {
		writeErr(w, http.StatusBadRequest, "该书籍未绑定源站链接")
		return
	}
	story, err := novelops.FetchUCStory(r.Context(), nil, existing.SourceURL, existing.BookName, existing.Cate1Name, existing.Cate3Name, existing.RecommendTitle)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "重新抓取失败: "+err.Error())
		return
	}
	if rules, rErr := s.store.GetBizRuleConfig("meituan_novel"); rErr == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, story.BookName, story.Introduction, story.Keyword); hit != "" {
			writeErr(w, http.StatusBadRequest, "抓取内容命中业务违禁词规则：「"+hit+"」")
			return
		}
		for _, ch := range story.Chapters {
			if hit := store.CheckForbiddenWords(rules.ForbiddenWords, ch.ChapterName, ch.Content); hit != "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("抓取章节《%s》命中业务违禁词规则：「%s」", ch.ChapterName, hit))
				return
			}
		}
	}
	existing.AuthorName = story.AuthorName
	if story.CoverImageURL != "" {
		existing.CoverImageURL = story.CoverImageURL
	}
	if story.Introduction != "" {
		existing.Introduction = story.Introduction
	}
	if isSupplier || (claims != nil && claims.Role == "biz_uploader") {
		existing.PublishedToMeituan = false
		existing.AuditStatus = "pending"
	}
	if err := s.store.SaveBook(*existing); err != nil {
		if strings.Contains(err.Error(), "同名同作者") || store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, "更新书目失败: "+err.Error())
		return
	}
	chCount, err := s.store.ReplaceBookChapters(bookID, "-1", story.Chapters)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新章节失败: "+err.Error())
		return
	}
	_ = s.store.SyncAllBookTxtManifest()
	updated, _ := s.store.GetBook(bookID)
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "重新抓取源站", existing.BookName,
		fmt.Sprintf("bookId=%s, 章节=%d", bookID, chCount))
	writeOK(w, map[string]any{"book": updated, "chapters": chCount})
}

// POST /api/books/{bookId}/import-txt 上传完整版 TXT 补全/覆盖全书章节
func (s *Server) handleImportBookTxt(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权编辑其他供应商名下的书籍")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "表单解析失败")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .txt 小说正文文件")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取 TXT 文件失败")
		return
	}

	parsed := novelops.ParseTxtToChapters(novelops.DecodeTextBytes(raw))
	if len(parsed.Chapters) == 0 {
		writeErr(w, http.StatusBadRequest, "未解析出有效正文内容")
		return
	}
	if rules, rErr := s.store.GetBizRuleConfig("meituan_novel"); rErr == nil {
		if hit := store.CheckForbiddenWords(rules.ForbiddenWords, parsed.Introduction); hit != "" {
			writeErr(w, http.StatusBadRequest, "作品简介命中业务违禁词规则：「"+hit+"」")
			return
		}
		for _, ch := range parsed.Chapters {
			if rules.MinChapterWords > 0 && sign.CountWords(sign.NormalizeContent(ch.Content)) < int64(rules.MinChapterWords) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("章节「%s」正文字数未达到最低要求 %d 字", ch.ChapterName, rules.MinChapterWords))
				return
			}
			if hit := store.CheckForbiddenWords(rules.ForbiddenWords, ch.ChapterName, ch.Content); hit != "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("章节「%s」命中业务违禁词规则：「%s」", ch.ChapterName, hit))
				return
			}
		}
	}
	volumeID := strings.TrimSpace(r.FormValue("volumeId"))
	if volumeID == "" {
		volumeID = "-1"
	}
	replaceAll := r.FormValue("replaceAll") != "0" && r.FormValue("replaceAll") != "false"

	var imported int
	if replaceAll {
		if parsed.Introduction != "" {
			existing.Introduction = parsed.Introduction
			_ = s.store.SaveBook(*existing)
		}
		imported, err = s.store.ReplaceBookChapters(bookID, volumeID, parsed.Chapters)
	} else {
		items := make([]struct {
			ChapterName string `json:"chapterName"`
			Content     string `json:"content"`
		}, len(parsed.Chapters))
		for i, c := range parsed.Chapters {
			items[i].ChapterName = c.ChapterName
			items[i].Content = c.Content
		}
		imported, err = s.store.BatchImportChapters(bookID, volumeID, items)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导入章节失败: "+err.Error())
		return
	}

	// 若原表目标字数比本次全本导入略大（允许少许差异）或无目标字数，且本次导入远超试读字数，同步修正 targetWordCount 标记为完整
	updated, _ := s.store.GetBook(bookID)
	if updated != nil && replaceAll && updated.WordCount > 0 {
		if updated.TargetWordCount == 0 || float64(updated.WordCount) >= float64(updated.TargetWordCount)*0.85 {
			updated.ContentStatus = "complete"
			_ = s.store.SaveBook(*updated)
		}
	}
	s.demoteBookOnLowPrivEdit(claims, isSupplier, existing)
	updated, _ = s.store.GetBook(bookID)
	_ = s.store.SyncAllBookTxtManifest()

	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "上传TXT补全全本", existing.BookName,
		fmt.Sprintf("bookId=%s, replaceAll=%v, 导入章节=%d", bookID, replaceAll, imported))
	writeOK(w, map[string]any{
		"imported": imported,
		"book":     updated,
	})
}

// GET /api/books/{bookId}/export.txt 下载单本起点/番茄标准排版 UTF-8 TXT
func (s *Server) handleExportBookTxt(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	bk, err := s.store.GetBook(bookID)
	if err != nil || bk == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && bk.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权下载其他供应商书籍")
		return
	}
	vols, _ := s.store.ListVolumes(bookID)
	chs, _ := s.store.ListChapters(bookID)
	txt := novelops.FormatBookTxt(*bk, vols, chs)
	filename := novelops.BuildTxtFileName(*bk)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))
	_, _ = w.Write([]byte(txt))
}

// ValidateBookForMeituan 依据美团《三方接口文档（2026）》核验书籍与章节字段是否合规
func ValidateBookForMeituan(book model.Book, chapters []model.Chapter) []string {
	var issues []string
	if strings.TrimSpace(book.BookName) == "" {
		issues = append(issues, "书名(bookName)不能为空")
	}
	if strings.TrimSpace(book.AuthorName) == "" {
		issues = append(issues, "作者名(authorName)不能为空")
	}
	if book.Cate1Name != "男频" && book.Cate1Name != "女频" && book.Cate1Name != "出版" {
		issues = append(issues, "一级类目(cate1Name)必须为 男频 / 女频 / 出版 三选一")
	}
	if strings.TrimSpace(book.Cate2Name) == "" {
		issues = append(issues, "二级类目(cate2Name)不能为空")
	}
	if strings.TrimSpace(book.Introduction) == "" {
		issues = append(issues, "书籍简介(introduction)不能为空")
	}
	if book.BookStatus != 1 && book.BookStatus != 2 && book.BookStatus != 3 {
		issues = append(issues, "连载状态(bookStatus)必须为 1(连载) / 2(暂停) / 3(完本)")
	}
	if book.Grade != "S" && book.Grade != "A" && book.Grade != "B" && book.Grade != "C" {
		issues = append(issues, "书籍等级(grade)必须为 S / A / B / C")
	}
	if len(chapters) == 0 {
		issues = append(issues, "书籍尚未录入章节，至少需包含 1 个有效章节")
		return issues
	}

	paidChapters := 0
	for i, ch := range chapters {
		if ch.ChapterIndex != i {
			issues = append(issues, fmt.Sprintf("章节索引(chapterIndex)需从 0 连续递增，第 %d 章索引为 %d", i+1, ch.ChapterIndex))
			break
		}
		if strings.TrimSpace(ch.ChapterName) == "" {
			issues = append(issues, fmt.Sprintf("第 %d 章名称不能为空", i+1))
			break
		}
		if sign.CountWords(sign.NormalizeContent(ch.Content)) == 0 {
			issues = append(issues, fmt.Sprintf("章节《%s》正文不能为空", ch.ChapterName))
			break
		}
		if ch.IsPaid {
			paidChapters++
			if book.IsPaid && book.PriceType != nil && *book.PriceType == 1 {
				if ch.Price == nil || *ch.Price <= 0 {
					issues = append(issues, fmt.Sprintf("按章付费模式下，收费章节《%s》必须设置单章价格（分）", ch.ChapterName))
					break
				}
			}
			if ch.FreeViewRate != nil && (*ch.FreeViewRate < 0 || *ch.FreeViewRate > 100) {
				issues = append(issues, fmt.Sprintf("章节《%s》试读比例(freeViewRate)需在 0~100 之间", ch.ChapterName))
				break
			}
		}
	}

	if book.IsPaid {
		if book.PriceType == nil || (*book.PriceType != 1 && *book.PriceType != 2) {
			issues = append(issues, "付费书籍必须指定付费类型 priceType（1-分章 / 2-整本）")
		} else if *book.PriceType == 2 {
			if book.Price == nil || *book.Price <= 0 {
				issues = append(issues, "整本购买模式(priceType=2)下，整本价格(price，单位分)必填且需大于 0")
			}
		}
		if paidChapters == 0 {
			issues = append(issues, "付费书籍至少需配置 1 个收费章节（isPaid=true）")
		}
	}

	return issues
}

func buildMeituanBooksWorkbook(books []model.Book, chaptersByBook map[string][]model.Chapter) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "美团小说合作书单"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{
		"序号(rank)", "书籍ID(bookId)", "书籍名称(bookName)", "作者名(authorName)",
		"一级类目(cate1Name)", "二级类目(cate2Name)", "三级类目(cate3Name)",
		"是否短篇(isShort)", "连载状态(bookStatus)", "等级(grade)",
		"当前字数_字(wordCount)", "总章节数(章)", "是否付费(isPaid)",
		"付费类型(priceType)", "整本价格_分(price)", "付费起始章",
		"单章价格_分(price)", "试读比例_%(freeViewRate)",
		"关键字(keyword)", "书籍标签(bookTag)", "封面图(coverImageUrl)",
		"书籍简介(introduction)", "最近更新时间",
	}
	for c, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(c+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	styleHeader, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1677FF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	lastCol, _ := excelize.CoordinatesToCellName(len(headers), 1)
	_ = f.SetCellStyle(sheet, "A1", lastCol, styleHeader)

	statusMap := map[int]string{1: "1-连载", 2: "2-暂停", 3: "3-完本"}

	for idx, b := range books {
		r := idx + 2
		shortStr := "false"
		if b.IsShort {
			shortStr = "true"
		}
		paidStr := "false"
		priceTypeStr := ""
		var bookPrice any = ""
		var startPaidOrder any = ""
		var chapterPrice any = ""
		var freeRate any = ""

		if b.IsPaid {
			paidStr = "true"
			if b.PriceType != nil {
				if *b.PriceType == 2 {
					priceTypeStr = "2-整本"
					if b.Price != nil {
						bookPrice = *b.Price
					}
				} else {
					priceTypeStr = "1-分章"
				}
			}
			chs := chaptersByBook[b.BookID]
			for _, c := range chs {
				if c.IsPaid {
					startPaidOrder = c.ChapterIndex + 1
					if c.Price != nil && b.PriceType != nil && *b.PriceType == 1 {
						chapterPrice = *c.Price
					}
					if c.FreeViewRate != nil {
						freeRate = *c.FreeViewRate
					} else {
						freeRate = 0
					}
					break
				}
			}
		}

		updateStr := ""
		if b.LastChapterUpdateTime > 0 {
			updateStr = time.UnixMilli(b.LastChapterUpdateTime).Format("2006-01-02 15:04:05")
		}

		vals := []any{
			b.Rank, b.BookID, b.BookName, b.AuthorName,
			b.Cate1Name, b.Cate2Name, b.Cate3Name,
			shortStr, statusMap[b.BookStatus], b.Grade,
			b.WordCount, b.ChapterCount, paidStr,
			priceTypeStr, bookPrice, startPaidOrder,
			chapterPrice, freeRate,
			b.Keyword, b.BookTag, b.CoverImageURL,
			b.Introduction, updateStr,
		}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}

	widths := []float64{11, 12, 26, 16, 14, 14, 14, 12, 14, 10, 16, 12, 12, 14, 15, 12, 15, 16, 24, 24, 38, 48, 20}
	for c, w := range widths {
		colName, _ := excelize.ColumnNumberToName(c + 1)
		_ = f.SetColWidth(sheet, colName, colName, w)
	}

	// 工作表 2：SOP 1.1 填报规范说明
	sopSheet := "填报格式与SOP规范说明"
	_, _ = f.NewSheet(sopSheet)
	sopRows := [][]string{
		{"规范项", "美团 SOP & 三方接口文档（2026 付费节点版）要求说明"},
		{"1.1 合作书单提报", "供应商每次新增或更新小说，均需按规定 Excel 格式先提供合作书单给美团侧对接人，字段与单位以此表头为准。"},
		{"1.2 开平后台入驻", "登录 https://game.meituan.com/#/ 扫码登录后，主体类型选择「外部合作主体」，经营类目勾选「小说供给」，商户地址需与营业执照一致。"},
		{"1.3 审核加急", "提交企业信用信息公示截图及签约授权书后，需携带主体全称联系美团商务人员加急审核。"},
		{"一级类目(cate1Name)", "不论长篇/短篇/出版，一级类目必为：男频、女频、出版 三选一。"},
		{"连载状态(bookStatus)", "Integer 枚举：1-连载，2-暂停，3-完本。"},
		{"付费配置(priceType / price)", "整本购买：书 isPaid=true, priceType=2, 书 price 必填（单位：分）；免费章节 isPaid=false，收费章节 isPaid=true。"},
		{"单章购买与试读比例", "单章购买：书 isPaid=true, priceType=1；收费章节 isPaid=true 且章 price 必填（单位：分），freeViewRate 取值 0~100 表示免费试读百分比。"},
		{"正文段落规范", "/chapter/content 接口返回的 content 需使用 \\n\\n 作为段落分隔符；章节索引 chapterIndex 从 0 依次递增。"},
	}
	for rIdx, row := range sopRows {
		for cIdx, val := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			_ = f.SetCellValue(sopSheet, cell, val)
		}
	}
	_ = f.SetColStyle(sopSheet, "A", styleHeader)
	_ = f.SetColWidth(sopSheet, "A", "A", 26)
	_ = f.SetColWidth(sopSheet, "B", "B", 96)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GET /api/books/export.xlsx 导出美团 SOP 1.1 标准 .xlsx 合作书单（默认仅导出已上架书目，?scope=all 导出全库）
func (s *Server) handleExportBooksXlsx(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, _ := s.actorOrgScope(r)
	onlyPublished := r.URL.Query().Get("scope") != "all"
	books, err := s.store.ListBooksScoped(onlyPublished, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询书单失败")
		return
	}
	chMap, _ := s.store.GetFirstPaidChapterMap()
	xlsxBytes, err := buildMeituanBooksWorkbook(books, chMap)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 Excel 失败")
		return
	}
	filename := fmt.Sprintf("美团小说合作书单_%s.xlsx", time.Now().Format("20060102"))
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))
	_, _ = w.Write(xlsxBytes)
}

// GET /api/books/export-txt.zip 打包全库标准 TXT 文件与合作书单 Excel
func (s *Server) handleExportBooksTxtZip(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, _ := s.actorOrgScope(r)
	books, err := s.store.ListBooksScoped(false, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询书单失败")
		return
	}

	filename := fmt.Sprintf("美团小说标准TXT全库_%s.zip", time.Now().Format("20060102"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))

	zw := zip.NewWriter(w)
	defer zw.Close()

	chMap := make(map[string][]model.Chapter, len(books))
	for _, bk := range books {
		vols, _ := s.store.ListVolumes(bk.BookID)
		chs, _ := s.store.ListChapters(bk.BookID)
		for _, ch := range chs {
			if ch.IsPaid {
				ch.Content = ""
				chMap[bk.BookID] = []model.Chapter{ch}
				break
			}
		}
		txt := novelops.FormatBookTxt(bk, vols, chs)
		entryName := "novels/" + novelops.BuildTxtFileName(bk)
		if fw, fErr := zw.Create(entryName); fErr == nil {
			_, _ = fw.Write([]byte(txt))
		}
	}

	if xlsxBytes, err := buildMeituanBooksWorkbook(books, chMap); err == nil {
		if fw, fErr := zw.Create("美团小说合作书单.xlsx"); fErr == nil {
			_, _ = fw.Write(xlsxBytes)
		}
	}
}

type pricingNodeReq struct {
	BookIDs               []string `json:"bookIds,omitempty"`
	IsPaid                bool     `json:"isPaid"`
	PriceType             int      `json:"priceType"`
	BookPriceFen          int      `json:"bookPriceFen"`
	StartPaidChapterOrder int      `json:"startPaidChapterOrder"`
	ChapterPriceFen       int      `json:"chapterPriceFen"`
	FreeViewRate          int      `json:"freeViewRate"`
}

// POST /api/books/{bookId}/pricing-node 单书付费模式与起付章节节点一键配置
func (s *Server) handleSetBookPricingNode(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	claims := getClaims(r)
	existing, _ := s.store.GetBook(bookID)
	if existing == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权配置其他供应商名下的书籍")
		return
	}
	var req pricingNodeReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	freeCnt, paidCnt, effStart, err := s.store.ApplyBookPricingNode(
		bookID, req.IsPaid, req.PriceType, req.BookPriceFen,
		req.StartPaidChapterOrder, req.ChapterPriceFen, req.FreeViewRate,
	)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.demoteBookOnLowPrivEdit(claims, isSupplier, existing)
	updated, _ := s.store.GetBook(bookID)
	s.store.RecordBizLog("meituan_novel", existing.OrgID, orgName, uid, actorName, "配置付费节点", existing.BookName,
		fmt.Sprintf("isPaid=%v, priceType=%d, 起付章=%d, 免费=%d章, 付费=%d章", req.IsPaid, req.PriceType, effStart, freeCnt, paidCnt))
	writeOK(w, map[string]any{
		"book":               updated,
		"freeChapters":       freeCnt,
		"paidChapters":       paidCnt,
		"effectiveStartRank": effStart,
	})
}

// POST /api/books/batch-pricing 批量配置多本书籍的付费策略与付费节点
func (s *Server) handleBatchBookPricing(w http.ResponseWriter, r *http.Request) {
	var req pricingNodeReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if len(req.BookIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择至少一本书籍")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "供应商无权执行批量付费节点配置")
		return
	}
	var affected int
	var skipped []string
	for _, id := range req.BookIDs {
		if _, _, _, err := s.store.ApplyBookPricingNode(
			id, req.IsPaid, req.PriceType, req.BookPriceFen,
			req.StartPaidChapterOrder, req.ChapterPriceFen, req.FreeViewRate,
		); err != nil {
			skipped = append(skipped, fmt.Sprintf("%s: %v", id, err))
		} else {
			affected++
		}
	}
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "批量配置付费节点", strconv.Itoa(affected)+" 本",
		fmt.Sprintf("isPaid=%v, priceType=%d, startOrder=%d", req.IsPaid, req.PriceType, req.StartPaidChapterOrder))
	writeOK(w, map[string]any{
		"affected": affected,
		"skipped":  skipped,
	})
}

// GET /api/books/{bookId}/meituan-check 单书美团 2.1~2.5 接口合规校验与标准报文预览
func (s *Server) handleCheckBookMeituan(w http.ResponseWriter, r *http.Request) {
	bookID := r.PathValue("bookId")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	bk, err := s.store.GetBook(bookID)
	if err != nil || bk == nil {
		writeErr(w, http.StatusNotFound, "书籍不存在")
		return
	}
	if isSupplier && bk.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权体检其他供应商书籍")
		return
	}
	vols, _ := s.store.ListVolumes(bookID)
	chs, _ := s.store.ListChapters(bookID)
	issues := ValidateBookForMeituan(*bk, chs)
	if rules, rErr := s.store.GetBizRuleConfig("meituan_novel"); rErr == nil {
		if rules.RequireCoverOnPublish && strings.TrimSpace(bk.CoverImageURL) == "" {
			issues = append(issues, "业务规则要求上架书籍必须配置封面图链接")
		}
		if rules.MinPublishChapters > 0 && len(chs) < rules.MinPublishChapters {
			issues = append(issues, fmt.Sprintf("业务规则要求至少 %d 章方可上架（当前 %d 章）", rules.MinPublishChapters, len(chs)))
		}
	}

	freeCnt := 0
	paidCnt := 0
	startPaidOrder := 0
	for i, c := range chs {
		if c.IsPaid {
			paidCnt++
			if startPaidOrder == 0 {
				startPaidOrder = i + 1
			}
		} else {
			freeCnt++
		}
	}

	chPreview := buildMeituanChapterListPayload(bk, chs)
	if len(chPreview) > 5 {
		chPreview = chPreview[:5]
	}

	var firstContent any
	if len(chs) > 0 {
		norm := sign.NormalizeContent(chs[0].Content)
		runes := []rune(norm)
		if len(runes) > 300 {
			norm = string(runes[:300]) + "..."
		}
		firstContent = map[string]any{
			"bookId":    chs[0].BookID,
			"chapterId": chs[0].ChapterID,
			"content":   norm,
		}
	}

	writeOK(w, map[string]any{
		"ready":  len(issues) == 0,
		"issues": issues,
		"paidSummary": map[string]any{
			"isPaid":         bk.IsPaid,
			"priceType":      bk.PriceType,
			"price":          bk.Price,
			"freeChapters":   freeCnt,
			"paidChapters":   paidCnt,
			"startPaidOrder": startPaidOrder,
		},
		"preview": map[string]any{
			"bookInfo":       buildMeituanBookInfoPayload(bk),
			"volumeList":     buildMeituanVolumeListPayload(bookID, vols),
			"chapterList":    chPreview,
			"chapterContent": firstContent,
		},
	})
}

// POST /api/books/batch-action 批量上架、下架、审核或删除书籍
func (s *Server) handleBatchBooksAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BookIDs []string `json:"bookIds"`
		Action  string   `json:"action"` // publish | unpublish | approve | delete
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if len(req.BookIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择至少一本书籍")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "供应商无权执行批量治理操作")
		return
	}

	claims := getClaims(r)
	if req.Action == "delete" && claims != nil && claims.Role != "admin" && claims.Role != "biz_lead" {
		writeErr(w, http.StatusForbidden, "仅部门负责人或管理员可执行批量删除")
		return
	}

	var affected int
	var errorsList []string
	rules, _ := s.store.GetBizRuleConfig("meituan_novel")

	for _, id := range req.BookIDs {
		bk, _ := s.store.GetBook(id)
		if bk == nil {
			continue
		}
		switch req.Action {
		case "publish":
			if rules.RequireCoverOnPublish && strings.TrimSpace(bk.CoverImageURL) == "" {
				errorsList = append(errorsList, fmt.Sprintf("《%s》缺少封面", bk.BookName))
				continue
			}
			if rules.MinPublishChapters > 0 && bk.ChapterCount < rules.MinPublishChapters {
				errorsList = append(errorsList, fmt.Sprintf("《%s》不足 %d 章", bk.BookName, rules.MinPublishChapters))
				continue
			}
			chs, _ := s.store.ListChapters(id)
			if issues := ValidateBookForMeituan(*bk, chs); len(issues) > 0 {
				errorsList = append(errorsList, fmt.Sprintf("《%s》%s", bk.BookName, issues[0]))
				continue
			}
			if err := s.store.SetBookPublish(id, true); err == nil {
				affected++
			}
		case "unpublish":
			if err := s.store.SetBookPublish(id, false); err == nil {
				affected++
			}
		case "approve":
			if err := s.store.AuditBook(id, "approved"); err == nil {
				affected++
			}
		case "reject":
			if err := s.store.AuditBook(id, "rejected"); err == nil {
				affected++
			}
		case "delete":
			if err := s.store.DeleteBook(id); err == nil {
				affected++
			}
		default:
			writeErr(w, http.StatusBadRequest, "不支持的批量动作: "+req.Action)
			return
		}
	}
	_ = s.store.SyncAllBookTxtManifest()
	s.store.RecordBizLog("meituan_novel", orgID, orgName, uid, actorName, "批量操作书单:"+req.Action, strconv.Itoa(affected)+" 本", strings.Join(errorsList, "; "))
	writeOK(w, map[string]any{
		"affected": affected,
		"skipped":  errorsList,
	})
}

// Unused helper guard if needed elsewhere
var _ = sign.NormalizeContent
