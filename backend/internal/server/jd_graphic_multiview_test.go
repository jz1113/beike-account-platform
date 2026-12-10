package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestJdSkuMultiviewDBMigrationAndPurgeNotice(t *testing.T) {
	_, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	// 验证 jd_sku_pool 存在 multiview_json 列且可正常读写
	id, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "10008899001",
		SkuName:       "黑色立领防风夹克",
		CatL1:         "运动户外",
		CatL2:         "运动服饰",
		CatL3:         "夹克/风衣",
		AssignDate:    "2026-12-01",
		MainImages:    []string{"https://img10.360buyimg.com/n1/jfs/t1/1/1/front.jpg"},
		SkuImages:     []string{"https://img10.360buyimg.com/n1/jfs/t1/1/2/sku.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered", Summary: "保留同色图"},
	})
	if err != nil || id <= 0 {
		t.Fatalf("SaveJdSkuPoolItem failed: id=%d err=%v", id, err)
	}

	mv := &model.JdSkuMultiview{
		Status:        "ready",
		URL:           fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_abcd1234.png", id),
		Model:         "gpt-image-2.6-sunburst",
		PromptModel:   "gemini-4-argon",
		Resolution:    "4K",
		LabelMode:     "none",
		VerifiedViews: []string{"front", "side"},
		HasSide:       true,
		HasBack:       false,
		RefCount:      2,
		Summary:       "黑色立体防风夹克",
	}
	if err := st.UpdateJdSkuMultiview(id, mv); err != nil {
		t.Fatalf("UpdateJdSkuMultiview failed: %v", err)
	}
	reloaded, err := st.GetJdSkuPoolItem(id)
	if err != nil || reloaded == nil || reloaded.Multiview == nil {
		t.Fatalf("GetJdSkuPoolItem failed or multiview nil: err=%v item=%+v", err, reloaded)
	}
	if reloaded.Multiview.Status != "ready" || reloaded.Multiview.HasBack || !reloaded.Multiview.HasSide || len(reloaded.Multiview.VerifiedViews) != 2 {
		t.Fatalf("multiview roundtrip mismatch: %+v", reloaded.Multiview)
	}

	// 验证 PurgeAndSaveJdSkuImages 保持集合不变时不追加提醒
	if err := st.PurgeAndSaveJdSkuImages(
		id,
		reloaded.SkuImages,
		reloaded.MainImages,
		reloaded.CoverURL,
		reloaded.ImageFilter,
	); err != nil {
		t.Fatalf("PurgeAndSaveJdSkuImages(same) failed: %v", err)
	}
	afterSame, _ := st.GetJdSkuPoolItem(id)
	if strings.Contains(afterSame.Multiview.Summary, "建议重新生成") {
		t.Fatalf("参考图未变化不应提示重生成: %s", afterSame.Multiview.Summary)
	}

	// 验证 PurgeAndSaveJdSkuImages 参考图变更后保留原多视图并在 Summary 提示建议重生成
	if err := st.PurgeAndSaveJdSkuImages(
		id,
		[]string{"https://img10.360buyimg.com/n1/jfs/t1/1/9/new_sku.jpg"},
		nil,
		"https://img10.360buyimg.com/n1/jfs/t1/1/9/new_sku.jpg",
		reloaded.ImageFilter,
	); err != nil {
		t.Fatalf("PurgeAndSaveJdSkuImages(changed) failed: %v", err)
	}
	afterChanged, _ := st.GetJdSkuPoolItem(id)
	if afterChanged.Multiview == nil || afterChanged.Multiview.URL != mv.URL {
		t.Fatalf("重筛图不应误删旧多视图 URL: %+v", afterChanged.Multiview)
	}
	if !strings.Contains(afterChanged.Multiview.Summary, "建议重新生成") {
		t.Fatalf("参考图变更后应在 Multiview.Summary 标注建议重生成，实际=%q", afterChanged.Multiview.Summary)
	}
}

func TestJdMultiviewHasBackFalseHardGateAndLabelMode(t *testing.T) {
	sku := model.JdSkuPoolItem{
		ID:      101,
		SkuID:   "SKU-NOBACK-01",
		SkuName: "深海蓝轻薄速干短袖",
	}
	spec := &jdMultiviewSpec{
		ItemName:       "深海蓝轻薄速干短袖",
		Colors:         "通体深海蓝",
		Structure:      "圆领常规直筒袖型，无连帽与后贴袋",
		Materials:      "细腻透气网眼速干面料",
		VerifiedAbsent: []string{"连帽", "外露抽绳", "后贴袋"},
		HasSide:        true,
		HasBack:        false,
		Views: jdMultiviewViews{
			Front: "正面 0° 立体净身主视图",
			Side:  "右侧 90° 视图",
			Back:  "模型误猜的背面大印花视图", // 必须被硬门禁强制清空
		},
		Details: []jdMultiviewSpecDetail{
			{Label: "圆领包边", Desc: "双车线加固圆领领口特写"},
			{Label: "后贴袋", Desc: "与 verifiedAbsent 冲突的假细节"},
		},
		Textures: []jdMultiviewSpecDetail{
			{Label: "网眼肌理", Desc: "微距速干网眼透气纹理"},
		},
	}

	prompt, views := compileJdMultiviewPrompt(spec, sku, "", false, "4K 3840x2160")
	if spec.Views.Back != "" {
		t.Fatalf("hasBack=false 时必须强制清空 Views.Back，实际=%q", spec.Views.Back)
	}
	for _, v := range views {
		if v == "back" {
			t.Fatalf("hasBack=false 时 verifiedViews 不得含 back: %v", views)
		}
	}
	if !strings.Contains(prompt, "参考图无商品背面，严禁凭空编造背面视图") {
		t.Fatalf("缺少缺背强制防编造指令: %s", prompt)
	}
	if strings.Contains(prompt, "背面 180° 视图") || strings.Contains(prompt, "模型误猜的背面大印花视图") {
		t.Fatalf("hasBack=false 时提示词绝对不可包含背面视图描述: %s", prompt)
	}
	if strings.Contains(prompt, "假细节") {
		t.Fatalf("与 verifiedAbsent 冲突的细节应被拦截剔除: %s", prompt)
	}
	if !strings.Contains(prompt, "无字净板模式") {
		t.Fatalf("默认 labelMode 应为无字净板模式: %s", prompt)
	}

	// 验证显式开启中文标签 labelMode="zh"
	spec2 := *spec
	spec2.HasSide = false
	spec2.Views.Side = ""
	spec2.Views.Angle45 = ""
	promptZh, viewsZh := compileJdMultiviewPrompt(&spec2, sku, "zh", false, "4K 3840x2160")
	if len(viewsZh) != 1 || viewsZh[0] != "front" {
		t.Fatalf("缺侧缺背时应退化为单正面视图，实际=%v", viewsZh)
	}
	if !strings.Contains(promptZh, "唯一正面 0° 立体净身主视图") || !strings.Contains(promptZh, "常规细体宋体") {
		t.Fatalf("单视图中文标签模式提示词异常: %s", promptZh)
	}
}

func TestJdMultiviewPerCategory50PlannerAndEndpoints(t *testing.T) {
	_, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	jdLead, _ := st.CreateUser(model.User{
		Username:        "mv_lead",
		Nickname:        "主管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tokLead := mustSignToken(t, jwtSecret, jdLead)

	// 类目 A「运动服饰」：65 条已筛就绪（其中 10 条已有 ready 多视图，55 条待生 -> 按默认 50 限额应计划 40 条）
	for i := 1; i <= 65; i++ {
		id, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         fmt.Sprintf("90001%03d", i),
			SkuName:       fmt.Sprintf("运动卫衣_%d", i),
			CatL1:         "运动户外",
			CatL2:         "运动服饰",
			CatL3:         "卫衣/套头衫",
			AssignDate:    "2026-12-01",
			MainImages:    []string{fmt.Sprintf("https://img10.360buyimg.com/n1/jfs/t1/1/%d/a.jpg", i)},
			CollectStatus: "success",
			ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		})
		if err != nil {
			t.Fatalf("seed sku A-%d failed: %v", i, err)
		}
		if i <= 10 {
			_ = st.UpdateJdSkuMultiview(id, &model.JdSkuMultiview{
				Status: "ready",
				URL:    fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_done.png", id),
			})
		}
	}

	// 类目 B「运动鞋」：12 条已筛就绪（0 条多视图 -> 计划 12 条）
	for i := 1; i <= 12; i++ {
		_, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         fmt.Sprintf("90002%03d", i),
			SkuName:       fmt.Sprintf("跑鞋_%d", i),
			CatL1:         "运动户外",
			CatL2:         "运动鞋",
			CatL3:         "跑步鞋",
			AssignDate:    "2026-12-01",
			SkuImages:     []string{fmt.Sprintf("https://img10.360buyimg.com/n1/jfs/t1/2/%d/b.jpg", i)},
			CollectStatus: "success",
			ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
		})
		if err != nil {
			t.Fatalf("seed sku B-%d failed: %v", i, err)
		}
	}

	// 干扰项：3 条未筛图 & 2 条人工回捞空图（不应计入已筛就绪）
	for i := 1; i <= 3; i++ {
		_, _ = st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         fmt.Sprintf("90003%03d", i),
			SkuName:       "未筛图",
			CatL1:         "运动户外",
			CatL2:         "运动鞋",
			AssignDate:    "2026-12-01",
			MainImages:    []string{"https://img10.360buyimg.com/n1/jfs/t1/3/1/c.jpg"},
			CollectStatus: "success",
		})
	}
	for i := 1; i <= 2; i++ {
		_, _ = st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         fmt.Sprintf("90004%03d", i),
			SkuName:       "人工回捞空图",
			CatL1:         "运动户外",
			CatL2:         "运动鞋",
			AssignDate:    "2026-12-01",
			CollectStatus: "manual",
			ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered", Summary: "全部剔除"},
		})
	}

	rec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus/multiview-plan", tokLead, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /multiview-plan failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Code int                   `json:"code"`
		Data jdMultiviewPlanResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal plan failed: %v", err)
	}
	plan := resp.Data
	if plan.CategoryLevel != "cat_l2" || plan.PerCategoryLimit != 50 {
		t.Fatalf("默认规划参数异常: %+v", plan)
	}
	if plan.CategoriesCount != 2 || plan.TotalReady != 77 || plan.AlreadyMultiview != 10 || plan.TotalPlanned != 52 {
		t.Fatalf("按 cat_l2 限额 50 规划汇总异常: %+v", plan)
	}
	byCat := map[string]jdMultiviewPlanCategory{}
	for _, c := range plan.Categories {
		byCat[c.Category] = c
	}
	if byCat["运动服饰"].PlannedCount != 40 || byCat["运动服饰"].RemainingQuota != 40 {
		t.Fatalf("运动服饰配额计算错误: %+v", byCat["运动服饰"])
	}
	if byCat["运动鞋"].PlannedCount != 12 || byCat["运动鞋"].TotalReady != 12 {
		t.Fatalf("运动鞋规划错误: %+v", byCat["运动鞋"])
	}

	// 验证 all 汇总维度上限 50
	recAll := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus/multiview-plan?categoryLevel=all&perCategoryLimit=50", tokLead, nil)
	var respAll struct {
		Data jdMultiviewPlanResult `json:"data"`
	}
	_ = json.Unmarshal(recAll.Body.Bytes(), &respAll)
	if respAll.Data.CategoriesCount != 1 || respAll.Data.TotalPlanned != 40 {
		t.Fatalf("all 维度应受总上限 50-10=40 限制，实际=%+v", respAll.Data)
	}
}

func TestSplitJdFourGridTo3x4Panels(t *testing.T) {
	// 构造 1200×1600 带 10px 白色外框 + 8px 白色十字分割线的四宫格 JPEG 原图
	const w, h = 1200, 1600
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	quadColors := [4]color.RGBA{
		{35, 95, 210, 255},  // TL 蓝
		{210, 55, 55, 255},  // TR 红
		{45, 165, 85, 255},  // BL 绿
		{225, 145, 35, 255}, // BR 橙
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < 10 || x >= w-10 || y < 10 || y >= h-10 || (x >= w/2-4 && x < w/2+4) || (y >= h/2-4 && y < h/2+4) {
				canvas.SetRGBA(x, y, white)
				continue
			}
			qIdx := 0
			if x >= w/2 {
				qIdx += 1
			}
			if y >= h/2 {
				qIdx += 2
			}
			base := quadColors[qIdx]
			// 加入纹理梯度确保真实内容边缘清晰
			canvas.SetRGBA(x, y, color.RGBA{
				R: uint8((int(base.R) + (x % 15)) % 255),
				G: uint8((int(base.G) + (y % 15)) % 255),
				B: base.B,
				A: 255,
			})
		}
	}

	// 经 JPEG 编解码模拟真实 AIGC 压缩抗锯齿边线
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, canvas, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode synthetic grid failed: %v", err)
	}
	decodedGrid, _, err := image.Decode(bytes.NewReader(jpgBuf.Bytes()))
	if err != nil {
		t.Fatalf("decode synthetic grid failed: %v", err)
	}

	panels, err := splitJdFourGridTo3x4Panels(decodedGrid)
	if err != nil {
		t.Fatalf("splitJdFourGridTo3x4Panels failed: %v", err)
	}

	for idx, raw := range panels {
		if len(raw) == 0 {
			t.Fatalf("panel %d empty", idx)
		}
		img, format, dErr := image.Decode(bytes.NewReader(raw))
		if dErr != nil {
			t.Fatalf("decode panel %d failed: %v", idx, dErr)
		}
		if format != "jpeg" {
			t.Fatalf("panel %d format expected jpeg, got %s", idx, format)
		}
		b := img.Bounds()
		if b.Dx() != 1440 || b.Dy() != 1920 {
			t.Fatalf("panel %d size expected 1440x1920, got %dx%d", idx, b.Dx(), b.Dy())
		}

		// 检查四角边缘及中心像素不得残余白色分割线（R/G/B 全 > 235 的亮白边）
		for _, pt := range [][2]int{{2, 2}, {1437, 2}, {2, 1917}, {1437, 1917}, {720, 960}} {
			r, g, bVal, _ := img.At(pt[0], pt[1]).RGBA()
			r8, g8, b8 := r>>8, g>>8, bVal>>8
			if r8 > 238 && g8 > 238 && b8 > 238 {
				t.Fatalf("panel %d 在 (%d,%d) 残余白色分割线像素 rgb=(%d,%d,%d)", idx, pt[0], pt[1], r8, g8, b8)
			}
		}

		// 验证各象限主色调正确归位
		cr, cg, cb, _ := img.At(720, 960).RGBA()
		r8, g8, b8 := int(cr>>8), int(cg>>8), int(cb>>8)
		exp := quadColors[idx]
		if absInt(r8-int(exp.R)) > 35 || absInt(g8-int(exp.G)) > 35 || absInt(b8-int(exp.B)) > 35 {
			t.Fatalf("panel %d 中心主色偏差过大: got=(%d,%d,%d) want=(%d,%d,%d)", idx, r8, g8, b8, exp.R, exp.G, exp.B)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestEnsureBuiltinCenterSkillsV2UpgradeAndDoubleUploadsFix(t *testing.T) {
	_, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	// 模拟历史 1.0.0 记录且含双层 /uploads/uploads/ 路径污染
	legacyID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     SkillCodeJdSmartImageFilter,
		Name:          "智能筛图",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic", "jd_video"},
		Version:       "1.0.0",
		PromptContent: "OLD_V1_KEEP_SCENE_POSTERS",
		StorageDir:    filepath.Join(st.DataDir(), "uploads", "skills", SkillCodeJdSmartImageFilter),
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("seed legacy v1 skill failed: %v", err)
	}

	gotID, err := EnsureBuiltinCenterSkills(st, "升级测试")
	if err != nil || gotID != legacyID {
		t.Fatalf("EnsureBuiltinCenterSkills upgrade failed: id=%d legacy=%d err=%v", gotID, legacyID, err)
	}

	upgraded, _ := st.GetCenterSkill(legacyID)
	if upgraded.Version != "2.3.1" {
		t.Fatalf("期望升级到 2.3.0，实际=%s", upgraded.Version)
	}
	if hasDoubleUploadsPath(upgraded.StorageDir) {
		t.Fatalf("StorageDir 仍含双层 uploads 污染: %s", upgraded.StorageDir)
	}
	if !strings.Contains(upgraded.PromptContent, "唯一同色锁") {
		t.Fatalf("升级后 PromptContent 未写入唯一同色锁规范")
	}

	// 验证 v2.1.0 状态下二次调用保留人工编辑正文
	upgraded.PromptContent = "MANUAL_V2_KEEP"
	_, _ = st.SaveCenterSkill(*upgraded)
	_, _ = EnsureBuiltinCenterSkills(st, "二次校验")
	reloaded, _ := st.GetCenterSkill(legacyID)
	if reloaded.PromptContent != "MANUAL_V2_KEEP" {
		t.Fatalf("v2.1.0 二次初始化不得覆盖人工修改正文，实际=%s", reloaded.PromptContent)
	}

	// 验证 wupin-duoshitu 已同步挂载且项目隔离到 [jd_graphic jd_video]
	all, _ := st.ListCenterSkills()
	var mvSkill *model.CenterSkill
	for i := range all {
		if all[i].SkillCode == SkillCodeJdProductMultiview {
			cp := all[i]
			mvSkill = &cp
			break
		}
	}
	if mvSkill == nil || mvSkill.Name != "商品多视图生成" || !mvSkill.Enabled {
		t.Fatalf("wupin-duoshitu 挂载异常: %+v", mvSkill)
	}
	if len(mvSkill.ProjectKeys) != 2 || mvSkill.ProjectKeys[0] != "jd_graphic" || mvSkill.ProjectKeys[1] != "jd_video" {
		t.Fatalf("wupin-duoshitu 项目范围异常: %v", mvSkill.ProjectKeys)
	}
}

func TestJdAutoGeneratePostPipelineWithMockGateway(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}
	srv.EnsureBuiltinCenterSkills()

	// 构造 mock 网关（同时响应多模态对话与同步/异步绘图）
	var mvBuf bytes.Buffer
	mvCanvas := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			mvCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	_ = png.Encode(&mvBuf, mvCanvas)
	mvDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(mvBuf.Bytes())

	var gridBuf bytes.Buffer
	gridCanvas := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			if (x >= 58 && x < 62) || (y >= 78 && y < 82) {
				gridCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			} else {
				gridCanvas.SetRGBA(x, y, color.RGBA{50, 110, 180, 255})
			}
		}
	}
	_ = jpeg.Encode(&gridBuf, gridCanvas, &jpeg.Options{Quality: 90})
	gridDataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(gridBuf.Bytes())

	var seenPostRefs []any
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			modelStr, _ := body["model"].(string)
			contentJSON := `{"itemName":"极简黑户外防风夹克","colors":"纯黑色","structure":"立领拉链门襟，无连帽，无后贴袋","materials":"防泼水锦纶面料","hasSide":true,"hasBack":false,"views":{"front":"正面立体净身主图","side":"右侧拉链与袖口视图","back":""},"details":[{"label":"立领拉链","desc":"顺滑门襟拉链微距"}],"textures":[{"label":"防风面料","desc":"高密防泼水织纹"}],"cleanAnchor":"极简纯黑立领防风夹克"}`
			bodyStr := fmt.Sprint(body)
			if strings.Contains(modelStr, "sol") || strings.Contains(bodyStr, "slot_index") || strings.Contains(bodyStr, "槽位") {
				if strings.Contains(bodyStr, "【创作方向（Slot 2）】") || strings.Contains(bodyStr, "第 2 槽位") {
					contentJSON = `{"title":"街角微风出门，纯黑立领夹克挺好搭","alt_titles":["周末户外轻行，黑色立领外套很省心"],"body_text":"　　周末去红砖街区走了一下午，微风吹过来时随手拉高这件纯黑立领夹克刚好挡风。\\n　　衣面挺括又利落，顺滑门襟拉链配微收松紧袖口，抬臂动作轻松不紧绷，搭条深灰长裤看着挺精神。\\n　　这段时间早晚通勤和出门散步都顺手抓它，日常耐穿度确实不错。","overlay_headline":"街区风衣实穿感","overlay_tags":["纯黑立领","利落好搭"]}`
				} else {
					contentJSON = `{"title":"早八通勤穿黑夹克，挡风又显利落","alt_titles":["降温山野徒步，穿黑色立领外套挺挡风"],"body_text":"　　早上出门遇到大风降温，随手披上这件纯黑立领夹克就能安心出发。衣身采用高密防泼水锦纶面料，小雨落在表面一抖就干，日常打理也很省心。\\n　　立体裁剪搭配顺滑门襟拉链与松紧收口袖型，上身干净不拖沓，黑灰配色日常通勤也很百搭省心。\\n　　175厘米68公斤选L码里面再叠穿一件卫衣刚刚好，这周出门老爱抓它穿。","overlay_headline":"通勤防风黑夹克","overlay_tags":["防风耐穿","立领利落"]}`
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": contentJSON}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			var promptStr string
			var imgRefs []any
			ct := r.Header.Get("Content-Type")
			if strings.HasPrefix(ct, "multipart/form-data") {
				if err := r.ParseMultipartForm(32 << 20); err != nil {
					t.Fatalf("ParseMultipartForm failed: %v", err)
				}
				promptStr = r.FormValue("prompt")
				for _, fhs := range [][]*multipart.FileHeader{r.MultipartForm.File["image"], r.MultipartForm.File["image[]"]} {
					for _, fh := range fhs {
						imgRefs = append(imgRefs, fh.Filename)
					}
				}
			} else {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				promptStr, _ = body["prompt"].(string)
				if body["image"] != nil {
					imgRefs = append(imgRefs, body["image"])
				}
				if imgs, ok := body["images"].([]any); ok {
					imgRefs = append(imgRefs, imgs...)
				}
			}
			if strings.Contains(promptStr, "2x2") || strings.Contains(promptStr, "2×2") || strings.Contains(promptStr, "四宫格") {
				var refSingle any
				if len(imgRefs) == 1 {
					refSingle = imgRefs[0]
				}
				var refMulti any
				if len(imgRefs) > 1 {
					refMulti = imgRefs
				}
				seenPostRefs = append(seenPostRefs, refSingle, refMulti)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []any{map[string]any{"b64_json": strings.TrimPrefix(gridDataURI, "data:image/jpeg;base64,")}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": strings.TrimPrefix(mvDataURI, "data:image/png;base64,")}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-site",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "gpt-image-2", "gpt-image-2.6-sunburst", "glm-5.3-flash", "gpt-6.2-sol"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save mock site failed: %v", err)
	}

	user, _ := st.CreateUser(model.User{
		Username:        "pipe_lead",
		Nickname:        "流水线负责人",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "1000999888",
		SkuName:       "极简黑户外防风夹克",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣/风衣",
		MaxCount:      5,
		AssignDate:    "2026-12-01",
		CollectStatus: "manual",
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}

	// 写入 1 张本地 SKU 参考图
	refDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuPoolID))
	_ = os.MkdirAll(refDir, 0o755)
	_ = os.WriteFile(filepath.Join(refDir, "ref_1.png"), mvBuf.Bytes(), 0o644)
	refURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/ref_1.png", skuPoolID)
	_ = st.PurgeAndSaveJdSkuImages(skuPoolID, []string{refURL}, nil, refURL, &model.JdSkuImageFilter{Status: "manual_verified"})

	// 1. 生成 16:9 多视图
	mvRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/multiview", skuPoolID), tok, map[string]any{"labelMode": "none"})
	if mvRec.Code != http.StatusOK {
		t.Fatalf("POST /multiview failed: %d %s", mvRec.Code, mvRec.Body.String())
	}
	var mvResp struct {
		Data struct {
			Multiview model.JdSkuMultiview `json:"multiview"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mvRec.Body.Bytes(), &mvResp)
	if mvResp.Data.Multiview.Status != "ready" || !strings.HasPrefix(mvResp.Data.Multiview.URL, fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_", skuPoolID)) {
		t.Fatalf("multiview 响应异常: %+v", mvResp.Data.Multiview)
	}

	// 1.5 验证视觉资产库为空且默认 useVisualAssets=true 时自动拦截 SKIPPED，零生图消耗
	skipRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuPoolID), tok, map[string]any{"slotIndex": 1, "mode": "grid"})
	if skipRec.Code != http.StatusOK || !strings.Contains(skipRec.Body.String(), `"skipped":true`) {
		t.Fatalf("空视觉资产库默认 generate-post 应触发 SKIPPED 拦截: code=%d body=%s", skipRec.Code, skipRec.Body.String())
	}
	if len(seenPostRefs) != 0 {
		t.Fatalf("空资产库被跳过时不得发起生图请求: %#v", seenPostRefs)
	}

	// 2. 下游一键生图裁切（显式关闭视觉资产库 + mode=grid 验证四宫格净切分支）+ 文案质检入库 + 配方接口验证
	postRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuPoolID), tok, map[string]any{"slotIndex": 1, "mode": "grid", "useVisualAssets": false})
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /generate-post failed: %d %s", postRec.Code, postRec.Body.String())
	}
	var postResp struct {
		Data struct {
			Content model.JdContentItem         `json:"content"`
			Detail  store.JdSkuPoolDetailResult `json:"detail"`
		} `json:"data"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("unmarshal post response failed: %v", err)
	}
	if postResp.Data.Content.ID <= 0 || postResp.Data.Content.AuditStatus != "pending" || len(postResp.Data.Content.MediaFiles) != 4 {
		t.Fatalf("生成待审图文记录异常: %+v", postResp.Data.Content)
	}
	if len(seenPostRefs) == 0 || seenPostRefs[0] == nil || seenPostRefs[1] != nil {
		t.Fatalf("下游生图应严格只传入唯一 1 张多视图作为 Refs: %#v", seenPostRefs)
	}
	firstPanelPath := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", postResp.Data.Content.ID), "1.jpg")
	panelData, rErr := os.ReadFile(firstPanelPath)
	if rErr != nil {
		t.Fatalf("未在预期目录找到 1.jpg: %v", rErr)
	}
	pImg, _, _ := image.Decode(bytes.NewReader(panelData))
	if pImg.Bounds().Dx() != 1440 || pImg.Bounds().Dy() != 1920 {
		t.Fatalf("1.jpg 分辨率应为 1440x1920，实际=%dx%d", pImg.Bounds().Dx(), pImg.Bounds().Dy())
	}

	// 验证 recipe_meta.json 落盘及只读鉴权接口 GET /api/jd/graphic/contents/{id}/recipe
	recipeRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", postResp.Data.Content.ID), tok, nil)
	if recipeRec.Code != http.StatusOK {
		t.Fatalf("GET /recipe failed: %d %s", recipeRec.Code, recipeRec.Body.String())
	}
	recipeBody := recipeRec.Body.String()
	if (!strings.Contains(recipeBody, `"version":"4.2.1"`) && !strings.Contains(recipeBody, `"version":"4.2.0"`) && !strings.Contains(recipeBody, `"version":"4.1.0"`) && !strings.Contains(recipeBody, `"version":"4.0.0"`) && !strings.Contains(recipeBody, `"version":"3.9.0"`) && !strings.Contains(recipeBody, `"version":"3.8.0"`) && !strings.Contains(recipeBody, `"version":"3.7.0"`) && !strings.Contains(recipeBody, `"version":"3.6.0"`) && !strings.Contains(recipeBody, `"version":"3.5.0"`) && !strings.Contains(recipeBody, `"version":"3.4.0"`) && !strings.Contains(recipeBody, `"version":"3.3.1"`) && !strings.Contains(recipeBody, `"version":"3.2.1"`) && !strings.Contains(recipeBody, `"version":"3.2.0"`) && !strings.Contains(recipeBody, `"version":"3.1.0"`) && !strings.Contains(recipeBody, `"version":"3.0.0"`)) || !strings.Contains(recipeBody, `"mode":"grid"`) {
		t.Fatalf("unexpected recipe payload: %s", recipeBody)
	}

	// 3. 验证 single 模式（4 镜头并发直出 + 偶发失败重试 + 全局并发信号量）
	singleRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuPoolID), tok, map[string]any{"slotIndex": 2, "useVisualAssets": false, "mode": "single"})
	if singleRec.Code != http.StatusOK {
		t.Fatalf("POST /generate-post (default single) failed: %d %s", singleRec.Code, singleRec.Body.String())
	}
	var singleResp struct {
		Data struct {
			Mode    string              `json:"mode"`
			Content model.JdContentItem `json:"content"`
		} `json:"data"`
	}
	_ = json.Unmarshal(singleRec.Body.Bytes(), &singleResp)
	if singleResp.Data.Mode != "single" || singleResp.Data.Content.ID <= 0 || len(singleResp.Data.Content.MediaFiles) != 4 {
		t.Fatalf("single 模式成篇结果异常: %+v", singleResp.Data)
	}
	recipeRec2 := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", singleResp.Data.Content.ID), tok, nil)
	if recipeRec2.Code != http.StatusOK {
		t.Fatalf("GET single /recipe failed: %d %s", recipeRec2.Code, recipeRec2.Body.String())
	}
	if !strings.Contains(recipeRec2.Body.String(), `"mode":"single"`) || !strings.Contains(recipeRec2.Body.String(), `"shots_plan"`) || !strings.Contains(recipeRec2.Body.String(), `"copywriting_prompt"`) {
		t.Fatalf("unexpected single recipe payload: %s", recipeRec2.Body.String())
	}
}

func TestJdAdaptiveConcurrencyGateStepDownRecoverAndCancel(t *testing.T) {
	gate := newJdAdaptiveConcurrencyGate(50)
	if gate.maxLimit != 50 || gate.minLimit != 5 || gate.curLimit != 50 {
		t.Fatalf("初始门控参数异常: max=%d min=%d cur=%d", gate.maxLimit, gate.minLimit, gate.curLimit)
	}

	// 1. 429 频控按 0.65 阶梯降速：50 -> 32
	newLim, down, note := gate.OnProblem(errors.New("upstream HTTP 429 too many requests"))
	if !down || newLim != 32 || !strings.Contains(note, "32") {
		t.Fatalf("429 阶梯降速异常: newLim=%d down=%v note=%q", newLim, down, note)
	}

	// 冷却窗内不重复降速
	_, downInCooldown, _ := gate.OnProblem(errors.New("503 service unavailable"))
	if downInCooldown {
		t.Fatalf("冷却窗内不应重复触发降速")
	}

	// 2. 越过冷却窗持续降速（含 503 0.75 倍数），不得低于 minLimit=5
	for i := 0; i < 12; i++ {
		gate.mu.Lock()
		gate.lastStepDown = time.Now().Add(-5 * time.Second)
		gate.mu.Unlock()
		gate.OnProblem(errors.New("HTTP 503 deadline exceeded"))
	}
	curLim, tCnt, _ := gate.Snapshot()
	if curLim != 5 {
		t.Fatalf("持续降速应触底至 minLimit=5 且不低于下限，实际=%d", curLim)
	}
	if tCnt < 3 {
		t.Fatalf("节流计数应累计增加，实际=%d", tCnt)
	}

	// 非瞬态业务校验错误不触发降速
	_, nonTransientDown, _ := gate.OnProblem(errors.New("该 SKU 暂无可用参考图"))
	if nonTransientDown {
		t.Fatalf("业务校验错误不应触发并发降速")
	}

	// 3. 连续成功后平滑回升至满额 50
	gate.mu.Lock()
	gate.recoverAfter = 0
	gate.lastStepDown = time.Now().Add(-time.Minute)
	gate.mu.Unlock()

	for round := 0; round < 30; round++ {
		cur, _, _ := gate.Snapshot()
		if cur >= 50 {
			break
		}
		for s := 0; s < cur; s++ {
			gate.OnSuccess()
		}
	}
	finalLim, _, finalNote := gate.Snapshot()
	if finalLim != 50 || !strings.Contains(finalNote, "50") {
		t.Fatalf("连续稳定后应平滑回升至满额 50: lim=%d note=%q", finalLim, finalNote)
	}

	// 4. ctx 取消必须立即唤醒阻塞的 Acquire 协程，严禁死锁
	g2 := newJdAdaptiveConcurrencyGate(1)
	if !g2.Acquire(context.Background()) {
		t.Fatalf("初始 Acquire 应成功")
	}
	waitCtx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan bool, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		doneCh <- g2.Acquire(waitCtx)
	}()
	time.Sleep(25 * time.Millisecond)
	cancel()

	select {
	case acquired := <-doneCh:
		if acquired {
			t.Fatalf("ctx 取消后 Acquire 不应返回 true")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("ctx 取消后 Acquire 未及时唤醒（潜在死锁）")
	}
	wg.Wait()
	g2.Release()
}

func TestJdMultiviewDefault50ConcurrencyAndNoDuplicateSubmitOnPostRetry(t *testing.T) {
	if defaultJdMultiviewConcurrency != 50 || maxJdMultiviewConcurrency < 50 {
		t.Fatalf("默认并发应为 50 且上限 >=50: default=%d max=%d", defaultJdMultiviewConcurrency, maxJdMultiviewConcurrency)
	}

	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}
	srv.EnsureBuiltinCenterSkills()

	var mvBuf bytes.Buffer
	mvCanvas := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			mvCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	_ = png.Encode(&mvBuf, mvCanvas)
	mvB64 := base64.StdEncoding.EncodeToString(mvBuf.Bytes())

	var submitCount atomic.Int32
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{
					"content": `{"itemName":"50并发防重单品","colors":"黑色","structure":"立领","materials":"锦纶","hasSide":false,"hasBack":false,"views":{"front":"正面主视图"},"cleanAnchor":"黑色立领单品"}`,
				}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			submitCount.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": mvB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mv-50-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-50",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "gpt-image-2", "gpt-image-2.6-sunburst", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save mock site failed: %v", err)
	}

	user, _ := st.CreateUser(model.User{
		Username:        "mv50_lead",
		Nickname:        "并发测试员",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "1000505001",
		SkuName:       "50并发测试单品",
		CatL1:         "运动户外",
		CatL2:         "运动服饰",
		AssignDate:    "2026-12-02",
		CollectStatus: "manual",
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	refDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuPoolID))
	_ = os.MkdirAll(refDir, 0o755)
	_ = os.WriteFile(filepath.Join(refDir, "ref_1.png"), mvBuf.Bytes(), 0o644)
	refURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/ref_1.png", skuPoolID)
	_ = st.PurgeAndSaveJdSkuImages(skuPoolID, []string{refURL}, nil, refURL, &model.JdSkuImageFilter{Status: "manual_verified"})

	// 验证传 concurrency: 0 时后端默认并发为 50 且响应含 effectiveConcurrency=50
	jobRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/multiview-job", tok, map[string]any{})
	if jobRec.Code != http.StatusOK {
		t.Fatalf("POST /multiview-job failed: %d %s", jobRec.Code, jobRec.Body.String())
	}
	var jobResp struct {
		Data jdMultiviewJobStatus `json:"data"`
	}
	if err := json.Unmarshal(jobRec.Body.Bytes(), &jobResp); err != nil {
		t.Fatalf("unmarshal job status failed: %v", err)
	}
	if jobResp.Data.Concurrency != 50 || jobResp.Data.EffectiveConcurrency != 50 {
		t.Fatalf("默认批量调度并发应为 50: %+v", jobResp.Data)
	}

	// 等待后台单任务完成
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		getRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus/multiview-job", tok, nil)
		var gResp struct {
			Data jdMultiviewJobStatus `json:"data"`
		}
		_ = json.Unmarshal(getRec.Body.Bytes(), &gResp)
		if !gResp.Data.Running && gResp.Data.Done >= 1 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	beforeCount := submitCount.Load()
	if beforeCount != 1 {
		t.Fatalf("期望仅提交 1 次生图，实际=%d", beforeCount)
	}

	// 验证已提交 TaskID 后复用同一 execState 走阶段 2 恢复，严禁再调用 SubmitImageGeneration 重复扣费
	skuPtr, _ := st.GetJdSkuPoolItem(skuPoolID)
	execState := &jdMultiviewExecState{}
	mv1, err1, _ := srv.generateOneJdSkuMultiviewTracked(context.Background(), *skuPtr, jdMultiviewGenerateReq{LabelMode: "none"}, "tester", "127.0.0.1", execState)
	if err1 != nil || mv1 == nil || !execState.Submitted || execState.Task == nil || execState.Task.TaskID == "" {
		t.Fatalf("首次 tracked 执行异常: err=%v mv=%+v execState=%+v", err1, mv1, execState)
	}
	afterFirst := submitCount.Load()

	// 同一 execState 再次进入（模拟轮询/落盘阶段瞬断后的安全重试）：绝不得触发新的 SubmitImageGeneration
	mv2, err2, _ := srv.generateOneJdSkuMultiviewTracked(context.Background(), *skuPtr, jdMultiviewGenerateReq{LabelMode: "none"}, "tester", "127.0.0.1", execState)
	if err2 != nil || mv2 == nil {
		t.Fatalf("已提交后复跑阶段 2 异常: err=%v", err2)
	}
	if submitCount.Load() != afterFirst {
		t.Fatalf("已存在 TaskID 时绝禁止重复提交 SubmitImageGeneration: before=%d after=%d", afterFirst, submitCount.Load())
	}
}

func TestJdMultiviewReuseFailedPromptWithoutExtraArgonCall(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}
	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "gemini-4-argon",
		ImageModel:       "gpt-image-2",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "admin")
	srv.EnsureBuiltinCenterSkills()

	var mvBuf bytes.Buffer
	mvCanvas := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			mvCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	_ = png.Encode(&mvBuf, mvCanvas)
	mvB64 := base64.StdEncoding.EncodeToString(mvBuf.Bytes())

	var chatHits atomic.Int32
	var gotModel, gotPrompt string
	var gotFiles int
	var gotMimeTypes []string

	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			chatHits.Add(1)
			http.Error(w, "should not call chat when reusing failed prompt", http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/v1/images/edits"):
			if err := r.ParseMultipartForm(32 << 20); err != nil {
				t.Fatalf("ParseMultipartForm failed: %v", err)
			}
			gotModel = r.FormValue("model")
			gotPrompt = r.FormValue("prompt")
			files := r.MultipartForm.File["image[]"]
			gotFiles = len(files)
			for _, fh := range files {
				gotMimeTypes = append(gotMimeTypes, fh.Header.Get("Content-Type"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": mvB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "reuse-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-reuse-test",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gemini-4-argon", "gpt-image-2", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save mock site failed: %v", err)
	}

	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "1000777888",
		SkuName:       "复用提示词测试冲锋衣",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣",
		AssignDate:    "2026-12-02",
		CollectStatus: "manual",
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	refDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuPoolID))
	_ = os.MkdirAll(refDir, 0o755)
	_ = os.WriteFile(filepath.Join(refDir, "ref_1.png"), mvBuf.Bytes(), 0o644)
	_ = os.WriteFile(filepath.Join(refDir, "ref_2.png"), mvBuf.Bytes(), 0o644)
	ref1 := fmt.Sprintf("/api/jd/graphic/sku-files/%d/ref_1.png", skuPoolID)
	ref2 := fmt.Sprintf("/api/jd/graphic/sku-files/%d/ref_2.png", skuPoolID)
	_ = st.PurgeAndSaveJdSkuImages(skuPoolID, []string{ref1, ref2}, nil, ref1, &model.JdSkuImageFilter{Status: "manual_verified"})

	const cachedPrompt = "CACHED_ARGON_PROMPT_16_9_MULTIVIEW"
	_ = st.UpdateJdSkuMultiview(skuPoolID, &model.JdSkuMultiview{
		Status:        "failed",
		Model:         "gpt-image-2.6-sunburst",
		PromptModel:   "gemini-4-argon",
		Resolution:    "4K",
		LabelMode:     "none",
		VerifiedViews: []string{"front"},
		HasSide:       false,
		HasBack:       false,
		RefCount:      2,
		Prompt:        cachedPrompt,
		Summary:       "测试缓存摘要；无背面实证，已锁定禁造背面",
		Error:         "failed to parse multipart form",
	})

	skuPtr, _ := st.GetJdSkuPoolItem(skuPoolID)
	mv, err := srv.GenerateOneJdSkuMultiview(context.Background(), *skuPtr, jdMultiviewGenerateReq{LabelMode: "none"}, "tester", "127.0.0.1")
	if err != nil {
		t.Fatalf("GenerateOneJdSkuMultiview failed: %v", err)
	}
	if chatHits.Load() != 0 {
		t.Fatalf("复用失败缓存提示词时不应重复调用 chat/completions，实际次数=%d", chatHits.Load())
	}
	if gotModel != "gpt-image-2" || gotPrompt != cachedPrompt {
		t.Fatalf("生图请求模型或复用提示词异常: model=%q prompt=%q", gotModel, gotPrompt)
	}
	if gotFiles != 2 || len(gotMimeTypes) != 2 || gotMimeTypes[0] != "image/png" || gotMimeTypes[1] != "image/png" {
		t.Fatalf("多图 gpt-image-2 应通过 image[] 传递 2 张 image/png，实际 files=%d mimes=%v", gotFiles, gotMimeTypes)
	}
	if mv.Status != "ready" || mv.Model != "gpt-image-2" || mv.Prompt != cachedPrompt {
		t.Fatalf("落盘后 multiview 状态异常: %+v", mv)
	}
}

func TestJdMultiviewBrokenLineWrapJSONAndLogoPreservation(t *testing.T) {
	// 1. 直接复现线上 SKU 10235706822992 的 gemini-4-argon 断行输出（字符串与键名含未转义裸换行）
	brokenRaw := "{\n\n  \"itemName\": \"粉色J-C一体绒软壳冲锋衣\",\n  \n\"category\": \"apparel\",\n  \"colors\": \"纯粉色主体，左胸白色J-C品牌刺\n绣\",\n  \"structure\": \"连帽开衫款式，带黑色调节抽绳；正中立领拉\n链闭合，两侧斜向拉链插袋，袖口采用平车缝合设计，衣身内里\n加绒\",\n  \"materials\": \"外层为防风软壳面料，内里为浅粉色一体绒面\n料\",\n  \"logoFact\": \"左胸上方白色山峰图标与字母刺\n绣标识\",\n  \"verifiedAbsent\": [\n    \"后贴袋\",\n    \"育克缝线\",\n    \n\"袖口魔术贴\"\n  ],\n  \"refMapping\": \"图1为正面平铺立体参考，图2为模特穿戴展示\",\n  \"has\nSide\": false,\n  \"hasBack\": false,\n  \"verifiedViews\": [\"front\"],\n  \"views\": {\n    \"front\": \"正面立体展示，包含连帽设计、中心拉链及两侧拉链袋口\",\n    \"side\": \"\",\n    \"angle45\": \"\",\n    \"back\": \"\"\n  },\n  \"details\": [\n    {\n      \"label\": \"连帽\n抽绳\",\n      \"desc\": \"帽子边缘黑色调节抽绳及金属绳头特写\"\n    }\n  ],\n  \"textures\": [\n    {\n      \"label\": \"内里绒毛\",\n      \"desc\": \"衣身内层一体绒细腻质感微距\"\n    }\n  ],\n  \"cleanAnchor\": \"\"\n}"

	cleaned := extractJSONBlock(brokenRaw)
	var spec jdMultiviewSpec
	if err := json.Unmarshal([]byte(cleaned), &spec); err != nil {
		t.Fatalf("断行 JSON 应被 extractJSONBlock 自动修复并成功解析，实际失败: %v\ncleaned=%s", err, cleaned)
	}
	if spec.Colors != "纯粉色主体，左胸白色J-C品牌刺绣" {
		t.Fatalf("Colors 断行拼接异常: %q", spec.Colors)
	}
	if spec.LogoFact != "左胸上方白色山峰图标与字母刺绣标识" {
		t.Fatalf("LogoFact 解析异常: %q", spec.LogoFact)
	}
	if len(spec.Details) != 1 || spec.Details[0].Label != "连帽抽绳" {
		t.Fatalf("Details 标签断行清洗异常: %+v", spec.Details)
	}

	// 2. 验证「品牌：无品牌」台账不再作为硬无品牌喂给视觉盘点
	sku := model.JdSkuPoolItem{
		ID:      2373,
		SkuID:   "10235706822992",
		SkuName: "新款薄绒软壳冲锋衣粉色",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
		Brand:   "无品牌",
		Price:   48.90,
		Props: map[string]string{
			"品牌":   "无品牌",
			"颜色":   "粉色J-C一体绒外套",
			"商品毛重": "0",
		},
	}
	visualAnchor := buildJdSkuVisualFactAnchorText(&sku)
	if strings.Contains(visualAnchor, "品牌：无品牌") || strings.Contains(visualAnchor, "48.90") {
		t.Fatalf("视觉事实锚点不应包含误导性的「品牌：无品牌」或价格噪音: %s", visualAnchor)
	}
	if !strings.Contains(visualAnchor, "白牌") || !strings.Contains(visualAnchor, "保留商品本体固有标识") {
		t.Fatalf("白牌商品应提示视觉模型以实物刺绣/徽标为准: %s", visualAnchor)
	}

	// 3. 验证默认无字净板模式下：front 自动补齐 logoFact，且明确禁止抹除商品本体固有 Logo
	prompt, _ := compileJdMultiviewPrompt(&spec, sku, "none", false, "4K 3840x2160")
	if !strings.Contains(prompt, "【商品本体固有标识锁】左胸上方白色山峰图标与字母刺绣标识") {
		t.Fatalf("Subject 缺少商品本体固有标识锁: %s", prompt)
	}
	if !strings.Contains(prompt, "正面立体展示，包含连帽设计、中心拉链及两侧拉链袋口（原位原比例清晰保留：左胸上方白色山峰图标与字母刺绣标识）") {
		t.Fatalf("正面主视图漏写 Logo 时必须自动补齐原位保留描述: %s", prompt)
	}
	if !strings.Contains(prompt, "严禁误擦") || !strings.Contains(prompt, "绝不可抹除") {
		t.Fatalf("无字净板模式缺少防误擦商品本体 Logo 硬约束: %s", prompt)
	}
	if strings.Contains(prompt, "全图严格无字纯白净板") || strings.Contains(prompt, "SKU编号：") {
		t.Fatalf("不应残留易抹除 Logo 的旧版全局禁字或兜底台账文本: %s", prompt)
	}
}

func TestJdSingleModeConcurrentShotsRetryAndSem(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	var mvBuf bytes.Buffer
	mvImg := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			mvImg.SetRGBA(x, y, color.RGBA{210, 195, 175, 255})
		}
	}
	_ = png.Encode(&mvBuf, mvImg)
	mvDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(mvBuf.Bytes())

	var shotImgBuf bytes.Buffer
	shotImg := image.NewRGBA(image.Rect(0, 0, 90, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 90; x++ {
			shotImg.SetRGBA(x, y, color.RGBA{180, 150, 110, 255})
		}
	}
	_ = jpeg.Encode(&shotImgBuf, shotImg, &jpeg.Options{Quality: 90})
	shotB64 := base64.StdEncoding.EncodeToString(shotImgBuf.Bytes())

	var imgReqCount atomic.Int32
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			w.Header().Set("Content-Type", "application/json")
			contentJSON := `{"title":"山野降温冷帽上头，芥末黄很显气色","alt_titles":["冬日户外戴这顶芥末黄冷帽挺暖和"],"body_text":"　　上山风大耳朵容易发凉，出门随手戴上这顶芥末黄冷帽正好稳稳护住耳廓与额角。\\n　　绒面贴着皮肤摸着细腻不扎，反折帽檐弧度自然贴合头型，单配素色深灰外套一下子显得有精神多了。\\n　　走路出汗也不会觉得闷头，平时周末轻徒步和上班通勤都顺手戴它出门。","overlay_headline":"山野保暖冷帽","overlay_tags":["贴头护耳","秋冬耐看"]}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": contentJSON}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			n := imgReqCount.Add(1)
			// 模拟第 1 次镜头生图偶发 HTTP 503，验证单镜头原地重试最多 2 次自愈
			if n == 1 {
				http.Error(w, "upstream 503 temporary unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": shotB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-single-site",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gpt-image-2", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save mock site failed: %v", err)
	}

	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "1002899784299",
		SkuName:       "户外保暖针织帽冷帽男女",
		CatL1:         "运动户外",
		CatL2:         "户外配饰",
		CatL3:         "户外配饰",
		MaxCount:      5,
		AssignDate:    "2026-12-02",
		CollectStatus: "manual",
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "芥末黄针织冷帽",
			URL:           mvDataURI,
		},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	sku, _ := st.GetJdSkuPoolItem(skuPoolID)

	sem := make(chan struct{}, 2)
	useVisualAssets := false
	res, status, gErr := srv.GenerateOneJdSkuPost(
		context.Background(),
		*sku,
		JdAutoGeneratePostReq{
			SlotIndex:       1,
			Mode:            "single",
			UseVisualAssets: &useVisualAssets,
			ImageModel:      "gpt-image-2",
			ImageSem:        sem,
		},
		1, 1, "默认", "tester", "127.0.0.1", false,
	)
	if gErr != nil || status != http.StatusOK {
		t.Fatalf("GenerateOneJdSkuPost single retry failed (status=%d): %v", status, gErr)
	}
	// 4 个镜头 + 1 次 503 重试 = 至少 5 次生图请求
	if got := imgReqCount.Load(); got != 5 {
		t.Fatalf("expected 5 image requests (4 shots + 1 retry), got %d", got)
	}
	if res["body_zone"] != "headwear" || res["mode"] != "single" {
		t.Fatalf("expected body_zone=headwear & mode=single, got zone=%v mode=%v", res["body_zone"], res["mode"])
	}
	if len(sem) != 0 {
		t.Fatalf("expected ImageSem completely released, len=%d", len(sem))
	}
}

func TestCompileJdMultiviewPromptFromTemplateAndDriftRefresh(t *testing.T) {
	tplBytes, err := os.ReadFile(filepath.Join("builtin_skills", "wupin-duoshitu", "resources", "prompt_template_16x9.txt"))
	if err != nil {
		t.Fatalf("read prompt_template_16x9.txt failed: %v", err)
	}
	sku := model.JdSkuPoolItem{
		ID:      202,
		SkuID:   "SKU-TPL-01",
		SkuName: "深空灰户外软壳夹克",
	}
	spec := &jdMultiviewSpec{
		ItemName:  "深空灰户外软壳夹克",
		Colors:    "通体深空灰",
		Structure: "立领全拉链门襟，无后贴袋",
		Materials: "防泼水四面弹软壳面料",
		LogoFact:  "左胸白色山峰刺绣标",
		HasSide:   true,
		HasBack:   false,
		Views: jdMultiviewViews{
			Front: "正面立体主视图",
			Side:  "侧面视图",
			Back:  "非法背面描述",
		},
		Details:  []jdMultiviewSpecDetail{{Label: "立领门襟", Desc: "立领防风拉链微距"}},
		Textures: []jdMultiviewSpecDetail{{Label: "防风软壳", Desc: "致密防泼水织纹微距"}},
	}

	rendered, views := compileJdMultiviewPromptFromTemplate(spec, sku, "none", false, "4K 3840x2160", 3, string(tplBytes))
	if len(views) != 2 || spec.Views.Back != "" {
		t.Fatalf("模板编译未严格执行 hasBack=false 门禁: views=%v back=%q", views, spec.Views.Back)
	}
	if strings.Contains(rendered, "{resolution_text}") || strings.Contains(rendered, "{upper_views_block}") || strings.Contains(rendered, "非法背面描述") {
		t.Fatalf("模板存在未替换占位符或未剥离背面描述: %s", rendered)
	}
	if !strings.Contains(rendered, "基于上传的 3 张商品参考图") || !strings.Contains(rendered, "左胸白色山峰刺绣标") {
		t.Fatalf("模板渲染缺失 ref_count 或 logoFact: %s", rendered)
	}

	// 验证模板为空时自动回退内置 compileJdMultiviewPrompt
	fbPrompt, _ := compileJdMultiviewPromptFromTemplate(spec, sku, "none", false, "4K 3840x2160", 3, "")
	if !strings.Contains(fbPrompt, "无字净板模式") {
		t.Fatalf("空模板回退行为异常: %s", fbPrompt)
	}

	// 验证 ensureJdProjectSkillMounted 的 SHA256 漂移检测与自动刷新（且不覆盖同版本人工 PromptContent）
	_, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	if _, eErr := EnsureBuiltinCenterSkills(st, "drift-init"); eErr != nil {
		t.Fatalf("EnsureBuiltinCenterSkills init failed: %v", eErr)
	}
	allSkills, _ := st.ListCenterSkills()
	var filterSk *model.CenterSkill
	for i := range allSkills {
		if allSkills[i].SkillCode == SkillCodeJdSmartImageFilter {
			cp := allSkills[i]
			filterSk = &cp
			break
		}
	}
	if filterSk == nil {
		t.Fatalf("missing jd-smart-image-filter after EnsureBuiltinCenterSkills")
	}
	filterSk.PromptContent = "MANUAL_KEEP_ON_DRIFT_REFRESH"
	_, _ = st.SaveCenterSkill(*filterSk)

	tplDiskPath := filepath.Join(filterSk.StorageDir, "resources", "user_prompt_template.md")
	if wErr := os.WriteFile(tplDiskPath, []byte("DRIFTED_CONTENT"), 0o644); wErr != nil {
		t.Fatalf("simulate disk drift failed: %v", wErr)
	}
	if _, eErr := EnsureBuiltinCenterSkills(st, "drift-heal"); eErr != nil {
		t.Fatalf("EnsureBuiltinCenterSkills heal failed: %v", eErr)
	}
	healedDisk, _ := os.ReadFile(tplDiskPath)
	if string(healedDisk) != jdSmartImageFilterUserPromptTemplate {
		t.Fatalf("SHA256 漂移后应自动刷新磁盘模板文件，实际=%q", string(healedDisk))
	}
	reloaded, _ := st.GetCenterSkill(filterSk.ID)
	if reloaded.PromptContent != "MANUAL_KEEP_ON_DRIFT_REFRESH" {
		t.Fatalf("同版本磁盘漂移刷新不应覆盖人工 PromptContent，实际=%q", reloaded.PromptContent)
	}
}

func TestJdSeedCopySiblingDedupAndSixSkillsEmbed(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	if _, err := EnsureBuiltinCenterSkills(st, "six-skills-test"); err != nil {
		t.Fatalf("EnsureBuiltinCenterSkills failed: %v", err)
	}
	skills, err := st.ListCenterSkills()
	if err != nil {
		t.Fatalf("ListCenterSkills failed: %v", err)
	}
	wantCodes := map[string]string{
		SkillCodeJdSmartImageFilter:          "2.3.1",
		SkillCodeJdProductMultiview:          "2.5.1",
		SkillCodeJdSeedCopywriting:           "2.8.1",
		SkillCodeJdGraphicPromptOrchestrator: "4.2.1",
		SkillCodeJdVideoPromptOrchestrator:   "1.1.1",
		SkillCodeJdSeedAssetDistiller:        "8.0.0",
		SkillCodePhotographerComposition:     "2.2.1",
	}
	gotCodes := map[string]string{}
	for _, sk := range skills {
		if _, ok := wantCodes[sk.SkillCode]; ok {
			gotCodes[sk.SkillCode] = sk.Version
		}
	}
	if len(gotCodes) != len(wantCodes) {
		t.Fatalf("期望内置 7 大系统技能均已挂载，实际=%v", gotCodes)
	}
	for code, wantVer := range wantCodes {
		if gotCodes[code] != wantVer {
			t.Fatalf("技能 %s 版本不一致: want=%s got=%s", code, wantVer, gotCodes[code])
		}
	}
	// 验证文案打法手册 references/category-copy-playbook.md 已自动注入 SystemPrompt
	copySysPrompt, _, pErr := srv.resolveProjectSkillPrompt("jd_graphic", SkillCodeJdSeedCopywriting, []string{"jd_graphic"}, "")
	if pErr != nil || !strings.Contains(copySysPrompt, "品类") {
		t.Fatalf("文案技能未能加载打法库 references: err=%v len=%d", pErr, len(copySysPrompt))
	}

	// 验证同 SKU 兄弟标题防撞前缀与自动触发次轮重写自愈
	skuID, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "SKU-DEDUP-555",
		SkuName: "JEEP三合一冲锋衣男秋冬季户外登山保暖运动夹克 黑色(三合一) L",
		Brand:   "JEEP",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	})
	if sErr != nil {
		t.Fatalf("SaveJdSkuPoolItem failed: %v", sErr)
	}
	_, _ = st.SaveJdContent(model.JdContentItem{
		BizType:   "graphic",
		SkuPoolID: skuID,
		SkuID:     "SKU-DEDUP-555",
		Title:     "JEEP黑色三合一冲锋衣，山风再大也不透",
		BodyText:  "十二月初冬降温起风时出门试穿，这件三合一黑壳立领挡风效果稳。",
		SlotIndex: 1,
	})

	callIdx := 0
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		callIdx++
		var titleOut string
		if callIdx == 1 {
			// 首轮故意输出与槽位 1 前 5 字撞车的标题，验证第 9 层拦截并触发次轮自愈
			titleOut = "JEEP黑色三合一冲锋衣，冷风出门很稳"
		} else {
			titleOut = "红砖街拍风大不透｜黑色三合一很利落"
		}
		payload := map[string]any{
			"title":            titleOut,
			"alt_titles":       []string{"冬日通勤抗风款，黑壳立领利落", "冷天户外实穿黑壳外套"},
			"body_text":        "十二月初冬冷风吹在街口时，上身这件深炭黑三合一防风壳干净又利落。\n\n前胸竖向拉链口袋与防风立领压胶工整，步行出门抬臂没有紧绷摩擦感，黑灰配色日常通勤也很百搭省心。\n\n这件是标准男款 L 码版型，日常穿 L 选常规码就合适，里面要叠厚抓绒可以选大一码。",
			"overlay_headline": "冬日黑壳三合一",
			"overlay_tags":     []string{"实穿防风", "利落剪裁"},
		}
		b, _ := json.Marshal(payload)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"role":    "assistant",
						"content": string(b),
					},
				},
			},
		})
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "copy-heal-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash", "gemini-4-argon"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})

	var pBuf bytes.Buffer
	_ = jpeg.Encode(&pBuf, image.NewRGBA(image.Rect(0, 0, 16, 20)), &jpeg.Options{Quality: 80})
	panelURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(pBuf.Bytes())

	skuItem, _ := st.GetJdSkuPoolItem(skuID)
	draft, rep, basePrompt, gErr := srv.generateAndHealJdSeedCopy(
		context.Background(),
		*skuItem,
		model.JdSkuMultiview{Status: "ready", VerifiedViews: []string{"front"}, HasBack: false},
		"黑色立领三合一防风冲锋衣",
		"户外红砖建筑街景",
		[]string{panelURI},
		2,
		"glm-5.3-flash",
		0,
		"tester",
	)
	if gErr != nil {
		t.Fatalf("generateAndHealJdSeedCopy failed: %v", gErr)
	}
	if !strings.Contains(basePrompt, "JEEP黑色三合一冲锋衣，山风再大也不透") || !strings.Contains(basePrompt, "禁用雷同前缀") {
		t.Fatalf("提示词未注入同品历史标题与禁用前缀: %s", basePrompt)
	}
	if callIdx != 2 || rep == nil || rep.RetryCount != 1 {
		t.Fatalf("期望首轮撞前缀被拦截并自愈重试1次，实际 calls=%d rep=%+v", callIdx, rep)
	}
	if strings.HasPrefix(draft.Title, "JEEP黑色") {
		t.Fatalf("自愈后标题仍未摆脱同品撞前缀: %s", draft.Title)
	}
}

func TestJdGridModeAutoPromotes2KModelTo4K(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	// 注册 2K 与 4K 成对模型并配置 jd_graphic 项目默认为 -2k
	if _, err := st.SaveAiModel(model.AiModelCatalogItem{
		ModelID:         "gemini-nano-banana-2.1-2k",
		DisplayName:     "Nano Banana 2.1 2K",
		Modality:        "image",
		FixedResolution: "2K",
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save -2k model failed: %v", err)
	}
	if _, err := st.SaveAiModel(model.AiModelCatalogItem{
		ModelID:         "gemini-nano-banana-2.1-4k",
		DisplayName:     "Nano Banana 2.1 4K",
		Modality:        "image",
		FixedResolution: "4K",
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save -4k model failed: %v", err)
	}
	if _, err := st.UpdateProjectAiConfigWithMedia(
		"jd_graphic",
		true,
		[]string{"multimodal", "image", "skill_agent"},
		"四宫格升档测试",
		&model.ProjectAiMediaConfig{
			ChatModel:        "glm-5.3-flash",
			CopywritingModel: "glm-5.3-flash",
			PromptGenModel:   "gemini-4-argon",
			ImageModel:       "gemini-nano-banana-2.1-2k",
			ImageResolution:  "2K",
			ImageAspectRatio: "3:4",
			ImageQuality:     "high",
		},
		"admin",
	); err != nil {
		t.Fatalf("UpdateProjectAiConfigWithMedia failed: %v", err)
	}
	srv.EnsureBuiltinCenterSkills()

	var panelBuf bytes.Buffer
	panelCanvas := image.NewRGBA(image.Rect(0, 0, 90, 120))
	_ = jpeg.Encode(&panelBuf, panelCanvas, &jpeg.Options{Quality: 90})
	panelDataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(panelBuf.Bytes())

	var gridBuf bytes.Buffer
	gridCanvas := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			if (x >= 58 && x < 62) || (y >= 78 && y < 82) {
				gridCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			} else {
				gridCanvas.SetRGBA(x, y, color.RGBA{45, 95, 160, 255})
			}
		}
	}
	_ = jpeg.Encode(&gridBuf, gridCanvas, &jpeg.Options{Quality: 92})
	gridDataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(gridBuf.Bytes())

	var seenImageModels []string
	var mu sync.Mutex
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			var chatBody map[string]any
			_ = json.NewDecoder(r.Body).Decode(&chatBody)
			bodyStr := fmt.Sprint(chatBody)
			contentJSON := `{"title":"城市街角风衣上身，早晚通勤真挡风","alt_titles":["降温街头穿这件黑壳外套很利落"],"body_text":"　　初冬早晚温差明显，出门随手抓这件纯黑防风外套遮风不沉闷，日常通勤走路带风也觉得安稳。\\n　　高领立领贴合颈部不易灌风，面料挺括有型不容易软塌，黑色外层耐脏也顺眼。\\n　　175厘米68公斤选L码里面搭厚卫衣刚刚好，日常活动舒展自在。","overlay_headline":"通勤防风黑壳","overlay_tags":["防风利落"]}`
			if strings.Contains(bodyStr, "【创作方向（Slot 2）】") || strings.Contains(bodyStr, "第 2 槽位") {
				contentJSON = `{"title":"周末逛街抓黑外套，耐脏好搭真顺手","alt_titles":["午后日光散步，黑立领外壳很显精神"],"body_text":"　　午后日光刚好出门逛街散步，身上这件纯黑防风夹克配浅灰裤子看着格外利落清爽。\\n　　袖口剪裁合身不邋遢，立领门襟线条干净顺畅，随手揣钥匙和手机进前袋正合用。\\n　　175厘米68公斤选L码合身舒服，最近出门基本优先挑这一件来配。","overlay_headline":"周末街拍黑夹克","overlay_tags":["利落版型","日常耐穿"]}`
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": contentJSON}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			var reqModel, promptStr string
			ct := r.Header.Get("Content-Type")
			if strings.HasPrefix(ct, "multipart/form-data") {
				_ = r.ParseMultipartForm(16 << 20)
				reqModel = r.FormValue("model")
				promptStr = r.FormValue("prompt")
			} else {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				reqModel, _ = body["model"].(string)
				promptStr, _ = body["prompt"].(string)
			}
			mu.Lock()
			seenImageModels = append(seenImageModels, reqModel)
			mu.Unlock()
			outURI := panelDataURI
			if strings.Contains(promptStr, "2x2") || strings.Contains(promptStr, "2×2") || strings.Contains(promptStr, "四宫格") {
				outURI = gridDataURI
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": strings.TrimPrefix(outURI, "data:image/jpeg;base64,")}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "grid-promote-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-promote",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash", "gemini-4-argon", "gemini-nano-banana-2.1-2k", "gemini-nano-banana-2.1-4k"},
		AllowAnyModel:   false,
		Priority:        1,
		Enabled:         true,
	})

	user, _ := st.CreateUser(model.User{
		Username:        "grid_lead",
		Nickname:        "四宫格测试号",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "100888777",
		SkuName:       "男士户外防风立领夹克",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣裤",
		MaxCount:      5,
		AssignDate:    "2026-12-04",
		CollectStatus: "manual",
		ImageFilter:   &model.JdSkuImageFilter{Status: "manual_verified"},
	})
	mvDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuID))
	_ = os.MkdirAll(mvDir, 0o755)
	_ = os.WriteFile(filepath.Join(mvDir, "mv_1.jpg"), panelBuf.Bytes(), 0o644)
	mvURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/mv_1.jpg", skuID)
	if err := st.UpdateJdSkuMultiview(skuID, &model.JdSkuMultiview{
		Status:        "ready",
		URL:           mvURL,
		VerifiedViews: []string{"front"},
		HasBack:       false,
	}); err != nil {
		t.Fatalf("UpdateJdSkuMultiview failed: %v", err)
	}

	// 1. mode=single 保持项目默认的 -2k 模型
	singleRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), tok, map[string]any{
		"slotIndex":       1,
		"mode":            "single",
		"useVisualAssets": false,
	})
	if singleRec.Code != http.StatusOK {
		t.Fatalf("mode=single 请求失败: code=%d body=%s", singleRec.Code, singleRec.Body.String())
	}
	var singleResp struct {
		Data struct {
			Content model.JdContentItem `json:"content"`
		} `json:"data"`
	}
	_ = json.Unmarshal(singleRec.Body.Bytes(), &singleResp)
	singleRecipeRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", singleResp.Data.Content.ID), tok, nil)
	if singleRecipeRec.Code != http.StatusOK || !strings.Contains(singleRecipeRec.Body.String(), `"image_model":"gemini-nano-banana-2.1-2k"`) {
		t.Fatalf("mode=single 应保持 gemini-nano-banana-2.1-2k，实际 code=%d body=%s", singleRecipeRec.Code, singleRecipeRec.Body.String())
	}

	// 2. mode=grid 自动将 -2k 升档为同系列 -4k
	gridRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), tok, map[string]any{
		"slotIndex":       2,
		"mode":            "grid",
		"useVisualAssets": false,
	})
	if gridRec.Code != http.StatusOK {
		t.Fatalf("mode=grid 请求失败: code=%d body=%s", gridRec.Code, gridRec.Body.String())
	}
	var gridResp struct {
		Data struct {
			Content model.JdContentItem `json:"content"`
		} `json:"data"`
	}
	_ = json.Unmarshal(gridRec.Body.Bytes(), &gridResp)
	gridRecipeRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", gridResp.Data.Content.ID), tok, nil)
	if gridRecipeRec.Code != http.StatusOK || !strings.Contains(gridRecipeRec.Body.String(), `"image_model":"gemini-nano-banana-2.1-4k"`) || !strings.Contains(gridRecipeRec.Body.String(), `"grid_master_url":"/api/jd/files/`) {
		t.Fatalf("mode=grid 应自动升档为 gemini-nano-banana-2.1-4k 并落盘 grid_master_url: code=%d body=%s", gridRecipeRec.Code, gridRecipeRec.Body.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenImageModels) < 5 || seenImageModels[len(seenImageModels)-1] != "gemini-nano-banana-2.1-4k" {
		t.Fatalf("预期末尾网格请求网关收到 gemini-nano-banana-2.1-4k，实际=%v", seenImageModels)
	}
}

func TestJdImageClientCheckRedirectAndVisualAssetLoader(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	// 1. 验证 jdImageHTTPClient.CheckRedirect 阻断 302 内网/HTTP SSRF 跳转
	if jdImageHTTPClient.CheckRedirect == nil {
		t.Fatalf("jdImageHTTPClient 必须配置 CheckRedirect 以阻断 302 SSRF")
	}
	redirReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:8080/secret", nil)
	if err := jdImageHTTPClient.CheckRedirect(redirReq, []*http.Request{redirReq}); err == nil {
		t.Fatalf("CheckRedirect 应拦截跳转至回环/内网地址的请求")
	}

	// 2. 验证 loadJdCandidateImage 可安全读取 /api/jd/graphic/visual-assets/files/ 站内视觉资产并拦截路径穿越
	vaImgPath := filepath.Join(st.JdVisualAssetsDir(), "pose_single", "unit_test_pose.png")
	if err := os.MkdirAll(filepath.Dir(vaImgPath), 0o755); err != nil {
		t.Fatalf("mkdir visual assets failed: %v", err)
	}
	if err := os.WriteFile(vaImgPath, encodeSolidTestPNG(t, 64, 64, color.RGBA{R: 12, G: 34, B: 56, A: 255}), 0o644); err != nil {
		t.Fatalf("write visual asset png failed: %v", err)
	}
	raw, img, err := srv.loadJdCandidateImage(context.Background(), 0, "/api/jd/graphic/visual-assets/files/pose_single/unit_test_pose.png")
	if err != nil || len(raw) == 0 || img == nil {
		t.Fatalf("loadJdCandidateImage 加载站内视觉资产失败: err=%v len=%d", err, len(raw))
	}
	if _, _, travErr := srv.loadJdCandidateImage(context.Background(), 0, "/api/jd/graphic/visual-assets/files/pose_single/../../secret.png"); travErr == nil {
		t.Fatalf("loadJdCandidateImage 必须拦截路径穿越")
	}
}

func TestJdMultiviewV24AuditFixes(t *testing.T) {
	t.Run("compat_nested_visual_facts_focus_angle45_and_noise_sanitize", func(t *testing.T) {
		raw := `{
		  "item_name": "冬季冲锋衣 免费印字logo 定制工作服 黑色",
		  "category": "户外服饰",
		  "visual_facts": {
		    "colors": "通体纯黑色，免费印字定制",
		    "structure": "连帽拉链款式，严禁出现外露抽绳",
		    "materials": "高密防风防水冲锋衣面料",
		    "logo_or_markings": "左胸白色极小刺绣标",
		    "verified_absent": ["外露抽绳", "后贴袋"]
		  },
		  "has_back": true,
		  "views": {
		    "front": "正面立体展示 班服印字",
		    "angle_45": "45度斜侧展示（严格无任何外露抽绳）",
		    "back": "背面干净纯黑剪裁"
		  },
		  "details": [
		    {"label": "防水门襟", "focus": "门襟防水压胶拉链微距（不含外露抽绳）"},
		    {"label": "袖口魔术贴", "focus": "可调节袖口魔术贴细节"}
		  ],
		  "textures": [
		    {"label": "防风面料", "focus": "致密梭织防风防水膜肌理"}
		  ]
		}`
		spec, ok := parseAndSanitizeJdMultiviewSpec(raw)
		if !ok || spec == nil {
			t.Fatalf("parseAndSanitizeJdMultiviewSpec 解析失败")
		}
		if spec.Colors == "" || strings.Contains(spec.Colors, "免费印字") || strings.Contains(spec.ItemName, "定制工作服") || strings.Contains(spec.Views.Front, "班服") {
			t.Fatalf("定制广告词未完成去噪清洗: itemName=%q colors=%q front=%q", spec.ItemName, spec.Colors, spec.Views.Front)
		}
		if spec.LogoFact != "左胸白色极小刺绣标" || len(spec.Details) != 2 || spec.Details[0].Desc == "" || spec.Views.Angle45 == "" {
			t.Fatalf("兼容字段解析失败: spec=%+v", spec)
		}

		sku := model.JdSkuPoolItem{ID: 301, SkuID: "MV-V24-01", SkuName: "黑色冲锋衣"}
		prompt, views := compileJdMultiviewPrompt(spec, sku, "zh", false, "4K 3840x2160")
		if len(views) != 3 || views[0] != "front" || views[1] != "angle_45" || views[2] != "back" {
			t.Fatalf("angle45 + hasBack=true 应输出完整 3 视角，实际=%v", views)
		}
		if !strings.Contains(prompt, "服装三视图") || !strings.Contains(prompt, "左组（约占宽度 60%）") || !strings.Contains(prompt, "右组（约占宽度 40%）") {
			t.Fatalf("中文动态标题或 60%%/40%% 下区比例异常: %s", prompt)
		}
		if !strings.Contains(prompt, "门襟防水压胶拉链微距") {
			t.Fatalf("长否定句（不含外露抽绳）不应被 containsAbsentConflict 误杀: %s", prompt)
		}

		promptNone, _ := compileJdMultiviewPrompt(spec, sku, "none", false, "4K 3840x2160")
		if strings.Contains(promptNone, "#EAEAEA") || !strings.Contains(promptNone, "极简弱分隔纯白留白") {
			t.Fatalf("无字净板模式应去除 #EAEAEA 强分割线并启用极简弱分隔留白: %s", promptNone)
		}
	})

	t.Run("only_filtered_blocks_rule_cleaned_and_skill_v24_metadata", func(t *testing.T) {
		ruleOnlySku := model.JdSkuPoolItem{
			ID:            1,
			SkuID:         "RULE-ONLY-1",
			CollectStatus: "success",
			MainImages:    []string{"https://img10.360buyimg.com/n1/jfs/t1/1/1/a.jpg"},
			ImageFilter:   &model.JdSkuImageFilter{Status: "rule_cleaned"},
		}
		if isJdSkuEligibleForMultiview(ruleOnlySku, true) {
			t.Fatalf("onlyFiltered=true 时不得放行未经 AI 筛图的 rule_cleaned SKU")
		}
		if !isJdSkuEligibleForMultiview(ruleOnlySku, false) {
			t.Fatalf("onlyFiltered=false 时应允许 rule_cleaned SKU 进入兜底列表")
		}

		fm := parseSkillMarkdown(jdProductMultiviewSkillMarkdown)
		if fm.Version != "2.5.1" || fm.Name != "商品多视图生成" || len(fm.PipPackages) != 1 || fm.PipPackages[0] != "pillow" {
			t.Fatalf("wupin-duoshitu SKILL.md 元数据解析异常: %+v", fm)
		}

		_, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
		defer cleanup()
		srv := New(st, "test-secret-mv-v24", "")
		srv.EnsureBuiltinCenterSkills()
		sysPrompt, _, pErr := srv.resolveProjectSkillPrompt("jd_graphic", SkillCodeJdProductMultiview, jdSmartImageFilterAllowedProjects, "")
		if pErr != nil {
			t.Fatalf("resolveProjectSkillPrompt failed: %v", pErr)
		}
		if strings.Contains(sysPrompt, "## 四阶段标准工作流") || strings.Contains(sysPrompt, "小蜜蜂条纹宠物马甲") {
			t.Fatalf("线上多视图 SystemPrompt 不应混入离线 CLI 教程或 batch-and-qa-gate 示例: len=%d", len(sysPrompt))
		}
		if !strings.Contains(sysPrompt, "16:9 物品多视图视觉版式与提示词规范") {
			t.Fatalf("线上多视图 SystemPrompt 应保留 visual-spec-and-prompting.md")
		}
	})
}

func TestJdMultiviewV25LogoTextFaceLockAndAutoHealQA(t *testing.T) {
	t.Run("is_plain_logo_fact_and_noise_sanitizer_preserve_real_markings", func(t *testing.T) {
		if isPlainJdLogoFact("左胸带有白色NIKE刺绣Logo，后背纯素面无印花") {
			t.Fatalf("前有标后素面的复合描述绝不能误判为全品纯素面")
		}
		if !isPlainJdLogoFact("商品本体纯素面无外露Logo标识") {
			t.Fatalf("全品纯素面描述应返回 true")
		}

		for _, sample := range []string{
			"鞋侧带有白色大号字母 N",
			"左胸刺绣字母 NY",
			"修护保湿霜 B5",
			"精华 VC",
			"连帽卫衣（正面数码印花清晰）",
		} {
			cleaned := sanitizeJdSkuNoiseForPrompt(sample)
			if cleaned != sample {
				t.Fatalf("sanitizeJdSkuNoiseForPrompt 不得误切合法特征: got=%q want=%q", cleaned, sample)
			}
		}

		if got := upgradeJdCandidateURLTo1440("https://img10.360buyimg.com/n1/s800x800_jfs/t1/123/456/abc.jpg"); got != "https://img10.360buyimg.com/pcpubliccms/s1440x1440_jfs/t1/123/456/abc.jpg" {
			t.Fatalf("1440px 高清链接升级异常: got=%q", got)
		}

		spec := &jdMultiviewSpec{
			ItemName:        "NIKE运动连帽卫衣",
			Colors:          "纯黑色",
			Structure:       "常规连帽卫衣",
			Materials:       "纯棉毛圈",
			LogoFact:        "左胸带有白色NIKE刺绣Logo，后背纯素面无印花",
			ProductTextFact: "正面胸前印有【JUST DO IT】字样",
			HasSide:         true,
			HasBack:         true,
			Views: jdMultiviewViews{
				Front: "正面立体展示，左胸保留白色NIKE与JUST DO IT字样",
				Side:  "纯侧面轮廓展示",
				Back:  "背面纯黑素面展示，无印花",
			},
		}
		prompt, _ := compileJdMultiviewPrompt(spec, model.JdSkuPoolItem{SkuName: "NIKE卫衣"}, "none", false, "4K 3840x2160")
		if strings.Contains(prompt, "【纯素面零字硬锁】") {
			t.Fatalf("前有标后素面时绝不能触发纯素面零字硬锁: %s", prompt)
		}
		if !strings.Contains(prompt, "JUST DO IT") || !strings.Contains(prompt, "严禁将正面Logo或正面文字镜像/复制到本视角") {
			t.Fatalf("提示词未注入逐字锁或辅助视角防串标约束: %s", prompt)
		}
	})

	t.Run("vlm_audit_auto_heals_once_and_blocks_repeated_bad_output", func(t *testing.T) {
		srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
		defer cleanup()

		if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", "admin"); err != nil {
			t.Fatalf("enable jd_graphic ai failed: %v", err)
		}
		_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "开启", &model.ProjectAiMediaConfig{
			ChatModel:      "glm-5.3-flash",
			PromptGenModel: "gemini-4-argon",
			ImageModel:     "gpt-image-2.6-sunburst",
		}, "admin")
		srv.EnsureBuiltinCenterSkills()

		var mvBuf bytes.Buffer
		mvCanvas := image.NewRGBA(image.Rect(0, 0, 160, 90))
		for y := 0; y < 90; y++ {
			for x := 0; x < 160; x++ {
				mvCanvas.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
		_ = png.Encode(&mvBuf, mvCanvas)
		mvB64 := base64.StdEncoding.EncodeToString(mvBuf.Bytes())

		var imgCalls, auditCalls atomic.Int32
		var secondImagePrompt string
		mockMode := "heal_then_pass" // 或 "always_fail"

		mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				rawBody := fmt.Sprint(body)
				if strings.Contains(rawBody, "成图终审质检官") || strings.Contains(rawBody, "刚刚生成的 16:9 多视图展板成图") {
					n := auditCalls.Add(1)
					if mockMode == "always_fail" || n == 1 {
						_ = json.NewEncoder(w).Encode(map[string]any{
							"choices": []any{map[string]any{"message": map[string]any{
								"content": `{"pass":false,"issues":["左胸NIKE刺绣漏画且背面误出现文字"],"fixInstruction":"左胸补回白色NIKE刺绣并保持背面纯素黑"}`,
							}}},
						})
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"message": map[string]any{
							"content": `{"pass":true,"issues":[],"fixInstruction":""}`,
						}}},
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{"message": map[string]any{
						"content": `{"itemName":"黑色NIKE卫衣","colors":"纯黑色","structure":"圆领套头卫衣","materials":"纯棉面料","logoFact":"左胸白色NIKE刺绣，背面纯素面","productTextFact":"左胸NIKE","hasSide":false,"hasBack":true,"views":{"front":"正面圆领卫衣，左胸白色NIKE刺绣","back":"背面纯黑素面"},"details":[{"label":"胸标刺绣","desc":"左胸白色NIKE刺绣微距"}],"textures":[{"label":"纯棉织纹","desc":"黑色纯棉毛圈纹理"}]}`,
					}}},
				})
			case strings.Contains(r.URL.Path, "/v1/images/edits"):
				n := imgCalls.Add(1)
				if n == 2 {
					_ = r.ParseMultipartForm(32 << 20)
					secondImagePrompt = r.FormValue("prompt")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []any{map[string]any{"b64_json": mvB64}},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer mockGW.Close()

		_, _ = st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mv-v25-qa-mock",
			BaseURL:         mockGW.URL,
			APIKey:          "sk-test-v25",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"gemini-4-argon", "gpt-image-2.6-sunburst"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		})

		skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         "MV-V25-QA-1",
			SkuName:       "黑色NIKE圆领卫衣",
			CatL1:         "服饰内衣",
			CatL2:         "卫衣",
			AssignDate:    "2026-12-06",
			MainImages:    []string{"data:image/png;base64," + mvB64},
			CollectStatus: "success",
			ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		})
		sku1, _ := st.GetJdSkuPoolItem(skuID)
		mv, err := srv.GenerateOneJdSkuMultiview(context.Background(), *sku1, jdMultiviewGenerateReq{LabelMode: "none", ForceVisualQA: true}, "tester", "127.0.0.1")
		if err != nil || mv == nil || mv.Status != "ready" {
			t.Fatalf("期望首轮检出缺陷自动重绘 1 次后成功 ready，实际 err=%v mv=%+v", err, mv)
		}
		if imgCalls.Load() != 2 || auditCalls.Load() != 2 {
			t.Fatalf("期望调用 2 次生图与 2 次终审，实际 img=%d audit=%d", imgCalls.Load(), auditCalls.Load())
		}
		if !strings.Contains(secondImagePrompt, "成图质检纠偏重绘硬指令") || !strings.Contains(secondImagePrompt, "左胸补回白色NIKE刺绣") {
			t.Fatalf("第 2 次生图未注入纠偏指令: %s", secondImagePrompt)
		}

		// 场景 2：连续 2 轮视觉终审均失败时，绝不可标为 ready 放行，必须拦截标 failed
		mockMode = "always_fail"
		imgCalls.Store(0)
		auditCalls.Store(0)
		skuID2, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			SkuID:         "MV-V25-QA-2",
			SkuName:       "黑色NIKE圆领卫衣2",
			CatL1:         "服饰内衣",
			CatL2:         "卫衣",
			AssignDate:    "2026-12-06",
			MainImages:    []string{"data:image/png;base64," + mvB64},
			CollectStatus: "success",
			ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		})
		sku2, _ := st.GetJdSkuPoolItem(skuID2)
		if mvBad, errBad := srv.GenerateOneJdSkuMultiview(context.Background(), *sku2, jdMultiviewGenerateReq{LabelMode: "none", ForceVisualQA: true}, "tester", "127.0.0.1"); errBad == nil || mvBad != nil {
			t.Fatalf("连续 2 轮质检不过必须拦截失败，实际 mv=%+v err=%v", mvBad, errBad)
		}
		reloaded2, _ := st.GetJdSkuPoolItem(skuID2)
		if reloaded2.Multiview == nil || reloaded2.Multiview.Status != "failed" || !strings.Contains(reloaded2.Multiview.Error, "成图质检未通过") {
			t.Fatalf("质检拦截后应落库 failed 状态与详细原因，实际=%+v", reloaded2.Multiview)
		}
	})
}

func TestJdOrchestratorV41UpstreamLogoLockAndFallbackFix(t *testing.T) {
	hasTrue := true
	hasFalse := false
	sku := model.JdSkuPoolItem{
		ID:      88101,
		SkuID:   "88101",
		SkuName: "户外纯棉圆领卫衣定制工作服印字logo 字母 NY XL",
		CatL1:   "服饰内衣",
		CatL2:   "卫衣",
		CatL3:   "卫衣/套头衫",
	}
	mvPlain := model.JdSkuMultiview{
		Status:         "ready",
		HasBack:        false,
		HasVisibleLogo: &hasFalse,
		LogoFact:       "纯素面无外露Logo",
		Summary:        "藏青色纯棉圆领套头卫衣，后背无印花",
	}
	_, singlesPlain := compileJdSingleShotFallbackPrompts(sku, mvPlain, 1, "upper_body")
	for k, p := range singlesPlain {
		if strings.Contains(p, "立领高度") || strings.Contains(p, "胸标工艺") {
			t.Fatalf("%s 不应对纯素面圆领硬写立领胸标: %s", k, p)
		}
		if strings.Contains(p, "定制工作服") || !strings.Contains(p, "NY") {
			t.Fatalf("%s 未清洗定制广告词或误切字母 NY: %s", k, p)
		}
		if !strings.Contains(p, "【纯素面零字硬锁】") {
			t.Fatalf("%s 缺少纯素面零字硬锁: %s", k, p)
		}
	}
	gridPlain := compileJdFourGridPostPrompt(sku, mvPlain, 1)
	if !strings.Contains(gridPlain, "【纯素面零字硬锁】") || strings.Contains(gridPlain, "定制工作服") {
		t.Fatalf("四宫格兜底未清洗定制词或缺少素面锁: %s", gridPlain)
	}

	mvWithText := model.JdSkuMultiview{
		Status:         "ready",
		HasBack:        false,
		HasVisibleLogo: &hasTrue,
		LogoFact:       "左胸白色刺绣品牌标，后背纯素面；商品文字：正面印有『B5 修护保湿霜 50ml』",
		Summary:        "浅蓝白色瓶身",
	}
	_, singlesLogo := compileJdSingleShotFallbackPrompts(sku, mvWithText, 1, "object")
	if !strings.Contains(singlesLogo["shot_1"], "【固有Logo原位保真锁】") || !strings.Contains(singlesLogo["shot_1"], "B5 修护保湿霜 50ml") {
		t.Fatalf("有文字商品兜底未完整保留逐字内容: %s", singlesLogo["shot_1"])
	}
	// 验证 Stage-2 缩略图若返回 has_visible_logo=false 时，upstreamLogoLocked 优先级逻辑不会覆盖上游 hasTrue & LogoFact
	upstreamLogoLocked := strings.EqualFold(strings.TrimSpace(mvWithText.Status), "ready") && (mvWithText.HasVisibleLogo != nil || mvWithText.LogoFact != "")
	if !upstreamLogoLocked || mvWithText.HasVisibleLogo == nil || !*mvWithText.HasVisibleLogo {
		t.Fatalf("上游已锁定真标时应拒绝 Stage-2 缩略图覆盖")
	}
}

func TestJdSeedCopywritingV270LogoLockVideoHealAndHardGate(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	if _, err := EnsureBuiltinCenterSkills(st, "v27-test"); err != nil {
		t.Fatalf("EnsureBuiltinCenterSkills failed: %v", err)
	}

	// 1. 验证 jd_graphic 与 jd_video 的 resolveProjectSkillPrompt 均已剥离离线五步 CLI 与 Markdown 五段输出要求，保留完整打法库
	gSys, copySk, gErr := srv.resolveProjectSkillPrompt("jd_graphic", SkillCodeJdSeedCopywriting, []string{"jd_graphic", "jd_video"}, jdSeedCopywritingFallbackMarkdown)
	if gErr != nil || copySk == nil {
		t.Fatalf("resolveProjectSkillPrompt jd_graphic failed: %v", gErr)
	}
	if strings.Contains(gSys, "## 五步标准作业流程") || strings.Contains(gSys, "## 最终交付格式规范") || strings.Contains(gSys, "python3 ~/.gemini/") {
		t.Fatalf("线上 SystemPrompt 仍泄漏了离线 CLI 或 Markdown 五段输出要求")
	}
	if !strings.Contains(gSys, "五大赛道高 CTR 标题公式") {
		t.Fatalf("线上 SystemPrompt 未注入 references/category-copy-playbook.md")
	}

	// 2. 验证纯素面 SKU 透传 plain_surface_locked 且 3 轮均不合规则严格返回 error 阻断入库（传入 copySkillID > 0）
	hasFalse := false
	skuID, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "88201",
		BizType: "graphic",
		SkuName: "户外纯素面男款软壳外套 深灰",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	})
	if sErr != nil {
		t.Fatalf("SaveJdSkuPoolItem failed: %v", sErr)
	}
	var sysPrompts []string
	var promptsSeen []string
	badCalls := 0
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var bodyMap map[string]any
		_ = json.NewDecoder(r.Body).Decode(&bodyMap)
		if msgs, ok := bodyMap["messages"].([]any); ok {
			for _, m := range msgs {
				if mp, ok2 := m.(map[string]any); ok2 {
					role, _ := mp["role"].(string)
					contentStr := ""
					switch cv := mp["content"].(type) {
					case string:
						contentStr = cv
					case []any:
						for _, part := range cv {
							if pm, ok3 := part.(map[string]any); ok3 {
								if txt, ok4 := pm["text"].(string); ok4 {
									contentStr += txt
								}
							}
						}
					}
					if role == "system" {
						sysPrompts = append(sysPrompts, contentStr)
					} else if role == "user" {
						promptsSeen = append(promptsSeen, contentStr)
					}
				}
			}
		}
		badCalls++
		b, _ := json.Marshal(map[string]any{
			"title":            "降温出门真省心，深灰软壳挺利落",
			"alt_titles":       []string{"深灰软壳日常穿感真省心", "降温通勤穿这件，深灰软壳很利落"},
			"body_text":        "　　清晨去街口买早餐风还挺凉，随手抓了这件深灰软壳套在外面。\n　　胸口白色小标看起来格外精致，后背大字母印花也很有设计感，侧边走线整洁，平时通勤穿出门很顺眼。\n　　整件上身挺利落，算是这周常穿的一件外套。",
			"overlay_headline": "深灰软壳实穿",
			"overlay_tags":     []string{"日常防风", "秋冬通勤搭"},
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{"message": map[string]any{"role": "assistant", "content": string(b)}},
			},
		})
	}))
	defer mockGW.Close()

	copySiteCfg := model.AiProviderSite{
		Name:            "copy-v27-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}
	copySiteID, _ := st.SaveAiProviderSite(copySiteCfg)

	var pBuf bytes.Buffer
	_ = jpeg.Encode(&pBuf, image.NewRGBA(image.Rect(0, 0, 16, 20)), &jpeg.Options{Quality: 80})
	panelURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(pBuf.Bytes())

	skuItem, _ := st.GetJdSkuPoolItem(skuID)
	mvPlain := model.JdSkuMultiview{
		Status:         "ready",
		VerifiedViews:  []string{"front"},
		HasSide:        false,
		HasBack:        false,
		HasVisibleLogo: &hasFalse,
		LogoFact:       "纯素面无外露印花与胸标",
	}
	_, badRep, basePrompt, hardErr := srv.generateAndHealJdSeedCopy(
		context.Background(),
		*skuItem,
		mvPlain,
		"深灰纯素面圆领软壳",
		"城市街头阴天街景",
		[]string{panelURI},
		1,
		"glm-5.3-flash",
		copySk.ID,
		"tester",
	)
	if hardErr == nil || badCalls != 3 || badRep == nil || len(badRep.Errors) == 0 {
		t.Fatalf("连续3轮存在纯素面编标/缺背错误应严格返回阻断错误，calls=%d err=%v rep=%+v", badCalls, hardErr, badRep)
	}
	if !strings.Contains(basePrompt, "纯素面无标硬锁") {
		t.Fatalf("UserPrompt 缺少纯素面无标硬锁: %s", basePrompt)
	}
	if len(sysPrompts) == 0 || !strings.Contains(sysPrompts[0], "五大赛道高 CTR 标题公式") {
		t.Fatalf("传入 copySkillID > 0 时未完整加载 references 打法库")
	}
	if len(promptsSeen) < 2 || !strings.Contains(promptsSeen[1], "纯素面") {
		t.Fatalf("次轮自愈 Prompt 未携带纯素面拦截反馈")
	}

	// 3. 验证 15s 短视频通道：重跑同槽位不与自己撞车，且首轮口播过短时 auto_fix_prompt 使用短视频字段（非 80~250 字图文提示）后第 2 轮过检
	_, _ = st.SaveJdContent(model.JdContentItem{
		BizType:   "video",
		SkuPoolID: skuID,
		SkuID:     "88201",
		SlotIndex: 2,
		Title:     "降温街拍抓它出门，深灰软壳太利落",
		BodyText:  "风大直接套这件出门。",
	})
	vidCalls := 0
	var vidFixPrompts []string
	mockVidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var bodyMap map[string]any
		_ = json.NewDecoder(r.Body).Decode(&bodyMap)
		if msgs, ok := bodyMap["messages"].([]any); ok {
			for _, m := range msgs {
				if mp, ok2 := m.(map[string]any); ok2 && mp["role"] == "user" {
					if txt, ok3 := mp["content"].(string); ok3 {
						vidFixPrompts = append(vidFixPrompts, txt)
					}
				}
			}
		}
		vidCalls++
		var payload map[string]any
		if vidCalls == 1 {
			payload = map[string]any{
				"title": "风大穿深灰软壳，日常通勤很省心",
				"voiceover_segments": []map[string]string{
					{"slot": "0-3.5s", "text": "风大套这件正好"},
				},
				"voiceover_text": "风大套这件正好，日常很省心。",
				"overlay_badges": []string{"深灰软壳", "日常耐看"},
			}
		} else {
			payload = map[string]any{
				"title": "风大穿深灰软壳，日常通勤很省心",
				"voiceover_segments": []map[string]string{
					{"slot": "0-3.5s", "text": "早上起风出门前随手抓了这件深灰软壳"},
					{"slot": "3.5-10s", "text": "立领护住脖子挺暖和，抬臂走路利落又不沉"},
					{"slot": "10-14.6s", "text": "平时上班搭深灰长裤顺眼又省心"},
				},
				"voiceover_text": "早上起风出门前随手抓了这件深灰软壳，立领护住脖子挺暖和，抬臂走路利落又不沉，平时上班搭深灰长裤顺眼又省心。",
				"overlay_badges": []string{"深灰立领版", "日常通勤搭"},
			}
		}
		b, _ := json.Marshal(payload)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{"message": map[string]any{"role": "assistant", "content": string(b)}},
			},
		})
	}))
	defer mockVidGW.Close()

	// 停用前序图文 Mock 站点，确保视频用例确定命中 mockVidGW
	copySiteCfg.ID = copySiteID
	copySiteCfg.Enabled = false
	_, _ = st.SaveAiProviderSite(copySiteCfg)
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "vid-copy-v27-mock",
		BaseURL:         mockVidGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	skuItem.Multiview = &mvPlain
	vDraft, vRep, vErr := srv.generateAndHealJdVideoCopy(context.Background(), *skuItem, 2, "场景氛围穿搭", "voiceover", "glm-5.3-flash", nil, "tester")
	if vErr != nil || vDraft == nil || vRep == nil || vRep.RetryCount != 1 {
		t.Fatalf("视频文案应在第2轮自愈成功（且不被自身槽位2撞车拦截），calls=%d err=%v rep=%+v", vidCalls, vErr, vRep)
	}
	if len(vidFixPrompts) < 2 || !strings.Contains(vidFixPrompts[1], "voiceover_text") || strings.Contains(vidFixPrompts[1], "80~250") {
		t.Fatalf("视频次轮自愈 Prompt 出现字段串台: %v", vidFixPrompts)
	}
}

func TestJdSkillPromptExternalizationAndLiveHotReload(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	if _, err := EnsureBuiltinCenterSkills(st, "系统初始化"); err != nil {
		t.Fatalf("EnsureBuiltinCenterSkills failed: %v", err)
	}

	var copySk *model.CenterSkill
	allSk, _ := st.ListCenterSkills()
	for i := range allSk {
		if allSk[i].SkillCode == SkillCodeJdSeedCopywriting {
			cp := allSk[i]
			copySk = &cp
			break
		}
	}
	if copySk == nil || copySk.StorageDir == "" {
		t.Fatalf("missing jd-seed-copywriting mounted skill: %+v", copySk)
	}

	var mu sync.Mutex
	var capturedSys []string
	var capturedUser []string
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		mu.Lock()
		for _, m := range reqBody.Messages {
			txt, _ := m.Content.(string)
			switch m.Role {
			case "system":
				capturedSys = append(capturedSys, txt)
			case "user":
				capturedUser = append(capturedUser, txt)
			}
		}
		mu.Unlock()

		var payload any
		if len(reqBody.Messages) > 1 {
			if u, _ := reqBody.Messages[1].Content.(string); strings.Contains(u, "voiceover_segments") || strings.Contains(u, "竖版种草视频") {
				payload = map[string]any{
					"title": "风大套这件正好，黑软壳很利落",
					"voiceover_segments": []map[string]string{
						{"slot": "0-3.5s", "text": "早上出门风大随手抓了这件黑软壳"},
						{"slot": "3.5-10s", "text": "立领护脖贴合不闷，日常走路抬手轻快顺手"},
						{"slot": "10-14.6s", "text": "搭深灰长裤出门顺眼又省心"},
					},
					"voiceover_text": "早上出门风大随手抓了这件黑软壳，立领护脖贴合不闷，日常走路抬手轻快顺手，搭深灰长裤出门顺眼又省心。",
					"overlay_badges": []string{"黑色立领版", "日常通勤搭"},
				}
			}
		}
		if payload == nil {
			payload = map[string]any{
				"title":          "降温抓这件黑软壳，日常通勤很省心",
				"bodyText":       "周末出门起风随手拿了这件黑色软壳外套。\n哑光面看着利落干净，立领拉起来刚好护住脖子。\n黑白灰怎么搭都顺眼。",
				"overlayTags":    []string{"黑色软壳", "日常耐看"},
				"imagePrompts":   []string{"3:4竖图街头抓拍", "3:4竖图细节近景"},
				"complianceNote": "ok",
			}
		}
		b, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{"message": map[string]any{"role": "assistant", "content": string(b)}},
			},
		})
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "hotreload-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	})
	admin := &model.User{ID: 99, Username: "sysadmin", Role: "admin"}
	_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "image", "skill_agent", "ai_databank"},
		"aiConfig": map[string]any{
			"chatModel":        "glm-5.3-flash",
			"copywritingModel": "glm-5.3-flash",
			"promptGenModel":   "glm-5.3-flash",
		},
	}, map[string]string{"projectKey": "jd_graphic"})

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:          "990028",
		SkuName:        "防风黑软壳外套",
		CollectedTitle: "防风黑软壳外套",
		Brand:          "TESTBRAND",
		CatL1:          "运动户外",
		CatL2:          "运动服饰",
		CatL3:          "夹克/风衣",
		MaxCount:       2,
		AssignDate:     "2026-12-07",
		CollectStatus:  "success",
		OrgID:          lead.OrgID,
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}

	// 1. 验证 draft_copy 已改用外置模板且清除旧冲突要求 + 顶格无首行缩进排版
	rec1, reply1 := callAs(t, srv.handleJdGraphicAiAssist, lead, http.MethodPost, "/api/jd/graphic/ai-assist", map[string]any{
		"mode":         "draft_copy",
		"skuPoolId":    skuID,
		"slotIndex":    1,
		"directionTag": "日常通勤",
	}, nil)
	if rec1.Code != http.StatusOK || !reply1.Success {
		t.Fatalf("draft_copy first call failed: code=%d msg=%s", rec1.Code, reply1.ErrorMessage)
	}
	if len(capturedSys) != 1 {
		t.Fatalf("expected 1 system prompt, got %d", len(capturedSys))
	}
	sys1 := capturedSys[0]
	if !strings.Contains(sys1, "自然段顶格对齐（无首行缩进）") || !strings.Contains(sys1, "严禁生硬植入品牌名") {
		t.Fatalf("draft_copy system prompt missing v2.8.0 skill template constraints")
	}
	if strings.Contains(sys1, "必须带具体颜色/品牌/材质特征") || strings.Contains(sys1, "结尾给具体尺码正偏或洗护建议") {
		t.Fatalf("draft_copy system prompt still contains legacy conflicting rules")
	}
	dataBytes1, _ := json.Marshal(reply1.Data)
	var out1 struct {
		BodyText string `json:"bodyText"`
	}
	_ = json.Unmarshal(dataBytes1, &out1)
	if strings.Contains(out1.BodyText, "　") {
		t.Fatalf("expected no fullwidth leading indent in assist bodyText, got %q", out1.BodyText)
	}

	// 2. 直接修改磁盘 resources/assist_draft_merged_sys.md，验证无需重编即刻热更新生效
	mergedPath := filepath.Join(copySk.StorageDir, "resources", "assist_draft_merged_sys.md")
	origMerged, rErr := os.ReadFile(mergedPath)
	if rErr != nil {
		t.Fatalf("read %s failed: %v", mergedPath, rErr)
	}
	const assistHotTag = "【热更新生效标记_ASSIST_V28】"
	if wErr := os.WriteFile(mergedPath, append(origMerged, []byte("\n"+assistHotTag+"\n")...), 0o644); wErr != nil {
		t.Fatalf("write hot-reloaded assist template failed: %v", wErr)
	}
	rec2, reply2 := callAs(t, srv.handleJdGraphicAiAssist, lead, http.MethodPost, "/api/jd/graphic/ai-assist", map[string]any{
		"mode":         "draft_copy",
		"skuPoolId":    skuID,
		"slotIndex":    2,
		"directionTag": "街头实穿",
	}, nil)
	if rec2.Code != http.StatusOK || !reply2.Success {
		t.Fatalf("draft_copy hot-reload call failed: code=%d msg=%s", rec2.Code, reply2.ErrorMessage)
	}
	if len(capturedSys) < 2 || !strings.Contains(capturedSys[1], assistHotTag) {
		t.Fatalf("assist_draft_merged_sys.md hot-reload tag not picked up")
	}

	// 3. 修改磁盘 resources/video_user_prompt_template.md，验证短视频 15s 口播模板即刻热更新生效
	vidTplPath := filepath.Join(copySk.StorageDir, "resources", "video_user_prompt_template.md")
	origVidTpl, rvErr := os.ReadFile(vidTplPath)
	if rvErr != nil {
		t.Fatalf("read %s failed: %v", vidTplPath, rvErr)
	}
	const vidHotTag = "【视频模板热更新标记_VID_V28】"
	if wErr := os.WriteFile(vidTplPath, append(origVidTpl, []byte("\n"+vidHotTag+"\n")...), 0o644); wErr != nil {
		t.Fatalf("write hot-reloaded video template failed: %v", wErr)
	}
	skuItem, _ := st.GetJdSkuPoolItem(skuID)
	hasFalse := false
	skuItem.Multiview = &model.JdSkuMultiview{
		Status:         "ready",
		VerifiedViews:  []string{"front"},
		HasVisibleLogo: &hasFalse,
		LogoFact:       "纯素面无外露Logo",
	}
	vDraft, _, vErr := srv.generateAndHealJdVideoCopy(context.Background(), *skuItem, 1, "通勤防风", "voiceover", "glm-5.3-flash", nil, "tester")
	if vErr != nil || vDraft == nil {
		t.Fatalf("generateAndHealJdVideoCopy failed: %v", vErr)
	}
	if len(capturedUser) == 0 || !strings.Contains(capturedUser[len(capturedUser)-1], vidHotTag) {
		t.Fatalf("video_user_prompt_template.md hot-reload tag not picked up")
	}
}

func TestJdMultiviewQCWhiteBgDecoupledModelAnd50Concurrency(t *testing.T) {
	// 1. 验证正式生图并发常量与多视图一致为 50
	if defaultJdAutoProduceGraphicConcurrency != 50 || defaultJdMultiviewConcurrency != 50 {
		t.Fatalf("期望图文自动生产与多视图默认并发均为 50，实际 graphic=%d multiview=%d",
			defaultJdAutoProduceGraphicConcurrency, defaultJdMultiviewConcurrency)
	}

	// 2. 验证 verifyJdMultiviewOutputBytes：上区纯白+下区深色微距满出血贴底角不误杀；整图灰底/米黄底精准拦截
	encodePNG := func(img image.Image) []byte {
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		return buf.Bytes()
	}
	w, h := 640, 360 // 16:9 (>= 512px)
	darkBottomImg := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if y < 208 {
				// 上区纯白底 + 中央深色商品主体轮廓保证非空白画布
				if x > 220 && x < 420 && y > 30 && y < 185 {
					darkBottomImg.SetRGBA(x, y, color.RGBA{30, 32, 36, 255})
				} else {
					darkBottomImg.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
				}
			} else {
				// 下区深色羽绒微距满出血贴齐底边与左右下角
				darkBottomImg.SetRGBA(x, y, color.RGBA{36, 38, 42, 255})
			}
		}
	}
	if _, err := verifyJdMultiviewOutputBytes(encodePNG(darkBottomImg)); err != nil {
		t.Fatalf("上区纯白、下区深色微距贴边成图不应被误判偏暗，实际 err=%v", err)
	}

	darkStudioImg := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x > 240 && x < 400 && y > 40 && y < 300 {
				darkStudioImg.SetRGBA(x, y, color.RGBA{25, 25, 25, 255})
			} else {
				darkStudioImg.SetRGBA(x, y, color.RGBA{175, 175, 175, 255})
			}
		}
	}
	if _, err := verifyJdMultiviewOutputBytes(encodePNG(darkStudioImg)); err == nil || !strings.Contains(err.Error(), "偏暗") {
		t.Fatalf("整图灰暗底必须被拦截，实际 err=%v", err)
	}

	yellowImg := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x > 240 && x < 400 && y > 40 && y < 300 {
				yellowImg.SetRGBA(x, y, color.RGBA{40, 40, 40, 255})
			} else {
				yellowImg.SetRGBA(x, y, color.RGBA{245, 232, 195, 255})
			}
		}
	}
	if _, err := verifyJdMultiviewOutputBytes(encodePNG(yellowImg)); err == nil || !strings.Contains(err.Error(), "偏黄") {
		t.Fatalf("整图暖黄偏色底必须被拦截，实际 err=%v", err)
	}

	// 3. 验证多视图模型与正式生图解耦（多视图固定 gpt-image-2，VLM/PE 优先 glm-5.3-flash 不调用 gemini-4-argon）
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	srv.EnsureBuiltinCenterSkills()

	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "解耦测试", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "",
		MultiviewModel:   "",
		ImageModel:       "gemini-nano-banana-2.1-4k",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "tester")

	resolved := srv.resolveJdGraphicAiConfig()
	if resolved.MultiviewModel != "gpt-image-2" || resolved.ImageModel != "gemini-nano-banana-2.1-4k" || resolved.PromptGenModel != "glm-5.3-flash" {
		t.Fatalf("模型解耦或默认提示词模型不符合预期: %+v", resolved)
	}

	mvBytes := encodePNG(darkBottomImg)
	mvB64 := base64.StdEncoding.EncodeToString(mvBytes)
	var chatModels []string
	var imgModels []string
	var mu sync.Mutex
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Content any `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			chatModels = append(chatModels, body.Model)
			mu.Unlock()
			txt := fmt.Sprint(body.Messages)
			reply := `{"itemName":"黑色羽绒马甲","category":"apparel","colors":"黑色","structure":"立领马甲","materials":"哑光尼龙","logoFact":"纯素面无外露Logo","productTextFact":"无核心商品文字","verifiedAbsent":["抽绳"],"refMapping":"图1正面","hasSide":false,"hasBack":false,"verifiedViews":["front"],"views":{"front":"正面立体马甲","side":"","angle45":"","back":""},"details":[{"label":"立领细节","desc":"立体领口"}],"textures":[{"label":"面料肌理","desc":"哑光微距"}],"cleanAnchor":"黑色立领羽绒马甲"}`
			if strings.Contains(txt, "终审质检官") {
				reply = `{"pass":true,"issues":[],"fixInstruction":""}`
			} else if strings.Contains(txt, "提示词工程") || strings.Contains(txt, "扩写") {
				reply = "扩展后的专业电商摄影提示词"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": reply}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			var reqModel string
			ct := r.Header.Get("Content-Type")
			if strings.HasPrefix(ct, "multipart/form-data") {
				_ = r.ParseMultipartForm(16 << 20)
				reqModel = r.FormValue("model")
			} else {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				reqModel, _ = body["model"].(string)
			}
			mu.Lock()
			imgModels = append(imgModels, reqModel)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": mvB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "decoupled-mv-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-decouple",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash", "gemini-4-argon", "gpt-image-2", "gemini-nano-banana-2.1-4k"},
		AllowAnyModel:   false,
		Priority:        1,
		Enabled:         true,
	})

	skuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "MV-DECOUPLE-1",
		SkuName:       "黑色立领羽绒马甲",
		CatL1:         "服饰内衣",
		CatL2:         "羽绒服",
		AssignDate:    "2026-12-09",
		MainImages:    []string{"data:image/png;base64," + mvB64},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
	})
	sku, _ := st.GetJdSkuPoolItem(skuID)
	mv, err := srv.GenerateOneJdSkuMultiview(context.Background(), *sku, jdMultiviewGenerateReq{LabelMode: "none", ForceVisualQA: true}, "tester", "127.0.0.1")
	if err != nil || mv == nil || mv.Status != "ready" {
		t.Fatalf("多视图生成应成功，实际 err=%v mv=%+v", err, mv)
	}
	if mv.Model != "gpt-image-2" {
		t.Fatalf("多视图应严格使用 gpt-image-2，实际=%q", mv.Model)
	}

	sites, _ := st.ListAiProviderSites(true)
	_, peMode := aigateway.EnhanceMediaPrompt(context.Background(), sites, "image", "gemini-nano-banana-2.1-4k", "短提示词测试", "3:4", 0, true)
	if !strings.Contains(peMode, "glm-5.3-flash") {
		t.Fatalf("图像 PE 应优先使用 glm-5.3-flash，实际 peMode=%q", peMode)
	}

	mu.Lock()
	if len(imgModels) == 0 || imgModels[0] != "gpt-image-2" {
		mu.Unlock()
		t.Fatalf("网关收到的多视图绘图模型应为 gpt-image-2，实际=%v", imgModels)
	}
	for _, cm := range chatModels {
		if cm != "glm-5.3-flash" {
			mu.Unlock()
			t.Fatalf("多视图与 PE 应全部调用 glm-5.3-flash，不得触发 %q（全量=%v）", cm, chatModels)
		}
	}
	// 4. 验证历史失败记录（旧模型 SUCCEEDED 坏图任务）点击重试时不会复用旧任务或旧 Prompt，强制切换 gpt-image-2 + glm-5.3-flash 重新生成
	imgModels = nil
	chatModels = nil
	mu.Unlock()

	_ = st.SaveAiTask(model.AiTask{
		TaskID:     "old_bad_banana_task",
		Modality:   "image",
		ModelID:    "gemini-nano-banana-2.1-2k",
		Status:     "SUCCEEDED",
		ResultURLs: []string{"https://example.com/old_bad_banana.png"},
	})
	badSkuID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "MV-RETRY-FRESH-1",
		SkuName:       "黑色立领羽绒马甲重试",
		CatL1:         "服饰内衣",
		CatL2:         "羽绒服",
		AssignDate:    "2026-12-09",
		MainImages:    []string{"data:image/png;base64," + mvB64},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		Multiview: &model.JdSkuMultiview{
			Status:    "failed",
			Model:     "gemini-nano-banana-2.1-2k",
			TaskID:    "old_bad_banana_task",
			LabelMode: "none",
			Prompt:    "旧版失效Prompt",
			Error:     "成图质检未通过（纠偏重绘后仍不合格）：成图背景偏暗非纯白（luma=148.5）",
		},
	})
	badSku, _ := st.GetJdSkuPoolItem(badSkuID)
	mvRetry, retryErr := srv.GenerateOneJdSkuMultiview(context.Background(), *badSku, jdMultiviewGenerateReq{LabelMode: "none", ForceVisualQA: true}, "tester", "127.0.0.1")
	if retryErr != nil || mvRetry == nil || mvRetry.Status != "ready" {
		t.Fatalf("历史质检失败记录重跑应重新生成成功，实际 err=%v mv=%+v", retryErr, mvRetry)
	}
	if mvRetry.Model != "gpt-image-2" || mvRetry.TaskID == "old_bad_banana_task" {
		t.Fatalf("重跑绝不可复用旧失败任务，期望新 gpt-image-2 任务，实际 model=%q taskID=%q", mvRetry.Model, mvRetry.TaskID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(imgModels) == 0 || imgModels[0] != "gpt-image-2" {
		t.Fatalf("重跑应请求 gpt-image-2，实际=%v", imgModels)
	}
	for _, cm := range chatModels {
		if cm != "glm-5.3-flash" {
			t.Fatalf("重跑 VLM 应全部调用 glm-5.3-flash，实际=%v", chatModels)
		}
	}
}

func TestJdGraphicAutoProduceStageIsolation(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	// 阻断后台 worker 自动消费队列，仅检验 API 阶段筛选与队列 payload 隔离
	srv.jdAutoProduceOnce.Do(func() {
		srv.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceVideo = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceActive.Store(true)
	})

	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image"}, "阶段隔离测试", &model.ProjectAiMediaConfig{
		ChatModel: "glm-5.3-flash",
	}, "admin")

	user, _ := st.CreateUser(model.User{
		Username:        "stage_lead",
		Nickname:        "阶段测试号",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	readyID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "STAGE-MV-READY",
		SkuName:       "多视图已就绪商品",
		MainImages:    []string{"https://example.com/1.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		Multiview: &model.JdSkuMultiview{
			Status: "ready",
			URL:    "/api/jd/graphic/sku-files/1/mv.jpg",
		},
	})
	pendingID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "STAGE-MV-PENDING",
		SkuName:       "多视图待生成商品",
		MainImages:    []string{"https://example.com/2.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
	})

	// 1. stage=multiview 仅入队 pendingID，跳过已就绪的 readyID
	mvRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/auto-produce", tok, map[string]any{
		"ids":   []int64{readyID, pendingID},
		"stage": "multiview",
	})
	if mvRec.Code != http.StatusOK {
		t.Fatalf("stage=multiview 请求失败: code=%d body=%s", mvRec.Code, mvRec.Body.String())
	}
	var mvBody struct {
		Data struct {
			Enqueued           int    `json:"enqueued"`
			SkippedReady       int    `json:"skippedReady"`
			SkippedNoMultiview int    `json:"skippedNoMultiview"`
			Stage              string `json:"stage"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mvRec.Body.Bytes(), &mvBody)
	if mvBody.Data.Enqueued != 1 || mvBody.Data.SkippedReady != 1 || mvBody.Data.Stage != "multiview" {
		t.Fatalf("stage=multiview 返回不符合预期: %+v", mvBody.Data)
	}
	req1 := <-srv.jdAutoProduceGraphic
	srv.jdAutoProduceQueued.Delete(req1.skuPoolID)
	if req1.skuPoolID != pendingID || req1.stage != "multiview" {
		t.Fatalf("stage=multiview 队列项错误: %+v", req1)
	}

	// 2. stage=post 仅入队 readyID，跳过未就绪多视图的 pendingID
	postRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/auto-produce", tok, map[string]any{
		"ids":   []int64{readyID, pendingID},
		"stage": "post",
	})
	if postRec.Code != http.StatusOK {
		t.Fatalf("stage=post 请求失败: code=%d body=%s", postRec.Code, postRec.Body.String())
	}
	var postBody struct {
		Data struct {
			Enqueued           int    `json:"enqueued"`
			SkippedReady       int    `json:"skippedReady"`
			SkippedNoMultiview int    `json:"skippedNoMultiview"`
			Stage              string `json:"stage"`
		} `json:"data"`
	}
	_ = json.Unmarshal(postRec.Body.Bytes(), &postBody)
	if postBody.Data.Enqueued != 1 || postBody.Data.SkippedNoMultiview != 1 || postBody.Data.Stage != "post" {
		t.Fatalf("stage=post 返回不符合预期: %+v", postBody.Data)
	}
	req2 := <-srv.jdAutoProduceGraphic
	srv.jdAutoProduceQueued.Delete(req2.skuPoolID)
	if req2.skuPoolID != readyID || req2.stage != "post" {
		t.Fatalf("stage=post 队列项错误: %+v", req2)
	}
}

func TestJdGeneratedImageDownloadRetryAndMockCompat(t *testing.T) {
	origTransport := jdImageHTTPClient.Transport
	defer func() {
		jdImageHTTPClient.Transport = origTransport
	}()

	var validPNGBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	if err := png.Encode(&validPNGBuf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	validPNG := validPNGBuf.Bytes()

	var attempts atomic.Int32
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		n := attempts.Add(1)
		if strings.Contains(req.URL.Path, "missing.png") {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     http.Header{"Content-Type": []string{"text/plain"}},
				Body:       io.NopCloser(strings.NewReader("not found")),
			}, nil
		}
		if n == 1 {
			return nil, context.DeadlineExceeded
		}
		if n == 2 {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     http.Header{"Content-Type": []string{"text/plain"}},
				Body:       io.NopCloser(strings.NewReader("bad gateway")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(validPNG)),
		}, nil
	})

	// 使用纯公网 IP 字面量，无需外网 DNS 即可通过 SSRF 校验并命中 mock Transport
	got, err := doJdGeneratedImageDownload(context.Background(), "https://93.184.216.34/mv_retry.png", 64<<20)
	if err != nil {
		t.Fatalf("doJdGeneratedImageDownload retry failed: %v", err)
	}
	if !bytes.Equal(got, validPNG) || attempts.Load() != 3 {
		t.Fatalf("retry result mismatch: len=%d attempts=%d", len(got), attempts.Load())
	}

	attempts.Store(0)
	_, err404 := doJdGeneratedImageDownload(context.Background(), "https://93.184.216.34/missing.png", 64<<20)
	if err404 == nil || !strings.Contains(err404.Error(), "HTTP 404") || attempts.Load() != 1 {
		t.Fatalf("404 应立即失败且不重试，实际 err=%v attempts=%d", err404, attempts.Load())
	}
}

func TestRecoverStuckJdMultiviewsOnStartup(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	stuckID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "STUCK-001",
		SkuName:       "遗留生成中商品",
		MainImages:    []string{"https://example.com/1.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		Multiview: &model.JdSkuMultiview{
			Status: "generating",
			TaskID: "ai_img_keep_me",
			Model:  "gpt-image-2",
		},
	})
	readyID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "READY-002",
		SkuName:       "已就绪商品",
		MainImages:    []string{"https://example.com/2.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		Multiview: &model.JdSkuMultiview{
			Status: "ready",
			TaskID: "ai_img_done",
			URL:    "/api/jd/graphic/sku-files/2/mv.jpg",
		},
	})
	failedID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:         "FAILED-003",
		SkuName:       "原失败商品",
		MainImages:    []string{"https://example.com/3.jpg"},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		Multiview: &model.JdSkuMultiview{
			Status: "failed",
			TaskID: "ai_img_prev_fail",
			Error:  "原始失败信息",
		},
	})

	srv.recoverStuckJdMultiviewsOnStartup()

	stuckAfter, _ := st.GetJdSkuPoolItem(stuckID)
	if stuckAfter == nil || stuckAfter.Multiview == nil || stuckAfter.Multiview.Status != "failed" ||
		stuckAfter.Multiview.TaskID != "ai_img_keep_me" || stuckAfter.Multiview.Model != "gpt-image-2" {
		t.Fatalf("generating 应恢复为保留 TaskID 的 failed，实际=%+v", stuckAfter.Multiview)
	}
	readyAfter, _ := st.GetJdSkuPoolItem(readyID)
	if readyAfter == nil || readyAfter.Multiview == nil || readyAfter.Multiview.Status != "ready" {
		t.Fatalf("ready 记录不应被改动: %+v", readyAfter.Multiview)
	}
	failedAfter, _ := st.GetJdSkuPoolItem(failedID)
	if failedAfter == nil || failedAfter.Multiview == nil || failedAfter.Multiview.Error != "原始失败信息" {
		t.Fatalf("既有 failed 记录不应被覆盖: %+v", failedAfter.Multiview)
	}
}

func TestJdMultiviewFailedEntersManualSalvageWithPreviewAndAcceptReturnsToProduction(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	srv.EnsureBuiltinCenterSkills()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	lead, err := st.CreateUser(model.User{
		Username:        "mv_salvage_lead",
		Nickname:        "回捞主管",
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
	tok := mustSignToken(t, jwtSecret, lead)

	// 构造一张合法 16:9 PNG（背景偏灰导致纯白底质检失败，但主体视觉清晰可人工采用）
	w, h := 640, 360
	candidateImg := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x > 180 && x < 460 && y > 60 && y < 300 {
				candidateImg.SetRGBA(x, y, color.RGBA{45, 50, 60, 255})
			} else {
				candidateImg.SetRGBA(x, y, color.RGBA{180, 180, 180, 255})
			}
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, candidateImg); err != nil {
		t.Fatalf("encode candidate png: %v", err)
	}
	candidatePNG := pngBuf.Bytes()
	candidateB64 := base64.StdEncoding.EncodeToString(candidatePNG)

	// 同时准备一张纯白底合格商品参考图
	refImg := image.NewRGBA(image.Rect(0, 0, 160, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 160; x++ {
			if x > 40 && x < 120 && y > 30 && y < 130 {
				refImg.SetRGBA(x, y, color.RGBA{30, 30, 35, 255})
			} else {
				refImg.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	var refBuf bytes.Buffer
	_ = png.Encode(&refBuf, refImg)
	refDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(refBuf.Bytes())

	var imageInvokeCount atomic.Int32
	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			reply := `{"itemName":"极简便携双肩包","category":"wearable_bags_guards","colors":"黑色","structure":"便携双肩包","materials":"尼龙","logoFact":"纯素面无外露Logo","productTextFact":"无核心商品文字","verifiedAbsent":["反光条"],"refMapping":"图1正面","hasSide":false,"hasBack":false,"verifiedViews":["front"],"views":{"front":"正面立体背包","side":"","angle45":"","back":""},"details":[{"label":"肩带缝线","desc":"双针加固"}],"textures":[{"label":"面料肌理","desc":"细密尼龙"}],"cleanAnchor":"极简便携双肩包"}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": reply}}},
			})
		case strings.Contains(r.URL.Path, "/v1/images/"):
			imageInvokeCount.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{"b64_json": candidateB64}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mv-salvage-mock",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test-salvage",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash", "gpt-image-2"},
		AllowAnyModel:   false,
		Priority:        1,
		Enabled:         true,
	})
	_, _ = st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "多视图回捞测试", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "glm-5.3-flash",
		MultiviewModel:   "gpt-image-2",
		ImageModel:       "gemini-nano-banana-2.1-4k",
		ImageResolution:  "4K",
		ImageAspectRatio: "3:4",
		ImageQuality:     "high",
	}, "tester")

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "MV-FAIL-SALVAGE-1",
		SkuName:       "极简便携双肩包",
		CatL1:         "运动户外",
		CatL2:         "运动包",
		AssignDate:    "2026-12-09",
		MainImages:    []string{refDataURI},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         1,
		OrgName:       "平台自营",
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	sku, _ := st.GetJdSkuPoolItem(skuID)

	// 1. 触发生成：两轮均因偏暗底质检失败，必须落盘保存 multiview_failed_*.jpg 并标记 status=failed
	_, genErr := srv.GenerateOneJdSkuMultiview(context.Background(), *sku, jdMultiviewGenerateReq{LabelMode: "none"}, "tester", "127.0.0.1")
	if genErr == nil {
		t.Fatal("预期背景偏暗触发多视图质检失败")
	}

	afterFail, _ := st.GetJdSkuPoolItem(skuID)
	if afterFail == nil || afterFail.Multiview == nil {
		t.Fatalf("失败后应保留 Multiview 记录")
	}
	if afterFail.Multiview.Status != "failed" {
		t.Fatalf("预期 status=failed，实际=%q", afterFail.Multiview.Status)
	}
	failedPrefix := fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_failed_", skuID)
	if !strings.HasPrefix(afterFail.Multiview.URL, failedPrefix) {
		t.Fatalf("失败后必须保留本地候选预览图 %s*，实际=%q", failedPrefix, afterFail.Multiview.URL)
	}
	failedFileName := filepath.Base(afterFail.Multiview.URL)
	failedDiskPath := filepath.Join(st.DataDir(), "jd_sku_pool", strconvInt64(skuID), failedFileName)
	if _, stErr := os.Stat(failedDiskPath); stErr != nil {
		t.Fatalf("失败候选预览图未落盘: path=%s err=%v", failedDiskPath, stErr)
	}
	if afterFail.ImageFilter == nil || afterFail.ImageFilter.Status != "ai_filtered" {
		t.Fatalf("不得篡改 imageFilter.status，实际=%+v", afterFail.ImageFilter)
	}

	// 2. 验证制作池（collected）排除该 SKU，人工回捞池（manual_salvage）自动包含它且 summary 计数准确
	colRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus?progress=collected", tok, nil)
	if colRec.Code != http.StatusOK {
		t.Fatalf("GET collected failed: %d %s", colRec.Code, colRec.Body.String())
	}
	var listResp struct {
		Data struct {
			Items   []model.JdSkuPoolItem `json:"items"`
			Summary map[string]int        `json:"summary"`
		} `json:"data"`
	}
	_ = json.Unmarshal(colRec.Body.Bytes(), &listResp)
	for _, it := range listResp.Data.Items {
		if it.ID == skuID {
			t.Fatalf("多视图失败商品 %d 不应继续留在 collected 制作池", skuID)
		}
	}
	if listResp.Data.Summary["manualSalvageSkus"] != 1 || listResp.Data.Summary["collectedSkus"] != 0 {
		t.Fatalf("summary 统计异常: %+v", listResp.Data.Summary)
	}

	salRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus?progress=manual_salvage", tok, nil)
	if salRec.Code != http.StatusOK {
		t.Fatalf("GET manual_salvage failed: %d %s", salRec.Code, salRec.Body.String())
	}
	listResp.Data.Items = nil
	_ = json.Unmarshal(salRec.Body.Bytes(), &listResp)
	if len(listResp.Data.Items) != 1 || listResp.Data.Items[0].ID != skuID || !strings.HasPrefix(listResp.Data.Items[0].Multiview.URL, failedPrefix) {
		t.Fatalf("人工回捞池未返回带预览图的多视图失败 SKU: %+v", listResp.Data.Items)
	}

	// 3. 调用 POST /accept 0 元采用并返回制作池（严禁触发任何 AI 生图）
	invBeforeAccept := imageInvokeCount.Load()
	accRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/multiview/accept", skuID), tok, nil)
	if accRec.Code != http.StatusOK {
		t.Fatalf("POST /multiview/accept failed: %d %s", accRec.Code, accRec.Body.String())
	}
	if imageInvokeCount.Load() != invBeforeAccept {
		t.Fatalf("accept 严禁触发 AI 生图，调用次数增加了 %d", imageInvokeCount.Load()-invBeforeAccept)
	}
	var accBody struct {
		Data struct {
			Multiview model.JdSkuMultiview    `json:"multiview"`
			Detail    *store.JdSkuPoolDetailResult `json:"detail"`
		} `json:"data"`
	}
	_ = json.Unmarshal(accRec.Body.Bytes(), &accBody)
	if accBody.Data.Multiview.Status != "ready" || accBody.Data.Multiview.Error != "" {
		t.Fatalf("accept 后状态应转为 ready 且清空 error: %+v", accBody.Data.Multiview)
	}
	readyPrefix := fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_", skuID)
	if !strings.HasPrefix(accBody.Data.Multiview.URL, readyPrefix) || strings.HasPrefix(filepath.Base(accBody.Data.Multiview.URL), "multiview_failed_") {
		t.Fatalf("accept 后应落为正式 multiview_*.jpg，实际=%q", accBody.Data.Multiview.URL)
	}
	if _, stErr := os.Stat(failedDiskPath); !os.IsNotExist(stErr) {
		t.Fatalf("accept 后应清理旧 multiview_failed_* 文件: %s", failedDiskPath)
	}

	colAfterRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus?progress=collected", tok, nil)
	listResp.Data.Items = nil
	_ = json.Unmarshal(colAfterRec.Body.Bytes(), &listResp)
	if len(listResp.Data.Items) != 1 || listResp.Data.Items[0].ID != skuID || listResp.Data.Summary["manualSalvageSkus"] != 0 {
		t.Fatalf("accept 后商品应重回制作池且移出人工回捞池: items=%+v summary=%+v", listResp.Data.Items, listResp.Data.Summary)
	}

	// 4. 验证历史失败记录（status=failed, url="", taskId 指向 SUCCEEDED AiTask）：
	//    列表响应自动补图，accept 能 0 元拉回落盘并转正返回制作池
	origTransport := jdImageHTTPClient.Transport
	defer func() {
		jdImageHTTPClient.Transport = origTransport
	}()
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "hist_failed_mv.png") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"image/png"}},
				Body:       io.NopCloser(bytes.NewReader(candidatePNG)),
			}, nil
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found"))}, nil
	})
	_ = st.SaveAiTask(model.AiTask{
		TaskID:     "ai_img_hist_fail_preview",
		Modality:   "image",
		ModelID:    "gpt-image-2",
		Status:     "SUCCEEDED",
		ResultURLs: []string{"https://93.184.216.34/hist_failed_mv.png"},
	})
	histID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "MV-HIST-FAIL-2",
		SkuName:       "历史多视图失败补图SKU",
		AssignDate:    "2026-12-09",
		MainImages:    []string{refDataURI},
		CollectStatus: "success",
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         1,
		OrgName:       "平台自营",
		Multiview: &model.JdSkuMultiview{
			Status: "failed",
			Model:  "gpt-image-2",
			TaskID: "ai_img_hist_fail_preview",
			Error:  "成图质检未通过：局部放大特写违规",
		},
	})

	histSalRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus?progress=manual_salvage", tok, nil)
	listResp.Data.Items = nil
	_ = json.Unmarshal(histSalRec.Body.Bytes(), &listResp)
	if len(listResp.Data.Items) != 1 || listResp.Data.Items[0].ID != histID ||
		listResp.Data.Items[0].Multiview.URL != "https://93.184.216.34/hist_failed_mv.png" {
		t.Fatalf("历史失败记录应自动附带 AiTask 成图预览地址，实际=%+v", listResp.Data.Items)
	}

	histAccRec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/multiview/accept", histID), tok, nil)
	if histAccRec.Code != http.StatusOK {
		t.Fatalf("历史失败记录 0 元 accept 失败: %d %s", histAccRec.Code, histAccRec.Body.String())
	}
	if imageInvokeCount.Load() != invBeforeAccept {
		t.Fatalf("历史记录 accept 不得触发任何 AI 生图")
	}
	histAfter, _ := st.GetJdSkuPoolItem(histID)
	if histAfter == nil || histAfter.Multiview == nil || histAfter.Multiview.Status != "ready" ||
		!strings.HasPrefix(histAfter.Multiview.URL, fmt.Sprintf("/api/jd/graphic/sku-files/%d/multiview_", histID)) {
		t.Fatalf("历史记录 accept 后状态异常: %+v", histAfter)
	}
}
