package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type jdBatchTenantActors struct {
	srv      *Server
	h        http.Handler
	admin    *model.User
	supA     *model.User
	supA2    *model.User
	supB     *model.User
	adminTok string
	supATok  string
	supA2Tok string
	supBTok  string
}

func setupJdBatchTenantTestActors(t *testing.T) jdBatchTenantActors {
	t.Helper()
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	admin, err := st.CreateUser(model.User{
		Username:         "jd_batch_admin",
		Nickname:         "平台超管",
		Role:             "admin",
		DeptCode:         "platform",
		BizLine:          "all",
		ProjectScopes:    "jd_graphic,jd_video",
		OrgID:            1,
		OrgName:          "平台自营",
		AllowedProjects:  []string{"jd_graphic", "jd_video"},
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    100_000_000,
		Status:           1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	supA, err := st.CreateUser(model.User{
		Username:         "jd_batch_sup_a",
		Nickname:         "供应商A操作员",
		Role:             "biz_uploader",
		DeptCode:         "supplier",
		BizLine:          "jd_graphic",
		ProjectScopes:    "jd_graphic,jd_video",
		OrgID:            10,
		OrgName:          "供应商机构A",
		AllowedProjects:  []string{"jd_graphic", "jd_video"},
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    100_000_000,
		Status:           1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create supplier A failed: %v", err)
	}
	supA2, err := st.CreateUser(model.User{
		Username:         "jd_batch_sup_a2",
		Nickname:         "供应商A同事",
		Role:             "biz_uploader",
		DeptCode:         "supplier",
		BizLine:          "jd_graphic",
		ProjectScopes:    "jd_graphic,jd_video",
		OrgID:            10,
		OrgName:          "供应商机构A",
		AllowedProjects:  []string{"jd_graphic", "jd_video"},
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    100_000_000,
		Status:           1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create supplier A colleague failed: %v", err)
	}
	supB, err := st.CreateUser(model.User{
		Username:         "jd_batch_sup_b",
		Nickname:         "供应商B操作员",
		Role:             "biz_uploader",
		DeptCode:         "supplier",
		BizLine:          "jd_graphic",
		ProjectScopes:    "jd_graphic,jd_video",
		OrgID:            20,
		OrgName:          "供应商机构B",
		AllowedProjects:  []string{"jd_graphic", "jd_video"},
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    100_000_000,
		Status:           1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create supplier B failed: %v", err)
	}

	return jdBatchTenantActors{
		srv:      srv,
		h:        h,
		admin:    admin,
		supA:     supA,
		supA2:    supA2,
		supB:     supB,
		adminTok: makeAuthToken(t, secret, admin),
		supATok:  makeAuthToken(t, secret, supA),
		supA2Tok: makeAuthToken(t, secret, supA2),
		supBTok:  makeAuthToken(t, secret, supB),
	}
}

func assertBodyContainsNone(t *testing.T, label, body string, forbidden []string) {
	t.Helper()
	for _, tok := range forbidden {
		if strings.Contains(body, tok) {
			t.Fatalf("%s leaked forbidden token %q: %s", label, tok, body)
		}
	}
}

func TestJdBatchJobsSupplierCannotStopOrInspectOtherOrg(t *testing.T) {
	env := setupJdBatchTenantTestActors(t)
	srv, h := env.srv, env.h
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buildTestPNGBytes(64, 64, color.RGBA{R: 120, G: 130, B: 140, A: 255}))

	// 为供应商 A / B 预先准备图文与视频 SKU，便于验证启动冲突提示不泄露他机构明细及真实入队 OrgID 记录
	skuBGraphicPending, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "ORG20-PEND-G1",
		SkuName:       "机构B待采集图文商品",
		AssignDate:    "2026-12-10",
		MaxCount:      2,
		CollectStatus: "pending",
		OrgID:         20,
		OrgName:       "供应商机构B",
	})
	if err != nil {
		t.Fatalf("save skuBGraphicPending failed: %v", err)
	}
	skuBGraphicReady, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "ORG20-READY-G1",
		SkuName:       "机构B已采集图文商品",
		AssignDate:    "2026-12-10",
		MaxCount:      2,
		CollectStatus: "success",
		MainImages:    []string{img},
		CoverURL:      img,
		OrgID:         20,
		OrgName:       "供应商机构B",
	})
	if err != nil {
		t.Fatalf("save skuBGraphicReady failed: %v", err)
	}
	skuAGraphicRuleFilter, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "ORG10-RULE-G1",
		SkuName:       "机构A规则筛图商品",
		AssignDate:    "2026-12-10",
		MaxCount:      1,
		CollectStatus: "success",
		MainImages:    []string{img},
		CoverURL:      img,
		OrgID:         10,
		OrgName:       "供应商机构A",
	})
	if err != nil {
		t.Fatalf("save skuAGraphicRuleFilter failed: %v", err)
	}
	skuBVideoPending, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "ORG20-PEND-V1",
		SkuName:       "机构B待采集视频商品",
		AssignDate:    "2026-12-10",
		MaxCount:      2,
		CollectStatus: "pending",
		OrgID:         20,
		OrgName:       "供应商机构B",
	})
	if err != nil {
		t.Fatalf("save skuBVideoPending failed: %v", err)
	}
	skuBVideoReady, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "ORG20-READY-V1",
		SkuName:       "机构B已采集视频商品",
		AssignDate:    "2026-12-10",
		MaxCount:      2,
		CollectStatus: "success",
		MainImages:    []string{img},
		CoverURL:      img,
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         20,
		OrgName:       "供应商机构B",
	})
	if err != nil {
		t.Fatalf("save skuBVideoReady failed: %v", err)
	}

	// 配置万邦凭证，便于测试 collect-job 冲突路径
	if err := srv.store.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    "test-wb-key",
		APISecret: "test-wb-secret",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("save wanbang config failed: %v", err)
	}

	t.Run("collect_job_isolation", func(t *testing.T) {
		for _, biz := range []struct {
			name    string
			bizType string
			getPath string
			stpPath string
		}{
			{"graphic", "graphic", "/api/jd/graphic/skus/collect-job", "/api/jd/graphic/skus/collect-job/stop"},
			{"video", "video", "/api/jd/video/skus/collect-job", "/api/jd/video/skus/collect-job/stop"},
		} {
			t.Run(biz.name, func(t *testing.T) {
				st := srv.getJdCollectJobStateForBiz(biz.bizType)

				// 1. 平台管理员任务运行中：供应商 B 不可窥探、不可停止；管理员可看可停
				var adminCanceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { adminCanceled.Store(true) }
				st.activeSkus = map[string]bool{"ADMIN-COL-SKU-999": true}
				st.status = jdCollectJobStatus{
					JobID:       "jdcol-admin-1",
					OrgID:       0,
					Running:     true,
					ScopeLabel:  "平台机密采集批次",
					Total:       10,
					Done:        3,
					Succeeded:   2,
					Failed:      1,
					CurrentSkus: []string{"ADMIN-COL-SKU-999"},
					Failures: []jdCollectJobFailure{
						{ID: 99, SkuID: "ADMIN-COL-FAIL-888", Error: "平台采集机密报错详情"},
					},
				}
				st.mu.Unlock()

				getB := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supBTok, nil)
				if getB.Code != http.StatusOK {
					t.Fatalf("GET %s failed: %d", biz.getPath, getB.Code)
				}
				assertBodyContainsNone(t, "supplier B GET "+biz.getPath, getB.Body.String(), []string{
					"ADMIN-COL-SKU-999", "ADMIN-COL-FAIL-888", "平台机密采集批次", "平台采集机密报错详情", "jdcol-admin-1",
				})
				var getBResp struct {
					Data jdCollectJobStatus `json:"data"`
				}
				_ = json.Unmarshal(getB.Body.Bytes(), &getBResp)
				if getBResp.Data.Running || getBResp.Data.Total != 0 || getBResp.Data.Done != 0 {
					t.Fatalf("expected idle collect status for supplier B, got %+v", getBResp.Data)
				}

				stopB := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB.Code != http.StatusForbidden {
					t.Fatalf("expected 403 when supplier B stops admin collect job, got %d body=%s", stopB.Code, stopB.Body.String())
				}
				if adminCanceled.Load() {
					t.Fatalf("admin collect job must NOT be canceled by supplier B")
				}

				// 供应商 B 尝试启动新采集任务时（图文 & 视频双线），409 提示不得泄露平台批次名或进度
				conflictSkuID := skuBGraphicPending
				if biz.bizType == "video" {
					conflictSkuID = skuBVideoPending
				}
				startB := doJSONRequest(t, h, http.MethodPost, biz.getPath, env.supBTok, map[string]any{
					"ids": []int64{conflictSkuID},
				})
				if startB.Code != http.StatusConflict {
					t.Fatalf("expected 409 when supplier B starts %s collect while admin job running, got %d body=%s", biz.bizType, startB.Code, startB.Body.String())
				}
				assertBodyContainsNone(t, "supplier B POST "+biz.getPath+" conflict", startB.Body.String(), []string{
					"平台机密采集批次", "3/10", "ADMIN-COL-SKU-999",
				})

				adminGet := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.adminTok, nil)
				if !strings.Contains(adminGet.Body.String(), "ADMIN-COL-SKU-999") {
					t.Fatalf("admin GET %s should see full details, got %s", biz.getPath, adminGet.Body.String())
				}
				adminStop := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.adminTok, nil)
				if adminStop.Code != http.StatusOK || !adminCanceled.Load() {
					t.Fatalf("admin stop collect job failed: code=%d canceled=%v", adminStop.Code, adminCanceled.Load())
				}

				// 2. 供应商 A (orgID=10) 任务运行中：供应商 B 不可窥探/不可停；A 同机构同事与超管均可停
				var supACanceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { supACanceled.Store(true) }
				st.activeSkus = map[string]bool{"ORG10-COL-SKU-001": true}
				st.status = jdCollectJobStatus{
					JobID:       "jdcol-org10-1",
					OrgID:       10,
					Running:     true,
					ScopeLabel:  "机构A专享采集范围",
					Total:       5,
					Done:        1,
					CurrentSkus: []string{"ORG10-COL-SKU-001"},
					Failures: []jdCollectJobFailure{
						{ID: 101, SkuID: "ORG10-COL-ERR-002", Error: "机构A采集隐私报错"},
					},
				}
				st.mu.Unlock()

				getB2 := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supBTok, nil)
				assertBodyContainsNone(t, "supplier B GET org10 collect", getB2.Body.String(), []string{
					"ORG10-COL-SKU-001", "ORG10-COL-ERR-002", "机构A专享采集范围", "机构A采集隐私报错", "jdcol-org10-1",
				})
				stopB2 := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB2.Code != http.StatusForbidden || supACanceled.Load() {
					t.Fatalf("supplier B must get 403 and not cancel org10 collect job: code=%d canceled=%v", stopB2.Code, supACanceled.Load())
				}

				// 同机构同事 (orgID=10) 可查看且可停止
				getA := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supA2Tok, nil)
				if !strings.Contains(getA.Body.String(), "ORG10-COL-SKU-001") {
					t.Fatalf("same-org supplier A colleague must see own collect job details, got %s", getA.Body.String())
				}
				stopA2 := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supA2Tok, nil)
				if stopA2.Code != http.StatusOK || !supACanceled.Load() {
					t.Fatalf("same-org supplier A colleague stop failed: code=%d canceled=%v body=%s", stopA2.Code, supACanceled.Load(), stopA2.Body.String())
				}

				// 结束后供应商 B 仍不得看到机构 A 历史失败日志
				st.mu.Lock()
				st.status.Running = false
				st.mu.Unlock()
				getBAfter := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supBTok, nil)
				assertBodyContainsNone(t, "supplier B GET finished org10 collect", getBAfter.Body.String(), []string{
					"ORG10-COL-ERR-002", "机构A专享采集范围", "机构A采集隐私报错",
				})

				// 平台管理员也可停止供应商 A 活跃任务
				var adminStopSupA atomic.Bool
				st.mu.Lock()
				st.cancel = func() { adminStopSupA.Store(true) }
				st.status.Running = true
				st.mu.Unlock()
				admStop2 := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.adminTok, nil)
				if admStop2.Code != http.StatusOK || !adminStopSupA.Load() {
					t.Fatalf("admin must be able to stop supplier A collect job: code=%d canceled=%v", admStop2.Code, adminStopSupA.Load())
				}
				st.mu.Lock()
				st.status.Running = false
				st.mu.Unlock()
			})
		}
	})

	t.Run("filter_job_isolation", func(t *testing.T) {
		for _, biz := range []struct {
			name    string
			bizType string
			getPath string
			stpPath string
		}{
			{"graphic", "graphic", "/api/jd/graphic/skus/filter-job", "/api/jd/graphic/skus/filter-job/stop"},
			{"video", "video", "/api/jd/video/skus/filter-job", "/api/jd/video/skus/filter-job/stop"},
		} {
			t.Run(biz.name, func(t *testing.T) {
				st := srv.getJdFilterJobStateForBiz(biz.bizType)
				var canceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { canceled.Store(true) }
				st.activeSkus = map[string]bool{"ORG10-FLT-SKU-999": true}
				st.status = jdFilterJobStatus{
					JobID:       "jdflt-org10-1",
					OrgID:       10,
					Running:     true,
					ScopeLabel:  "机构A机密筛图批次",
					Mode:        "ai",
					Model:       "secret-vision-model",
					Total:       8,
					Done:        4,
					Succeeded:   3,
					Failed:      1,
					CurrentSkus: []string{"ORG10-FLT-SKU-999"},
					Failures: []jdFilterJobFailure{
						{ID: 88, SkuID: "ORG10-FLT-FAIL-777", Error: "机构A筛图机密报错"},
					},
				}
				st.mu.Unlock()

				getB := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supBTok, nil)
				if getB.Code != http.StatusOK {
					t.Fatalf("GET %s failed: %d", biz.getPath, getB.Code)
				}
				assertBodyContainsNone(t, "supplier B GET "+biz.getPath, getB.Body.String(), []string{
					"ORG10-FLT-SKU-999", "ORG10-FLT-FAIL-777", "机构A机密筛图批次", "机构A筛图机密报错", "jdflt-org10-1", "secret-vision-model",
				})
				var getBResp struct {
					Data jdFilterJobStatus `json:"data"`
				}
				_ = json.Unmarshal(getB.Body.Bytes(), &getBResp)
				if getBResp.Data.Running || getBResp.Data.Total != 0 || getBResp.Data.Done != 0 {
					t.Fatalf("expected idle redacted filter status for supplier B, got %+v", getBResp.Data)
				}

				// 图文 & 视频双线验证 409 冲突提示不泄露他机构筛图范围或进度
				conflictFilterSkuID := skuBGraphicReady
				if biz.bizType == "video" {
					conflictFilterSkuID = skuBVideoReady
				}
				startB := doJSONRequest(t, h, http.MethodPost, biz.getPath, env.supBTok, map[string]any{
					"ids":  []int64{conflictFilterSkuID},
					"mode": "rule",
				})
				if startB.Code != http.StatusConflict {
					t.Fatalf("expected 409 when supplier B starts %s filter while org10 job running, got %d body=%s", biz.bizType, startB.Code, startB.Body.String())
				}
				assertBodyContainsNone(t, "supplier B POST "+biz.getPath+" conflict", startB.Body.String(), []string{
					"机构A机密筛图批次", "4/8", "ORG10-FLT-SKU-999",
				})

				stopB := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB.Code != http.StatusForbidden || canceled.Load() {
					t.Fatalf("expected 403 and no cancel when supplier B stops org10 filter job: code=%d canceled=%v", stopB.Code, canceled.Load())
				}

				// 供应商 A 同机构可看可停
				getA := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supATok, nil)
				if !strings.Contains(getA.Body.String(), "ORG10-FLT-SKU-999") {
					t.Fatalf("supplier A GET %s should see own details, got %s", biz.getPath, getA.Body.String())
				}
				stopA := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supATok, nil)
				if stopA.Code != http.StatusOK || !canceled.Load() {
					t.Fatalf("supplier A stop own filter job failed: code=%d canceled=%v", stopA.Code, canceled.Load())
				}

				// 平台管理员任务运行中：供应商 B 403，管理员 200
				var adminCanceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { adminCanceled.Store(true) }
				st.status.OrgID = 0
				st.status.Running = true
				st.mu.Unlock()
				stopBAdm := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopBAdm.Code != http.StatusForbidden || adminCanceled.Load() {
					t.Fatalf("supplier B must get 403 on admin filter job: code=%d canceled=%v", stopBAdm.Code, adminCanceled.Load())
				}
				admStop := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.adminTok, nil)
				if admStop.Code != http.StatusOK || !adminCanceled.Load() {
					t.Fatalf("admin stop filter job failed: code=%d canceled=%v", admStop.Code, adminCanceled.Load())
				}
				st.mu.Lock()
				st.status.Running = false
				st.mu.Unlock()
			})
		}

		// 验证通过真实 POST /api/jd/graphic/skus/filter-job 启动的规则筛图任务自动写入发起者 OrgID=10
		startA := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/skus/filter-job", env.supATok, map[string]any{
			"ids":  []int64{skuAGraphicRuleFilter},
			"mode": "rule",
		})
		if startA.Code != http.StatusOK {
			t.Fatalf("supplier A real start filter-job failed: %d %s", startA.Code, startA.Body.String())
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if !srv.getJdFilterJobStateForBiz("graphic").snapshot().Running {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		snapA := srv.getJdFilterJobStateForBiz("graphic").snapshot()
		if snapA.Running {
			t.Fatalf("expected offline rule filter-job to finish within timeout")
		}
		if snapA.OrgID != 10 {
			t.Fatalf("expected real started filter-job to record OrgID=10, got %d", snapA.OrgID)
		}
		getBAfterReal := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/skus/filter-job", env.supBTok, nil)
		assertBodyContainsNone(t, "supplier B GET real org10 filter-job", getBAfterReal.Body.String(), []string{
			"ORG10-RULE-G1", snapA.JobID,
		})
	})

	t.Run("multiview_job_isolation", func(t *testing.T) {
		for _, biz := range []struct {
			name    string
			bizType string
			getPath string
			stpPath string
		}{
			{"graphic", "graphic", "/api/jd/graphic/skus/multiview-job", "/api/jd/graphic/skus/multiview-job/stop"},
			{"video", "video", "/api/jd/video/skus/multiview-job", "/api/jd/video/skus/multiview-job/stop"},
		} {
			t.Run(biz.name, func(t *testing.T) {
				st := srv.getJdMultiviewJobStateByBiz(biz.bizType)
				var canceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { canceled.Store(true) }
				st.activeSkus = map[string]bool{"ORG10-MV-SKU-999 机构A机密防风衣": true}
				st.status = jdMultiviewJobStatus{
					JobID:       "mv_org10_1",
					OrgID:       10,
					Running:     true,
					ScopeLabel:  "机构A机密多视图批次",
					Total:       6,
					Done:        2,
					Succeeded:   1,
					Failed:      1,
					CurrentSkus: []string{"ORG10-MV-SKU-999 机构A机密防风衣"},
					Failures: []jdMultiviewJobFailure{
						{ID: 77, SkuID: "ORG10-MV-FAIL-666", Error: "机构A多视图机密报错"},
					},
				}
				st.mu.Unlock()

				getB := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supBTok, nil)
				if getB.Code != http.StatusOK {
					t.Fatalf("GET %s failed: %d", biz.getPath, getB.Code)
				}
				assertBodyContainsNone(t, "supplier B GET "+biz.getPath, getB.Body.String(), []string{
					"ORG10-MV-SKU-999", "机构A机密防风衣", "ORG10-MV-FAIL-666", "机构A机密多视图批次", "机构A多视图机密报错", "mv_org10_1",
				})
				var getBResp struct {
					Data jdMultiviewJobStatus `json:"data"`
				}
				_ = json.Unmarshal(getB.Body.Bytes(), &getBResp)
				if getBResp.Data.Running || getBResp.Data.Total != 0 || getBResp.Data.Done != 0 {
					t.Fatalf("expected idle redacted multiview status for supplier B, got %+v", getBResp.Data)
				}

				// 供应商 B 尝试启动多视图任务时（图文 & 视频双线），必须返回 409 且绝不返回他机构运行态快照
				conflictMvSkuID := skuBGraphicReady
				if biz.bizType == "video" {
					conflictMvSkuID = skuBVideoReady
				}
				startB := doJSONRequest(t, h, http.MethodPost, biz.getPath, env.supBTok, map[string]any{
					"ids": []int64{conflictMvSkuID},
				})
				if startB.Code != http.StatusConflict {
					t.Fatalf("expected 409 when supplier B starts %s multiview while org10 job running, got %d body=%s", biz.bizType, startB.Code, startB.Body.String())
				}
				assertBodyContainsNone(t, "supplier B POST "+biz.getPath+" conflict", startB.Body.String(), []string{
					"ORG10-MV-SKU-999", "机构A机密防风衣", "机构A机密多视图批次", "mv_org10_1",
				})

				stopB := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB.Code != http.StatusForbidden || canceled.Load() {
					t.Fatalf("expected 403 and no cancel when supplier B stops org10 multiview job: code=%d canceled=%v", stopB.Code, canceled.Load())
				}

				getA := doJSONRequest(t, h, http.MethodGet, biz.getPath, env.supATok, nil)
				if !strings.Contains(getA.Body.String(), "ORG10-MV-SKU-999") {
					t.Fatalf("supplier A GET %s must see own details, got %s", biz.getPath, getA.Body.String())
				}
				stopA := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supATok, nil)
				if stopA.Code != http.StatusOK || !canceled.Load() {
					t.Fatalf("supplier A stop multiview job failed: code=%d canceled=%v", stopA.Code, canceled.Load())
				}

				// 平台管理员任务运行中：供应商 B 403，管理员 200
				var adminCanceled atomic.Bool
				st.mu.Lock()
				st.cancel = func() { adminCanceled.Store(true) }
				st.status.OrgID = 0
				st.status.Running = true
				st.mu.Unlock()
				stopBAdm := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopBAdm.Code != http.StatusForbidden || adminCanceled.Load() {
					t.Fatalf("supplier B must get 403 on admin multiview job: code=%d canceled=%v", stopBAdm.Code, adminCanceled.Load())
				}
				admStop := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.adminTok, nil)
				if admStop.Code != http.StatusOK || !adminCanceled.Load() {
					t.Fatalf("admin stop multiview job failed: code=%d canceled=%v", admStop.Code, adminCanceled.Load())
				}
				st.mu.Lock()
				st.status.Running = false
				st.mu.Unlock()
			})
		}
	})

	t.Run("video_batch_job_isolation", func(t *testing.T) {
		st := srv.getJdVideoBatchJobState()
		var canceled atomic.Bool
		st.mu.Lock()
		st.cancel = func() { canceled.Store(true) }
		st.status = jdVideoBatchJobStatus{
			OrgID:         10,
			Running:       true,
			Total:         5,
			Done:          2,
			Succeeded:     1,
			Failed:        1,
			CurrentSkuIDs: []string{"ORG10-VID-SKU-999"},
			RecentJobIDs:  []int64{9001, 9002},
			LastError:     "机构A视频批产机密报错",
		}
		st.mu.Unlock()

		getB := doJSONRequest(t, h, http.MethodGet, "/api/jd/video/batch-job", env.supBTok, nil)
		if getB.Code != http.StatusOK {
			t.Fatalf("GET /api/jd/video/batch-job failed: %d", getB.Code)
		}
		assertBodyContainsNone(t, "supplier B GET /api/jd/video/batch-job", getB.Body.String(), []string{
			"ORG10-VID-SKU-999", "9001", "机构A视频批产机密报错",
		})
		var getBResp struct {
			Data jdVideoBatchJobStatus `json:"data"`
		}
		_ = json.Unmarshal(getB.Body.Bytes(), &getBResp)
		if getBResp.Data.Running || getBResp.Data.Total != 0 || getBResp.Data.Done != 0 {
			t.Fatalf("expected idle redacted video batch status for supplier B, got %+v", getBResp.Data)
		}

		// 供应商 B 启动冲突返回 409 且不泄露他机构明细
		startB := doJSONRequest(t, h, http.MethodPost, "/api/jd/video/batch-job", env.supBTok, map[string]any{
			"skuPoolIds": []int64{skuBVideoReady},
		})
		if startB.Code != http.StatusConflict {
			t.Fatalf("expected 409 when supplier B starts video batch while org10 running, got %d body=%s", startB.Code, startB.Body.String())
		}
		assertBodyContainsNone(t, "supplier B POST /api/jd/video/batch-job conflict", startB.Body.String(), []string{
			"ORG10-VID-SKU-999", "机构A视频批产机密报错",
		})

		// 供应商 B 停止返回 403 且绝不中断，也不修改 StopRequested
		stopB := doJSONRequest(t, h, http.MethodPost, "/api/jd/video/batch-job/stop", env.supBTok, nil)
		if stopB.Code != http.StatusForbidden || canceled.Load() || st.snapshot().StopRequested {
			t.Fatalf("supplier B must get 403 and not interrupt org10 video batch: code=%d canceled=%v stopReq=%v", stopB.Code, canceled.Load(), st.snapshot().StopRequested)
		}

		// 供应商 A 同机构可看可停
		getA := doJSONRequest(t, h, http.MethodGet, "/api/jd/video/batch-job", env.supATok, nil)
		if !strings.Contains(getA.Body.String(), "ORG10-VID-SKU-999") {
			t.Fatalf("supplier A GET /api/jd/video/batch-job must see own details, got %s", getA.Body.String())
		}
		stopA := doJSONRequest(t, h, http.MethodPost, "/api/jd/video/batch-job/stop", env.supATok, nil)
		if stopA.Code != http.StatusOK || !canceled.Load() {
			t.Fatalf("supplier A stop own video batch failed: code=%d canceled=%v", stopA.Code, canceled.Load())
		}

		// 平台管理员任务运行中：供应商 B 403，管理员 200
		var adminCanceled atomic.Bool
		st.mu.Lock()
		st.cancel = func() { adminCanceled.Store(true) }
		st.status.OrgID = 0
		st.status.Running = true
		st.status.StopRequested = false
		st.mu.Unlock()
		stopBAdm := doJSONRequest(t, h, http.MethodPost, "/api/jd/video/batch-job/stop", env.supBTok, nil)
		if stopBAdm.Code != http.StatusForbidden || adminCanceled.Load() {
			t.Fatalf("supplier B must get 403 on admin video batch job: code=%d canceled=%v", stopBAdm.Code, adminCanceled.Load())
		}
		admStop := doJSONRequest(t, h, http.MethodPost, "/api/jd/video/batch-job/stop", env.adminTok, nil)
		if admStop.Code != http.StatusOK || !adminCanceled.Load() {
			t.Fatalf("admin stop video batch failed: code=%d canceled=%v", admStop.Code, adminCanceled.Load())
		}
		st.mu.Lock()
		st.status.Running = false
		st.mu.Unlock()
	})

	t.Run("auto_produce_queue_isolation", func(t *testing.T) {
		// 保持通道缓冲但不拉起消费 goroutine，以便稳定观测多租户排队/正在执行/过滤与选择性停止行为
		srv.jdAutoProduceOnce.Do(func() {
			srv.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 32)
			srv.jdAutoProduceVideo = make(chan jdAutoProduceReq, 32)
			srv.jdAutoProduceGraphicCtx, srv.jdAutoProduceGraphicCancel = context.WithCancel(context.Background())
			srv.jdAutoProduceVideoCtx, srv.jdAutoProduceVideoCancel = context.WithCancel(context.Background())
			srv.jdAutoProduceActive.Store(true)
		})

		for _, biz := range []struct {
			name    string
			bizType string
			enqPath string
			stpPath string
		}{
			{"graphic", "graphic", "/api/jd/graphic/skus/auto-produce", "/api/jd/graphic/skus/auto-produce/stop"},
			{"video", "video", "/api/jd/video/skus/auto-produce", "/api/jd/video/skus/auto-produce/stop"},
		} {
			t.Run(biz.name, func(t *testing.T) {
				skuAdmin, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
					BizType:       biz.bizType,
					SkuID:         "ADMIN-AUTO-" + biz.bizType + "-1",
					SkuName:       "平台自营机密羽绒服",
					AssignDate:    "2026-12-10",
					MaxCount:      2,
					CollectStatus: "success",
					MainImages:    []string{img},
					CoverURL:      img,
					ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
					OrgID:         1,
					OrgName:       "平台自营",
				})
				if err != nil {
					t.Fatalf("save skuAdmin failed: %v", err)
				}
				skuA1, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
					BizType:       biz.bizType,
					SkuID:         "ORG10-AUTO-" + biz.bizType + "-1",
					SkuName:       "机构A自动成片专属冲锋衣",
					AssignDate:    "2026-12-10",
					MaxCount:      2,
					CollectStatus: "success",
					MainImages:    []string{img},
					CoverURL:      img,
					ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
					OrgID:         10,
					OrgName:       "供应商机构A",
				})
				if err != nil {
					t.Fatalf("save skuA1 failed: %v", err)
				}
				skuA2, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
					BizType:       biz.bizType,
					SkuID:         "ORG10-AUTO-" + biz.bizType + "-2",
					SkuName:       "机构A自动成片专属跑鞋",
					AssignDate:    "2026-12-10",
					MaxCount:      2,
					CollectStatus: "success",
					MainImages:    []string{img},
					CoverURL:      img,
					ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
					OrgID:         10,
					OrgName:       "供应商机构A",
				})
				if err != nil {
					t.Fatalf("save skuA2 failed: %v", err)
				}
				skuB1, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
					BizType:       biz.bizType,
					SkuID:         "ORG20-AUTO-" + biz.bizType + "-1",
					SkuName:       "机构B自动成片专属夹克",
					AssignDate:    "2026-12-10",
					MaxCount:      2,
					CollectStatus: "success",
					MainImages:    []string{img},
					CoverURL:      img,
					ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
					OrgID:         20,
					OrgName:       "供应商机构B",
				})
				if err != nil {
					t.Fatalf("save skuB1 failed: %v", err)
				}

				// 1. 供应商 A、供应商 B 与管理员同时入队
				if rec := doJSONRequest(t, h, http.MethodPost, biz.enqPath, env.supATok, map[string]any{"ids": []int64{skuA1, skuA2}}); rec.Code != http.StatusOK {
					t.Fatalf("supplier A enqueue failed: %d %s", rec.Code, rec.Body.String())
				}
				if rec := doJSONRequest(t, h, http.MethodPost, biz.enqPath, env.supBTok, map[string]any{"ids": []int64{skuB1}}); rec.Code != http.StatusOK {
					t.Fatalf("supplier B enqueue failed: %d %s", rec.Code, rec.Body.String())
				}

				// 注入各机构正在执行项与历史成功/失败项，验证状态视图过滤与运行中任务按租户选择性取消
				runCtxA, runCancelA := context.WithCancel(context.Background())
				defer runCancelA()
				runCtxB, runCancelB := context.WithCancel(context.Background())
				defer runCancelB()
				srv.jdAutoProduceMu.Lock()
				rt := srv.getJdAutoProduceBizRuntime(biz.bizType)
				rt.running[99001] = &jdAutoProduceActiveItem{
					req: jdAutoProduceReq{skuPoolID: 99001, bizType: biz.bizType, orgID: 10},
					status: jdAutoProduceItemStatus{
						SkuPoolID: 99001, SkuID: "ORG10-RUN-1", SkuName: "机构A执行中商品", BizType: biz.bizType, OrgID: 10, Status: "running",
					},
					cancel: runCancelA,
				}
				rt.running[99002] = &jdAutoProduceActiveItem{
					req: jdAutoProduceReq{skuPoolID: 99002, bizType: biz.bizType, orgID: 20},
					status: jdAutoProduceItemStatus{
						SkuPoolID: 99002, SkuID: "ORG20-RUN-1", SkuName: "机构B执行中商品", BizType: biz.bizType, OrgID: 20, Status: "running",
					},
					cancel: runCancelB,
				}
				rt.recent = append(rt.recent,
					jdAutoProduceItemStatus{SkuPoolID: 88001, SkuID: "ORG10-DONE-1", SkuName: "机构A已完成", BizType: biz.bizType, OrgID: 10, Status: "succeeded"},
					jdAutoProduceItemStatus{SkuPoolID: 88002, SkuID: "ORG10-FAIL-1", SkuName: "机构A失败日志", BizType: biz.bizType, OrgID: 10, Status: "failed", Error: "机构A机密报错"},
					jdAutoProduceItemStatus{SkuPoolID: 88003, SkuID: "ORG20-DONE-1", SkuName: "机构B已完成", BizType: biz.bizType, OrgID: 20, Status: "succeeded"},
				)
				srv.jdAutoProduceMu.Unlock()

				// 2. 状态视图过滤（经由真实 HTTP 路由器）：供应商 B 仅见 B 条目，供应商 A 仅见 A 条目，管理员可见全量
				recGetB := doJSONRequest(t, h, http.MethodGet, biz.enqPath, env.supBTok, nil)
				if recGetB.Code != http.StatusOK {
					t.Fatalf("GET %s by supplier B failed: %d %s", biz.enqPath, recGetB.Code, recGetB.Body.String())
				}
				assertBodyContainsNone(t, "supplier B GET "+biz.enqPath, recGetB.Body.String(), []string{
					"ORG10-AUTO-", "机构A自动成片专属冲锋衣", "ORG10-RUN-1", "机构A执行中商品", "ORG10-DONE-1", "ORG10-FAIL-1", "机构A机密报错",
				})
				var snapBResp struct {
					Data jdAutoProduceSnapshot `json:"data"`
				}
				if err := json.Unmarshal(recGetB.Body.Bytes(), &snapBResp); err != nil {
					t.Fatalf("unmarshal supplier B auto-produce status failed: %v", err)
				}
				if snapBResp.Data.QueuedCount != 1 || snapBResp.Data.RunningCount != 1 || snapBResp.Data.SucceededCount != 1 || snapBResp.Data.FailedCount != 0 {
					t.Fatalf("supplier B auto-produce filtered counts mismatch: %+v", snapBResp.Data)
				}

				recGetA := doJSONRequest(t, h, http.MethodGet, biz.enqPath, env.supATok, nil)
				if recGetA.Code != http.StatusOK {
					t.Fatalf("GET %s by supplier A failed: %d %s", biz.enqPath, recGetA.Code, recGetA.Body.String())
				}
				assertBodyContainsNone(t, "supplier A GET "+biz.enqPath, recGetA.Body.String(), []string{
					"ORG20-AUTO-", "机构B自动成片专属夹克", "ORG20-RUN-1", "机构B执行中商品", "ORG20-DONE-1",
				})
				var snapAResp struct {
					Data jdAutoProduceSnapshot `json:"data"`
				}
				if err := json.Unmarshal(recGetA.Body.Bytes(), &snapAResp); err != nil {
					t.Fatalf("unmarshal supplier A auto-produce status failed: %v", err)
				}
				if snapAResp.Data.QueuedCount != 2 || snapAResp.Data.RunningCount != 1 || snapAResp.Data.SucceededCount != 1 || snapAResp.Data.FailedCount != 1 {
					t.Fatalf("supplier A auto-produce filtered counts mismatch: %+v", snapAResp.Data)
				}

				recGetAdmin := doJSONRequest(t, h, http.MethodGet, biz.enqPath, env.adminTok, nil)
				if recGetAdmin.Code != http.StatusOK {
					t.Fatalf("GET %s by admin failed: %d %s", biz.enqPath, recGetAdmin.Code, recGetAdmin.Body.String())
				}
				var snapAdminResp struct {
					Data jdAutoProduceSnapshot `json:"data"`
				}
				if err := json.Unmarshal(recGetAdmin.Body.Bytes(), &snapAdminResp); err != nil {
					t.Fatalf("unmarshal admin auto-produce status failed: %v", err)
				}
				if snapAdminResp.Data.QueuedCount != 3 || snapAdminResp.Data.RunningCount != 2 || snapAdminResp.Data.SucceededCount != 2 || snapAdminResp.Data.FailedCount != 1 {
					t.Fatalf("admin auto-produce full counts mismatch: %+v", snapAdminResp.Data)
				}

				// 3. 供应商 B 调用停止：仅清理 B 的排队项与取消 B 的运行项，绝不影响 A 的排队项与运行项
				stopB := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB.Code != http.StatusOK {
					t.Fatalf("supplier B stop failed: %d %s", stopB.Code, stopB.Body.String())
				}
				var stopBResp struct {
					Data struct {
						Drained  int `json:"drained"`
						Canceled int `json:"canceled"`
					} `json:"data"`
				}
				_ = json.Unmarshal(stopB.Body.Bytes(), &stopBResp)
				if stopBResp.Data.Drained != 1 || stopBResp.Data.Canceled != 1 {
					t.Fatalf("expected supplier B stop to drain=1 canceled=1, got %+v body=%s", stopBResp.Data, stopB.Body.String())
				}
				if runCtxB.Err() == nil {
					t.Fatalf("expected supplier B running item context to be canceled")
				}
				if runCtxA.Err() != nil {
					t.Fatalf("supplier A running item context MUST NOT be canceled by supplier B")
				}
				skuA1Obj, _ := srv.store.GetJdSkuPoolItem(skuA1)
				skuA2Obj, _ := srv.store.GetJdSkuPoolItem(skuA2)
				skuB1Obj, _ := srv.store.GetJdSkuPoolItem(skuB1)
				if !srv.isJdSkuAutoProducing(*skuA1Obj) || !srv.isJdSkuAutoProducing(*skuA2Obj) {
					t.Fatalf("supplier A queued items must remain active after supplier B stop")
				}
				if srv.isJdSkuAutoProducing(*skuB1Obj) {
					t.Fatalf("supplier B queued item must be removed after supplier B stop")
				}

				// 模拟 B 的运行项退出后，当前仅剩机构 A 的排队项与运行项：此时供应商 B 再次停止必须返回 403 且不影响 A
				srv.jdAutoProduceMu.Lock()
				delete(rt.running, 99002)
				srv.jdAutoProduceMu.Unlock()

				stopB2 := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopB2.Code != http.StatusForbidden {
					t.Fatalf("expected 403 when supplier B stops while only supplier A has active items, got %d body=%s", stopB2.Code, stopB2.Body.String())
				}
				if runCtxA.Err() != nil || !srv.isJdSkuAutoProducing(*skuA1Obj) || !srv.isJdSkuAutoProducing(*skuA2Obj) {
					t.Fatalf("supplier A queued/running items must remain unaffected after supplier B 403 stop")
				}

				// 4. 供应商 A 停止自己的任务：成功清理 A 的 2 条排队项并取消 A 的运行项
				stopA := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supATok, nil)
				if stopA.Code != http.StatusOK {
					t.Fatalf("supplier A stop failed: %d %s", stopA.Code, stopA.Body.String())
				}
				var stopAResp struct {
					Data struct {
						Drained  int `json:"drained"`
						Canceled int `json:"canceled"`
					} `json:"data"`
				}
				_ = json.Unmarshal(stopA.Body.Bytes(), &stopAResp)
				if stopAResp.Data.Drained != 2 || stopAResp.Data.Canceled != 1 {
					t.Fatalf("expected supplier A stop to drain=2 canceled=1, got %+v", stopAResp.Data)
				}
				if runCtxA.Err() == nil {
					t.Fatalf("expected supplier A running item context to be canceled by supplier A")
				}
				if srv.isJdSkuAutoProducing(*skuA1Obj) || srv.isJdSkuAutoProducing(*skuA2Obj) {
					t.Fatalf("supplier A queued items should be cleared after supplier A stop")
				}
				srv.jdAutoProduceMu.Lock()
				delete(rt.running, 99001)
				srv.jdAutoProduceMu.Unlock()

				// 5. 平台管理员入队自营商品后，供应商 B 停止返回 403，管理员停止返回 200
				if rec := doJSONRequest(t, h, http.MethodPost, biz.enqPath, env.adminTok, map[string]any{"ids": []int64{skuAdmin}}); rec.Code != http.StatusOK {
					t.Fatalf("admin enqueue failed: %d %s", rec.Code, rec.Body.String())
				}
				stopBOnAdmin := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.supBTok, nil)
				if stopBOnAdmin.Code != http.StatusForbidden {
					t.Fatalf("expected 403 when supplier B stops admin auto-produce item, got %d body=%s", stopBOnAdmin.Code, stopBOnAdmin.Body.String())
				}
				skuAdminObj, _ := srv.store.GetJdSkuPoolItem(skuAdmin)
				if !srv.isJdSkuAutoProducing(*skuAdminObj) {
					t.Fatalf("admin auto-produce item must stay queued after supplier B 403 stop")
				}
				admStop := doJSONRequest(t, h, http.MethodPost, biz.stpPath, env.adminTok, nil)
				if admStop.Code != http.StatusOK {
					t.Fatalf("admin stop auto-produce failed: %d %s", admStop.Code, admStop.Body.String())
				}
				if srv.isJdSkuAutoProducing(*skuAdminObj) {
					t.Fatalf("admin auto-produce item should be drained after admin stop")
				}
			})
		}

		// 验证真实启动 StartJdAutoProduceWorker 后，完成条目按机构隔离且并发读写无数据竞争
		t.Run("live_worker_and_concurrent_access", func(t *testing.T) {
			env2 := setupJdBatchTenantTestActors(t)
			lifeCtx, lifeCancel := context.WithCancel(context.Background())
			defer lifeCancel()
			env2.srv.StartJdAutoProduceWorker(lifeCtx)

			// 停用项目 AI 以便 worker 毫秒级无外部网络调用完成并记录 recent 条目（带 OrgID）
			_, _ = env2.srv.store.UpdateProjectAiConfig("jd_graphic", false, nil, "test", "tester")
			skuWorkerA, err := env2.srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				BizType:       "graphic",
				SkuID:         "ORG10-WORKER-G1",
				SkuName:       "机构AWorker成片商品",
				AssignDate:    "2026-12-10",
				MaxCount:      1,
				CollectStatus: "success",
				MainImages:    []string{img},
				CoverURL:      img,
				ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
				OrgID:         10,
				OrgName:       "供应商机构A",
			})
			if err != nil {
				t.Fatalf("save skuWorkerA failed: %v", err)
			}
			skuObjA, _ := env2.srv.store.GetJdSkuPoolItem(skuWorkerA)
			if !env2.srv.enqueueJdAutoProduce(skuObjA, env2.supA.ID, 10, "供应商机构A", "供应商A操作员", "127.0.0.1", true) {
				t.Fatalf("expected enqueueJdAutoProduce to succeed")
			}

			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				snap := env2.srv.snapshotJdAutoProduceByBiz("graphic")
				if snap.SucceededCount >= 1 && !snap.Running {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			fullSnap := env2.srv.snapshotJdAutoProduceByBiz("graphic")
			if fullSnap.SucceededCount < 1 {
				t.Fatalf("expected live worker to complete org10 item, got %+v", fullSnap)
			}
			snapForB := filterJdAutoProduceSnapshotForOrg(fullSnap, 20, true)
			if snapForB.SucceededCount != 0 || len(snapForB.RecentItems) != 0 {
				t.Fatalf("supplier B must not see org10 completed auto-produce items: %+v", snapForB)
			}
			snapForA := filterJdAutoProduceSnapshotForOrg(fullSnap, 10, true)
			if snapForA.SucceededCount != 1 || len(snapForA.RecentItems) != 1 || snapForA.RecentItems[0].OrgID != 10 {
				t.Fatalf("supplier A must see own completed auto-produce item: %+v", snapForA)
			}

			// 并发读取与停止检查（-race 验证）
			var wg sync.WaitGroup
			for i := 0; i < 6; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/graphic/skus/collect-job", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/graphic/skus/filter-job", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/graphic/skus/multiview-job", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/graphic/skus/auto-produce", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/video/skus/auto-produce", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodGet, "/api/jd/video/batch-job", env2.supBTok, nil)
					_ = doJSONRequest(t, env2.h, http.MethodPost, "/api/jd/graphic/skus/auto-produce/stop", env2.supBTok, nil)
				}()
			}
			wg.Wait()
		})

		// 验证 auto-produce 取消后同 skuPoolID 立即重入队不会触发 ABA 误执行旧请求或丢弃新请求
		t.Run("aba_requeue_seq_prevents_stale_execution", func(t *testing.T) {
			skuABA, err := srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				BizType:       "graphic",
				SkuID:         "ORG10-ABA-G1",
				SkuName:       "机构A防ABA重入队商品",
				AssignDate:    "2026-12-10",
				MaxCount:      2,
				CollectStatus: "success",
				MainImages:    []string{img},
				CoverURL:      img,
				ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
				Multiview:     &model.JdSkuMultiview{Status: "ready", URL: img},
				OrgID:         10,
				OrgName:       "供应商机构A",
			})
			if err != nil {
				t.Fatalf("save skuABA failed: %v", err)
			}
			skuABAObj, _ := srv.store.GetJdSkuPoolItem(skuABA)

			// 1. 首次入队 stage=multiview（seq=N），模拟 worker 刚从通道取出 oldReq 尚未加锁
			if !srv.enqueueJdAutoProduceWithStage(skuABAObj, env.supA.ID, 10, "供应商机构A", "供应商A操作员", "127.0.0.1", true, "multiview") {
				t.Fatalf("first enqueue for ABA test failed")
			}
			oldReq := <-srv.jdAutoProduceGraphic
			if oldReq.seq == 0 || oldReq.stage != "multiview" {
				t.Fatalf("expected tracked seq>0 and stage=multiview, got %+v", oldReq)
			}

			// 2. 供应商 A 调用停止：清空在途 rt.queued[skuABA] 与 jdAutoProduceQueued
			stopRec := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/skus/auto-produce/stop", env.supATok, nil)
			if stopRec.Code != http.StatusOK {
				t.Fatalf("supplier A stop during ABA test failed: %d %s", stopRec.Code, stopRec.Body.String())
			}

			// 3. 立即以 stage=post 重新入队同 skuPoolID（seq=N+1）
			if !srv.enqueueJdAutoProduceWithStage(skuABAObj, env.supA.ID, 10, "供应商机构A", "供应商A操作员", "127.0.0.1", true, "post") {
				t.Fatalf("second enqueue for ABA test failed")
			}

			// 4. 延迟的旧 worker 携带 oldReq 进入 beginJdAutoProduceExecution：必须因 seq 不匹配被拒绝，且保留新入队项
			if _, _, ok := srv.beginJdAutoProduceExecution(context.Background(), "graphic", oldReq); ok {
				t.Fatalf("stale ABA oldReq (seq=%d) MUST be rejected by beginJdAutoProduceExecution", oldReq.seq)
			}

			// 5. 新 worker 取出 newReq 后必须成功接管执行，且 stage 为 post、seq > oldReq.seq
			newReq := <-srv.jdAutoProduceGraphic
			if newReq.seq <= oldReq.seq || newReq.stage != "post" {
				t.Fatalf("expected newer seq>%d with stage=post, got %+v", oldReq.seq, newReq)
			}
			itemCtx, entry, ok := srv.beginJdAutoProduceExecution(context.Background(), "graphic", newReq)
			if !ok || itemCtx == nil || entry == nil || entry.req.seq != newReq.seq || entry.req.stage != "post" {
				t.Fatalf("fresh newReq must be accepted by beginJdAutoProduceExecution: ok=%v entry=%+v", ok, entry)
			}
			srv.finishJdAutoProduceExecution("graphic", entry, nil)
			srv.jdAutoProduceQueued.Delete(skuABA)
		})

		// 验证真实视频 worker 场景：失败/取消均准确落账为 failed/canceled（绝不误报 succeeded），且供应商 B 停止仅取消 B 不影响 A
		t.Run("live_video_worker_failure_and_selective_cancel", func(t *testing.T) {
			origTransport := jdImageHTTPClient.Transport
			defer func() {
				jdImageHTTPClient.Transport = origTransport
			}()

			startedA := make(chan struct{}, 1)
			startedB := make(chan struct{}, 1)
			canceledA := make(chan struct{}, 1)
			canceledB := make(chan struct{}, 1)

			jdImageHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case strings.Contains(req.URL.Path, "live-orgA"):
					select {
					case startedA <- struct{}{}:
					default:
					}
					<-req.Context().Done()
					select {
					case canceledA <- struct{}{}:
					default:
					}
					return nil, req.Context().Err()
				case strings.Contains(req.URL.Path, "live-orgB"):
					select {
					case startedB <- struct{}{}:
					default:
					}
					<-req.Context().Done()
					select {
					case canceledB <- struct{}{}:
					default:
					}
					return nil, req.Context().Err()
				default:
					return nil, context.Canceled
				}
			})

			envLive := setupJdBatchTenantTestActors(t)
			lifeCtx, lifeCancel := context.WithCancel(context.Background())
			defer lifeCancel()
			envLive.srv.StartJdAutoProduceWorker(lifeCtx)

			// 1. 失败视频任务（CollectStatus=pending 令 ExecuteJdVideoJob 快速返回错误）必须上报为 failed 而非 succeeded
			skuFailA, err := envLive.srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				BizType:       "video",
				SkuID:         "ORG10-VID-FAIL-1",
				SkuName:       "机构A视频失败探测商品",
				AssignDate:    "2026-12-10",
				MaxCount:      1,
				CollectStatus: "pending",
				MainImages:    []string{img},
				CoverURL:      img,
				ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
				OrgID:         10,
				OrgName:       "供应商机构A",
			})
			if err != nil {
				t.Fatalf("save skuFailA failed: %v", err)
			}
			if rec := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce", envLive.supATok, map[string]any{"ids": []int64{skuFailA}}); rec.Code != http.StatusOK {
				t.Fatalf("enqueue skuFailA failed: %d %s", rec.Code, rec.Body.String())
			}
			deadline := time.Now().Add(3 * time.Second)
			var failSnapA jdAutoProduceSnapshot
			for time.Now().Before(deadline) {
				rec := doJSONRequest(t, envLive.h, http.MethodGet, "/api/jd/video/skus/auto-produce", envLive.supATok, nil)
				var resp struct {
					Data jdAutoProduceSnapshot `json:"data"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &resp)
				failSnapA = resp.Data
				if !failSnapA.Running && len(failSnapA.RecentItems) >= 1 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if failSnapA.FailedCount != 1 || failSnapA.SucceededCount != 0 || len(failSnapA.RecentItems) != 1 || failSnapA.RecentItems[0].Status != "failed" {
				t.Fatalf("expected failed video auto-produce item to report status=failed (not succeeded), got %+v", failSnapA)
			}
			// 供应商 B 不得看到机构 A 的失败视频记录
			recFailB := doJSONRequest(t, envLive.h, http.MethodGet, "/api/jd/video/skus/auto-produce", envLive.supBTok, nil)
			assertBodyContainsNone(t, "supplier B GET video auto-produce after A fail", recFailB.Body.String(), []string{"ORG10-VID-FAIL-1", "机构A视频失败探测商品"})

			// 2. 启动机构 A 与机构 B 两个真实并发在途视频任务，验证供应商 B 停止仅取消 B 并记录 canceled，不影响 A 运行
			skuLiveA, err := envLive.srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				BizType:       "video",
				SkuID:         "ORG10-VID-LIVE-A",
				SkuName:       "机构A在途视频商品",
				AssignDate:    "2026-12-10",
				MaxCount:      1,
				CollectStatus: "success",
				MainImages:    []string{img},
				CoverURL:      img,
				ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
				Multiview:     &model.JdSkuMultiview{Status: "ready", URL: "https://93.184.216.34/live-orgA.png"},
				OrgID:         10,
				OrgName:       "供应商机构A",
			})
			if err != nil {
				t.Fatalf("save skuLiveA failed: %v", err)
			}
			skuLiveB, err := envLive.srv.store.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				BizType:       "video",
				SkuID:         "ORG20-VID-LIVE-B",
				SkuName:       "机构B在途视频商品",
				AssignDate:    "2026-12-10",
				MaxCount:      1,
				CollectStatus: "success",
				MainImages:    []string{img},
				CoverURL:      img,
				ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
				Multiview:     &model.JdSkuMultiview{Status: "ready", URL: "https://93.184.216.34/live-orgB.png"},
				OrgID:         20,
				OrgName:       "供应商机构B",
			})
			if err != nil {
				t.Fatalf("save skuLiveB failed: %v", err)
			}

			if rec := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce", envLive.supATok, map[string]any{"ids": []int64{skuLiveA}}); rec.Code != http.StatusOK {
				t.Fatalf("enqueue skuLiveA failed: %d %s", rec.Code, rec.Body.String())
			}
			if rec := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce", envLive.supBTok, map[string]any{"ids": []int64{skuLiveB}}); rec.Code != http.StatusOK {
				t.Fatalf("enqueue skuLiveB failed: %d %s", rec.Code, rec.Body.String())
			}

			select {
			case <-startedA:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for live worker A to start")
			}
			select {
			case <-startedB:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for live worker B to start")
			}

			// 供应商 B 停止仅取消 B 的在途任务
			stopLiveB := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce/stop", envLive.supBTok, nil)
			if stopLiveB.Code != http.StatusOK {
				t.Fatalf("supplier B live stop failed: %d %s", stopLiveB.Code, stopLiveB.Body.String())
			}
			select {
			case <-canceledB:
			case <-time.After(3 * time.Second):
				t.Fatal("expected live worker B context to be canceled by supplier B stop")
			}
			select {
			case <-canceledA:
				t.Fatal("live worker A MUST NOT be canceled when supplier B calls stop")
			default:
			}

			// 等待 B worker 落账并确认上报状态为 canceled 而非 succeeded
			deadlineB := time.Now().Add(3 * time.Second)
			var cancelSnapB jdAutoProduceSnapshot
			for time.Now().Before(deadlineB) {
				rec := doJSONRequest(t, envLive.h, http.MethodGet, "/api/jd/video/skus/auto-produce", envLive.supBTok, nil)
				var resp struct {
					Data jdAutoProduceSnapshot `json:"data"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &resp)
				cancelSnapB = resp.Data
				if cancelSnapB.RunningCount == 0 && len(cancelSnapB.RecentItems) >= 1 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if cancelSnapB.SucceededCount != 0 || len(cancelSnapB.RecentItems) != 1 || cancelSnapB.RecentItems[0].Status != "canceled" {
				t.Fatalf("expected canceled live video item to report status=canceled (not succeeded), got %+v", cancelSnapB)
			}

			// 确认机构 A 仍在运行，且供应商 B 再次停止返回 403 且绝不中断机构 A
			recLiveA := doJSONRequest(t, envLive.h, http.MethodGet, "/api/jd/video/skus/auto-produce", envLive.supATok, nil)
			var liveSnapA struct {
				Data jdAutoProduceSnapshot `json:"data"`
			}
			_ = json.Unmarshal(recLiveA.Body.Bytes(), &liveSnapA)
			if liveSnapA.Data.RunningCount != 1 {
				t.Fatalf("expected live worker A to still be running, got %+v", liveSnapA.Data)
			}
			stopLiveB2 := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce/stop", envLive.supBTok, nil)
			if stopLiveB2.Code != http.StatusForbidden {
				t.Fatalf("expected 403 when supplier B stops while only live worker A is running, got %d body=%s", stopLiveB2.Code, stopLiveB2.Body.String())
			}
			select {
			case <-canceledA:
				t.Fatal("live worker A MUST NOT be canceled by supplier B 403 stop")
			default:
			}

			// 平台管理员停止可正常取消在途的机构 A 任务
			admStopLive := doJSONRequest(t, envLive.h, http.MethodPost, "/api/jd/video/skus/auto-produce/stop", envLive.adminTok, nil)
			if admStopLive.Code != http.StatusOK {
				t.Fatalf("admin stop live video worker failed: %d %s", admStopLive.Code, admStopLive.Body.String())
			}
			select {
			case <-canceledA:
			case <-time.After(3 * time.Second):
				t.Fatal("expected admin stop to cancel live worker A")
			}
			deadlineDone := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadlineDone) {
				if envLive.srv.snapshotJdAutoProduceByBiz("video").RunningCount == 0 {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
		})
	})

	// 验证未绑定机构供应商（DeptCode="supplier", OrgID=0）在全部 5 类批产入口均被 403 拦截，
	// 且普通供应商尝试触发 demo_clean_100_and_5 预清理预设亦返回 403 且不会误删任何 SKU。
	t.Run("unbound_supplier_and_demo_preset_forbidden", func(t *testing.T) {
		// 模拟历史脏数据或未绑定有效机构的供应商账号（DeptCode="supplier", OrgID=0），经由真实路由器端到端校验
		unboundSup, err := srv.store.CreateUser(model.User{
			Username:         "jd_batch_sup_unbound",
			Nickname:         "未绑定机构供应商",
			Role:             "biz_uploader",
			DeptCode:         "supplier",
			BizLine:          "jd_graphic",
			ProjectScopes:    "jd_graphic,jd_video",
			OrgID:            10,
			OrgName:          "",
			AllowedProjects:  []string{"jd_graphic", "jd_video"},
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    100_000_000,
			Status:           1,
		}, "Pass1234!")
		if err != nil {
			t.Fatalf("create unbound supplier seed user failed: %v", err)
		}
		rawDB, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(srv.store.DataDir()), "srv.db"))
		if err != nil {
			t.Fatalf("open srv.db failed: %v", err)
		}
		defer rawDB.Close()
		if _, err := rawDB.Exec("UPDATE users SET org_id = 0 WHERE id = ?", unboundSup.ID); err != nil {
			t.Fatalf("set unbound supplier org_id=0 failed: %v", err)
		}
		// 通过一次合法配置写入推进 Store 写代际，刷新 GetUserByID 缓存以便真实路由读取到 org_id=0
		if err := srv.store.SaveJdWanbangConfig(store.JdWanbangConfig{
			APIKey:    "test-wb-key",
			APISecret: "test-wb-secret",
			UpdatedBy: "tester",
		}); err != nil {
			t.Fatalf("bump store generation failed: %v", err)
		}
		reloadedUnbound, err := srv.store.GetUserByID(unboundSup.ID)
		if err != nil || reloadedUnbound == nil || reloadedUnbound.OrgID != 0 || !reloadedUnbound.IsExternalSupplier() {
			t.Fatalf("expected reloaded unbound supplier with OrgID=0 and IsExternalSupplier=true, got %+v err=%v", reloadedUnbound, err)
		}
		unboundTok := makeAuthToken(t, srv.jwtSecret, reloadedUnbound)

		// 确保 5 类批产入口（含 collect 默认路径与 demo_clean_100_and_5 预设）均对未绑定机构供应商返回 403
		for _, tc := range []struct {
			name string
			path string
			body map[string]any
		}{
			{"collect_graphic_default", "/api/jd/graphic/skus/collect-job", map[string]any{}},
			{"collect_graphic_demo_clean", "/api/jd/graphic/skus/collect-job", map[string]any{"presetScope": "demo_clean_100_and_5"}},
			{"collect_video_default", "/api/jd/video/skus/collect-job", map[string]any{}},
			{"filter_graphic", "/api/jd/graphic/skus/filter-job", map[string]any{"mode": "rule"}},
			{"filter_video", "/api/jd/video/skus/filter-job", map[string]any{"mode": "rule"}},
			{"multiview_graphic", "/api/jd/graphic/skus/multiview-job", map[string]any{}},
			{"multiview_video", "/api/jd/video/skus/multiview-job", map[string]any{}},
			{"auto_produce_graphic", "/api/jd/graphic/skus/auto-produce", map[string]any{"ids": []int64{skuBGraphicReady}}},
			{"auto_produce_video", "/api/jd/video/skus/auto-produce", map[string]any{"ids": []int64{skuBVideoReady}}},
			{"video_batch_job", "/api/jd/video/batch-job", map[string]any{"skuPoolIds": []int64{skuBVideoReady}}},
		} {
			rec := doJSONRequest(t, h, http.MethodPost, tc.path, unboundTok, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("unbound supplier (OrgID=0) on %s (%s): expected 403, got %d body=%s", tc.name, tc.path, rec.Code, rec.Body.String())
			}
		}

		// 已绑定机构的供应商 A 同样无权触发 demo_clean_100_and_5 预清理删库预设
		demoRec := doJSONRequest(t, h, http.MethodPost, "/api/jd/graphic/skus/collect-job", env.supATok, map[string]any{
			"presetScope": "demo_clean_100_and_5",
		})
		if demoRec.Code != http.StatusForbidden {
			t.Fatalf("bound supplier A triggering demo_clean_100_and_5: expected 403, got %d body=%s", demoRec.Code, demoRec.Body.String())
		}
		if stillThere, _ := srv.store.GetJdSkuPoolItem(skuBGraphicPending); stillThere == nil {
			t.Fatalf("skuBGraphicPending must NOT be deleted when supplier triggers demo_clean_100_and_5")
		}
	})
}
