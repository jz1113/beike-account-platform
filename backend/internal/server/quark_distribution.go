package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

type distributionSheet struct {
	Name   string `json:"name"`
	Rows   int    `json:"rows"`
	Status string `json:"status"`
}

type distributionWorkbook struct {
	filename string
	hash     string
	rows     []model.DistributionRow
	columns  map[string][]int
	sheets   []distributionSheet
}

func (s *Server) readDistributionUpload(r *http.Request, export bool) (distributionWorkbook, error) {
	var data distributionWorkbook
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		return data, errors.New("上传文件读取失败")
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return data, errors.New("请选择客户评级 .xlsx 回执表")
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(hdr.Filename), ".xlsx") {
		return data, errors.New("请选择 .xlsx 工作簿")
	}
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		return data, uploadStatusError{code: code, msg: errMsg}
	}
	sum := sha256.Sum256(rawBytes)
	xl, err := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
	if err != nil {
		return data, fmt.Errorf("无法读取工作簿：%w", err)
	}
	defer xl.Close()
	data.filename = hdr.Filename
	data.hash = hex.EncodeToString(sum[:])
	var snapshot *store.DistributionExport
	var headerMatch func([]string) ([]int, bool)
	data.columns = map[string][]int{}
	if export {
		actorID, _, _, _, _ := s.currentActor(r)
		snapshot, err = s.store.GetDistributionExport(actorID, r.FormValue("requestKey"), data.hash)
	} else {
		headerMatch, err = s.store.LoadTemplateMatcher("DISTRIBUTION")
	}
	if err != nil {
		return data, err
	}
	for _, sh := range xl.GetSheetList() {
		visible, err := xl.GetSheetVisible(sh)
		if err != nil {
			return data, err
		}
		if !visible {
			continue
		}
		match := func(headers []string) ([]int, bool) {
			if snapshot != nil {
				pos, ok := snapshot.Columns[sh]
				return pos, ok
			}
			pos, ok := headerMatch(headers)
			if ok {
				data.columns[sh] = pos
			}
			return pos, ok
		}
		report, err := readDistributionSheet(xl, sh, match, &data.rows)
		if err != nil {
			return data, fmt.Errorf("工作表「%s」读取失败：%w", sh, err)
		}
		data.sheets = append(data.sheets, report)
	}
	if len(data.rows) == 0 {
		return data, errors.New("所有可见工作表中均无可导入的客户评级数据，请核对模板表头及数据行")
	}
	if snapshot != nil {
		if err := snapshot.Restore(data.rows); err != nil {
			return data, err
		}
	}
	return data, nil
}

func readDistributionSheet(xl *excelize.File, sheet string, match func([]string) ([]int, bool), dest *[]model.DistributionRow) (distributionSheet, error) {
	report := distributionSheet{Name: sheet, Status: "empty"}
	rows, err := xl.Rows(sheet)
	if err != nil {
		return report, err
	}
	defer rows.Close()
	var pos []int
	for rowNo := 1; rows.Next(); rowNo++ {
		row, err := rows.Columns()
		if err != nil {
			return report, err
		}
		if isEmptyStrings(row) {
			continue
		}
		if pos == nil {
			var ok bool
			pos, ok = match(row)
			if !ok {
				report.Status = "unrecognized"
				return report, nil
			}
			continue
		}
		var m [16]string
		for i, col := range pos {
			if col >= 0 && col < len(row) {
				m[i] = strings.TrimSpace(row[col])
			}
		}
		lvl, audit := normalizeDistributionRating(m[7], m[10], m[14])
		*dest = append(*dest, model.DistributionRow{
			SheetName: sheet, RowNo: rowNo, Platform: quarknorm.NormalizePlatform(m[1]), InvalidStatus: m[2], Nickname: m[3], Homepage: m[4],
			DupAcrossPlatform: m[5], AccountID: m[6], Level: lvl, Followers: m[8], Works: m[9], AuditStatus: audit, DupStatus: m[11],
			SubmitTime: m[12], UploadStatus: m[13], RejectReason: m[14], Note: m[15],
		})
		report.Rows++
		report.Status = "imported"
	}
	return report, rows.Error()
}

func (s *Server) handleMatchDistribution(w http.ResponseWriter, r *http.Request) {
	data, err := s.readDistributionUpload(r, false)
	if err != nil {
		var uErr uploadStatusError
		if errors.As(err, &uErr) {
			writeErr(w, uErr.code, uErr.msg)
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if r.FormValue("autoConfirm") == "true" {
		if r.FormValue("requestKey") == "" {
			writeErr(w, http.StatusBadRequest, "缺少本次导入标识，请重新选择文件")
			return
		}
		actorID, _, _, actorName, _ := s.currentActor(r)
		res, err := s.store.ImportDistribution(actorID, actorName, data.filename, r.FormValue("requestKey"), data.hash, data.columns, data.rows, nil, true)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if res.Rows == nil {
			res.Rows = []model.DistributionRow{}
		}
		writeOK(w, map[string]any{"filename": data.filename, "sheets": data.sheets, "summary": res.Summary, "batch": res.Batch, "rows": res.Rows})
		return
	}
	sum, rows, err := s.store.MatchDistributionRows(data.rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "评级匹配失败："+err.Error())
		return
	}
	writeOK(w, map[string]any{"filename": data.filename, "sheets": data.sheets, "summary": sum, "rows": rows})
}

type distributionRequest struct {
	Filename    string                  `json:"filename"`
	Rows        []model.DistributionRow `json:"rows"`
	OrgID       int64                   `json:"orgId"`
	OverrideIDs []int64                 `json:"overrideIds"`
	columns     map[string][]int
	requestKey  string
	fileHash    string
}

// 新页面通过原始工作簿确认或导出，旧版已打开的预览仍可提交原 JSON。
func (s *Server) readDistributionRequest(r *http.Request, export bool) (distributionRequest, error) {
	var req distributionRequest
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := decodeJSON(r, &req); err != nil {
			return req, errors.New("评级数据读取失败")
		}
		return req, nil
	}
	data, err := s.readDistributionUpload(r, export)
	if err != nil {
		return req, err
	}
	req.columns = data.columns
	if r.FormValue("requestKey") == "" {
		return req, errors.New("缺少本次导入标识，请重新选择文件")
	}
	req.Filename, req.Rows, req.fileHash, req.requestKey = data.filename, data.rows, data.hash, r.FormValue("requestKey")
	if val := r.FormValue("overrideIds"); val != "" {
		if err := json.Unmarshal([]byte(val), &req.OverrideIDs); err != nil {
			return req, errors.New("人工评级选择无效")
		}
	}
	if val := r.FormValue("orgId"); val != "" {
		req.OrgID, err = strconv.ParseInt(val, 10, 64)
		if err != nil || req.OrgID < 0 {
			return req, errors.New("机构选择无效")
		}
	}
	return req, nil
}

func (s *Server) handleConfirmDistribution(w http.ResponseWriter, r *http.Request) {
	req, err := s.readDistributionRequest(r, false)
	if err != nil {
		var uErr uploadStatusError
		if errors.As(err, &uErr) {
			writeErr(w, uErr.code, uErr.msg)
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	actorID, _, _, actorName, _ := s.currentActor(r)
	res, err := s.store.ImportDistribution(actorID, actorName, req.Filename, req.requestKey, req.fileHash, req.columns, req.Rows, req.OverrideIDs, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, struct {
		*model.DistributionBatch
		Summary model.DistributionSummary `json:"summary"`
	}{res.Batch, res.Summary})
}

func (s *Server) handleExportDistributionXlsx(w http.ResponseWriter, r *http.Request) {
	req, err := s.readDistributionRequest(r, true)
	if err != nil {
		var uErr uploadStatusError
		if errors.As(err, &uErr) {
			writeErr(w, uErr.code, uErr.msg)
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	workbookInput := req.fileHash != ""
	overrideSet := map[int64]bool{}
	for _, id := range req.OverrideIDs {
		overrideSet[id] = true
	}
	wb := excelize.NewFile()
	defer wb.Close()
	file, err := buildDistributionExport(wb, req, workbookInput, overrideSet)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成分发表失败："+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-distribution-export.xlsx"`)
	_, _ = io.Copy(w, file)
}

func buildDistributionExport(wb *excelize.File, req distributionRequest, workbookInput bool, overrides map[int64]bool) (io.Reader, error) {
	const sh = "客户评级分发表"
	if err := wb.SetSheetName("Sheet1", sh); err != nil {
		return nil, err
	}
	headers := []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "小红书号/抖音号", "账号等级", "粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注", "分发时间"}
	highlightIdx := []int{3, 4, 6, 7, 10, 11, 14, 15, 16}
	baseStyle, err := wb.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"E8EEF5"}, Pattern: 1}})
	if err != nil {
		return nil, err
	}
	yellowStyle, err := wb.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "7C2D12"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"FFF2CC"}, Pattern: 1}})
	if err != nil {
		return nil, err
	}
	stream, err := wb.NewStreamWriter(sh)
	if err != nil {
		return nil, err
	}
	h := make([]any, len(headers))
	for i, v := range headers {
		style := baseStyle
		if slices.Contains(highlightIdx, i) {
			style = yellowStyle
		}
		h[i] = excelize.Cell{StyleID: style, Value: v}
	}
	if err := stream.SetRow("A1", h); err != nil {
		return nil, err
	}
	out := 1
	for _, row := range req.Rows {
		if (workbookInput && !row.Matched) || (req.OrgID > 0 && (!row.Matched || row.MatchedOrgID != req.OrgID)) {
			continue
		}
		lvl, audit, reason, note := row.Level, row.AuditStatus, row.RejectReason, row.Note
		if row.Conflict && row.CurrentRating != nil && (workbookInput || !overrides[row.MatchedInternalID]) {
			cur := row.CurrentRating
			lvl, audit, reason, note = cur.Level, cur.AuditStatus, cur.RejectReason, cur.Note
		}
		vals := []any{strconv.Itoa(out), row.Platform, row.InvalidStatus, row.Nickname, row.Homepage, row.DupAcrossPlatform, row.AccountID, lvl, row.Followers, row.Works,
			audit, row.DupStatus, row.SubmitTime, row.UploadStatus, reason, note, row.DistributeTime}
		out++
		if err := stream.SetRow("A"+strconv.Itoa(out), vals); err != nil {
			return nil, err
		}
	}
	if err := stream.Flush(); err != nil {
		return nil, err
	}
	return wb.WriteToBuffer()
}
