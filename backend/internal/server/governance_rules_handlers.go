package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

var governanceProjectOrder = []string{"quark_account", "meituan_novel", "jd_graphic", "jd_video"}

func resolveAuthorizedRuleProjects(actor *model.User, isAdmin bool) []string {
	if isAdmin {
		return append([]string(nil), governanceProjectOrder...)
	}
	out := make([]string, 0, len(governanceProjectOrder))
	for _, pk := range governanceProjectOrder {
		if actor != nil && actor.HasProject(pk) {
			out = append(out, pk)
		}
	}
	return out
}

func (s *Server) requireGovernanceRulesAccess(r *http.Request) (*model.User, bool, []string, string, int) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil {
		return nil, false, nil, "请先登录系统", http.StatusUnauthorized
	}
	if isSupplier || (!isAdmin && actor.Role != "biz_lead" && actor.Role != "biz_auditor") {
		return nil, false, nil, "仅平台超管或业务内部主管/审核运营可操作业务规则与数据底库", http.StatusForbidden
	}
	projs := resolveAuthorizedRuleProjects(actor, isAdmin)
	if len(projs) == 0 {
		return nil, false, nil, "当前账号暂无已授权的业务项目", http.StatusForbidden
	}
	return actor, isAdmin, projs, "", http.StatusOK
}

func containsProject(projs []string, target string) bool {
	for _, p := range projs {
		if p == target {
			return true
		}
	}
	return false
}

// ==================== 1. 规则与模板全平台统一接口 ====================

func (s *Server) handleGovernanceRulesOverview(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	overview, err := s.store.GetGovernanceRulesOverview(projs)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "汇总业务规则与模板失败", err)
		return
	}
	writeOK(w, overview)
}

// handleDownloadBizTemplate 供任意有对应子项目访问权限的账号下载标准导入模板
func (s *Server) handleDownloadBizTemplate(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	if claims == nil {
		writeErr(w, http.StatusUnauthorized, "请先登录系统")
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	kind := strings.TrimSpace(r.PathValue("kind"))
	if claims.Role != "admin" && !claims.HasProject(bizLine) && !(bizLine == "quark_account" && claims.BizLine == "quark_supplier") {
		writeErr(w, http.StatusForbidden, "无权下载其他业务项目的导入模板")
		return
	}
	data, fname, err := s.store.BuildBizTemplateWorkbookBytes(bizLine, kind)
	if err != nil {
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "生成导入模板失败", err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", formatContentDisposition("attachment", fname, "template.xlsx"))
	_, _ = w.Write(data)
}

func (s *Server) handleInspectBizTemplate(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	kind := strings.TrimSpace(r.PathValue("kind"))
	if !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权配置该业务线的导入模板")
		return
	}
	list, _ := s.store.ListBizImportTemplates(bizLine)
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
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "解析模板表头失败", err)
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

func (s *Server) handlePublishBizTemplate(w http.ResponseWriter, r *http.Request) {
	actor, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	kind := strings.TrimSpace(r.PathValue("kind"))
	if !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权发布该业务线的导入模板")
		return
	}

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
			ver, err := s.store.ResetBizImportTemplate(bizLine, kind, actor.Nickname)
			if err != nil {
				writeClientOrInternalErr(w, r, http.StatusBadRequest, "重置导入模板失败", err)
				return
			}
			writeOK(w, map[string]int{"version": ver})
			return
		}
		cols = req.Columns
	}

	ver, err := s.store.PublishBizImportTemplate(bizLine, kind, cols, wbBytes, actor.Nickname)
	if err != nil {
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "发布导入模板失败", err)
		return
	}
	if store.IsNonQuarkGovernanceBiz(bizLine) {
		s.store.RecordBizLog(bizLine, 0, "", actor.ID, actor.Nickname, "发布导入模板", kind, fmt.Sprintf("版本 v%d", ver))
	}
	writeOK(w, map[string]int{"version": ver})
}

// ==================== 2. 全平台多业务数据底库统一接口 ====================

func (s *Server) handleGovernanceDatabankSummary(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	sum, err := s.store.GetGovernanceDatabankSummary(projs)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "汇总数据底库失败", err)
		return
	}
	writeOK(w, sum)
}

func (s *Server) handleListGovernanceDatabankItems(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	q := r.URL.Query()
	bizLine := strings.TrimSpace(q.Get("bizLine"))
	if bizLine != "" && bizLine != "all" && !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权查询其他业务线的数据底库")
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	items, total, libSum, err := s.store.ListUnifiedDatabankItems(store.UnifiedDatabankFilter{
		AuthorizedProjects: projs,
		BizLine:            bizLine,
		DatabankKind:       strings.TrimSpace(q.Get("databankKind")),
		Channel:            strings.TrimSpace(q.Get("channel")),
		Keyword:            strings.TrimSpace(q.Get("keyword")),
		Linked:             strings.TrimSpace(q.Get("linked")),
		ChannelResult:      strings.TrimSpace(q.Get("channelResult")),
		SubmitStart:        strings.TrimSpace(q.Get("submitStart")),
		SubmitEnd:          strings.TrimSpace(q.Get("submitEnd")),
		LinkedStart:        strings.TrimSpace(q.Get("linkedStart")),
		LinkedEnd:          strings.TrimSpace(q.Get("linkedEnd")),
		Page:               page,
		PageSize:           pageSize,
	})
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "查询数据底库失败", err)
		return
	}
	writeOK(w, map[string]any{
		"items":      items,
		"total":      total,
		"libSummary": libSum,
	})
}

func (s *Server) handleImportGovernanceDatabank(w http.ResponseWriter, r *http.Request) {
	actor, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	if !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权向该业务线导入数据底库")
		return
	}
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	databankKind := strings.ToUpper(strings.TrimSpace(r.FormValue("databankKind")))
	if databankKind != "WHITELIST" {
		databankKind = "HISTORY"
	}

	// 夸克引入：桥接原有百万级查重键入库引擎与官方授权表同步引擎
	if bizLine == "quark_account" {
		if databankKind == "WHITELIST" {
			s.handleQuarkImportCustomer(w, r)
			return
		}
		file, hdr, fErr := r.FormFile("file")
		if fErr != nil {
			writeErr(w, http.StatusBadRequest, "请上传 .xlsx 文件")
			return
		}
		defer file.Close()
		if !strings.EqualFold(filepath.Ext(hdr.Filename), ".xlsx") {
			writeErr(w, http.StatusBadRequest, "夸克历史查重表仅支持 .xlsx 工作簿")
			return
		}
		rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
		if errMsg != "" {
			writeErr(w, code, errMsg)
			return
		}
		sum := sha256.Sum256(rawBytes)
		fileHash := hex.EncodeToString(sum[:])
		xl, xErr := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
		if xErr != nil {
			writeErr(w, http.StatusBadRequest, "无法读取 Excel 工作簿")
			return
		}
		defer xl.Close()
		sheets := xl.GetSheetList()
		if len(sheets) == 0 {
			writeErr(w, http.StatusBadRequest, "工作簿为空")
			return
		}
		sheetRows, sErr := xl.GetRows(sheets[0])
		if sErr != nil || len(sheetRows) < 2 {
			writeErr(w, http.StatusBadRequest, "首个工作表缺少有效数据行")
			return
		}
		idColName := "D"
		if pos, ok := s.store.MapRowByTemplate("HISTORY", sheetRows[0]); ok && len(pos) > 3 && pos[3] >= 0 {
			idColName, _ = excelize.ColumnNumberToName(pos[3] + 1)
		}
		flags, flagErr := quarknorm.InspectXlsxSheet1Flags(rawBytes, idColName)
		if flagErr != nil {
			writeClientOrInternalErr(w, r, http.StatusBadRequest, "解析历史查重表失败", flagErr)
			return
		}
		batch, bErr := s.store.ImportAccountsWorkbook(1, 0, actor.ID, actor.Nickname, "HISTORY", hdr.Filename, fileHash, sheetRows, flags)
		if bErr != nil {
			writeClientOrInternalErr(w, r, http.StatusBadRequest, "导入夸克历史查重表失败", bErr)
			return
		}
		writeOK(w, batch)
		return
	}

	// 美团小说 / 京东图文 / 京东视频：写入通用多业务数据底库
	file, hdr, fErr := r.FormFile("file")
	if fErr != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 或 .csv 文件")
		return
	}
	defer file.Close()
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	allSheetRows, pErr := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
	if pErr != nil || len(allSheetRows) == 0 {
		writeErr(w, http.StatusBadRequest, "解析表格失败，请使用标准 .xlsx 或 .csv 文件")
		return
	}
	batch, iErr := s.store.ImportBizDatabankRows(bizLine, databankKind, hdr.Filename, rawBytes, actor.ID, actor.Nickname, allSheetRows[0].rows)
	if iErr != nil {
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "导入数据底库失败", iErr)
		return
	}
	writeOK(w, batch)
}

func (s *Server) handleGovernanceDedupCheckXlsx(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	if !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权执行该业务线的只读查重")
		return
	}
	if bizLine == "quark_account" {
		s.handleDedupCheckXlsx(w, r)
		return
	}

	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 或 .csv 文件")
		return
	}
	defer file.Close()
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	allSheets, err := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
	if err != nil || len(allSheets) == 0 {
		writeErr(w, http.StatusBadRequest, "读取待查重表格失败")
		return
	}
	outBytes, err := s.store.CheckBizDatabankReadonlyRows(bizLine, allSheets[0].rows)
	if err != nil {
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "执行查重比对失败", err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="dedup-check-result.xlsx"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(outBytes)))
	_, _ = w.Write(outBytes)
}

func (s *Server) handleExportGovernanceDatabankXlsx(w http.ResponseWriter, r *http.Request) {
	_, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	q := r.URL.Query()
	bizLine := strings.TrimSpace(q.Get("bizLine"))
	kind := strings.ToUpper(strings.TrimSpace(q.Get("databankKind")))
	if bizLine != "" && bizLine != "all" && !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权导出其他业务线的数据底库")
		return
	}

	if bizLine == "quark_account" {
		ch := strings.TrimSpace(q.Get("channel"))
		if strings.TrimSpace(q.Get("platform")) == "" && ch != "" && ch != "ALL" {
			q.Set("platform", ch)
			r.URL.RawQuery = q.Encode()
		}
		if kind == "WHITELIST" {
			s.handleExportQuarkLibraryXlsx(w, r)
			return
		}
		s.handleExportQuarkHistoryValidXlsx(w, r)
		return
	}

	data, err := s.store.ExportUnifiedDatabankXlsx(store.UnifiedDatabankFilter{
		AuthorizedProjects: projs,
		BizLine:            bizLine,
		DatabankKind:       kind,
		Channel:            strings.TrimSpace(q.Get("channel")),
		Keyword:            strings.TrimSpace(q.Get("keyword")),
	})
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "导出数据底库失败", err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="databank-export.xlsx"`)
	_, _ = w.Write(data)
}

func (s *Server) handleDeleteGovernanceDatabankItem(w http.ResponseWriter, r *http.Request) {
	actor, _, projs, errMsg, code := s.requireGovernanceRulesAccess(r)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	if !containsProject(projs, bizLine) {
		writeErr(w, http.StatusForbidden, "无权删除其他业务线的数据底库")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的记录 ID")
		return
	}
	if err := s.store.DeleteBizDatabankItem(bizLine, id); err != nil {
		writeClientOrInternalErr(w, r, http.StatusBadRequest, "删除底库记录失败", err)
		return
	}
	s.store.RecordBizLog(bizLine, 0, "", actor.ID, actor.Nickname, "删除底库记录", fmt.Sprintf("#%d", id), "清理数据底库条目并释放排重键")
	writeOK(w, nil)
}
