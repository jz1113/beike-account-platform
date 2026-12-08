package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
)

func TestNormalizeJdSeedBodyParagraphs_SplitBulletsAndTail(t *testing.T) {
	raw := "夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。· 双灯组设计｜中间主灯照远，两侧泛光照近，挂饵看漂都清楚。· 五档光模式｜按图上红色开关逐档切换，强弱随场景调。· Type-C充电｜内置1200mAh聚合物电池，充满能撑整晚垂钓，5到10小时续航够用。机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。"

	got := normalizeJdSeedBodyParagraphs(raw)
	want := strings.Join([]string{
		"夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。",
		"· 双灯组设计｜中间主灯照远，两侧泛光照近，挂饵看漂都清楚。",
		"· 五档光模式｜按图上红色开关逐档切换，强弱随场景调。",
		"· Type-C充电｜内置1200mAh聚合物电池，充满能撑整晚垂钓，5到10小时续航够用。",
		"机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。",
	}, "\n")

	if got != want {
		t.Fatalf("unexpected formatted body:\ngot:\n%s\n\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "\u3000") {
		t.Fatalf("expected no fullwidth indent in normalized output, got:\n%s", got)
	}

	if again := normalizeJdSeedBodyParagraphs(got); again != got {
		t.Fatalf("expected idempotent formatting, got:\n%s", again)
	}
}

func TestNormalizeJdSeedBodyParagraphs_ProseAndBrandDot(t *testing.T) {
	prose := "以前多人开远程会，总有人挤不出镜头还得来回传麦克风。这台阿迪达斯·三叶草联名款Meeting Pro2拾音很稳。直接插HDMI和电源就能投屏，会议室桌面瞬间清爽不少。"

	got := normalizeJdSeedBodyParagraphs(prose)
	parts := strings.Split(got, "\n")
	if len(parts) != 3 {
		t.Fatalf("expected 3 paragraphs separated by single newline, got %d:\n%s", len(parts), got)
	}
	for i, p := range parts {
		if strings.HasPrefix(p, "　") {
			t.Fatalf("expected paragraph %d to have no leading fullwidth indent, got %q", i+1, p)
		}
	}
	if strings.Contains(got, "\n\n") {
		t.Fatalf("expected no blank lines between paragraphs, got:\n%s", got)
	}
	if !strings.Contains(got, "阿迪达斯·三叶草") {
		t.Fatalf("brand middle dot was unexpectedly split: %s", got)
	}
	if again := normalizeJdSeedBodyParagraphs(got); again != got {
		t.Fatalf("expected idempotent prose formatting, got:\n%s", again)
	}
}

func TestNormalizeJdSeedBodyParagraphs_StuckBulletsAndSpaceCleanup(t *testing.T) {
	raw := "秋冬进山最怕风吹脑门，耳朵冻得生疼还没地方躲。上周徒步全程戴的就是这顶伯希和芥末黄冷帽。\n\n· Polartec抓绒 ｜ 绒面细腻贴肤，山口风刮过来头顶不进风，摸着软乎乎不扎脸· 轻到没存在感｜整顶轻盈服帖，戴一下午摘下来额头也没有勒印· 一帽三戴｜翻檐当冷帽、拉低护耳、平铺当围脖套都行，行头瞬间减一件。\n\n芥末黄在林子里拍照也很显眼出片。徒步、骑行、通勤怕冻头的姐妹都能用，弹性帽口不挑头围，素颜出门套上就走。"

	got := normalizeJdSeedBodyParagraphs(raw)
	want := strings.Join([]string{
		"秋冬进山最怕风吹脑门，耳朵冻得生疼还没地方躲。上周徒步全程戴的就是这顶伯希和芥末黄冷帽。",
		"· Polartec抓绒｜绒面细腻贴肤，山口风刮过来头顶不进风，摸着软乎乎不扎脸。",
		"· 轻到没存在感｜整顶轻盈服帖，戴一下午摘下来额头也没有勒印。",
		"· 一帽三戴｜翻檐当冷帽、拉低护耳、平铺当围脖套都行，行头瞬间减一件。",
		"芥末黄在林子里拍照也很显眼出片。徒步、骑行、通勤怕冻头的姐妹都能用，弹性帽口不挑头围，素颜出门套上就走。",
	}, "\n")

	if got != want {
		t.Fatalf("unexpected stuck bullets formatted output:\ngot:\n%s\n\nwant:\n%s", got, want)
	}
	if again := normalizeJdSeedBodyParagraphs(got); again != got {
		t.Fatalf("expected idempotent stuck bullets formatting, got:\n%s", again)
	}
}

func TestNormalizeJdSeedBodyParagraphs_UnicodeDotBullets(t *testing.T) {
	raw := "冬季进山冷风刮耳。实测这顶针织帽贴合不滑。\u30fb加厚抓绒｜内里细腻贴肤，山顶大风头顶不灌风\u2219弹性帽口｜头围适配不勒额头，通勤徒步都舒适。深冬户外佩戴很稳妥。"
	got := normalizeJdSeedBodyParagraphs(raw)
	if !strings.Contains(got, "\n· 加厚抓绒｜") || !strings.Contains(got, "\n· 弹性帽口｜") {
		t.Fatalf("expected \\u30fb and \\u2219 bullets split cleanly without blank lines, got:\n%s", got)
	}
	if !strings.HasPrefix(got, "冬季进山") || !strings.Contains(got, "\n深冬户外佩戴很稳妥。") || strings.Contains(got, "\u3000") {
		t.Fatalf("expected narrative paragraphs left-aligned with no fullwidth indent, got:\n%s", got)
	}
}

func TestUpdateJdItemMedia_EnforcesMinThreeImages(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	media := []model.JdMediaFile{
		{Name: "01.jpg", StoredName: "01.jpg", URL: "/api/jd/files/1/01.jpg", MimeType: "image/jpeg", Size: 100},
		{Name: "02.jpg", StoredName: "02.jpg", URL: "/api/jd/files/1/02.jpg", MimeType: "image/jpeg", Size: 100},
		{Name: "03.jpg", StoredName: "03.jpg", URL: "/api/jd/files/1/03.jpg", MimeType: "image/jpeg", Size: 100},
		{Name: "04.jpg", StoredName: "04.jpg", URL: "/api/jd/files/1/04.jpg", MimeType: "image/jpeg", Size: 100},
	}
	id, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "1002899784200",
		Title:       "山风再大耳朵不遭罪，芥末黄抓绒帽真暖",
		BodyText:    "测试正文内容用于验证单图删除限制，保留不少于三张图片，且包含标准中文标点。",
		CoverURL:    media[0].URL,
		MediaFiles:  media,
		AuditStatus: "pending",
		OrgID:       lead.OrgID,
	})
	if err != nil {
		t.Fatalf("SaveJdContent failed: %v", err)
	}

	// 1. 删除第 1 张（封面顺延为 02.jpg，剩余 3 张成功）
	rec, reply := callAs(
		t,
		srv.handleUpdateJdItemMedia,
		lead,
		http.MethodPatch,
		"/api/jd/graphic/items/1/media",
		map[string]any{
			"mediaFiles": media[1:],
		},
		map[string]string{"bizType": "graphic", "id": "1"},
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when keeping 3 images, got %d (%s)", rec.Code, reply.ErrorMessage)
	}
	updated, _ := st.GetJdContent(id)
	if updated == nil || updated.MediaCount != 3 || updated.CoverURL != media[1].URL {
		t.Fatalf("unexpected updated item after deleting cover: %+v", updated)
	}

	// 2. 尝试删到只剩 2 张应被 400 拦截
	rec2, reply2 := callAs(
		t,
		srv.handleUpdateJdItemMedia,
		lead,
		http.MethodPatch,
		"/api/jd/graphic/items/1/media",
		map[string]any{
			"mediaFiles": media[2:],
		},
		map[string]string{"bizType": "graphic", "id": "1"},
	)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when <3 images, got %d (%s)", rec2.Code, reply2.ErrorMessage)
	}
}

func TestCollectJdSkuSiblingCopyContext_CrossSkuRotationAndCategoryPeers(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)

	sku1ID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "100001",
		SkuName: "户外硬壳冲锋衣 米白 L",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	})
	if err != nil {
		t.Fatalf("SaveJdSkuPoolItem sku1 failed: %v", err)
	}
	sku2ID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "100002",
		SkuName: "户外软壳冲锋衣 黑色 XL",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	})
	if err != nil {
		t.Fatalf("SaveJdSkuPoolItem sku2 failed: %v", err)
	}

	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType:   "graphic",
		SkuPoolID: sku1ID,
		SkuID:     "100001",
		CatL3:     "冲锋衣裤",
		SlotIndex: 1,
		Title:     "初冬林间风大，暖米白硬壳挡得住",
		BodyText:  "十二月初进山风一阵接一阵，穿这件暖米白硬壳刚好压住寒气。\n\n立领护颈很扎实。",
	}); err != nil {
		t.Fatalf("SaveJdContent peer failed: %v", err)
	}

	sku1 := model.JdSkuPoolItem{ID: sku1ID, SkuID: "100001", CatL3: "冲锋衣裤"}
	sku2 := model.JdSkuPoolItem{ID: sku2ID, SkuID: "100002", CatL3: "冲锋衣裤"}

	_, ctx1 := srv.collectJdSkuSiblingCopyContext(sku1, 1)
	sibs2, ctx2 := srv.collectJdSkuSiblingCopyContext(sku2, 1)

	if len(sibs2) != 0 {
		t.Fatalf("expected cross-SKU peer NOT injected into same-SKU sibling_posts, got %d", len(sibs2))
	}
	if !strings.Contains(ctx2, "同三级类目其他 SKU 近期已发参考") || !strings.Contains(ctx2, "初冬林间风大，暖米白硬壳挡得住") {
		t.Fatalf("expected category peer soft avoidance hint in prompt context, got:\n%s", ctx2)
	}
	rot1 := "句式轮转#" + strconv.Itoa((int(sku1ID)%5)+1)
	rot2 := "句式轮转#" + strconv.Itoa((int(sku2ID)%5)+1)
	if !strings.Contains(ctx1, rot1) || !strings.Contains(ctx2, rot2) || rot1 == rot2 {
		t.Fatalf("expected distinct modulo opening directives for different SKUs at slot 1: rot1=%s rot2=%s\nctx1:\n%s\nctx2:\n%s", rot1, rot2, ctx1, ctx2)
	}
}

func TestDeleteJdItemAndBatchDelete_CleansUploadDirSafely(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	var ids []int64
	for i := 0; i < 3; i++ {
		id, err := st.SaveJdContent(model.JdContentItem{
			BizType:  "graphic",
			SkuID:    "SKU-DEL-" + strconv.Itoa(i),
			Title:    "测试删除清理目录标题内容" + strconv.Itoa(i),
			BodyText: "测试正文内容，用于验证删除接口清理对应上传目录。",
			OrgID:    lead.OrgID,
		})
		if err != nil {
			t.Fatalf("SaveJdContent %d failed: %v", i, err)
		}
		dir := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(id, 10))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "01.jpg"), []byte("img"), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		ids = append(ids, id)
	}

	keepJdDir := filepath.Join(st.DataDir(), "jd", "99999")
	keepMatFile := filepath.Join(st.DataDir(), "materials", "keep.txt")
	_ = os.MkdirAll(keepJdDir, 0o755)
	_ = os.WriteFile(filepath.Join(keepJdDir, "01.jpg"), []byte("keep"), 0o644)
	_ = os.MkdirAll(filepath.Dir(keepMatFile), 0o755)
	_ = os.WriteFile(keepMatFile, []byte("keep"), 0o644)

	// 1. 单删 ids[0]
	rec1, rep1 := callAs(
		t,
		srv.handleDeleteJdItem,
		lead,
		http.MethodDelete,
		"/api/jd/graphic/items/"+strconv.FormatInt(ids[0], 10),
		nil,
		map[string]string{"bizType": "graphic", "id": strconv.FormatInt(ids[0], 10)},
	)
	if rec1.Code != http.StatusOK {
		t.Fatalf("single delete failed: %d %s", rec1.Code, rep1.ErrorMessage)
	}
	if _, err := os.Stat(filepath.Join(st.DataDir(), "jd", strconv.FormatInt(ids[0], 10))); !os.IsNotExist(err) {
		t.Fatalf("expected dir for id=%d removed after single delete, err=%v", ids[0], err)
	}

	// 2. 批删 ids[1], ids[2]
	rec2, rep2 := callAs(
		t,
		srv.handleBatchDeleteJdItems,
		lead,
		http.MethodPost,
		"/api/jd/graphic/delete-batch",
		map[string]any{"ids": []int64{ids[1], ids[2]}},
		map[string]string{"bizType": "graphic"},
	)
	if rec2.Code != http.StatusOK {
		t.Fatalf("batch delete failed: %d %s", rec2.Code, rep2.ErrorMessage)
	}
	for _, id := range ids[1:] {
		if _, err := os.Stat(filepath.Join(st.DataDir(), "jd", strconv.FormatInt(id, 10))); !os.IsNotExist(err) {
			t.Fatalf("expected dir for id=%d removed after batch delete, err=%v", id, err)
		}
		if got, _ := st.GetJdContent(id); got != nil {
			t.Fatalf("expected db record id=%d deleted", id)
		}
	}
	if _, err := os.Stat(keepJdDir); err != nil {
		t.Fatalf("unrelated jd dir must remain untouched: %v", err)
	}
	if _, err := os.Stat(keepMatFile); err != nil {
		t.Fatalf("materials file must remain untouched: %v", err)
	}
}

func TestNormalizeJdSeedBodyParagraphs_UnescapesLiteralNewlines(t *testing.T) {
	raw := `峡谷石缝里一阵横风扑到胸口，这层黑色冲锋衣壳子挺括。\n\n整片黑底上，胸前白色小标和左臂方形贴袋点缀得干脆。\n\n平时单穿或者叠件打底都利落。`
	got := normalizeJdSeedBodyParagraphs(raw)
	if strings.Contains(got, `\n`) {
		t.Fatalf("expected literal \\n to be unescaped, got %q", got)
	}
	want := "峡谷石缝里一阵横风扑到胸口，这层黑色冲锋衣壳子挺括。\n整片黑底上，胸前白色小标和左臂方形贴袋点缀得干脆。\n平时单穿或者叠件打底都利落。"
	if got != want {
		t.Fatalf("mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestSanitizeJdSkuNoiseAndPlainLogoMultiviewLock(t *testing.T) {
	rawName := "圣拓国标三合一冲锋衣定制工作服印字logo秋冬可拆卸户外防风防水外套 未来灰【国标真冲】 M"
	cleaned := sanitizeJdSkuNoiseForPrompt(rawName)
	for _, bad := range []string{"定制工作服", "印字", "logo"} {
		if strings.Contains(strings.ToLower(cleaned), bad) {
			t.Fatalf("expected noise %q stripped from %q", bad, cleaned)
		}
	}
	if !strings.Contains(cleaned, "圣拓国标三合一冲锋衣") {
		t.Fatalf("expected core name kept, got %q", cleaned)
	}
	if !isGenericJdMultiviewSummary("基于 3 张参考图编译 16:9 多视图（已核实视角：front/side）；无背面实证，已锁定禁造背面", rawName) {
		t.Fatalf("expected boilerplate multiview summary flagged as generic")
	}

	sku := model.JdSkuPoolItem{SkuName: rawName}
	spec := &jdMultiviewSpec{
		ItemName: rawName,
		Colors:   "未来灰主色调",
		LogoFact: "商品本体纯素面无外露Logo标识",
	}
	_, data := prepareJdMultiviewPromptData(spec, sku, "none", false, "4K 3840x2160", 1)
	if strings.Contains(data.ItemName, "定制工作服") || strings.Contains(data.ItemName, "印字") {
		t.Fatalf("expected multiview ItemName stripped of custom print noise, got %q", data.ItemName)
	}
	if !strings.Contains(data.LogoSentence, "纯素面零字硬锁") {
		t.Fatalf("expected plain logo sentence lock, got %q", data.LogoSentence)
	}
}

func TestJdGraphicExportMatchesDisplayCopyFormat(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	lead, err := st.CreateUser(model.User{
		Username:      "jd_copy_export_lead",
		Nickname:      "导表主管",
		Role:          "biz_lead",
		DeptCode:      "jd",
		BizLine:       "jd_graphic",
		ProjectScopes: "jd_graphic,jd_video",
		OrgID:         1,
		OrgName:       "平台自营",
		Status:        1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}

	// 写入带历史全角缩进与人工空行的过审稿件
	legacyBody := "\u3000\u3000红黑织带撑开松手会利索回弹。\n\n· 多光源设计｜中央主灯亮度够用\n\u3000\u3000初冬下午林子里光线沉得快。"
	expectedDisplay := "红黑织带撑开松手会利索回弹。\n\n· 多光源设计｜中央主灯亮度够用\n初冬下午林子里光线沉得快。"
	id, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "1000889900",
		ProductName: "探路蜂头灯",
		AssignDate:  "2026-12-07",
		Title:       "  松树下歇脚搁石台，黑红头灯配色真耐看  ",
		BodyText:    legacyBody,
		CoverURL:    "/api/jd/files/1/01.jpg",
		MediaFiles: []model.JdMediaFile{
			{Name: "01.jpg", StoredName: "01.jpg", URL: "/api/jd/files/1/01.jpg", MimeType: "image/jpeg", Size: 10},
			{Name: "02.jpg", StoredName: "02.jpg", URL: "/api/jd/files/1/02.jpg", MimeType: "image/jpeg", Size: 10},
			{Name: "03.jpg", StoredName: "03.jpg", URL: "/api/jd/files/1/03.jpg", MimeType: "image/jpeg", Size: 10},
		},
		AuditStatus: "approved",
		OrgID:       lead.OrgID,
		OrgName:     lead.OrgName,
	})
	if err != nil {
		t.Fatalf("SaveJdContent failed: %v", err)
	}
	postDir := filepath.Join(st.DataDir(), "jd", strconv.FormatInt(id, 10))
	_ = os.MkdirAll(postDir, 0o755)
	_ = os.WriteFile(filepath.Join(postDir, "01.jpg"), []byte("img1"), 0o644)

	saved, gErr := st.GetJdContent(id)
	if gErr != nil || saved == nil {
		t.Fatalf("GetJdContent failed: %v", gErr)
	}
	if saved.BodyText != expectedDisplay {
		t.Fatalf("stored body mismatch:\ngot:\n%q\nwant:\n%q", saved.BodyText, expectedDisplay)
	}

	h := srv.Handler()
	tok := makeAuthToken(t, secret, lead)

	// 1. Excel 导出应与页面展示 100% 一致
	reqXlsx := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export.xlsx?auditStatus=approved", nil)
	reqXlsx.Header.Set("Authorization", "Bearer "+tok)
	recXlsx := httptest.NewRecorder()
	h.ServeHTTP(recXlsx, reqXlsx)
	if recXlsx.Code != http.StatusOK {
		t.Fatalf("export.xlsx failed: %d %s", recXlsx.Code, recXlsx.Body.String())
	}
	xf, xErr := excelize.OpenReader(bytes.NewReader(recXlsx.Body.Bytes()))
	if xErr != nil {
		t.Fatalf("open xlsx failed: %v", xErr)
	}
	rows, _ := xf.GetRows("京东内容台账")
	_ = xf.Close()
	if len(rows) < 2 {
		t.Fatalf("expected exported rows >= 2, got %v", rows)
	}
	// 第 8 列为标题（idx 7），第 9 列为正文/口播文案（idx 8）
	if rows[1][7] != "松树下歇脚搁石台，黑红头灯配色真耐看" {
		t.Fatalf("exported title mismatch: %q", rows[1][7])
	}
	if rows[1][8] != expectedDisplay {
		t.Fatalf("exported excel body mismatch:\ngot:\n%q\nwant:\n%q", rows[1][8], expectedDisplay)
	}

	// 2. ZIP 打包内 文案.txt 同样与页面展示 100% 一致且无全角缩进
	reqZip := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export-selected.zip?auditStatus=approved", nil)
	reqZip.Header.Set("Authorization", "Bearer "+tok)
	recZip := httptest.NewRecorder()
	h.ServeHTTP(recZip, reqZip)
	if recZip.Code != http.StatusOK {
		t.Fatalf("export-selected.zip failed: %d %s", recZip.Code, recZip.Body.String())
	}
	zr, zErr := zip.NewReader(bytes.NewReader(recZip.Body.Bytes()), int64(recZip.Body.Len()))
	if zErr != nil {
		t.Fatalf("open zip failed: %v", zErr)
	}
	var copyTxtContent string
	for _, zf := range zr.File {
		if strings.HasSuffix(zf.Name, "/文案.txt") {
			rc, rErr := zf.Open()
			if rErr != nil {
				t.Fatalf("open zip entry failed: %v", rErr)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			copyTxtContent = string(b)
			break
		}
	}
	if copyTxtContent == "" {
		t.Fatalf("expected 文案.txt in zip")
	}
	if !strings.Contains(copyTxtContent, "正文/口播：\n"+expectedDisplay+"\n") || strings.Contains(copyTxtContent, "\u3000") {
		t.Fatalf("unexpected zip 文案.txt content:\n%s", copyTxtContent)
	}
}
