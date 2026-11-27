package server

import (
	"net/http"
	"strconv"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// ==================== 通用子业务治理（供应商、小组、成员、日志、规则、看板） ====================

func (s *Server) bizGovActor(r *http.Request) (bizLine string, actorID, orgID int64, orgName, actorName string, isAdmin, isSupplier bool, role string, ok bool) {
	bizLine = strings.TrimSpace(r.PathValue("bizLine"))
	if !store.IsNonQuarkGovernanceBiz(bizLine) {
		return "", 0, 0, "", "", false, false, "", false
	}
	claims := getClaims(r)
	if claims == nil {
		return "", 0, 0, "", "", false, false, "", false
	}
	u, err := s.store.GetUserByID(claims.UserID)
	if err == nil && u != nil {
		role = u.Role
		actorID = u.ID
		actorName = u.Nickname
		orgID = u.OrgID
		orgName = u.OrgName
		isAdmin = u.Role == "admin"
		if !isAdmin && !u.HasProject(bizLine) {
			return bizLine, 0, 0, "", "", false, false, "", false
		}
	} else {
		role = claims.Role
		actorID = claims.UserID
		actorName = claims.Username
		orgID = claims.OrgID
		isAdmin = claims.Role == "admin"
		if !isAdmin && !claims.HasProject(bizLine) {
			return bizLine, 0, 0, "", "", false, false, "", false
		}
	}
	if actorName == "" {
		actorName = claims.Username
	}
	isSupplier = !isAdmin && orgID > 1
	return bizLine, actorID, orgID, orgName, actorName, isAdmin, isSupplier, role, true
}

func (s *Server) requireBizGov(writeInternalOnly bool, manageSuppliers bool) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			_, _, orgID, _, _, isAdmin, isSupplier, role, ok := s.bizGovActor(r)
			if !ok {
				writeErr(w, http.StatusForbidden, "无权访问其他业务线治理接口")
				return
			}
			if isAdmin {
				next(w, r)
				return
			}
			if writeInternalOnly {
				if isSupplier || (role != "biz_lead" && role != "biz_auditor") {
					writeErr(w, http.StatusForbidden, "仅本业务内部主管或审核运营可执行此操作")
					return
				}
			}
			if manageSuppliers {
				if isSupplier {
					if role != "biz_lead" || orgID <= 1 {
						writeErr(w, http.StatusForbidden, "仅供应商机构管理员可维护本机构小组与成员")
						return
					}
				} else if role != "biz_lead" && role != "biz_auditor" {
					writeErr(w, http.StatusForbidden, "当前岗位无供应商管理权限")
					return
				}
			}
			next(w, r)
		})
	}
}

// 1. 本业务合作供应商机构管理
func (s *Server) handleListBizSuppliers(w http.ResponseWriter, r *http.Request) {
	bizLine, _, orgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	scope := int64(0)
	if isSupplier {
		scope = orgID
	}
	list, err := s.store.ListBizSuppliers(bizLine, scope)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取合作供应商失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveBizSupplier(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, _, _, actorName, _, _, _, _ := s.bizGovActor(r)
	var o model.QuarkOrg
	if err := decodeJSON(r, &o); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		o.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	o.BizLine = bizLine
	o.Kind = "SUPPLIER"
	id, err := s.store.SaveBizSupplier(o)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	action := "新增合作供应商"
	if o.ID > 0 {
		action = "更新合作供应商"
	}
	s.store.RecordBizLog(bizLine, id, o.Name, actorID, actorName, action, o.Name, "维护本业务签约供应商机构")
	writeOK(w, map[string]int64{"id": id})
}

func (s *Server) handleDeleteBizSupplier(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, _, _, actorName, _, _, _, _ := s.bizGovActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, _ := s.store.GetOrgByID(id)
	if err := s.store.DeleteBizSupplier(id, bizLine); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := ""
	if existing != nil {
		name = existing.Name
	}
	s.store.RecordBizLog(bizLine, 0, "", actorID, actorName, "删除合作供应商", name, "清理无业务数据合作供应商")
	writeOK(w, nil)
}

// 2. 二级作业小组管理
func (s *Server) handleListBizGroups(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if isSupplier {
		qOrg = actorOrgID
	}
	list, err := s.store.ListBizGroups(bizLine, qOrg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取作业小组失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveBizGroup(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	var g model.QuarkGroup
	if err := decodeJSON(r, &g); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		g.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if isSupplier {
		g.OrgID = actorOrgID
		if g.ID > 0 {
			own, _ := s.store.ListBizGroups(bizLine, actorOrgID)
			found := false
			for _, it := range own {
				if it.ID == g.ID {
					found = true
					break
				}
			}
			if !found {
				writeErr(w, http.StatusForbidden, "无权修改其他机构的小组")
				return
			}
		}
	} else {
		orgObj, err := s.store.GetOrgByID(g.OrgID)
		if err != nil || orgObj == nil || orgObj.BizLine != bizLine {
			writeErr(w, http.StatusBadRequest, "请选择属于当前业务的合作供应商机构")
			return
		}
	}
	id, err := s.store.SaveQuarkGroup(g)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, map[string]int64{"id": id})
}

func (s *Server) handleDeleteBizGroup(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	scope := int64(0)
	if isSupplier {
		scope = actorOrgID
	}
	own, _ := s.store.ListBizGroups(bizLine, scope)
	found := false
	for _, it := range own {
		if it.ID == id {
			found = true
			break
		}
	}
	if !found {
		writeErr(w, http.StatusForbidden, "无权删除该作业小组")
		return
	}
	if err := s.store.DeleteQuarkGroup(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

// 3. 供应商账号管理（外部供应商子账号严格绑定本业务线）
func (s *Server) handleListBizSupplierUsers(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if isSupplier {
		qOrg = actorOrgID
	}
	list, err := s.store.ListBizSupplierUsers(bizLine, qOrg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询供应商成员失败")
		return
	}
	writeOK(w, list)
}

func (s *Server) handleSaveBizSupplierUser(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	var req struct {
		model.User
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	req.BizLine = bizLine
	if isSupplier {
		req.OrgID = actorOrgID
		if id > 0 {
			existing, err := s.store.GetUserByID(id)
			if err != nil || existing == nil || existing.OrgID != actorOrgID || existing.BizLine != bizLine {
				writeErr(w, http.StatusForbidden, "无权修改其他供应商成员")
				return
			}
			if id == actorID && req.Status == 0 {
				writeErr(w, http.StatusBadRequest, "不能停用自身账号")
				return
			}
			if id == actorID || existing.Role == "biz_lead" {
				req.Role = existing.Role
			} else {
				req.Role = "biz_uploader"
			}
		} else {
			req.Role = "biz_uploader"
		}
	} else {
		orgObj, err := s.store.GetOrgByID(req.OrgID)
		if err != nil || orgObj == nil || orgObj.BizLine != bizLine || req.OrgID <= 1 {
			writeErr(w, http.StatusBadRequest, "必须绑定本业务名下的合作供应商机构")
			return
		}
		if req.Role != "biz_lead" && req.Role != "biz_uploader" {
			req.Role = "biz_uploader"
		}
	}
	if strings.TrimSpace(req.Department) == "" {
		req.Department = ""
	}

	if id > 0 {
		updated, err := s.store.AdminUpdateUser(id, req.User)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeOK(w, updated)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	if req.Nickname == "" {
		req.Nickname = req.Username
	}
	if req.Username == "" || len(req.Password) < 6 {
		writeErr(w, http.StatusBadRequest, "账号名称必填且初始密码不少于 6 位")
		return
	}
	created, err := s.store.CreateUser(req.User, req.Password)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, created)
}

func (s *Server) handleResetBizSupplierUserPassword(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码长度至少 6 位")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || target.Role == "admin" || target.BizLine != bizLine || target.OrgID <= 1 {
		writeErr(w, http.StatusForbidden, "无权重置该账号密码")
		return
	}
	if isSupplier && target.OrgID != actorOrgID {
		writeErr(w, http.StatusForbidden, "无权重置其他供应商机构成员密码")
		return
	}
	if err := s.store.UpdateUserPassword(id, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	writeOK(w, nil)
}

func (s *Server) handleDeleteBizSupplierUser(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == actorID {
		writeErr(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || target.Role == "admin" || target.BizLine != bizLine || target.OrgID <= 1 {
		writeErr(w, http.StatusForbidden, "无权删除该账号")
		return
	}
	if isSupplier && target.OrgID != actorOrgID {
		writeErr(w, http.StatusForbidden, "无权删除其他供应商机构成员")
		return
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, nil)
}

// 4. 作业与审核日志
func (s *Server) handleListBizLogs(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	q := r.URL.Query()
	orgID, _ := strconv.ParseInt(q.Get("orgId"), 10, 64)
	if isSupplier {
		orgID = actorOrgID
	}
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	items, total, err := s.store.ListBizLogs(bizLine, orgID, strings.TrimSpace(q.Get("actionType")), strings.TrimSpace(q.Get("keyword")), page, pageSize)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取作业日志失败")
		return
	}
	writeOK(w, map[string]any{"items": items, "total": total})
}

// 5. 业务准入规则配置
func (s *Server) handleGetBizRules(w http.ResponseWriter, r *http.Request) {
	bizLine, _, _, _, _, _, _, _, _ := s.bizGovActor(r)
	cfg, err := s.store.GetBizRuleConfig(bizLine)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取业务规则失败")
		return
	}
	writeOK(w, cfg)
}

func (s *Server) handleSaveBizRules(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, _, _, actorName, _, _, _, _ := s.bizGovActor(r)
	var req model.BizRuleConfig
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	req.BizLine = bizLine
	req.UpdatedBy = actorName
	if err := s.store.SaveBizRuleConfig(req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.RecordBizLog(bizLine, 0, "", actorID, actorName, "更新业务规则", bizLine, "更新准入阈值与违禁词规则")
	saved, _ := s.store.GetBizRuleConfig(bizLine)
	writeOK(w, saved)
}

// 6. 业务深度看板统计
func (s *Server) handleGetBizDashboard(w http.ResponseWriter, r *http.Request) {
	bizLine, _, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	orgID, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64)
	if isSupplier {
		orgID = actorOrgID
	}
	data, err := s.store.GetBizDashboardAnalytics(bizLine, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "统计业务看板失败")
		return
	}
	writeOK(w, data)
}
