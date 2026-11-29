package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
)

// 工单批量派发上限，防止一次性超大批量写入。
const maxWorkOrderBatchSize = 200

// isWorkOrderBizLine 判断业务线是否支持派发创作工单（京东图文/视频、美团小说）。
func isWorkOrderBizLine(bizLine string) bool {
	switch bizLine {
	case "jd_graphic", "jd_video", "meituan_novel":
		return true
	}
	return false
}

// handleListBizWorkOrders GET /api/biz/work-orders
// 内部账号按其授权业务线查看（可用 orgId 过滤）；外部供应商仅可查看本机构工单。
func (s *Server) handleListBizWorkOrders(w http.ResponseWriter, r *http.Request) {
	u := getCurrentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	q := r.URL.Query()
	bizLine := strings.TrimSpace(q.Get("bizLine"))
	if bizLine != "" {
		if !isWorkOrderBizLine(bizLine) {
			writeErr(w, http.StatusBadRequest, "不支持的工单业务线")
			return
		}
		if u.Role != "admin" && !u.HasProject(bizLine) {
			writeErr(w, http.StatusForbidden, "无权查看其他业务线的工单")
			return
		}
	}
	var orgID int64
	if u.IsExternalSupplier() {
		orgID = u.OrgID
	} else if v, _ := strconv.ParseInt(strings.TrimSpace(q.Get("orgId")), 10, 64); v > 0 {
		orgID = v
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
	list, err := s.store.ListBizWorkOrders(bizLine, orgID, strings.TrimSpace(q.Get("status")), strings.TrimSpace(q.Get("keyword")), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询工单列表失败")
		return
	}
	if bizLine == "" && u.Role != "admin" {
		visible := make([]model.BizWorkOrder, 0, len(list))
		for _, o := range list {
			if u.HasProject(o.BizLine) {
				visible = append(visible, o)
			}
		}
		list = visible
	}
	writeOK(w, list)
}

type workOrderBatchItem struct {
	Title       string `json:"title"`
	BookID      string `json:"bookId"`
	BookTitle   string `json:"bookTitle"`
	SkuID       string `json:"skuId"`
	ProductName string `json:"productName"`
	ProductURL  string `json:"productUrl"`
	Category    string `json:"category"`
	DurationSec int    `json:"durationSec"`
	AspectRatio string `json:"aspectRatio"`
}

type workOrderBatchRequest struct {
	BizLine        string               `json:"bizLine"`
	OrgID          int64                `json:"orgId"`
	AssigneeUserID int64                `json:"assigneeUserId"`
	IdempotencyKey string               `json:"idempotencyKey"`
	Items          []workOrderBatchItem `json:"items"`
}

// handleBatchCreateWorkOrders POST /api/biz/work-orders/batch
// 仅平台超管，或拥有对应业务线授权的内部 biz_lead / biz_auditor 可派单；单次最多 200 条。
func (s *Server) handleBatchCreateWorkOrders(w http.ResponseWriter, r *http.Request) {
	u := getCurrentUser(r)
	if u == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req workOrderBatchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	bizLine := strings.TrimSpace(req.BizLine)
	if !isWorkOrderBizLine(bizLine) {
		writeErr(w, http.StatusBadRequest, "不支持的工单业务线")
		return
	}
	if u.Role != "admin" {
		if u.IsExternalSupplier() || (u.Role != "biz_lead" && u.Role != "biz_auditor") || !u.HasProject(bizLine) {
			writeErr(w, http.StatusForbidden, "仅平台管理员或本业务线内部主管/审核可批量派发工单")
			return
		}
	}
	if len(req.Items) == 0 {
		writeErr(w, http.StatusBadRequest, "请至少填写一条工单")
		return
	}
	if len(req.Items) > maxWorkOrderBatchSize {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("单次最多派发 %d 条工单，请分批提交", maxWorkOrderBatchSize))
		return
	}
	batchKey := strings.TrimSpace(req.IdempotencyKey)
	if utf8.RuneCountInString(batchKey) > 100 {
		writeErr(w, http.StatusBadRequest, "幂等键过长")
		return
	}

	// 派发目标：机构（可选）与指派人（可选）
	var orgID int64
	orgName := ""
	if req.OrgID > 1 {
		org, err := s.store.GetOrgByID(req.OrgID)
		if err != nil || org == nil || !org.Active {
			writeErr(w, http.StatusBadRequest, "派发目标机构不存在或已停用")
			return
		}
		if !org.HasProject(bizLine) {
			writeErr(w, http.StatusBadRequest, "该机构未签约目标业务线，无法派发")
			return
		}
		orgID, orgName = org.ID, org.Name
	}
	if req.AssigneeUserID > 0 {
		assignee, err := s.store.GetUserByID(req.AssigneeUserID)
		if err != nil || assignee == nil || assignee.Status != 1 || assignee.Role == "c_user" {
			writeErr(w, http.StatusBadRequest, "指派人不存在或已停用")
			return
		}
		if assignee.Role != "admin" && !assignee.HasProject(bizLine) {
			writeErr(w, http.StatusBadRequest, "指派人无该业务线权限")
			return
		}
		if assignee.IsExternalSupplier() {
			if orgID == 0 {
				orgID, orgName = assignee.OrgID, assignee.OrgName
			} else if assignee.OrgID != orgID {
				writeErr(w, http.StatusBadRequest, "指派人不属于所选供应商机构")
				return
			}
		}
	}

	orders := make([]model.BizWorkOrder, 0, len(req.Items))
	for idx, it := range req.Items {
		row := idx + 1
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = strings.TrimSpace(it.ProductName)
		}
		if title == "" {
			title = strings.TrimSpace(it.BookTitle)
		}
		if title == "" {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单缺少标题", row))
			return
		}
		if utf8.RuneCountInString(title) > 200 {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单标题超过 200 字", row))
			return
		}
		bookID := strings.TrimSpace(it.BookID)
		bookTitle := strings.TrimSpace(it.BookTitle)
		skuID := strings.TrimSpace(it.SkuID)
		switch bizLine {
		case "meituan_novel":
			if bookID == "" && bookTitle == "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单需指定小说书目", row))
				return
			}
			if bookID != "" {
				bk, err := s.store.GetBook(bookID)
				if err != nil || bk == nil {
					writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单的书籍 %s 不存在", row, bookID))
					return
				}
				if orgID > 1 && bk.OrgID != orgID {
					writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单的书籍不属于所选供应商机构", row))
					return
				}
				if bookTitle == "" {
					bookTitle = bk.BookName
				}
			}
		default:
			if skuID == "" {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("第 %d 条工单缺少商品 SKU", row))
				return
			}
		}
		durationSec := it.DurationSec
		if durationSec < 0 {
			durationSec = 0
		}
		key := ""
		if batchKey != "" {
			key = fmt.Sprintf("%s#%d", batchKey, row)
		}
		orders = append(orders, model.BizWorkOrder{
			BizLine:        bizLine,
			OrgID:          orgID,
			OrgName:        orgName,
			AssigneeUserID: req.AssigneeUserID,
			Title:          title,
			BookID:         bookID,
			BookTitle:      bookTitle,
			SkuID:          skuID,
			ProductName:    strings.TrimSpace(it.ProductName),
			ProductURL:     strings.TrimSpace(it.ProductURL),
			Category:       strings.TrimSpace(it.Category),
			DurationSec:    durationSec,
			AspectRatio:    strings.TrimSpace(it.AspectRatio),
			IdempotencyKey: key,
			CreatedBy:      u.Nickname,
		})
	}

	created, err := s.store.CreateBizWorkOrdersBatch(orders)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target := "本业务线内部创作"
	if orgName != "" {
		target = "供应商机构「" + orgName + "」"
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, u.ID, u.Nickname, "批量派发工单", fmt.Sprintf("%d 条工单", len(created)), "派发对象="+target)
	writeOK(w, map[string]any{"created": len(created), "items": created})
}
