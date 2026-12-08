package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func makePatternJPEG(t *testing.T, mode string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			var c color.RGBA
			switch mode {
			case "black_stripes":
				if (x+y)%20 < 10 {
					c = color.RGBA{20, 20, 24, 255}
				} else {
					c = color.RGBA{220, 40, 60, 255}
				}
			case "black_stripes_near":
				if (x+y)%20 < 10 {
					c = color.RGBA{22, 22, 26, 255}
				} else {
					c = color.RGBA{218, 42, 62, 255}
				}
			case "white_grid":
				if x%24 < 4 || y%24 < 4 {
					c = color.RGBA{40, 40, 40, 255}
				} else {
					c = color.RGBA{248, 248, 250, 255}
				}
			default:
				c = color.RGBA{uint8(x * 2), uint8(y * 2), 180, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("编码测试图片失败: %v", err)
	}
	return buf.Bytes()
}

func TestJdWanbangVariantScopedSkuImagesIsolatesSiblingColor(t *testing.T) {
	itemMap := map[string]any{
		"num_iid": "10234815997079",
		"title":   "OFF-WHITE 卫衣 黑色 S",
		"pic_url": "https://img10.360buyimg.com/n1/jfs/t1/100/1/white_main.jpg",
		"item_imgs": []any{
			map[string]any{"url": "https://img10.360buyimg.com/n1/jfs/t1/100/2/black_front.jpg"},
			map[string]any{"url": "https://img10.360buyimg.com/n1/jfs/t1/100/3/black_back.jpg"},
		},
		"prop_imgs": map[string]any{
			"prop_img": []any{
				map[string]any{"properties": "1:1", "url": "https://img10.360buyimg.com/n1/jfs/t1/100/2/black_front.jpg"},
				map[string]any{"properties": "1:2", "url": "https://img10.360buyimg.com/n1/jfs/t1/100/1/white_main.jpg"},
			},
		},
		"props_list": map[string]any{
			"1:1": "颜色:黑色",
			"1:2": "颜色:白色",
			"2:1": "尺码:S",
		},
		"skus": map[string]any{
			"sku": []any{
				map[string]any{
					"sku_id":          "10234815997079",
					"properties":      "1:1;2:1",
					"properties_name": "1:1:颜色:黑色;2:1:尺码:S",
				},
				map[string]any{
					"sku_id":          "10234815997080",
					"properties":      "1:2;2:1",
					"properties_name": "1:2:颜色:白色;2:1:尺码:S",
				},
			},
		},
	}

	parsed := buildJdSkuPoolItemFromWanbang(itemMap, "10234815997079", "10234815997079", "api.onebound.cn")
	if parsed == nil {
		t.Fatalf("parsed item is nil")
	}
	for _, u := range append(append([]string{}, parsed.MainImages...), parsed.SkuImages...) {
		if strings.Contains(u, "white_main.jpg") {
			t.Fatalf("白色兄弟变体图不应留在黑色 SKU 结果中: main=%v sku=%v", parsed.MainImages, parsed.SkuImages)
		}
	}
	if len(parsed.MainImages) != 2 {
		t.Fatalf("黑色 SKU 应保留 2 张黑色图, got main=%v", parsed.MainImages)
	}
	if !strings.Contains(parsed.MainImages[0], "black_front.jpg") || !strings.Contains(parsed.CoverURL, "black_front.jpg") {
		t.Fatalf("匹配当前 SKU 的 black_front.jpg 应置顶为封面: cover=%s main=%v", parsed.CoverURL, parsed.MainImages)
	}
}

func TestJdImageDHashDedupAndAiFilterEndToEnd(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "jd_filter.db"))
	if err != nil {
		t.Fatalf("初始化临时数据库失败: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-secret-jd-filter", "")
	lead := &model.User{ID: 1, Username: "lead", Role: "admin", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:          "10234815997079",
		SkuName:        "OFF-WHITE 卫衣 黑色 S",
		CollectedTitle: "OFF-WHITE 卫衣 黑色 S",
		CatL1:          "运动户外",
		CatL2:          "运动服饰",
		CatL3:          "卫衣/套头衫",
		MaxCount:       2,
		AssignDate:     "2026-12-01",
		Props:          map[string]string{"品牌": "OFF-WHITE", "颜色": "黑色", "尺码": "S"},
		CollectStatus:  "success",
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("写入 SKU 失败: %v", err)
	}

	skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
	if err := os.MkdirAll(skuDir, 0o755); err != nil {
		t.Fatalf("创建图片目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skuDir, "white.jpg"), makePatternJPEG(t, "white_grid"), 0o644); err != nil {
		t.Fatalf("写入 white.jpg 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skuDir, "black_1.jpg"), makePatternJPEG(t, "black_stripes"), 0o644); err != nil {
		t.Fatalf("写入 black_1.jpg 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skuDir, "black_dup.jpg"), makePatternJPEG(t, "black_stripes_near"), 0o644); err != nil {
		t.Fatalf("写入 black_dup.jpg 失败: %v", err)
	}

	uWhite := "/api/jd/graphic/sku-files/1/white.jpg"
	uBlack1 := "/api/jd/graphic/sku-files/1/black_1.jpg"
	uBlackDup := "/api/jd/graphic/sku-files/1/black_dup.jpg"

	if err := st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
		CollectedTitle: "OFF-WHITE 卫衣 黑色 S",
		CoverURL:       uWhite,
		MainImages:     []string{uWhite, uBlack1, uBlackDup},
		Props:          map[string]string{"品牌": "OFF-WHITE", "颜色": "黑色", "尺码": "S"},
		CollectStatus:  "success",
		CollectSource:  "test",
		CollectedAt:    time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("更新采集结果失败: %v", err)
	}

	skuItem, err := st.GetJdSkuPoolItem(skuID)
	if err != nil || skuItem == nil {
		t.Fatalf("读取 SKU 失败: %v", err)
	}

	// 1. 验证规则 + 64-bit dHash 先去除重复的 black_dup.jpg
	ruleFilter, _ := srv.applyRuleAndDHashFilter(context.Background(), skuItem, nil)
	if len(ruleFilter.Entries) != 3 {
		t.Fatalf("预期 3 条条目，实际: %d", len(ruleFilter.Entries))
	}
	if ruleFilter.Entries[2].Status != "rejected" {
		t.Fatalf("近似重复图 black_dup.jpg 应被 dHash 自动剔除，实际: %+v", ruleFilter.Entries[2])
	}

	// 2. 启动模拟多模态站点，验证 Contact Sheet 拼图上传与 AI 筛图落库
	var aiCalls atomic.Int32
	var sawContactSheet atomic.Bool
	mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rawJSON, _ := json.Marshal(body)
		if strings.Contains(string(rawJSON), "data:image/jpeg;base64,") {
			sawContactSheet.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chat-mock-1",
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"summary":"剔除白色异色款，保留黑色正视图","items":[{"index":1,"keep":false,"reason":"异色：图为白色款，当前SKU为黑色"},{"index":2,"keep":true,"role":"primary","reason":"黑色正视图"}]}`,
					},
				},
			},
		})
	}))
	defer mockAiSrv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockVision",
		BaseURL:         mockAiSrv.URL,
		APIKey:          "sk-test-mock",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gemini-4-hydrogen"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("写入 Mock AI 站点失败: %v", err)
	}

	rec, reply := callAs(t, srv.handleFilterJdSkuImages, lead, http.MethodPost, "/api/jd/graphic/skus/1/filter-images", map[string]any{
		"mode":  "ai",
		"model": "gemini-4-hydrogen",
	}, map[string]string{"id": "1"})
	if rec.Code != http.StatusOK || !reply.Success {
		t.Fatalf("AI 筛图接口失败: status=%d msg=%s", rec.Code, reply.Msg)
	}
	if aiCalls.Load() != 1 || !sawContactSheet.Load() {
		t.Fatalf("应使用单张 Contact Sheet 拼图调用多模态模型 1 次, calls=%d sheet=%v", aiCalls.Load(), sawContactSheet.Load())
	}

	updated, err := st.GetJdSkuPoolItem(skuID)
	if err != nil || updated == nil || updated.ImageFilter == nil {
		t.Fatalf("AI 筛图未持久化 ImageFilter")
	}
	if updated.ImageFilter.Status != "ai_filtered" {
		t.Fatalf("期望状态 ai_filtered, got=%s", updated.ImageFilter.Status)
	}
	if len(updated.ImageFilter.Entries) != 0 {
		t.Fatalf("物理删图模式下 image_filter_json 不应冗余存储 entries, got=%d", len(updated.ImageFilter.Entries))
	}
	if updated.CoverURL != uBlack1 {
		t.Fatalf("封面应同步更新为保留的黑色图 %s, got=%s", uBlack1, updated.CoverURL)
	}
	if len(updated.MainImages)+len(updated.SkuImages) != 1 || len(updated.MainImages) != 1 || updated.MainImages[0] != uBlack1 {
		t.Fatalf("被剔除图片应已从数据库物理删除，仅剩 %s，实际 main=%v sku=%v", uBlack1, updated.MainImages, updated.SkuImages)
	}
	effective := store.EffectiveJdSkuImages(updated)
	if len(effective) != 1 || effective[0] != uBlack1 {
		t.Fatalf("EffectiveJdSkuImages 应仅返回黑色保留图, got=%v", effective)
	}

	// 3. 验证人工物理删除（PUT /image-filter 传入 rejected 条目后直接物理出库）
	uDetailExtra := "/api/jd/graphic/sku-files/1/black_dup.jpg"
	_ = st.PurgeAndSaveJdSkuImages(skuID, nil, []string{uBlack1, uDetailExtra}, uBlack1, &model.JdSkuImageFilter{Status: "manual_verified"})
	putRec, putReply := callAs(t, srv.handleUpdateJdSkuImageFilter, lead, http.MethodPut, "/api/jd/graphic/skus/1/image-filter", map[string]any{
		"entries": []map[string]any{
			{"url": uDetailExtra, "status": "kept", "role": "primary"},
			{"url": uBlack1, "status": "rejected", "reason": "人工手动剔除"},
		},
	}, map[string]string{"id": "1"})
	if putRec.Code != http.StatusOK || !putReply.Success {
		t.Fatalf("人工调整图片接口失败: status=%d msg=%s", putRec.Code, putReply.Msg)
	}
	afterPut, _ := st.GetJdSkuPoolItem(skuID)
	if len(afterPut.MainImages) != 1 || afterPut.MainImages[0] != uDetailExtra || afterPut.CoverURL != uDetailExtra {
		t.Fatalf("人工剔除后应仅剩主图 %s，实际 main=%v cover=%s", uDetailExtra, afterPut.MainImages, afterPut.CoverURL)
	}
	if _, statErr := os.Stat(filepath.Join(skuDir, "black_1.jpg")); !os.IsNotExist(statErr) {
		t.Fatalf("人工剔除后本地图片 black_1.jpg 应被彻底删除")
	}

	// 4. 恢复多图后验证后台批量筛图任务（filter-job）也会物理删除被剔除图片
	_ = os.WriteFile(filepath.Join(skuDir, "white.jpg"), makePatternJPEG(t, "white_grid"), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "black_1.jpg"), makePatternJPEG(t, "black_stripes"), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "black_dup.jpg"), makePatternJPEG(t, "black_stripes_near"), 0o644)
	_ = st.PurgeAndSaveJdSkuImages(skuID, nil, []string{uWhite, uBlack1, uBlackDup}, uWhite, nil)
	onlyUnfiltered := false
	jobRec, jobReply := callAs(t, srv.handleStartJdFilterJob, lead, http.MethodPost, "/api/jd/graphic/skus/filter-job", map[string]any{
		"ids":            []int64{skuID},
		"mode":           "ai",
		"model":          "gemini-4-hydrogen",
		"onlyUnfiltered": onlyUnfiltered,
		"concurrency":    2,
	}, nil)
	if jobRec.Code != http.StatusOK || !jobReply.Success {
		t.Fatalf("启动批量筛图任务失败: status=%d msg=%s", jobRec.Code, jobReply.Msg)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := srv.getJdFilterJobState().snapshot()
		if !snap.Running {
			if snap.Succeeded != 1 || snap.KeptImages != 1 || snap.RejectedImages != 2 {
				t.Fatalf("批量筛图统计异常: %+v", snap)
			}
			finalItem, _ := st.GetJdSkuPoolItem(skuID)
			if len(finalItem.MainImages)+len(finalItem.SkuImages) != 1 {
				t.Fatalf("批量筛图后应仅剩 1 张图片，实际 main=%v sku=%v", finalItem.MainImages, finalItem.SkuImages)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("批量筛图任务超时未结束")
}

func TestJdImageZeroMatchEntersManualSalvageKeepingAllImages(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "jd_salvage.db"))
	if err != nil {
		t.Fatalf("初始化临时数据库失败: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-secret-jd-salvage", "")
	lead := &model.User{ID: 1, Username: "lead", Role: "admin", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:          "100064660852",
		SkuName:        "京东京造 儿童成长睡袋 小恐龙0.8kg",
		CollectedTitle: "京东京造 儿童成长睡袋 小恐龙0.8kg",
		CatL1:          "运动户外",
		CatL2:          "户外装备",
		CatL3:          "睡袋/吊床",
		MaxCount:       5,
		AssignDate:     "2026-12-01",
		Props:          map[string]string{"品牌": "京东京造", "颜色": "小恐龙0.8kg"},
		CollectStatus:  "success",
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("写入 SKU 失败: %v", err)
	}

	skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
	if err := os.MkdirAll(skuDir, 0o755); err != nil {
		t.Fatalf("创建图片目录失败: %v", err)
	}
	_ = os.WriteFile(filepath.Join(skuDir, "bear_1.jpg"), makePatternJPEG(t, "white_grid"), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "bear_dup.jpg"), makePatternJPEG(t, "black_stripes_near"), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "bear_2.jpg"), makePatternJPEG(t, "black_stripes"), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "sibling_3.jpg"), makePatternJPEG(t, "white_grid"), 0o644)

	uBear1 := "/api/jd/graphic/sku-files/1/bear_1.jpg"
	uBear2 := "/api/jd/graphic/sku-files/1/bear_2.jpg"
	uBearDup := "/api/jd/graphic/sku-files/1/bear_dup.jpg"
	uSibling := "/api/jd/graphic/sku-files/1/sibling_3.jpg"

	if err := st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
		CollectedTitle: "京东京造 儿童成长睡袋 小恐龙0.8kg",
		CoverURL:       uBear1,
		MainImages:     []string{uBear1, uBear2, uBearDup},
		Props:          map[string]string{"品牌": "京东京造", "颜色": "小恐龙0.8kg"},
		CollectStatus:  "success",
		CollectSource:  "test",
		CollectedAt:    time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("更新采集结果失败: %v", err)
	}

	mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chat-mock-zero-match",
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"summary":"整组图均为米色小熊或异规格图，未见小恐龙0.8kg款式","items":[{"index":1,"keep":false,"reason":"异图案：米色小熊"},{"index":2,"keep":false,"reason":"异规格：1.8kg"}]}`,
					},
				},
			},
		})
	}))
	defer mockAiSrv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockVisionSalvage",
		BaseURL:         mockAiSrv.URL,
		APIKey:          "sk-test-mock-salvage",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gemini-4-hydrogen"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("写入 Mock AI 站点失败: %v", err)
	}

	// 带有兄弟变体排除图时，零匹配应完整合入人工回捞池保留全部 4 张图
	loaded, _ := st.GetJdSkuPoolItem(skuID)
	loaded.SiblingExcludeURLs = []string{uSibling}
	filterRes, _, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
	if fErr != nil {
		t.Fatalf("零匹配筛选失败: %v", fErr)
	}
	if filterRes == nil || filterRes.Status != "manual_salvage" {
		t.Fatalf("期望状态 manual_salvage, got=%+v", filterRes)
	}
	if keptCnt != 0 || rejCnt != 0 {
		t.Fatalf("进入人工回捞池时不应对任何原图做保留/物理剔除计数, kept=%d rej=%d", keptCnt, rejCnt)
	}

	afterSalvage, _ := st.GetJdSkuPoolItem(skuID)
	if len(afterSalvage.MainImages) != 4 {
		t.Fatalf("人工回捞池必须保留全部 4 张采集图（含 dHash 去重项与兄弟图）, got=%v", afterSalvage.MainImages)
	}

	// 验证制作池（collected）不包含回捞商品，人工回捞池（manual_salvage）包含它
	colRec, colReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?progress=collected", nil, nil)
	if colRec.Code != http.StatusOK || !colReply.Success {
		t.Fatalf("查询制作池失败: %d %s", colRec.Code, colReply.Msg)
	}
	var colData struct {
		Items   []any `json:"items"`
		Summary struct {
			CollectedSkus     int `json:"collectedSkus"`
			ManualSalvageSkus int `json:"manualSalvageSkus"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(colReply.Data, &colData)
	if len(colData.Items) != 0 || colData.Summary.CollectedSkus != 0 || colData.Summary.ManualSalvageSkus != 1 {
		t.Fatalf("制作池应排除回捞商品且统计 manualSalvageSkus=1, got=%+v", colData)
	}

	salRec, salReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?progress=manual_salvage", nil, nil)
	if salRec.Code != http.StatusOK || !salReply.Success {
		t.Fatalf("查询人工回捞池失败: %d %s", salRec.Code, salReply.Msg)
	}
	var salData struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
		Summary struct {
			ManualSalvageSkus int `json:"manualSalvageSkus"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(salReply.Data, &salData)
	if len(salData.Items) != 1 || salData.Items[0].ID != skuID || salData.Summary.ManualSalvageSkus != 1 {
		t.Fatalf("人工回捞池应查出该商品, got=%+v", salData)
	}

	// 人工选出 1 张主图并确认回捞 -> 物理删除其余 3 张并回归制作池
	putRec, putReply := callAs(t, srv.handleUpdateJdSkuImageFilter, lead, http.MethodPut, "/api/jd/graphic/skus/1/image-filter", map[string]any{
		"entries": []map[string]any{
			{"url": uBear2, "status": "kept", "role": "primary"},
			{"url": uBear1, "status": "rejected", "reason": "人工回捞剔除"},
			{"url": uBearDup, "status": "rejected", "reason": "人工回捞剔除"},
			{"url": uSibling, "status": "rejected", "reason": "人工回捞剔除"},
		},
	}, map[string]string{"id": "1"})
	if putRec.Code != http.StatusOK || !putReply.Success {
		t.Fatalf("人工回捞保存失败: %d %s", putRec.Code, putReply.Msg)
	}
	restored, _ := st.GetJdSkuPoolItem(skuID)
	if restored.ImageFilter == nil || restored.ImageFilter.Status != "manual_verified" {
		t.Fatalf("回捞确认后状态应变为 manual_verified, got=%+v", restored.ImageFilter)
	}
	if len(restored.MainImages) != 1 || restored.MainImages[0] != uBear2 || restored.CoverURL != uBear2 {
		t.Fatalf("回捞确认后应仅保留所选 1 张图 %s, got main=%v cover=%s", uBear2, restored.MainImages, restored.CoverURL)
	}
}

func makeDistinctPatternJPEG(t *testing.T, variant int, fg color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	bg := color.RGBA{242, 244, 247, 255}
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			hit := false
			switch variant % 6 {
			case 0:
				hit = (x+2*y)%24 < 12
			case 1:
				hit = (x/15)%2 == 0
			case 2:
				hit = (x/20+y/20)%2 == 0
			case 3:
				dx, dy := x-60, y-60
				hit = dx*dx+dy*dy < 36*36
			case 4:
				hit = (x-y+120)%24 < 12
			case 5:
				hit = (x < 60) != (y < 60)
			}
			if hit {
				img.Set(x, y, fg)
			} else {
				img.Set(x, y, bg)
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("编码测试图片失败: %v", err)
	}
	return buf.Bytes()
}

func TestJdWanbangUnkeyedPropImgsGoToMainPoolAndHighResContactSheet(t *testing.T) {
	// 1. 当 prop_imgs 未绑定具体变体属性键（或 targetPropSet 为空）时，不得进入绿标 SkuImages，而应转入红标 MainImages 候选池
	unkeyedItem := map[string]any{
		"num_iid": "10099887766",
		"title":   "户外防风夹克 军绿色 L",
		"pic_url": "https://img10.360buyimg.com/n1/jfs/t1/200/1/army_main.jpg",
		"prop_imgs": map[string]any{
			"prop_img": []any{
				map[string]any{"url": "https://img10.360buyimg.com/n1/jfs/t1/200/2/beige_hanger.jpg"},
				map[string]any{"url": "https://img10.360buyimg.com/n1/jfs/t1/200/3/khaki_hanger.jpg"},
			},
		},
		"skus": map[string]any{
			"sku": []any{
				map[string]any{
					"sku_id": "10099887766",
					"url":    "https://img10.360buyimg.com/n1/jfs/t1/200/4/exact_sku_row.jpg",
				},
				map[string]any{
					"sku_id": "10099887767",
					"url":    "https://img10.360buyimg.com/n1/jfs/t1/200/5/sibling_row.jpg",
				},
			},
		},
	}

	parsed := buildJdSkuPoolItemFromWanbang(unkeyedItem, "10099887766", "10099887766", "api.onebound.cn")
	if parsed == nil {
		t.Fatalf("parsed item is nil")
	}
	if len(parsed.SkuImages) != 1 || !strings.Contains(parsed.SkuImages[0], "exact_sku_row.jpg") {
		t.Fatalf("仅精确 rowSKU 行图片可进入 SkuImages，实际 sku=%v", parsed.SkuImages)
	}
	for _, u := range parsed.SkuImages {
		if strings.Contains(u, "beige_hanger.jpg") || strings.Contains(u, "khaki_hanger.jpg") {
			t.Fatalf("未绑定属性键的 prop_imgs 不得混入绿标 SkuImages: %v", parsed.SkuImages)
		}
	}
	mainJoined := strings.Join(parsed.MainImages, ",")
	if !strings.Contains(mainJoined, "beige_hanger.jpg") || !strings.Contains(mainJoined, "khaki_hanger.jpg") {
		t.Fatalf("未绑定属性键的 prop_imgs 应转入 MainImages 待审池: %v", parsed.MainImages)
	}
	if strings.Contains(mainJoined, "sibling_row.jpg") {
		t.Fatalf("其他 SKU 行图片不应留在 MainImages 中: %v", parsed.MainImages)
	}

	// 若 skus 与 prop_imgs 均无法精确绑定当前 SKU，SkuImages 必须为空，候选图全部进入 MainImages
	noExactItem := map[string]any{
		"num_iid": "10099887799",
		"title":   "户外冲锋衣 浅米色",
		"prop_imgs": map[string]any{
			"prop_img": []any{
				map[string]any{"properties": "1:1", "url": "https://img10.360buyimg.com/n1/jfs/t1/201/1/beige.jpg"},
				map[string]any{"properties": "1:2", "url": "https://img10.360buyimg.com/n1/jfs/t1/201/2/green.jpg"},
			},
		},
		"skus": map[string]any{
			"sku": []any{
				map[string]any{"url": "https://img10.360buyimg.com/n1/jfs/t1/201/3/fallback_sku.jpg"},
			},
		},
	}
	parsedNoExact := buildJdSkuPoolItemFromWanbang(noExactItem, "10099887799", "10099887799", "api.onebound.cn")
	if len(parsedNoExact.SkuImages) != 0 {
		t.Fatalf("targetPropSet 为空且无精确 rowSKU 时，SkuImages 必须为空，实际=%v", parsedNoExact.SkuImages)
	}
	if len(parsedNoExact.MainImages) != 3 {
		t.Fatalf("未绑定候选图应全量转入 MainImages 待 AI 复核，实际=%v", parsedNoExact.MainImages)
	}

	// 2. 验证高清拉取地址不再降采样为 s320x320，保持 s800x800_jfs
	tryURLs := buildJdFastThumbFetchURLs("https://img10.360buyimg.com/n1/s800x800_jfs/t1/200/1/army_main.jpg")
	if len(tryURLs) < 2 {
		t.Fatalf("期望返回主地址+分片回退地址，实际=%v", tryURLs)
	}
	for _, u := range tryURLs {
		if strings.Contains(u, "s320x320") {
			t.Fatalf("拼图拉取地址不得降采样为 s320x320: %v", tryURLs)
		}
		if !strings.Contains(u, "s800x800_jfs") {
			t.Fatalf("应保持 s800x800_jfs 原清图拉取: %v", tryURLs)
		}
	}

	// 3. 验证 Contact Sheet 单元格尺寸提升：<=4 张为 560px、5~9 张为 512px、>=10 张为 448px
	decodeSheetBounds := func(count int) image.Rectangle {
		imgs := make([]image.Image, count)
		srcs := make([]string, count)
		baseImg := image.NewRGBA(image.Rect(0, 0, 80, 80))
		for i := 0; i < count; i++ {
			imgs[i] = baseImg
			srcs[i] = "main"
		}
		uri, err := buildNumberedContactSheetDataURI(imgs, srcs)
		if err != nil {
			t.Fatalf("生成拼图失败(%d): %v", count, err)
		}
		rawB64 := strings.TrimPrefix(uri, "data:image/jpeg;base64,")
		decodedBytes, err := base64.StdEncoding.DecodeString(rawB64)
		if err != nil {
			t.Fatalf("解码拼图 base64 失败: %v", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(decodedBytes))
		if err != nil {
			t.Fatalf("读取拼图尺寸失败: %v", err)
		}
		return image.Rect(0, 0, cfg.Width, cfg.Height)
	}
	if b3 := decodeSheetBounds(3); b3.Dx() != 2*560+3*jdContactSheetGap || b3.Dy() != 2*560+3*jdContactSheetGap {
		t.Fatalf("3张拼图单元格应为 560px，实际画布=%dx%d", b3.Dx(), b3.Dy())
	}
	if b5 := decodeSheetBounds(5); b5.Dx() != 3*512+4*jdContactSheetGap || b5.Dy() != 2*512+3*jdContactSheetGap {
		t.Fatalf("5张拼图单元格应为 512px，实际画布=%dx%d", b5.Dx(), b5.Dy())
	}
	if b10 := decodeSheetBounds(10); b10.Dx() != 4*448+5*jdContactSheetGap || b10.Dy() != 3*448+4*jdContactSheetGap {
		t.Fatalf("10张拼图单元格应为 448px，实际画布=%dx%d", b10.Dx(), b10.Dy())
	}
}

func TestJdSameHangerMultiColorCrossImageRejection(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "jd_hanger_cross_color.db"))
	if err != nil {
		t.Fatalf("初始化临时数据库失败: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-secret-hanger-cross", "")
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:          "10088112233",
		SkuName:        "美式复古防晒夹克 军绿色 XL",
		CollectedTitle: "美式复古防晒夹克 军绿色 XL",
		CatL1:          "运动户外",
		CatL2:          "运动服饰",
		CatL3:          "运动夹克/风衣",
		MaxCount:       3,
		AssignDate:     "2026-12-01",
		Props:          map[string]string{"品牌": "山野行者", "颜色": "军绿色", "尺码": "XL"},
		CollectStatus:  "success",
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("写入 SKU 失败: %v", err)
	}

	skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
	if err := os.MkdirAll(skuDir, 0o755); err != nil {
		t.Fatalf("创建图片目录失败: %v", err)
	}
	_ = os.WriteFile(filepath.Join(skuDir, "hanger_beige.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{210, 198, 175, 255}), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "hanger_army_green.jpg"), makeDistinctPatternJPEG(t, 1, color.RGBA{75, 92, 64, 255}), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "hanger_khaki.jpg"), makeDistinctPatternJPEG(t, 2, color.RGBA{128, 110, 82, 255}), 0o644)
	_ = os.WriteFile(filepath.Join(skuDir, "sibling_black.jpg"), makeDistinctPatternJPEG(t, 3, color.RGBA{25, 25, 28, 255}), 0o644)

	uBeige := "/api/jd/graphic/sku-files/1/hanger_beige.jpg"
	uArmyGreen := "/api/jd/graphic/sku-files/1/hanger_army_green.jpg"
	uKhaki := "/api/jd/graphic/sku-files/1/hanger_khaki.jpg"
	uSibling := "/api/jd/graphic/sku-files/1/sibling_black.jpg"

	if err := st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
		CollectedTitle: "美式复古防晒夹克 军绿色 XL",
		CoverURL:       uBeige,
		MainImages:     []string{uBeige, uArmyGreen, uKhaki, uSibling},
		Props:          map[string]string{"品牌": "山野行者", "颜色": "军绿色", "尺码": "XL"},
		CollectStatus:  "success",
		CollectSource:  "test",
		CollectedAt:    time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("更新采集结果失败: %v", err)
	}

	var capturedPrompt atomic.Value
	mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rawBytes, _ := json.Marshal(body)
		capturedPrompt.Store(string(rawBytes))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chat-mock-hanger",
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"summary":"同衣架多色串图：仅保留#2军绿色，剔除#1浅米色与#3深卡其色","items":[{"index":1,"keep":false,"reason":"同衣架异色串图：浅米色"},{"index":2,"keep":true,"role":"primary","reason":"匹配事实锚点军绿色"},{"index":3,"keep":false,"reason":"同衣架异色串图：深卡其色"}]}`,
					},
				},
			},
		})
	}))
	defer mockAiSrv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockVisionHanger",
		BaseURL:         mockAiSrv.URL,
		APIKey:          "sk-test-mock-hanger",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gemini-4-hydrogen"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("写入 Mock AI 站点失败: %v", err)
	}

	loaded, err := st.GetJdSkuPoolItem(skuID)
	if err != nil || loaded == nil {
		t.Fatalf("读取 SKU 失败: %v", err)
	}
	loaded.SiblingExcludeURLs = []string{uSibling}

	filterRes, nextCover, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
	if fErr != nil {
		t.Fatalf("AI 筛图失败: %v", fErr)
	}
	if filterRes == nil || filterRes.Status != "ai_filtered" {
		t.Fatalf("期望状态 ai_filtered, got=%+v", filterRes)
	}
	if keptCnt != 1 || rejCnt != 3 {
		t.Fatalf("应规则剔除1张兄弟图+AI剔除2张同衣架异色图，保留1张军绿色，实际 kept=%d rej=%d", keptCnt, rejCnt)
	}
	if nextCover != uArmyGreen {
		t.Fatalf("封面应更新为军绿色 %s, got=%s", uArmyGreen, nextCover)
	}

	promptDump, _ := capturedPrompt.Load().(string)
	for _, mustContain := range []string{"16:9 物品多视图", "唯一同色锁", "非商品主体杂图清零"} {
		if !strings.Contains(promptDump, mustContain) {
			t.Fatalf("送审 prompt 缺少关键约束 %q", mustContain)
		}
	}

	updated, _ := st.GetJdSkuPoolItem(skuID)
	if len(updated.MainImages) != 1 || updated.MainImages[0] != uArmyGreen || len(updated.SkuImages) != 0 {
		t.Fatalf("同衣架异色串图剔除后应仅剩军绿色图，实际 main=%v sku=%v", updated.MainImages, updated.SkuImages)
	}
}

func TestJdNonProductScenePosterRejectionAndZeroKeepSalvage(t *testing.T) {
	t.Run("partial_keep_clears_scene_posters", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_scene_partial.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()

		srv := New(st, "test-secret-scene-partial", "")
		skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:          "10077001122",
			SkuName:        "探路蜂强光头灯 暗夜黑",
			CollectedTitle: "探路蜂强光头灯 暗夜黑",
			CatL1:          "运动户外",
			CatL2:          "户外装备",
			CatL3:          "户外照明",
			MaxCount:       2,
			AssignDate:     "2026-12-01",
			Props:          map[string]string{"品牌": "探路蜂", "颜色": "暗夜黑"},
			CollectStatus:  "success",
		})

		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		_ = os.MkdirAll(skuDir, 0o755)
		_ = os.WriteFile(filepath.Join(skuDir, "headlamp_clean.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{32, 36, 42, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "night_fishing_beam.jpg"), makeDistinctPatternJPEG(t, 1, color.RGBA{10, 18, 45, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "couple_lake_hug.jpg"), makeDistinctPatternJPEG(t, 2, color.RGBA{45, 110, 145, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "corner_collage.jpg"), makeDistinctPatternJPEG(t, 3, color.RGBA{185, 165, 130, 255}), 0o644)

		uClean := "/api/jd/graphic/sku-files/1/headlamp_clean.jpg"
		uNight := "/api/jd/graphic/sku-files/1/night_fishing_beam.jpg"
		uLake := "/api/jd/graphic/sku-files/1/couple_lake_hug.jpg"
		uCollage := "/api/jd/graphic/sku-files/1/corner_collage.jpg"

		_ = st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
			CollectedTitle: "探路蜂强光头灯 暗夜黑",
			CoverURL:       uNight,
			MainImages:     []string{uNight, uClean, uLake, uCollage},
			Props:          map[string]string{"品牌": "探路蜂", "颜色": "暗夜黑"},
			CollectStatus:  "success",
			CollectSource:  "test",
			CollectedAt:    time.Now().UnixMilli(),
		})

		mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chat-mock-scene-partial",
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": `{"summary":"已清零夜钓远景光束海报、湖边背影氛围图与局部折布拼贴图，仅保留净主体头灯图","items":[{"index":1,"keep":false,"reason":"非商品主体杂图：户外夜景远景光束海报，商品占比不足25%"},{"index":2,"keep":true,"role":"primary","reason":"清晰净主体头灯特写"},{"index":3,"keep":false,"reason":"非商品主体杂图：湖边人物背影氛围图"},{"index":4,"keep":false,"reason":"非商品主体杂图：仅露局部折布角与图标拼贴"}]}`,
						},
					},
				},
			})
		}))
		defer mockAiSrv.Close()

		_, _ = st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "MockVisionScenePartial",
			BaseURL:         mockAiSrv.URL,
			APIKey:          "sk-test-scene-partial",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gemini-4-hydrogen"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		})

		loaded, _ := st.GetJdSkuPoolItem(skuID)
		filterRes, nextCover, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
		if fErr != nil {
			t.Fatalf("AI 筛图失败: %v", fErr)
		}
		if filterRes == nil || filterRes.Status != "ai_filtered" || keptCnt != 1 || rejCnt != 3 {
			t.Fatalf("期望保留1张净主体图并剔除3张杂图，实际 status=%v kept=%d rej=%d", filterRes, keptCnt, rejCnt)
		}
		if nextCover != uClean {
			t.Fatalf("封面应切换为净主体图 %s, got=%s", uClean, nextCover)
		}
		updated, _ := st.GetJdSkuPoolItem(skuID)
		if len(updated.MainImages) != 1 || updated.MainImages[0] != uClean {
			t.Fatalf("非商品场景杂图应被物理删除，仅剩 %s, got=%v", uClean, updated.MainImages)
		}
	})

	t.Run("zero_keep_after_scene_rejection_enters_salvage", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_scene_zero.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()

		srv := New(st, "test-secret-scene-zero", "")
		skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:          "10077009988",
			SkuName:        "夜钓远射头灯 尊享版",
			CollectedTitle: "夜钓远射头灯 尊享版",
			CatL1:          "运动户外",
			CatL2:          "户外装备",
			CatL3:          "户外照明",
			MaxCount:       2,
			AssignDate:     "2026-12-01",
			Props:          map[string]string{"品牌": "探路蜂", "颜色": "尊享版"},
			CollectStatus:  "success",
		})

		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		_ = os.MkdirAll(skuDir, 0o755)
		_ = os.WriteFile(filepath.Join(skuDir, "night_beam.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{12, 22, 55, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "lake_couple.jpg"), makeDistinctPatternJPEG(t, 4, color.RGBA{50, 120, 150, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "size_param_table.jpg"), makeDistinctPatternJPEG(t, 5, color.RGBA{220, 70, 50, 255}), 0o644)

		uNight := "/api/jd/graphic/sku-files/1/night_beam.jpg"
		uLake := "/api/jd/graphic/sku-files/1/lake_couple.jpg"
		uTable := "/api/jd/graphic/sku-files/1/size_param_table.jpg"

		_ = st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
			CollectedTitle: "夜钓远射头灯 尊享版",
			CoverURL:       uNight,
			MainImages:     []string{uNight, uLake, uTable},
			Props:          map[string]string{"品牌": "探路蜂", "颜色": "尊享版"},
			CollectStatus:  "success",
			CollectSource:  "test",
			CollectedAt:    time.Now().UnixMilli(),
		})

		mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chat-mock-scene-zero",
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": `{"summary":"全组均为非商品主体海报与参数对比表，0张合格","items":[{"index":1,"keep":false,"reason":"户外夜景远景光束海报"},{"index":2,"keep":false,"reason":"山水人物背影氛围图"},{"index":3,"keep":false,"reason":"尺码参数对比大字报"}]}`,
						},
					},
				},
			})
		}))
		defer mockAiSrv.Close()

		_, _ = st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "MockVisionSceneZero",
			BaseURL:         mockAiSrv.URL,
			APIKey:          "sk-test-scene-zero",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gemini-4-hydrogen"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		})

		loaded, _ := st.GetJdSkuPoolItem(skuID)
		filterRes, _, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
		if fErr != nil {
			t.Fatalf("零合格转回捞筛选失败: %v", fErr)
		}
		if filterRes == nil || filterRes.Status != "manual_salvage" {
			t.Fatalf("0张合格必须自动进入人工回捞池 manual_salvage, got=%+v", filterRes)
		}
		if keptCnt != 0 || rejCnt != 0 {
			t.Fatalf("转入人工回捞池不应物理删除图片，实际 kept=%d rej=%d", keptCnt, rejCnt)
		}
		after, _ := st.GetJdSkuPoolItem(skuID)
		if len(after.MainImages) != 3 {
			t.Fatalf("转入人工回捞池应完整保留全部3张原图待人工复核, got=%v", after.MainImages)
		}
	})
}

func TestJdFilterDefault50ConcurrencyAndAdaptiveThrottleStatus(t *testing.T) {
	if defaultJdImageFilterConcurrency != 50 {
		t.Fatalf("期望 defaultJdImageFilterConcurrency == 50，实际=%d", defaultJdImageFilterConcurrency)
	}
	if cap(jdAutoFilterSem) != 50 {
		t.Fatalf("期望 jdAutoFilterSem 容量 == 50，实际=%d", cap(jdAutoFilterSem))
	}

	t.Run("default_50_concurrency_when_omitted", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_filter_50.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()

		srv := New(st, "test-secret-filter-50", "")
		lead := &model.User{ID: 1, Username: "lead", Role: "admin", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}}

		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		if err := os.MkdirAll(skuDir, 0o755); err != nil {
			t.Fatalf("创建图片目录失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(skuDir, "item.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{40, 60, 80, 255}), 0o644); err != nil {
			t.Fatalf("写入测试图失败: %v", err)
		}
		uImg := "/api/jd/graphic/sku-files/1/item.jpg"

		ids := make([]int64, 0, 50)
		for i := 0; i < 50; i++ {
			id, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				SkuID:          fmt.Sprintf("1009900%02d", i),
				SkuName:        fmt.Sprintf("测试商品 %d", i),
				CollectedTitle: fmt.Sprintf("测试商品 %d", i),
				CatL1:          "运动户外",
				CatL2:          "运动服饰",
				CatL3:          "卫衣/套头衫",
				MaxCount:       2,
				AssignDate:     "2026-12-01",
				CollectStatus:  "success",
			})
			if sErr != nil || id <= 0 {
				t.Fatalf("写入第 %d 条 SKU 失败: %v", i, sErr)
			}
			_ = st.UpdateJdSkuCollectResult(id, model.JdSkuPoolItem{
				CollectedTitle: fmt.Sprintf("测试商品 %d", i),
				CoverURL:       uImg,
				MainImages:     []string{uImg},
				CollectStatus:  "success",
				CollectSource:  "test",
				CollectedAt:    time.Now().UnixMilli(),
			})
			ids = append(ids, id)
		}

		onlyUnfiltered := false
		jobRec, jobReply := callAs(t, srv.handleStartJdFilterJob, lead, http.MethodPost, "/api/jd/graphic/skus/filter-job", map[string]any{
			"ids":            ids,
			"mode":           "rule",
			"onlyUnfiltered": onlyUnfiltered,
		}, nil)
		if jobRec.Code != http.StatusOK || !jobReply.Success {
			t.Fatalf("启动 50 并发批量筛图失败: status=%d msg=%s", jobRec.Code, jobReply.Msg)
		}
		var initSnap jdFilterJobStatus
		if uErr := json.Unmarshal(jobReply.Data, &initSnap); uErr != nil {
			t.Fatalf("解析启动快照失败: %v", uErr)
		}
		if initSnap.Concurrency != 50 || initSnap.EffectiveConcurrency != 50 {
			t.Fatalf("未传并发时应默认 50 并发，实际 concurrency=%d effective=%d", initSnap.Concurrency, initSnap.EffectiveConcurrency)
		}

		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			snap := srv.getJdFilterJobState().snapshot()
			if !snap.Running {
				if snap.Concurrency != 50 || snap.EffectiveConcurrency != 50 || snap.Succeeded != 50 || snap.Failed != 0 {
					t.Fatalf("50 并发批量筛图统计异常: %+v", snap)
				}
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("50 并发批量筛图超时未结束")
	})

	t.Run("adaptive_step_down_and_retry_on_429", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_filter_throttle.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()

		srv := New(st, "test-secret-filter-throttle", "")
		lead := &model.User{ID: 1, Username: "lead", Role: "admin", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}}

		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		_ = os.MkdirAll(skuDir, 0o755)
		_ = os.WriteFile(filepath.Join(skuDir, "clean.jpg"), makeDistinctPatternJPEG(t, 1, color.RGBA{30, 80, 50, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "extra.jpg"), makeDistinctPatternJPEG(t, 2, color.RGBA{180, 60, 40, 255}), 0o644)
		uClean := "/api/jd/graphic/sku-files/1/clean.jpg"
		uExtra := "/api/jd/graphic/sku-files/1/extra.jpg"

		ids := make([]int64, 0, 4)
		for i := 0; i < 4; i++ {
			id, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
				SkuID:          fmt.Sprintf("1008800%02d", i),
				SkuName:        fmt.Sprintf("限流测试商品 %d", i),
				CollectedTitle: fmt.Sprintf("限流测试商品 %d", i),
				CatL1:          "运动户外",
				CatL2:          "运动服饰",
				CatL3:          "卫衣/套头衫",
				MaxCount:       2,
				AssignDate:     "2026-12-01",
				Props:          map[string]string{"颜色": "黑色"},
				CollectStatus:  "success",
			})
			if sErr != nil || id <= 0 {
				t.Fatalf("写入 SKU 失败: %v", sErr)
			}
			_ = st.UpdateJdSkuCollectResult(id, model.JdSkuPoolItem{
				CollectedTitle: fmt.Sprintf("限流测试商品 %d", i),
				CoverURL:       uClean,
				MainImages:     []string{uClean, uExtra},
				Props:          map[string]string{"颜色": "黑色"},
				CollectStatus:  "success",
				CollectSource:  "test",
				CollectedAt:    time.Now().UnixMilli(),
			})
			ids = append(ids, id)
		}

		var calls atomic.Int32
		mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n <= 12 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"429 rate limit exceeded"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chat-mock-throttle-ok",
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": `{"summary":"保留#1净主体图","items":[{"index":1,"keep":true,"role":"primary","reason":"符合当前SKU"},{"index":2,"keep":false,"reason":"异色剔除"}]}`,
						},
					},
				},
			})
		}))
		defer mockAiSrv.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "MockVisionThrottle",
			BaseURL:         mockAiSrv.URL,
			APIKey:          "sk-test-throttle",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gemini-4-hydrogen"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("写入 Mock AI 站点失败: %v", err)
		}

		onlyUnfiltered := false
		jobRec, jobReply := callAs(t, srv.handleStartJdFilterJob, lead, http.MethodPost, "/api/jd/graphic/skus/filter-job", map[string]any{
			"ids":            ids,
			"mode":           "ai",
			"model":          "gemini-4-hydrogen",
			"concurrency":    4,
			"onlyUnfiltered": onlyUnfiltered,
		}, nil)
		if jobRec.Code != http.StatusOK || !jobReply.Success {
			t.Fatalf("启动自适应降速测试任务失败: status=%d msg=%s", jobRec.Code, jobReply.Msg)
		}

		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			snap := srv.getJdFilterJobState().snapshot()
			if !snap.Running {
				if snap.Concurrency != 4 || snap.EffectiveConcurrency != 2 {
					t.Fatalf("遇 429 应从 4 阶梯降速至 2，实际 concurrency=%d effective=%d", snap.Concurrency, snap.EffectiveConcurrency)
				}
				if snap.ThrottleCount < 1 || !strings.Contains(snap.ThrottleNote, "并发已") {
					t.Fatalf("应记录降速次数与中文提示，实际 count=%d note=%q", snap.ThrottleCount, snap.ThrottleNote)
				}
				if snap.Succeeded != 4 || snap.Failed != 0 {
					t.Fatalf("短退避重试后应全部成功，实际 succeeded=%d failed=%d failures=%+v", snap.Succeeded, snap.Failed, snap.Failures)
				}
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("自适应降速批量筛图测试超时未结束")
	})
}

func TestJdFilterV23GatesAndFrontmatterVersion(t *testing.T) {
	t.Run("detail_only_without_primary_enters_manual_salvage", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_v23_detail_only.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()
		srv := New(st, "test-secret-v23-detail", "")

		skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:          "10088001",
			SkuName:        "防晒冲锋衣 黑色 L",
			CollectedTitle: "防晒冲锋衣 黑色 L",
			CatL1:          "运动户外",
			CatL2:          "户外服饰",
			CatL3:          "冲锋衣",
			MaxCount:       2,
			AssignDate:     "2026-12-06",
			Props:          map[string]string{"颜色": "黑色"},
			CollectStatus:  "success",
		})
		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		_ = os.MkdirAll(skuDir, 0o755)
		_ = os.WriteFile(filepath.Join(skuDir, "fabric_macro.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{25, 25, 28, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "white_other.jpg"), makeDistinctPatternJPEG(t, 1, color.RGBA{240, 240, 240, 255}), 0o644)
		uMacro := "/api/jd/graphic/sku-files/1/fabric_macro.jpg"
		uWhite := "/api/jd/graphic/sku-files/1/white_other.jpg"

		_ = st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
			CollectedTitle: "防晒冲锋衣 黑色 L",
			CoverURL:       uMacro,
			MainImages:     []string{uMacro, uWhite},
			Props:          map[string]string{"颜色": "黑色"},
			CollectStatus:  "success",
			CollectSource:  "test",
			CollectedAt:    time.Now().UnixMilli(),
		})

		mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chat-mock-detail-only",
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": `{"summary":"仅剩1张面料微距细节图","items":[{"index":1,"keep":true,"role":"detail","reason":"黑色面料微距"},{"index":2,"keep":false,"reason":"异色白色款"}]}`,
						},
					},
				},
			})
		}))
		defer mockAiSrv.Close()
		_, _ = st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "MockVisionDetailOnly",
			BaseURL:         mockAiSrv.URL,
			APIKey:          "[REDACTED:SECRET]",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gemini-4-hydrogen"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		})

		loaded, _ := st.GetJdSkuPoolItem(skuID)
		filterRes, _, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
		if fErr != nil {
			t.Fatalf("AI 筛图失败: %v", fErr)
		}
		if filterRes == nil || filterRes.Status != "manual_salvage" || keptCnt != 0 || rejCnt != 0 {
			t.Fatalf("仅剩 detail 无 primary 时必须进入 manual_salvage，实际 status=%+v kept=%d rej=%d", filterRes, keptCnt, rejCnt)
		}
		after, _ := st.GetJdSkuPoolItem(skuID)
		if len(after.MainImages) != 2 {
			t.Fatalf("进入回捞池应保留全部 2 张原始图，实际=%v", after.MainImages)
		}
	})

	t.Run("string_bool_hash_index_and_dead_link_vs_timeout", func(t *testing.T) {
		st, err := store.New(filepath.Join(t.TempDir(), "jd_v23_dead_and_types.db"))
		if err != nil {
			t.Fatalf("初始化临时数据库失败: %v", err)
		}
		defer st.Close()
		srv := New(st, "test-secret-v23-dead", "")

		skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:          "10088002",
			SkuName:        "户外冷帽 米白色",
			CollectedTitle: "户外冷帽 米白色",
			CatL1:          "服饰内衣",
			CatL2:          "配饰",
			CatL3:          "帽子",
			MaxCount:       2,
			AssignDate:     "2026-12-06",
			Props:          map[string]string{"颜色": "米白色"},
			CollectStatus:  "success",
		})
		skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
		_ = os.MkdirAll(skuDir, 0o755)
		_ = os.WriteFile(filepath.Join(skuDir, "valid_black.jpg"), makeDistinctPatternJPEG(t, 0, color.RGBA{20, 20, 22, 255}), 0o644)
		_ = os.WriteFile(filepath.Join(skuDir, "valid_beige.jpg"), makeDistinctPatternJPEG(t, 1, color.RGBA{235, 226, 205, 255}), 0o644)

		uDead := "/api/jd/graphic/sku-files/1/missing_dead.jpg"
		uBlack := "/api/jd/graphic/sku-files/1/valid_black.jpg"
		uBeige := "/api/jd/graphic/sku-files/1/valid_beige.jpg"

		_ = st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
			CollectedTitle: "户外冷帽 米白色",
			CoverURL:       uDead,
			MainImages:     []string{uDead, uBlack, uBeige},
			Props:          map[string]string{"颜色": "米白色"},
			CollectStatus:  "success",
			CollectSource:  "test",
			CollectedAt:    time.Now().UnixMilli(),
		})

		mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chat-mock-types",
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": `{"summary":"仅保留#2米白色主图","items":[{"index":"#1","keep":"false","role":"primary","reason":"异色黑色款"},{"index":"2","keep":"true","role":"primary","reason":"米白色正面净图"}]}`,
						},
					},
				},
			})
		}))
		defer mockAiSrv.Close()
		_, _ = st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "MockVisionTypes",
			BaseURL:         mockAiSrv.URL,
			APIKey:          "[REDACTED:SECRET]",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gemini-4-hydrogen"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		})

		loaded, _ := st.GetJdSkuPoolItem(skuID)
		filterRes, nextCover, keptCnt, rejCnt, _, fErr := srv.FilterOneJdSkuWithAI(context.Background(), loaded, "gemini-4-hydrogen", "tester", "127.0.0.1")
		if fErr != nil {
			t.Fatalf("死链首图自动剔除场景应正常完成筛图，实际 err=%v", fErr)
		}
		if filterRes.Status != "ai_filtered" || keptCnt != 1 || rejCnt != 2 || nextCover != uBeige {
			t.Fatalf("期望剔除死链与字符串false黑色图并仅留米白图，实际 status=%s kept=%d rej=%d cover=%s", filterRes.Status, keptCnt, rejCnt, nextCover)
		}

		// 网络 503 超时图不得被当作合格图放行，必须中止修改等待重试
		timeoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer timeoutSrv.Close()
		skuID2, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         "10088003",
			SkuName:       "户外冷帽 黑色",
			CollectStatus: "success",
		})
		uFail503 := timeoutSrv.URL + "/timeout.jpg"
		_ = st.UpdateJdSkuCollectResult(skuID2, model.JdSkuPoolItem{
			CoverURL:      uFail503,
			MainImages:    []string{uFail503, uBlack},
			CollectStatus: "success",
			CollectSource: "test",
			CollectedAt:   time.Now().UnixMilli(),
		})
		loaded2, _ := st.GetJdSkuPoolItem(skuID2)
		if _, _, _, _, _, err2 := srv.FilterOneJdSkuWithAI(context.Background(), loaded2, "gemini-4-hydrogen", "tester", "127.0.0.1"); err2 == nil {
			t.Fatalf("遇 503 网络失败候选图必须中止本次筛图等待重试，不得跳过审核放行")
		}
	})

	t.Run("parse_skill_frontmatter_version_and_strip_cli_section", func(t *testing.T) {
		fm := parseSkillMarkdown(jdSmartImageFilterSkillMarkdown)
		if fm.Version != "2.3.0" || fm.Name != "智能筛图" {
			t.Fatalf("parseSkillMarkdown 未正确解析 version=2.3.0，实际=%+v", fm)
		}
		sysPrompt := defaultJdSmartImageFilterSkillBody()
		if strings.Contains(sysPrompt, "## 配套资源清单") || strings.Contains(sysPrompt, "validate_filter_json.py") {
			t.Fatalf("defaultJdSmartImageFilterSkillBody 应剥离离线配套资源清单，实际=%s", sysPrompt)
		}
		if !strings.Contains(sysPrompt, "分品类候选图甄别细则") {
			t.Fatalf("defaultJdSmartImageFilterSkillBody 应包含分品类细则")
		}
	})
}
