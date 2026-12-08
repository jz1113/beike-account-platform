package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"meituan-novel-backend/internal/model"
)

func TestJdExportXlsxFilteredBySkuIDsDateCategoryAndAuditStatus(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	lead, err := st.CreateUser(model.User{
		Username:        "jd_export_filter_lead",
		Nickname:        "导表主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}
	tok := makeAuthToken(t, secret, lead)

	sku1ID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "1008001",
		SkuName:       "户外徒步冲锋衣",
		AssignDate:    "2026-12-01",
		CatL1:         "户外服饰",
		CatL2:         "冲锋衣",
		CatL3:         "三合一冲锋衣",
		MaxCount:      3,
		CollectStatus: "success",
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save sku1 failed: %v", err)
	}
	sku2ID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "1008002",
		SkuName:       "复古跑鞋",
		AssignDate:    "2026-12-05",
		CatL1:         "运动鞋靴",
		CatL2:         "跑步鞋",
		CatL3:         "缓震跑鞋",
		MaxCount:      2,
		CollectStatus: "success",
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save sku2 failed: %v", err)
	}

	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuPoolID: sku1ID, SkuID: "1008001", ProductName: "户外徒步冲锋衣",
		AssignDate: "2026-12-01", Category: "户外服饰", SlotIndex: 1, Title: "冲锋衣过审1",
		AuditStatus: "approved", OrgID: 1, OrgName: "平台自营",
	}); err != nil {
		t.Fatalf("save c1 failed: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuPoolID: sku1ID, SkuID: "1008001", ProductName: "户外徒步冲锋衣",
		AssignDate: "2026-12-01", Category: "户外服饰", SlotIndex: 2, Title: "冲锋衣待审2",
		AuditStatus: "pending", OrgID: 1, OrgName: "平台自营",
	}); err != nil {
		t.Fatalf("save c2 failed: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuPoolID: sku2ID, SkuID: "1008002", ProductName: "复古跑鞋",
		AssignDate: "2026-12-05", Category: "运动鞋靴", SlotIndex: 1, Title: "跑鞋过审1",
		AuditStatus: "approved", OrgID: 1, OrgName: "平台自营",
	}); err != nil {
		t.Fatalf("save c3 failed: %v", err)
	}

	// 1. POST 按选中 skuPoolIds + auditStatus=approved 导出，仅命中 sku1 的过审稿件
	body := `{"skuPoolIds":[` + strconvInt64(sku1ID) + `],"auditStatus":"approved"}`
	req1 := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/export.xlsx", strings.NewReader(body))
	req1.Header.Set("Authorization", "Bearer "+tok)
	req1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("POST export.xlsx failed: %d %s", rec1.Code, rec1.Body.String())
	}
	xf1, err := excelize.OpenReader(bytes.NewReader(rec1.Body.Bytes()))
	if err != nil {
		t.Fatalf("open xlsx1 failed: %v", err)
	}
	rows1, _ := xf1.GetRows("京东内容台账")
	_ = xf1.Close()
	if len(rows1) != 2 || !strings.Contains(strings.Join(rows1[1], ","), "冲锋衣过审1") {
		t.Fatalf("expected only 冲锋衣过审1 row, got=%v", rows1)
	}

	// 2. GET 按日期区间 + 类目 + auditStatus=approved 过滤，仅命中 sku2
	req2 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export.xlsx?auditStatus=approved&startDate=2026-12-04&endDate=2026-12-06&catL1=运动鞋靴&maxCount=2", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET filtered export.xlsx failed: %d", rec2.Code)
	}
	xf2, err := excelize.OpenReader(bytes.NewReader(rec2.Body.Bytes()))
	if err != nil {
		t.Fatalf("open xlsx2 failed: %v", err)
	}
	rows2, _ := xf2.GetRows("京东内容台账")
	_ = xf2.Close()
	if len(rows2) != 2 || !strings.Contains(strings.Join(rows2[1], ","), "跑鞋过审1") {
		t.Fatalf("expected only 跑鞋过审1 row, got=%v", rows2)
	}

	// 3. 视频池 POST 过滤导出也应支持
	vidSkuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "2009001",
		SkuName:       "强光手电筒",
		AssignDate:    "2026-12-06",
		CatL1:         "户外照明",
		MaxCount:      1,
		CollectStatus: "success",
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save video sku failed: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "video", SkuPoolID: vidSkuID, SkuID: "2009001", ProductName: "强光手电筒",
		AssignDate: "2026-12-06", Category: "户外照明", SlotIndex: 1, Title: "手电筒实测视频",
		AuditStatus: "approved", OrgID: 1, OrgName: "平台自营",
	}); err != nil {
		t.Fatalf("save video content failed: %v", err)
	}
	req3 := httptest.NewRequest(http.MethodPost, "/api/jd/video/export.xlsx", strings.NewReader(`{"skuPoolIds":[`+strconvInt64(vidSkuID)+`],"auditStatus":"approved"}`))
	req3.Header.Set("Authorization", "Bearer "+tok)
	req3.Header.Set("Content-Type", "application/json")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("POST video export.xlsx failed: %d", rec3.Code)
	}
	xf3, err := excelize.OpenReader(bytes.NewReader(rec3.Body.Bytes()))
	if err != nil {
		t.Fatalf("open xlsx3 failed: %v", err)
	}
	rows3, _ := xf3.GetRows("京东内容台账")
	_ = xf3.Close()
	if len(rows3) != 2 || !strings.Contains(strings.Join(rows3[1], ","), "手电筒实测视频") {
		t.Fatalf("expected 手电筒实测视频 row, got=%v", rows3)
	}
}

func TestJdSalvageReleaseEnqueuesAutoProduceOnlyFromSalvage(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 仅初始化队列通道以观测入队行为，不启动消费协程（避免触发真实外部大模型请求）
	srv.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 8)
	srv.jdAutoProduceVideo = make(chan jdAutoProduceReq, 8)
	srv.jdAutoProduceActive.Store(true)

	lead, err := st.CreateUser(model.User{
		Username:        "jd_auto_enqueue_lead",
		Nickname:        "测试主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}
	tok := makeAuthToken(t, secret, lead)

	// 1. 创建处于人工回捞池的 SKU
	u1 := "https://img14.360buyimg.com/n1/s800x800_jfs/t1/salvage_1.jpg"
	u2 := "https://img14.360buyimg.com/n1/s800x800_jfs/t1/salvage_2.jpg"
	skuSalvageID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10077701",
		SkuName:       "回捞测试冲锋衣",
		AssignDate:    "2026-12-06",
		MaxCount:      2,
		CollectStatus: "success",
		MainImages:    []string{u1, u2},
		CoverURL:      u1,
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_salvage"},
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save salvage sku failed: %v", err)
	}

	// 2. 创建已在制作池（manual_verified）的 SKU，微调图片不应触发重复自动生产入队
	u3 := "https://img14.360buyimg.com/n1/s800x800_jfs/t1/ready_1.jpg"
	skuReadyID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10077702",
		SkuName:       "已就绪冲锋衣",
		AssignDate:    "2026-12-06",
		MaxCount:      2,
		CollectStatus: "success",
		MainImages:    []string{u3},
		CoverURL:      u3,
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save ready sku failed: %v", err)
	}

	// 对已在制作池的 SKU 微调图不应触发自动入队
	reqReady := httptest.NewRequest(
		http.MethodPut,
		"/api/jd/graphic/skus/"+strconvInt64(skuReadyID)+"/image-filter",
		strings.NewReader(`{"entries":[{"url":"`+u3+`","status":"kept","role":"primary"}]}`),
	)
	reqReady.Header.Set("Authorization", "Bearer "+tok)
	reqReady.Header.Set("Content-Type", "application/json")
	recReady := httptest.NewRecorder()
	h.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("update ready sku image-filter failed: %d %s", recReady.Code, recReady.Body.String())
	}
	if got := len(srv.jdAutoProduceGraphic); got != 0 {
		t.Fatalf("expected 0 auto-produce enqueue for already manual_verified sku, got %d", got)
	}

	// 对人工回捞池 SKU 确认挑图放行，应精准触发 1 次自动生产入队
	reqSal := httptest.NewRequest(
		http.MethodPut,
		"/api/jd/graphic/skus/"+strconvInt64(skuSalvageID)+"/image-filter",
		strings.NewReader(`{"entries":[{"url":"`+u1+`","status":"kept","role":"primary"},{"url":"`+u2+`","status":"rejected","reason":"不要"}]}`),
	)
	reqSal.Header.Set("Authorization", "Bearer "+tok)
	reqSal.Header.Set("Content-Type", "application/json")
	recSal := httptest.NewRecorder()
	h.ServeHTTP(recSal, reqSal)
	if recSal.Code != http.StatusOK {
		t.Fatalf("update salvage sku image-filter failed: %d %s", recSal.Code, recSal.Body.String())
	}

	select {
	case enqueued := <-srv.jdAutoProduceGraphic:
		if enqueued.skuPoolID != skuSalvageID || enqueued.bizType != "graphic" {
			t.Fatalf("unexpected enqueued req: %+v", enqueued)
		}
	case <-time.After(time.Second):
		t.Fatal("expected salvage release to enqueue auto-produce task")
	}

	// 确认 StartJdAutoProduceWorker 可正常响应 ctx.Done 退出
	workerCtx, cancel := context.WithCancel(context.Background())
	srv2, _, _ := setupTestServer(t)
	srv2.StartJdAutoProduceWorker(workerCtx)
	if !srv2.jdAutoProduceActive.Load() {
		t.Fatal("expected StartJdAutoProduceWorker to set jdAutoProduceActive=true")
	}
	cancel()
}

func TestJdAutoProduceEnqueueStatusAndStop(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 预先标记 worker 已激活并保持通道缓冲但不拉起消费 goroutine，以便稳定观测 AutoProducing 与 Stop 排空行为
	srv.jdAutoProduceOnce.Do(func() {
		srv.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceVideo = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceActive.Store(true)
	})

	lead, err := st.CreateUser(model.User{
		Username:        "jd_batch_retry_lead",
		Nickname:        "重试主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}
	tok := makeAuthToken(t, secret, lead)

	img := "https://img14.360buyimg.com/n1/s800x800_jfs/t1/retry_1.jpg"
	skuUnproducedID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088801",
		SkuName:       "待补做测试冲锋衣",
		AssignDate:    "2026-12-07",
		MaxCount:      2,
		CollectStatus: "success",
		MainImages:    []string{img},
		CoverURL:      img,
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save unproduced sku failed: %v", err)
	}
	skuRejectedID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088802",
		SkuName:       "有驳回测试冲锋衣",
		AssignDate:    "2026-12-07",
		MaxCount:      1,
		CollectStatus: "success",
		MainImages:    []string{img},
		CoverURL:      img,
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save rejected sku failed: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuPoolID: skuRejectedID, SkuID: "10088802", ProductName: "有驳回测试冲锋衣",
		AssignDate: "2026-12-07", SlotIndex: 1, Title: "被驳回稿件",
		AuditStatus: "rejected", OrgID: 1, OrgName: "平台自营",
	}); err != nil {
		t.Fatalf("save rejected content failed: %v", err)
	}

	// 1. 批量入队（待制作 + 有驳回）
	enqReq := httptest.NewRequest(
		http.MethodPost,
		"/api/jd/graphic/skus/auto-produce",
		strings.NewReader(`{"ids":[`+strconvInt64(skuUnproducedID)+`,`+strconvInt64(skuRejectedID)+`]}`),
	)
	enqReq.Header.Set("Authorization", "Bearer "+tok)
	enqReq.Header.Set("Content-Type", "application/json")
	enqRec := httptest.NewRecorder()
	h.ServeHTTP(enqRec, enqReq)
	if enqRec.Code != http.StatusOK {
		t.Fatalf("enqueue auto-produce failed: %d %s", enqRec.Code, enqRec.Body.String())
	}
	var enqResp struct {
		Success bool `json:"success"`
		Data    struct {
			Enqueued int `json:"enqueued"`
		} `json:"data"`
	}
	if err := json.Unmarshal(enqRec.Body.Bytes(), &enqResp); err != nil || enqResp.Data.Enqueued != 2 {
		t.Fatalf("expected enqueued=2, got body=%s err=%v", enqRec.Body.String(), err)
	}

	// 2. 查询列表应实时返回 autoProducing=true
	listReq := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/skus?progress=collected", nil)
	listReq.Header.Set("Authorization", "Bearer "+tok)
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list skus failed: %d", listRec.Code)
	}
	var listResp struct {
		Data struct {
			Items []model.JdSkuPoolItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list failed: %v", err)
	}
	producingCnt := 0
	for _, it := range listResp.Data.Items {
		if it.AutoProducing {
			producingCnt++
		}
	}
	if producingCnt != 2 {
		t.Fatalf("expected 2 items with autoProducing=true, got %d", producingCnt)
	}

	// 3. 调用停止排队接口后队列清空，autoProducing 恢复 false
	stopReq := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/skus/auto-produce/stop", nil)
	stopReq.Header.Set("Authorization", "Bearer "+tok)
	stopRec := httptest.NewRecorder()
	h.ServeHTTP(stopRec, stopReq)
	if stopRec.Code != http.StatusOK {
		t.Fatalf("stop auto-produce failed: %d %s", stopRec.Code, stopRec.Body.String())
	}
	var stopResp struct {
		Data struct {
			Drained int `json:"drained"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stopRec.Body.Bytes(), &stopResp); err != nil || stopResp.Data.Drained != 2 {
		t.Fatalf("expected drained=2, got body=%s err=%v", stopRec.Body.String(), err)
	}

	listReq2 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/skus?progress=collected", nil)
	listReq2.Header.Set("Authorization", "Bearer "+tok)
	listRec2 := httptest.NewRecorder()
	h.ServeHTTP(listRec2, listReq2)
	var listResp2 struct {
		Data struct {
			Items []model.JdSkuPoolItem `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(listRec2.Body.Bytes(), &listResp2)
	for _, it := range listResp2.Data.Items {
		if it.AutoProducing {
			t.Fatalf("expected autoProducing=false after stop, got true on sku %d", it.ID)
		}
	}
}
