package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

func publicPoolStatusLabel(status string, assignedToMe bool) string {
	switch status {
	case "AVAILABLE":
		return "可申请"
	case "ALLOCATED":
		if assignedToMe {
			return "已分发给本机构"
		}
		return "已分发"
	case "OFFLINE":
		return "已下架"
	default:
		return status
	}
}

func publicPoolRequestStatusLabel(status string) string {
	switch status {
	case "PENDING":
		return "审核中"
	case "APPROVED":
		return "已通过"
	case "REJECTED":
		return "已拒绝"
	case "CANCELLED":
		return "已撤回"
	default:
		return ""
	}
}

func (s *Server) handleListQuarkPublicPool(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if ps, _ := strconv.Atoi(q.Get("pageSize")); ps > 0 {
		limit = ps
	}
	filter := store.QuarkPublicPoolFilter{
		Platform: q.Get("platform"),
		Status:   strings.TrimSpace(q.Get("status")),
		Level:    strings.TrimSpace(q.Get("level")),
		Keyword:  strings.TrimSpace(q.Get("keyword")),
		Page:     page,
		Limit:    limit,
	}
	res, err := s.store.ListQuarkPublicPool(filter, actorOrgID, global)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询公共账号池失败")
		return
	}
	writeOK(w, res)
}

func (s *Server) handleQuarkPublicPoolTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("PUBLIC_POOL")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成公共账号池导入模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func (s *Server) handleImportQuarkPublicPool(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传公共账号池 .xlsx 或 .csv 文件")
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".xlsx") && !strings.HasSuffix(strings.ToLower(hdr.Filename), ".csv") {
		writeErr(w, http.StatusBadRequest, "请上传公共账号池 .xlsx 或 .csv 文件")
		return
	}
	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	sheets, decErr := decodeCSVOrXlsxRows(hdr.Filename, rawBytes)
	if decErr != nil {
		writeErr(w, http.StatusBadRequest, decErr.Error())
		return
	}
	entries := make([]store.PublicPoolImportEntry, 0)
	preExceptions := make([]model.QuarkBatchException, 0)
	totalRows := 0
	for _, sr := range sheets {
		if len(sr.rows) < 2 {
			continue
		}
		pos, ok := s.store.MapRowByTemplate("PUBLIC_POOL", sr.rows[0])
		if !ok {
			writeErr(w, http.StatusBadRequest, "表头与公共账号池导入模板不匹配，请下载最新模板后重试")
			return
		}
		for i := 1; i < len(sr.rows); i++ {
			row := sr.rows[i]
			blank := true
			for _, c := range row {
				if strings.TrimSpace(c) != "" {
					blank = false
					break
				}
			}
			if blank {
				continue
			}
			totalRows++
			rowNo := i + 1
			val := func(fieldIdx int) string {
				if fieldIdx < 0 || fieldIdx >= len(pos) {
					return ""
				}
				return cellAt(row, pos[fieldIdx])
			}
			rawPlatform := val(1)
			homepage := val(4)
			externalID := val(6)
			platform := quarknorm.NormalizePlatform(rawPlatform)
			normPlatform, canonical, normID, normErr := "", "", "", error(nil)
			if homepage != "" {
				normPlatform, canonical, normID, normErr = quarknorm.NormalizeHomepage(homepage, true)
				if normErr == nil {
					if platform == "" {
						platform = normPlatform
					} else if platform != normPlatform {
						preExceptions = append(preExceptions, model.QuarkBatchException{
							Sheet: sr.sheet, RowNo: rowNo, Platform: platform, Homepage: homepage,
							Reason: "平台与主页链接不一致",
						})
						continue
					}
					if externalID == "" {
						externalID = normID
					}
				}
			}
			if homepage != "" && normErr != nil {
				preExceptions = append(preExceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: platform, Homepage: homepage,
					Reason: normErr.Error(),
				})
				continue
			}
			if platform == "" {
				preExceptions = append(preExceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: rawPlatform, Homepage: homepage,
					Reason: "缺少有效平台名称",
				})
				continue
			}
			if homepage == "" && externalID == "" {
				preExceptions = append(preExceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: platform, Homepage: homepage,
					Reason: "缺少主页链接或平台Id",
				})
				continue
			}
			urlKey := canonical
			if homepage == "" {
				urlKey = "id:" + strings.ToLower(externalID)
			}
			rawJSON := fmt.Sprintf(`{"source":"PUBLIC_POOL_IMPORT","sheet":%q,"rowNo":%d}`, sr.sheet, rowNo)
			entries = append(entries, store.PublicPoolImportEntry{
				RowNo: rowNo,
				Item: model.QuarkPublicPoolItem{
					SerialNo:            val(0),
					Platform:            platform,
					InvalidData:         val(2),
					Nickname:            val(3),
					Homepage:            homepage,
					URLKey:              urlKey,
					CrossPlatformDup:    val(5),
					ExternalID:          externalID,
					AccountLevel:        val(7),
					FollowersTotal:      val(8),
					WorksTotal:          val(9),
					AuditStatus:         val(10),
					DuplicateStatus:     val(11),
					SubmitTime:          val(12),
					UploadStatus:        val(13),
					MachineRejectReason: val(14),
					Note:                val(15),
				},
				RawJSON: rawJSON,
			})
		}
	}
	if totalRows == 0 {
		writeErr(w, http.StatusBadRequest, "文件中没有可导入的数据行")
		return
	}
	created, updated, rejected, exceptions, batchID, impErr := s.store.ImportQuarkPublicPoolBatch(
		entries, preExceptions, totalRows, hdr.Filename, actorName,
	)
	if impErr != nil {
		writeErr(w, http.StatusInternalServerError, "导入公共账号池失败："+impErr.Error())
		return
	}
	preview := exceptions
	if len(preview) > 20 {
		preview = preview[:20]
	}
	writeOK(w, map[string]any{
		"batchId":    batchID,
		"total":      totalRows,
		"created":    created,
		"updated":    updated,
		"rejected":   rejected,
		"exceptions": preview,
	})
}

func (s *Server) handleListQuarkPublicPoolBatches(w http.ResponseWriter, _ *http.Request) {
	list, err := s.store.ListQuarkBatchesScoped(0, "PUBLIC_POOL")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取公共账号池导入批次失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleExportQuarkPublicPoolXlsx(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	q := r.URL.Query()
	filter := store.QuarkPublicPoolFilter{
		Platform: q.Get("platform"),
		Status:   strings.TrimSpace(q.Get("status")),
		Level:    strings.TrimSpace(q.Get("level")),
		Keyword:  strings.TrimSpace(q.Get("keyword")),
	}
	items, err := s.store.ListQuarkPublicPoolForExport(filter, actorOrgID, global)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出公共账号池失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "公共账号池"
	_ = wb.SetSheetName("Sheet1", sh)
	var headers []string
	if global {
		headers = []string{
			"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "平台Id", "账号等级",
			"粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注",
			"分发状态", "获配机构", "最近审核备注", "下架备注", "更新时间",
		}
	} else {
		headers = []string{
			"平台", "账号昵称", "平台Id", "主页链接", "账号等级", "粉丝总数", "作品总数", "是否失效数据",
			"跨平台昵称重复", "重复状态", "备注", "分发状态", "本机构申请状态", "拒绝备注", "提交时间",
		}
	}
	hdrStyle, _ := wb.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E5EEF8"}, Pattern: 1},
	})
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
		_ = wb.SetCellStyle(sh, col+"1", col+"1", hdrStyle)
		_ = wb.SetColWidth(sh, col, col, 20)
	}
	_ = wb.SetPanes(sh, &excelize.Panes{Freeze: true, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	for idx, it := range items {
		rn := strconv.Itoa(idx + 2)
		var vals []string
		if global {
			vals = []string{
				it.SerialNo, it.Platform, it.InvalidData, it.Nickname, it.Homepage, it.CrossPlatformDup,
				it.ExternalID, it.AccountLevel, it.FollowersTotal, it.WorksTotal, it.AuditStatus,
				it.DuplicateStatus, it.SubmitTime, it.UploadStatus, it.MachineRejectReason, it.Note,
				publicPoolStatusLabel(it.DistributionStatus, false), it.AssignedSupplier, it.LastReviewNote,
				it.OffshelfNote, formatMillis(it.UpdatedAt),
			}
		} else {
			vals = []string{
				it.Platform, it.Nickname, it.ExternalID, it.Homepage, it.AccountLevel, it.FollowersTotal,
				it.WorksTotal, it.InvalidData, it.CrossPlatformDup, it.DuplicateStatus, it.Note,
				publicPoolStatusLabel(it.DistributionStatus, it.AssignedToMe),
				publicPoolRequestStatusLabel(it.MyRequestStatus), it.MyRequestReviewNote, it.SubmitTime,
			}
		}
		for i, v := range vals {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = wb.SetCellStr(sh, col+rn, v)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-public-pool.xlsx"`)
	_ = wb.Write(w)
}

func (s *Server) handleListQuarkPublicPoolRequests(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	}
	list, err := s.store.ListQuarkPublicPoolRequests(orgScope, status)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询公共账号池申请失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleCreateQuarkPublicPoolRequest(w http.ResponseWriter, r *http.Request) {
	userID, actorOrgID, _, actorName, global := s.currentActor(r)
	if global || actorOrgID <= 1 {
		writeErr(w, http.StatusForbidden, "仅合作供应商可申请分发公共账号")
		return
	}
	itemID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		RequestNote string `json:"requestNote"`
		Note        string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil && r.ContentLength > 0 {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	note := strings.TrimSpace(req.RequestNote)
	if note == "" {
		note = strings.TrimSpace(req.Note)
	}
	reqID, err := s.store.CreateQuarkPublicPoolRequest(itemID, actorOrgID, userID, "", actorName, note)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int64{"id": reqID})
}

func (s *Server) handleCancelQuarkPublicPoolRequest(w http.ResponseWriter, r *http.Request) {
	userID, actorOrgID, _, actorName, global := s.currentActor(r)
	if global || actorOrgID <= 1 {
		writeErr(w, http.StatusForbidden, "仅申请机构可撤回分发申请")
		return
	}
	reqID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.CancelQuarkPublicPoolRequest(reqID, actorOrgID, userID, actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleApproveQuarkPublicPoolRequest(w http.ResponseWriter, r *http.Request) {
	userID, _, _, actorName, _ := s.currentActor(r)
	reqID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	syncAction, prevOrgName, nextOrgName, err := s.store.ApproveQuarkPublicPoolRequest(reqID, userID, actorName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"syncAction":  syncAction,
		"prevOrgName": prevOrgName,
		"nextOrgName": nextOrgName,
	})
}

func (s *Server) handleRejectQuarkPublicPoolRequest(w http.ResponseWriter, r *http.Request) {
	userID, _, _, actorName, _ := s.currentActor(r)
	reqID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		ReviewNote string `json:"reviewNote"`
		Note       string `json:"note"`
		Offshelf   bool   `json:"offshelf"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	note := strings.TrimSpace(req.ReviewNote)
	if note == "" {
		note = strings.TrimSpace(req.Note)
	}
	if err := s.store.RejectQuarkPublicPoolRequest(reqID, userID, actorName, note, req.Offshelf); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleOffshelfQuarkPublicPoolItem(w http.ResponseWriter, r *http.Request) {
	userID, _, _, actorName, _ := s.currentActor(r)
	itemID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		OffshelfNote string `json:"offshelfNote"`
		Note         string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	note := strings.TrimSpace(req.OffshelfNote)
	if note == "" {
		note = strings.TrimSpace(req.Note)
	}
	if err := s.store.OffshelfQuarkPublicPoolItem(itemID, userID, actorName, note); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleRestoreQuarkPublicPoolItem(w http.ResponseWriter, r *http.Request) {
	userID, _, _, actorName, _ := s.currentActor(r)
	itemID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.RestoreQuarkPublicPoolItem(itemID, userID, actorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

func formatMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}
