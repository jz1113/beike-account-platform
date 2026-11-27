package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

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
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	} else if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
		orgScope = qOrg
	}
	sum, err := s.store.GetQuarkSummaryScoped(orgScope)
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

// 支持单条登记同时上传真实私信截图文件（multipart/form-data 或 JSON）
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

		if file, hdr, fErr := r.FormFile("screenshot"); fErr == nil {
			defer file.Close()
			raw, _ := io.ReadAll(io.LimitReader(file, 12<<20))
			if len(raw) > 0 {
				sum := sha256.Sum256(raw)
				ext := strings.ToLower(filepath.Ext(hdr.Filename))
				if ext == "" {
					ext = ".png"
				}
				fname := fmt.Sprintf("shot-%d-%s%s", time.Now().UnixMilli(), hex.EncodeToString(sum[:6]), ext)
				dest := filepath.Join(s.store.DataDir(), "quark", fname)
				if os.WriteFile(dest, raw, 0o644) == nil {
					item.ScreenshotURL = "/api/quark/screenshots/" + fname
				}
			}
		}
	} else {
		if err := decodeJSON(r, &item); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
	}

	if !global && actorOrgID > 0 {
		item.OrgID = actorOrgID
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

func (s *Server) handleServeQuarkScreenshot(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	if name == "" || name == "." || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.store.DataDir(), "quark", name)
	data, err := os.ReadFile(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(data)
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
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(data)
}

func (s *Server) handleQuarkCustomerTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("QUARK_CUSTOMER")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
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

func extractQuarkZipScreenshots(r *http.Request, dataDir string) map[string]string {
	urls := map[string]string{}
	zipFile, zipHdr, err := r.FormFile("images")
	if err != nil || zipHdr == nil {
		return urls
	}
	defer zipFile.Close()
	rawZip, err := io.ReadAll(io.LimitReader(zipFile, 64<<20))
	if err != nil || len(rawZip) == 0 {
		return urls
	}
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		return urls
	}
	destDir := filepath.Join(dataDir, "quark")
	_ = os.MkdirAll(destDir, 0o755)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.Contains(f.Name, "__MACOSX/") {
			continue
		}
		base := filepath.Base(f.Name)
		if base == "" || strings.HasPrefix(base, ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(base))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			continue
		}
		rc, oErr := f.Open()
		if oErr != nil {
			continue
		}
		imgBytes, rErr := io.ReadAll(io.LimitReader(rc, 12<<20))
		_ = rc.Close()
		if rErr != nil || len(imgBytes) == 0 {
			continue
		}
		sum := sha256.Sum256(imgBytes)
		fname := fmt.Sprintf("zip-%d-%s%s", time.Now().UnixMilli(), hex.EncodeToString(sum[:6]), ext)
		if os.WriteFile(filepath.Join(destDir, fname), imgBytes, 0o644) == nil {
			urlPath := "/api/quark/screenshots/" + fname
			lowerBase := strings.ToLower(strings.TrimSpace(base))
			stem := strings.TrimSuffix(lowerBase, ext)
			urls[lowerBase] = urlPath
			if stem != "" {
				urls[stem] = urlPath
			}
		}
	}
	return urls
}

func matchZipScreenshot(urls map[string]string, candidates ...string) string {
	if len(urls) == 0 {
		return ""
	}
	for _, c := range candidates {
		k := strings.ToLower(strings.TrimSpace(c))
		if k == "" {
			continue
		}
		if u, ok := urls[k]; ok {
			return u
		}
		stem := strings.TrimSuffix(k, strings.ToLower(filepath.Ext(k)))
		if stem != "" {
			if u, ok := urls[stem]; ok {
				return u
			}
		}
	}
	return ""
}

// 供应商 11 列（或已发布自定义列）Excel 批量授权登记上传（支持可选 .zip 私信截图压缩包）
func (s *Server) handleQuarkImportSupplier(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, actorName, global := s.currentActor(r)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传表单失败")
		return
	}
	orgID := actorOrgID
	if global {
		if qOrg, _ := strconv.ParseInt(r.FormValue("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	if orgID <= 0 {
		orgID = 1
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
	xl, err := excelize.OpenReader(file)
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

	zipShots := extractQuarkZipScreenshots(r, s.store.DataDir())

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
			"platform": -1, "enick": -1, "eid": -1, "homepage": -1, "level": -1, "shot": -1,
		}
		if pos, ok := s.store.MapRowByTemplate("QUARK_SUPPLIER", rows[0]); ok && len(pos) == 11 {
			keys := []string{"reporter", "submit", "qnick", "qid", "domain", "platform", "enick", "eid", "homepage", "level", "shot"}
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
				case strings.Contains(h, "截图"):
					colIdx["shot"] = i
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
			if prevRow, dup := seenHomepage[hp]; dup && hp != "" {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sheet, RowNo: rowNo, Homepage: hp, Reason: fmt.Sprintf("主页链接与本文件第 %d 行重复", prevRow),
				})
				continue
			}
			seenHomepage[hp] = rowNo

			shotVal := cellAt(row, colIdx["shot"])
			eidVal := cellAt(row, colIdx["eid"])
			if matchedShot := matchZipScreenshot(zipShots, shotVal, eidVal, qid, enick, qnick); matchedShot != "" {
				shotVal = matchedShot
			}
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
				ScreenshotURL:    shotVal,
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

// 官方客户授权表 12 列上传（支持 .xlsx 及 UTF-8 / GB18030 .csv，同步至官方授权库并覆盖已登记档案）
func (s *Server) handleQuarkImportCustomer(w http.ResponseWriter, r *http.Request) {
	_, _, _, actorName, _ := s.currentActor(r)
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请上传客户授权表 (.xlsx 或 .csv)")
		return
	}
	defer file.Close()
	rawBytes, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取文件失败")
		return
	}

	var allSheetRows []struct {
		sheet string
		rows  [][]string
	}
	if strings.HasSuffix(strings.ToLower(hdr.Filename), ".csv") {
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
			writeErr(w, http.StatusBadRequest, "解析 CSV 文件失败")
			return
		}
		allSheetRows = append(allSheetRows, struct {
			sheet string
			rows  [][]string
		}{sheet: "CSV", rows: rows})
	} else {
		xl, xlErr := excelize.OpenReader(bytes.NewReader(rawBytes))
		if xlErr != nil {
			writeErr(w, http.StatusBadRequest, "无法打开 Excel 工作簿")
			return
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
	}

	batch := model.QuarkBatchItem{
		OrgID:        1,
		Kind:         "CUSTOMER",
		Filename:     hdr.Filename,
		SupplierName: "官方授权表同步",
		OperatorName: actorName,
		Exceptions:   []model.QuarkBatchException{},
	}
	// 先建批次回执获取 batchID 供官方授权库记录关联
	batchID, _ := s.store.InsertQuarkBatch(batch)
	batch.ID = batchID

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

			item := model.QuarkAuthItem{
				Platform:         cellAt(row, colIdx["platform"]),
				QuarkNickname:    cellAt(row, colIdx["qnick"]),
				ExternalNickname: cellAt(row, colIdx["enick"]),
				Domain:           cellAt(row, colIdx["domain"]),
				Homepage:         hp,
				SubmitAuthAt:     cellAt(row, colIdx["submit"]),
				LinkedAt:         cellAt(row, colIdx["linked"]),
				CustomerLevel:    cellAt(row, colIdx["clevel"]),
				AuthDouyin:       cellAt(row, colIdx["dy"]),
				AuthXiaohongshu:  cellAt(row, colIdx["xhs"]),
				AuthDianping:     cellAt(row, colIdx["dp"]),
				AuthCtrip:        cellAt(row, colIdx["ctrip"]),
			}
			matched, syncErr := s.store.SyncCustomerRowToQuark(item, batchID, hdr.Filename, actorName)
			if syncErr != nil {
				batch.Rejected++
				batch.Exceptions = append(batch.Exceptions, model.QuarkBatchException{
					Sheet: sr.sheet, RowNo: rowNo, Platform: item.Platform, Homepage: hp, Reason: syncErr.Error(),
				})
				continue
			}
			if matched {
				batch.Matched++
			} else {
				batch.CreatedCount++
			}
		}
	}

	_ = s.store.UpdateQuarkBatch(batch)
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

func (s *Server) handleListQuarkLibrary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	list, total, err := s.store.ListQuarkLibraryPaged(
		strings.TrimSpace(q.Get("platform")),
		strings.TrimSpace(q.Get("linked")),
		strings.TrimSpace(q.Get("channelResult")),
		strings.TrimSpace(q.Get("keyword")),
		page,
		pageSize,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询夸克官方授权库失败")
		return
	}
	if page > 0 {
		writeOK(w, map[string]any{"items": list, "total": total})
		return
	}
	writeOK(w, list)
}

func (s *Server) handleExportQuarkLibraryXlsx(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.store.ListQuarkLibraryFiltered(
		strings.TrimSpace(q.Get("platform")),
		strings.TrimSpace(q.Get("linked")),
		strings.TrimSpace(q.Get("channelResult")),
		strings.TrimSpace(q.Get("keyword")),
	)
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
	list, err := s.store.ListQuarkHighValueScoped(orgScope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询高价值账号池失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleHighValueTemplate(w http.ResponseWriter, _ *http.Request) {
	data, fname, err := s.store.BuildTemplateWorkbookBytes("HIGH_VALUE")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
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
		rowNo    int
		nick, hp string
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
			writeErr(w, http.StatusBadRequest, "请上传高价值账号 .xlsx 文件")
			return
		}
		defer file.Close()
		filename = hdr.Filename
		xl, xErr := excelize.OpenReader(file)
		if xErr != nil {
			writeErr(w, http.StatusBadRequest, "无法读取 Excel 文件")
			return
		}
		defer xl.Close()
		for _, sh := range xl.GetSheetList() {
			rows, rErr := xl.GetRows(sh)
			if rErr != nil || len(rows) < 2 {
				continue
			}
			nickIdx, urlIdx := 0, 1
			if pos, ok := s.store.MapRowByTemplate("HIGH_VALUE", rows[0]); ok && len(pos) == 2 {
				nickIdx, urlIdx = pos[0], pos[1]
			}
			for i := 1; i < len(rows); i++ {
				entries = append(entries, rawEntry{
					rowNo: i + 1,
					nick:  cellAt(rows[i], nickIdx),
					hp:    cellAt(rows[i], urlIdx),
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
			nick, hp := "", ""
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
					hp = p
				} else if nick == "" {
					nick = p
				}
			}
			if hp == "" {
				if idxHttp := strings.Index(line, "http://"); idxHttp >= 0 {
					nick = strings.TrimSpace(line[:idxHttp])
					hp = strings.TrimSpace(line[idxHttp:])
				} else if idxHttps := strings.Index(line, "https://"); idxHttps >= 0 {
					nick = strings.TrimSpace(line[:idxHttps])
					hp = strings.TrimSpace(line[idxHttps:])
				} else {
					hp = line
				}
			}
			entries = append(entries, rawEntry{rowNo: idx + 1, nick: nick, hp: hp})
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

	var createdCnt, matchedCnt, rejected int
	exList := []model.QuarkBatchException{}
	now := time.Now().UnixMilli()
	var assignAt int64
	if assignedOrgID > 0 || assignedSupplier != "" {
		assignAt = now
	}

	for _, e := range entries {
		if e.hp == "" && e.nick == "" {
			continue
		}
		created, uErr := s.store.UpsertQuarkHighValue(model.QuarkHighValueItem{
			Nickname:         e.nick,
			Homepage:         e.hp,
			AssignedOrgID:    assignedOrgID,
			AssignedSupplier: assignedSupplier,
			AssignedAt:       assignAt,
			Note:             note,
		})
		if uErr != nil {
			rejected++
			exList = append(exList, model.QuarkBatchException{Sheet: "高价值导入", RowNo: e.rowNo, Homepage: e.hp, Reason: uErr.Error()})
			continue
		}
		if created {
			createdCnt++
		} else {
			matchedCnt++
		}
	}

	_, _ = s.store.InsertQuarkBatch(model.QuarkBatchItem{
		OrgID: 1, Kind: "HIGH_VALUE", Filename: filename, SupplierName: assignedSupplier,
		OperatorName: actorName, Total: createdCnt + matchedCnt + rejected,
		Matched: matchedCnt, CreatedCount: createdCnt, Rejected: rejected, Exceptions: exList,
	})
	_, _, _, _ = s.store.CalibrateQuarkHighValue()

	writeOK(w, map[string]any{"imported": createdCnt + matchedCnt, "created": createdCnt, "updated": matchedCnt, "rejected": rejected})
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
	if err := s.store.AssignQuarkHighValueToOrg(req.IDs, req.OrgID, strings.TrimSpace(req.SupplierName), strings.TrimSpace(req.Note), actorName); err != nil {
		writeErr(w, http.StatusInternalServerError, "下发/收回操作失败")
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleExportQuarkHVXlsx(w http.ResponseWriter, r *http.Request) {
	_, actorOrgID, _, _, global := s.currentActor(r)
	orgScope := int64(0)
	if !global {
		orgScope = actorOrgID
	}
	list, err := s.store.ListQuarkHighValueScoped(orgScope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "导出失败")
		return
	}
	wb := excelize.NewFile()
	defer wb.Close()
	sh := "高价值账号池"
	_ = wb.SetSheetName("Sheet1", sh)
	headers := []string{"ID", "平台", "达人昵称", "规范主页链接", "外站ID", "定向分配供应商", "备注"}
	for i, h := range headers {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = wb.SetCellStr(sh, col+"1", h)
	}
	for idx, it := range list {
		rn := strconv.Itoa(idx + 2)
		vals := []string{strconv.FormatInt(it.ID, 10), it.Platform, it.Nickname, it.Homepage, it.ExternalID, it.AssignedSupplier, it.Note}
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
	_ = s.store.DeleteQuarkHighValue(id)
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
