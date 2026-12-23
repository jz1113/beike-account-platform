package server

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

func (s *Server) currentActor(r *http.Request) (userID, orgID, groupID int64, name string, isGlobal bool) {
	u := getCurrentUser(r)
	if u == nil {
		return 0, -1, 0, "", false
	}
	global := u.Role == "admin" || (u.HasProject("quark_account") && !u.IsExternalSupplier())
	scopedOrg := u.OrgID
	if !global && scopedOrg <= 1 {
		scopedOrg = -1
	}
	return u.ID, scopedOrg, u.GroupID, u.Nickname, global
}

// ==================== 1. 机构、群组与准入门槛设置 ====================

func (s *Server) handleListQuarkOrgs(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, global := s.currentActor(r)
	list, err := s.store.ListQuarkOrgs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取机构列表失败")
		return
	}
	if !global {
		filtered := make([]model.QuarkOrg, 0, 1)
		for _, o := range list {
			if o.ID == orgID {
				filtered = append(filtered, o)
			}
		}
		list = filtered
	}
	writeOK(w, list)
}

func (s *Server) handleSaveQuarkOrg(w http.ResponseWriter, r *http.Request) {
	var o model.QuarkOrg
	if err := decodeJSON(r, &o); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		o.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	id, err := s.store.SaveQuarkOrg(o)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int64{"id": id})
}

func (s *Server) handleDeleteQuarkOrg(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteQuarkOrg(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleListQuarkGroups(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if !global {
		qOrg = actorOrgID
	}
	list, err := s.store.ListQuarkGroups(qOrg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取群组列表失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveQuarkGroup(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	var g model.QuarkGroup
	if err := decodeJSON(r, &g); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		g.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if !global {
		if actorOrgID <= 1 {
			writeErr(w, http.StatusForbidden, "无权操作机构分组")
			return
		}
		g.OrgID = actorOrgID
		if g.ID > 0 {
			ownGroups, _ := s.store.ListQuarkGroups(actorOrgID)
			found := false
			for _, item := range ownGroups {
				if item.ID == g.ID {
					found = true
					break
				}
			}
			if !found {
				writeErr(w, http.StatusForbidden, "无权修改其他机构的分组")
				return
			}
		}
	}
	id, err := s.store.SaveQuarkGroup(g)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int64{"id": id})
}

func (s *Server) handleDeleteQuarkGroup(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if !global {
		ownGroups, _ := s.store.ListQuarkGroups(actorOrgID)
		found := false
		for _, item := range ownGroups {
			if item.ID == id {
				found = true
				break
			}
		}
		if !found {
			writeErr(w, http.StatusForbidden, "无权删除其他机构的分组")
			return
		}
	}
	if err := s.store.DeleteQuarkGroup(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleGetQuarkSettings(w http.ResponseWriter, _ *http.Request) {
	st, err := s.store.GetQuarkSettings()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取准入设置失败")
		return
	}
	writeOK(w, st)
}

func (s *Server) handleSaveQuarkSettings(w http.ResponseWriter, r *http.Request) {
	var st model.QuarkAdmissionSettings
	if err := decodeJSON(r, &st); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := s.store.SaveQuarkSettings(st); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, st)
}

func (s *Server) handleGetQuarkRejectReasons(w http.ResponseWriter, _ *http.Request) {
	reasons, err := s.store.GetQuarkRejectReasons()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取快捷驳回原因失败")
		return
	}
	writeOK(w, map[string]any{"reasons": reasons})
}

func (s *Server) handleSaveQuarkRejectReasons(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reasons []string `json:"reasons"`
		Reset   bool     `json:"reset"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	saved, err := s.store.SaveQuarkRejectReasons(req.Reasons, req.Reset)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]any{"reasons": saved})
}

// ==================== 2. 6 套在线导入模板配置与下载 ====================

func (s *Server) handleListImportTemplates(w http.ResponseWriter, r *http.Request) {
	_, _, _, _, global := s.currentActor(r)
	list, err := s.store.ListImportTemplates()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "获取模板列表失败")
		return
	}
	if !global {
		filtered := make([]model.ImportTemplateInfo, 0, 2)
		for _, it := range list {
			if it.Kind == "SUPPLIER" || it.Kind == "QUARK_SUPPLIER" {
				filtered = append(filtered, it)
			}
		}
		list = filtered
	}
	writeOK(w, list)
}

func (s *Server) handleDownloadImportTemplate(w http.ResponseWriter, r *http.Request) {
	_, _, _, _, global := s.currentActor(r)
	kind := r.PathValue("kind")
	if !global && kind != "SUPPLIER" && kind != "QUARK_SUPPLIER" {
		writeErr(w, http.StatusForbidden, "无权下载内部业务模板")
		return
	}
	data, fname, err := s.store.BuildTemplateWorkbookBytes(kind)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

// 解析上传的空白模板工作簿首行表头并返回字段自动绑定建议（同时校验表头下方无残留数据）
func (s *Server) handleInspectImportTemplate(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	list, _ := s.store.ListImportTemplates()
	var current *model.ImportTemplateInfo
	for i := range list {
		if list[i].Kind == kind {
			current = &list[i]
			break
		}
	}
	if current == nil {
		writeErr(w, http.StatusBadRequest, "不支持的模板类型")
		return
	}
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析文件失败")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传空白 .xlsx 模板文件")
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 3<<20+1024))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取工作簿失败")
		return
	}
	headers, err := quarknorm.InspectTemplateHeaders(raw, kind)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cols := make([]model.ImportTemplateColumn, 0, len(headers))
	for _, ht := range headers {
		bound := ""
		cleanH := strings.TrimSpace(strings.TrimSuffix(ht, "*"))
		for _, sf := range current.SystemFields {
			if strings.EqualFold(sf, cleanH) {
				bound = sf
				break
			}
		}
		cols = append(cols, model.ImportTemplateColumn{Field: bound, Header: ht})
	}
	writeOK(w, map[string]any{"columns": cols})
}

func (s *Server) handlePublishImportTemplate(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	ct := r.Header.Get("Content-Type")
	var cols []model.ImportTemplateColumn
	var wbBytes []byte

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传失败")
			return
		}
		var reqCols []model.ImportTemplateColumn
		_ = decodeJSONString(r.FormValue("columns"), &reqCols)
		cols = reqCols
		if file, _, fErr := r.FormFile("file"); fErr == nil {
			defer file.Close()
			wbBytes, _ = io.ReadAll(io.LimitReader(file, 2<<20+1024))
		}
	} else {
		var req struct {
			Reset   bool                         `json:"reset"`
			Columns []model.ImportTemplateColumn `json:"columns"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
		if req.Reset {
			ver, err := s.store.ResetImportTemplate(kind)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeOK(w, map[string]int{"version": ver})
			return
		}
		cols = req.Columns
	}

	ver, err := s.store.PublishImportTemplate(kind, cols, wbBytes)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int{"version": ver})
}

func decodeJSONString(raw string, dst any) error {
	return decodeJSONBytes([]byte(raw), dst)
}

func decodeJSONBytes(raw []byte, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	r := bytes.NewReader(raw)
	req := &http.Request{Body: io.NopCloser(r)}
	return decodeJSON(req, dst)
}

// ==================== 3. 账号提报上传、历史库导入、单条提报与只读批量查重 ====================

func (s *Server) handleUploadQuarkAccounts(w http.ResponseWriter, r *http.Request) {
	actorID, actorOrgID, actorGroupID, actorName, global := s.currentActor(r)
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	kind := strings.ToUpper(strings.TrimSpace(r.FormValue("kind")))
	if kind == "" {
		kind = "SUPPLIER"
	}
	if kind == "HISTORY" && !global {
		writeErr(w, http.StatusForbidden, "仅平台管理部或夸克业务主管可导入历史查重库")
		return
	}
	orgID := actorOrgID
	if kind == "HISTORY" {
		orgID = 1
	} else if global {
		if qOrg, _ := strconv.ParseInt(r.FormValue("orgId"), 10, 64); qOrg > 1 {
			orgID = qOrg
		} else {
			writeErr(w, http.StatusBadRequest, "请选择一个合作供应商机构后再代为提报")
			return
		}
	} else if orgID <= 1 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效合作机构")
		return
	}
	groupID := actorGroupID
	if qGrp, _ := strconv.ParseInt(r.FormValue("groupId"), 10, 64); qGrp > 0 {
		groupID = qGrp
	}

	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择 .xlsx 文件")
		return
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(hdr.Filename), ".xlsx") {
		writeErr(w, http.StatusBadRequest, "仅支持 .xlsx 工作簿")
		return
	}
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	sum := sha256.Sum256(rawBytes)
	fileHash := hex.EncodeToString(sum[:])

	xl, err := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法读取 Excel 工作簿")
		return
	}
	defer xl.Close()

	sheets := xl.GetSheetList()
	if len(sheets) == 0 {
		writeErr(w, http.StatusBadRequest, "工作簿为空")
		return
	}
	sheetRows, err := xl.GetRows(sheets[0])
	if err != nil || len(sheetRows) < 2 {
		writeErr(w, http.StatusBadRequest, "首个工作表缺少有效数据行")
		return
	}

	idColName := "C"
	if pos, ok := s.store.MapRowByTemplate(kind, sheetRows[0]); ok {
		idFieldIdx := 2
		if kind == "HISTORY" {
			idFieldIdx = 3
		}
		if idFieldIdx < len(pos) && pos[idFieldIdx] >= 0 {
			idColName, _ = excelize.ColumnNumberToName(pos[idFieldIdx] + 1)
		}
	}
	flags, flagErr := quarknorm.InspectXlsxSheet1Flags(rawBytes, idColName)
	if flagErr != nil {
		writeErr(w, http.StatusBadRequest, flagErr.Error())
		return
	}

	batch, err := s.store.ImportAccountsWorkbook(orgID, groupID, actorID, actorName, kind, hdr.Filename, fileHash, sheetRows, flags)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, batch)
}

func (s *Server) handleSingleSubmitQuarkAccount(w http.ResponseWriter, r *http.Request) {
	actorID, actorOrgID, actorGroupID, actorName, global := s.currentActor(r)
	var req struct {
		OrgID      int64  `json:"orgId"`
		GroupID    int64  `json:"groupId"`
		SubmitDate string `json:"submitDate"`
		Nickname   string `json:"nickname"`
		AccountID  string `json:"accountId"`
		Homepage   string `json:"homepage"`
		Followers  string `json:"followers"`
		Works      string `json:"works"`
		Category   string `json:"category"`
		Reporter   string `json:"reporter"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	orgID := actorOrgID
	if global {
		if req.OrgID > 1 {
			orgID = req.OrgID
		} else {
			writeErr(w, http.StatusBadRequest, "请选择一个合作供应商机构后再提报")
			return
		}
	} else if orgID <= 1 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效合作机构")
		return
	}
	grpID := actorGroupID
	if req.GroupID > 0 {
		grpID = req.GroupID
	}
	if req.SubmitDate == "" {
		req.SubmitDate = time.Now().Format("2006-01-02")
	}
	if req.Reporter == "" {
		req.Reporter = actorName
	}
	batch, err := s.store.SubmitSingleQuarkAccount(orgID, grpID, actorID, actorName, []string{
		req.SubmitDate, req.Nickname, req.AccountID, req.Homepage, req.Followers, req.Works, req.Category, req.Reporter,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if batch.Accepted == 0 {
		rows, _ := s.store.ListQuarkImportRows(batch.ID, "")
		if len(rows) > 0 && rows[0].Reason != "" {
			writeErr(w, http.StatusBadRequest, rows[0].Reason)
			return
		}
	}
	writeOK(w, batch)
}

func (s *Server) handleListQuarkImports(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if !global {
		qOrg = actorOrgID
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if !global && kind == "HISTORY" {
		writeOK(w, []model.QuarkImportBatch{})
		return
	}
	list, err := s.store.ListQuarkImports(qOrg, kind)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询导入任务失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleListQuarkImportRows(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_, actorOrgID, _, _, global := s.currentActor(r)
	if !global {
		b, err := s.store.GetQuarkImportBatch(id)
		if err != nil || b == nil || b.OrgID != actorOrgID {
			writeErr(w, http.StatusForbidden, "无权查看其他机构批次明细")
			return
		}
	}
	q := r.URL.Query()
	outcome := strings.TrimSpace(q.Get("outcome"))
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	rows, total, err := s.store.ListQuarkImportRowsPaged(id, outcome, page, pageSize)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取批次行明细失败")
		return
	}
	if page > 0 || pageSize > 0 {
		writeOK(w, map[string]any{"items": rows, "total": total})
		return
	}
	writeOK(w, rows)
}

func normalizeDedupHeader(h string) string {
	s := strings.TrimPrefix(h, "\ufeff")
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "（必填）", "")
	s = strings.ReplaceAll(s, "(必填)", "")
	s = strings.TrimRight(s, "*＊")
	return strings.ToLower(strings.TrimSpace(s))
}

func resolveQuarkDedupColumns(headerRow []string) (platIdx, idIdx, urlIdx int) {
	platIdx, idIdx, urlIdx = -1, -1, -1
	for i, h := range headerRow {
		switch normalizeDedupHeader(h) {
		case "平台", "账号平台", "所属平台", "渠道", "媒体平台", "入驻平台", "分发平台":
			if platIdx < 0 {
				platIdx = i
			}
		case "id", "账号id", "账号 id", "平台id", "平台 id", "uid", "达人id", "达人 id", "抖音号", "小红书号", "小红书号/抖音号", "红书号", "b站uid", "外站id", "作者id":
			if idIdx < 0 {
				idIdx = i
			}
		case "主页链接", "主页url", "主页 url", "url", "账号主页", "账号主页链接", "外站主页链接", "外站主页", "达人主页", "达人主页链接", "主页地址", "账号链接", "链接", "主页", "个人主页", "个人主页链接", "博主页", "主页网址", "账号url":
			if urlIdx < 0 {
				urlIdx = i
			}
		}
	}
	return platIdx, idIdx, urlIdx
}

func normalizeDedupHomepage(raw string) (platform, canonical, externalID string, err error) {
	cleaned := strings.TrimSpace(strings.NewReplacer(
		"\ufeff", "",
		"\u200b", "",
		"\u200c", "",
		"\u200d", "",
		"\u00a0", " ",
	).Replace(raw))
	if cleaned == "" {
		return "", "", "", errors.New("主页链接不能为空")
	}

	extractToken := func(s string) string {
		if idx := strings.IndexAny(s, " \t\r\n\u3000\"'<>）)]】】，,;；、"); idx >= 0 {
			return strings.TrimSpace(s[:idx])
		}
		return strings.TrimSpace(s)
	}

	lower := strings.ToLower(cleaned)
	httpsIdx := strings.Index(lower, "https://")
	httpIdx := strings.Index(lower, "http://")
	schemeIdx := -1
	if httpsIdx >= 0 && (httpIdx < 0 || httpsIdx < httpIdx) {
		schemeIdx = httpsIdx
	} else if httpIdx >= 0 {
		schemeIdx = httpIdx
	}

	if schemeIdx >= 0 {
		token := extractToken(cleaned[schemeIdx:])
		if strings.HasPrefix(strings.ToLower(token), "http://") {
			token = "https://" + token[len("http://"):]
		}
		cleaned = token
	} else {
		for _, hostPrefix := range []string{
			"www.xiaohongshu.com/",
			"xiaohongshu.com/",
			"www.douyin.com/",
			"douyin.com/",
			"space.bilibili.com/",
		} {
			if idx := strings.Index(lower, hostPrefix); idx >= 0 {
				cleaned = "https://" + extractToken(cleaned[idx:])
				break
			}
		}
	}

	return quarknorm.NormalizeHomepage(cleaned, true)
}

func locateQuarkDedupHeader(rows [][]string) (headerRowIdx, platIdx, idIdx, urlIdx int) {
	maxScan := len(rows)
	if maxScan > 10 {
		maxScan = 10
	}
	for rIdx := 0; rIdx < maxScan; rIdx++ {
		if len(rows[rIdx]) == 0 {
			continue
		}
		p, id, u := resolveQuarkDedupColumns(rows[rIdx])
		if id < 0 && u < 0 {
			continue
		}
		// 若表头只匹配到了账号ID列（可能整列为空）而未识别主页列名，自动探测数据行中包含有效主页 URL 的列
		if u < 0 {
			endRow := rIdx + 21
			if endRow > len(rows) {
				endRow = len(rows)
			}
			colHits := map[int]int{}
			for dr := rIdx + 1; dr < endRow; dr++ {
				for cIdx, cell := range rows[dr] {
					if cIdx == p || cIdx == id || strings.TrimSpace(cell) == "" {
						continue
					}
					if _, can, _, nErr := normalizeDedupHomepage(cell); nErr == nil && can != "" {
						colHits[cIdx]++
					}
				}
			}
			bestCol, bestCnt := -1, 0
			for cIdx, cnt := range colHits {
				if cnt > bestCnt || (cnt == bestCnt && (bestCol < 0 || cIdx < bestCol)) {
					bestCol = cIdx
					bestCnt = cnt
				}
			}
			if bestCol >= 0 {
				u = bestCol
			}
		}
		return rIdx, p, id, u
	}
	return -1, -1, -1, -1
}

type quarkDedupCellWrite struct {
	rowIdx   int // 0-based row index in sheet rows
	status   string
	detail   string
	org      string
	reporter string
}

type quarkDedupSheetOutput struct {
	name         string
	rows         [][]string
	headerRowIdx int
	lastCol      int
	writes       []quarkDedupCellWrite
}

func buildCleanDedupWorkbook(sheets []quarkDedupSheetOutput) ([]byte, error) {
	out := excelize.NewFile()
	defer out.Close()
	if len(sheets) == 0 {
		return nil, errors.New("没有可导出的查重工作表")
	}
	for idx, sh := range sheets {
		sheetName := strings.TrimSpace(sh.name)
		if sheetName == "" {
			sheetName = fmt.Sprintf("Sheet%d", idx+1)
		}
		if idx == 0 {
			defaultName := out.GetSheetName(0)
			if defaultName != sheetName {
				_ = out.SetSheetName(defaultName, sheetName)
			}
		} else {
			if _, err := out.NewSheet(sheetName); err != nil {
				return nil, err
			}
		}
		for rIdx, row := range sh.rows {
			for cIdx, val := range row {
				if val == "" {
					continue
				}
				cell, err := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
				if err != nil {
					continue
				}
				if err := out.SetCellStr(sheetName, cell, val); err != nil {
					return nil, err
				}
			}
		}
		c1, _ := excelize.ColumnNumberToName(sh.lastCol + 1)
		c2, _ := excelize.ColumnNumberToName(sh.lastCol + 2)
		c3, _ := excelize.ColumnNumberToName(sh.lastCol + 3)
		c4, _ := excelize.ColumnNumberToName(sh.lastCol + 4)
		hdrRowNo := strconv.Itoa(sh.headerRowIdx + 1)
		for _, hdrCell := range []struct {
			ref string
			val string
		}{
			{c1 + hdrRowNo, "查重结果"},
			{c2 + hdrRowNo, "查重说明"},
			{c3 + hdrRowNo, "命中机构"},
			{c4 + hdrRowNo, "命中提报人"},
		} {
			if err := out.SetCellStr(sheetName, hdrCell.ref, hdrCell.val); err != nil {
				return nil, err
			}
		}
		for _, wItem := range sh.writes {
			rn := strconv.Itoa(wItem.rowIdx + 1)
			if err := out.SetCellStr(sheetName, c1+rn, wItem.status); err != nil {
				return nil, err
			}
			if err := out.SetCellStr(sheetName, c2+rn, wItem.detail); err != nil {
				return nil, err
			}
			if err := out.SetCellStr(sheetName, c3+rn, wItem.org); err != nil {
				return nil, err
			}
			if err := out.SetCellStr(sheetName, c4+rn, wItem.reporter); err != nil {
				return nil, err
			}
		}
	}
	buf, err := out.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// 只读批量查重工具：上传任意包含「账号ID」或「主页链接」的 .xlsx / .csv，工作簿右侧写回查重结果、命中机构与命中提报人并立即下载
func (s *Server) handleDedupCheckXlsx(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 或 .csv 表格文件")
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	if ext != ".xlsx" && ext != ".csv" {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 或 .csv 表格文件")
		return
	}
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	dedupScopes, scopeErr := store.ParseQuarkDedupScopes(r.FormValue("scopes"))
	if scopeErr != nil {
		writeErr(w, http.StatusBadRequest, scopeErr.Error())
		return
	}

	type rawSheet struct {
		name string
		rows [][]string
	}
	var sourceBook *excelize.File
	var candidateSheets []rawSheet

	if ext == ".csv" {
		decodedSheets, decErr := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
		if decErr != nil {
			writeErr(w, http.StatusBadRequest, decErr.Error())
			return
		}
		for _, ds := range decodedSheets {
			candidateSheets = append(candidateSheets, rawSheet{name: ds.sheet, rows: ds.rows})
		}
	} else {
		book, openErr := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
		if openErr != nil {
			writeErr(w, http.StatusBadRequest, "无法读取工作簿")
			return
		}
		defer book.Close()
		sourceBook = book
		for _, sh := range book.GetSheetList() {
			vis, _ := book.GetSheetVisible(sh)
			if !vis {
				continue
			}
			rows, rowsErr := book.GetRows(sh)
			if rowsErr != nil || len(rows) < 1 {
				continue
			}
			candidateSheets = append(candidateSheets, rawSheet{name: sh, rows: rows})
		}
	}

	recognized := false
	outputs := make([]quarkDedupSheetOutput, 0, len(candidateSheets))
	for _, cs := range candidateSheets {
		if len(cs.rows) < 1 {
			continue
		}
		headerRowIdx, platIdx, idIdx, urlIdx := locateQuarkDedupHeader(cs.rows)
		if headerRowIdx < 0 || (idIdx < 0 && urlIdx < 0) {
			continue
		}
		if idIdx >= 0 && urlIdx < 0 && platIdx < 0 {
			writeErr(w, http.StatusBadRequest, "仅提供「账号ID」列时，表头行还须包含「平台」列")
			return
		}
		recognized = true

		lastCol := len(cs.rows[headerRowIdx])
		for _, rItem := range cs.rows {
			if len(rItem) > lastCol {
				lastCol = len(rItem)
			}
		}

		type parsedDedupRow struct {
			rowIdx      int
			plat        string
			aid         string
			urlPlat     string
			urlKey      string
			presetLabel string
			presetMsg   string
			queryIdx    int
		}
		parsedRows := make([]parsedDedupRow, 0, len(cs.rows))
		queries := make([]store.QuarkDedupQuery, 0, len(cs.rows))

		for rIdx := headerRowIdx + 1; rIdx < len(cs.rows); rIdx++ {
			row := cs.rows[rIdx]
			if len(row) == 0 {
				continue
			}
			plat := ""
			if platIdx >= 0 && platIdx < len(row) {
				plat = quarknorm.NormalizePlatform(row[platIdx])
			}
			aid := ""
			if idIdx >= 0 && idIdx < len(row) {
				aid = strings.TrimSpace(row[idIdx])
			}
			rawURL, urlPlat, urlKey, urlErrMsg := "", "", "", ""
			if urlIdx >= 0 && urlIdx < len(row) {
				rawURL = strings.TrimSpace(row[urlIdx])
			}
			if rawURL != "" {
				if p, can, _, uErr := normalizeDedupHomepage(rawURL); uErr == nil {
					urlPlat = p
					if plat == "" {
						plat = p
					}
					urlKey = can
				} else {
					urlErrMsg = uErr.Error()
				}
			}
			if plat == "" && aid == "" && rawURL == "" {
				continue
			}
			if urlKey == "" && aid == "" && urlErrMsg != "" {
				parsedRows = append(parsedRows, parsedDedupRow{
					rowIdx:      rIdx,
					presetLabel: "格式异常",
					presetMsg:   urlErrMsg,
					queryIdx:    -1,
				})
				continue
			}
			if urlKey == "" && aid != "" && plat == "" {
				parsedRows = append(parsedRows, parsedDedupRow{
					rowIdx:      rIdx,
					presetLabel: "格式缺失",
					presetMsg:   "缺少有效平台名称，无法仅凭账号ID查重",
					queryIdx:    -1,
				})
				continue
			}
			if urlKey == "" && aid == "" {
				continue
			}
			qIdx := len(queries)
			queries = append(queries, store.QuarkDedupQuery{
				Platform:    plat,
				AccountID:   aid,
				URLPlatform: urlPlat,
				URLKey:      urlKey,
			})
			parsedRows = append(parsedRows, parsedDedupRow{
				rowIdx:   rIdx,
				plat:     plat,
				aid:      aid,
				urlPlat:  urlPlat,
				urlKey:   urlKey,
				queryIdx: qIdx,
			})
		}

		dbResults := s.store.LookupDedupHitsBatchScoped(queries, dedupScopes)
		seenInFile := map[string]int{}
		writes := make([]quarkDedupCellWrite, 0, len(parsedRows))

		for _, pr := range parsedRows {
			if pr.queryIdx < 0 {
				writes = append(writes, quarkDedupCellWrite{
					rowIdx: pr.rowIdx,
					status: pr.presetLabel,
					detail: pr.presetMsg,
				})
				continue
			}
			res := dbResults[pr.queryIdx]
			hit, detail, hitOrg, hitReporter := res.Hit, res.Detail, res.OrgName, res.Reporter
			if !hit {
				if pr.aid != "" && pr.plat != "" {
					k := pr.plat + "|ID|" + strings.ToLower(pr.aid)
					if prev, ok := seenInFile[k]; ok {
						hit = true
						detail = fmt.Sprintf("表内第 %d 行已出现相同账号 ID", prev)
						hitOrg = "本表自重复"
					} else {
						seenInFile[k] = pr.rowIdx + 1
					}
				}
				if !hit && pr.urlKey != "" {
					uPlat := pr.urlPlat
					if uPlat == "" {
						uPlat = pr.plat
					}
					k := uPlat + "|URL|" + pr.urlKey
					if prev, ok := seenInFile[k]; ok {
						hit = true
						detail = fmt.Sprintf("表内第 %d 行已出现相同主页链接", prev)
						hitOrg = "本表自重复"
					} else {
						seenInFile[k] = pr.rowIdx + 1
					}
				}
			}
			resLabel := "未重复"
			if hit {
				resLabel = "重复"
			}
			writes = append(writes, quarkDedupCellWrite{
				rowIdx:   pr.rowIdx,
				status:   resLabel,
				detail:   detail,
				org:      hitOrg,
				reporter: hitReporter,
			})
		}

		outputs = append(outputs, quarkDedupSheetOutput{
			name:         cs.name,
			rows:         cs.rows,
			headerRowIdx: headerRowIdx,
			lastCol:      lastCol,
			writes:       writes,
		})
	}

	if !recognized {
		writeErr(w, http.StatusBadRequest, "前10行表头须包含「账号ID」或「主页链接/主页url」列")
		return
	}

	var outBytes []byte
	var serializeErr error
	if sourceBook != nil {
		writeFailed := false
		for _, shOut := range outputs {
			c1, _ := excelize.ColumnNumberToName(shOut.lastCol + 1)
			c2, _ := excelize.ColumnNumberToName(shOut.lastCol + 2)
			c3, _ := excelize.ColumnNumberToName(shOut.lastCol + 3)
			c4, _ := excelize.ColumnNumberToName(shOut.lastCol + 4)
			hdrRowNo := strconv.Itoa(shOut.headerRowIdx + 1)
			if err := sourceBook.SetCellStr(shOut.name, c1+hdrRowNo, "查重结果"); err != nil {
				writeFailed = true
				break
			}
			if err := sourceBook.SetCellStr(shOut.name, c2+hdrRowNo, "查重说明"); err != nil {
				writeFailed = true
				break
			}
			if err := sourceBook.SetCellStr(shOut.name, c3+hdrRowNo, "命中机构"); err != nil {
				writeFailed = true
				break
			}
			if err := sourceBook.SetCellStr(shOut.name, c4+hdrRowNo, "命中提报人"); err != nil {
				writeFailed = true
				break
			}
			for _, wItem := range shOut.writes {
				rn := strconv.Itoa(wItem.rowIdx + 1)
				if err := sourceBook.SetCellStr(shOut.name, c1+rn, wItem.status); err != nil {
					writeFailed = true
					break
				}
				if err := sourceBook.SetCellStr(shOut.name, c2+rn, wItem.detail); err != nil {
					writeFailed = true
					break
				}
				if err := sourceBook.SetCellStr(shOut.name, c3+rn, wItem.org); err != nil {
					writeFailed = true
					break
				}
				if err := sourceBook.SetCellStr(shOut.name, c4+rn, wItem.reporter); err != nil {
					writeFailed = true
					break
				}
			}
			if writeFailed {
				break
			}
		}
		if !writeFailed {
			if buf, bErr := sourceBook.WriteToBuffer(); bErr == nil && buf.Len() > 0 {
				outBytes = buf.Bytes()
			} else {
				serializeErr = bErr
			}
		}
	}

	if len(outBytes) == 0 {
		outBytes, serializeErr = buildCleanDedupWorkbook(outputs)
		if serializeErr != nil || len(outBytes) == 0 {
			writeErr(w, http.StatusInternalServerError, "生成查重结果工作簿失败")
			return
		}
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="dedup-check-result.xlsx"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(outBytes)))
	_, _ = w.Write(outBytes)
}

// ==================== 4. 提报账号列表、异常驳回导出、终审与 4 列交付导出 ====================

func (s *Server) parseAccountFilter(r *http.Request) store.QuarkAccountFilter {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	orgID, _ := strconv.ParseInt(q.Get("orgId"), 10, 64)
	if !global {
		orgID = actorOrgID
	}
	grpID, _ := strconv.ParseInt(q.Get("groupId"), 10, 64)
	actorID, _ := strconv.ParseInt(q.Get("actorId"), 10, 64)
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if pageSize, _ := strconv.Atoi(q.Get("pageSize")); pageSize > 0 {
		limit = pageSize
	}
	return store.QuarkAccountFilter{
		OrgID:               orgID,
		GroupID:             grpID,
		ActorID:             actorID,
		Platform:            quarknorm.NormalizePlatform(q.Get("platform")),
		Status:              strings.TrimSpace(q.Get("status")),
		ReviewFilter:        strings.TrimSpace(q.Get("reviewFilter")),
		CustomerAuditStatus: strings.TrimSpace(q.Get("customerAuditStatus")),
		CustomerLevel:       strings.TrimSpace(q.Get("customerLevel")),
		Reporter:            strings.TrimSpace(q.Get("reporter")),
		Keyword:             strings.TrimSpace(q.Get("keyword")),
		StartDate:           strings.TrimSpace(q.Get("startDate")),
		EndDate:             strings.TrimSpace(q.Get("endDate")),
		Page:                page,
		Limit:               limit,
	}
}

func (s *Server) handleQuarkAccountSummary(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	} else if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
		orgScope = qOrg
	}
	if r.URL.Query().Get("view") == "tracks" {
		tracks, err := s.store.GetQuarkAccountTracks(orgScope)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "统计提报分项失败")
			return
		}
		writeOK(w, tracks)
		return
	}
	sum, err := s.store.GetQuarkAccountSummary(orgScope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "统计提报看板失败")
		return
	}
	writeOK(w, sum)
}

func (s *Server) handleListQuarkAccounts(w http.ResponseWriter, r *http.Request) {
	f := s.parseAccountFilter(r)
	items, total, err := s.store.ListQuarkAccounts(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询提报账号失败")
		return
	}
	writeOK(w, map[string]any{"items": items, "total": total})
}

func (s *Server) handleExportQuarkAccountsXlsx(w http.ResponseWriter, r *http.Request) {
	f := s.parseAccountFilter(r)
	f.Page = 1
	f.Limit = 100000
	items, _, err := s.store.ListQuarkAccounts(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出账号列表失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "提报账号列表"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"ID", "所属机构", "群组", "平台", "账号昵称", "账号ID", "规范主页链接", "粉丝量", "作品数", "类目", "提报人", "内部状态", "终审状态", "客户审核状态", "客户等级", "分发日期", "驳回/不通过原因", "备注"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	for idx, a := range items {
		rn := strconv.Itoa(idx + 2)
		folStr := ""
		if a.Followers != nil {
			folStr = strconv.FormatInt(*a.Followers, 10)
		}
		rejectStr := a.Reason
		if a.CustomerRejectReason != "" && a.CustomerRejectReason != "-" {
			rejectStr = a.CustomerRejectReason
		}
		vals := []string{
			strconv.FormatInt(a.ID, 10), a.OrgName, a.GroupName, a.Platform, a.Nickname, a.AccountID,
			a.Homepage, folStr, a.Works, a.Category, a.Reporter, a.Status, a.ReviewState,
			a.CustomerAuditStatus, a.CustomerLevel, a.DistributeTime, rejectStr, a.CustomerNote,
		}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-accounts.xlsx"`)
	_ = wb.Write(w)
}

func (s *Server) handleExportQuarkRejectionsXlsx(w http.ResponseWriter, r *http.Request) {
	batchID, _ := strconv.ParseInt(r.URL.Query().Get("batchId"), 10, 64)
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	_, actorOrgID, _, _, global := s.currentActor(r)
	if !global {
		if batchID <= 0 {
			writeErr(w, http.StatusForbidden, "供应商仅支持下载本机构指定批次失败明细")
			return
		}
		b, err := s.store.GetQuarkImportBatch(batchID)
		if err != nil || b == nil || b.OrgID != actorOrgID {
			writeErr(w, http.StatusForbidden, "无权下载其他机构失败明细")
			return
		}
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "无法入库与驳回明细"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"批次ID", "来源机构", "行号", "平台", "账号昵称", "账号ID", "主页链接", "结果分类", "原因说明"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	rnIdx := 2
	if batchID > 0 {
		rows, _ := s.store.ListQuarkImportRows(batchID, "")
		for _, row := range rows {
			if row.Outcome == "ACCEPTED" {
				continue
			}
			rn := strconv.Itoa(rnIdx)
			rnIdx++
			vals := []string{strconv.FormatInt(row.BatchID, 10), row.OrgName, strconv.Itoa(row.RowNo), row.Platform, row.Nickname, row.AccountID, row.Homepage, row.Outcome, row.Reason}
			for i, v := range vals {
				col, _ := excelize.ColumnNumberToName(i + 1)
				_ = wb.SetCellStr(sh, col+rn, v)
			}
		}
		if rejRows, rErr := s.store.ListBatchRejectedAccounts(batchID); rErr == nil {
			for _, row := range rejRows {
				rn := strconv.Itoa(rnIdx)
				rnIdx++
				vals := []string{strconv.FormatInt(row.BatchID, 10), row.OrgName, strconv.Itoa(row.RowNo), row.Platform, row.Nickname, row.AccountID, row.Homepage, row.Outcome, row.Reason}
				for i, v := range vals {
					col, _ := excelize.ColumnNumberToName(i + 1)
					_ = wb.SetCellStr(sh, col+rn, v)
				}
			}
		}
	} else {
		rows, _ := s.store.ListGlobalRejectedRows(kind)
		for _, row := range rows {
			rn := strconv.Itoa(rnIdx)
			rnIdx++
			vals := []string{strconv.FormatInt(row.BatchID, 10), row.OrgName, strconv.Itoa(row.RowNo), row.Platform, row.Nickname, row.AccountID, row.Homepage, row.Outcome, row.Reason}
			for i, v := range vals {
				col, _ := excelize.ColumnNumberToName(i + 1)
				_ = wb.SetCellStr(sh, col+rn, v)
			}
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-rejections.xlsx"`)
	_ = wb.Write(w)
}

// 批量终审第一步：预览命中的待审账号集合与统计
func (s *Server) handlePreviewBatchReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrgID     int64  `json:"orgId"`
		GroupID   int64  `json:"groupId"`
		ActorID   int64  `json:"actorId"`
		Platform  string `json:"platform"`
		Keyword   string `json:"keyword"`
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
	}
	_ = decodeJSON(r, &req)
	items, total, err := s.store.ListQuarkAccounts(store.QuarkAccountFilter{
		OrgID: req.OrgID, GroupID: req.GroupID, ActorID: req.ActorID, Platform: quarknorm.NormalizePlatform(req.Platform),
		Keyword: req.Keyword, StartDate: req.StartDate, EndDate: req.EndDate,
		ReviewFilter: "pending", Limit: 2000,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "预览待审范围失败")
		return
	}
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	writeOK(w, map[string]any{
		"scopeTotal": total,
		"batchCount": len(ids),
		"ids":        ids,
		"sample":     items[:min(len(items), 10)],
	})
}

func (s *Server) handleBatchReviewAccounts(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	var req struct {
		IDs           []int64 `json:"ids"`
		ExpectedCount int     `json:"expectedCount"`
		Decision      string  `json:"decision"`
		Note          string  `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	n, err := s.store.BatchReviewQuarkAccounts(req.IDs, req.ExpectedCount, actorID, actorName, req.Decision, req.Note)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int{"reviewed": n})
}

func (s *Server) handleSingleReviewAccount(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := s.store.ReviewSingleQuarkAccount(id, actorID, actorName, req.Decision, req.Note); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleRevertReviewAccount(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.RevertQuarkAccountReview(id, actorID, actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleListQuarkReviewLogs(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	orgID, _ := strconv.ParseInt(q.Get("orgId"), 10, 64)
	if !global {
		orgID = actorOrgID
	}
	decision := strings.TrimSpace(q.Get("decision"))
	startDate := strings.TrimSpace(q.Get("startDate"))
	endDate := strings.TrimSpace(q.Get("endDate"))
	keyword := strings.TrimSpace(q.Get("keyword"))
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize <= 0 {
		pageSize = 50
	}
	logs, total, err := s.store.ListQuarkReviewLogs(orgID, decision, startDate, endDate, keyword, page, pageSize)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询审核日志失败")
		return
	}
	if page > 0 {
		writeOK(w, map[string]any{"items": logs, "total": total})
		return
	}
	writeOK(w, logs)
}

func (s *Server) handleExportQuarkReviewLogsXlsx(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	orgID, _ := strconv.ParseInt(q.Get("orgId"), 10, 64)
	if !global {
		orgID = actorOrgID
	}
	decision := strings.TrimSpace(q.Get("decision"))
	startDate := strings.TrimSpace(q.Get("startDate"))
	endDate := strings.TrimSpace(q.Get("endDate"))
	keyword := strings.TrimSpace(q.Get("keyword"))
	logs, _, err := s.store.ListQuarkReviewLogs(orgID, decision, startDate, endDate, keyword, 1, 20000)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出审核日志失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "终审日志"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"日志ID", "账号ID", "来源机构", "平台", "账号昵称", "外站ID", "规范主页链接", "审核决策", "审核人", "原因/备注", "审核时间"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	cst := quarknorm.BeijingLocation()
	for idx, lg := range logs {
		rn := strconv.Itoa(idx + 2)
		decLabel := lg.Decision
		switch lg.Decision {
		case "APPROVED":
			decLabel = "通过"
		case "REJECTED":
			decLabel = "驳回"
		case "REVERT":
			decLabel = "撤回重审"
		}
		ts := time.UnixMilli(lg.CreatedAt).In(cst).Format("2006-01-02 15:04:05")
		vals := []string{
			strconv.FormatInt(lg.ID, 10), strconv.FormatInt(lg.AccountID, 10), lg.OrgName, lg.Platform,
			lg.Nickname, lg.ExtID, lg.Homepage, decLabel, lg.Reviewer, lg.Note, ts,
		}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-review-logs.xlsx"`)
	_ = wb.Write(w)
}

func (s *Server) handleCreateQuarkDeliveryExport(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	var req struct {
		AutoConfirm bool   `json:"autoConfirm"`
		Note        string `json:"note"`
		RequestKey  string `json:"requestKey"`
	}
	_ = decodeJSON(r, &req)
	batch, err := s.store.CreateDeliveryExport(actorID, actorName, req.RequestKey, req.Note, req.AutoConfirm)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, batch)
}

func (s *Server) handleListQuarkDeliveryExports(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListQuarkExports()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取导出记录失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleDownloadQuarkDeliveryExport(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	data, err := s.store.GetQuarkExportBytes(id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(data) == 0) {
		writeErr(w, http.StatusNotFound, "导出文件不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取客户交付表失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="quark-delivery-%d.xlsx"`, id))
	_, _ = w.Write(data)
}

func (s *Server) handleConfirmQuarkDeliveryExport(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.ConfirmQuarkExport(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

// ==================== 5. 16 列客户评级表对准、冲突确认、标黄分发表导出与人工评级修正 ====================

func normalizeDistributionRating(rawLevel, rawAudit, rawRejectReason string) (string, string) {
	lvl := strings.ToUpper(strings.TrimSpace(rawLevel))
	lvl = strings.TrimSuffix(lvl, "级")
	switch lvl {
	case "S", "A", "B", "C", "D":
	default:
		lvl = ""
	}
	audit := strings.TrimSpace(rawAudit)
	switch audit {
	case "通过", "审核通过", "已通过":
		audit = "审核通过"
	case "不通过", "审核不通过", "驳回", "未通过":
		audit = "审核不通过"
	case "待审核", "待定":
		audit = "待审核"
	case "", "-":
		if lvl == "S" || lvl == "A" || lvl == "B" || lvl == "C" {
			audit = "审核通过"
		} else if lvl == "D" {
			audit = "审核不通过"
		} else if rej := strings.TrimSpace(rawRejectReason); rej != "" && rej != "-" {
			audit = "审核不通过"
		} else {
			audit = ""
		}
	}
	return lvl, audit
}

func isEmptyStrings(row []string) bool {
	for _, s := range row {
		if strings.TrimSpace(s) != "" {
			return false
		}
	}
	return true
}

func (s *Server) handleListDistributionBatches(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListDistributionBatches()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询分发批次失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveCustomerRatingManual(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		AuditStatus  string `json:"auditStatus"`
		Level        string `json:"level"`
		RejectReason string `json:"rejectReason"`
		Note         string `json:"note"`
		Reason       string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	err := s.store.SaveCustomerRatingManual(id, actorID, actorName, model.CustomerRatingState{
		Level: req.Level, AuditStatus: req.AuditStatus, RejectReason: req.RejectReason, Note: req.Note,
	}, req.Reason)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleCustomerRatingHistory(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	list, err := s.store.ListCustomerRatingHistory(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询评级修正历史失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleUpdateQuarkAccountOrg(w http.ResponseWriter, r *http.Request) {
	actorID, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		OrgID   int64  `json:"orgId"`
		GroupID *int64 `json:"groupId"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	prevOrgName, nextOrgName, err := s.store.UpdateQuarkAccountOrg(id, req.OrgID, req.GroupID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	prevLabel := strings.TrimSpace(prevOrgName)
	if prevLabel == "" {
		prevLabel = "未分配"
	}
	s.store.RecordBizLog(
		"quark_account",
		actorID,
		actorName,
		req.OrgID,
		nextOrgName,
		"account_org_update",
		fmt.Sprintf("修改提报账号 #%d 所属机构", id),
		fmt.Sprintf("%s -> %s", prevLabel, nextOrgName),
	)
	writeOK(w, map[string]any{
		"id":      id,
		"orgId":   req.OrgID,
		"orgName": nextOrgName,
	})
}

// ==================== 5. 提报看板分析、历史查重库查询与供应商机构成员自管 ====================

func (s *Server) handleQuarkDashboardAnalytics(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	} else if qOrg, _ := strconv.ParseInt(q.Get("orgId"), 10, 64); qOrg > 0 {
		orgScope = qOrg
	}
	startDate := strings.TrimSpace(q.Get("startDate"))
	endDate := strings.TrimSpace(q.Get("endDate"))
	dateField := strings.TrimSpace(q.Get("dateField"))
	data, err := s.store.GetQuarkDashboardAnalytics(orgScope, startDate, endDate, dateField)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取数据看板失败")
		return
	}
	if !global {
		filteredOrgs := make([]model.QuarkDashboardOrgStat, 0, 1)
		for _, item := range data.Organizations {
			if item.OrgID == actorOrgID {
				filteredOrgs = append(filteredOrgs, item)
			}
		}
		data.Organizations = filteredOrgs
	}
	writeOK(w, data)
}

func (s *Server) handleQuarkReviewFilterOptions(w http.ResponseWriter, r *http.Request) {
	orgID, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	grpID, _ := strconv.ParseInt(r.URL.Query().Get("groupId"), 10, 64)
	opts, err := s.store.GetQuarkReviewFilterOptions(orgID, grpID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取终审筛选项失败")
		return
	}
	writeOK(w, opts)
}

func (s *Server) handleQuarkReviewDailyStats(w http.ResponseWriter, r *http.Request) {
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	stats, err := s.store.GetQuarkReviewDailyStats(date)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取每日终审统计失败")
		return
	}
	writeOK(w, stats)
}

func (s *Server) handleListQuarkHistoryRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	platform := quarknorm.NormalizePlatform(q.Get("platform"))
	keyword := strings.TrimSpace(q.Get("keyword"))
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if ps, _ := strconv.Atoi(q.Get("pageSize")); ps > 0 {
		limit = ps
	}
	items, total, err := s.store.ListQuarkHistoryRecords(platform, keyword, page, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询历史查重库失败")
		return
	}
	writeOK(w, map[string]any{"items": items, "total": total})
}

func (s *Server) handleExportQuarkHistoryValidXlsx(w http.ResponseWriter, r *http.Request) {
	platform := quarknorm.NormalizePlatform(r.URL.Query().Get("platform"))
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	items, _, err := s.store.ListQuarkHistoryRecords(platform, keyword, 1, 100000)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出历史查重库失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "有效历史查重数据"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"平台", "账号昵称", "账号ID", "规范主页链接", "来源批次文件"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	for idx, it := range items {
		rn := strconv.Itoa(idx + 2)
		vals := []string{it.Platform, it.Nickname, it.AccountID, it.Homepage, it.Filename}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-history-valid.xlsx"`)
	_ = wb.Write(w)
}

func (s *Server) handleListQuarkOrgUsers(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if !global {
		qOrg = actorOrgID
	}
	if qOrg > 0 {
		list, err := s.store.ListUsersByOrg(qOrg)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询机构成员失败")
			return
		}
		s.enrichUsersQuota(r.Context(), list)
		writeOK(w, list)
		return
	}
	all, err := s.store.ListUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询成员失败")
		return
	}
	filtered := make([]model.User, 0)
	for _, u := range all {
		if u.IsExternalSupplier() && u.HasProject("quark_account") {
			filtered = append(filtered, u)
		}
	}
	s.enrichUsersQuota(r.Context(), filtered)
	writeOK(w, filtered)
}

func (s *Server) handleSaveQuarkOrgUser(w http.ResponseWriter, r *http.Request) {
	actorID, actorOrgID, _, _, global := s.currentActor(r)
	actorUser, _ := s.store.GetUserByID(actorID)
	isPlatformAdmin := actorUser != nil && actorUser.Role == "admin"
	req, err := decodeUserMutationRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if !global {
		if actorOrgID <= 1 {
			writeErr(w, http.StatusForbidden, "无权管理机构成员")
			return
		}
		req.OrgID = actorOrgID
		req.DeptCode = "supplier"
		req.BizLine = "quark_supplier"
		req.Department = "夸克引入供应商"
		if id > 0 {
			existing, err := s.store.GetUserByID(id)
			if err != nil || existing == nil || existing.OrgID != actorOrgID {
				writeErr(w, http.StatusForbidden, "无权操作其他机构成员")
				return
			}
			if id == actorID && req.Status == 0 {
				writeErr(w, http.StatusBadRequest, "不能停用自身账号")
				return
			}
			if existing.Role == "biz_lead" && id != actorID {
				writeErr(w, http.StatusForbidden, "供应商机构管理员无权修改同级管理员账号")
				return
			}
			if id == actorID {
				req.Role = existing.Role
			} else if req.Role != "biz_auditor" {
				req.Role = "biz_uploader"
			}
			// 严禁外部供应商通过请求体注入其他业务子项目权限
			keptScopes := model.NormalizeSupplierProjects(existing.ProjectScopes, existing.BizLine)
			if len(keptScopes) == 0 {
				keptScopes = []string{"quark_account"}
			}
			req.AllowedProjects = keptScopes
			req.ProjectScopes = strings.Join(keptScopes, ",")
			if len(keptScopes) == 1 && keptScopes[0] == "quark_account" {
				req.BizLine = "quark_supplier"
			} else {
				req.BizLine = keptScopes[0]
			}
		} else {
			if req.Role != "biz_auditor" {
				req.Role = "biz_uploader"
			}
			req.AllowedProjects = []string{"quark_account"}
			req.ProjectScopes = "quark_account"
		}
	} else {
		if req.OrgID <= 1 {
			writeErr(w, http.StatusBadRequest, "请选择归属合作供应商机构")
			return
		}
		orgObj, oErr := s.store.GetOrgByID(req.OrgID)
		if oErr != nil || orgObj == nil || !orgObj.HasProject("quark_account") {
			writeErr(w, http.StatusBadRequest, "目标供应商机构不存在或未签约夸克引入业务")
			return
		}
		var existing *model.User
		if id > 0 {
			ex, eErr := s.store.GetUserByID(id)
			if eErr != nil || ex == nil || !ex.IsExternalSupplier() {
				writeErr(w, http.StatusForbidden, "无权通过供应商成员接口修改平台超管或内部员工账号")
				return
			}
			if !isPlatformAdmin && !ex.HasProject("quark_account") && ex.BizLine != "quark_supplier" {
				writeErr(w, http.StatusForbidden, "无权修改其他业务部供应商成员")
				return
			}
			existing = ex
		}

		if len(req.AllowedProjects) > 0 && strings.TrimSpace(req.ProjectScopes) == "" {
			req.ProjectScopes = strings.Join(req.AllowedProjects, ",")
		}
		requested := model.NormalizeSupplierProjects(req.ProjectScopes, "quark_account")
		validProjs := make([]string, 0, len(requested))
		for _, p := range requested {
			if !orgObj.HasProject(p) {
				continue
			}
			if !isPlatformAdmin && (actorUser == nil || !actorUser.HasProject(p)) {
				continue
			}
			validProjs = append(validProjs, p)
		}
		if existing != nil && !isPlatformAdmin {
			for _, p := range existing.AllowedProjects {
				if (actorUser == nil || !actorUser.HasProject(p)) && orgObj.HasProject(p) {
					validProjs = append(validProjs, p)
				}
			}
			validProjs = model.NormalizeSupplierProjects(strings.Join(validProjs, ","), "")
		}
		if len(validProjs) == 0 {
			validProjs = []string{"quark_account"}
		}
		req.DeptCode = "supplier"
		req.AllowedProjects = validProjs
		req.ProjectScopes = strings.Join(validProjs, ",")
		if len(validProjs) == 1 && validProjs[0] == "quark_account" {
			req.BizLine = "quark_supplier"
		} else {
			req.BizLine = validProjs[0]
		}
		if req.Department == "" {
			req.Department = "夸克引入供应商"
		}
		if req.Role != "biz_lead" && req.Role != "biz_auditor" && req.Role != "biz_uploader" {
			req.Role = "biz_uploader"
		}
	}
	if req.GroupID > 0 {
		ok, gErr := s.store.ValidateGroupForOrg(req.GroupID, req.OrgID)
		if gErr != nil || !ok {
			writeErr(w, http.StatusBadRequest, "所选二级作业小组不属于目标供应商机构")
			return
		}
	}

	var previous *model.User
	if id > 0 {
		previous, _ = s.store.GetUserByID(id)
	}
	if !isPlatformAdmin && req.Role == "biz_lead" && (previous == nil || previous.Role != "biz_lead" || previous.OrgID != req.OrgID) {
		writeErr(w, http.StatusForbidden, "仅平台超管可以任命供应商机构管理员")
		return
	}

	if id > 0 {
		updated, err := s.store.AdminUpdateUser(id, req.User)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.auditSupplierMember(r, actorUser, updated, previous, "编辑供应商成员")
		finalUser, ok := s.applyQuotaOnUserSave(w, r, actorUser, updated, req.Quota, false)
		if !ok {
			return
		}
		writeOK(w, finalUser)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	if req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "账号名称必填且密码至少 6 位")
		return
	}
	created, err := s.store.CreateUser(req.User, req.Password)
	if err != nil {
		if store.IsUniqueViolation(err) {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditSupplierMember(r, actorUser, created, nil, "创建供应商成员")
	finalUser, ok := s.applyQuotaOnUserSave(w, r, actorUser, created, req.Quota, true)
	if !ok {
		return
	}
	writeOK(w, finalUser)
}

func (s *Server) handleResetQuarkOrgUserPassword(w http.ResponseWriter, r *http.Request) {
	actorID, actorOrgID, _, _, global := s.currentActor(r)
	actorUser, _ := s.store.GetUserByID(actorID)
	isPlatformAdmin := actorUser != nil && actorUser.Role == "admin"
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码长度至少 6 位")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || !target.IsExternalSupplier() {
		writeErr(w, http.StatusForbidden, "无权重置该账号密码")
		return
	}
	if !isPlatformAdmin && !target.HasProject("quark_account") && target.BizLine != "quark_supplier" {
		writeErr(w, http.StatusForbidden, "无权跨业务重置其他部门供应商密码")
		return
	}
	if !global && (target.OrgID != actorOrgID || (target.Role == "biz_lead" && target.ID != actorID)) {
		writeErr(w, http.StatusForbidden, "无权重置其他机构或同级管理员密码")
		return
	}
	if err := s.store.UpdateUserPassword(id, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	s.limiter.clearUsername(target.Username)
	s.auditSupplierMember(r, actorUser, target, nil, "重置供应商密码")
	writeOK(w, nil)
}

func (s *Server) handleDeleteQuarkOrgUser(w http.ResponseWriter, r *http.Request) {
	actorID, actorOrgID, _, _, global := s.currentActor(r)
	actorUser, _ := s.store.GetUserByID(actorID)
	isPlatformAdmin := actorUser != nil && actorUser.Role == "admin"
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == actorID {
		writeErr(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || !target.IsExternalSupplier() {
		writeErr(w, http.StatusForbidden, "无权删除该账号")
		return
	}
	if !isPlatformAdmin && !target.HasProject("quark_account") && target.BizLine != "quark_supplier" {
		writeErr(w, http.StatusForbidden, "无权跨业务删除其他部门供应商账号")
		return
	}
	if !isPlatformAdmin {
		for _, p := range target.AllowedProjects {
			if actorUser == nil || !actorUser.HasProject(p) {
				writeErr(w, http.StatusForbidden, "该成员同时服务其他业务部门，仅平台超管可删除")
				return
			}
		}
	}
	if !global && (target.OrgID != actorOrgID || target.Role == "biz_lead") {
		writeErr(w, http.StatusForbidden, "无权删除其他机构或同级管理员账号")
		return
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditSupplierMember(r, actorUser, target, nil, "删除供应商成员")
	writeOK(w, nil)
}
