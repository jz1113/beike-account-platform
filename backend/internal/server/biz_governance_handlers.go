package server

import (
	"fmt"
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
	u := getCurrentUser(r)
	if u == nil || !u.HasProject(bizLine) {
		return bizLine, 0, 0, "", "", false, false, "", false
	}
	role, actorID, orgID, orgName = u.Role, u.ID, u.OrgID, u.OrgName
	actorName = firstNonEmptyStr(u.Nickname, u.Username)
	isAdmin, isSupplier = u.Role == "admin", u.IsExternalSupplier()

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
	s.store.RecordBizLog(bizLine, id, name, actorID, actorName, "删除合作供应商", name, "清理无业务数据合作供应商")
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
		if err != nil || orgObj == nil || !orgObj.HasProject(bizLine) {
			writeErr(w, http.StatusBadRequest, "请选择已签约当前业务的合作供应商机构")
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
	s.enrichUsersQuota(r.Context(), list)
	writeOK(w, list)
}

func (s *Server) handleSaveBizSupplierUser(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, actorOrgID, _, _, isAdmin, isSupplier, _, _ := s.bizGovActor(r)
	actorUser, _ := s.store.GetUserByID(actorID)
	req, err := decodeUserMutationRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	req.DeptCode = "supplier"
	if isSupplier {
		req.OrgID = actorOrgID
		if id > 0 {
			existing, err := s.store.GetUserByID(id)
			if err != nil || existing == nil || existing.OrgID != actorOrgID || !existing.HasProject(bizLine) {
				writeErr(w, http.StatusForbidden, "无权修改其他供应商成员")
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
			keptScopes := model.NormalizeSupplierProjects(existing.ProjectScopes, existing.BizLine)
			if len(keptScopes) == 0 {
				keptScopes = []string{bizLine}
			}
			req.AllowedProjects = keptScopes
			req.ProjectScopes = strings.Join(keptScopes, ",")
			req.BizLine = keptScopes[0]
		} else {
			if req.Role != "biz_auditor" {
				req.Role = "biz_uploader"
			}
			req.AllowedProjects = []string{bizLine}
			req.ProjectScopes = bizLine
			req.BizLine = bizLine
		}
	} else {
		orgObj, err := s.store.GetOrgByID(req.OrgID)
		if err != nil || orgObj == nil || !orgObj.HasProject(bizLine) || req.OrgID <= 1 {
			writeErr(w, http.StatusBadRequest, "必须绑定已签约当前业务的合作供应商机构")
			return
		}
		var existing *model.User
		if id > 0 {
			ex, eErr := s.store.GetUserByID(id)
			if eErr != nil || ex == nil || !ex.IsExternalSupplier() {
				writeErr(w, http.StatusForbidden, "无权通过供应商成员接口修改平台超管或内部员工账号")
				return
			}
			if !isAdmin && !ex.HasProject(bizLine) {
				writeErr(w, http.StatusForbidden, "无权修改其他业务部供应商成员")
				return
			}
			existing = ex
		}
		if req.Role != "biz_lead" && req.Role != "biz_auditor" && req.Role != "biz_uploader" {
			req.Role = "biz_uploader"
		}
		if len(req.AllowedProjects) > 0 && strings.TrimSpace(req.ProjectScopes) == "" {
			req.ProjectScopes = strings.Join(req.AllowedProjects, ",")
		}
		requested := model.NormalizeSupplierProjects(req.ProjectScopes, bizLine)
		validProjs := make([]string, 0, len(requested))
		for _, p := range requested {
			if !orgObj.HasProject(p) {
				continue
			}
			if !isAdmin && (actorUser == nil || !actorUser.HasProject(p)) {
				continue
			}
			validProjs = append(validProjs, p)
		}
		if existing != nil && !isAdmin {
			for _, p := range existing.AllowedProjects {
				if (actorUser == nil || !actorUser.HasProject(p)) && orgObj.HasProject(p) {
					validProjs = append(validProjs, p)
				}
			}
			validProjs = model.NormalizeSupplierProjects(strings.Join(validProjs, ","), "")
		}
		if len(validProjs) == 0 {
			validProjs = []string{bizLine}
		}
		req.AllowedProjects = validProjs
		req.ProjectScopes = strings.Join(validProjs, ",")
		if len(validProjs) == 1 && validProjs[0] == "quark_account" {
			req.BizLine = "quark_supplier"
		} else {
			req.BizLine = validProjs[0]
		}
	}
	if req.GroupID > 0 {
		ok, gErr := s.store.ValidateGroupForOrg(req.GroupID, req.OrgID)
		if gErr != nil || !ok {
			writeErr(w, http.StatusBadRequest, "所选二级作业小组不属于目标供应商机构")
			return
		}
	}
	if strings.TrimSpace(req.Department) == "" {
		req.Department = ""
	}

	var previous *model.User
	if id > 0 {
		previous, _ = s.store.GetUserByID(id)
	}
	if !isAdmin && (req.Role == "biz_lead" && (previous == nil || previous.Role != "biz_lead" || previous.OrgID != req.OrgID)) {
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
		writeErr(w, http.StatusBadRequest, "账号名称必填且初始密码不少于 6 位")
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

func (s *Server) handleResetBizSupplierUserPassword(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, actorOrgID, _, _, _, isSupplier, _, _ := s.bizGovActor(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.NewPassword) < 6 {
		writeErr(w, http.StatusBadRequest, "新密码长度至少 6 位")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || !target.IsExternalSupplier() || !target.HasProject(bizLine) {
		writeErr(w, http.StatusForbidden, "无权重置该账号密码")
		return
	}
	if isSupplier && (target.OrgID != actorOrgID || (target.Role == "biz_lead" && target.ID != actorID)) {
		writeErr(w, http.StatusForbidden, "无权重置其他机构或同级管理员密码")
		return
	}
	if err := s.store.UpdateUserPassword(id, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	s.limiter.clearUsername(target.Username)
	s.auditSupplierMember(r, getCurrentUser(r), target, nil, "重置供应商密码")
	writeOK(w, nil)
}

func (s *Server) handleDeleteBizSupplierUser(w http.ResponseWriter, r *http.Request) {
	bizLine, actorID, actorOrgID, _, _, isAdmin, isSupplier, _, _ := s.bizGovActor(r)
	actorUser, _ := s.store.GetUserByID(actorID)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == actorID {
		writeErr(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || !target.IsExternalSupplier() || !target.HasProject(bizLine) {
		writeErr(w, http.StatusForbidden, "无权删除该账号")
		return
	}
	if isSupplier && (target.OrgID != actorOrgID || target.Role == "biz_lead") {
		writeErr(w, http.StatusForbidden, "无权删除其他机构或同级管理员账号")
		return
	}
	if !isAdmin && !isSupplier {
		for _, p := range target.AllowedProjects {
			if actorUser == nil || !actorUser.HasProject(p) {
				writeErr(w, http.StatusForbidden, "该成员同时服务其他业务部门，仅平台超管可删除")
				return
			}
		}
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditSupplierMember(r, getCurrentUser(r), target, nil, "删除供应商成员")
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

// ==================== 7. 统一治理接口（支持一机构多业务子项目签约与授权） ====================

func (s *Server) resolveGovernanceActor(r *http.Request) (*model.User, bool, bool) {
	u := getCurrentUser(r)
	return u, u != nil && u.Role == "admin", u.IsExternalSupplier()

}

func (s *Server) handleSaveGovernanceOrg(w http.ResponseWriter, r *http.Request) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil || isSupplier || (!isAdmin && actor.Role != "biz_lead" && actor.Role != "biz_auditor") {
		writeErr(w, http.StatusForbidden, "仅内部主管、审核运营或超管可维护合作供应商机构")
		return
	}
	var req model.QuarkOrg
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		req.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	req.Kind = "SUPPLIER"
	if len(req.AllowedProjects) > 0 && strings.TrimSpace(req.ProjectScopes) == "" {
		req.ProjectScopes = strings.Join(req.AllowedProjects, ",")
	}
	requested := model.NormalizeSupplierProjects(req.ProjectScopes, req.BizLine)

	if !isAdmin {
		allowedSet := map[string]bool{}
		for _, p := range actor.AllowedProjects {
			allowedSet[p] = true
		}
		filtered := make([]string, 0, len(requested))
		for _, p := range requested {
			if allowedSet[p] {
				filtered = append(filtered, p)
			}
		}
		if len(filtered) == 0 {
			writeErr(w, http.StatusForbidden, "请至少勾选一个您有管理权限的业务子项目")
			return
		}
		if req.ID > 0 {
			existing, err := s.store.GetOrgByID(req.ID)
			if err != nil || existing == nil {
				writeErr(w, http.StatusBadRequest, "目标合作机构不存在")
				return
			}
			hasOverlap := false
			for _, p := range existing.AllowedProjects {
				if allowedSet[p] {
					hasOverlap = true
				} else {
					// 保留其他业务部对该机构已签约的子项目，防止越权覆盖
					filtered = append(filtered, p)
				}
			}
			if !hasOverlap {
				writeErr(w, http.StatusForbidden, "无权维护其他业务部的合作机构")
				return
			}
		}
		requested = model.NormalizeSupplierProjects(strings.Join(filtered, ","), "")
	}

	req.AllowedProjects = requested
	req.ProjectScopes = strings.Join(requested, ",")
	if len(requested) > 0 {
		req.BizLine = requested[0]
	}

	var prior *model.QuarkOrg
	if req.ID > 0 {
		prior, _ = s.store.GetOrgByID(req.ID)
	}
	id, err := s.store.SaveGovernanceOrg(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	action := "创建合作供应商"
	if req.ID > 0 {
		action = "编辑合作供应商"
	}
	if prior != nil && prior.Active != req.Active {
		action = "变更合作供应商状态"
	}
	projects := req.ProjectScopes
	if prior != nil {
		projects = prior.ProjectScopes + "," + projects
	}
	for _, project := range supplierAuditProjects(r, actor, model.NormalizeSupplierProjects(projects, req.BizLine), req.BizLine) {
		s.store.RecordBizLog(project, id, req.Name, actor.ID, actor.Nickname, action, req.Name, fmt.Sprintf("启用=%t · 签约项目=%s", req.Active, req.ProjectScopes))
	}
	writeOK(w, map[string]int64{"id": id})
}

func (s *Server) handleDeleteGovernanceOrg(w http.ResponseWriter, r *http.Request) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil || isSupplier || (!isAdmin && actor.Role != "biz_lead" && actor.Role != "biz_auditor") {
		writeErr(w, http.StatusForbidden, "无权删除合作供应商机构")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, err := s.store.GetOrgByID(id)
	if err != nil || existing == nil {
		writeErr(w, http.StatusBadRequest, "待删除的合作机构不存在")
		return
	}
	if !isAdmin {
		for _, p := range existing.AllowedProjects {
			if !actor.HasProject(p) {
				writeErr(w, http.StatusForbidden, "该机构同时服务其他业务部门，仅平台超管可删除")
				return
			}
		}
	}
	if err := s.store.DeleteGovernanceOrg(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, project := range supplierAuditProjects(r, actor, existing.AllowedProjects, existing.BizLine) {
		s.store.RecordBizLog(project, id, existing.Name, actor.ID, actor.Nickname, "删除合作供应商", existing.Name, "清理无业务数据合作供应商")
	}
	writeOK(w, nil)
}

func (s *Server) handleSaveGovernanceSupplierUser(w http.ResponseWriter, r *http.Request) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	if isSupplier && (actor.Role != "biz_lead" || actor.OrgID <= 1) {
		writeErr(w, http.StatusForbidden, "仅供应商机构管理员可维护本机构成员")
		return
	}
	if !isSupplier && !isAdmin && actor.Role != "biz_lead" && actor.Role != "biz_auditor" {
		writeErr(w, http.StatusForbidden, "当前岗位无供应商成员管理权限")
		return
	}

	req, err := decodeUserMutationRequest(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	if isSupplier {
		req.OrgID = actor.OrgID
	}
	if req.OrgID <= 1 {
		writeErr(w, http.StatusBadRequest, "请选择一个合作供应商机构")
		return
	}
	orgObj, err := s.store.GetOrgByID(req.OrgID)
	if err != nil || orgObj == nil || orgObj.Kind != "SUPPLIER" {
		writeErr(w, http.StatusBadRequest, "目标合作供应商机构不存在")
		return
	}

	if len(req.AllowedProjects) > 0 && strings.TrimSpace(req.ProjectScopes) == "" {
		req.ProjectScopes = strings.Join(req.AllowedProjects, ",")
	}
	requested := model.NormalizeSupplierProjects(req.ProjectScopes, req.BizLine)
	validProjs := make([]string, 0, len(requested))
	for _, p := range requested {
		if !orgObj.HasProject(p) {
			continue
		}
		if !isAdmin && !actor.HasProject(p) {
			continue
		}
		validProjs = append(validProjs, p)
	}
	if len(validProjs) == 0 {
		writeErr(w, http.StatusBadRequest, "所选授权子项目超出所属机构签约范围或当前操作权限")
		return
	}

	if isSupplier {
		if id > 0 {
			existing, eErr := s.store.GetUserByID(id)
			if eErr != nil || existing == nil || existing.OrgID != actor.OrgID {
				writeErr(w, http.StatusForbidden, "无权修改其他机构成员")
				return
			}
			if id == actor.ID && req.Status == 0 {
				writeErr(w, http.StatusBadRequest, "不能停用自身账号")
				return
			}
			if existing.Role == "biz_lead" && id != actor.ID {
				writeErr(w, http.StatusForbidden, "无权修改同级管理员账号")
				return
			}
			if id == actor.ID {
				req.Role = existing.Role
			} else if req.Role != "biz_auditor" {
				req.Role = "biz_uploader"
			}
		} else if req.Role != "biz_auditor" {
			req.Role = "biz_uploader"
		}
	} else {
		if req.Role != "biz_lead" && req.Role != "biz_auditor" && req.Role != "biz_uploader" {
			req.Role = "biz_uploader"
		}
		if id > 0 {
			existing, eErr := s.store.GetUserByID(id)
			if eErr != nil || existing == nil || !existing.IsExternalSupplier() {
				writeErr(w, http.StatusForbidden, "无权通过供应商成员接口修改平台超管或内部员工账号")
				return
			}
			if !isAdmin {
				// 内部部门管理员编辑跨业务成员时，保留该成员原本属于其他部门的子项目权限
				for _, p := range existing.AllowedProjects {
					if !actor.HasProject(p) && orgObj.HasProject(p) {
						validProjs = append(validProjs, p)
					}
				}
				validProjs = model.NormalizeSupplierProjects(strings.Join(validProjs, ","), "")
			}
		}
	}

	if req.GroupID > 0 {
		ok, gErr := s.store.ValidateGroupForOrg(req.GroupID, req.OrgID)
		if gErr != nil || !ok {
			writeErr(w, http.StatusBadRequest, "所选二级作业小组不属于目标供应商机构")
			return
		}
	}

	req.DeptCode = "supplier"
	req.AllowedProjects = validProjs
	req.ProjectScopes = strings.Join(validProjs, ",")
	if len(validProjs) == 1 && validProjs[0] == "quark_account" {
		req.BizLine = "quark_supplier"
	} else {
		req.BizLine = validProjs[0]
	}

	var previous *model.User
	if id > 0 {
		previous, _ = s.store.GetUserByID(id)
	}
	if !isAdmin && (req.Role == "biz_lead" && (previous == nil || previous.Role != "biz_lead" || previous.OrgID != req.OrgID)) {
		writeErr(w, http.StatusForbidden, "仅平台超管可以任命供应商机构管理员")
		return
	}

	if id > 0 {
		updated, uErr := s.store.AdminUpdateUser(id, req.User)
		if uErr != nil {
			writeErr(w, http.StatusBadRequest, uErr.Error())
			return
		}
		s.auditSupplierMember(r, actor, updated, previous, "编辑供应商成员")
		finalUser, ok := s.applyQuotaOnUserSave(w, r, actor, updated, req.Quota, false)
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
		writeErr(w, http.StatusBadRequest, "登录账号必填且初始密码不少于 6 位")
		return
	}
	created, cErr := s.store.CreateUser(req.User, req.Password)
	if cErr != nil {
		if store.IsUniqueViolation(cErr) {
			writeErr(w, http.StatusBadRequest, "该登录账号已存在")
			return
		}
		writeErr(w, http.StatusBadRequest, cErr.Error())
		return
	}
	s.auditSupplierMember(r, actor, created, nil, "创建供应商成员")
	finalUser, ok := s.applyQuotaOnUserSave(w, r, actor, created, req.Quota, true)
	if !ok {
		return
	}
	writeOK(w, finalUser)
}

func (s *Server) handleResetGovernanceSupplierPassword(w http.ResponseWriter, r *http.Request) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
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
	if isSupplier {
		if actor.Role != "biz_lead" || target.OrgID != actor.OrgID || (target.Role == "biz_lead" && target.ID != actor.ID) {
			writeErr(w, http.StatusForbidden, "无权重置其他机构或同级管理员密码")
			return
		}
	} else if !isAdmin {
		if actor.Role != "biz_lead" && actor.Role != "biz_auditor" {
			writeErr(w, http.StatusForbidden, "当前岗位无权重置密码")
			return
		}
		hasOverlap := false
		for _, p := range target.AllowedProjects {
			if actor.HasProject(p) {
				hasOverlap = true
				break
			}
		}
		if !hasOverlap {
			writeErr(w, http.StatusForbidden, "无权跨业务重置其他部门供应商密码")
			return
		}
	}
	if err := s.store.UpdateUserPassword(id, req.NewPassword); err != nil {
		writeErr(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	s.limiter.clearUsername(target.Username)
	s.auditSupplierMember(r, actor, target, nil, "重置供应商密码")
	writeOK(w, nil)
}

func (s *Server) handleDeleteGovernanceSupplierUser(w http.ResponseWriter, r *http.Request) {
	actor, isAdmin, isSupplier := s.resolveGovernanceActor(r)
	if actor == nil {
		writeErr(w, http.StatusUnauthorized, "未登录")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == actor.ID {
		writeErr(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	target, err := s.store.GetUserByID(id)
	if err != nil || target == nil || !target.IsExternalSupplier() {
		writeErr(w, http.StatusForbidden, "无权删除该账号")
		return
	}
	if isSupplier {
		if actor.Role != "biz_lead" || target.OrgID != actor.OrgID || target.Role == "biz_lead" {
			writeErr(w, http.StatusForbidden, "无权删除其他机构或同级管理员账号")
			return
		}
	} else if !isAdmin {
		if actor.Role != "biz_lead" && actor.Role != "biz_auditor" {
			writeErr(w, http.StatusForbidden, "当前岗位无权删除供应商成员")
			return
		}
		for _, p := range target.AllowedProjects {
			if !actor.HasProject(p) {
				writeErr(w, http.StatusForbidden, "该成员同时授权了其他业务，仅平台超管可删除")
				return
			}
		}
	}
	if err := s.store.DeleteUser(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditSupplierMember(r, actor, target, nil, "删除供应商成员")
	writeOK(w, nil)
}

func (s *Server) auditSupplierMember(r *http.Request, actor, target, previous *model.User, action string) {
	if actor == nil || target == nil {
		return
	}
	detail := fmt.Sprintf("角色=%s · 项目=%s · 状态=%d", target.Role, target.ProjectScopes, target.Status)
	if previous != nil && (previous.Role != target.Role || previous.ProjectScopes != target.ProjectScopes || previous.OrgID != target.OrgID) {
		action = "变更供应商成员权限"
		detail = fmt.Sprintf("原角色=%s · 原项目=%s · 原机构=%d · %s", previous.Role, previous.ProjectScopes, previous.OrgID, detail)
	}
	projects := target.AllowedProjects
	if previous != nil {
		projects = model.NormalizeSupplierProjects(previous.ProjectScopes+","+target.ProjectScopes, target.BizLine)
	}
	for _, project := range supplierAuditProjects(r, actor, projects, target.BizLine) {
		s.store.RecordBizLog(project, target.OrgID, target.OrgName, actor.ID, actor.Nickname, action, target.Nickname, detail)
	}
}
