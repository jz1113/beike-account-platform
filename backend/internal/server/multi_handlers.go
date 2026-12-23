package server

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

type quarkCustomerJob struct {
	ID        int64                `json:"jobId"`
	Status    string               `json:"status"` // RUNNING | COMPLETED | FAILED
	Total     int                  `json:"total"`
	Processed int                  `json:"processed"`
	Error     string               `json:"error,omitempty"`
	Batch     model.QuarkBatchItem `json:"batch"`
	CreatedAt int64                `json:"-"`
}

func cloneQuarkBatch(b model.QuarkBatchItem) model.QuarkBatchItem {
	out := b
	if b.Exceptions != nil {
		out.Exceptions = slices.Clone(b.Exceptions)
	}
	return out
}

func cloneCustomerJob(j *quarkCustomerJob) quarkCustomerJob {
	out := *j
	out.Batch = cloneQuarkBatch(j.Batch)
	return out
}

var nextCustomerJobSeq atomic.Int64

// ==================== 夸克授权、官方授权库与高价值池 HTTP 接口 ====================

func (s *Server) parseQuarkAuthFilter(r *http.Request) store.QuarkAuthFilter {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	orgID, _ := strconv.ParseInt(q.Get("orgId"), 10, 64)
	if !global {
		orgID = actorOrgID
	}
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if ps, _ := strconv.Atoi(q.Get("pageSize")); ps > 0 {
		limit = ps
	}
	return store.QuarkAuthFilter{
		OrgID:         orgID,
		SupplierOnly:  !global,
		SourceFilter:  strings.TrimSpace(q.Get("sourceFilter")),
		Platform:      strings.TrimSpace(q.Get("platform")),
		Nature:        strings.TrimSpace(q.Get("nature")),
		Linked:        strings.TrimSpace(q.Get("linked")),
		ChannelResult: strings.TrimSpace(q.Get("channelResult")),
		AccountLevel:  strings.TrimSpace(q.Get("accountLevel")),
		Tag:           strings.TrimSpace(q.Get("tag")),
		AuditStatus:   strings.TrimSpace(q.Get("auditStatus")),
		SubmitStart:   strings.TrimSpace(q.Get("submitStart")),
		SubmitEnd:     strings.TrimSpace(q.Get("submitEnd")),
		LinkedStart:   strings.TrimSpace(q.Get("linkedStart")),
		LinkedEnd:     strings.TrimSpace(q.Get("linkedEnd")),
		Keyword:       strings.TrimSpace(q.Get("keyword")),
		Page:          page,
		Limit:         limit,
	}
}

func (s *Server) handleQuarkSummary(w http.ResponseWriter, r *http.Request) {
	f := s.parseQuarkAuthFilter(r)
	f.ChannelResult = ""
	f.Page = 0
	f.Limit = 0
	sum, err := s.store.GetQuarkSummaryFiltered(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "统计夸克授权数据失败")
		return
	}
	writeOK(w, sum)
}

func (s *Server) handleListQuarkAuths(w http.ResponseWriter, r *http.Request) {
	f := s.parseQuarkAuthFilter(r)
	list, total, err := s.store.ListQuarkAuthsPaged(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询夸克授权列表失败")
		return
	}
	if r.URL.Query().Get("page") != "" {
		writeOK(w, map[string]any{"items": list, "total": total})
		return
	}
	writeOK(w, list)
}

// 单条登记夸克授权档案（支持 multipart/form-data 或 JSON；业务明确不留存私信截图）
func (s *Server) handleCreateQuarkAuth(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, actorName, global := s.currentActor(r)
	ct := r.Header.Get("Content-Type")
	var item model.QuarkAuthItem

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析表单失败")
			return
		}
		item.OrgID, _ = strconv.ParseInt(r.FormValue("orgId"), 10, 64)
		item.SupplierName = strings.TrimSpace(r.FormValue("supplierName"))
		item.Nature = strings.TrimSpace(r.FormValue("nature"))
		item.Reporter = strings.TrimSpace(r.FormValue("reporter"))
		item.QuarkNickname = strings.TrimSpace(r.FormValue("quarkNickname"))
		item.QuarkID = strings.TrimSpace(r.FormValue("quarkId"))
		item.Domain = strings.TrimSpace(r.FormValue("domain"))
		item.Platform = strings.TrimSpace(r.FormValue("platform"))
		item.ExternalNickname = strings.TrimSpace(r.FormValue("externalNickname"))
		item.ExternalID = strings.TrimSpace(r.FormValue("externalId"))
		item.Homepage = strings.TrimSpace(r.FormValue("homepage"))
		item.SupplierLevel = strings.TrimSpace(r.FormValue("supplierLevel"))
	} else {
		if err := decodeJSON(r, &item); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
	}

	if !global {
		if actorOrgID <= 1 {
			writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效合作机构")
			return
		}
		item.OrgID = actorOrgID
		item.Source = "SUPPLIER"
	} else if item.OrgID <= 0 {
		item.OrgID = 1
	}
	if item.Reporter == "" {
		item.Reporter = actorName
	}
	item.AuditStatus = "pending"
	if global {
		item.AuditStatus = "approved"
	}
	if _, err := s.store.SaveQuarkAuth(item, actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleUpdateQuarkAuth(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var item model.QuarkAuthItem
	if err := decodeJSON(r, &item); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := s.store.UpdateQuarkAuth(id, item, actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleAuditQuarkAuth(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		AuditStatus  string `json:"auditStatus"`
		AuditNote    string `json:"auditNote"`
		AccountLevel string `json:"accountLevel"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if req.AuditStatus != "approved" && req.AuditStatus != "rejected" && req.AuditStatus != "pending" {
		writeErr(w, http.StatusBadRequest, "无效的审核状态")
		return
	}
	if err := s.store.AuditQuarkAuth(id, req.AuditStatus, req.AuditNote, req.AccountLevel, actorName); err != nil {
		writeErr(w, http.StatusInternalServerError, "审核操作失败")
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleListQuarkAuthEvents(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_, actorOrgID, _, _, global := s.currentActor(r)
	if !global {
		orgID, err := s.store.GetQuarkAuthOrgID(id)
		if err != nil || orgID != actorOrgID {
			writeErr(w, http.StatusForbidden, "无权查看其他机构授权变更记录")
			return
		}
	}
	events, err := s.store.ListQuarkAuthEvents(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询变更记录失败")
		return
	}
	writeOK(w, events)
}

func (s *Server) handleDeleteQuarkAuth(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteQuarkAuth(id)
	writeOK(w, nil)
}

func (s *Server) handleQuarkSupplierTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("QUARK_SUPPLIER")
	if err != nil {
		log.Printf("生成 QUARK_SUPPLIER 模板失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "生成导入模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func (s *Server) handleQuarkCustomerTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("QUARK_CUSTOMER")
	if err != nil {
		log.Printf("生成 QUARK_CUSTOMER 模板失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "生成导入模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func cleanHeaderName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "*")
	s = strings.ReplaceAll(s, "（文本）", "")
	s = strings.ReplaceAll(s, "(文本)", "")
	return strings.ToLower(strings.TrimSpace(s))
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

// 供应商 10 列（或已发布自定义列）Excel 批量授权登记上传（不接收/留存私信截图）
func (s *Server) handleQuarkImportSupplier(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, actorName, global := s.currentActor(r)
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传表单失败")
		return
	}
	orgID := actorOrgID
	if global {
		if qOrg, _ := strconv.ParseInt(r.FormValue("orgId"), 10, 64); qOrg > 1 {
			orgID = qOrg
		} else {
			writeErr(w, http.StatusBadRequest, "请选择一个合作供应商机构后再代为登记")
			return
		}
	} else if orgID <= 1 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效合作机构")
		return
	}
	supplierName := strings.TrimSpace(r.FormValue("supplierName"))
	if supplierName == "" {
		orgs, _ := s.store.ListQuarkOrgs()
		for _, o := range orgs {
			if o.ID == orgID {
				supplierName = o.Name
				break
			}
		}
	}

	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传 .xlsx 登记表文件")
		return
	}
	defer file.Close()
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	xl, err := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法读取 Excel 工作簿")
		return
	}
	defer xl.Close()

	batch := model.QuarkBatchItem{
		OrgID:        orgID,
		Kind:         "SUPPLIER",
		Filename:     hdr.Filename,
		SupplierName: supplierName,
		OperatorName: actorName,
		Exceptions:   []model.QuarkBatchException{},
	}

	seenQuarkID := make(map[string]int)
	seenHomepage := make(map[string]int)

	for _, sheet := range xl.GetSheetList() {
		rows, rErr := xl.GetRows(sheet)
		if rErr != nil || len(rows) < 2 {
			batch.SheetIssues++
			continue
		}
		colIdx := map[string]int{
			"reporter": -1, "submit": -1, "qnick": -1, "qid": -1, "domain": -1,
			"platform": -1, "enick": -1, "eid": -1, "homepage": -1, "level": -1,
		}
		if pos, ok := s.store.MapRowByTemplate("QUARK_SUPPLIER", rows[0]); ok && len(pos) == 10 {
			keys := []string{"reporter", "submit", "qnick", "qid", "domain", "platform", "enick", "eid", "homepage", "level"}
			for i, k := range keys {
				colIdx[k] = pos[i]
			}
		} else {
			for i, cell := range rows[0] {
				h := cleanHeaderName(cell)
				switch {
				case strings.Contains(h, "建联人") || strings.Contains(h, "登记人") || strings.Contains(h, "提报人"):
					colIdx["reporter"] = i
				case strings.Contains(h, "提交授权") || strings.Contains(h, "提交时间") || strings.Contains(h, "提报日期"):
					colIdx["submit"] = i
				case strings.Contains(h, "夸克昵称"):
					colIdx["qnick"] = i
				case strings.Contains(h, "夸克id"):
					colIdx["qid"] = i
				case strings.Contains(h, "领域") || strings.Contains(h, "类目"):
					colIdx["domain"] = i
				case h == "平台" || strings.Contains(h, "外站平台"):
					colIdx["platform"] = i
				case strings.Contains(h, "外站昵称") || strings.Contains(h, "达人昵称") || strings.Contains(h, "账号昵称") || h == "昵称":
					colIdx["enick"] = i
				case strings.Contains(h, "外站id") || strings.Contains(h, "达人id") || strings.Contains(h, "账号id"):
					colIdx["eid"] = i
				case strings.Contains(h, "主页链接") || h == "链接":
					colIdx["homepage"] = i
				case strings.Contains(h, "等级"):
					colIdx["level"] = i
				}
			}
		}
		if colIdx["homepage"] < 0 {
			batch.SheetIssues++
			continue
		}

		for rIdx := 1; rIdx < len(rows); rIdx++ {
			row := rows[rIdx]
			hp := cellAt(row, colIdx["homepage"])
			qid := cellAt(row, colIdx["qid"])
			qnick := cellAt(row, colIdx["qnick"])
			enick := cellAt(row, colIdx["enick"])
			if hp == "" && qid == "" && qnick == "" && enick == "" {
				continue
			}
			rowNo := rIdx + 1
			batch.Total++

			if qid != "" {
				if prevRow, dup := seenQuarkID[qid]; dup {
					batch.Rejected++
					batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
						Sheet: sheet, RowNo: rowNo, Homepage: hp, Reason: fmt.Sprintf("夸克ID与本文件第 %d 行重复", prevRow),
					})
					continue
				}
				seenQuarkID[qid] = rowNo
			}
			hpKey := hp
			if p, can, _, nErr := quarknorm.NormalizeHomepage(hp, false); nErr == nil {
				hpKey = p + "|" + can
			}
			if prevRow, dup := seenHomepage[hpKey]; dup && hp != "" {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sheet, RowNo: rowNo, Homepage: hp, Reason: fmt.Sprintf("主页链接与本文件第 %d 行重复", prevRow),
				})
				continue
			}
			seenHomepage[hpKey] = rowNo

			eidVal := cellAt(row, colIdx["eid"])
			item := model.QuarkAuthItem{
				OrgID:            orgID,
				SupplierName:     supplierName,
				Reporter:         cellAt(row, colIdx["reporter"]),
				SubmitAuthAt:     cellAt(row, colIdx["submit"]),
				QuarkNickname:    qnick,
				QuarkID:          qid,
				Domain:           cellAt(row, colIdx["domain"]),
				Platform:         cellAt(row, colIdx["platform"]),
				ExternalNickname: enick,
				ExternalID:       eidVal,
				Homepage:         hp,
				SupplierLevel:    cellAt(row, colIdx["level"]),
				AuditStatus:      "pending",
			}
			if global {
				item.AuditStatus = "approved"
			}
			created, saveErr := s.store.SaveQuarkAuth(item, actorName)
			if saveErr != nil {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sheet, RowNo: rowNo, Platform: item.Platform, Homepage: hp, Reason: saveErr.Error(),
				})
				continue
			}
			if created {
				batch.CreatedCount++
			} else {
				batch.Matched++
			}
		}
	}

	bID, _ := s.store.InsertQuarkBatch(batch)
	batch.ID = bID
	writeOK(w, batch)
}

func (s *Server) handleGetQuarkCustomerJob(w http.ResponseWriter, r *http.Request) {
	jobID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s.custJobsMu.RLock()
	job, ok := s.custJobs[jobID]
	var snap quarkCustomerJob
	if ok {
		snap = cloneCustomerJob(job)
	}
	s.custJobsMu.RUnlock()
	if !ok {
		writeErr(w, http.StatusNotFound, "同步任务不存在或已过期")
		return
	}
	writeOK(w, snap)
}

func decodeCSVOrXlsxRows(filename string, rawBytes []byte) ([]struct {
	sheet string
	rows  [][]string
}, error) {
	var allSheetRows []struct {
		sheet string
		rows  [][]string
	}
	if strings.HasSuffix(strings.ToLower(filename), ".csv") {
		textBytes := bytes.TrimPrefix(rawBytes, []byte{0xEF, 0xBB, 0xBF})
		if !utf8.Valid(textBytes) {
			if decoded, decErr := io.ReadAll(transform.NewReader(bytes.NewReader(textBytes), simplifiedchinese.GB18030.NewDecoder())); decErr == nil {
				textBytes = decoded
			}
		}
		cr := csv.NewReader(bytes.NewReader(textBytes))
		cr.FieldsPerRecord = -1
		rows, csvErr := cr.ReadAll()
		if csvErr != nil {
			return nil, fmt.Errorf("解析 CSV 文件失败")
		}
		allSheetRows = append(allSheetRows, struct {
			sheet string
			rows  [][]string
		}{sheet: "CSV", rows: rows})
		return allSheetRows, nil
	}
	xl, xlErr := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{RawCellValue: true, UnzipSizeLimit: MaxXlsxUnzipBytes})
	if xlErr != nil {
		return nil, fmt.Errorf("无法打开 Excel 工作簿")
	}
	defer xl.Close()
	for _, sh := range xl.GetSheetList() {
		rows, rErr := xl.GetRows(sh)
		if rErr == nil {
			allSheetRows = append(allSheetRows, struct {
				sheet string
				rows  [][]string
			}{sheet: sh, rows: rows})
		}
	}
	return allSheetRows, nil
}

// 官方客户授权表 12 列上传（支持 .xlsx 及 UTF-8 / GB18030 .csv；同文件按最新 SubmitAt 择优 + 250 行分段事务同步；支持 ?async=1 后台进度查询）
func (s *Server) handleQuarkImportCustomer(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传客户授权表 (.xlsx 或 .csv)")
		return
	}
	defer file.Close()
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}

	allSheetRows, parseErr := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
	if parseErr != nil {
		writeErr(w, http.StatusBadRequest, parseErr.Error())
		return
	}

	batch := model.QuarkBatchItem{
		OrgID:        1,
		Kind:         "CUSTOMER",
		Filename:     hdr.Filename,
		SupplierName: "官方授权表同步",
		OperatorName: actorName,
		Exceptions:   []model.QuarkBatchException{},
	}
	batchID, _ := s.store.InsertQuarkBatch(batch)
	batch.ID = batchID

	type winnerCandidate struct {
		item       model.QuarkAuthItem
		submitTime time.Time
		hasTime    bool
		rowOrder   int
	}
	winners := make(map[string]winnerCandidate)
	winnerOrder := make([]string, 0)
	orderSeq := 0

	for _, sr := range allSheetRows {
		if len(sr.rows) < 2 {
			batch.SheetIssues++
			continue
		}
		colIdx := map[string]int{
			"platform": -1, "qnick": -1, "enick": -1, "domain": -1, "homepage": -1, "submit": -1,
			"linked": -1, "clevel": -1, "dy": -1, "xhs": -1, "dp": -1, "ctrip": -1,
		}
		if pos, ok := s.store.MapRowByTemplate("QUARK_CUSTOMER", sr.rows[0]); ok && len(pos) == 12 {
			keys := []string{"platform", "qnick", "enick", "domain", "homepage", "submit", "linked", "clevel", "dy", "xhs", "dp", "ctrip"}
			for i, k := range keys {
				colIdx[k] = pos[i]
			}
		} else {
			for i, cell := range sr.rows[0] {
				h := cleanHeaderName(cell)
				switch {
				case h == "平台":
					colIdx["platform"] = i
				case strings.Contains(h, "账号名称") || strings.Contains(h, "夸克昵称"):
					colIdx["qnick"] = i
				case strings.Contains(h, "作者名称") || strings.Contains(h, "外站昵称"):
					colIdx["enick"] = i
				case strings.Contains(h, "领域"):
					colIdx["domain"] = i
				case strings.Contains(h, "主页链接") || h == "链接":
					colIdx["homepage"] = i
				case strings.Contains(h, "操作时间") || strings.Contains(h, "提交时间"):
					colIdx["submit"] = i
				case strings.Contains(h, "关联时间"):
					colIdx["linked"] = i
				case strings.Contains(h, "作者等级") || strings.Contains(h, "客户等级"):
					colIdx["clevel"] = i
				case strings.Contains(h, "抖音授权"):
					colIdx["dy"] = i
				case strings.Contains(h, "小红书授权"):
					colIdx["xhs"] = i
				case strings.Contains(h, "大众点评"):
					colIdx["dp"] = i
				case strings.Contains(h, "携程"):
					colIdx["ctrip"] = i
				}
			}
		}
		if colIdx["homepage"] < 0 {
			batch.SheetIssues++
			continue
		}

		for rIdx := 1; rIdx < len(sr.rows); rIdx++ {
			row := sr.rows[rIdx]
			hp := cellAt(row, colIdx["homepage"])
			if hp == "" {
				continue
			}
			rowNo := rIdx + 1
			batch.Total++

			plat, canonical, _, normErr := quarknorm.NormalizeHomepage(hp, false)
			if normErr != nil {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: cellAt(row, colIdx["platform"]), Homepage: hp, Reason: normErr.Error(),
				})
				continue
			}
			rawSubmit := cellAt(row, colIdx["submit"])
			subTime, hasSubTime := quarknorm.ParseBeijingTime(rawSubmit)
			subStr := rawSubmit
			if hasSubTime {
				if n, ok := quarknorm.NormalizeBeijingDateTime(rawSubmit); ok {
					subStr = n
				}
			} else if strings.TrimSpace(rawSubmit) != "" {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: plat, Homepage: hp, Reason: "操作时间格式无法识别：" + rawSubmit,
				})
				continue
			}
			rawLinked := cellAt(row, colIdx["linked"])
			linkStr := rawLinked
			if strings.TrimSpace(rawLinked) != "" {
				if n, ok := quarknorm.NormalizeBeijingDateTime(rawLinked); ok {
					linkStr = n
				} else {
					batch.Rejected++
					batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
						Sheet: sr.sheet, RowNo: rowNo, Platform: plat, Homepage: hp, Reason: "关联时间格式无法识别：" + rawLinked,
					})
					continue
				}
			}

			orderSeq++
			cand := winnerCandidate{
				item: model.QuarkAuthItem{
					Platform:         plat,
					QuarkNickname:    cellAt(row, colIdx["qnick"]),
					ExternalNickname: cellAt(row, colIdx["enick"]),
					Domain:           cellAt(row, colIdx["domain"]),
					Homepage:         canonical,
					SubmitAuthAt:     subStr,
					LinkedAt:         linkStr,
					CustomerLevel:    cellAt(row, colIdx["clevel"]),
					AuthDouyin:       cellAt(row, colIdx["dy"]),
					AuthXiaohongshu:  cellAt(row, colIdx["xhs"]),
					AuthDianping:     cellAt(row, colIdx["dp"]),
					AuthCtrip:        cellAt(row, colIdx["ctrip"]),
				},
				submitTime: subTime,
				hasTime:    hasSubTime,
				rowOrder:   orderSeq,
			}
			wKey := plat + "|" + canonical
			if prev, exists := winners[wKey]; !exists {
				winners[wKey] = cand
				winnerOrder = append(winnerOrder, wKey)
			} else {
				// 按最新操作时间决出胜者；时间一致或均缺省时取后出现的行
				replace := false
				if cand.hasTime && !prev.hasTime {
					replace = true
				} else if cand.hasTime && prev.hasTime {
					if cand.submitTime.After(prev.submitTime) || (cand.submitTime.Equal(prev.submitTime) && cand.rowOrder > prev.rowOrder) {
						replace = true
					}
				} else if !cand.hasTime && !prev.hasTime && cand.rowOrder > prev.rowOrder {
					replace = true
				}
				if replace {
					winners[wKey] = cand
				}
			}
		}
	}

	winnerItems := make([]model.QuarkAuthItem, 0, len(winnerOrder))
	for _, k := range winnerOrder {
		winnerItems = append(winnerItems, winners[k].item)
	}

	runSync := func(onProgress func(done int, b model.QuarkBatchItem)) error {
		const chunkSize = 250
		processed := 0
		for start := 0; start < len(winnerItems); start += chunkSize {
			end := start + chunkSize
			if end > len(winnerItems) {
				end = len(winnerItems)
			}
			mCnt, cCnt, ex, cErr := s.store.SyncCustomerRowsChunk(winnerItems[start:end], batchID, hdr.Filename, actorName)
			if cErr != nil {
				return cErr
			}
			batch.Matched += mCnt
			batch.CreatedCount += cCnt
			if len(ex) > 0 {
				batch.Rejected += len(ex)
				batch.Exceptions = append(batch.Exceptions, ex...)
			}
			processed = end
			_ = s.store.UpdateQuarkBatch(batch)
			if onProgress != nil {
				onProgress(processed, batch)
			}
		}
		_ = s.store.UpdateQuarkBatch(batch)
		return nil
	}

	if r.URL.Query().Get("async") == "1" {
		jobID := nextCustomerJobSeq.Add(1)
		nowMs := time.Now().UnixMilli()
		job := &quarkCustomerJob{
			ID:        jobID,
			Status:    "RUNNING",
			Total:     len(winnerItems),
			Processed: 0,
			Batch:     cloneQuarkBatch(batch),
			CreatedAt: nowMs,
		}
		s.custJobsMu.Lock()
		// 清理已完成且超过 2 小时或超出 100 条的历史任务，防止内存无界增长
		cutoff := nowMs - 2*int64(time.Hour/time.Millisecond)
		for k, old := range s.custJobs {
			if old.Status != "RUNNING" && old.CreatedAt < cutoff {
				delete(s.custJobs, k)
			}
		}
		for len(s.custJobs) >= 100 {
			var oldestID int64
			var oldestAt int64 = nowMs + 1
			for k, old := range s.custJobs {
				if old.Status != "RUNNING" && old.CreatedAt < oldestAt {
					oldestAt = old.CreatedAt
					oldestID = k
				}
			}
			if oldestID == 0 {
				break
			}
			delete(s.custJobs, oldestID)
		}
		s.custJobs[jobID] = job
		initSnap := cloneCustomerJob(job)
		s.custJobsMu.Unlock()

		go func() {
			err := runSync(func(done int, b model.QuarkBatchItem) {
				bCopy := cloneQuarkBatch(b)
				s.custJobsMu.Lock()
				job.Processed = done
				job.Batch = bCopy
				s.custJobsMu.Unlock()
			})
			finalBatch := cloneQuarkBatch(batch)
			s.custJobsMu.Lock()
			if err != nil {
				job.Status = "FAILED"
				job.Error = err.Error()
			} else {
				job.Status = "COMPLETED"
				job.Processed = len(winnerItems)
				job.Batch = finalBatch
			}
			s.custJobsMu.Unlock()
		}()
		writeOK(w, initSnap)
		return
	}

	if err := runSync(nil); err != nil {
		writeErr(w, http.StatusInternalServerError, "同步客户授权表失败: "+err.Error())
		return
	}
	writeOK(w, batch)
}

func (s *Server) handleQuarkExportXlsx(w http.ResponseWriter, r *http.Request) {
	fFilter := s.parseQuarkAuthFilter(r)
	fFilter.Page = 1
	fFilter.Limit = 30000
	items, _, err := s.store.ListQuarkAuthsPaged(fFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出失败")
		return
	}
	f := excelize.NewFile()
	defer f.Close()
	sheet := "夸克授权台账"
	_ = f.SetSheetName("Sheet1", sheet)
	headers := []string{
		"档案ID", "供应商", "账号性质", "建联人", "夸克昵称", "夸克ID", "领域", "平台",
		"外站昵称", "外站ID", "规范主页链接", "供应商等级", "客户等级", "账号综合等级",
		"所属平台授权状态", "抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态", "关联时间",
	}
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E5EEF8"}, Pattern: 1},
	})
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellValue(sheet, col+"1", h)
		_ = f.SetCellStyle(sheet, col+"1", col+"1", headerStyle)
		_ = f.SetColWidth(sheet, col, col, 18)
	}
	_ = f.SetColWidth(sheet, "K", "K", 44)
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, Split: false, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})

	for idx, it := range items {
		rNo := strconv.Itoa(idx + 2)
		vals := []string{
			strconv.FormatInt(it.ID, 10), it.SupplierName, it.Nature, it.Reporter,
			it.QuarkNickname, it.QuarkID, it.Domain, it.Platform,
			it.ExternalNickname, it.ExternalID, it.Homepage,
			it.SupplierLevel, it.CustomerLevel, it.AccountLevel,
			it.PlatformAuth, it.AuthDouyin, it.AuthXiaohongshu, it.AuthDianping, it.AuthCtrip, it.LinkedAt,
		}
		for cIdx, v := range vals {
			col, _ := excelize.ColumnNumberToName(cIdx + 1)
			_ = f.SetCellStr(sheet, col+rNo, v)
		}
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="quark_authorizations_%s.xlsx"`, time.Now().Format("20060102")))
	_ = f.Write(w)
}

func (s *Server) parseQuarkLibraryFilter(r *http.Request) store.QuarkLibraryFilter {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	return store.QuarkLibraryFilter{
		Platform:      strings.TrimSpace(q.Get("platform")),
		Linked:        strings.TrimSpace(q.Get("linked")),
		ChannelResult: strings.TrimSpace(q.Get("channelResult")),
		SubmitStart:   strings.TrimSpace(q.Get("submitStart")),
		SubmitEnd:     strings.TrimSpace(q.Get("submitEnd")),
		LinkedStart:   strings.TrimSpace(q.Get("linkedStart")),
		LinkedEnd:     strings.TrimSpace(q.Get("linkedEnd")),
		Keyword:       strings.TrimSpace(q.Get("keyword")),
		Page:          page,
		Limit:         pageSize,
	}
}

func (s *Server) handleListQuarkLibrary(w http.ResponseWriter, r *http.Request) {
	f := s.parseQuarkLibraryFilter(r)
	list, total, err := s.store.ListQuarkLibraryPaged(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询夸克官方授权库失败")
		return
	}
	sum, _ := s.store.GetQuarkLibrarySummary(f)
	if f.Page > 0 {
		writeOK(w, map[string]any{"items": list, "total": total, "summary": sum})
		return
	}
	writeOK(w, list)
}

func (s *Server) handleExportQuarkLibraryXlsx(w http.ResponseWriter, r *http.Request) {
	fFilter := s.parseQuarkLibraryFilter(r)
	list, err := s.store.ListQuarkLibraryFiltered(fFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出官方授权库失败")
		return
	}
	f := excelize.NewFile()
	defer f.Close()
	sh := "夸克官方授权库"
	_ = f.SetSheetName("Sheet1", sh)
	headers := []string{"ID", "平台", "账号名称", "作者名称", "领域", "主页链接", "外站ID", "关联状态", "渠道授权结果", "抖音授权", "小红书授权", "大众点评授权", "携程授权", "作者等级", "提交时间", "关联时间", "来源文件"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellStr(sh, col+"1", h)
	}
	for idx, it := range list {
		rn := strconv.Itoa(idx + 2)
		linkState := "待关联"
		if it.LinkedAt != "" {
			linkState = "已关联"
		}
		vals := []string{
			strconv.FormatInt(it.ID, 10), it.Platform, it.AccountName, it.AuthorName, it.Domain,
			it.Homepage, it.ExternalID, linkState, it.PlatformAuth, it.AuthDouyin, it.AuthXiaohongshu,
			it.AuthDianping, it.AuthCtrip, it.CustomerLevel, it.SubmitAuthAt, it.LinkedAt, it.Filename,
		}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-auth-library.xlsx"`)
	_ = f.Write(w)
}

func (s *Server) handleQuarkCalibrateHV(w http.ResponseWriter, _ *http.Request) {
	poolTotal, newly, already, err := s.store.CalibrateQuarkHighValue()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "校准高价值账号失败")
		return
	}
	writeOK(w, map[string]int{
		"poolTotal":     poolTotal,
		"newlyMarked":   newly,
		"alreadyMarked": already,
	})
}

func (s *Server) handleQuarkCalibrateLevel(w http.ResponseWriter, _ *http.Request) {
	updated, err := s.store.CalibrateQuarkAccountLevels()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "校准客户等级失败")
		return
	}
	writeOK(w, map[string]int{"updated": updated})
}

// ==================== 高价值账号池（支持 .xlsx 模板与多行粘贴双模式导入、机构下发收回与导出） ====================

func (s *Server) handleListQuarkHV(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	}
	q := r.URL.Query()
	hasFilter := q.Get("platform") != "" || q.Get("status") != "" || q.Get("level") != "" ||
		q.Get("keyword") != "" || q.Get("note") != "" || q.Get("noteEmpty") == "1" || q.Get("links") != ""
	if !hasFilter {
		list, err := s.store.ListQuarkHighValueScoped(orgScope)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询高价值账号池失败")
			return
		}
		// 备注对供应商可见，不再清空。
		writeOK(w, list)
		return
	}
	filter := store.QuarkHighValueFilter{
		OrgID:    orgScope,
		Platform: q.Get("platform"),
		Status:   strings.TrimSpace(q.Get("status")),
		Level:    strings.TrimSpace(q.Get("level")),
		Note:     strings.TrimSpace(q.Get("note")),
	}
	if q.Get("noteEmpty") == "1" {
		filter.NoteEmpty = true
	}
	if keyword := q.Get("keyword"); keyword != "" {
		filter.Keywords = splitHighValueSearchTerms(keyword)
	}
	if links := q.Get("links"); links != "" {
		filter.Links = splitHighValueSearchTerms(links)
	}
	list, _, err := s.store.ListQuarkHighValueByFilter(filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询高价值账号池失败")
		return
	}
	writeOK(w, list)
}

func splitHighValueSearchTerms(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '，' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

type quarkHighValueQueryRequest struct {
	OrgID     int64    `json:"orgId"`
	Platform  string   `json:"platform"`
	Status    string   `json:"status"`
	Level     string   `json:"level"`
	Keyword   string   `json:"keyword"`
	Keywords  []string `json:"keywords"`
	Links     []string `json:"links"`
	Note      string   `json:"note"`
	NoteEmpty bool     `json:"noteEmpty"`
}

func (s *Server) buildQuarkHighValueFilter(req quarkHighValueQueryRequest, actorOrgID int64, global bool) store.QuarkHighValueFilter {
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	} else if req.OrgID > 0 {
		orgScope = req.OrgID
	}
	filter := store.QuarkHighValueFilter{
		OrgID:     orgScope,
		Platform:  req.Platform,
		Status:    strings.TrimSpace(req.Status),
		Level:     strings.TrimSpace(req.Level),
		Note:      strings.TrimSpace(req.Note),
		NoteEmpty: req.NoteEmpty,
	}
	if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
		filter.Keywords = append(filter.Keywords, splitHighValueSearchTerms(keyword)...)
	}
	for _, kw := range req.Keywords {
		if v := strings.TrimSpace(kw); v != "" {
			filter.Keywords = append(filter.Keywords, v)
		}
	}
	for _, link := range req.Links {
		if v := strings.TrimSpace(link); v != "" {
			filter.Links = append(filter.Links, v)
		}
	}
	return filter
}

func (s *Server) handleQueryQuarkHV(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	var req quarkHighValueQueryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if len(req.Links) > 200 {
		writeErr(w, http.StatusBadRequest, "单次最多批量查询 200 条链接，请分批查询")
		return
	}
	filter := s.buildQuarkHighValueFilter(req, actorOrgID, global)
	list, linkMatches, err := s.store.ListQuarkHighValueByFilter(filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询高价值账号池失败")
		return
	}
	writeOK(w, map[string]any{
		"items":       list,
		"total":       len(list),
		"linkMatches": linkMatches,
	})
}

func (s *Server) handleListQuarkHVNotes(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	}
	options, err := s.store.ListQuarkHighValueNoteOptions(orgScope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询备注选项失败")
		return
	}
	writeOK(w, options)
}

func (s *Server) handleBatchQuarkHVNotes(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	var req struct {
		IDs  []int64 `json:"ids"`
		Note string  `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择需要修改备注的高价值账号")
		return
	}
	updated, err := s.store.BatchUpdateQuarkHighValueNote(req.IDs, req.Note, actorName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int{"updated": updated})
}

func (s *Server) handleHighValueTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("HIGH_VALUE")
	if err != nil {
		log.Printf("生成 HIGH_VALUE 模板失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "生成导入模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func (s *Server) handleSaveQuarkHV(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	ct := r.Header.Get("Content-Type")

	type rawEntry struct {
		rowNo         int
		nick, hp, lvl string
	}
	entries := []rawEntry{}
	filename := "在线批量粘贴导入"
	var assignedOrgID int64
	var assignedSupplier, note string

	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析表单失败")
			return
		}
		assignedOrgID, _ = strconv.ParseInt(r.FormValue("assignedOrgId"), 10, 64)
		assignedSupplier = strings.TrimSpace(r.FormValue("assignedSupplier"))
		note = strings.TrimSpace(r.FormValue("note"))
		file, hdr, fErr := r.FormFile("file")
		if fErr != nil {
			writeErr(w, http.StatusBadRequest, "请上传高价值账号 .xlsx 或 .csv 文件")
			return
		}
		defer file.Close()
		filename = hdr.Filename
		rawBytes, rErr := io.ReadAll(io.LimitReader(file, 32<<20))
		if rErr != nil {
			writeErr(w, http.StatusBadRequest, "读取高价值文件失败")
			return
		}
		sheets, pErr := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
		if pErr != nil {
			writeErr(w, http.StatusBadRequest, pErr.Error())
			return
		}
		for _, sr := range sheets {
			if len(sr.rows) < 2 {
				continue
			}
			nickIdx, urlIdx, levelIdx := -1, -1, -1
			if pos, ok := s.store.MapRowByTemplate("HIGH_VALUE", sr.rows[0]); ok && len(pos) >= 2 {
				nickIdx, urlIdx = pos[0], pos[1]
				if len(pos) >= 3 {
					levelIdx = pos[2]
				}
			} else {
				for idx, cell := range sr.rows[0] {
					h := cleanHeaderName(cell)
					switch {
					case urlIdx < 0 && (strings.Contains(h, "链接") || strings.Contains(h, "主页") || strings.EqualFold(h, "url") || strings.EqualFold(h, "homepage")):
						urlIdx = idx
					case levelIdx < 0 && (strings.Contains(h, "等级") || strings.Contains(h, "评级") || strings.Contains(h, "级别") || strings.EqualFold(h, "level")):
						levelIdx = idx
					case nickIdx < 0 && (strings.Contains(h, "昵称") || h == "账号名称" || h == "达人名称" || h == "作者名称" || h == "达人" || h == "名称"):
						nickIdx = idx
					}
				}
				if nickIdx < 0 && urlIdx < 0 {
					nickIdx, urlIdx = 0, 1
				}
			}
			for i := 1; i < len(sr.rows); i++ {
				entries = append(entries, rawEntry{
					rowNo: i + 1,
					nick:  cellAt(sr.rows[i], nickIdx),
					hp:    cellAt(sr.rows[i], urlIdx),
					lvl:   cellAt(sr.rows[i], levelIdx),
				})
			}
		}
	} else {
		var req struct {
			BatchText        string `json:"batchText"`
			AssignedOrgID    int64  `json:"assignedOrgId"`
			AssignedSupplier string `json:"assignedSupplier"`
			Note             string `json:"note"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
		assignedOrgID = req.AssignedOrgID
		assignedSupplier = strings.TrimSpace(req.AssignedSupplier)
		note = strings.TrimSpace(req.Note)
		for idx, line := range strings.Split(req.BatchText, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			parts := strings.FieldsFunc(line, func(c rune) bool { return c == '\t' || c == ',' || c == '，' })
			nick, hp, lvl := "", "", ""
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
					fields := strings.Fields(p)
					hp = fields[0]
					if len(fields) > 1 && lvl == "" {
						lvl = strings.Join(fields[1:], " ")
					}
				} else if hp != "" && lvl == "" {
					lvl = p
				} else if nick == "" {
					nick = p
				} else if lvl == "" {
					lvl = p
				}
			}
			if hp == "" {
				if idxHttp := strings.Index(line, "http://"); idxHttp >= 0 {
					nick = strings.TrimSpace(line[:idxHttp])
					fields := strings.Fields(strings.TrimSpace(line[idxHttp:]))
					if len(fields) > 0 {
						hp = fields[0]
					}
					if len(fields) > 1 {
						lvl = strings.Join(fields[1:], " ")
					}
				} else if idxHttps := strings.Index(line, "https://"); idxHttps >= 0 {
					nick = strings.TrimSpace(line[:idxHttps])
					fields := strings.Fields(strings.TrimSpace(line[idxHttps:]))
					if len(fields) > 0 {
						hp = fields[0]
					}
					if len(fields) > 1 {
						lvl = strings.Join(fields[1:], " ")
					}
				} else {
					hp = line
				}
			}
			entries = append(entries, rawEntry{rowNo: idx + 1, nick: nick, hp: hp, lvl: lvl})
		}
	}

	if assignedOrgID > 0 && assignedSupplier == "" {
		orgs, _ := s.store.ListQuarkOrgs()
		for _, o := range orgs {
			if o.ID == assignedOrgID {
				assignedSupplier = o.Name
				break
			}
		}
	}

	now := time.Now().UnixMilli()
	var assignAt int64
	if assignedOrgID > 0 || assignedSupplier != "" {
		assignAt = now
	}

	batchInputs := make([]store.HighValueBatchInput, 0, len(entries))
	for _, e := range entries {
		if e.hp == "" && e.nick == "" {
			continue
		}
		batchInputs = append(batchInputs, store.HighValueBatchInput{
			RowNo: e.rowNo,
			Item: model.QuarkHighValueItem{
				Nickname:         e.nick,
				Homepage:         e.hp,
				AccountLevel:     strings.TrimSpace(e.lvl),
				AssignedOrgID:    assignedOrgID,
				AssignedSupplier: assignedSupplier,
				AssignedAt:       assignAt,
				Note:             note,
			},
		})
	}
	createdCnt, matchedCnt, exList, bErr := s.store.UpsertQuarkHighValueBatch(batchInputs)
	if bErr != nil {
		writeErr(w, http.StatusInternalServerError, "导入高价值账号失败")
		return
	}
	rejected := len(exList)

	hvBatchID, _ := s.store.InsertQuarkBatch(model.QuarkBatchItem{
		OrgID: 1, Kind: "HIGH_VALUE", Filename: filename, SupplierName: assignedSupplier,
		OperatorName: actorName, Total: createdCnt + matchedCnt + rejected,
		Matched: matchedCnt, CreatedCount: createdCnt, Rejected: rejected, Exceptions: exList,
	})
	_, _, _, _ = s.store.CalibrateQuarkHighValue()

	previewEx := exList
	if len(previewEx) > 20 {
		previewEx = previewEx[:20]
	}
	writeOK(w, map[string]any{
		"batchId":    hvBatchID,
		"imported":   createdCnt + matchedCnt,
		"created":    createdCnt,
		"updated":    matchedCnt,
		"rejected":   rejected,
		"exceptions": previewEx,
	})
}

func (s *Server) handleAssignQuarkHV(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	var req struct {
		IDs          []int64 `json:"ids"`
		OrgID        int64   `json:"orgId"`
		SupplierName string  `json:"supplierName"`
		Note         string  `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择需要操作的账号")
		return
	}
	// 目标机构名称由服务端按 orgId 查询，不采信前端传入的 supplierName。
	if err := s.store.AssignQuarkHighValueToOrg(req.IDs, req.OrgID, "", strings.TrimSpace(req.Note), actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleExportQuarkHVXlsx(w http.ResponseWriter, r *http.Request) {
	s.exportQuarkHVXlsx(w, r, nil)
}

func (s *Server) handleExportQuarkHVXlsxPost(w http.ResponseWriter, r *http.Request) {
	var req quarkHighValueQueryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	s.exportQuarkHVXlsx(w, r, &req)
}

func (s *Server) exportQuarkHVXlsx(w http.ResponseWriter, r *http.Request, postReq *quarkHighValueQueryRequest) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	var filter store.QuarkHighValueFilter
	if postReq != nil {
		filter = s.buildQuarkHighValueFilter(*postReq, actorOrgID, global)
	} else {
		q := r.URL.Query()
		orgScope := int64(0)
		if !global {
			orgScope = actorOrgID
		} else if qOrg, _ := strconv.ParseInt(q.Get("orgId"), 10, 64); qOrg > 0 {
			orgScope = qOrg
		}
		filter = store.QuarkHighValueFilter{
			OrgID:    orgScope,
			Platform: q.Get("platform"),
			Status:   strings.TrimSpace(q.Get("status")),
			Level:    strings.TrimSpace(q.Get("level")),
			Note:     strings.TrimSpace(q.Get("note")),
		}
		if q.Get("noteEmpty") == "1" {
			filter.NoteEmpty = true
		}
		if keyword := q.Get("keyword"); keyword != "" {
			filter.Keywords = splitHighValueSearchTerms(keyword)
		}
		if links := q.Get("links"); links != "" {
			filter.Links = splitHighValueSearchTerms(links)
		}
	}
	list, _, err := s.store.ListQuarkHighValueByFilter(filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "高价值账号池"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"ID", "平台", "达人昵称", "等级", "规范主页链接", "外站ID", "定向分配供应商", "备注"}
	widths := []float64{10, 12, 24, 12, 46, 28, 18, 24}
	headerStyle, _ := wb.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E5EEF8"}, Pattern: 1},
	})
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
		_ = wb.SetCellStyle(sh, col+"1", col+"1", headerStyle)
		if i < len(widths) {
			_ = wb.SetColWidth(sh, col, col, widths[i])
		}
	}
	_ = wb.SetPanes(sh, &excelize.Panes{Freeze: true, Split: false, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	for idx, it := range list {
		rn := strconv.Itoa(idx + 2)
		vals := []string{strconv.FormatInt(it.ID, 10), it.Platform, it.Nickname, it.AccountLevel, it.Homepage, it.ExternalID, it.AssignedSupplier, it.Note}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-high-value.xlsx"`)
	_ = wb.Write(w)
}

func (s *Server) handleListQuarkHVEvents(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	events, err := s.store.ListQuarkHighValueEvents(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询流转记录失败")
		return
	}
	writeOK(w, events)
}

func (s *Server) handleDeleteQuarkHV(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteQuarkHighValue(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleListQuarkBatches(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	list, err := s.store.ListQuarkBatchesScoped(orgScope, kind)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取批次记录失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleDownloadQuarkBatchExceptionsXlsx(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_, actorOrgID, _, _, global := s.currentActor(r)
	b, err := s.store.GetQuarkBatch(id)
	if err != nil || b == nil {
		writeErr(w, http.StatusNotFound, "批次不存在")
		return
	}
	if !global && b.OrgID != actorOrgID {
		writeErr(w, http.StatusForbidden, "无权下载其他机构批次异常明细")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "批次异常明细"
	_ = wb.SetSheetName("Sheet1", sh)
	for i, h := range []string{"工作表", "行号", "平台", "原始链接", "拦截原因"} {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	for idx, ex := range b.Exceptions {
		rn := strconv.Itoa(idx + 2)
		vals := []string{ex.Sheet, strconv.Itoa(ex.RowNo), ex.Platform, ex.Homepage, ex.Reason}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="quark-batch-%d-exceptions.xlsx"`, id))
	_ = wb.Write(w)
}
