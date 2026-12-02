package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestValidateJdGraphicSopRules(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)

	err := st.SaveBizRuleConfig(model.BizRuleConfig{
		BizLine:                "jd_graphic",
		MinImageCount:          3,
		MaxImageCount:          20,
		MinTitleWords:          12,
		MaxTitleWords:          20,
		MinBodyWords:           80,
		MaxBodyWords:           250,
		MaxPostsPerSku:         5,
		ForbidTitleSpaceBreak:  true,
		RequireBodyPunctuation: true,
		EnableCrossWordScan:    true,
		RequireSkuId:           true,
		EnableDatabankDedup:    false,
		ForbiddenWords:         "日治，藏独，蟹肉棒，小熊，按头安利，沙漠皮救星",
		UpdatedBy:              "测试",
	})
	if err != nil {
		t.Fatalf("保存规则失败: %v", err)
	}

	validBody := "周末出门散步赶上降温，这双加绒休闲鞋确实省心。• 内里细腻短绒｜踩进去脚背暖融融的，不闷汗也不磨脚踝 • 软弹发泡中底｜连逛两小时公园前脚掌依然轻松 • 防滑纹路鞋底｜早起踩在湿路面也不容易打滑。平时穿37码按正码选刚好。"

	// 1. 合法稿件（即便商品名称含“小熊”也不得误伤）
	okItem := model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "SKU-10001",
		OrgID:       1,
		ProductName: "小熊（Bear）家用养生壶1.5L",
		Title:       "初冬穿这鞋脚腕暖乎乎遛弯不累脚",
		BodyText:    validBody,
	}
	if msg := srv.validateJdRules("jd_graphic", okItem, 4, true, false); msg != "" {
		t.Fatalf("合法稿件不应被拦截，实际=%s", msg)
	}

	// 2. 标题空格断句拦截
	spaceTitle := okItem
	spaceTitle.Title = "初冬穿这鞋 脚腕暖乎乎遛弯"
	if msg := srv.validateJdRules("jd_graphic", spaceTitle, 4, true, false); !strings.Contains(msg, "空格") {
		t.Fatalf("应拦截标题空格断句，实际=%s", msg)
	}

	// 3. 跨词连读拦截（标点隔断“冬日，治愈”中的“日治”）
	crossWord := okItem
	crossWord.Title = "粉色毛衣冬日，治愈感拉满很显白"
	if msg := srv.validateJdRules("jd_graphic", crossWord, 4, true, false); !strings.Contains(msg, "日治") {
		t.Fatalf("应拦截跨词连读日治，实际=%s", msg)
	}

	// 4. 正文无标点拦截
	noPunct := okItem
	noPunct.BodyText = strings.Repeat("今天出门穿这双加绒休闲鞋真的非常舒服一点也不磨脚鞋底防滑效果也很不错日常逛街不累脚", 3)
	if msg := srv.validateJdRules("jd_graphic", noPunct, 4, true, false); !strings.Contains(msg, "标点") {
		t.Fatalf("应拦截正文无标点，实际=%s", msg)
	}

	// 5. 图片张数下限与上限拦截
	if msg := srv.validateJdRules("jd_graphic", okItem, 2, true, false); !strings.Contains(msg, "至少上传 3 张") {
		t.Fatalf("应拦截图片不足3张，实际=%s", msg)
	}
	if msg := srv.validateJdRules("jd_graphic", okItem, 21, true, false); !strings.Contains(msg, "不超过 20 张") {
		t.Fatalf("应拦截图片超过20张，实际=%s", msg)
	}

	// 6. 同 SKU 最多 5 篇上限拦截
	for i := 0; i < 5; i++ {
		item := okItem
		item.Title = "初冬穿这鞋脚腕暖乎乎遛弯不累脚"
		if _, err := st.SaveJdContent(item); err != nil {
			t.Fatalf("插入第 %d 篇失败: %v", i+1, err)
		}
	}
	if msg := srv.validateJdRules("jd_graphic", okItem, 4, true, false); !strings.Contains(msg, "最多生成 5 篇") {
		t.Fatalf("应拦截单SKU超过5篇，实际=%s", msg)
	}

	// 7. 中英混排标题折算校验：SOP 标杆“iPhone 拍照必开 3 个设置，夜景清晰度拉满”折算 19 字（<=20 应放行）
	mixedItem := okItem
	mixedItem.SkuID = "SKU-MIXED-3C"
	mixedItem.Title = "iPhone 拍照必开 3 个设置，夜景清晰度拉满"
	if msg := srv.validateJdRules("jd_graphic", mixedItem, 4, true, false); msg != "" {
		t.Fatalf("SOP 中英混合标杆标题不应误杀，实际=%s", msg)
	}
	tooLongTitle := mixedItem
	tooLongTitle.Title = "这台轻薄办公笔记本续航实测非常稳而且接口特别齐全"
	if msg := srv.validateJdRules("jd_graphic", tooLongTitle, 4, true, false); !strings.Contains(msg, "不超过 20 字") {
		t.Fatalf("超长纯中文标题应被 20 字上限拦截，实际=%s", msg)
	}

	// 8. 规则配置区间校验：MinTitleWords > MaxTitleWords 必须被拦截
	if err := st.SaveBizRuleConfig(model.BizRuleConfig{
		BizLine:       "jd_graphic",
		MinTitleWords: 22,
		MaxTitleWords: 18,
	}); err == nil || !strings.Contains(err.Error(), "标题最少字数") {
		t.Fatalf("标题下限大于上限时保存应失败，实际=%v", err)
	}
}

func TestResolveDefaultJdGraphicSkill(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	_, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     "jd-seed-copywriting",
		Name:          "标题文案生成",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		PromptContent: "TEST_JD_GRAPHIC_SKILL_PROMPT",
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("写入 Skill 失败: %v", err)
	}
	prompt := srv.resolveJdGraphicSkillPrompt(0)
	if !strings.Contains(prompt, "TEST_JD_GRAPHIC_SKILL_PROMPT") {
		t.Fatalf("未显式指定 skillID 时应自动挂载启用的京东图文 Skill，实际=%s", prompt)
	}
}

func TestJdSeedCopywritingSkillVisibilityAndIsolation(t *testing.T) {
	_, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	// 初始化各项目 AI 开关，确保 meituan_novel / jd_video / jd_graphic 均有权调用 AGI中心（quark_account 同步开启以验证跨项目隔离）
	for _, pk := range []string{"jd_graphic", "meituan_novel", "jd_video", "quark_account"} {
		if _, err := st.UpdateProjectAiConfig(pk, true, []string{"multimodal", "image", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
			t.Fatalf("enable ai for %s failed: %v", pk, err)
		}
	}

	adminUser, err := st.CreateUser(model.User{
		Username: "jd_iso_admin", Nickname: "超管", Role: "admin", BizLine: "meituan_novel", Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	jdLead, err := st.CreateUser(model.User{
		Username: "jd_iso_lead", Nickname: "京东图文负责人", Role: "biz_lead", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}, Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdLead failed: %v", err)
	}
	novelLead, err := st.CreateUser(model.User{
		Username: "novel_iso_lead", Nickname: "美团小说负责人", Role: "biz_lead", BizLine: "meituan_novel", AllowedProjects: []string{"meituan_novel"}, Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create novelLead failed: %v", err)
	}
	jdVideoLead, err := st.CreateUser(model.User{
		Username: "jdv_iso_lead", Nickname: "京东视频负责人", Role: "biz_lead", BizLine: "jd_video", AllowedProjects: []string{"jd_video"}, Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdVideoLead failed: %v", err)
	}
	quarkLead, err := st.CreateUser(model.User{
		Username: "quark_iso_lead", Nickname: "夸克负责人", Role: "biz_lead", BizLine: "quark_account", AllowedProjects: []string{"quark_account"}, Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create quarkLead failed: %v", err)
	}

	tokAdmin := mustSignToken(t, jwtSecret, adminUser)
	tokJdLead := mustSignToken(t, jwtSecret, jdLead)
	tokNovelLead := mustSignToken(t, jwtSecret, novelLead)
	tokJdVideoLead := mustSignToken(t, jwtSecret, jdVideoLead)
	tokQuarkLead := mustSignToken(t, jwtSecret, quarkLead)
	cCookieStr := existingCUserSession(t, handler, st, "c_jd_iso@example.com")

	// 落盘真实 SKILL.md 文件用于测试文件读取隔离与路径解析
	skillDir := filepath.Join(t.TempDir(), "jd-seed-copywriting")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("mkdir skillDir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# 标题文案生成\n仅限 jd_graphic 使用"), 0o644); err != nil {
		t.Fatalf("write SKILL.md failed: %v", err)
	}

	skillID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     "jd-seed-copywriting",
		Name:          "标题文案生成",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		Description:   "根据商品名称、规格参数与生成后图片生成京东种草标题与正文",
		TriggerDesc:   "当需要撰写京东图文标题、种草正文或排查违禁词时触发",
		AutoInvoke:    true,
		PromptContent: "# 标题文案生成\n仅限 jd_graphic 使用",
		Capabilities:  []string{"multimodal", "skill_agent"},
		StorageDir:    skillDir,
		Files:         []model.SkillFileEntry{{Path: "SKILL.md", Size: 64, Sha256: "abc"}},
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("save jd-seed-copywriting failed: %v", err)
	}
	skillIDStr := strconv.FormatInt(skillID, 10)

	// 1. Admin 与 jd_graphic 负责人可在 /api/datacenter/skills 看到并读取 SKILL.md
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"admin", tokAdmin},
		{"jdLead", tokJdLead},
	} {
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills", tc.tok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET /api/datacenter/skills failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
		var resp struct {
			Data []model.CenterSkill `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		found := false
		for _, item := range resp.Data {
			if item.SkillCode == "jd-seed-copywriting" {
				found = true
				if item.Name != "标题文案生成" {
					t.Fatalf("%s 看到的 jd-seed-copywriting 名称应为「标题文案生成」，实际=%q", tc.name, item.Name)
				}
				break
			}
		}
		if !found {
			t.Fatalf("%s 应在 Skill总控 看到 jd-seed-copywriting", tc.name)
		}

		fileRec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills/"+skillIDStr+"/file?path=SKILL.md", tc.tok, nil)
		if fileRec.Code != http.StatusOK || !strings.Contains(fileRec.Body.String(), "仅限 jd_graphic 使用") {
			t.Fatalf("%s 读取 SKILL.md 失败: %d %s", tc.name, fileRec.Code, fileRec.Body.String())
		}
	}

	// 2. 其他项目负责人（meituan_novel / jd_video / quark_account）看不到该技能且直接读文件/下载包返回 403
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"novelLead", tokNovelLead},
		{"jdVideoLead", tokJdVideoLead},
		{"quarkLead", tokQuarkLead},
	} {
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills", tc.tok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET /api/datacenter/skills unexpected code: %d", tc.name, rec.Code)
		}
		var resp struct {
			Data []model.CenterSkill `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		for _, item := range resp.Data {
			if item.SkillCode == "jd-seed-copywriting" {
				t.Fatalf("%s 不应看到京东图文专属技能 jd-seed-copywriting", tc.name)
			}
		}

		if fileRec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills/"+skillIDStr+"/file?path=SKILL.md", tc.tok, nil); fileRec.Code != http.StatusForbidden {
			t.Fatalf("%s 读取 jd_graphic 技能文件应返回 403，实际=%d", tc.name, fileRec.Code)
		}
		if dlRec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills/"+skillIDStr+"/download", tc.tok, nil); dlRec.Code != http.StatusForbidden {
			t.Fatalf("%s 下载 jd_graphic 技能包应返回 403，实际=%d", tc.name, dlRec.Code)
		}
	}

	// 3. 创作端 /api/catalog/skills 仅保留内置与全局技能，对所有身份（含管理员、京东图文负责人、匿名、C端、他线负责人）均不显示项目专属技能
	catalogChecks := []struct {
		name    string
		tok     string
		headers map[string]string
	}{
		{"anon", "", map[string]string{"X-Beike-Surface": "yuntu"}},
		{"c_user", "", map[string]string{"Cookie": cCookieStr, "X-Beike-Surface": "yuntu"}},
		{"admin", tokAdmin, map[string]string{"X-Beike-Surface": "yuntu"}},
		{"jdLead", tokJdLead, map[string]string{"X-Beike-Surface": "yuntu"}},
		{"novelLead", tokNovelLead, map[string]string{"X-Beike-Surface": "yuntu"}},
		{"jdVideoLead", tokJdVideoLead, map[string]string{"X-Beike-Surface": "yuntu"}},
		{"quarkLead", tokQuarkLead, map[string]string{"X-Beike-Surface": "yuntu"}},
	}
	for _, tc := range catalogChecks {
		rec := doJSONReq(t, handler, http.MethodGet, "/api/catalog/skills", "127.0.0.1:8080", tc.tok, tc.headers, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET /api/catalog/skills failed: %d", tc.name, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "platform-jd-seed-copywriting") {
			t.Fatalf("%s 在 /api/catalog/skills 泄露了京东图文专属技能!", tc.name)
		}
	}

	// 4. Agent 运行上下文强隔离：jd_graphic 可正常激活，other projects & global 严禁激活或返回 403
	okAgentRec := doJSONRequest(t, handler, http.MethodPost, "/api/datacenter/agent/run", tokJdLead, map[string]any{
		"prompt":     "请根据京东图文商品名称、参数与图片生成标题和文案并排查违禁词",
		"projectKey": "jd_graphic",
	})
	if okAgentRec.Code != http.StatusOK {
		t.Fatalf("jdLead 在 jd_graphic 运行 Agent 失败: %d %s", okAgentRec.Code, okAgentRec.Body.String())
	}
	var okAgentResp struct {
		Data agentRunResponse `json:"data"`
	}
	_ = json.Unmarshal(okAgentRec.Body.Bytes(), &okAgentResp)
	if len(okAgentResp.Data.ActivatedSkills) == 0 || okAgentResp.Data.ActivatedSkills[0].SkillCode != "jd-seed-copywriting" {
		t.Fatalf("jd_graphic 上下文应激活 jd-seed-copywriting，实际=%+v", okAgentResp.Data.ActivatedSkills)
	}

	// 管理员或他线人员即使在 global / meituan_novel / jd_video 上下文下，自动路由不得激活 jd-seed-copywriting，显式指定 skillId 返回 403
	for _, badCtx := range []string{"global", "meituan_novel", "jd_video"} {
		autoRec := doJSONRequest(t, handler, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
			"prompt":     "帮我写京东图文标题和种草文案并检查违禁词",
			"projectKey": badCtx,
		})
		if autoRec.Code != http.StatusOK {
			t.Fatalf("admin agent auto run (%s) unexpected status %d: %s", badCtx, autoRec.Code, autoRec.Body.String())
		}
		var resp struct {
			Data agentRunResponse `json:"data"`
		}
		_ = json.Unmarshal(autoRec.Body.Bytes(), &resp)
		for _, act := range resp.Data.ActivatedSkills {
			if act.SkillCode == "jd-seed-copywriting" {
				t.Fatalf("上下文 %s 自动路由泄露并激活了 jd-seed-copywriting!", badCtx)
			}
		}

		explicitRec := doJSONRequest(t, handler, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
			"prompt":     "强制调用京东图文技能",
			"projectKey": badCtx,
			"skillId":    skillID,
		})
		if explicitRec.Code != http.StatusForbidden {
			t.Fatalf("上下文 %s 显式传 skillId 调用京东图文技能应返回 403，实际=%d %s", badCtx, explicitRec.Code, explicitRec.Body.String())
		}
	}

	// 其他项目负责人显式指定 skillId 尝试跨项目访问应返回 403
	crossUserRec := doJSONRequest(t, handler, http.MethodPost, "/api/datacenter/agent/run", tokNovelLead, map[string]any{
		"prompt":     "跨项目调用京东图文技能",
		"projectKey": "meituan_novel",
		"skillId":    skillID,
	})
	if crossUserRec.Code != http.StatusForbidden {
		t.Fatalf("novelLead 显式调用 jd_graphic Skill 应返回 403，实际=%d %s", crossUserRec.Code, crossUserRec.Body.String())
	}
}

func TestMigrateLegacyJdSeedCopywritingSkillName(t *testing.T) {
	cfg := store.Config{DBPath: filepath.Join(t.TempDir(), "legacy-skill.db")}
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		t.Fatalf("open initial store failed: %v", err)
	}
	legacyID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:   "jd-seed-copywriting",
		Name:        "京东种草标题与文案生成及合规质检",
		ScopeType:   "project",
		ProjectKeys: []string{"jd_graphic"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("save legacy skill failed: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close initial store failed: %v", err)
	}

	reopened, err := store.NewWithConfig(cfg)
	if err != nil {
		t.Fatalf("reopen store failed: %v", err)
	}
	sk, err := reopened.GetCenterSkill(legacyID)
	if err != nil || sk == nil {
		_ = reopened.Close()
		t.Fatalf("get migrated skill failed: %v", err)
	}
	if sk.Name != "标题文案生成" {
		_ = reopened.Close()
		t.Fatalf("重启后旧技能名称应自动升级为「标题文案生成」，实际=%q", sk.Name)
	}

	// 验证管理员后续自定义名称不会被启动迁移覆盖
	sk.Name = "自定义文案技能"
	if _, err := reopened.SaveCenterSkill(*sk); err != nil {
		_ = reopened.Close()
		t.Fatalf("save custom skill name failed: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened store failed: %v", err)
	}

	reopened2, err := store.NewWithConfig(cfg)
	if err != nil {
		t.Fatalf("reopen2 store failed: %v", err)
	}
	defer reopened2.Close()
	customSk, err := reopened2.GetCenterSkill(legacyID)
	if err != nil || customSk == nil {
		t.Fatalf("get custom skill failed: %v", err)
	}
	if customSk.Name != "自定义文案技能" {
		t.Fatalf("自定义名称不应被迁移覆盖，实际=%q", customSk.Name)
	}
}
