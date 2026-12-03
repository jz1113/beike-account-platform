package server

import (
	"net/http"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestNormalizeJdSeedBodyParagraphs_SplitBulletsAndTail(t *testing.T) {
	raw := "夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。· 双灯组设计｜中间主灯照远，两侧泛光照近，挂饵看漂都清楚。· 五档光模式｜按图上红色开关逐档切换，强弱随场景调。· Type-C充电｜内置1200mAh聚合物电池，充满能撑整晚垂钓，5到10小时续航够用。机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。"

	got := normalizeJdSeedBodyParagraphs(raw)
	want := strings.Join([]string{
		"夜里河边垂钓，换饵收线腾不出手按灯，摸黑折腾半天实在费劲。实测探路蜂这款头灯，挥手感应一挥就亮，双手忙钓鱼不用分心。",
		"",
		"· 双灯组设计｜中间主灯照远，两侧泛光照近，挂饵看漂都清楚。",
		"· 五档光模式｜按图上红色开关逐档切换，强弱随场景调。",
		"· Type-C充电｜内置1200mAh聚合物电池，充满能撑整晚垂钓，5到10小时续航够用。",
		"",
		"机身防水，河边起雾沾水也不慌，常夜钓、露营走夜路的朋友，头围可调，戴一晚也不勒头。",
	}, "\n")

	if got != want {
		t.Fatalf("unexpected formatted body:\ngot:\n%s\n\nwant:\n%s", got, want)
	}

	if again := normalizeJdSeedBodyParagraphs(got); again != got {
		t.Fatalf("expected idempotent formatting, got:\n%s", again)
	}
}

func TestNormalizeJdSeedBodyParagraphs_ProseAndBrandDot(t *testing.T) {
	prose := "以前多人开远程会，总有人挤不出镜头还得来回传麦克风。这台阿迪达斯·三叶草联名款Meeting Pro2拾音很稳。直接插HDMI和电源就能投屏，会议室桌面瞬间清爽不少。"

	got := normalizeJdSeedBodyParagraphs(prose)
	parts := strings.Split(got, "\n\n")
	if len(parts) != 3 {
		t.Fatalf("expected 3 paragraphs, got %d:\n%s", len(parts), got)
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
		"",
		"· Polartec抓绒｜绒面细腻贴肤，山口风刮过来头顶不进风，摸着软乎乎不扎脸。",
		"· 轻到没存在感｜整顶轻盈服帖，戴一下午摘下来额头也没有勒印。",
		"· 一帽三戴｜翻檐当冷帽、拉低护耳、平铺当围脖套都行，行头瞬间减一件。",
		"",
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
	if !strings.Contains(got, "\n\n· 加厚抓绒｜") || !strings.Contains(got, "\n· 弹性帽口｜") {
		t.Fatalf("expected \\u30fb and \\u2219 bullets split cleanly, got:\n%s", got)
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
