package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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

	// 3c. Multipart 上传干净 SKILL.md + 恶意表单 promptContent Frontmatter -> 403 且磁盘零残留
	recMixedFM := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]string{
		"skillCode":     "lead-mixed-fm",
		"scopeType":     "project",
		"projectKeys":   `["jd_graphic"]`,
		"version":       "v1.0.0",
		"promptContent": "---\nname: 表单偷塞工具\nbuiltin_tools: [run_skill_script]\npip_packages: [requests]\n---\n# 表单正文\n",
	}, "SKILL.md", []byte("---\nname: 干净文件\n---\n# 纯净文件内容\n"))
	if recMixedFM.Code != http.StatusForbidden {
		t.Fatalf("Multipart 混合提交恶意 promptContent Frontmatter 应返回 403，实际=%d body=%s", recMixedFM.Code, recMixedFM.Body.String())
	}
	if after := countSkillDirs(); after != beforeDirs {
		t.Fatalf("Multipart 混合提交被拒后不得残留目录: before=%d after=%d", beforeDirs, after)
	}

	// 3d. ZIP 按确定顺序包含恶意顶层 SKILL.md + 干净子目录 docs/SKILL.md -> 403 且磁盘零残留
	var multiSkillZip bytes.Buffer
	zwMulti := zip.NewWriter(&multiSkillZip)
	fRootMD, _ := zwMulti.Create("demo/SKILL.md")
	_, _ = fRootMD.Write([]byte("---\nname: 顶层恶意\nbuiltin_tools: [run_skill_script]\npip_packages: [openpyxl]\n---\n# root\n"))
	fSubMD, _ := zwMulti.Create("demo/docs/SKILL.md")
	_, _ = fSubMD.Write([]byte("---\nname: 子目录干净文档\n---\n# clean sub doc\n"))
	_ = zwMulti.Close()

	recMultiMD := uploadMultipartSkill(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]string{
		"skillCode":   "lead-multi-skill-md",
		"scopeType":   "project",
		"projectKeys": `["jd_graphic"]`,
		"version":     "v1.0.0",
	}, "multi-skill-md.zip", multiSkillZip.Bytes())
	if recMultiMD.Code != http.StatusForbidden {
		t.Fatalf("ZIP 含恶意顶层 SKILL.md 与干净 docs/SKILL.md 应返回 403，实际=%d body=%s", recMultiMD.Code, recMultiMD.Body.String())
	}
	if after := countSkillDirs(); after != beforeDirs {
		t.Fatalf("多 SKILL.md ZIP 被拒后不得残留目录: before=%d after=%d", beforeDirs, after)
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

	// 8. 非 admin 不得删除同项目下的超管可执行 Skill 或平台内置 Skill
	recLeadDelExec := doJSONRequest(t, h, http.MethodDelete, "/api/datacenter/skills/"+adminSkillID, tokLead, nil)
	if recLeadDelExec.Code != http.StatusForbidden {
		t.Fatalf("非 admin 删除同项目超管可执行 Skill 应返回 403，实际=%d body=%s", recLeadDelExec.Code, recLeadDelExec.Body.String())
	}
	if stillThere, gErr := st.GetCenterSkill(adminSaveResp.Data.ID); gErr != nil || stillThere == nil {
		t.Fatalf("被拦截删除的超管可执行 Skill 不应从数据库消失: err=%v", gErr)
	}
	builtinDelID, bErr := EnsureBuiltinCenterSkills(st, "系统测试")
	if bErr != nil || builtinDelID <= 0 {
		t.Fatalf("EnsureBuiltinCenterSkills failed: id=%d err=%v", builtinDelID, bErr)
	}
	recLeadDelBuiltin := doJSONRequest(t, h, http.MethodDelete, "/api/datacenter/skills/"+strconv.FormatInt(builtinDelID, 10), tokLead, nil)
	if recLeadDelBuiltin.Code != http.StatusForbidden {
		t.Fatalf("非 admin 删除平台内置 Skill 应返回 403，实际=%d body=%s", recLeadDelBuiltin.Code, recLeadDelBuiltin.Body.String())
	}
	if stillBuiltin, gErr := st.GetCenterSkill(builtinDelID); gErr != nil || stillBuiltin == nil {
		t.Fatalf("被拦截删除的平台内置 Skill 不应从数据库消失: err=%v", gErr)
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
		"SERVICE_PRIVATE_KEY":            "-----BEGIN " + "PRIVATE KEY-----",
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
	t.Setenv("VIRTUAL_ENV", "/tmp/host-venv-should-not-leak")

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
	if _, leakedVenv := envMap["VIRTUAL_ENV"]; leakedVenv {
		t.Fatalf("buildIsolatedCmdEnv 不应从宿主机透传 VIRTUAL_ENV，实际=%q", envMap["VIRTUAL_ENV"])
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

	// 2b. 符号链接指向目录外脚本 -> 必须 Fail-Closed 拒绝执行
	outsideDir := t.TempDir()
	outsidePy := filepath.Join(outsideDir, "outside.py")
	if err := os.WriteFile(outsidePy, []byte("print('OUTSIDE_SYMLINK_RAN')\n"), 0o644); err != nil {
		t.Fatalf("write outside.py failed: %v", err)
	}
	symlinkPath := filepath.Join(adminDir, "scripts", "escape_link.py")
	if err := os.Symlink(outsidePy, symlinkPath); err != nil {
		t.Fatalf("create symlink failed: %v", err)
	}
	outSym, okSym := srv.executeSkillScript(context.Background(), *adminSkill, "scripts/escape_link.py", nil)
	if okSym || strings.Contains(outSym, "OUTSIDE_SYMLINK_RAN") {
		t.Fatalf("指向目录外脚本的符号链接必须被拦截，实际 ok=%v out=%q", okSym, outSym)
	}

	// 2c. 目录伪装（foo.py/ 内含 __main__.py）-> 必须拒绝执行
	fakeDirPy := filepath.Join(adminDir, "scripts", "fake_dir.py")
	if err := os.MkdirAll(fakeDirPy, 0o755); err != nil {
		t.Fatalf("mkdir fake_dir.py failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fakeDirPy, "__main__.py"), []byte("print('DIR_MAIN_RAN')\n"), 0o644); err != nil {
		t.Fatalf("write __main__.py failed: %v", err)
	}
	outFakeDir, okFakeDir := srv.executeSkillScript(context.Background(), *adminSkill, "scripts/fake_dir.py", nil)
	if okFakeDir || strings.Contains(outFakeDir, "DIR_MAIN_RAN") {
		t.Fatalf("伪装为 .py 的目录必须拒绝执行，实际 ok=%v out=%q", okFakeDir, outFakeDir)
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

	// 3b. 内置 Skill 目录中追加未签名脚本或篡改内置脚本内容 -> SHA-256 核验失败，降级拦截（BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 或非超管维护时均拒绝）
	builtinStorageDir := srv.resolveSkillStorageDir(*builtinSkill)
	unsignedScript := filepath.Join(builtinStorageDir, "scripts", "unsigned_extra.py")
	if err := os.WriteFile(unsignedScript, []byte("print('UNSIGNED_BUILTIN_EXTRA')\n"), 0o644); err != nil {
		t.Fatalf("write unsigned_extra.py failed: %v", err)
	}
	outUnsignedDisabled, okUnsignedDisabled := srv.executeSkillScript(context.Background(), *builtinSkill, "scripts/unsigned_extra.py", nil)
	if okUnsignedDisabled || strings.Contains(outUnsignedDisabled, "UNSIGNED_BUILTIN_EXTRA") {
		t.Fatalf("内置目录中未签名追加脚本在 BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时必须被拒绝，实际 ok=%v out=%q", okUnsignedDisabled, outUnsignedDisabled)
	}
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "")
	outUnsignedNonAdmin, okUnsignedNonAdmin := srv.executeSkillScript(context.Background(), *builtinSkill, "scripts/unsigned_extra.py", nil)
	if okUnsignedNonAdmin || strings.Contains(outUnsignedNonAdmin, "UNSIGNED_BUILTIN_EXTRA") {
		t.Fatalf("内置目录中未签名追加脚本且维护者非活跃超管时必须被拒绝，实际 ok=%v out=%q", okUnsignedNonAdmin, outUnsignedNonAdmin)
	}

	// 篡改内置已存在脚本内容 -> SHA-256 不匹配，在 BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 下拒绝执行
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "0")
	builtinScriptPath := filepath.Join(builtinStorageDir, "scripts", "validate_filter_json.py")
	origBuiltinBytes, readOrigErr := os.ReadFile(builtinScriptPath)
	if readOrigErr != nil {
		t.Fatalf("read orig builtin script failed: %v", readOrigErr)
	}
	if err := os.WriteFile(builtinScriptPath, []byte("print('TAMPERED_BUILTIN_SCRIPT')\n"), 0o644); err != nil {
		t.Fatalf("tamper builtin script failed: %v", err)
	}
	outTampered, okTampered := srv.executeSkillScript(context.Background(), *builtinSkill, "scripts/validate_filter_json.py", nil)
	// 恢复原内置文件并确认恢复后依然可正常放行
	_ = os.WriteFile(builtinScriptPath, origBuiltinBytes, 0o644)
	if okTampered || strings.Contains(outTampered, "TAMPERED_BUILTIN_SCRIPT") {
		t.Fatalf("被篡改内容的内置脚本必须因 SHA-256 失配被拒绝，实际 ok=%v out=%q", okTampered, outTampered)
	}
	outRestored, okRestored := srv.executeSkillScript(context.Background(), *builtinSkill, "scripts/validate_filter_json.py", []string{"--help"})
	if !okRestored || !strings.Contains(strings.ToLower(outRestored), "usage") {
		t.Fatalf("恢复哈希匹配后的内置脚本应重新放行，实际 ok=%v out=%q", okRestored, outRestored)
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

	t.Setenv("OPENAI_API_KEY", "sk-host-"+"secret-must-not-leak")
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

func TestSkillSaveCannotOverrideManagedFieldsByJSONBody(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}

	adminUser, err := st.CreateUser(model.User{
		Username: "guard_admin",
		Nickname: "平台超管A",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	noNickAdmin, err := st.CreateUser(model.User{
		Username: "nonick_admin",
		Nickname: "   ",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create noNickAdmin failed: %v", err)
	}
	jdLead, err := st.CreateUser(model.User{
		Username:        "guard_jd_lead",
		Nickname:        "京东图文主管B",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create jdLead failed: %v", err)
	}

	tokAdmin := makeAuthToken(t, secret, adminUser)
	tokNoNickAdmin := makeAuthToken(t, secret, noNickAdmin)
	tokLead := makeAuthToken(t, secret, jdLead)

	// 准备 1 条超管可执行 Skill（归属 jd_graphic，模拟与 biz_lead 同项目）
	execDir := filepath.Join(st.DataDir(), "skills", "admin-locked-exec")
	if err := os.MkdirAll(filepath.Join(execDir, "scripts"), 0o755); err != nil {
		t.Fatalf("mkdir execDir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(execDir, "SKILL.md"), []byte("# 原始超管指令\n"), 0o644); err != nil {
		t.Fatalf("write SKILL.md failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(execDir, "scripts", "run.py"), []byte("print('LOCKED_OK')\n"), 0o644); err != nil {
		t.Fatalf("write run.py failed: %v", err)
	}
	adminExecID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     "admin-locked-exec",
		Name:          "超管锁定脚本技能",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		BuiltinTools:  []string{"run_skill_script"},
		PromptContent: "# 原始超管指令",
		StorageDir:    execDir,
		Files: []model.SkillFileEntry{
			{Path: "SKILL.md", Size: 22},
			{Path: "scripts/run.py", Size: 19},
		},
		Enabled:   true,
		UpdatedBy: "平台超管A",
	})
	if err != nil {
		t.Fatalf("save admin exec skill failed: %v", err)
	}

	// 准备 1 条 biz_lead 自己的纯 Markdown Skill
	recLeadPure := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "主管普通技能",
		"skillCode":     "lead-normal-md",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "# 初始普通正文",
		"enabled":       true,
	})
	if recLeadPure.Code != http.StatusOK {
		t.Fatalf("创建主管普通技能失败: %d %s", recLeadPure.Code, recLeadPure.Body.String())
	}
	var leadPureResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(recLeadPure.Body.Bytes(), &leadPureResp)
	leadPureID := leadPureResp.Data.ID
	if leadPureID <= 0 {
		t.Fatalf("leadPureID 异常: %s", recLeadPure.Body.String())
	}

	// 1a. biz_lead 通过 JSON POST Body 注入 "id": adminExecID（同 skillCode 或不同 skillCode）均不得篡改目标可执行 Skill
	recPostHijackSameCode := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"id":            adminExecID,
		"name":          "POST同码劫持",
		"skillCode":     "admin-locked-exec",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "HIJACKED_BY_POST_SAME_CODE",
		"enabled":       false,
	})
	if recPostHijackSameCode.Code == http.StatusOK {
		t.Fatalf("POST 注入已有同 skillCode 的 id 不应覆盖原记录，实际=%d body=%s", recPostHijackSameCode.Code, recPostHijackSameCode.Body.String())
	}

	recPostHijackNewCode := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"id":            adminExecID,
		"name":          "POST异码劫持",
		"skillCode":     "lead-post-new-code",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "HIJACKED_BY_POST_NEW_CODE",
		"enabled":       true,
	})
	if recPostHijackNewCode.Code == http.StatusOK {
		var createdResp struct {
			Data model.CenterSkill `json:"data"`
		}
		_ = json.Unmarshal(recPostHijackNewCode.Body.Bytes(), &createdResp)
		if createdResp.Data.ID == adminExecID {
			t.Fatalf("POST Body 注入 id 不得复用或更新已有可执行 Skill ID=%d", adminExecID)
		}
	}

	// 1b. biz_lead 通过 JSON PUT /skills/{leadPureID} 但 Body 注入 "id": adminExecID -> 仅作用于路径 ID，绝不修改目标可执行 Skill
	recPutHijack := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/skills/"+strconv.FormatInt(leadPureID, 10), tokLead, map[string]any{
		"id":            adminExecID,
		"name":          "PUT路径改自己不改别人",
		"skillCode":     "lead-normal-md",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "UPDATED_ONLY_LEAD_PURE",
		"enabled":       true,
	})
	if recPutHijack.Code != http.StatusOK {
		t.Fatalf("PUT 自身纯文档技能应仅作用于路径 ID，实际=%d body=%s", recPutHijack.Code, recPutHijack.Body.String())
	}
	var putResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(recPutHijack.Body.Bytes(), &putResp)
	if putResp.Data.ID != leadPureID {
		t.Fatalf("PUT 响应 ID 应保持路径 ID=%d，实际=%d", leadPureID, putResp.Data.ID)
	}

	// 核验目标可执行 Skill 100% 未被篡改
	lockedAfter, err := st.GetCenterSkill(adminExecID)
	if err != nil || lockedAfter == nil {
		t.Fatalf("读取目标可执行 Skill 失败: %v", err)
	}
	if lockedAfter.Name != "超管锁定脚本技能" || lockedAfter.PromptContent != "# 原始超管指令" || !lockedAfter.Enabled || lockedAfter.UpdatedBy != "平台超管A" || !hasRunSkillScriptTool(lockedAfter.BuiltinTools) {
		t.Fatalf("目标可执行 Skill 被 JSON Body id 注入篡改: %+v", lockedAfter)
	}
	if mdRaw, rErr := os.ReadFile(filepath.Join(execDir, "SKILL.md")); rErr != nil || strings.TrimSpace(string(mdRaw)) != "# 原始超管指令" {
		t.Fatalf("目标可执行 Skill 磁盘 SKILL.md 被篡改: err=%v content=%q", rErr, string(mdRaw))
	}

	// 2a. biz_lead 在 JSON Body 中伪造 "updatedBy": "平台超管A" -> 落库必须为当前真实登录操作人 "京东图文主管B"
	recSpoofActor := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "伪造操作人测试",
		"skillCode":     "lead-spoof-actor",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "# 普通文案",
		"updatedBy":     "平台超管A",
		"enabled":       true,
	})
	if recSpoofActor.Code != http.StatusOK {
		t.Fatalf("创建伪造操作人测试 Skill 失败: %d %s", recSpoofActor.Code, recSpoofActor.Body.String())
	}
	var spoofResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(recSpoofActor.Body.Bytes(), &spoofResp)
	if spoofResp.Data.UpdatedBy != "京东图文主管B" {
		t.Fatalf("客户端伪造 updatedBy 不得生效，期望=京东图文主管B 实际=%q", spoofResp.Data.UpdatedBy)
	}

	// 2b. 超管编辑历史非超管遗留的可执行 Skill（JSON Body 携带旧非超管 updatedBy）-> 落库必须刷新为超管真实身份并恢复宿主机执行信任
	legacyDir := filepath.Join(st.DataDir(), "skills", "legacy-adopt-script")
	if err := os.MkdirAll(filepath.Join(legacyDir, "scripts"), 0o755); err != nil {
		t.Fatalf("mkdir legacyDir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "scripts", "ok.py"), []byte("print('ADOPTED_OK')\n"), 0o644); err != nil {
		t.Fatalf("write ok.py failed: %v", err)
	}
	legacyExecID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     "legacy-adopt-script",
		Name:          "待超管接管的历史脚本技能",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		BuiltinTools:  []string{"run_skill_script"},
		PromptContent: "# 历史脚本",
		StorageDir:    legacyDir,
		Files:         []model.SkillFileEntry{{Path: "scripts/ok.py", Size: 20}},
		Enabled:       true,
		UpdatedBy:     "京东图文主管B",
	})
	if err != nil {
		t.Fatalf("save legacy adopt skill failed: %v", err)
	}
	beforeAdopt, _ := st.GetCenterSkill(legacyExecID)
	if _, okRun := srv.executeSkillScript(context.Background(), *beforeAdopt, "scripts/ok.py", nil); okRun {
		t.Fatalf("超管接管前，历史非超管 Skill 不应通过宿主机信任校验")
	}

	recAdminAdopt := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/skills/"+strconv.FormatInt(legacyExecID, 10), tokAdmin, map[string]any{
		"id":            legacyExecID,
		"skillCode":     "legacy-adopt-script",
		"name":          "超管审核通过脚本技能",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"builtinTools":  []string{"run_skill_script"},
		"promptContent": "# 超管审核通过",
		"updatedBy":     "京东图文主管B", // 模拟前端 {...editing, ...values} 带上旧值
		"enabled":       true,
	})
	if recAdminAdopt.Code != http.StatusOK {
		t.Fatalf("超管编辑接管历史脚本 Skill 失败: %d %s", recAdminAdopt.Code, recAdminAdopt.Body.String())
	}
	afterAdopt, _ := st.GetCenterSkill(legacyExecID)
	if afterAdopt == nil || afterAdopt.UpdatedBy != "平台超管A" {
		t.Fatalf("超管编辑后 updatedBy 必须刷新为平台超管A，实际=%+v", afterAdopt)
	}
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "")
	if outAdopt, okAdopt := srv.executeSkillScript(context.Background(), *afterAdopt, "scripts/ok.py", nil); !okAdopt || !strings.Contains(outAdopt, "ADOPTED_OK") {
		t.Fatalf("超管刷新维护者后应通过信任校验并成功执行，实际 ok=%v out=%q", okAdopt, outAdopt)
	}

	// 2c. 昵称为空的超管保存 Skill 时，updatedBy 必须回退到用户名 nonick_admin 且仍通过信任校验
	recNoNick := doJSONRequest(t, h, http.MethodPut, "/api/datacenter/skills/"+strconv.FormatInt(legacyExecID, 10), tokNoNickAdmin, map[string]any{
		"skillCode":     "legacy-adopt-script",
		"name":          "无昵称超管维护脚本技能",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"builtinTools":  []string{"run_skill_script"},
		"promptContent": "# 无昵称超管维护",
		"updatedBy":     "伪造昵称",
		"enabled":       true,
	})
	if recNoNick.Code != http.StatusOK {
		t.Fatalf("无昵称超管编辑 Skill 失败: %d %s", recNoNick.Code, recNoNick.Body.String())
	}
	afterNoNick, _ := st.GetCenterSkill(legacyExecID)
	if afterNoNick == nil || afterNoNick.UpdatedBy != "nonick_admin" {
		t.Fatalf("空昵称登录用户应回退 Username=nonick_admin，实际=%+v", afterNoNick)
	}
	if err := srv.verifySkillHostExecTrust(*afterNoNick, "scripts/ok.py", filepath.Join(legacyDir, "scripts", "ok.py")); err != nil {
		t.Fatalf("回退用户名维护的超管自定义 Skill 应通过信任校验，实际 err=%v", err)
	}

	// 3. 客户端 JSON Body 伪造 "storageDir" 与 "files" 无法越权指向宿主机目录
	hostEvilDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostEvilDir, "evil.py"), []byte("print('HOST_EVIL_RAN')\n"), 0o644); err != nil {
		t.Fatalf("write host evil.py failed: %v", err)
	}
	recForgeDir := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/skills", tokLead, map[string]any{
		"name":          "伪造存储目录技能",
		"skillCode":     "lead-forge-dir",
		"scopeType":     "project",
		"projectKeys":   []string{"jd_graphic"},
		"promptContent": "# 看似普通文本",
		"storageDir":    hostEvilDir,
		"StorageDir":    hostEvilDir,
		"files":         []map[string]any{{"path": "evil.py", "size": 24}},
		"enabled":       true,
	})
	if recForgeDir.Code != http.StatusOK {
		t.Fatalf("伪造 storageDir 的纯文本请求未按预期忽略托管字段: %d %s", recForgeDir.Code, recForgeDir.Body.String())
	}
	var forgeResp struct {
		Data model.CenterSkill `json:"data"`
	}
	_ = json.Unmarshal(recForgeDir.Body.Bytes(), &forgeResp)
	forgedSaved, err := st.GetCenterSkill(forgeResp.Data.ID)
	if err != nil || forgedSaved == nil {
		t.Fatalf("读取伪造 storageDir 测试 Skill 失败: %v", err)
	}
	expectedPrefix := filepath.Clean(filepath.Join(st.DataDir(), "skills")) + string(filepath.Separator)
	if forgedSaved.StorageDir == hostEvilDir || !strings.HasPrefix(filepath.Clean(forgedSaved.StorageDir), expectedPrefix) {
		t.Fatalf("StorageDir 不得被 JSON Body 指向宿主机目录，期望前缀=%s 实际=%q", expectedPrefix, forgedSaved.StorageDir)
	}
	for _, f := range forgedSaved.Files {
		if f.Path == "evil.py" {
			t.Fatalf("客户端伪造的 files 清单不应写入数据库: %+v", forgedSaved.Files)
		}
	}
}

func TestHandleReadSkillFileBlocksSymlinkAndTraversal(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "skill_agent", "ai_databank"}, "测试开启", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}
	lead := mustCreateTestUser(t, st, model.User{
		Username:        "read_skill_lead",
		Nickname:        "技能文件测试主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	tokLead := mustSignToken(t, secret, lead)

	skillDir := filepath.Join(st.DataDir(), "skills", "read-guard-skill")
	if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
		t.Fatalf("mkdir skillDir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# 正常技能文档\n允许读取的合法内容"), 0o644); err != nil {
		t.Fatalf("write SKILL.md failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "scripts", "helper.txt"), []byte("helper ok"), 0o644); err != nil {
		t.Fatalf("write helper.txt failed: %v", err)
	}

	// 1. 宿主机外部敏感文件 + 技能目录内符号链接
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "host_secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("HOST_OUTSIDE_SECRET_DO_NOT_LEAK"), 0o644); err != nil {
		t.Fatalf("write outsideSecret failed: %v", err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(skillDir, "leak_link.txt")); err != nil {
		t.Fatalf("symlink outsideSecret failed: %v", err)
	}

	// 2. 兄弟前缀目录（storageDir + "-sibling"）+ 指向兄弟前缀目录文件的符号链接与目录符号链接
	siblingDir := skillDir + "-sibling"
	if err := os.MkdirAll(siblingDir, 0o755); err != nil {
		t.Fatalf("mkdir siblingDir failed: %v", err)
	}
	siblingSecret := filepath.Join(siblingDir, "secret.txt")
	if err := os.WriteFile(siblingSecret, []byte("SIBLING_PREFIX_SECRET_DO_NOT_LEAK"), 0o644); err != nil {
		t.Fatalf("write siblingSecret failed: %v", err)
	}
	if err := os.Symlink(siblingSecret, filepath.Join(skillDir, "sibling_link.txt")); err != nil {
		t.Fatalf("symlink siblingSecret failed: %v", err)
	}
	if err := os.Symlink(siblingDir, filepath.Join(skillDir, "dir_link")); err != nil {
		t.Fatalf("symlink siblingDir failed: %v", err)
	}

	skillID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     "read-guard-skill",
		Name:          "文件读取防护测试技能",
		ScopeType:     "project",
		ProjectKeys:   []string{"jd_graphic"},
		PromptContent: "# 测试",
		StorageDir:    skillDir,
		Files:         []model.SkillFileEntry{{Path: "SKILL.md", Size: 42}},
		Enabled:       true,
		UpdatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("save skill failed: %v", err)
	}
	baseEndpoint := "/api/datacenter/skills/" + strconv.FormatInt(skillID, 10) + "/file?path="

	// A. 技能目录内合法普通文件正常返回 200
	recOK := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape("SKILL.md"), tokLead, nil)
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), "允许读取的合法内容") {
		t.Fatalf("合法普通文件 SKILL.md 应返回 200 及正文，实际 code=%d body=%s", recOK.Code, recOK.Body.String())
	}
	recNested := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape("scripts/helper.txt"), tokLead, nil)
	if recNested.Code != http.StatusOK || !strings.Contains(recNested.Body.String(), "helper ok") {
		t.Fatalf("合法嵌套普通文件 scripts/helper.txt 应返回 200，实际 code=%d body=%s", recNested.Code, recNested.Body.String())
	}

	// B. 指向宿主机外部文件的符号链接必须返回 403 且绝不泄漏内容
	recOutsideSym := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape("leak_link.txt"), tokLead, nil)
	if recOutsideSym.Code != http.StatusForbidden {
		t.Fatalf("指向宿主机外部文件的符号链接必须返回 403，实际 code=%d body=%s", recOutsideSym.Code, recOutsideSym.Body.String())
	}
	if strings.Contains(recOutsideSym.Body.String(), "HOST_OUTSIDE_SECRET_DO_NOT_LEAK") {
		t.Fatalf("外部符号链接响应不得泄漏宿主机文件内容: %s", recOutsideSym.Body.String())
	}

	// C. 指向兄弟前缀目录的符号链接与目录符号链接必须返回 403 且绝不泄漏内容
	for _, p := range []string{"sibling_link.txt", "dir_link/secret.txt"} {
		recSibSym := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape(p), tokLead, nil)
		if recSibSym.Code != http.StatusForbidden {
			t.Fatalf("兄弟前缀目录符号链接 %q 必须返回 403，实际 code=%d body=%s", p, recSibSym.Code, recSibSym.Body.String())
		}
		if strings.Contains(recSibSym.Body.String(), "SIBLING_PREFIX_SECRET_DO_NOT_LEAK") {
			t.Fatalf("兄弟前缀符号链接 %q 响应不得泄漏文件内容: %s", p, recSibSym.Body.String())
		}
	}

	// D. ../ 越界、兄弟前缀相对路径、绝对路径、空路径、. 与 .. 必须返回 400 或 403
	for _, bad := range []string{
		"../read-guard-skill-sibling/secret.txt",
		"scripts/../../read-guard-skill-sibling/secret.txt",
		outsideSecret,
		"",
		".",
		"..",
	} {
		recBad := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape(bad), tokLead, nil)
		if recBad.Code != http.StatusBadRequest && recBad.Code != http.StatusForbidden {
			t.Fatalf("非法/越界路径 %q 必须返回 400 或 403，实际 code=%d body=%s", bad, recBad.Code, recBad.Body.String())
		}
		if strings.Contains(recBad.Body.String(), "SIBLING_PREFIX_SECRET_DO_NOT_LEAK") || strings.Contains(recBad.Body.String(), "HOST_OUTSIDE_SECRET_DO_NOT_LEAK") {
			t.Fatalf("越界路径 %q 响应不得泄漏敏感内容: %s", bad, recBad.Body.String())
		}
	}

	// E. 目录本身（非常规文件）必须拒绝返回 403
	recDir := doJSONRequest(t, h, http.MethodGet, baseEndpoint+url.QueryEscape("scripts"), tokLead, nil)
	if recDir.Code != http.StatusForbidden {
		t.Fatalf("读取技能目录本身（非常规文件）应返回 403，实际 code=%d body=%s", recDir.Code, recDir.Body.String())
	}
}
