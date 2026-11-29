package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/novelops"
	"meituan-novel-backend/internal/store"
)

func main() {
	dbPath := flag.String("db", "", "SQLite 数据库文件路径，默认与主服务一致")
	databaseURL := flag.String("database-url", "", "PostgreSQL 连接串，默认读取 DATABASE_URL")
	xlsxPath := flag.String("xlsx", "", "导入用的 Excel 书单路径")
	workers := flag.Int("workers", 8, "并发抓取协程数")
	autoPublish := flag.Bool("publish", true, "导入后是否自动审核通过并开放美团拉取")
	refreshTxt := flag.Bool("refresh-txt", false, "仅根据数据库现存书目与章节重新生成标准 TXT 文件与 manifest.json")
	flag.Parse()
	if !*refreshTxt && strings.TrimSpace(*xlsxPath) == "" {
		log.Fatal("请通过 -xlsx 指定要导入的书单文件")
	}
	cfg := store.RuntimeConfig(*dbPath, *databaseURL)

	if *refreshTxt {
		st, err := store.NewWithConfig(cfg)
		if err != nil {
			log.Fatalf("打开数据库失败: %v", err)
		}
		defer st.Close()
		books, err := st.ListBooks(false)
		if err != nil {
			log.Fatalf("读取书籍列表失败: %v", err)
		}
		var count int
		for _, b := range books {
			if _, sErr := st.SyncBookTxtFile(b.BookID); sErr != nil {
				log.Printf("刷新 %s 失败: %v", b.BookID, sErr)
			} else {
				count++
			}
		}
		if err := st.SyncAllBookTxtManifest(); err != nil {
			log.Printf("写入 manifest.json 警告: %v", err)
		}
		fmt.Printf("已刷新 %d / %d 本书籍的标准 TXT 文件至 %s\n", count, len(books), st.NovelsDir())
		return
	}

	raw, err := os.ReadFile(*xlsxPath)
	if err != nil {
		log.Fatalf("读取书单文件失败: %v", err)
	}
	rows, err := novelops.ParseBookSheetBytes(*xlsxPath, raw)
	if err != nil {
		log.Fatalf("解析书单失败: %v", err)
	}
	fmt.Printf("解析书单完成：共 %d 行有效数据，开始并发抓取 UC 链接（workers=%d）...\n", len(rows), *workers)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	results := novelops.BatchFetchUCStores(ctx, rows, *workers)

	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	existingBooks, _ := st.ListBooks(false)
	usedIDs := make(map[string]bool, len(existingBooks))
	seenSource := make(map[string]string)
	seenName := make(map[string]string)
	for _, b := range existingBooks {
		usedIDs[b.BookID] = true
		if b.SourceBookID != "" {
			seenSource[b.SourceBookID] = b.BookName
		}
		if b.BookName != "" {
			seenName[b.BookName] = b.BookID
		}
	}

	var imported, skipped, failed, totalChapters, previewOnly, completeCount, totalJoined int
	var totalWords, totalTargetWords int64
	var anomalies []string

	for _, res := range results {
		row := res.Row
		if res.Err != nil {
			failed++
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》抓取失败: %v", row.Seq, row.BookName, res.Err))
			continue
		}
		story := res.Story
		finalName := row.BookName
		sourceKey := ""
		if story != nil {
			if story.BookName != "" && story.BookName != row.BookName {
				anomalies = append(anomalies, fmt.Sprintf("第%d行书名笔误纠偏: 「%s」 -> 「%s」", row.Seq, row.BookName, story.BookName))
				finalName = story.BookName
			}
			sourceKey = story.SourceBookID
		}

		if sourceKey != "" {
			if dup, ok := seenSource[sourceKey]; ok {
				skipped++
				anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》与《%s》同源(%s)，去重跳过", row.Seq, finalName, dup, sourceKey))
				continue
			}
		}
		if _, ok := seenName[finalName]; ok {
			skipped++
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》重名，去重跳过", row.Seq, finalName))
			continue
		}

		bookID := fmt.Sprintf("MT%04d", row.Seq)
		for idx := row.Seq; usedIDs[bookID]; idx++ {
			bookID = fmt.Sprintf("MT%04d", idx+1)
		}
		usedIDs[bookID] = true

		now := time.Now().UnixMilli()
		grade := "A"
		if row.TargetWordCount >= 30000 {
			grade = "S"
		} else if row.TargetWordCount < 15000 {
			grade = "B"
		}

		contentStatus := "complete"
		if story.IsPreviewTruncated || (row.TargetWordCount > 0 && float64(story.WordCount) < float64(row.TargetWordCount)*0.85) {
			contentStatus = "partial_preview"
			previewOnly++
		} else {
			completeCount++
		}

		audit := "pending"
		if *autoPublish {
			audit = "approved"
		}
		recTitle := row.RecommendTitle
		if recTitle == "" && story != nil {
			recTitle = story.RecommendTitle
		}

		bk := model.Book{
			BookID:                bookID,
			BookName:              finalName,
			AuthorName:            story.AuthorName,
			CoverImageURL:         story.CoverImageURL,
			Introduction:          story.Introduction,
			Cate1Name:             story.Cate1Name,
			Cate2Name:             story.Cate2Name,
			Cate3Name:             story.Cate3Name,
			WordCount:             story.WordCount,
			Keyword:               story.Keyword,
			BookTag:               story.BookTag,
			BookStatus:            3,
			Rank:                  row.Seq,
			Grade:                 grade,
			IsShort:               true,
			IsPaid:                false,
			LastChapterUpdateTime: now,
			PublishedToMeituan:    *autoPublish,
			AuditStatus:           audit,
			UploaderName:          "金卓",
			SourceURL:             row.SourceURL,
			SourceBookID:          story.SourceBookID,
			RecommendTitle:        recTitle,
			TargetWordCount:       row.TargetWordCount,
			ContentStatus:         contentStatus,
		}
		if err := st.SaveBook(bk); err != nil {
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》保存书籍失败: %v", row.Seq, finalName, err))
			continue
		}
		chCount, err := st.ReplaceBookChapters(bookID, "-1", story.Chapters)
		if err != nil {
			anomalies = append(anomalies, fmt.Sprintf("第%d行《%s》保存章节失败: %v", row.Seq, finalName, err))
			continue
		}
		if sourceKey != "" {
			seenSource[sourceKey] = finalName
		}
		seenName[finalName] = bookID
		imported++
		totalChapters += chCount
		totalWords += story.WordCount
		totalTargetWords += row.TargetWordCount
		totalJoined += story.RepairedJoinCount

		if strings.HasSuffix(recTitle, "谁") || strings.HasSuffix(recTitle, "吗") {
			// ok
		}
	}

	if err := st.SyncAllBookTxtManifest(); err != nil {
		log.Printf("写入 manifest.json 警告: %v", err)
	}

	fmt.Printf("\n=== 导入与清洗完成 ===\n")
	fmt.Printf("原表总行数: %d | 成功入库: %d 本 | 去重跳过: %d 本 | 抓取失败: %d 本\n", len(rows), imported, skipped, failed)
	fmt.Printf("全本完整: %d 本 | UC试读待补全: %d 本 | 总章节: %d 章 | 修复断行: %d 处\n", completeCount, previewOnly, totalChapters, totalJoined)
	fmt.Printf("实收总字数: %d 字 | 原表申报总字数: %d 字\n", totalWords, totalTargetWords)
	fmt.Printf("标准 TXT 存储目录: %s\n", st.NovelsDir())
	if len(anomalies) > 0 {
		fmt.Println("异常与纠偏记录:")
		for _, a := range anomalies {
			fmt.Println("  -", a)
		}
	}
}
