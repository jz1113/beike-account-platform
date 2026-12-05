package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func readZipEntriesMap(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("解析 zip 失败: %v", err)
	}
	out := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, oErr := f.Open()
		if oErr != nil {
			t.Fatalf("打开 zip 内文件 %s 失败: %v", f.Name, oErr)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func TestSmartImageFilterSkillMountIsolationAndManifestDownload(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	for _, pk := range []string{"jd_graphic", "jd_video", "meituan_novel", "quark_account"} {
		if _, err := st.UpdateProjectAiConfig(pk, true, []string{"multimodal", "image", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
			t.Fatalf("enable ai for %s failed: %v", pk, err)
		}
	}

	adminUser, _ := st.CreateUser(model.User{Username: "flt_admin", Nickname: "超管", Role: "admin", BizLine: "meituan_novel", Status: 1}, "Pass1234!")
	jdLead, _ := st.CreateUser(model.User{Username: "flt_jd_lead", Nickname: "京东图文负责人", Role: "biz_lead", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"}, Status: 1}, "Pass1234!")
	jdVideoLead, _ := st.CreateUser(model.User{Username: "flt_jdv_lead", Nickname: "京东视频负责人", Role: "biz_lead", BizLine: "jd_video", AllowedProjects: []string{"jd_video"}, Status: 1}, "Pass1234!")
	novelLead, _ := st.CreateUser(model.User{Username: "flt_novel_lead", Nickname: "美团负责人", Role: "biz_lead", BizLine: "meituan_novel", AllowedProjects: []string{"meituan_novel"}, Status: 1}, "Pass1234!")
	quarkLead, _ := st.CreateUser(model.User{Username: "flt_quark_lead", Nickname: "夸克负责人", Role: "biz_lead", BizLine: "quark_account", AllowedProjects: []string{"quark_account"}, Status: 1}, "Pass1234!")

	tokAdmin := mustSignToken(t, jwtSecret, adminUser)
	tokJdLead := mustSignToken(t, jwtSecret, jdLead)
	tokJdVideoLead := mustSignToken(t, jwtSecret, jdVideoLead)
	tokNovelLead := mustSignToken(t, jwtSecret, novelLead)
	tokQuarkLead := mustSignToken(t, jwtSecret, quarkLead)

	// 1. 幂等初始化挂载「智能筛图」Skill
	skillID, err := EnsureBuiltinCenterSkills(st, "系统测试")
	if err != nil || skillID <= 0 {
		t.Fatalf("EnsureBuiltinCenterSkills failed: id=%d err=%v", skillID, err)
	}
	sk, err := st.GetCenterSkill(skillID)
	if err != nil || sk == nil {
		t.Fatalf("GetCenterSkill failed: %v", err)
	}
	if sk.SkillCode != SkillCodeJdSmartImageFilter || sk.Name != "智能筛图" {
		t.Fatalf("Skill 元数据异常: %+v", sk)
	}
	if len(sk.ProjectKeys) != 2 || sk.ProjectKeys[0] != "jd_graphic" || sk.ProjectKeys[1] != "jd_video" {
		t.Fatalf("期望适用项目为 [jd_graphic jd_video]，实际=%v", sk.ProjectKeys)
	}
	if sk.FileCount != 4 || sk.EnvStatus != "ready" {
		t.Fatalf("期望 4 个文件且环境就绪，实际 fileCount=%d envStatus=%s", sk.FileCount, sk.EnvStatus)
	}

	// 二次执行 EnsureBuiltinCenterSkills 不得覆盖人工修改的正文
	sk.PromptContent = "CUSTOM_SMART_FILTER_OVERRIDE"
	if _, sErr := st.SaveCenterSkill(*sk); sErr != nil {
		t.Fatalf("SaveCenterSkill failed: %v", sErr)
	}
	if _, eErr := EnsureBuiltinCenterSkills(st, "系统测试"); eErr != nil {
		t.Fatalf("二次 EnsureBuiltinCenterSkills failed: %v", eErr)
	}
	reloaded, _ := st.GetCenterSkill(skillID)
	if reloaded.PromptContent != "CUSTOM_SMART_FILTER_OVERRIDE" {
		t.Fatalf("二次幂等初始化覆盖了人工修改的 PromptContent: %s", reloaded.PromptContent)
	}

	// 2. 验证可见性与项目隔离（jd_graphic / jd_video / admin 可见且可下载；meituan_novel / quark_account 不可见且下载 403）
	skillIDStr := strconv.FormatInt(skillID, 10)
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"admin", tokAdmin},
		{"jd_graphic_lead", tokJdLead},
		{"jd_video_lead", tokJdVideoLead},
	} {
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills", tc.tok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET /api/datacenter/skills failed: %d", tc.name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), SkillCodeJdSmartImageFilter) {
			t.Fatalf("%s 应能在 Skill总控 看到 %s", tc.name, SkillCodeJdSmartImageFilter)
		}
	}
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"meituan_novel_lead", tokNovelLead},
		{"quark_lead", tokQuarkLead},
	} {
		rec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills", tc.tok, nil)
		if strings.Contains(rec.Body.String(), SkillCodeJdSmartImageFilter) {
			t.Fatalf("%s 不应看到京东专属技能 %s", tc.name, SkillCodeJdSmartImageFilter)
		}
		dlDenied := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills/"+skillIDStr+"/download", tc.tok, nil)
		if dlDenied.Code != http.StatusForbidden {
			t.Fatalf("%s 下载京东专属技能包应返回 403，实际=%d", tc.name, dlDenied.Code)
		}
	}

	// 3. 验证运行时上下文加载与文案 Skill 隔离
	if prompt, _, pErr := srv.resolveProjectSkillPrompt("jd_graphic", SkillCodeJdSmartImageFilter, jdSmartImageFilterAllowedProjects, ""); pErr != nil || !strings.Contains(prompt, "CUSTOM_SMART_FILTER_OVERRIDE") || !strings.Contains(prompt, "分品类候选图甄别细则") {
		t.Fatalf("jd_graphic 加载智能筛图 Skill 失败: err=%v len=%d", pErr, len(prompt))
	}
	if prompt, _, pErr := srv.resolveProjectSkillPrompt("jd_video", SkillCodeJdSmartImageFilter, jdSmartImageFilterAllowedProjects, ""); pErr != nil || !strings.Contains(prompt, "CUSTOM_SMART_FILTER_OVERRIDE") {
		t.Fatalf("jd_video 加载智能筛图 Skill 失败: err=%v", pErr)
	}
	if _, _, pErr := srv.resolveProjectSkillPrompt("meituan_novel", SkillCodeJdSmartImageFilter, jdSmartImageFilterAllowedProjects, ""); pErr == nil {
		t.Fatalf("meituan_novel 越权调用智能筛图 Skill 应返回错误")
	}

	// 即使同时存在 jd-smart-image-filter，图文策划默认 Skill 仍只能命中 jd-seed-copywriting
	copyRecord := model.CenterSkill{
		SkillCode:     SkillCodeJdSeedCopywriting,
		Name:          "标题文案生成",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		PromptContent: "COPYWRITING_ONLY_MARKER",
		Enabled:       true,
	}
	if allNow, lErr := st.ListCenterSkills(); lErr == nil {
		for _, item := range allNow {
			if strings.EqualFold(item.SkillCode, SkillCodeJdSeedCopywriting) {
				copyRecord = item
				copyRecord.PromptContent = "COPYWRITING_ONLY_MARKER"
				break
			}
		}
	}
	if _, cErr := st.SaveCenterSkill(copyRecord); cErr != nil {
		t.Fatalf("save copywriting skill failed: %v", cErr)
	}
	if copyPrompt := srv.resolveJdGraphicSkillPrompt(0); !strings.Contains(copyPrompt, "COPYWRITING_ONLY_MARKER") || strings.Contains(copyPrompt, "CUSTOM_SMART_FILTER_OVERRIDE") {
		t.Fatalf("默认图文文案 Skill 误选中或混入了智能筛图: %s", copyPrompt)
	}

	// 停用「智能筛图」Skill 后，FilterOneJdSkuWithAI 必须立即拒绝执行
	reloaded.Enabled = false
	_, _ = st.SaveCenterSkill(*reloaded)
	_, _, _, _, _, disabledErr := srv.FilterOneJdSkuWithAI(context.Background(), &model.JdSkuPoolItem{ID: 1, SkuID: "10001"}, "", "tester", "127.0.0.1")
	if !isSkillDisabledOrForbiddenErr(disabledErr) {
		t.Fatalf("停用智能筛图 Skill 后应立即拦截执行，实际 err=%v", disabledErr)
	}
	reloaded.Enabled = true
	_, _ = st.SaveCenterSkill(*reloaded)

	// 4. 下载主控技能包 .zip，验证内含 TOOLS_CHECKLIST.md 与 TOOLS_MANIFEST.json
	dlRec := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/skills/"+skillIDStr+"/download", tokJdLead, nil)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("下载智能筛图技能包失败: %d %s", dlRec.Code, dlRec.Body.String())
	}
	entries := readZipEntriesMap(t, dlRec.Body.Bytes())
	manifestRaw, hasManifest := entries[SkillCodeJdSmartImageFilter+"/TOOLS_MANIFEST.json"]
	checklistRaw, hasChecklist := entries[SkillCodeJdSmartImageFilter+"/TOOLS_CHECKLIST.md"]
	if !hasManifest || !hasChecklist {
		t.Fatalf("下载包缺少 TOOLS_MANIFEST.json 或 TOOLS_CHECKLIST.md，keys=%v", keysOfStringMap(entries))
	}
	if !strings.Contains(checklistRaw, "run_skill_script") || !strings.Contains(checklistRaw, "python3") {
		t.Fatalf("TOOLS_CHECKLIST.md 缺少预期的 tool/bin 说明: %s", checklistRaw)
	}
	var manifestDoc skillToolManifestDoc
	if uErr := json.Unmarshal([]byte(manifestRaw), &manifestDoc); uErr != nil {
		t.Fatalf("解析 TOOLS_MANIFEST.json 失败: %v", uErr)
	}
	if manifestDoc.SkillCode != SkillCodeJdSmartImageFilter || len(manifestDoc.BuiltinTools) != 1 || manifestDoc.BuiltinTools[0].Name != "run_skill_script" {
		t.Fatalf("TOOLS_MANIFEST.json 内容不符预期: %+v", manifestDoc)
	}

	// 5. 下载系统内置技能包（beike-item-multiview），验证含 7 个宿主 tools 清单
	builtinDl := doJSONRequest(t, handler, http.MethodGet, "/api/datacenter/builtin-skills/beike-item-multiview/download", tokAdmin, nil)
	if builtinDl.Code != http.StatusOK {
		t.Fatalf("下载内置技能包失败: %d %s", builtinDl.Code, builtinDl.Body.String())
	}
	bEntries := readZipEntriesMap(t, builtinDl.Body.Bytes())
	bManifestRaw, okBMan := bEntries["beike-item-multiview/TOOLS_MANIFEST.json"]
	bCheckRaw, okBChk := bEntries["beike-item-multiview/TOOLS_CHECKLIST.md"]
	if !okBMan || !okBChk || bEntries["beike-item-multiview/SKILL.md"] == "" {
		t.Fatalf("内置技能下载包文件缺失: %v", keysOfStringMap(bEntries))
	}
	var bMan skillToolManifestDoc
	if uErr := json.Unmarshal([]byte(bManifestRaw), &bMan); uErr != nil {
		t.Fatalf("解析内置技能 TOOLS_MANIFEST.json 失败: %v", uErr)
	}
	if len(bMan.BuiltinTools) != 7 || !strings.Contains(bCheckRaw, "parse_product_url") || !strings.Contains(bCheckRaw, "prepare_canvas_drafts") {
		t.Fatalf("内置技能清单未完整包含 7 个 tools: len=%d checklist=%s", len(bMan.BuiltinTools), bCheckRaw)
	}

	// 6. 验证将导出的 zip 重新上传创建新技能时，不会将 TOOLS_CHECKLIST.md / TOOLS_MANIFEST.json 重复写入磁盘文件树
	var upBody bytes.Buffer
	mw := multipart.NewWriter(&upBody)
	_ = mw.WriteField("skillCode", "jd-smart-filter-roundtrip")
	_ = mw.WriteField("scopeType", "project")
	_ = mw.WriteField("projectKeys", `["jd_graphic","jd_video"]`)
	_ = mw.WriteField("version", "1.0.1")
	fw, _ := mw.CreateFormFile("file", "jd-smart-image-filter.zip")
	_, _ = fw.Write(dlRec.Body.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/datacenter/skills", &upBody)
	upReq.Header.Set("Authorization", "Bearer "+tokAdmin)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	handler.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("复传导出 zip 失败: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	if upResp.Data.FileCount != 4 {
		t.Fatalf("复传导出 zip 后文件数应保持 4（跳过清单自动生成文件），实际=%d files=%+v", upResp.Data.FileCount, upResp.Data.Files)
	}
}

func keysOfStringMap(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
