package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func uploadMultipartSkill(
	t *testing.T,
	h http.Handler,
	method, path, token string,
	fields map[string]string,
	fileName string,
	fileBytes []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s failed: %v", k, err)
		}
	}
	if fileName != "" {
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatalf("create form file %s failed: %v", fileName, err)
		}
		if _, err := fw.Write(fileBytes); err != nil {
			t.Fatalf("write form file %s failed: %v", fileName, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer failed: %v", err)
	}
	req := httptest.NewRequest(method, path, &body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBizLeadCannotUploadExecutableSkillOrPackages(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai config failed: %v", err)
	}

	adminUser, err := st.CreateUser(model.User{
		Username: "sec_skill_admin",
		Nickname: "平台超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	jdLead, err := st.CreateUser(model.User{
		Username:        "sec_skill_jd_lead",
		Nickname:        "京东图文主管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdLead failed: %v", err)
	}

	tokAdmin := makeAuthToken(t, secret, adminUser)
	tokLead := makeAuthToken(t, secret, jdLead)

	skillsRoot := filepath.Join(st.DataDir(), "skills")
	countSkillDirs := func() int {
		entries, _ := os.ReadDir(skillsRoot)
		return len(entries)
	}

	// 0. 直接单测 requiresAdminForSkillPayload 判定边界
	if ok, msg := requiresAdminForSkillPayload(model.CenterSkill{BuiltinTools: []string{" RUN_SKILL_SCRIPT "}}, false); !ok || !strings.Contains(msg, "超级管理员") {
		t.Fatalf("run_skill_script 大小写变体应要求超管权限: ok=%v msg=%q", ok, msg)
	}
	if ok, _ := requiresAdminForSkillPayload(model.CenterSkill{Files: []model.SkillFileEntry{{Path: "scripts/tool.mjs"}}}, false); !ok {
		t.Fatalf(".mjs 脚本文件应要求超管权限")
	}
	if ok, _ := requiresAdminForSkillPayload(model.CenterSkill{RequiredTools: []model.SkillToolSpec{{Kind: "pip", Name: "requests"}}}, false); !ok {
		t.Fatalf("pip 依赖应要求超管权限")
	}
	if ok, _ := requiresAdminForSkillPayload(model.CenterSkill{
		SkillCode:    "pure-md-skill",
		BuiltinTools: []string{"search_ai_database"},
		Files:        []model.SkillFileEntry{{Path: "SKILL.md"}, {Path: "docs/guide.txt"}},
	}, false); ok {
		t.Fatalf("纯提示词 Markdown Skill 不应要求超管权限")
	}

	// 1. biz_lead 提交含 builtinTools: ["run_skill_script"] 的 Skill -> 403
	recRunTool := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "越权脚本工具技能",
		"skillCode":     "lead-run-tool",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"builtinTools":  []string{"search_ai_database", "run_skill_script"},
		"promptContent": "# 仅测试",
		"enabled":       true,
	})
	if recRunTool.Code != http.StatusForbidden {
		t.Fatalf("biz_lead 提交 run_skill_script 应返回 403，实际=%d body=%s", recRunTool.Code, recRunTool.Body.String())
	}
	if !strings.Contains(recRunTool.Body.String(), "包含可执行脚本或第三方依赖的 Skill 仅限超级管理员上传与维护") {
		t.Fatalf("403 提示信息不符预期: %s", recRunTool.Body.String())
	}

	// 2. biz_lead 提交含 pipPackages 或 npmPackages 的 Skill -> 403
	recPip := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "越权Pip依赖技能",
		"skillCode":     "lead-pip-pkg",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"pipPackages":   []string{"requests"},
		"promptContent": "# pip 测试",
		"enabled":       true,
	})
	if recPip.Code != http.StatusForbidden {
		t.Fatalf("biz_lead 提交 pipPackages 应返回 403，实际=%d body=%s", recPip.Code, recPip.Body.String())
	}

	recNpm := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "越权Npm依赖技能",
		"skillCode":     "lead-npm-pkg",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"npmPackages":   []string{"xlsx"},
		"promptContent": "# npm 测试",
		"enabled":       true,
	})
	if recNpm.Code != http.StatusForbidden {
		t.Fatalf("biz_lead 提交 npmPackages 应返回 403，实际=%d body=%s", recNpm.Code, recNpm.Body.String())
	}

	// 3. biz_lead 上传 ZIP 包内含 .py / .sh / requirements.txt / frontmatter 注入 -> 403 且磁盘无残留目录
	beforeDirs := countSkillDirs()

	for _, tc := range []struct {
		name  string
		files map[string][]byte
	}{
		{
			name: "zip-with-py",
			files: map[string][]byte{
				"demo/SKILL.md":       []byte("# demo\n"),
				"demo/scripts/run.py": []byte("print('evil')\n"),
			},
		},
		{
			name: "zip-with-sh",
			files: map[string][]byte{
				"demo/SKILL.md": []byte("# demo\n"),
				"demo/run.sh":   []byte("#!/bin/sh\nid\n"),
			},
		},
		{
			name: "zip-with-requirements",
			files: map[string][]byte{
				"demo/SKILL.md":         []byte("# demo\n"),
				"demo/requirements.txt": []byte("openpyxl>=3.1.0\n"),
			},
		},
		{
			name: "zip-with-frontmatter-run-tool",
			files: map[string][]byte{
				"demo/SKILL.md": []byte("---\nname: 伪装纯文本\nbuiltin_tools: [run_skill_script]\n---\n# body\n"),
			},
		},
	} {
		zipBytes := buildTestZipBytes(t, tc.files)
		recZip := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]string{
			"skillCode":   "lead-" + tc.name,
			"scopeType":   "project",
			"projectKeys": `["jd_graphic"]`,
			"version":     "v1.0.0",
		}, tc.name+".zip", zipBytes)
		if recZip.Code != http.StatusForbidden {
			t.Fatalf("%s 应返回 403，实际=%d body=%s", tc.name, recZip.Code, recZip.Body.String())
		}
		if after := countSkillDirs(); after != beforeDirs {
			t.Fatalf("%s 被拒绝后不得残留解压目录: before=%d after=%d", tc.name, beforeDirs, after)
		}
	}

	// 3b. biz_lead 直接上传单文件 .py 或抢注内置 SkillCode -> 403 且磁盘零残留
	recSinglePy := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]string{
		"skillCode":   "lead-single-py",
		"scopeType":   "project",
		"projectKeys": `["jd_graphic"]`,
		"version":     "v1.0.0",
	}, "evil.py", []byte("print('evil')\n"))
	if recSinglePy.Code != http.StatusForbidden {
		t.Fatalf("biz_lead 上传单文件 .py 应返回 403，实际=%d body=%s", recSinglePy.Code, recSinglePy.Body.String())
	}
	if after := countSkillDirs(); after != beforeDirs {
		t.Fatalf("单文件 .py 被拒绝后不得残留目录: before=%d after=%d", beforeDirs, after)
	}

	recBuiltinCode := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "尝试抢注内置编码",
		"skillCode":     SkillCodeJdSmartImageFilter,
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "# 伪装内置技能",
		"enabled":       true,
	})
	if recBuiltinCode.Code != http.StatusForbidden {
		t.Fatalf("biz_lead 抢注内置 SkillCode 应返回 403，实际=%d body=%s", recBuiltinCode.Code, recBuiltinCode.Body.String())
	}

	// 4. biz_lead 提交纯 Markdown 提示词（含普通 .md/.txt/.json 资料）的 Skill -> 200
	pureZip := buildTestZipBytes(t, map[string][]byte{
		"pure-guide/SKILL.md":       []byte("---\nname: 京东图文文案指南\ndescription: 纯文本规范\n---\n# 指南正文\n"),
		"pure-guide/docs/rules.txt": []byte("合规词表说明\n"),
		"pure-guide/meta.json":      []byte(`{"category":"graphic"}`),
	})
	recPureZip := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]string{
		"skillCode":   "lead-pure-guide",
		"scopeType":   "project",
		"projectKeys": `["jd_graphic"]`,
		"version":     "v1.0.0",
	}, "pure-guide.zip", pureZip)
	if recPureZip.Code != http.StatusOK {
		t.Fatalf("biz_lead 上传纯文档 ZIP 应返回 200，实际=%d body=%s", recPureZip.Code, recPureZip.Body.String())
	}
	var pureSaveResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(recPureZip.Body.Bytes(), &pureSaveResp)

	// 4b. biz_lead 编辑自己的纯文档 Skill 时往 promptContent frontmatter 偷偷塞入 python_packages / pip_packages -> 403 且不破坏原磁盘 SKILL.md
	if pureSaveResp.Data.ID > 0 {
		pureIDStr := strconv.FormatInt(pureSaveResp.Data.ID, 10)
		for _, fmKey := range []string{"python_packages", "pip_packages"} {
			recPoisonFM := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/skills/"+pureIDStr, tokLead, map[string]any{
				"name":          "京东图文文案指南",
				"skillCode":     "lead-pure-guide",
				"scopeType":     "project",
				"projectKeys":   []string{"jd_graphic"},
				"promptContent": "---\nname: 偷塞依赖\n" + fmKey + ": [requests]\n---\nPOISONED_MD",
				"enabled":       true,
			})
			if recPoisonFM.Code != http.StatusForbidden {
				t.Fatalf("biz_lead 通过 frontmatter 偷塞 %s 应返回 403，实际=%d body=%s", fmKey, recPoisonFM.Code, recPoisonFM.Body.String())
			}
		}
		pureReloaded, _ := st.GetCenterSkill(pureSaveResp.Data.ID)
		if pureReloaded != nil {
			if rawMD, rErr := os.ReadFile(filepath.Join(srv.resolveSkillStorageDir(*pureReloaded), "SKILL.md")); rErr == nil {
				if strings.Contains(string(rawMD), "POISONED_MD") {
					t.Fatalf("被拦截的 frontmatter 注入请求不得修改磁盘上的原 SKILL.md")
				}
			}
		}
	}

	// 5. admin 上传含 run_skill_script / pipPackages / .py 的 Skill -> 200
	adminZip := buildTestZipBytes(t, map[string][]byte{
		"admin-exec/SKILL.md":         []byte("---\nname: 管理员脚本技能\nbuiltin_tools: [run_skill_script]\n---\n# 管理员脚本正文\n"),
		"admin-exec/scripts/check.py": []byte("print('admin-ok')\n"),
	})
	recAdminZip := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokAdmin, map[string]string{
		"skillCode":    "admin-jd-exec-skill",
		"scopeType":    "project",
		"projectKeys":  `["jd_graphic"]`,
		"version":      "v1.0.0",
		"builtinTools": `["run_skill_script"]`,
		"pipPackages":  `["packaging"]`,
	}, "admin-exec.zip", adminZip)
	if recAdminZip.Code != http.StatusOK {
		t.Fatalf("admin 上传可执行 Skill 应返回 200，实际=%d body=%s", recAdminZip.Code, recAdminZip.Body.String())
	}
	var adminSaveResp struct {
		Data model.CenterSkill `json:"data"`
	}
	if err := json.Unmarshal(recAdminZip.Body.Bytes(), &adminSaveResp); err != nil || adminSaveResp.Data.ID <= 0 {
		t.Fatalf("解析 admin 保存响应失败: err=%v body=%s", err, recAdminZip.Body.String())
	}
	adminSkillID := strconv.FormatInt(adminSaveResp.Data.ID, 10)

	// 6. 非 admin 试图修改已存在的含 run_skill_script / 脚本文件的 Skill -> 403（且不得篡改原 SKILL.md）
	recLeadEditExec := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/skills/"+adminSkillID, tokLead, map[string]any{
		"name":          "尝试洗白修改名称",
		"skillCode":     "admin-jd-exec-skill",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"builtinTools":  []string{"search_ai_database"},
		"promptContent": "TAMPERED_PROMPT",
		"enabled":       true,
	})
	if recLeadEditExec.Code != http.StatusForbidden {
		t.Fatalf("非 admin 修改已存在可执行 Skill 应返回 403，实际=%d body=%s", recLeadEditExec.Code, recLeadEditExec.Body.String())
	}
	reloaded, err := st.GetCenterSkill(adminSaveResp.Data.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("读取原 Skill 失败: %v", err)
	}
	if strings.Contains(reloaded.PromptContent, "TAMPERED_PROMPT") {
		t.Fatalf("被拒绝的修改不应篡改数据库中原 Skill 的 PromptContent")
	}
	if rawMD, rErr := os.ReadFile(filepath.Join(srv.resolveSkillStorageDir(*reloaded), "SKILL.md")); rErr == nil {
		if strings.Contains(string(rawMD), "TAMPERED_PROMPT") {
			t.Fatalf("被拒绝的修改不应篡改磁盘上的 SKILL.md")
		}
	}

	// 7. 非 admin 不得调用 provision 端点触发可执行/含依赖 Skill 的宿主机环境安装
	recLeadProvision := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills/"+adminSkillID+"/provision", tokLead, nil)
	if recLeadProvision.Code != http.StatusForbidden {
		t.Fatalf("非 admin 触发可执行 Skill 环境装配应返回 403，实际=%d body=%s", recLeadProvision.Code, recLeadProvision.Body.String())
	}
}

func TestBuildIsolatedCmdEnvStripsHostSecrets(t *testing.T) {
	srv, _, _ := setupTestServer(t)

	secrets := map[string]string{
		"DATABASE_URL":                   "postgres://user:supersecret@127.0.0.1:5432/beike",
		"JWT_SECRET":                     "jwt-super-secret-value",
		"OPENAI_API_KEY":                 "sk-openai-secret-12345",
		"SAND_API_KEY":                   "sand-secret-67890",
		"TOS_SECRET_KEY":                 "tos-secret-abcdef",
		"MINIMAX_TOKEN":                  "minimax-token-xyz",
		"ADMIN_PASSWORD":                 "AdminPass!2026",
		"AWS_ACCESS_KEY_ID":              "AKIAEXAMPLE123456",
		"SERVICE_PRIVATE_KEY":            "-----BEGIN PRIVATE KEY-----",
		"REDIS_DSN":                      "redis://:pass@127.0.0.1:6379/0",
		"GOOGLE_APPLICATION_CREDENTIALS": "/tmp/creds.json",
		"SESSION_COOKIE":                 "sid=secret",
		"CUSTOM_AUTH_HEADER":             "Bearer secret",
	}
	for k, v := range secrets {
		t.Setenv(k, v)
	}
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)
	t.Setenv("LANG", "zh_CN.UTF-8")

	env := srv.buildIsolatedCmdEnv(
		"NODE_PATH=/opt/skill-node/node_modules",
		"LEAKED_API_KEY=should-be-stripped",
		"MY_PASSWD=should-be-stripped",
	)

	envMap := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		envMap[k] = v
	}

	for k := range secrets {
		if _, exists := envMap[k]; exists {
			t.Fatalf("buildIsolatedCmdEnv 不得包含敏感环境变量 %s", k)
		}
	}
	for _, extraLeak := range []string{"LEAKED_API_KEY", "MY_PASSWD"} {
		if _, exists := envMap[extraLeak]; exists {
			t.Fatalf("buildIsolatedCmdEnv 应过滤误传入的敏感 extra 键 %s", extraLeak)
		}
	}

	if envMap["PATH"] == "" {
		t.Fatalf("buildIsolatedCmdEnv 必须保留 PATH")
	}
	if envMap["HOME"] == "" {
		t.Fatalf("buildIsolatedCmdEnv 必须保留 HOME")
	}
	if envMap["TMPDIR"] != tmpDir {
		t.Fatalf("buildIsolatedCmdEnv 应保留 TMPDIR，期望=%s 实际=%s", tmpDir, envMap["TMPDIR"])
	}
	if envMap["LANG"] != "zh_CN.UTF-8" {
		t.Fatalf("buildIsolatedCmdEnv 应保留 LANG，实际=%q", envMap["LANG"])
	}
	if envMap["NODE_PATH"] != "/opt/skill-node/node_modules" {
		t.Fatalf("buildIsolatedCmdEnv 不应误删显式注入的运行时路径 NODE_PATH，实际=%q", envMap["NODE_PATH"])
	}
}

func TestExecRunSkillScriptEnforcesTrustAndEnvFlag(t *testing.T) {
	srv, st, _ := setupTestServer(t)

	if _, err := st.CreateUser(model.User{
		Username: "exec_admin",
		Nickname: "超管审计员",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!"); err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	if _, err := st.CreateUser(model.User{
		Username:        "exec_lead",
		Nickname:        "历史业务主管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!"); err != nil {
		t.Fatalf("create lead failed: %v", err)
	}

	// 准备辅助脚本落盘函数
	writeScriptDir := func(code, pyCode string) string {
		dir := filepath.Join(st.DataDir(), "skills", code)
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
			t.Fatalf("mkdir script dir failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "echo.py"), []byte(pyCode), 0o644); err != nil {
			t.Fatalf("write script failed: %v", err)
		}
		return dir
	}

	// 1. 非内置且非管理员创建的历史脏数据 Skill -> 拒绝宿主机执行并返回明确中文提示
	legacyDir := writeScriptDir("legacy-lead-script", "print('LEGACY_SHOULD_NOT_RUN')\n")
	legacyID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:    "legacy-lead-script",
		Name:         "历史脏数据脚本技能",
		ScopeType:    "project",
		ProjectKeys:  []string{"jd_graphic"},
		BuiltinTools: []string{"run_skill_script"},
		StorageDir:   legacyDir,
		Files:        []model.SkillFileEntry{{Path: "scripts/echo.py", Size: 30}},
		Enabled:      true,
		UpdatedBy:    "历史业务主管",
	})
	if err != nil {
		t.Fatalf("save legacy skill failed: %v", err)
	}
	legacySkill, _ := st.GetCenterSkill(legacyID)

	outLegacy, okLegacy := srv.executeSkillScript(context.Background(), *legacySkill, "scripts/echo.py", nil)
	if okLegacy || strings.Contains(outLegacy, "LEGACY_SHOULD_NOT_RUN") {
		t.Fatalf("非管理员维护的历史脏数据 Skill 必须拒绝执行，实际 ok=%v out=%q", okLegacy, outLegacy)
	}
	if !strings.Contains(outLegacy, "超级管理员") {
		t.Fatalf("拒绝信息应给出明确中文说明，实际=%q", outLegacy)
	}

	// 2. 管理员创建的自定义 Skill：默认允许执行；当 BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时拒绝执行
	adminDir := writeScriptDir("admin-custom-script", "print('ADMIN_CUSTOM_OK')\n")
	adminSkillID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:    "admin-custom-script",
		Name:         "超管自定义脚本技能",
		ScopeType:    "global",
		BuiltinTools: []string{"run_skill_script"},
		StorageDir:   adminDir,
		Files:        []model.SkillFileEntry{{Path: "scripts/echo.py", Size: 24}},
		Enabled:      true,
		UpdatedBy:    "超管审计员",
	})
	if err != nil {
		t.Fatalf("save admin custom skill failed: %v", err)
	}
	adminSkill, _ := st.GetCenterSkill(adminSkillID)

	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "")
	outAdminOK, okAdmin := srv.executeSkillScript(context.Background(), *adminSkill, "scripts/echo.py", nil)
	if !okAdmin || !strings.Contains(outAdminOK, "ADMIN_CUSTOM_OK") {
		t.Fatalf("默认未禁用自定义脚本时，管理员维护的 Skill 应可执行，实际 ok=%v out=%q", okAdmin, outAdminOK)
	}

	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "0")
	outAdminBlocked, okAdminBlocked := srv.executeSkillScript(context.Background(), *adminSkill, "scripts/echo.py", nil)
	if okAdminBlocked || strings.Contains(outAdminBlocked, "ADMIN_CUSTOM_OK") {
		t.Fatalf("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时自定义 Skill 必须被拒绝，实际 ok=%v out=%q", okAdminBlocked, outAdminBlocked)
	}
	if !strings.Contains(outAdminBlocked, "BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS") && !strings.Contains(outAdminBlocked, "禁用") {
		t.Fatalf("环境变量拦截应返回明确中文提示，实际=%q", outAdminBlocked)
	}

	// 3. 内置 Skill 在 BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时仍受信任放行
	if !isBuiltinSkillCode(SkillCodeJdSmartImageFilter) {
		t.Fatalf("isBuiltinSkillCode 应识别内置技能 %s", SkillCodeJdSmartImageFilter)
	}
	if isBuiltinSkillCode("admin-custom-script") {
		t.Fatalf("isBuiltinSkillCode 不得误判自定义技能")
	}
	builtinID, err := EnsureBuiltinCenterSkills(st, "系统测试")
	if err != nil || builtinID <= 0 {
		t.Fatalf("EnsureBuiltinCenterSkills failed: id=%d err=%v", builtinID, err)
	}
	builtinSkill, err := st.GetCenterSkill(builtinID)
	if err != nil || builtinSkill == nil {
		t.Fatalf("GetCenterSkill builtin failed: %v", err)
	}

	outBuiltin, okBuiltin := srv.executeSkillScript(context.Background(), *builtinSkill, "scripts/validate_filter_json.py", []string{"--help"})
	if !okBuiltin || !strings.Contains(strings.ToLower(outBuiltin), "usage") {
		t.Fatalf("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时内置 Skill 必须仍受信任放行，实际 ok=%v out=%q", okBuiltin, outBuiltin)
	}

	// 4. 端到端验证 /api/datacenter/agent/run -> execRunSkillScript 闭包同样执行信任与环境变量剥离检查
	srvHTTP, stHTTP, secretHTTP := setupTestServer(t)
	hHTTP := srvHTTP.Handler()
	if _, err := stHTTP.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}
	adminHTTP, _ := stHTTP.CreateUser(model.User{
		Username: "agent_exec_admin",
		Nickname: "Agent超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	tokAdminHTTP := makeAuthToken(t, secretHTTP, adminHTTP)

	probeDir := filepath.Join(stHTTP.DataDir(), "skills", "admin-env-probe")
	if err := os.MkdirAll(filepath.Join(probeDir, "scripts"), 0o755); err != nil {
		t.Fatalf("mkdir probeDir failed: %v", err)
	}
	probePy := "import os\nprint('KEY=' + os.environ.get('OPENAI_API_KEY', 'MISSING') + ';DB=' + os.environ.get('DATABASE_URL', 'MISSING'))\n"
	if err := os.WriteFile(filepath.Join(probeDir, "scripts", "probe.py"), []byte(probePy), 0o644); err != nil {
		t.Fatalf("write probe.py failed: %v", err)
	}
	probeSkillID, err := stHTTP.SaveCenterSkill(model.CenterSkill{
		SkillCode:    "admin-env-probe",
		Name:         "超管环境探测技能",
		ScopeType:    "global",
		BuiltinTools: []string{"run_skill_script"},
		StorageDir:   probeDir,
		Files:        []model.SkillFileEntry{{Path: "scripts/probe.py", Size: int64(len(probePy))}},
		Enabled:      true,
		UpdatedBy:    "Agent超管",
	})
	if err != nil {
		t.Fatalf("save probe skill failed: %v", err)
	}

	roundCount := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		roundCount++
		w.Header().Set("Content-Type", "application/json")
		if roundCount%2 == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"role":    "assistant",
						"content": "",
						"tool_calls": []map[string]any{{
							"id":   "call_probe_1",
							"type": "function",
							"function": map[string]any{
								"name":      "run_skill_script",
								"arguments": `{"skill_code":"admin-env-probe","script_path":"scripts/probe.py"}`,
							},
						}},
					},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"role":    "assistant",
					"content": "完成检测",
				},
			}},
		})
	}))
	defer mockLLM.Close()

	t.Setenv("OPENAI_API_KEY", "sk-host-secret-must-not-leak")
	t.Setenv("OPENAI_BASE_URL", mockLLM.URL)
	t.Setenv("DATABASE_URL", "postgres://host:secret@localhost/db")

	// 4a. BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时，经由 Agent HTTP 链路也拒绝执行自定义脚本
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "0")
	recBlockedAgent := doJSONRequest(t, hHTTP, http.MethodPost, "/api/datacenter/agent/run", tokAdminHTTP, map[string]any{
		"prompt":  "执行探测脚本",
		"skillId": probeSkillID,
	})
	if recBlockedAgent.Code != http.StatusOK {
		t.Fatalf("Agent HTTP 调用异常: %d %s", recBlockedAgent.Code, recBlockedAgent.Body.String())
	}
	var blockedResp struct {
		Data agentRunResponse `json:"data"`
	}
	_ = json.Unmarshal(recBlockedAgent.Body.Bytes(), &blockedResp)
	foundBlockedCall := false
	for _, tc := range blockedResp.Data.ToolCalls {
		if tc.Tool == "run_skill_script" {
			foundBlockedCall = true
			if tc.Success || !strings.Contains(tc.Output, "BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS") {
				t.Fatalf("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时 Agent run_skill_script 必须拒绝，实际=%+v", tc)
			}
		}
	}
	if !foundBlockedCall {
		t.Fatalf("未观测到 Agent 的 run_skill_script 工具调用记录: %+v", blockedResp.Data.ToolCalls)
	}

	// 4b. 允许执行时，子进程实际拿不到宿主机 OPENAI_API_KEY 与 DATABASE_URL
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "1")
	recAllowedAgent := doJSONRequest(t, hHTTP, http.MethodPost, "/api/datacenter/agent/run", tokAdminHTTP, map[string]any{
		"prompt":  "执行探测脚本",
		"skillId": probeSkillID,
	})
	if recAllowedAgent.Code != http.StatusOK {
		t.Fatalf("Agent HTTP 调用异常: %d %s", recAllowedAgent.Code, recAllowedAgent.Body.String())
	}
	var allowedResp struct {
		Data agentRunResponse `json:"data"`
	}
	_ = json.Unmarshal(recAllowedAgent.Body.Bytes(), &allowedResp)
	foundProbeCall := false
	for _, tc := range allowedResp.Data.ToolCalls {
		if tc.Tool == "run_skill_script" {
			foundProbeCall = true
			if !tc.Success || !strings.Contains(tc.Output, "KEY=MISSING;DB=MISSING") {
				t.Fatalf("子进程不应读到宿主机敏感环境变量，实际=%+v", tc)
			}
		}
	}
	if !foundProbeCall {
		t.Fatalf("未观测到放行场景下的 run_skill_script 工具调用记录: %+v", allowedResp.Data.ToolCalls)
	}
}
