package novelops

import (
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestParseUCStoryURL(t *testing.T) {
	id1, typ1, wm1, err := ParseUCStoryURL("https://mparticle.uc.cn/story.html?uc_param_str=frdnsnpfvecpntnwprdssskt#!wm_aid=6f03dacc27044e9cb7c18b79ff9ae5cd!!wm_id=2ec221bb08a449829c3c978d8a3cf3bc")
	if err != nil || typ1 != "aid" || id1 != "6f03dacc27044e9cb7c18b79ff9ae5cd" || wm1 != "2ec221bb08a449829c3c978d8a3cf3bc" {
		t.Fatalf("aid 链接解析错误: id=%q typ=%q wm=%q err=%v", id1, typ1, wm1, err)
	}

	id2, typ2, wm2, err := ParseUCStoryURL("https://mparticle.uc.cn/story.html?spm=a2s5w.13822044.0.0.7cb45966ZV0WY8&uc_param_str=frdnsnpfvecpntnwprdss&wm_id=d005342dfefe451498d79699d46f01df&wm_cid=767470808743301120")
	if err != nil || typ2 != "cid" || id2 != "767470808743301120" || wm2 != "d005342dfefe451498d79699d46f01df" {
		t.Fatalf("cid 链接解析错误: id=%q typ=%q wm=%q err=%v", id2, typ2, wm2, err)
	}
}

func TestRectifyUCStoryHTMLAndTxtRoundtrip(t *testing.T) {
	sampleHTML := `
<p>教授妻子带着她的男徒弟出国搞研究，一去就是3年。</p>
<p>我默不作声地换掉了家里的门锁。</p>
<p>01</p>
<p>"爸爸，门口这个阿姨是谁？"</p>
<p>豆豆躲在我腿</p>
<p>后，探出半个脑袋。</p>
<p>02</p>
<p>律师事务所里，协议已经拟好。</p>
<p>点击下载UC浏览器阅读全文</p>
`
	intro, chapters, words, _, joins := RectifyUCStoryHTML(sampleHTML, "", "导语")
	if !strings.Contains(intro, "一去就是3年") {
		t.Fatalf("简介提取失败: %q", intro)
	}
	if len(chapters) != 2 {
		t.Fatalf("期望 2 章，实际 %d 章: %+v", len(chapters), chapters)
	}
	if !strings.HasPrefix(chapters[0].ChapterName, "第1章") || !strings.HasPrefix(chapters[1].ChapterName, "第2章") {
		t.Fatalf("裸数字节号应规范化为第X章，实际: %q, %q", chapters[0].ChapterName, chapters[1].ChapterName)
	}
	if !strings.Contains(chapters[0].Content, "豆豆躲在我腿后") || joins == 0 {
		t.Fatalf("残句拼接修复失败: content=%q joins=%d", chapters[0].Content, joins)
	}
	if !strings.Contains(chapters[0].Content, "“爸爸，门口这个阿姨是谁？”") {
		t.Fatalf("中文弯引号规范化失败: %q", chapters[0].Content)
	}
	if strings.Contains(chapters[1].Content, "点击下载UC浏览器") {
		t.Fatalf("杂讯行未过滤: %q", chapters[1].Content)
	}
	if words == 0 {
		t.Fatal("字数统计不应为 0")
	}

	bk := model.Book{
		BookID:          "MT0001",
		BookName:        "教授妻子带男徒弟搞研究",
		AuthorName:      "未曾去过倒悬山",
		Cate1Name:       "男频",
		Cate2Name:       "现实百态",
		Cate3Name:       "情感伦理",
		BookStatus:      3,
		Rank:            1,
		WordCount:       words,
		TargetWordCount: 28333,
		ContentStatus:   "partial_preview",
		RecommendTitle:  "导语",
		Introduction:    intro,
	}
	var chModels []model.Chapter
	for i, c := range chapters {
		chModels = append(chModels, model.Chapter{
			BookID:       bk.BookID,
			ChapterID:    "CH1",
			VolumeID:     "-1",
			ChapterName:  c.ChapterName,
			ChapterIndex: i,
			Content:      c.Content,
		})
	}
	txt := FormatBookTxt(bk, nil, chModels)
	if !strings.Contains(txt, "\u3000\u3000“爸爸，门口这个阿姨是谁？”") {
		t.Fatalf("TXT 段落首行双全角空格缩进缺失:\n%s", txt)
	}
	for _, forbidden := range []string{"原表字数", "试读版待补全", "推荐标题"} {
		if strings.Contains(txt, forbidden) {
			t.Fatalf("TXT 书头不应包含内部字样 %q:\n%s", forbidden, txt)
		}
	}

	parsed := ParseTxtToChapters(txt)
	if parsed.BookName != bk.BookName || parsed.AuthorName != bk.AuthorName {
		t.Fatalf("TXT 书头反向解析失败: %+v", parsed)
	}
	if len(parsed.Chapters) != 2 {
		t.Fatalf("TXT 反向分章数量不对: %d", len(parsed.Chapters))
	}
	if strings.HasPrefix(parsed.Chapters[0].Content, "\u3000") {
		t.Fatalf("反向入库正文不应保留全角缩进空格: %q", parsed.Chapters[0].Content)
	}
}
