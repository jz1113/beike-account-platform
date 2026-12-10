package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var safeCodeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

var allValidAiProjectKeys = []string{"quark_account", "meituan_novel", "jd_graphic", "jd_video"}

func sanitizeSkillCode(raw string) string {
	s := strings.TrimSpace(raw)
	s = safeCodeRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-.")
	if s == "" {
		s = fmt.Sprintf("skill-%d", time.Now().Unix())
	}
	return strings.ToLower(s)
}

func userAllowedProjects(claims *auth.Claims) []string {
	if claims == nil {
		return nil
	}
	if claims.Role == "admin" {
		return append([]string(nil), allValidAiProjectKeys...)
	}
	out := make([]string, 0, len(allValidAiProjectKeys))
	for _, k := range allValidAiProjectKeys {
		if claims.HasProject(k) {
			out = append(out, k)
		}
	}
	return out
}

func canViewScopedItem(claims *auth.Claims, scopeType string, projectKeys []string) bool {
	if claims == nil || claims.Role == "c_user" {
		return false
	}
	if claims.Role == "admin" {
		return true
	}
	if scopeType == "global" || len(projectKeys) == 0 {
		return true
	}
	for _, pk := range projectKeys {
		if claims.HasProject(pk) {
			return true
		}
	}
	return false
}

// resolveSkillStorageDir 兼容历史相对路径与失效旧宿主机绝对路径，确保技能文件在不同工作目录下均可稳定读取
func (s *Server) resolveSkillStorageDir(sk model.CenterSkill) string {
	dir := strings.TrimSpace(sk.StorageDir)
	code := strings.TrimSpace(sk.SkillCode)
	if dir == "" {
		if s != nil && s.store != nil && code != "" {
			fallback := filepath.Clean(filepath.Join(s.store.DataDir(), "skills", code))
			if info, err := os.Stat(fallback); err == nil && info.IsDir() {
				return fallback
			}
		}
		return ""
	}
	cleaned := filepath.Clean(dir)
	if info, err := os.Stat(cleaned); err == nil && info.IsDir() {
		return cleaned
	}
	var candidates []string
	if s != nil && s.store != nil {
		if code != "" {
			candidates = append(candidates, filepath.Join(s.store.DataDir(), "skills", code))
		}
		candidates = append(candidates, filepath.Join(s.store.DataDir(), "skills", filepath.Base(cleaned)))
	}
	if !filepath.IsAbs(cleaned) {
		candidates = append(candidates, filepath.Join("backend", cleaned))
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return filepath.Clean(cand)
		}
	}
	if filepath.IsAbs(cleaned) && s != nil && s.store != nil && code != "" {
		return filepath.Clean(filepath.Join(s.store.DataDir(), "skills", code))
	}
	return cleaned
}

func canManageScopedItem(claims *auth.Claims, scopeType string, projectKeys []string) (bool, string) {
	if claims == nil {
		return false, "未登录"
	}
	if claims.Role == "admin" {
		return true, ""
	}
	if scopeType == "global" {
		return false, "全局通用资产仅平台管理部可创建或修改，请选择您负责的具体业务项目"
	}
	if len(projectKeys) == 0 {
		return false, "请至少选择一个您负责的业务项目"
	}
	for _, pk := range projectKeys {
		if !claims.HasProject(pk) {
			return false, "无权创建或修改未授权业务项目（" + pk + "）的资产"
		}
	}
	return true, ""
}

type parsedSkillFrontmatter struct {
	Name         string
	Version      string
	Description  string
	TriggerDesc  string
	BuiltinTools []string
	PipPackages  []string
	NpmPackages  []string
	SystemBins   []string
	Body         string
}

func parseInlineList(val string) []string {
	val = strings.TrimSpace(val)
	val = strings.TrimPrefix(val, "[")
	val = strings.TrimSuffix(val, "]")
	if val == "" {
		return nil
	}
	parts := strings.Split(val, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(strings.TrimSpace(p), `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseSkillMarkdown 解析 SKILL.md 的 YAML Frontmatter (name/description/trigger/tools/dependencies) 与正文
func parseSkillMarkdown(text string) parsedSkillFrontmatter {
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	res := parsedSkillFrontmatter{Body: trimmed}
	if !strings.HasPrefix(trimmed, "---") {
		return res
	}
	parts := strings.SplitN(trimmed, "---", 3)
	if len(parts) < 3 {
		return res
	}
	fm := parts[1]
	currentListKey := ""
	for _, rawLine := range strings.Split(fm, "\n") {
		lineTrim := strings.TrimSpace(rawLine)
		if lineTrim == "" || strings.HasPrefix(lineTrim, "#") {
			continue
		}
		if strings.HasPrefix(lineTrim, "- ") && currentListKey != "" {
			item := strings.Trim(strings.TrimSpace(strings.TrimPrefix(lineTrim, "- ")), `"'`)
			if item != "" {
				switch currentListKey {
				case "builtin_tools":
					res.BuiltinTools = append(res.BuiltinTools, item)
				case "pip", "pip_packages", "python_packages":
					res.PipPackages = append(res.PipPackages, item)
				case "npm", "npm_packages":
					res.NpmPackages = append(res.NpmPackages, item)
				case "bins", "system_bins":
					res.SystemBins = append(res.SystemBins, item)
				}
			}
			continue
		}
		currentListKey = ""
		colonIdx := strings.Index(lineTrim, ":")
		if colonIdx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(lineTrim[:colonIdx]))
		val := strings.TrimSpace(lineTrim[colonIdx+1:])
		switch key {
		case "name":
			res.Name = strings.Trim(val, `"'`)
		case "version":
			res.Version = strings.Trim(val, `"'`)
		case "description":
			if val != ">" && val != "|" {
				res.Description = strings.Trim(val, `"'`)
			}
		case "when_to_use", "trigger", "trigger_desc":
			if val != ">" && val != "|" {
				res.TriggerDesc = strings.Trim(val, `"'`)
			}
		case "builtin_tools":
			if val == "" {
				currentListKey = "builtin_tools"
			} else {
				res.BuiltinTools = append(res.BuiltinTools, parseInlineList(val)...)
			}
		case "pip", "pip_packages", "python_packages":
			if val == "" {
				currentListKey = key
			} else {
				res.PipPackages = append(res.PipPackages, parseInlineList(val)...)
			}
		case "npm", "npm_packages":
			if val == "" {
				currentListKey = key
			} else {
				res.NpmPackages = append(res.NpmPackages, parseInlineList(val)...)
			}
		case "bins", "system_bins":
			if val == "" {
				currentListKey = key
			} else {
				res.SystemBins = append(res.SystemBins, parseInlineList(val)...)
			}
		}
	}
	return res
}

func parseFlexibleStringSlice(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var arr []string
		if json.Unmarshal([]byte(raw), &arr) == nil {
			out := make([]string, 0, len(arr))
			for _, v := range arr {
				if t := strings.TrimSpace(v); t != "" {
					out = append(out, t)
				}
			}
			return out
		}
	}
	replacer := strings.NewReplacer("，", ",", "\n", ",", "\r", ",", ";", ",", "；", ",")
	parts := strings.Split(replacer.Replace(raw), ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func parseFlexibleInt64Slice(raw string) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var arr []int64
		if json.Unmarshal([]byte(raw), &arr) == nil {
			return arr
		}
	}
	parts := parseFlexibleStringSlice(raw)
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		if v, err := strconv.ParseInt(p, 10, 64); err == nil && v > 0 {
			out = append(out, v)
		}
	}
	return out
}

// ==================== AI效能中心：Skill技能（真实目录包、AI数据库联动与服务器Tools自动装配） ====================

func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	list, err := s.store.ListCenterSkills()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询 Skill 技能列表失败")
		return
	}
	filtered := make([]model.CenterSkill, 0, len(list))
	for _, sk := range list {
		if canViewScopedItem(claims, sk.ScopeType, sk.ProjectKeys) {
			filtered = append(filtered, sk)
		}
	}
	writeOK(w, filtered)
}

type saveSkillPayload struct {
	model.CenterSkill
	PipPackages []string `json:"pipPackages"`
	NpmPackages []string `json:"npmPackages"`
	SystemBins  []string `json:"systemBins"`
}

func mergeParsedSkillFrontmatter(dst *parsedSkillFrontmatter, src parsedSkillFrontmatter, preferMeta bool) {
	if preferMeta {
		if src.Body != "" {
			dst.Body = src.Body
		}
		if src.Name != "" {
			dst.Name = src.Name
		}
		if src.Version != "" {
			dst.Version = src.Version
		}
		if src.Description != "" {
			dst.Description = src.Description
		}
		if src.TriggerDesc != "" {
			dst.TriggerDesc = src.TriggerDesc
		}
	} else {
		if dst.Body == "" && src.Body != "" {
			dst.Body = src.Body
		}
		if dst.Name == "" && src.Name != "" {
			dst.Name = src.Name
		}
		if dst.Version == "" && src.Version != "" {
			dst.Version = src.Version
		}
		if dst.Description == "" && src.Description != "" {
			dst.Description = src.Description
		}
		if dst.TriggerDesc == "" && src.TriggerDesc != "" {
			dst.TriggerDesc = src.TriggerDesc
		}
	}
	// 所有 SKILL.md 与表单正文中声明的工具及依赖一律并集累积，严禁后续文档覆盖清空安全校验字段
	dst.BuiltinTools = append(dst.BuiltinTools, src.BuiltinTools...)
	dst.PipPackages = append(dst.PipPackages, src.PipPackages...)
	dst.NpmPackages = append(dst.NpmPackages, src.NpmPackages...)
	dst.SystemBins = append(dst.SystemBins, src.SystemBins...)
}

func frontmatterRequiresAdmin(fm parsedSkillFrontmatter) bool {
	return hasRunSkillScriptTool(fm.BuiltinTools) ||
		hasNonEmptyTrimmed(fm.PipPackages) ||
		hasNonEmptyTrimmed(fm.NpmPackages) ||
		hasNonEmptyTrimmed(fm.SystemBins)
}

func requiresAdminForSaveSkillPayload(payload saveSkillPayload, hasScriptFiles bool) (bool, string) {
	if hasNonEmptyTrimmed(payload.PipPackages) || hasNonEmptyTrimmed(payload.NpmPackages) || hasNonEmptyTrimmed(payload.SystemBins) {
		return true, errAdminOnlyExecutableSkill
	}
	return requiresAdminForSkillPayload(payload.CenterSkill, hasScriptFiles)
}

func zipContainsExecutableScripts(zr *zip.Reader) bool {
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() || strings.HasPrefix(zf.Name, "__MACOSX") || zf.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if isExecutableScriptFileName(zf.Name) {
			return true
		}
	}
	return false
}

func (s *Server) handleSaveSkill(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	isAdmin := claims != nil && claims.Role == "admin"
	ct := r.Header.Get("Content-Type")
	var payload saveSkillPayload
	payload.AutoInvoke = true
	var pathID int64
	if idStr := r.PathValue("id"); idStr != "" {
		parsedID, parseErr := strconv.ParseInt(idStr, 10, 64)
		if parseErr != nil || parsedID <= 0 {
			writeErr(w, http.StatusBadRequest, "无效的 Skill ID")
			return
		}
		pathID = parsedID
	}
	payload.ID = pathID

	var existing *model.CenterSkill
	if pathID > 0 {
		var err error
		existing, err = s.store.GetCenterSkill(pathID)
		if err != nil || existing == nil {
			writeErr(w, http.StatusNotFound, "Skill 不存在")
			return
		}
		if ok, reason := canManageScopedItem(claims, existing.ScopeType, existing.ProjectKeys); !ok {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
		// 非超管不得修改任何已包含可执行脚本、run_skill_script 或外部依赖的 Skill（防止绕过洗白或篡改）
		if !isAdmin {
			existingHasScripts := hasExecutableSkillFiles(existing.Files) || s.skillStorageDirHasExecutableScripts(*existing)
			if needAdmin, reason := requiresAdminForSkillPayload(*existing, existingHasScripts); needAdmin {
				writeErr(w, http.StatusForbidden, reason)
				return
			}
		}
	}

	var createdStorageDir string
	savedOK := false
	defer func() {
		if !savedOK && createdStorageDir != "" {
			_ = os.RemoveAll(createdStorageDir)
		}
	}()

	var fm parsedSkillFrontmatter
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传文件失败")
			return
		}
		payload.SkillCode = sanitizeSkillCode(r.FormValue("skillCode"))
		payload.Name = strings.TrimSpace(r.FormValue("name"))
		payload.ScopeType = strings.TrimSpace(r.FormValue("scopeType"))
		payload.ProjectKeys = parseFlexibleStringSlice(r.FormValue("projectKeys"))
		payload.BizScope = strings.TrimSpace(r.FormValue("bizScope"))
		payload.Version = strings.TrimSpace(r.FormValue("version"))
		payload.Description = strings.TrimSpace(r.FormValue("description"))
		payload.TriggerDesc = strings.TrimSpace(r.FormValue("triggerDesc"))
		if v := r.FormValue("autoInvoke"); v != "" {
			payload.AutoInvoke = v != "false" && v != "0"
		}
		payload.PromptContent = r.FormValue("promptContent")
		payload.LinkedMaterialIDs = parseFlexibleInt64Slice(r.FormValue("linkedMaterialIds"))
		payload.BuiltinTools = parseFlexibleStringSlice(r.FormValue("builtinTools"))
		payload.Capabilities = parseFlexibleStringSlice(r.FormValue("capabilities"))
		payload.PipPackages = parseFlexibleStringSlice(r.FormValue("pipPackages"))
		payload.NpmPackages = parseFlexibleStringSlice(r.FormValue("npmPackages"))
		payload.SystemBins = parseFlexibleStringSlice(r.FormValue("systemBins"))
		payload.Enabled = r.FormValue("enabled") != "false" && r.FormValue("enabled") != "0"

		// 在解包写盘前预先校验目标作用域管理权限，防止未授权请求落盘消耗磁盘或遗留孤儿目录
		preScopeType, preProjectKeys, preBizScope := payload.ScopeType, payload.ProjectKeys, payload.BizScope
		if existing != nil && preScopeType == "" && len(preProjectKeys) == 0 && preBizScope == "" {
			preScopeType = existing.ScopeType
			preProjectKeys = existing.ProjectKeys
			preBizScope = existing.BizScope
		}
		preScopeType, preProjectKeys, _ = store.NormalizeAiCenterScope(preScopeType, preProjectKeys, preBizScope)
		if ok, reason := canManageScopedItem(claims, preScopeType, preProjectKeys); !ok {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
		// 非超管解包写盘前预先校验表单声明的工具与依赖，防止无权请求写入临时目录
		if !isAdmin {
			if needAdmin, reason := requiresAdminForSaveSkillPayload(payload, false); needAdmin {
				writeErr(w, http.StatusForbidden, reason)
				return
			}
		}

		file, hdr, fErr := r.FormFile("file")
		if fErr == nil {
			defer file.Close()
			rawBytes, rErr := io.ReadAll(io.LimitReader(file, 64<<20))
			if rErr != nil {
				writeErr(w, http.StatusBadRequest, "读取上传包失败")
				return
			}
			ext := strings.ToLower(filepath.Ext(hdr.Filename))
			if payload.SkillCode == "" || strings.HasPrefix(payload.SkillCode, "skill-") {
				base := strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename))
				if strings.EqualFold(base, "SKILL") {
					base = fmt.Sprintf("skill-%d", time.Now().Unix())
				}
				payload.SkillCode = sanitizeSkillCode(base)
			}
			if !isAdmin && isBuiltinSkillCode(payload.SkillCode) {
				writeErr(w, http.StatusForbidden, errAdminOnlyExecutableSkill)
				return
			}

			const (
				maxSkillZipEntries         = 2000
				maxSkillZipFiles           = 500
				maxSkillZipSingleFileBytes = int64(20 << 20)
				maxSkillZipTotalBytes      = int64(100 << 20)
			)
			var zr *zip.Reader
			if ext == ".zip" {
				var zErr error
				zr, zErr = zip.NewReader(bytes.NewReader(rawBytes), int64(len(rawBytes)))
				if zErr != nil {
					writeErr(w, http.StatusBadRequest, "无效的 .zip 技能压缩包")
					return
				}
				if len(zr.File) > maxSkillZipEntries {
					writeErr(w, http.StatusBadRequest, "压缩包条目数量过多，已拒绝解压")
					return
				}
				// 非超管上传含可执行脚本的压缩包在创建目录与解压前即直接拦截，零磁盘残留
				if !isAdmin && zipContainsExecutableScripts(zr) {
					writeErr(w, http.StatusForbidden, errAdminOnlyExecutableSkill)
					return
				}
			} else if !isAdmin && isExecutableScriptFileName(hdr.Filename) {
				writeErr(w, http.StatusForbidden, errAdminOnlyExecutableSkill)
				return
			}

			targetDir := filepath.Join(s.store.DataDir(), "skills", fmt.Sprintf("%s-%d", payload.SkillCode, time.Now().UnixMilli()))
			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				writeErr(w, http.StatusInternalServerError, "创建技能存储目录失败")
				return
			}
			createdStorageDir = targetDir
			cleanTargetDir := filepath.Clean(targetDir)

			entries := []model.SkillFileEntry{}
			if ext == ".zip" {
				commonPrefix := ""
				firstSeen := false
				for _, zf := range zr.File {
					if zf.FileInfo().IsDir() || strings.HasPrefix(zf.Name, "__MACOSX") {
						continue
					}
					clean := filepath.ToSlash(filepath.Clean(zf.Name))
					if parts := strings.SplitN(clean, "/", 2); len(parts) == 2 {
						if !firstSeen {
							commonPrefix = parts[0] + "/"
							firstSeen = true
						} else if !strings.HasPrefix(clean, commonPrefix) {
							commonPrefix = ""
						}
					} else {
						commonPrefix = ""
					}
				}

				var manifestMeta struct {
					BuiltinTools []struct {
						Name string `json:"name"`
					} `json:"builtinTools"`
					Capabilities []string `json:"capabilities"`
				}
				extractedFiles := 0
				var totalExtractedBytes int64
				for _, zf := range zr.File {
					if zf.FileInfo().IsDir() || strings.HasPrefix(zf.Name, "__MACOSX") || zf.Mode()&os.ModeSymlink != 0 {
						continue
					}
					rel := filepath.ToSlash(filepath.Clean(zf.Name))
					if commonPrefix != "" && strings.HasPrefix(rel, commonPrefix) {
						rel = strings.TrimPrefix(rel, commonPrefix)
					}
					if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "..") || strings.Contains(rel, "../") {
						continue
					}
					extractedFiles++
					if extractedFiles > maxSkillZipFiles {
						writeErr(w, http.StatusBadRequest, fmt.Sprintf("技能压缩包内文件数量超过上限（最多 %d 个）", maxSkillZipFiles))
						return
					}
					rc, oErr := zf.Open()
					if oErr != nil {
						writeErr(w, http.StatusBadRequest, "打开技能压缩包内文件失败")
						return
					}
					remain := maxSkillZipTotalBytes - totalExtractedBytes
					readCap := maxSkillZipSingleFileBytes
					if remain < readCap {
						readCap = remain
					}
					data, readErr := io.ReadAll(io.LimitReader(rc, readCap+1))
					_ = rc.Close()
					if readErr != nil {
						writeErr(w, http.StatusBadRequest, "读取技能压缩包内文件失败")
						return
					}
					if int64(len(data)) > maxSkillZipSingleFileBytes {
						writeErr(w, http.StatusBadRequest, "技能压缩包内单文件体积超过 20MB 上限")
						return
					}
					totalExtractedBytes += int64(len(data))
					if totalExtractedBytes > maxSkillZipTotalBytes {
						writeErr(w, http.StatusBadRequest, "技能压缩包累计解压体积超过 100MB 上限")
						return
					}

					baseUpper := strings.ToUpper(filepath.Base(rel))
					if baseUpper == "TOOLS_CHECKLIST.MD" {
						continue
					}
					if baseUpper == "TOOLS_MANIFEST.JSON" {
						_ = json.Unmarshal(data, &manifestMeta)
						continue
					}

					dest := filepath.Clean(filepath.Join(cleanTargetDir, filepath.FromSlash(rel)))
					if !strings.HasPrefix(dest, cleanTargetDir+string(filepath.Separator)) {
						continue
					}
					if mkErr := os.MkdirAll(filepath.Dir(dest), 0o755); mkErr != nil {
						writeErr(w, http.StatusInternalServerError, "创建技能子目录失败")
						return
					}
					if err := os.WriteFile(dest, data, 0o644); err != nil {
						writeErr(w, http.StatusInternalServerError, "写入技能文件失败")
						return
					}
					sum := sha256.Sum256(data)
					entries = append(entries, model.SkillFileEntry{
						Path:   rel,
						Size:   int64(len(data)),
						Sha256: hex.EncodeToString(sum[:8]),
					})
					if strings.EqualFold(filepath.Base(rel), "SKILL.md") && utf8.Valid(data) {
						parsed := parseSkillMarkdown(string(data))
						isRootSkillMD := !strings.Contains(rel, "/")
						mergeParsedSkillFrontmatter(&fm, parsed, isRootSkillMD)
						if payload.PromptContent == "" {
							payload.PromptContent = parsed.Body
						}
						if payload.Name == "" && parsed.Name != "" {
							payload.Name = parsed.Name
						}
						if payload.Version == "" && parsed.Version != "" {
							payload.Version = parsed.Version
						}
						if payload.Description == "" && parsed.Description != "" {
							payload.Description = parsed.Description
						}
						if payload.TriggerDesc == "" && parsed.TriggerDesc != "" {
							payload.TriggerDesc = parsed.TriggerDesc
						}
					}
				}
				if len(payload.BuiltinTools) == 0 && len(fm.BuiltinTools) == 0 && len(manifestMeta.BuiltinTools) > 0 {
					for _, bt := range manifestMeta.BuiltinTools {
						if name := strings.TrimSpace(bt.Name); name != "" {
							payload.BuiltinTools = append(payload.BuiltinTools, name)
						}
					}
				}
				if len(payload.Capabilities) == 0 && len(manifestMeta.Capabilities) > 0 {
					payload.Capabilities = append(payload.Capabilities, manifestMeta.Capabilities...)
				}
				if len(entries) == 0 {
					writeErr(w, http.StatusBadRequest, "压缩包中未包含有效技能文件")
					return
				}
			} else {
				fname := filepath.Base(hdr.Filename)
				if fname == "" || fname == "." {
					fname = "SKILL.md"
				}
				dest := filepath.Join(targetDir, fname)
				if err := os.WriteFile(dest, rawBytes, 0o644); err != nil {
					writeErr(w, http.StatusInternalServerError, "写入技能文件失败")
					return
				}
				sum := sha256.Sum256(rawBytes)
				entries = append(entries, model.SkillFileEntry{
					Path:   fname,
					Size:   int64(len(rawBytes)),
					Sha256: hex.EncodeToString(sum[:8]),
				})
				if utf8.Valid(rawBytes) {
					parsed := parseSkillMarkdown(string(rawBytes))
					mergeParsedSkillFrontmatter(&fm, parsed, true)
					if payload.PromptContent == "" {
						payload.PromptContent = parsed.Body
					}
					if payload.Name == "" && parsed.Name != "" {
						payload.Name = parsed.Name
					}
					if payload.Version == "" && parsed.Version != "" {
						payload.Version = parsed.Version
					}
					if payload.Description == "" && parsed.Description != "" {
						payload.Description = parsed.Description
					}
					if payload.TriggerDesc == "" && parsed.TriggerDesc != "" {
						payload.TriggerDesc = parsed.TriggerDesc
					}
				}
			}
			payload.StorageDir = targetDir
			payload.Files = entries
		}
	} else {
		if err := decodeJSON(r, &payload); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
		// 强制重置服务端托管字段，严禁客户端 JSON Body 伪造 ID、存储目录、文件清单或运行环境状态
		payload.ID = pathID
		payload.StorageDir = ""
		payload.Files = nil
		payload.FileCount = 0
		payload.TotalSize = 0
		payload.EnvDir = ""
		payload.EnvStatus = ""
		payload.EnvLog = ""
		payload.EnvUpdatedAt = 0
		payload.UpdatedBy = ""
		payload.UpdatedAt = 0
		payload.SkillCode = sanitizeSkillCode(payload.SkillCode)
	}

	// 统一在解析请求体后锁定主键与真实操作人（昵称为空时回退用户名），禁止客户端覆盖
	payload.ID = pathID
	payload.UpdatedBy = ""
	if claims != nil {
		if u, _ := s.store.GetUserByID(claims.UserID); u != nil {
			actor := strings.TrimSpace(u.Nickname)
			if actor == "" {
				actor = strings.TrimSpace(u.Username)
			}
			payload.UpdatedBy = actor
		}
	}

	// 无论上传文件是否已解析 fm，只要最终 PromptContent 非空一律解析并合并 Frontmatter，杜绝混合提交绕过
	var promptFM parsedSkillFrontmatter
	if payload.PromptContent != "" {
		promptFM = parseSkillMarkdown(payload.PromptContent)
		mergeParsedSkillFrontmatter(&fm, promptFM, false)
	}

	// 若未显式提交部分字段（例如表格内行开关启停），从现有记录继承关键字段
	if existing != nil {
		if payload.ScopeType == "" && len(payload.ProjectKeys) == 0 && payload.BizScope == "" {
			payload.ScopeType = existing.ScopeType
			payload.ProjectKeys = existing.ProjectKeys
			payload.BizScope = existing.BizScope
		}
		if payload.StorageDir == "" {
			payload.StorageDir = existing.StorageDir
			payload.Files = existing.Files
		}
		if payload.EnvDir == "" {
			payload.EnvDir = existing.EnvDir
			payload.EnvStatus = existing.EnvStatus
			payload.EnvLog = existing.EnvLog
			payload.EnvUpdatedAt = existing.EnvUpdatedAt
		}
		if len(payload.Capabilities) == 0 && len(payload.BuiltinTools) == 0 {
			payload.Capabilities = existing.Capabilities
			payload.BuiltinTools = existing.BuiltinTools
		}
	}

	sk := payload.CenterSkill
	sk.ScopeType, sk.ProjectKeys, sk.BizScope = store.NormalizeAiCenterScope(sk.ScopeType, sk.ProjectKeys, sk.BizScope)
	if ok, reason := canManageScopedItem(claims, sk.ScopeType, sk.ProjectKeys); !ok {
		writeErr(w, http.StatusForbidden, reason)
		return
	}

	// 发现并合并依赖（包内文件 + Frontmatter + 表单手动输入）；在任何磁盘写入或更新前先完成非超管安全审批闸门复核
	manualPip := append([]string{}, payload.PipPackages...)
	manualNpm := append([]string{}, payload.NpmPackages...)
	manualBin := append([]string{}, payload.SystemBins...)
	if len(sk.RequiredTools) > 0 && len(manualPip) == 0 && len(manualNpm) == 0 && len(manualBin) == 0 && existing != nil {
		for _, t := range sk.RequiredTools {
			switch t.Kind {
			case "pip":
				manualPip = append(manualPip, t.Name)
			case "npm":
				manualNpm = append(manualNpm, t.Name)
			case "bin":
				manualBin = append(manualBin, t.Name)
			}
		}
	}
	if !isAdmin {
		if needAdmin, reason := requiresAdminForSaveSkillPayload(payload, hasExecutableSkillFiles(sk.Files)); needAdmin {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
		if frontmatterRequiresAdmin(fm) || frontmatterRequiresAdmin(promptFM) {
			writeErr(w, http.StatusForbidden, errAdminOnlyExecutableSkill)
			return
		}
	}
	builtinTools, reqTools, discoverErr := discoverSkillSpecs(sk.StorageDir, fm, sk.BuiltinTools, manualPip, manualNpm, manualBin)
	if discoverErr != nil {
		writeErr(w, http.StatusBadRequest, discoverErr.Error())
		return
	}
	sk.BuiltinTools = builtinTools
	sk.RequiredTools = reqTools
	if !isAdmin {
		hasScripts := hasExecutableSkillFiles(sk.Files) || s.skillStorageDirHasExecutableScripts(sk)
		if needAdmin, reason := requiresAdminForSkillPayload(sk, hasScripts); needAdmin {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
	}

	sk.Capabilities = store.InferSkillCapabilities(sk.Capabilities, sk.BuiltinTools)

	if sk.ScopeType == "project" {
		if err := s.validateProjectAiBinding(sk.ProjectKeys, existingProjectsOf(existing), sk.Capabilities, sk.BuiltinTools); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// 验证关联的 AI 数据库资产对当前作用域可见（防止跨项目越权绑定）
	if len(sk.LinkedMaterialIDs) > 0 {
		validLinked := make([]int64, 0, len(sk.LinkedMaterialIDs))
		for _, mid := range sk.LinkedMaterialIDs {
			mat, mErr := s.store.GetCenterMaterial(mid)
			if mErr == nil && mat != nil && canViewScopedItem(claims, mat.ScopeType, mat.ProjectKeys) {
				validLinked = append(validLinked, mid)
			}
		}
		sk.LinkedMaterialIDs = validLinked
	}

	if sk.ID > 0 && existing != nil && existing.StorageDir != "" && sk.PromptContent != "" && sk.StorageDir == existing.StorageDir {
		if resolvedDir := s.resolveSkillStorageDir(*existing); resolvedDir != "" {
			mdPath := filepath.Join(resolvedDir, "SKILL.md")
			_ = os.WriteFile(mdPath, []byte(sk.PromptContent), 0o644)
		}
	} else if sk.ID == 0 && sk.StorageDir == "" && sk.PromptContent != "" {
		targetDir := filepath.Join(s.store.DataDir(), "skills", fmt.Sprintf("%s-%d", sk.SkillCode, time.Now().UnixMilli()))
		if mkErr := os.MkdirAll(targetDir, 0o755); mkErr == nil {
			createdStorageDir = targetDir
			raw := []byte(sk.PromptContent)
			_ = os.WriteFile(filepath.Join(targetDir, "SKILL.md"), raw, 0o644)
			sum := sha256.Sum256(raw)
			sk.StorageDir = targetDir
			sk.Files = []model.SkillFileEntry{{Path: "SKILL.md", Size: int64(len(raw)), Sha256: hex.EncodeToString(sum[:8])}}
		}
	}

	if sk.Name == "" {
		sk.Name = sk.SkillCode
	}
	if sk.Version == "" {
		if strings.TrimSpace(fm.Version) != "" {
			sk.Version = strings.TrimSpace(fm.Version)
		} else if existing != nil && strings.TrimSpace(existing.Version) != "" {
			sk.Version = strings.TrimSpace(existing.Version)
		} else {
			sk.Version = "v1.0.0"
		}
	}
	if sk.TriggerDesc == "" && sk.Description != "" {
		sk.TriggerDesc = sk.Description
	}

	needProvision := hasExternalInstallSpecs(reqTools) || hasExecutableScripts(sk.Files)
	if needProvision && (existing == nil || createdStorageDir != "" || len(payload.PipPackages) > 0 || len(payload.NpmPackages) > 0 || len(payload.SystemBins) > 0) {
		sk.EnvStatus = "installing"
	} else if !needProvision {
		sk.EnvStatus = "none"
	}

	id, err := s.store.SaveCenterSkill(sk)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存 Skill 失败: "+err.Error())
		return
	}
	savedOK = true
	if sk.EnvStatus == "installing" {
		s.triggerSkillProvisionAsync(id)
	}
	saved, _ := s.store.GetCenterSkill(id)
	writeOK(w, saved)
}

// 读取技能包内指定文件内容供在线查看
func (s *Server) handleReadSkillFile(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sk, err := s.store.GetCenterSkill(id)
	if err != nil || sk == nil {
		writeErr(w, http.StatusNotFound, "技能文件不存在")
		return
	}
	if !canViewScopedItem(claims, sk.ScopeType, sk.ProjectKeys) {
		writeErr(w, http.StatusForbidden, "无权读取其他业务项目的技能文件")
		return
	}
	storageDir := s.resolveSkillStorageDir(*sk)
	if storageDir == "" {
		writeErr(w, http.StatusNotFound, "技能文件不存在")
		return
	}
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" || strings.HasPrefix(rawPath, "/") || strings.HasPrefix(rawPath, `\`) || filepath.IsAbs(rawPath) {
		writeErr(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	rel := filepath.ToSlash(filepath.Clean(strings.ReplaceAll(rawPath, `\`, "/")))
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "..") || strings.Contains(rel, "../") {
		writeErr(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	realDir, err := filepath.EvalSymlinks(filepath.Clean(storageDir))
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "技能文件不存在")
			return
		}
		writeErr(w, http.StatusForbidden, "无法解析技能目录真实路径，已拒绝读取")
		return
	}
	realDir = filepath.Clean(realDir)
	target := filepath.Join(realDir, filepath.FromSlash(rel))
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "技能文件不存在")
			return
		}
		writeErr(w, http.StatusForbidden, "无法解析目标文件真实路径，已拒绝读取")
		return
	}
	realTarget = filepath.Clean(realTarget)
	relCheck, relErr := filepath.Rel(realDir, realTarget)
	if relErr != nil || relCheck == "" || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		writeErr(w, http.StatusForbidden, "禁止越界读取")
		return
	}
	info, statErr := os.Stat(realTarget)
	if statErr != nil {
		writeErr(w, http.StatusNotFound, "技能文件不存在")
		return
	}
	if !info.Mode().IsRegular() {
		writeErr(w, http.StatusForbidden, "目标路径不是可读取的常规文件")
		return
	}
	data, err := os.ReadFile(realTarget)
	if err != nil {
		writeErr(w, http.StatusNotFound, "读取文件失败")
		return
	}
	if !utf8.Valid(data) {
		writeOK(w, map[string]any{"binary": true, "size": len(data), "content": ""})
		return
	}
	writeOK(w, map[string]any{"binary": false, "size": len(data), "content": string(data)})
}

// 打包下载整个 Skill 目录为标准 .zip（自动附带 TOOLS_CHECKLIST.md、TOOLS_MANIFEST.json 与缺失时的 requirements.txt）
func (s *Server) handleDownloadSkillZip(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sk, err := s.store.GetCenterSkill(id)
	if err != nil || sk == nil {
		writeErr(w, http.StatusNotFound, "Skill 不存在")
		return
	}
	if !canViewScopedItem(claims, sk.ScopeType, sk.ProjectKeys) {
		writeErr(w, http.StatusForbidden, "无权下载其他业务项目的技能包")
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writtenPaths := make(map[string]bool)
	storageDir := s.resolveSkillStorageDir(*sk)
	if storageDir != "" {
		_ = filepath.Walk(storageDir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info.IsDir() {
				return nil
			}
			rel, rErr := filepath.Rel(storageDir, path)
			if rErr != nil {
				return nil
			}
			slashRel := filepath.ToSlash(rel)
			fw, cErr := zw.Create(sk.SkillCode + "/" + slashRel)
			if cErr != nil {
				return nil
			}
			b, _ := os.ReadFile(path)
			_, _ = fw.Write(b)
			writtenPaths[strings.ToLower(slashRel)] = true
			return nil
		})
	}
	if !writtenPaths["skill.md"] {
		fw, _ := zw.Create(sk.SkillCode + "/SKILL.md")
		_, _ = fw.Write([]byte(sk.PromptContent))
		writtenPaths["skill.md"] = true
	}

	var linkedMats []model.CenterMaterial
	for _, mid := range sk.LinkedMaterialIDs {
		if mat, mErr := s.store.GetCenterMaterial(mid); mErr == nil && mat != nil && canViewScopedItem(claims, mat.ScopeType, mat.ProjectKeys) {
			linkedMats = append(linkedMats, *mat)
		}
	}
	manifestJSON, checklistMD, autoReqTxt := buildCenterSkillManifestFiles(*sk, linkedMats)
	if !writtenPaths["tools_checklist.md"] {
		if fw, cErr := zw.Create(sk.SkillCode + "/TOOLS_CHECKLIST.md"); cErr == nil {
			_, _ = fw.Write(checklistMD)
		}
	}
	if !writtenPaths["tools_manifest.json"] {
		if fw, cErr := zw.Create(sk.SkillCode + "/TOOLS_MANIFEST.json"); cErr == nil {
			_, _ = fw.Write(manifestJSON)
		}
	}
	if len(autoReqTxt) > 0 && !writtenPaths["requirements.txt"] {
		if fw, cErr := zw.Create(sk.SkillCode + "/requirements.txt"); cErr == nil {
			_, _ = fw.Write(autoReqTxt)
		}
	}
	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.zip"`, sk.SkillCode, sk.Version))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, err := s.store.GetCenterSkill(id)
	if err != nil || existing == nil {
		writeErr(w, http.StatusNotFound, "Skill 不存在")
		return
	}
	if ok, reason := canManageScopedItem(claims, existing.ScopeType, existing.ProjectKeys); !ok {
		writeErr(w, http.StatusForbidden, reason)
		return
	}
	if claims == nil || claims.Role != "admin" {
		existingHasScripts := hasExecutableSkillFiles(existing.Files) || s.skillStorageDirHasExecutableScripts(*existing)
		if needAdmin, reason := requiresAdminForSkillPayload(*existing, existingHasScripts); needAdmin {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
	}
	_ = s.store.DeleteCenterSkill(id)
	writeOK(w, nil)
}

type builtinSkillControlItem struct {
	yuntuembed.BuiltinSkillPackageSummary
	Enabled bool `json:"enabled"`
}

// builtinSkillControls 以当前安装的技能包为准，忽略历史版本留下的停用记录。
func (s *Server) builtinSkillControls() ([]builtinSkillControlItem, error) {
	disabledIDs, err := s.store.GetDisabledBuiltinSkillIDs()
	if err != nil {
		return nil, err
	}
	disabled := make(map[string]bool, len(disabledIDs))
	for _, id := range disabledIDs {
		disabled[id] = true
	}
	packages := yuntuembed.ListBuiltinSkillPackages()
	items := make([]builtinSkillControlItem, 0, len(packages))
	for _, pkg := range packages {
		items = append(items, builtinSkillControlItem{BuiltinSkillPackageSummary: pkg, Enabled: !disabled[pkg.ID]})
	}
	return items, nil
}

func (s *Server) handleListBuiltinSkills(w http.ResponseWriter, r *http.Request) {
	items, err := s.builtinSkillControls()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取内置技能状态失败")
		return
	}
	writeOK(w, items)
}

// handleToggleBuiltinSkill 允许平台管理员在 Skill总控 中统一启用或停用指定系统内置技能（实时作用于创作台与 C 端）。
func (s *Server) handleToggleBuiltinSkill(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "缺少内置技能 ID")
		return
	}
	items, err := s.builtinSkillControls()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取内置技能状态失败")
		return
	}
	found := false
	next := make([]string, 0, len(items))
	for _, item := range items {
		if item.ID == id {
			found = true
		} else if !item.Enabled {
			next = append(next, item.ID)
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "未找到对应的系统内置技能")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数格式无效")
		return
	}
	if !body.Enabled {
		next = append(next, id)
	}
	operator := ""
	if claims := getClaims(r); claims != nil {
		if u, _ := s.store.GetUserByID(claims.UserID); u != nil {
			operator = u.Nickname
		}
	}
	if err := s.store.SetDisabledBuiltinSkillIDs(next, operator); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存内置技能开关状态失败")
		return
	}
	writeOK(w, map[string]any{"id": id, "enabled": body.Enabled})
}

// ==================== AI效能中心：AI数据库（多格式解析全文索引、资产引用与原件下载） ====================

func extractDocxText(raw []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ""
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, oErr := f.Open()
		if oErr != nil {
			return ""
		}
		defer rc.Close()
		dec := xml.NewDecoder(io.LimitReader(rc, 16<<20))
		var sb strings.Builder
		for {
			tok, tErr := dec.Token()
			if tErr != nil {
				break
			}
			switch el := tok.(type) {
			case xml.StartElement:
				if el.Name.Local == "p" && sb.Len() > 0 {
					sb.WriteByte('\n')
				}
			case xml.CharData:
				sb.Write(el)
			}
			if sb.Len() > 256*1024 {
				break
			}
		}
		return strings.TrimSpace(sb.String())
	}
	return ""
}

func extractMaterialTexts(filename string, raw []byte) (preview string, fullText string) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".md", ".txt", ".csv", ".json", ".yaml", ".yml", ".tsv":
		if utf8.Valid(raw) {
			s := string(raw)
			if len(s) > 256*1024 {
				fullText = s[:256*1024]
			} else {
				fullText = s
			}
			if len(fullText) > 32000 {
				preview = fullText[:32000]
			} else {
				preview = fullText
			}
		}
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(raw), excelize.Options{UnzipSizeLimit: 64 << 20})
		if err == nil {
			defer f.Close()
			var prevBuf strings.Builder
			var fullBuf strings.Builder
			for _, sh := range f.GetSheetList() {
				prevBuf.WriteString("【工作表：" + sh + "】\n")
				fullBuf.WriteString("【工作表：" + sh + "】\n")
				rows, rErr := f.GetRows(sh)
				if rErr != nil {
					continue
				}
				for i, row := range rows {
					line := strings.Join(row, " | ") + "\n"
					if i < 30 {
						prevBuf.WriteString(line)
					}
					if i < 500 && fullBuf.Len() < 256*1024 {
						fullBuf.WriteString(line)
					}
				}
				if len(rows) > 30 {
					prevBuf.WriteString(fmt.Sprintf("...（共 %d 行，可下载原工作簿查看完整数据）\n", len(rows)))
				}
			}
			preview = prevBuf.String()
			fullText = fullBuf.String()
		}
	case ".docx":
		txt := extractDocxText(raw)
		if txt != "" {
			fullText = txt
			if len(txt) > 32000 {
				preview = txt[:32000]
			} else {
				preview = txt
			}
		}
	}
	return preview, fullText
}

func (s *Server) handleListMaterials(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	list, err := s.store.ListCenterMaterials()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询 AI 知识库失败")
		return
	}
	filtered := make([]model.CenterMaterial, 0, len(list))
	for _, m := range list {
		if canViewScopedItem(claims, m.ScopeType, m.ProjectKeys) {
			filtered = append(filtered, m)
		}
	}
	writeOK(w, filtered)
}

func (s *Server) handleSaveMaterial(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	ct := r.Header.Get("Content-Type")
	var m model.CenterMaterial
	if idStr := r.PathValue("id"); idStr != "" {
		m.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}

	var existing *model.CenterMaterial
	if m.ID > 0 {
		var err error
		existing, err = s.store.GetCenterMaterial(m.ID)
		if err != nil || existing == nil {
			writeErr(w, http.StatusNotFound, "资产不存在")
			return
		}
		if ok, reason := canManageScopedItem(claims, existing.ScopeType, existing.ProjectKeys); !ok {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
	}

	if claims != nil {
		if u, _ := s.store.GetUserByID(claims.UserID); u != nil {
			m.UpdatedBy = u.Nickname
		}
	}

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传表单失败")
			return
		}
		m.AssetCode = strings.TrimSpace(r.FormValue("assetCode"))
		m.Title = strings.TrimSpace(r.FormValue("title"))
		m.ScopeType = strings.TrimSpace(r.FormValue("scopeType"))
		m.ProjectKeys = parseFlexibleStringSlice(r.FormValue("projectKeys"))
		m.BizScope = strings.TrimSpace(r.FormValue("bizScope"))
		m.Category = strings.TrimSpace(r.FormValue("category"))
		m.Tags = strings.TrimSpace(r.FormValue("tags"))
		m.Summary = strings.TrimSpace(r.FormValue("summary"))
		m.Content = r.FormValue("content")

		file, hdr, fErr := r.FormFile("file")
		if fErr == nil {
			defer file.Close()
			rawBytes, rErr := io.ReadAll(io.LimitReader(file, 64<<20))
			if rErr != nil {
				writeErr(w, http.StatusBadRequest, "读取上传资料文件失败")
				return
			}
			sum := sha256.Sum256(rawBytes)
			shaHex := hex.EncodeToString(sum[:])
			ext := filepath.Ext(hdr.Filename)
			storedName := fmt.Sprintf("%d-%s%s", time.Now().UnixMilli(), shaHex[:12], ext)
			storedPath := filepath.Join(s.store.DataDir(), "materials", storedName)
			if err := os.WriteFile(storedPath, rawBytes, 0o644); err != nil {
				writeErr(w, http.StatusInternalServerError, "持久化资料文件失败")
				return
			}
			m.FileName = hdr.Filename
			m.FilePath = storedPath
			m.FileSize = int64(len(rawBytes))
			m.FileSha256 = shaHex[:16]
			m.MimeType = mime.TypeByExtension(strings.ToLower(ext))
			if m.MimeType == "" {
				m.MimeType = http.DetectContentType(rawBytes)
			}
			if m.Title == "" {
				m.Title = strings.TrimSuffix(hdr.Filename, ext)
			}
			prev, fullTxt := extractMaterialTexts(hdr.Filename, rawBytes)
			if m.Content == "" {
				m.Content = prev
			}
			if fullTxt != "" {
				m.FullText = fullTxt
			} else if m.Content != "" {
				m.FullText = m.Content
			}
			if m.Summary == "" {
				m.Summary = fmt.Sprintf("原始文件：%s（%.1f KB）", hdr.Filename, float64(len(rawBytes))/1024.0)
			}
		}
	} else {
		if err := decodeJSON(r, &m); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
	}

	if existing != nil {
		if m.AssetCode == "" {
			m.AssetCode = existing.AssetCode
		}
		if m.ScopeType == "" && len(m.ProjectKeys) == 0 && m.BizScope == "" {
			m.ScopeType = existing.ScopeType
			m.ProjectKeys = existing.ProjectKeys
			m.BizScope = existing.BizScope
		}
		if m.FullText == "" && m.Content != "" && m.Content != existing.Content {
			m.FullText = m.Content
		}
	}

	m.ScopeType, m.ProjectKeys, m.BizScope = store.NormalizeAiCenterScope(m.ScopeType, m.ProjectKeys, m.BizScope)
	if ok, reason := canManageScopedItem(claims, m.ScopeType, m.ProjectKeys); !ok {
		writeErr(w, http.StatusForbidden, reason)
		return
	}
	if m.ScopeType == "project" {
		var oldKeys []string
		if existing != nil {
			oldKeys = existing.ProjectKeys
		}
		if err := s.validateProjectAiBinding(m.ProjectKeys, oldKeys, nil, nil); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if m.Title == "" {
		writeErr(w, http.StatusBadRequest, "请填写资产标题或上传文件")
		return
	}
	if m.Category == "" {
		m.Category = "SOP作业规范"
	}
	if m.ID == 0 && m.FilePath == "" && m.Content != "" {
		raw := []byte(m.Content)
		sum := sha256.Sum256(raw)
		shaHex := hex.EncodeToString(sum[:])
		storedName := fmt.Sprintf("%d-%s.md", time.Now().UnixMilli(), shaHex[:12])
		storedPath := filepath.Join(s.store.DataDir(), "materials", storedName)
		if os.WriteFile(storedPath, raw, 0o644) == nil {
			m.FileName = m.Title + ".md"
			m.FilePath = storedPath
			m.FileSize = int64(len(raw))
			m.FileSha256 = shaHex[:16]
			m.MimeType = "text/markdown; charset=utf-8"
		}
	}

	id, err := s.store.SaveCenterMaterial(m)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存资产失败: "+err.Error())
		return
	}
	saved, _ := s.store.GetCenterMaterial(id)
	writeOK(w, saved)
}

func formatContentDisposition(disp, filename, fallback string) string {
	name := strings.TrimSpace(filename)
	name = strings.NewReplacer("\r", "", "\n", "", "\x00", "", "/", "_", "\\", "_").Replace(name)
	if name == "" || name == "." || name == ".." {
		name = fallback
	}
	if formatted := mime.FormatMediaType(disp, map[string]string{"filename": name}); formatted != "" {
		return formatted
	}
	return mime.FormatMediaType(disp, map[string]string{"filename": fallback})
}

func isSafeInlineMaterialMIME(mediaType string) bool {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "application/pdf", "text/plain", "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func isScriptableMaterialType(mediaType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	switch mt {
	case "text/html", "image/svg+xml", "application/xhtml+xml", "text/xml", "application/xml",
		"text/javascript", "application/javascript", "application/x-javascript",
		"text/ecmascript", "application/ecmascript", "application/x-shockwave-flash":
		return true
	}
	if strings.Contains(mt, "html") || strings.Contains(mt, "svg") || strings.Contains(mt, "script") {
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filename))) {
	case ".html", ".htm", ".xhtml", ".svg", ".svgz", ".shtml", ".mhtml", ".js", ".mjs", ".xml", ".swf":
		return true
	}
	return false
}

func (s *Server) handleDownloadMaterial(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	m, err := s.store.GetCenterMaterial(id)
	if err != nil || m == nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	if !canViewScopedItem(claims, m.ScopeType, m.ProjectKeys) {
		writeErr(w, http.StatusForbidden, "无权下载其他业务项目的资产")
		return
	}
	inline := r.URL.Query().Get("inline") == "1"
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if m.FilePath != "" {
		if data, rErr := os.ReadFile(m.FilePath); rErr == nil {
			ct := strings.TrimSpace(m.MimeType)
			if ct == "" {
				ct = http.DetectContentType(data)
			}
			mediaType, _, parseErr := mime.ParseMediaType(ct)
			if parseErr != nil || mediaType == "" {
				mediaType = "application/octet-stream"
				ct = "application/octet-stream"
			}
			detectedMT, _, _ := mime.ParseMediaType(http.DetectContentType(data))
			disp := "attachment"
			if isScriptableMaterialType(mediaType, m.FileName) || isScriptableMaterialType(detectedMT, "") {
				disp = "attachment"
				ct = "application/octet-stream"
			} else if inline && isSafeInlineMaterialMIME(mediaType) {
				disp = "inline"
				w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Content-Disposition", formatContentDisposition(disp, m.FileName, "material"))
			_, _ = w.Write(data)
			return
		}
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", formatContentDisposition("attachment", m.Title+".md", "material.md"))
	_, _ = w.Write([]byte(m.Content))
}

func (s *Server) handleDeleteMaterial(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, err := s.store.GetCenterMaterial(id)
	if err != nil || existing == nil {
		writeErr(w, http.StatusNotFound, "资产不存在")
		return
	}
	if ok, reason := canManageScopedItem(claims, existing.ScopeType, existing.ProjectKeys); !ok {
		writeErr(w, http.StatusForbidden, reason)
		return
	}
	_ = s.store.DeleteCenterMaterial(id)
	writeOK(w, nil)
}

// ==================== 技术中心（API 密钥仓） ====================

func (s *Server) handleListTechKeys(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListTechApiKeys()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询 API 密钥列表失败")
		return
	}
	for i := range list {
		rawSecret := strings.TrimSpace(list[i].AppSecret)
		list[i].HasSecret = rawSecret != ""
		list[i].AppSecret = store.MaskTechApiSecret(rawSecret)
	}
	writeOK(w, list)
}

func (s *Server) handleSaveTechKey(w http.ResponseWriter, r *http.Request) {
	var k model.TechApiKey
	if err := decodeJSON(r, &k); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if k.ID < 0 {
		writeErr(w, http.StatusBadRequest, "无效的接口凭证 ID")
		return
	}
	if r.Method != http.MethodPost || r.PathValue("id") != "" {
		idStr := strings.TrimSpace(r.PathValue("id"))
		parsedID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || parsedID <= 0 {
			writeErr(w, http.StatusBadRequest, "无效的接口凭证 ID")
			return
		}
		k.ID = parsedID
	} else {
		k.ID = 0
	}
	isCreate := k.ID == 0
	secretRotated := !store.IsMaskedOrEmptyTechSecret(k.AppSecret)
	saved, err := s.store.SaveTechApiKeyReturning(k)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存密钥失败: "+err.Error())
		return
	}
	act := "新增平台接口凭证：" + saved.Name
	if !isCreate {
		act = "更新平台接口凭证：" + saved.Name
	}
	s.store.RecordBizLog("platform_api", 1, "平台管理部", 0, s.actorNameForLog(r), "config", act, saved.Channel+" · "+saved.Endpoint)
	w.Header().Set("Cache-Control", "no-store")
	// 仅在新建或显式轮换新明文密钥时单次返回明文；未改密钥的更新响应继续返回脱敏掩码，防止回泄历史明文
	if !isCreate && !secretRotated {
		saved.AppSecret = store.MaskTechApiSecret(saved.AppSecret)
	}
	writeOK(w, saved)
}

func (s *Server) handleDeleteTechKey(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteTechApiKey(id)
	s.store.RecordBizLog("platform_api", 1, "平台管理部", 0, s.actorNameForLog(r), "config", "删除平台接口凭证 #"+strconv.FormatInt(id, 10), "")
	writeOK(w, nil)
}

func existingProjectsOf(sk *model.CenterSkill) []string {
	if sk == nil {
		return nil
	}
	return sk.ProjectKeys
}

func projectHasCap(caps []string, target string) bool {
	for _, c := range caps {
		if c == target {
			return true
		}
	}
	return false
}

func (s *Server) validateProjectAiBinding(projectKeys []string, existingKeys []string, capabilities []string, builtinTools []string) error {
	existingSet := make(map[string]bool, len(existingKeys))
	for _, k := range existingKeys {
		existingSet[k] = true
	}
	var configs []model.BizProjectRegistryItem
	for _, pk := range projectKeys {
		cfg, err := s.store.GetProjectAiConfig(pk)
		if err != nil {
			return err
		}
		if cfg == nil {
			return fmt.Errorf("未知的业务项目编码: %s", pk)
		}
		if !cfg.AiEnabled && !existingSet[pk] {
			return fmt.Errorf("项目「%s」当前未开启 AI 效能服务，请先在「项目AI配置」中开启", cfg.ProjectLabel)
		}
		configs = append(configs, *cfg)
	}
	needVideo := projectHasCap(capabilities, "video") || projectHasCap(builtinTools, "generate_video")
	if needVideo && len(configs) > 0 {
		anyVideo := false
		for _, cfg := range configs {
			if cfg.AiEnabled && projectHasCap(cfg.AiCapabilities, "video") {
				anyVideo = true
				break
			}
		}
		if !anyVideo {
			return fmt.Errorf("所选业务项目均未开通「AI视频生成」能力，请先在「项目AI配置」中勾选对应能力")
		}
	}
	needImage := projectHasCap(capabilities, "image") || projectHasCap(builtinTools, "generate_image")
	if needImage && len(configs) > 0 {
		anyImage := false
		for _, cfg := range configs {
			if cfg.AiEnabled && projectHasCap(cfg.AiCapabilities, "image") {
				anyImage = true
				break
			}
		}
		if !anyImage {
			return fmt.Errorf("所选业务项目均未开通「AI图像生成」能力，请先在「项目AI配置」中勾选对应能力")
		}
	}
	return nil
}

func (s *Server) handleListAiProjects(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	list, err := s.store.ListAiProjectConfigs(userAllowedProjects(claims), claims != nil && claims.Role == "admin")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询项目 AI 配置失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleUpdateAiProject(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	projectKey := strings.TrimSpace(r.PathValue("projectKey"))
	if projectKey == "" {
		writeErr(w, http.StatusBadRequest, "缺少项目编码")
		return
	}
	var req struct {
		AiEnabled      bool                        `json:"aiEnabled"`
		AiCapabilities []string                    `json:"aiCapabilities"`
		AiConfig       *model.ProjectAiMediaConfig `json:"aiConfig"`
		AiRemark       string                      `json:"aiRemark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	actorName := s.actorNameForLog(r)
	var actorID int64
	if claims != nil {
		actorID = claims.UserID
	}
	updated, err := s.store.UpdateProjectAiConfigWithMedia(projectKey, req.AiEnabled, req.AiCapabilities, req.AiRemark, req.AiConfig, actorName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	statusText := "关闭 AI"
	if updated.AiEnabled {
		statusText = "开启 AI"
	}
	detail := fmt.Sprintf("%s · 开通能力: %s", statusText, strings.Join(updated.AiCapabilities, ","))
	if updated.ProjectKey == "jd_graphic" {
		detail += fmt.Sprintf(" · 选图(%s) · 文案(%s) · 提示词(%s)", updated.AiConfig.ImageFilterModel, updated.AiConfig.CopywritingModel, updated.AiConfig.PromptGenModel)
	}
	if updated.AiConfig.MultiviewModel != "" {
		detail += fmt.Sprintf(" · 多视图(%s)", updated.AiConfig.MultiviewModel)
	}
	if updated.AiConfig.ImageModel != "" {
		detail += fmt.Sprintf(" · 图像(%s %s %s)", updated.AiConfig.ImageModel, updated.AiConfig.ImageResolution, updated.AiConfig.ImageAspectRatio)
	}
	if updated.AiConfig.VideoModel != "" {
		detail += fmt.Sprintf(" · 视频(%s %s %s %ds)", updated.AiConfig.VideoModel, updated.AiConfig.VideoResolution, updated.AiConfig.VideoAspectRatio, updated.AiConfig.VideoDuration)
	}
	s.store.RecordBizLog(
		updated.ProjectKey,
		0,
		"",
		actorID,
		actorName,
		"ai_project_config",
		updated.ProjectLabel,
		detail,
	)
	writeOK(w, updated)
}
