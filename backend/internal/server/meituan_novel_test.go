package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/novelops"
	"meituan-novel-backend/internal/sign"
	"meituan-novel-backend/internal/store"
)

func signedGet(t *testing.T, handler http.Handler, path string, params map[string]string, secret, staticKey string) (int, map[string]any) {
	t.Helper()
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	steps := sign.Compute(params, secret, staticKey)
	q.Set("sign", steps.Sign)
	req := httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, rec.Body.String())
	}
	return rec.Code, body
}

func TestMeituanEndpointsPublishIsolationAndPricingNode(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}

	bk := model.Book{
		BookID:             "MT9001",
		BookName:           "测试付费小说",
		AuthorName:         "测试作者",
		Cate1Name:          "男频",
		Cate2Name:          "都市生活",
		Cate3Name:          "都市百态",
		Introduction:       "这是一段完整的测试简介。",
		BookStatus:         3,
		Grade:              "A",
		Rank:               1,
		Keyword:            "都市，逆袭",
		BookTag:            "都市、爽文",
		PublishedToMeituan: false,
		AuditStatus:        "pending",
	}
	if err := st.SaveBook(bk); err != nil {
		t.Fatalf("保存书籍失败: %v", err)
	}
	_, err = st.ReplaceBookChapters("MT9001", "-1", []novelops.ParsedChapter{
		{ChapterName: "第1章 免费试读一", Content: "第一段内容。\n\n第二段内容。"},
		{ChapterName: "第2章 免费试读二", Content: "第三段内容。"},
		{ChapterName: "第3章 付费开启", Content: "第四段付费内容。"},
		{ChapterName: "第4章 高潮展开", Content: "第五段付费内容。"},
	})
	if err != nil {
		t.Fatalf("写入章节失败: %v", err)
	}

	srv := New(st, "test-jwt-secret-key-32-characters-long", "")
	handler := srv.Handler()

	// 1. 未上架书籍对外拉取必须返回 404
	_, body := signedGet(t, handler, "/book/info", map[string]string{"bookId": "MT9001"}, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	if int(body["code"].(float64)) != 404 {
		t.Fatalf("未上架书籍 /book/info 应返回 404，实际: %+v", body)
	}
	_, chBody := signedGet(t, handler, "/chapter/list", map[string]string{"bookId": "MT9001"}, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	if int(chBody["code"].(float64)) != 404 {
		t.Fatalf("未上架书籍 /chapter/list 应返回 404，实际: %+v", chBody)
	}

	// 2. 配置按章付费节点：第 3 章起付，单章 15 分，免费试读 30%
	freeCnt, paidCnt, effStart, err := st.ApplyBookPricingNode("MT9001", true, 1, 0, 3, 15, 30)
	if err != nil {
		t.Fatalf("配置付费节点失败: %v", err)
	}
	if freeCnt != 2 || paidCnt != 2 || effStart != 3 {
		t.Fatalf("付费节点结果不符预期: free=%d paid=%d start=%d", freeCnt, paidCnt, effStart)
	}

	// 3. 上架后验证 2.2 与 2.4 字段合规性
	if err := st.SetBookPublish("MT9001", true); err != nil {
		t.Fatalf("上架失败: %v", err)
	}
	_, infoBody := signedGet(t, handler, "/book/info", map[string]string{"bookId": "MT9001"}, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	if int(infoBody["code"].(float64)) != 0 {
		t.Fatalf("已上架 /book/info 失败: %+v", infoBody)
	}
	infoData := infoBody["data"].(map[string]any)
	if infoData["keyword"] != "都市,逆袭" || infoData["bookTag"] != "都市,爽文" {
		t.Fatalf("keyword/bookTag 逗号规范化失败: %+v", infoData)
	}
	if infoData["isPaid"] != true || int(infoData["priceType"].(float64)) != 1 {
		t.Fatalf("付费书籍详情字段错误: %+v", infoData)
	}

	_, listBody := signedGet(t, handler, "/chapter/list", map[string]string{"bookId": "MT9001"}, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	if int(listBody["code"].(float64)) != 0 {
		t.Fatalf("已上架 /chapter/list 失败: %+v", listBody)
	}
	chs := listBody["data"].([]any)
	ch1 := chs[0].(map[string]any)
	ch3 := chs[2].(map[string]any)
	if ch1["isPaid"] != false {
		t.Fatalf("第1章应为免费章: %+v", ch1)
	}
	if _, hasPrice := ch1["price"]; hasPrice {
		t.Fatalf("免费章不应返回 price 字段: %+v", ch1)
	}
	if ch3["isPaid"] != true || int(ch3["price"].(float64)) != 15 || int(ch3["freeViewRate"].(float64)) != 30 {
		t.Fatalf("第3章付费节点字段错误: %+v", ch3)
	}

	// 4. 整本付费校验：缺少整本价格应被 ValidateBookForMeituan 拦截
	badBook := model.Book{
		BookName:     "缺价整本书",
		AuthorName:   "作者",
		Cate1Name:    "女频",
		Cate2Name:    "现代言情",
		Introduction: "简介",
		BookStatus:   3,
		Grade:        "A",
		IsPaid:       true,
	}
	pt2 := 2
	badBook.PriceType = &pt2
	issues := ValidateBookForMeituan(badBook, []model.Chapter{{ChapterName: "第1章", ChapterIndex: 0, Content: "正文", IsPaid: true}})
	if len(issues) == 0 {
		t.Fatal("整本付费缺少整本价格应被合规预检拦截")
	}
}

func TestMeituanSecurityCollisionDemoteGBKAndEmptyPublish(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. 准备内部自营已上架书籍 MT0001 (org_id=0)
	if err := st.SaveBook(model.Book{
		BookID:             "MT0001",
		BookName:           "内部自营已上架书",
		AuthorName:         "自营作者",
		Cate1Name:          "男频",
		Cate2Name:          "都市生活",
		Introduction:       "简介",
		BookStatus:         3,
		Grade:              "A",
		PublishedToMeituan: true,
		AuditStatus:        "approved",
		OrgID:              0,
	}); err != nil {
		t.Fatalf("保存自营书籍失败: %v", err)
	}

	// 2. 创建美团小说供应商管理员与上传员
	orgID, err := st.SaveGovernanceOrg(model.QuarkOrg{
		Name: "美团合作机构A", Kind: "SUPPLIER", BizLine: "meituan_novel", ProjectScopes: "meituan_novel", Active: true,
	})
	if err != nil {
		t.Fatalf("创建机构失败: %v", err)
	}
	supLead, err := st.CreateUser(model.User{
		Username: "mt_sup_lead", Nickname: "美团供应商主管", Role: "biz_lead",
		DeptCode: "supplier", ProjectScopes: "meituan_novel", OrgID: orgID, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建供应商主管失败: %v", err)
	}
	supTok := makeAuthToken(t, secret, supLead)

	// 3. 外部供应商调用 POST /api/books 撞号 MT0001 必须返回 409 且不得篡改自营书归属或上架态
	dupBookBody, _ := json.Marshal(map[string]any{
		"bookId": "MT0001", "bookName": "劫持书名", "authorName": "劫持者",
	})
	reqDup := httptest.NewRequest(http.MethodPost, "/api/books", bytes.NewReader(dupBookBody))
	reqDup.Header.Set("Authorization", "Bearer "+supTok)
	reqDup.Header.Set("Content-Type", "application/json")
	recDup := httptest.NewRecorder()
	h.ServeHTTP(recDup, reqDup)
	if recDup.Code != http.StatusConflict {
		t.Fatalf("POST /api/books 撞号已有书目应返回 409，实际=%d body=%s", recDup.Code, recDup.Body.String())
	}
	orig, _ := st.GetBook("MT0001")
	if orig == nil || orig.OrgID != 0 || orig.BookName != "内部自营已上架书" || !orig.PublishedToMeituan {
		t.Fatalf("自营书目被非法篡改: %+v", orig)
	}

	// 4. 外部供应商自有书籍上架后，若供应商修改章节则必须自动下架退回 pending，且外部供应商无权物理删书
	if err := st.SaveBook(model.Book{
		BookID:             "MTS_0001",
		BookName:           "供应商已上架小说",
		AuthorName:         "合作作者",
		Cate1Name:          "男频",
		Cate2Name:          "都市生活",
		Introduction:       "简介",
		BookStatus:         3,
		Grade:              "A",
		PublishedToMeituan: true,
		AuditStatus:        "approved",
		OrgID:              orgID,
		OrgName:            "美团合作机构A",
	}); err != nil {
		t.Fatalf("保存供应商书籍失败: %v", err)
	}

	// 4a. 供应商 biz_lead 物理删书必须返回 403
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/books/MTS_0001", nil)
	reqDel.Header.Set("Authorization", "Bearer "+supTok)
	recDel := httptest.NewRecorder()
	h.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusForbidden {
		t.Fatalf("外部供应商主管删除书籍应返回 403，实际=%d body=%s", recDel.Code, recDel.Body.String())
	}

	// 4b. 供应商上传 GBK(GB18030) 编码 TXT 覆盖章节：内容无乱码且书籍自动下架重审
	gbkText := "第1章 归来\n\n这是中文测试正文，用于验证 GBK 转码不会出现乱码。\n"
	gbkBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(gbkText))
	if err != nil {
		t.Fatalf("编码 GB18030 测试样本失败: %v", err)
	}
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	part, _ := mw.CreateFormFile("file", "gbk_novel.txt")
	_, _ = part.Write(gbkBytes)
	_ = mw.WriteField("replaceAll", "1")
	_ = mw.Close()

	reqTxt := httptest.NewRequest(http.MethodPost, "/api/books/MTS_0001/import-txt", &mpBuf)
	reqTxt.Header.Set("Authorization", "Bearer "+supTok)
	reqTxt.Header.Set("Content-Type", mw.FormDataContentType())
	recTxt := httptest.NewRecorder()
	h.ServeHTTP(recTxt, reqTxt)
	if recTxt.Code != http.StatusOK {
		t.Fatalf("上传 GBK TXT 失败: code=%d body=%s", recTxt.Code, recTxt.Body.String())
	}
	chs, _ := st.ListChapters("MTS_0001")
	if len(chs) != 1 || chs[0].ChapterName != "第1章 归来" {
		t.Fatalf("GBK TXT 拆章解码异常: %+v", chs)
	}
	afterEdit, _ := st.GetBook("MTS_0001")
	if afterEdit == nil || afterEdit.PublishedToMeituan || afterEdit.AuditStatus != "pending" {
		t.Fatalf("供应商修改已上架书章节后应自动下架退回待审核，实际=%+v", afterEdit)
	}

	// 5. 内部主管导入不含抓取正文的 0 章空书时，即使传入 autoPublish=1 也绝不可设为上架
	mtAdmin, err := st.CreateUser(model.User{
		Username: "mt_admin_lead", Nickname: "美团内部负责人", Role: "biz_lead",
		DeptCode: "meituan", ProjectScopes: "meituan_novel", OrgID: 0, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建内部负责人失败: %v", err)
	}
	mtAdminTok := makeAuthToken(t, secret, mtAdmin)

	xl := excelize.NewFile()
	_ = xl.SetSheetRow("Sheet1", "A1", &[]string{"序号", "外部书号", "书名", "作者", "频道", "二级分类", "字数"})
	_ = xl.SetSheetRow("Sheet1", "A2", &[]string{"1", "MT8888", "零章空壳书测试", "作者甲", "男频", "都市生活", "10000"})
	xlBuf, _ := xl.WriteToBuffer()
	_ = xl.Close()

	var xlMp bytes.Buffer
	xlMw := multipart.NewWriter(&xlMp)
	xlPart, _ := xlMw.CreateFormFile("file", "empty_books.xlsx")
	_, _ = xlPart.Write(xlBuf.Bytes())
	_ = xlMw.WriteField("scrapeUc", "0")
	_ = xlMw.WriteField("autoPublish", "1")
	_ = xlMw.Close()

	reqXl := httptest.NewRequest(http.MethodPost, "/api/books/import-excel", &xlMp)
	reqXl.Header.Set("Authorization", "Bearer "+mtAdminTok)
	reqXl.Header.Set("Content-Type", xlMw.FormDataContentType())
	recXl := httptest.NewRecorder()
	h.ServeHTTP(recXl, reqXl)
	if recXl.Code != http.StatusOK {
		t.Fatalf("导入空书 Excel 失败: code=%d body=%s", recXl.Code, recXl.Body.String())
	}
	emptyBk, _ := st.GetBook("MT8888")
	if emptyBk == nil || emptyBk.PublishedToMeituan {
		t.Fatalf("0 章空书禁止自动上架美团，实际=%+v", emptyBk)
	}
}
