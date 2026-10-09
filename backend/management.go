package main

import (
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

func pathID(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }
func queryID(r *http.Request, key string) int64 {
	v, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return v
}
func records(r pgx.Rows) ([]map[string]any, error) {
	defer r.Close()
	out := []map[string]any{}
	for r.Next() {
		v, e := r.Values()
		if e != nil {
			return nil, e
		}
		m := map[string]any{}
		for i, f := range r.FieldDescriptions() {
			m[f.Name] = v[i]
		}
		out = append(out, m)
	}
	return out, r.Err()
}
func organizations(w http.ResponseWriter, r *http.Request, u User) error {
	rows, e := db.Query(r.Context(), `SELECT id,name,kind,active FROM organizations WHERE ($1 OR id=$2) ORDER BY id`, u.global(), u.OrgID)
	if e != nil {
		return e
	}
	out, e := records(rows)
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}
func saveOrganization(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	var in struct {
		Name   string `json:"name"`
		Active bool   `json:"active"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 120 {
		return invalid("请填写有效机构名称")
	}
	id := pathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return invalid("无效的编辑 ID")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if id == 0 {
			if e := tx.QueryRow(r.Context(), `INSERT INTO organizations(name,kind,active) VALUES($1,'SUPPLIER',$2) RETURNING id`, in.Name, in.Active).Scan(&id); e != nil {
				return invalid("机构名称已存在")
			}
			return audit(r.Context(), tx, u, "机构创建", map[string]any{"id": id, "name": in.Name})
		}
		if id == u.OrgID && !in.Active {
			return invalid("不能停用当前管理员所属机构")
		}
		tag, e := tx.Exec(r.Context(), `UPDATE organizations SET name=$1,active=$2 WHERE id=$3`, in.Name, in.Active, id)
		if e != nil {
			return invalid("机构名称重复或更新失败")
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return audit(r.Context(), tx, u, "机构更新", in)
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]any{"id": id})
	return nil
}
func groups(w http.ResponseWriter, r *http.Request, u User) error {
	rows, e := db.Query(r.Context(), `SELECT g.id,g.org_id,g.name,o.name org_name FROM groups g JOIN organizations o ON o.id=g.org_id WHERE ($1 OR g.org_id=$2) AND ($3::bigint=0 OR g.org_id=$3) AND ($4 OR g.id=$5) ORDER BY g.id`, u.global(), u.OrgID, queryID(r, "org_id"), u.Role != "GROUP_ADMIN", u.GroupID)
	if e != nil {
		return e
	}
	out, e := records(rows)
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}
func saveGroup(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "SUPER_ADMIN" && u.Role != "ORG_ADMIN" {
		return errForbidden
	}
	var in struct {
		OrgID int64  `json:"org_id"`
		Name  string `json:"name"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	if !u.global() && in.OrgID != u.OrgID {
		return errForbidden
	}
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(strings.TrimSpace(in.Name)) > 120 {
		return invalid("二级机构名称需为 1–120 个字符")
	}
	id := pathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return invalid("无效的编辑 ID")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if id == 0 {
			if e := tx.QueryRow(r.Context(), `INSERT INTO groups(org_id,name) VALUES($1,$2) RETURNING id`, in.OrgID, strings.TrimSpace(in.Name)).Scan(&id); e != nil {
				return e
			}
		} else {
			tag, e := tx.Exec(r.Context(), `UPDATE groups SET name=$1 WHERE id=$2 AND org_id=$3`, strings.TrimSpace(in.Name), id, in.OrgID)
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 0 {
				return errForbidden
			}
		}
		return audit(r.Context(), tx, u, "二级机构保存", map[string]any{"id": id, "name": in.Name})
	})
	if e != nil {
		return invalid("群组名称重复或机构不存在")
	}
	respond(w, 200, map[string]any{"id": id})
	return nil
}
func users(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.manage() {
		return errForbidden
	}
	rows, e := db.Query(r.Context(), `SELECT u.id,u.org_id,u.group_id,u.username,u.nickname,u.role,u.can_import,u.active,o.name org_name,COALESCE(g.name,'—') group_name FROM users u JOIN organizations o ON o.id=u.org_id LEFT JOIN groups g ON g.id=u.group_id WHERE ($1 OR u.org_id=$2) AND ($3 OR u.group_id=$4) AND (u.username ILIKE $5 OR u.nickname ILIKE $5) AND ($6::bigint=0 OR u.org_id=$6) AND ($7::bigint=0 OR u.group_id=$7) ORDER BY u.id LIMIT 200`, u.Role == "SUPER_ADMIN", u.OrgID, u.Role != "GROUP_ADMIN", u.GroupID, "%"+r.URL.Query().Get("q")+"%", queryID(r, "org_id"), queryID(r, "group_id"))
	if e != nil {
		return e
	}
	out, e := records(rows)
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}
func saveUser(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.manage() {
		return errForbidden
	}
	var in struct {
		OrgID     int64  `json:"org_id"`
		GroupID   *int64 `json:"group_id"`
		Username  string `json:"username"`
		Nickname  string `json:"nickname"`
		Role      string `json:"role"`
		CanImport bool   `json:"can_import"`
		Active    bool   `json:"active"`
		Password  string `json:"password"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	id := pathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return invalid("无效的用户 ID")
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Nickname = strings.TrimSpace(in.Nickname)
	if in.Username == "" || len(in.Username) > 80 || in.Nickname == "" || utf8.RuneCountInString(in.Nickname) > 50 {
		return invalid("请填写账号及昵称")
	}
	roles := map[string]bool{"SUPER_ADMIN": true, "ORG_ADMIN": true, "OPERATOR": true}
	if !roles[in.Role] {
		return invalid("角色无效")
	}
	if u.Role != "SUPER_ADMIN" {
		if in.OrgID != u.OrgID || in.Role == "SUPER_ADMIN" || in.Role == "BEIKE_ADMIN" || in.Role == "ORG_ADMIN" {
			return errForbidden
		}
		if u.Role == "GROUP_ADMIN" && (in.Role == "GROUP_ADMIN" || u.GroupID == nil || in.GroupID == nil || *in.GroupID != *u.GroupID) {
			return errForbidden
		}
	}
	if in.Role == "GROUP_ADMIN" && in.GroupID == nil {
		return invalid("群组管理员必须指定群组")
	}
	if in.Role == "VIEWER" && in.CanImport {
		return invalid("只读用户不能开启导入权限")
	}
	if id == 0 {
		in.Password = "123456"
	}
	if (id == 0 || in.Password != "") && (len(in.Password) < 6 || len(in.Password) > 72) {
		return invalid("密码须为 6–72 字节")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(9811101)`); e != nil {
			return e
		}
		if id != 0 {
			var oldOrg int64
			var oldRole string
			var oldGroup *int64
			if e := tx.QueryRow(r.Context(), `SELECT org_id,role,group_id FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&oldOrg, &oldRole, &oldGroup); e != nil {
				return e
			}
			if u.Role != "SUPER_ADMIN" && (oldOrg != u.OrgID || oldRole == "SUPER_ADMIN" || oldRole == "BEIKE_ADMIN" || oldRole == "ORG_ADMIN") {
				return errForbidden
			}
			if u.Role == "GROUP_ADMIN" && (oldRole == "GROUP_ADMIN" || oldGroup == nil || *oldGroup != *u.GroupID) {
				return errForbidden
			}
			if oldOrg != in.OrgID {
				return invalid("已有用户不能变更所属机构，请新建用户保留来源归属")
			}
			if oldRole == "SUPER_ADMIN" && (!in.Active || in.Role != "SUPER_ADMIN") {
				var n int
				if e := tx.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE role='SUPER_ADMIN' AND active`).Scan(&n); e != nil {
					return e
				}
				if n <= 1 {
					return invalid("必须保留至少一名启用的高级管理员")
				}
			}
		}
		var kind string
		if e := tx.QueryRow(r.Context(), `SELECT kind FROM organizations WHERE id=$1 AND active`, in.OrgID).Scan(&kind); e != nil {
			return invalid("请选择启用的机构")
		}
		if (in.Role == "SUPER_ADMIN" || in.Role == "BEIKE_ADMIN") && kind != "BEIKE" {
			return invalid("全局管理员必须属于贝壳")
		}
		pw := ""
		if in.Password != "" {
			h, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if e != nil {
				return e
			}
			pw = string(h)
		}
		if id == 0 {
			if e := tx.QueryRow(r.Context(), `INSERT INTO users(org_id,group_id,username,nickname,password_hash,role,can_import,active) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, in.OrgID, in.GroupID, in.Username, in.Nickname, pw, in.Role, in.CanImport, in.Active).Scan(&id); e != nil {
				return invalid("账号已存在，或群组不属于所选机构")
			}
		} else {
			if _, e := tx.Exec(r.Context(), `UPDATE users SET group_id=$2,username=$3,nickname=$4,password_hash=CASE WHEN $5='' THEN password_hash ELSE $5 END,role=$6,can_import=$7,active=$8 WHERE id=$1`, id, in.GroupID, in.Username, in.Nickname, pw, in.Role, in.CanImport, in.Active); e != nil {
				return invalid("账号已存在，或群组不属于所选机构")
			}
			if _, e := tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id); e != nil {
				return e
			}
		}
		return audit(r.Context(), tx, u, "用户权限更新", map[string]any{"user_id": id, "role": in.Role, "can_import": in.CanImport, "active": in.Active})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]any{"id": id})
	return nil
}
func settings(w http.ResponseWriter, r *http.Request, u User) error {
	var douyin, xhs, works int64
	if e := db.QueryRow(r.Context(), `SELECT min_followers_douyin,min_followers_xiaohongshu,min_works FROM settings WHERE id=1`).Scan(&douyin, &xhs, &works); e != nil {
		return e
	}
	respond(w, 200, map[string]any{"min_followers_douyin": douyin, "min_followers_xiaohongshu": xhs, "min_works": works})
	return nil
}
func saveSettings(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	var in struct {
		MinFollowersDouyin      int64 `json:"min_followers_douyin"`
		MinFollowersXiaohongshu int64 `json:"min_followers_xiaohongshu"`
		MinWorks                int64 `json:"min_works"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	if in.MinFollowersDouyin < 0 || in.MinFollowersXiaohongshu < 0 || in.MinWorks < 0 {
		return invalid("准入门槛不能为负数")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `UPDATE settings SET min_followers_douyin=$1,min_followers_xiaohongshu=$2,min_works=$3 WHERE id=1`, in.MinFollowersDouyin, in.MinFollowersXiaohongshu, in.MinWorks); e != nil {
			return e
		}
		return audit(r.Context(), tx, u, "准入规则更新", in)
	})
	if e != nil {
		return e
	}
	respond(w, 200, in)
	return nil
}
func logs(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.manage() && !u.global() {
		return errForbidden
	}
	var out []map[string]any
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT a.id,u.nickname,a.action,a.detail,a.created_at FROM audit_logs a JOIN users u ON u.id=a.actor_id ORDER BY a.id DESC LIMIT 100`)
		if e != nil {
			return e
		}
		out, e = records(rows)
		return e
	})
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}

func historyConditions(batchID int64, status, platform, search string) (string, []any) {
	where := ` WHERE i.state='COMPLETED' AND i.kind IN ('HISTORY','SUPPLIER')`
	args := []any{}
	if batchID != 0 {
		args = append(args, batchID)
		where += fmt.Sprintf(` AND i.id=$%d`, len(args))
	}
	if status != "" {
		args = append(args, status)
		where += fmt.Sprintf(` AND s.outcome=$%d`, len(args))
	}
	if platform != "" {
		args = append(args, platform)
		where += fmt.Sprintf(` AND s.platform=$%d`, len(args))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		where += fmt.Sprintf(` AND (s.nickname ILIKE $%d OR s.account_id ILIKE $%d OR s.homepage ILIKE $%d)`, len(args), len(args), len(args))
	}
	return where, args
}

func historyAccounts(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "ACCEPTED" && status != "DUPLICATE" && status != "REJECTED" {
		return invalid("无效的历史数据状态")
	}
	platform := r.URL.Query().Get("platform")
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	batchID := queryID(r, "batch_id")
	var items []map[string]any
	var total int64
	var summaryTotal, accepted, duplicate, rejected int64
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if search == "" && platform == "" {
			if e := tx.QueryRow(r.Context(), `SELECT COALESCE(sum(total),0),COALESCE(sum(accepted),0),COALESCE(sum(duplicates),0),COALESCE(sum(rejected),0) FROM imports WHERE state='COMPLETED' AND kind IN ('HISTORY','SUPPLIER') AND ($1::bigint=0 OR id=$1)`, batchID).Scan(&summaryTotal, &accepted, &duplicate, &rejected); e != nil {
				return e
			}
		} else {
			where, args := historyConditions(batchID, "", platform, search)
			totalExpr := `count(*)`
			if status != "" {
				args = append(args, status)
				totalExpr = fmt.Sprintf(`count(*) FILTER(WHERE s.outcome=$%d)`, len(args))
			}
			query := fmt.Sprintf(`SELECT %s,count(*),count(*) FILTER(WHERE s.outcome='ACCEPTED'),count(*) FILTER(WHERE s.outcome='DUPLICATE'),count(*) FILTER(WHERE s.outcome='REJECTED') FROM source_rows s JOIN imports i ON i.id=s.batch_id%s`, totalExpr, where)
			if e := tx.QueryRow(r.Context(), query, args...).Scan(&total, &summaryTotal, &accepted, &duplicate, &rejected); e != nil {
				return e
			}
		}
		if search == "" && platform == "" {
			switch status {
			case "ACCEPTED":
				total = accepted
			case "DUPLICATE":
				total = duplicate
			case "REJECTED":
				total = rejected
			default:
				total = summaryTotal
			}
		}
		where, args := historyConditions(batchID, status, platform, search)
		args = append(args, queryID(r, "after"))
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT s.id,s.platform,s.nickname,s.account_id,s.homepage,s.outcome,s.reason,i.id batch_id,i.filename,i.created_at submitted_at FROM source_rows s JOIN imports i ON i.id=s.batch_id%s AND s.id>$%d ORDER BY s.id LIMIT 51`, where, len(args)), args...)
		if e != nil {
			return e
		}
		items, e = records(rows)
		return e
	})
	if e != nil {
		return e
	}
	var next any = 0
	if len(items) > 50 {
		items = items[:50]
		next = items[49]["id"]
	}
	respond(w, 200, map[string]any{"items": items, "total": total, "next": next, "summary": map[string]int64{"total": summaryTotal, "accepted": accepted, "duplicate": duplicate, "rejected": rejected}})
	return nil
}

func deleteOrganization(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	id := pathID(r)
	if id == u.OrgID {
		return invalid("不能删除当前账号所属机构")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		var kind string
		if e := tx.QueryRow(r.Context(), `SELECT kind FROM organizations WHERE id=$1 FOR UPDATE`, id).Scan(&kind); e != nil {
			return e
		}
		if kind == "BEIKE" {
			return invalid("贝壳管理机构不能删除")
		}
		tag, e := tx.Exec(r.Context(), `DELETE FROM organizations WHERE id=$1`, id)
		if e != nil {
			return invalid("该机构仍有关联的成员、二级机构或业务记录，请先处理关联数据，或将机构停用")
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return audit(r.Context(), tx, u, "机构删除", map[string]any{"id": id})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func deleteGroup(w http.ResponseWriter, r *http.Request, u User) error {
	if u.Role != "SUPER_ADMIN" && u.Role != "ORG_ADMIN" {
		return errForbidden
	}
	id := pathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return invalid("无效的编辑 ID")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		var org int64
		if e := tx.QueryRow(r.Context(), `SELECT org_id FROM groups WHERE id=$1 FOR UPDATE`, id).Scan(&org); e != nil {
			return e
		}
		if u.Role != "SUPER_ADMIN" && org != u.OrgID {
			return errForbidden
		}
		if _, e := tx.Exec(r.Context(), `DELETE FROM groups WHERE id=$1`, id); e != nil {
			return invalid("该二级机构仍有关联成员或业务记录，不能删除")
		}
		return audit(r.Context(), tx, u, "二级机构删除", map[string]any{"id": id})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]bool{"ok": true})
	return nil
}
