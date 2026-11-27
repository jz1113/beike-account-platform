package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

	"meituan-novel-backend/internal/model"
)

var safeCodeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeSkillCode(raw string) string {
	s := strings.TrimSpace(raw)
	s = safeCodeRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-.")
	if s == "" {
		s = fmt.Sprintf("skill-%d", time.Now().Unix())
	}
	return strings.ToLower(s)
}

// parseSkillMarkdown 解析 SKILL.md 的 YAML Frontmatter (name / description) 与完整正文
func parseSkillMarkdown(text string) (name, desc, body string) {
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	body = trimmed
	if !strings.HasPrefix(trimmed, "---") {
		return "", "", body
	}
	parts := strings.SplitN(trimmed, "---", 3)
	if len(parts) < 3 {
		return "", "", body
	}
	fm := parts[1]
	for _, line := range strings.Split(fm, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "name:") {
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(l, "name:")), `"'`)
		} else if strings.HasPrefix(l, "description:") {
			v := strings.TrimSpace(strings.TrimPrefix(l, "description:"))
			if v != ">" && v != "|" {
				desc = strings.Trim(v, `"'`)
			}
		}
	}
	return name, desc, trimmed
}

// ==================== 数据中心：Skill 技能库（真实磁盘压缩包解压、文件树管理与整包下载） ====================

func (s *Server) handleListSkills(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListCenterSkills()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询 Skill 技能库失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveSkill(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	var sk model.CenterSkill
	if idStr := r.PathValue("id"); idStr != "" {
		sk.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}

	claims := getClaims(r)
	if claims != nil {
		if u, _ := s.store.GetUserByID(claims.UserID); u != nil {
			sk.UpdatedBy = u.Nickname
		}
	}

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传文件失败")
			return
		}
		sk.SkillCode = sanitizeSkillCode(r.FormValue("skillCode"))
		sk.Name = strings.TrimSpace(r.FormValue("name"))
		sk.BizScope = strings.TrimSpace(r.FormValue("bizScope"))
		sk.Version = strings.TrimSpace(r.FormValue("version"))
		sk.Description = strings.TrimSpace(r.FormValue("description"))
		sk.PromptContent = r.FormValue("promptContent")
		sk.Enabled = r.FormValue("enabled") != "false" && r.FormValue("enabled") != "0"

		file, hdr, fErr := r.FormFile("file")
		if fErr == nil {
			defer file.Close()
			rawBytes, rErr := io.ReadAll(io.LimitReader(file, 64<<20))
			if rErr != nil {
				writeErr(w, http.StatusBadRequest, "读取上传包失败")
				return
			}
			ext := strings.ToLower(filepath.Ext(hdr.Filename))
			if sk.SkillCode == "" || strings.HasPrefix(sk.SkillCode, "skill-") {
				base := strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename))
				if strings.EqualFold(base, "SKILL") {
					base = fmt.Sprintf("skill-%d", time.Now().Unix())
				}
				sk.SkillCode = sanitizeSkillCode(base)
			}
			targetDir := filepath.Join(s.store.DataDir(), "skills", fmt.Sprintf("%s-%d", sk.SkillCode, time.Now().UnixMilli()))
			if err := os.MkdirAll(targetDir, 0o755); err != nil {
				writeErr(w, http.StatusInternalServerError, "创建技能存储目录失败")
				return
			}

			entries := []model.SkillFileEntry{}
			if ext == ".zip" {
				zr, zErr := zip.NewReader(bytes.NewReader(rawBytes), int64(len(rawBytes)))
				if zErr != nil {
					writeErr(w, http.StatusBadRequest, "无效的 .zip 技能压缩包")
					return
				}
				// 检测公共单层根目录前缀并自动剥离
				commonPrefix := ""
				for idx, zf := range zr.File {
					if strings.HasPrefix(zf.Name, "__MACOSX") {
						continue
					}
					clean := filepath.ToSlash(filepath.Clean(zf.Name))
					if parts := strings.SplitN(clean, "/", 2); len(parts) == 2 {
						if idx == 0 {
							commonPrefix = parts[0] + "/"
						} else if !strings.HasPrefix(clean, commonPrefix) {
							commonPrefix = ""
						}
					} else {
						commonPrefix = ""
					}
				}

				for _, zf := range zr.File {
					if zf.FileInfo().IsDir() || strings.HasPrefix(zf.Name, "__MACOSX") {
						continue
					}
					rel := filepath.ToSlash(filepath.Clean(zf.Name))
					if commonPrefix != "" && strings.HasPrefix(rel, commonPrefix) {
						rel = strings.TrimPrefix(rel, commonPrefix)
					}
					if rel == "" || strings.HasPrefix(rel, "..") || strings.Contains(rel, "../") {
						continue
					}
					rc, oErr := zf.Open()
					if oErr != nil {
						continue
					}
					data, _ := io.ReadAll(io.LimitReader(rc, 20<<20))
					rc.Close()

					dest := filepath.Join(targetDir, filepath.FromSlash(rel))
					_ = os.MkdirAll(filepath.Dir(dest), 0o755)
					if err := os.WriteFile(dest, data, 0o644); err != nil {
						continue
					}
					sum := sha256.Sum256(data)
					entries = append(entries, model.SkillFileEntry{
						Path:   rel,
						Size:   int64(len(data)),
						Sha256: hex.EncodeToString(sum[:8]),
					})
					if strings.EqualFold(filepath.Base(rel), "SKILL.md") && utf8.Valid(data) {
						fmName, fmDesc, body := parseSkillMarkdown(string(data))
						if sk.PromptContent == "" {
							sk.PromptContent = body
						}
						if sk.Name == "" && fmName != "" {
							sk.Name = fmName
						}
						if sk.Description == "" && fmDesc != "" {
							sk.Description = fmDesc
						}
					}
				}
				if len(entries) == 0 {
					writeErr(w, http.StatusBadRequest, "压缩包中未包含有效技能文件")
					return
				}
			} else {
				// 单文件上传（如 SKILL.md / .md / .txt / .py）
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
					fmName, fmDesc, body := parseSkillMarkdown(string(rawBytes))
					if sk.PromptContent == "" {
						sk.PromptContent = body
					}
					if sk.Name == "" && fmName != "" {
						sk.Name = fmName
					}
					if sk.Description == "" && fmDesc != "" {
						sk.Description = fmDesc
					}
				}
			}
			sk.StorageDir = targetDir
			sk.Files = entries
		}
	} else {
		if err := decodeJSON(r, &sk); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
		sk.SkillCode = sanitizeSkillCode(sk.SkillCode)
	}

	if sk.ID > 0 && sk.StorageDir == "" {
		if existing, err := s.store.GetCenterSkill(sk.ID); err == nil && existing != nil && existing.StorageDir != "" && sk.PromptContent != "" {
			mdPath := filepath.Join(existing.StorageDir, "SKILL.md")
			_ = os.WriteFile(mdPath, []byte(sk.PromptContent), 0o644)
		}
	} else if sk.ID == 0 && sk.StorageDir == "" && sk.PromptContent != "" {
		// 在线新建时同步在磁盘落盘生成真实 SKILL.md 文件
		targetDir := filepath.Join(s.store.DataDir(), "skills", fmt.Sprintf("%s-%d", sk.SkillCode, time.Now().UnixMilli()))
		_ = os.MkdirAll(targetDir, 0o755)
		raw := []byte(sk.PromptContent)
		_ = os.WriteFile(filepath.Join(targetDir, "SKILL.md"), raw, 0o644)
		sum := sha256.Sum256(raw)
		sk.StorageDir = targetDir
		sk.Files = []model.SkillFileEntry{{Path: "SKILL.md", Size: int64(len(raw)), Sha256: hex.EncodeToString(sum[:8])}}
	}

	if sk.Name == "" {
		sk.Name = sk.SkillCode
	}
	if sk.BizScope == "" {
		sk.BizScope = "通用AIGC中台"
	}
	if sk.Version == "" {
		sk.Version = "v1.0.0"
	}

	id, err := s.store.SaveCenterSkill(sk)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存 Skill 失败: "+err.Error())
		return
	}
	saved, _ := s.store.GetCenterSkill(id)
	writeOK(w, saved)
}

// 读取技能包内指定文件内容供在线查看
func (s *Server) handleReadSkillFile(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sk, err := s.store.GetCenterSkill(id)
	if err != nil || sk == nil || sk.StorageDir == "" {
		writeErr(w, http.StatusNotFound, "技能文件不存在")
		return
	}
	rel := filepath.ToSlash(filepath.Clean(r.URL.Query().Get("path")))
	if rel == "" || strings.HasPrefix(rel, "..") || strings.Contains(rel, "../") {
		writeErr(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	target := filepath.Join(sk.StorageDir, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, sk.StorageDir) {
		writeErr(w, http.StatusForbidden, "禁止越界读取")
		return
	}
	data, err := os.ReadFile(target)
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

// 打包下载整个 Skill 目录为标准 .zip
func (s *Server) handleDownloadSkillZip(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sk, err := s.store.GetCenterSkill(id)
	if err != nil || sk == nil {
		writeErr(w, http.StatusNotFound, "Skill 不存在")
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if sk.StorageDir != "" {
		_ = filepath.Walk(sk.StorageDir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info.IsDir() {
				return nil
			}
			rel, rErr := filepath.Rel(sk.StorageDir, path)
			if rErr != nil {
				return nil
			}
			fw, cErr := zw.Create(sk.SkillCode + "/" + filepath.ToSlash(rel))
			if cErr != nil {
				return nil
			}
			b, _ := os.ReadFile(path)
			_, _ = fw.Write(b)
			return nil
		})
	} else {
		fw, _ := zw.Create(sk.SkillCode + "/SKILL.md")
		_, _ = fw.Write([]byte(sk.PromptContent))
	}
	_ = zw.Close()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.zip"`, sk.SkillCode, sk.Version))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteCenterSkill(id)
	writeOK(w, nil)
}

// ==================== 数据中心：AIGC 参考资料库（真实多格式文件落盘上传、解析预览与原件下载） ====================

func extractMaterialPreview(filename string, raw []byte) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".md", ".txt", ".csv", ".json", ".yaml", ".yml", ".tsv":
		if utf8.Valid(raw) {
			s := string(raw)
			if len(s) > 32000 {
				return s[:32000]
			}
			return s
		}
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(raw))
		if err == nil {
			defer f.Close()
			var sb strings.Builder
			for _, sh := range f.GetSheetList() {
				sb.WriteString("【工作表：" + sh + "】\n")
				rows, rErr := f.GetRows(sh)
				if rErr != nil {
					continue
				}
				limit := len(rows)
				if limit > 30 {
					limit = 30
				}
				for i := 0; i < limit; i++ {
					sb.WriteString(strings.Join(rows[i], " | ") + "\n")
				}
				if len(rows) > 30 {
					sb.WriteString(fmt.Sprintf("...（共 %d 行，可下载原工作簿查看完整数据）\n", len(rows)))
				}
			}
			return sb.String()
		}
	}
	return ""
}

func (s *Server) handleListMaterials(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListCenterMaterials()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询参考资料库失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveMaterial(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	var m model.CenterMaterial
	if idStr := r.PathValue("id"); idStr != "" {
		m.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}

	claims := getClaims(r)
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
		m.Title = strings.TrimSpace(r.FormValue("title"))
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
			if m.Content == "" {
				m.Content = extractMaterialPreview(hdr.Filename, rawBytes)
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

	if m.Title == "" {
		writeErr(w, http.StatusBadRequest, "请填写资料标题或上传文件")
		return
	}
	if m.BizScope == "" {
		m.BizScope = "通用AIGC中台"
	}
	if m.Category == "" {
		m.Category = "渠道SOP规范"
	}
	// 纯文本录入且无附件时，同步生成 .md 物理文件落盘，保证每份资料均有真实文件可下载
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
		writeErr(w, http.StatusBadRequest, "保存资料失败: "+err.Error())
		return
	}
	saved, _ := s.store.GetCenterMaterial(id)
	writeOK(w, saved)
}

func (s *Server) handleDownloadMaterial(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	m, err := s.store.GetCenterMaterial(id)
	if err != nil || m == nil {
		writeErr(w, http.StatusNotFound, "资料不存在")
		return
	}
	inline := r.URL.Query().Get("inline") == "1"
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	if m.FilePath != "" {
		if data, rErr := os.ReadFile(m.FilePath); rErr == nil {
			ct := m.MimeType
			if ct == "" {
				ct = "application/octet-stream"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, m.FileName))
			_, _ = w.Write(data)
			return
		}
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s.md"`, disp, m.Title))
	_, _ = w.Write([]byte(m.Content))
}

func (s *Server) handleDeleteMaterial(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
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
	writeOK(w, list)
}

func (s *Server) handleSaveTechKey(w http.ResponseWriter, r *http.Request) {
	var k model.TechApiKey
	if err := decodeJSON(r, &k); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		k.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if err := s.store.SaveTechApiKey(k); err != nil {
		writeErr(w, http.StatusBadRequest, "保存密钥失败: "+err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleDeleteTechKey(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteTechApiKey(id)
	writeOK(w, nil)
}
