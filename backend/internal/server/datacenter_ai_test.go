package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"meituan-novel-backend/internal/model"
)

func doJSONRequest(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body failed: %v", err)
		}
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAiCenterPermissionsAndCrossDeptIsolation(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 创建平台超管、京东图文负责人、普通上传员、外部供应商主管
	adminUser, err := st.CreateUser(model.User{
		Username: "ai_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	jdLead, err := st.CreateUser(model.User{
		Username:        "jd_lead",
		Nickname:        "京东图文负责人",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdLead failed: %v", err)
	}
	jdUploader, err := st.CreateUser(model.User{
		Username:        "jd_uploader",
		Nickname:        "京东上传员",
		Role:            "biz_uploader",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdUploader failed: %v", err)
	}
	orgID, _ := st.SaveQuarkOrg(model.QuarkOrg{Name: "测试外部机构", Kind: "SUPPLIER", Active: true})
	supLead, err := st.CreateUser(model.User{
		Username: "sup_lead",
		Nickname: "外部供应商主管",
		Role:     "biz_lead",
		BizLine:  "quark_supplier",
		OrgID:    orgID,
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create supLead failed: %v", err)
	}

	tokAdmin := makeAuthToken(t, secret, adminUser)
	tokJdLead := makeAuthToken(t, secret, jdLead)
	tokJdUploader := makeAuthToken(t, secret, jdUploader)
	tokSupLead := makeAuthToken(t, secret, supLead)

	// 1. 外部供应商和普通上传员不得访问 AI 效能中心
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"uploader", tokJdUploader},
		{"supplier_lead", tokSupLead},
	} {
		rec := doJSONRequest(t, h, http.MethodGet, "/api/datacenter/skills", tc.tok, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s 访问 AI效能中心应返回 403，实际=%d", tc.name, rec.Code)
		}
	}

	// 2. 超管创建全局通用 AI 数据库资产 + 夸克专属 AI 数据库资产
	recMatGlobal := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/materials", tokAdmin, map[string]any{
		"title":     "全平台通用文案安全词库",
		"assetCode": "mat-global-safe",
		"scopeType": "global",
		"category":  "审核规则与词包",
		"content":   "全平台严禁出现虚假承诺、绝对化用语如第一、最便宜。",
	})
	if recMatGlobal.Code != http.StatusOK {
		t.Fatalf("超管创建全局资产失败: %d %s", recMatGlobal.Code, recMatGlobal.Body.String())
	}

	recMatQuark := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/materials", tokAdmin, map[string]any{
		"title":       "夸克高价值判定准则",
		"assetCode":   "mat-quark-hv",
		"scopeType":   "project",
		"projectKeys": []string{"quark_account"},
		"category":    "SOP作业规范",
		"content":     "夸克账号粉丝需达标且垂直度高。",
	})
	if recMatQuark.Code != http.StatusOK {
		t.Fatalf("超管创建夸克资产失败: %d %s", recMatQuark.Code, recMatQuark.Body.String())
	}

	// 3. 京东负责人不可创建全局资产、不可创建夸克项目资产
	recDenyGlobal := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/materials", tokJdLead, map[string]any{
		"title":     "越权全局资产",
		"scopeType": "global",
		"content":   "deny",
	})
	if recDenyGlobal.Code != http.StatusForbidden {
		t.Fatalf("业务线负责人创建 global 资产应返回 403，实际=%d", recDenyGlobal.Code)
	}
	recDenyQuark := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/materials", tokJdLead, map[string]any{
		"title":       "越权夸克资产",
		"scopeType":   "project",
		"projectKeys": []string{"quark_account"},
		"content":     "deny",
	})
	if recDenyQuark.Code != http.StatusForbidden {
		t.Fatalf("京东负责人创建 quark_account 资产应返回 403，实际=%d", recDenyQuark.Code)
	}

	// 4. 京东负责人创建京东图文专属资产，并验证列表只看到 global + jd_graphic（看不到 quark_account）
	recJdMat := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/materials", tokJdLead, map[string]any{
		"title":       "京东图文违禁词与改写SOP",
		"assetCode":   "mat-jd-sop",
		"scopeType":   "project",
		"projectKeys": []string{"jd_graphic"},
		"category":    "SOP作业规范",
		"tags":        "京东图文,违禁词,改写",
		"content":     "京东图文推广禁止出现绝对化词汇，标题控制在25字以内，需突出商品核心卖点。",
	})
	if recJdMat.Code != http.StatusOK {
		t.Fatalf("京东负责人创建本业务资产失败: %d %s", recJdMat.Code, recJdMat.Body.String())
	}
	var jdMatResp struct {
		Data model.CenterMaterial `json:"data"`
	}
	_ = json.Unmarshal(recJdMat.Body.Bytes(), &jdMatResp)

	recListJd := doJSONRequest(t, h, http.MethodGet, "/api/datacenter/materials", tokJdLead, nil)
	var listMatResp struct {
		Data []model.CenterMaterial `json:"data"`
	}
	_ = json.Unmarshal(recListJd.Body.Bytes(), &listMatResp)
	for _, m := range listMatResp.Data {
		if m.AssetCode == "mat-quark-hv" {
			t.Fatalf("京东负责人列表泄露了夸克专属资产")
		}
	}
	if len(listMatResp.Data) != 2 {
		t.Fatalf("京东负责人应看到 2 条资产（global + jd_graphic），实际=%d", len(listMatResp.Data))
	}

	// 5. 京东负责人创建 jd_graphic 专属 Skill 并绑定 AI 数据库资产，验证反向引用计数与 Agent 自动路由
	recSkill := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokJdLead, map[string]any{
		"name":              "京东图文违禁词预审助手",
		"skillCode":         "jd-graphic-precheck",
		"scopeType":         "project",
		"projectKeys":       []string{"jd_graphic"},
		"triggerDesc":       "当需要审核京东图文文案合规性、违禁词检查或改写标题时自动触发",
		"autoInvoke":        true,
		"linkedMaterialIds": []int64{jdMatResp.Data.ID},
		"builtinTools":      []string{"search_ai_database"},
		"promptContent":     "请依据绑定的京东图文 SOP 对用户提交的图文内容执行违禁词检查并输出修改建议。",
		"enabled":           true,
	})
	if recSkill.Code != http.StatusOK {
		t.Fatalf("京东负责人创建 Skill 失败: %d %s", recSkill.Code, recSkill.Body.String())
	}

	// 验证 AI 数据库资产列表已正确显示 LinkedSkillCount = 1
	recMatAfter := doJSONRequest(t, h, http.MethodGet, "/api/datacenter/materials", tokJdLead, nil)
	_ = json.Unmarshal(recMatAfter.Body.Bytes(), &listMatResp)
	foundLinked := false
	for _, m := range listMatResp.Data {
		if m.ID == jdMatResp.Data.ID && m.LinkedSkillCount == 1 && len(m.LinkedSkillNames) == 1 {
			foundLinked = true
		}
	}
	if !foundLinked {
		t.Fatalf("未统计到 AI 数据库资产的 LinkedSkillCount")
	}

	// 6. 验证内部小 Agent 自动意图路由命中 jd-graphic-precheck 并联动检索 AI 数据库
	recAgent := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tokJdLead, map[string]any{
		"prompt":     "请帮我检查这条京东图文推广标题的违禁词并按规范改写",
		"projectKey": "jd_graphic",
	})
	if recAgent.Code != http.StatusOK {
		t.Fatalf("Agent 运行接口返回异常: %d %s", recAgent.Code, recAgent.Body.String())
	}
	var agentResp struct {
		Data agentRunResponse `json:"data"`
	}
	_ = json.Unmarshal(recAgent.Body.Bytes(), &agentResp)
	if len(agentResp.Data.ActivatedSkills) == 0 || agentResp.Data.ActivatedSkills[0].SkillCode != "jd-graphic-precheck" {
		t.Fatalf("Agent 未能自动路由命中 jd-graphic-precheck，实际=%+v", agentResp.Data.ActivatedSkills)
	}
	if len(agentResp.Data.ReferencedMaterials) == 0 {
		t.Fatalf("Agent 未能联动检索 AI 数据库资产")
	}
}

func TestSkillZipUploadProvisionAndCleanup(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "zip_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	tokAdmin := makeAuthToken(t, secret, adminUser)

	// 构造包含 SKILL.md（声明 system_bins: [python3]）和 scripts/check.py 的标准 .zip 包
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("demo-skill/SKILL.md")
	_, _ = f1.Write([]byte(`---
name: 脚本自检技能
description: 测试zip解压与环境自动配置
when_to_use: 运行python自检脚本
builtin_tools: [search_ai_database, run_skill_script]
system_bins: [python3]
---
# 脚本自检技能
运行 scripts/check.py。
`))
	f2, _ := zw.Create("demo-skill/scripts/check.py")
	_, _ = f2.Write([]byte("print('skill-script-ok')\n"))
	_ = zw.Close()

	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	_ = mw.WriteField("scopeType", "global")
	_ = mw.WriteField("version", "v1.2.0")
	fw, _ := mw.CreateFormFile("file", "demo-skill.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/datacenter/skills", &bodyBuf)
	req.Header.Set("Authorization", "Bearer "+tokAdmin)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传 zip 技能包失败: %d %s", rec.Code, rec.Body.String())
	}
	var saveResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &saveResp)
	sk := saveResp.Data
	if sk.Name != "脚本自检技能" || sk.FileCount != 2 || sk.ScopeType != "global" {
		t.Fatalf("解析 zip 元数据异常: %+v", sk)
	}

	// 同步执行一次环境装配与工具探针校验
	if err := srv.provisionSkillSync(sk.ID); err != nil {
		t.Fatalf("provisionSkillSync failed: %v", err)
	}
	updated, err := st.GetCenterSkill(sk.ID)
	if err != nil || updated == nil {
		t.Fatalf("GetCenterSkill failed: %v", err)
	}
	if updated.EnvStatus != "ready" {
		t.Fatalf("期望环境装配状态为 ready，实际=%s log=%s", updated.EnvStatus, updated.EnvLog)
	}
	if updated.EnvDir == "" {
		t.Fatalf("期望记录独立 EnvDir")
	}

	// 删除 Skill 后确认 StorageDir 与 EnvDir 一并清理
	recDel := doJSONRequest(t, h, http.MethodDelete, "/api/datacenter/skills/"+jsonInt(sk.ID), tokAdmin, nil)
	if recDel.Code != http.StatusOK {
		t.Fatalf("删除 Skill 失败: %d", recDel.Code)
	}
	if _, err := os.Stat(updated.EnvDir); !os.IsNotExist(err) {
		t.Fatalf("删除 Skill 后未清理服务器隔离环境目录 %s", updated.EnvDir)
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAdminOperationLogsIncludesApiCalls(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "logs_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	tokAdmin := makeAuthToken(t, secret, adminUser)

	// 写入 1 条平台接口拉取日志 + 1 条 AI 外部模型调用日志
	if err := st.InsertPullLog(model.PullLog{
		Direction:  "inbound",
		ScopeType:  "project",
		Channel:    "美团-小说业务",
		Endpoint:   "/sign/book/list",
		ClientIP:   "10.0.0.8",
		SignValid:  false,
		StatusCode: 401,
		Message:    "缺少 sign 签名参数",
		DurationMs: 3,
	}); err != nil {
		t.Fatalf("insert platform pull log failed: %v", err)
	}
	if err := st.InsertPullLog(model.PullLog{
		Direction:  "outbound",
		ScopeType:  "global",
		Channel:    "外部模型-Comfly",
		Endpoint:   "/v1/chat/completions",
		ModelName:  "gpt-6.2-sol",
		TaskID:     "task-ai-001",
		ClientIP:   "127.0.0.1",
		SignValid:  true,
		StatusCode: 200,
		Message:    "多模态调用成功",
		DurationMs: 420,
	}); err != nil {
		t.Fatalf("insert ai pull log failed: %v", err)
	}

	// 1. category=api 返回两条
	recAll := doJSONRequest(t, h, http.MethodGet, "/api/admin/operation-logs?category=api", tokAdmin, nil)
	if recAll.Code != http.StatusOK {
		t.Fatalf("query api logs failed: %d %s", recAll.Code, recAll.Body.String())
	}
	var allResp struct {
		Data model.AdminOperationLogPage `json:"data"`
	}
	_ = json.Unmarshal(recAll.Body.Bytes(), &allResp)
	if allResp.Data.Total != 2 || len(allResp.Data.Items) != 2 {
		t.Fatalf("expected 2 api logs, got total=%d len=%d", allResp.Data.Total, len(allResp.Data.Items))
	}

	// 2. category=api_platform 仅返回美团平台接口日志
	recPlat := doJSONRequest(t, h, http.MethodGet, "/api/admin/operation-logs?category=api_platform", tokAdmin, nil)
	var platResp struct {
		Data model.AdminOperationLogPage `json:"data"`
	}
	_ = json.Unmarshal(recPlat.Body.Bytes(), &platResp)
	if platResp.Data.Total != 1 || len(platResp.Data.Items) != 1 || platResp.Data.Items[0].Category != "api_platform" || platResp.Data.Items[0].BizLine != "meituan_novel" {
		t.Fatalf("unexpected api_platform filter result: %+v", platResp.Data)
	}

	// 3. category=api_ai 仅返回 AI 接口日志
	recAi := doJSONRequest(t, h, http.MethodGet, "/api/admin/operation-logs?category=api_ai", tokAdmin, nil)
	var aiResp struct {
		Data model.AdminOperationLogPage `json:"data"`
	}
	_ = json.Unmarshal(recAi.Body.Bytes(), &aiResp)
	if aiResp.Data.Total != 1 || len(aiResp.Data.Items) != 1 || aiResp.Data.Items[0].Category != "api_ai" || aiResp.Data.Items[0].BizLine != "ai_gateway" {
		t.Fatalf("unexpected api_ai filter result: %+v", aiResp.Data)
	}
}

func TestProjectAiToggleAndMultiCapabilities(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "proj_ai_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	quarkLead, err := st.CreateUser(model.User{
		Username:        "proj_quark_lead",
		Nickname:        "夸克负责人",
		Role:            "biz_lead",
		BizLine:         "quark_account",
		AllowedProjects: []string{"quark_account"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create quarkLead failed: %v", err)
	}
	jdLead, err := st.CreateUser(model.User{
		Username:        "proj_jd_lead",
		Nickname:        "京东负责人",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdLead failed: %v", err)
	}

	tokAdmin := makeAuthToken(t, secret, adminUser)
	tokQuark := makeAuthToken(t, secret, quarkLead)
	tokJd := makeAuthToken(t, secret, jdLead)

	// 1. 验证 GET /api/datacenter/projects 返回 4 个项目及默认多选能力（jd_video 含 video）
	recProj := doJSONRequest(t, h, http.MethodGet, "/api/datacenter/projects", tokAdmin, nil)
	if recProj.Code != http.StatusOK {
		t.Fatalf("list projects failed: %d %s", recProj.Code, recProj.Body.String())
	}
	var projResp struct {
		Data []model.AiProjectConfigSummary `json:"data"`
	}
	_ = json.Unmarshal(recProj.Body.Bytes(), &projResp)
	if len(projResp.Data) != 4 {
		t.Fatalf("expected 4 projects, got %d", len(projResp.Data))
	}
	jdVideoHasVideo := false
	for _, p := range projResp.Data {
		if p.ProjectKey == "jd_video" && projectHasCap(p.AiCapabilities, "video") && p.AiEnabled {
			jdVideoHasVideo = true
		}
	}
	if !jdVideoHasVideo {
		t.Fatalf("jd_video should default to aiEnabled=true with video capability: %+v", projResp.Data)
	}

	// 2. 验证非超管修改项目 AI 配置返回 403
	recDeny := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/projects/jd_graphic", tokJd, map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "video"},
	})
	if recDeny.Code != http.StatusForbidden {
		t.Fatalf("non-admin PUT /api/datacenter/projects should return 403, got %d", recDeny.Code)
	}

	// 3. 超管关闭 quark_account 的 AI 开关
	recClose := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/projects/quark_account", tokAdmin, map[string]any{
		"aiEnabled":      false,
		"aiCapabilities": []string{"multimodal"},
		"aiRemark":       "暂不启用AI",
	})
	if recClose.Code != http.StatusOK {
		t.Fatalf("close quark_account AI failed: %d %s", recClose.Code, recClose.Body.String())
	}

	// 关闭后：给 quark_account 新建 Skill 返回 400
	recSkillDenied := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokAdmin, map[string]any{
		"name":          "夸克禁用测试",
		"skillCode":     "quark-disabled-test",
		"scopeType":     "project",
		"projectKeys":   []string{"quark_account"},
		"promptContent": "test",
		"enabled":       true,
	})
	if recSkillDenied.Code != http.StatusBadRequest {
		t.Fatalf("creating skill for disabled project should return 400, got %d %s", recSkillDenied.Code, recSkillDenied.Body.String())
	}

	// 关闭后：quark_account 运行 Agent 返回 403
	recAgentAdmin := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
		"prompt":     "检查夸克账号",
		"projectKey": "quark_account",
	})
	if recAgentAdmin.Code != http.StatusForbidden {
		t.Fatalf("running agent for disabled project should return 403, got %d %s", recAgentAdmin.Code, recAgentAdmin.Body.String())
	}

	// 关闭后：仅负责 quark_account 的负责人 /api/currentUser 中 aiEnabledProjects 为空，且访问 /api/datacenter/skills 返回 403
	recMe := doJSONRequest(t, h, http.MethodGet, "/api/currentUser", tokQuark, nil)
	if recMe.Code != http.StatusOK {
		t.Fatalf("currentUser failed: %d", recMe.Code)
	}
	var meResp struct {
		Data struct {
			AiEnabledProjects []string `json:"aiEnabledProjects"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recMe.Body.Bytes(), &meResp)
	if len(meResp.Data.AiEnabledProjects) != 0 {
		t.Fatalf("expected empty aiEnabledProjects for quarkLead, got %v", meResp.Data.AiEnabledProjects)
	}
	recQuarkSkills := doJSONRequest(t, h, http.MethodGet, "/api/datacenter/skills", tokQuark, nil)
	if recQuarkSkills.Code != http.StatusForbidden {
		t.Fatalf("quarkLead accessing skills when AI disabled should return 403, got %d", recQuarkSkills.Code)
	}

	// 4. 超管更新 jd_video 为多选能力 ["multimodal", "video"] 及项目分辨率尺寸规格并持久化验证
	recUpd := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/projects/jd_video", tokAdmin, map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "video"},
		"aiConfig": map[string]any{
			"chatModel":        "gpt-6.2-sol",
			"videoModel":       "doubao-seedance-2.5",
			"videoResolution":  "480P",
			"videoAspectRatio": "9:16",
			"videoDuration":    8,
			"videoAudio":       true,
		},
		"aiRemark": "仅保留文本推理与视频生成",
	})
	if recUpd.Code != http.StatusOK {
		t.Fatalf("update jd_video failed: %d %s", recUpd.Code, recUpd.Body.String())
	}
	var updResp struct {
		Data model.BizProjectRegistryItem `json:"data"`
	}
	_ = json.Unmarshal(recUpd.Body.Bytes(), &updResp)
	if len(updResp.Data.AiCapabilities) != 2 || !projectHasCap(updResp.Data.AiCapabilities, "multimodal") || !projectHasCap(updResp.Data.AiCapabilities, "video") {
		t.Fatalf("unexpected updated capabilities for jd_video: %+v", updResp.Data.AiCapabilities)
	}
	if updResp.Data.AiConfig.VideoResolution != "480P" || updResp.Data.AiConfig.VideoAspectRatio != "9:16" || updResp.Data.AiConfig.VideoDuration != 8 {
		t.Fatalf("unexpected updated aiConfig for jd_video: %+v", updResp.Data.AiConfig)
	}

	// 验证选择 magi-2 时后端自动将分辨率规整为 1080P
	recMagi := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/projects/jd_video", tokAdmin, map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "video"},
		"aiConfig": map[string]any{
			"videoModel":       "magi-2",
			"videoResolution":  "480P",
			"videoAspectRatio": "16:9",
			"videoDuration":    5,
		},
	})
	if recMagi.Code != http.StatusOK {
		t.Fatalf("update jd_video magi-2 failed: %d %s", recMagi.Code, recMagi.Body.String())
	}
	var magiResp struct {
		Data model.BizProjectRegistryItem `json:"data"`
	}
	_ = json.Unmarshal(recMagi.Body.Bytes(), &magiResp)
	if magiResp.Data.AiConfig.VideoResolution != "1080P" {
		t.Fatalf("magi-2 should force project videoResolution=1080P, got %s", magiResp.Data.AiConfig.VideoResolution)
	}

	// jd_graphic 默认无 video 能力，尝试创建带 video 能力的 Skill 应返回 400
	recVidSkillDenied := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokJd, map[string]any{
		"name":          "图文误配视频技能",
		"skillCode":     "jd-graphic-video-err",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"capabilities":  []string{"multimodal", "video"},
		"builtinTools":  []string{"generate_video"},
		"promptContent": "生成视频",
		"enabled":       true,
	})
	if recVidSkillDenied.Code != http.StatusBadRequest {
		t.Fatalf("creating video skill on jd_graphic without video cap should return 400, got %d %s", recVidSkillDenied.Code, recVidSkillDenied.Body.String())
	}

	// jd_graphic 调用视频模态网关应返回 403
	recInvokeDenied := doJSONRequest(t, h, http.MethodPost, "/api/tech/ai/invoke", tokAdmin, map[string]any{
		"modality":   "video",
		"model":      "magi-2",
		"prompt":     "测试视频生成拦截",
		"scopeType":  "project",
		"projectKey": "jd_graphic",
	})
	if recInvokeDenied.Code != http.StatusForbidden {
		t.Fatalf("invoking video modality for jd_graphic without video cap should return 403, got %d %s", recInvokeDenied.Code, recInvokeDenied.Body.String())
	}

	// 验证项目关闭「开放创作工具」后，仅归属该项目的内部员工有效创作工具权限变为 false 且无法签发 SSO 票据
	recStudioClose := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/projects/quark_account", tokAdmin, map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal"},
		"aiConfig": map[string]any{
			"chatModel":             "gpt-6.2-sol",
			"creativeStudioEnabled": false,
		},
	})
	if recStudioClose.Code != http.StatusOK {
		t.Fatalf("close quark_account creativeStudioEnabled failed: %d %s", recStudioClose.Code, recStudioClose.Body.String())
	}
	recQuarkMe := doJSONRequest(t, h, http.MethodGet, "/api/currentUser", tokQuark, nil)
	if recQuarkMe.Code != http.StatusOK {
		t.Fatalf("quark /api/currentUser failed: %d %s", recQuarkMe.Code, recQuarkMe.Body.String())
	}
	var quarkMeResp struct {
		Data struct {
			YuntuEnabled bool `json:"yuntuEnabled"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recQuarkMe.Body.Bytes(), &quarkMeResp)
	if quarkMeResp.Data.YuntuEnabled {
		t.Fatalf("expected quarkLead effective yuntuEnabled=false when creativeStudioEnabled=false")
	}
	recTicketDenied := doJSONRequest(t, h, http.MethodPost, "/api/auth/sso-ticket", tokQuark, nil)
	if recTicketDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on sso-ticket when project creativeStudioEnabled=false, got %d", recTicketDenied.Code)
	}
	recTicketAdmin := doJSONRequest(t, h, http.MethodPost, "/api/auth/sso-ticket", tokAdmin, nil)
	if recTicketAdmin.Code != http.StatusOK {
		t.Fatalf("admin sso-ticket should remain 200 regardless of single project toggle, got %d", recTicketAdmin.Code)
	}
}
