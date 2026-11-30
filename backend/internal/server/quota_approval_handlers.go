package server

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func (s *Server) handleSetOrgAiBudget(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Points *float64 `json:"aiBudgetPoints"`
		Note   string   `json:"note"`
	}
	if id <= 0 || decodeJSON(r, &req) != nil || req.Points == nil {
		writeErr(w, http.StatusBadRequest, "机构或预算参数无效")
		return
	}
	micros, err := validateQuotaPoints(*req.Points)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err = s.store.SetOrgAiBudget(id, micros, getCurrentUser(r), strings.TrimSpace(req.Note)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "供应商机构不存在")
		} else {
			writeErr(w, http.StatusInternalServerError, "更新机构预算失败")
		}
		return
	}
	org, err := s.store.GetOrgAiBudgetStats(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取机构预算失败")
		return
	}
	writeOK(w, org)
}

func (s *Server) handleListQuotaApprovals(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.ListQuotaApprovals(strings.TrimSpace(r.URL.Query().Get("status")))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取配额申请失败")
		return
	}
	writeOK(w, rows)
}

func (s *Server) handleReviewQuotaApproval(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		Action     string `json:"action"`
		ReviewNote string `json:"reviewNote"`
	}
	if id <= 0 || decodeJSON(r, &req) != nil || (req.Action != "approve" && req.Action != "reject") {
		writeErr(w, http.StatusBadRequest, "审批参数无效")
		return
	}
	target, err := s.store.ReviewQuotaApproval(id, getCurrentUser(r), req.Action == "approve", strings.TrimSpace(req.ReviewNote))
	if err != nil {
		if errors.Is(err, model.ErrQuarkCreativeStudioLocked) {
			writeErr(w, http.StatusForbidden, err.Error())
		} else if errors.Is(err, store.ErrQuotaConflict) || errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusConflict, store.ErrQuotaConflict.Error())
		} else {
			writeErr(w, http.StatusInternalServerError, "审批配额失败")
		}
		return
	}
	s.syncUserQuotaToYuntu(r.Context(), target)
	writeOK(w, nil)
}
