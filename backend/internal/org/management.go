package org

import (
	"beike/internal/platform"
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strings"
	"unicode/utf8"
)

func Organizations(w http.ResponseWriter, r *http.Request, u platform.User) error {
	out, e := platform.QueryRecords(r.Context(), u, `SELECT o.id,o.name,o.kind,o.active,COALESCE((SELECT string_agg(u.username,'，' ORDER BY u.id) FROM users u WHERE u.org_id=o.id AND u.role='ORG_ADMIN' AND u.group_id IS NULL),'') admin_usernames,COALESCE((SELECT string_agg(u.username,'，' ORDER BY u.id) FROM users u WHERE u.org_id=o.id AND u.role='SUPER_ADMIN' AND u.group_id IS NULL),'') reviewer_usernames FROM organizations o WHERE ($1 OR o.id=$2) ORDER BY o.id`, u.Global(), u.OrgID)
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}
func SaveOrganization(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" {
		return platform.ErrForbidden
	}
	var in struct {
		Name   string `json:"name"`
		Active bool   `json:"active"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 120 {
		return platform.Invalid("请填写有效机构名称")
	}
	id := platform.PathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return platform.Invalid("无效的编辑 ID")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if id == 0 {
			if e := tx.QueryRow(r.Context(), `INSERT INTO organizations(name,kind,active) VALUES($1,'SUPPLIER',$2) RETURNING id`, in.Name, in.Active).Scan(&id); e != nil {
				return platform.Invalid("机构名称已存在")
			}
			return platform.Audit(r.Context(), tx, u, "机构创建", map[string]any{"id": id, "name": in.Name})
		}
		if id == u.OrgID && !in.Active {
			return platform.Invalid("不能停用当前管理员所属机构")
		}
		tag, e := tx.Exec(r.Context(), `UPDATE organizations SET name=$1,active=$2 WHERE id=$3`, in.Name, in.Active, id)
		if e != nil {
			return platform.Invalid("机构名称重复或更新失败")
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return platform.Audit(r.Context(), tx, u, "机构更新", in)
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]any{"id": id})
	return nil
}
func Groups(w http.ResponseWriter, r *http.Request, u platform.User) error {
	out, e := platform.QueryRecords(r.Context(), u, `SELECT g.id,g.org_id,g.name,o.name org_name,COALESCE((SELECT string_agg(u.username,'，' ORDER BY u.id) FROM users u WHERE u.group_id=g.id AND u.role='ORG_ADMIN'),'') admin_usernames,COALESCE((SELECT string_agg(u.username,'，' ORDER BY u.id) FROM users u WHERE u.group_id=g.id AND u.role='SUPER_ADMIN'),'') reviewer_usernames FROM groups g JOIN organizations o ON o.id=g.org_id WHERE ($1 OR g.org_id=$2) AND ($3::bigint=0 OR g.org_id=$3) ORDER BY g.id`, u.Global(), u.OrgID, platform.QueryID(r, "org_id"))
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}
func SaveGroup(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" && u.Role != "ORG_ADMIN" {
		return platform.ErrForbidden
	}
	var in struct {
		OrgID int64  `json:"org_id"`
		Name  string `json:"name"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	if !u.Global() && in.OrgID != u.OrgID {
		return platform.ErrForbidden
	}
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(strings.TrimSpace(in.Name)) > 120 {
		return platform.Invalid("二级机构名称需为 1–120 个字符")
	}
	id := platform.PathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return platform.Invalid("无效的编辑 ID")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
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
				return platform.ErrForbidden
			}
		}
		return platform.Audit(r.Context(), tx, u, "二级机构保存", map[string]any{"id": id, "name": in.Name})
	})
	if e != nil {
		return platform.Invalid("群组名称重复或机构不存在")
	}
	platform.Respond(w, 200, map[string]any{"id": id})
	return nil
}
func Users(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Manage() {
		return platform.ErrForbidden
	}
	out, e := platform.QueryRecords(r.Context(), u, `SELECT u.id,u.org_id,u.group_id,u.username,u.nickname,u.role,u.can_import,u.active,o.name org_name,COALESCE(g.name,'—') group_name FROM users u JOIN organizations o ON o.id=u.org_id LEFT JOIN groups g ON g.id=u.group_id WHERE ($1 OR u.org_id=$2) AND (u.username ILIKE $3 OR u.nickname ILIKE $3) AND ($4::bigint=0 OR u.org_id=$4) AND ($5::bigint=0 OR u.group_id=$5) ORDER BY u.id LIMIT 200`, u.Global(), u.OrgID, "%"+r.URL.Query().Get("q")+"%", platform.QueryID(r, "org_id"), platform.QueryID(r, "group_id"))
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}
func SaveUser(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Manage() {
		return platform.ErrForbidden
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
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	id := platform.PathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return platform.Invalid("无效的用户 ID")
	}
	in.Username = strings.TrimSpace(in.Username)
	in.Nickname = strings.TrimSpace(in.Nickname)
	if in.Username == "" || len(in.Username) > 80 || in.Nickname == "" || utf8.RuneCountInString(in.Nickname) > 50 {
		return platform.Invalid("请填写账号及昵称")
	}
	roles := map[string]bool{"SUPER_ADMIN": true, "ORG_ADMIN": true, "OPERATOR": true}
	if !roles[in.Role] {
		return platform.Invalid("角色无效")
	}
	if u.Role != "SUPER_ADMIN" {
		if in.OrgID != u.OrgID || in.Role == platform.RoleSuperAdmin || in.Role == platform.RoleOrgAdmin {
			return platform.ErrForbidden
		}
	}
	if id == 0 {
		in.Password = platform.Token()[:24]
	}
	if (id == 0 || in.Password != "") && (len(in.Password) < 6 || len(in.Password) > 72) {
		return platform.Invalid("密码须为 6–72 字节")
	}
	var oldRole string
	var oldGroup *int64
	if in.Password == "123456" {
		return platform.Invalid("不能使用共享初始密码")
	}
	creating := id == 0
	var oldActive bool
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(9811101)`); e != nil {
			return e
		}
		if id != 0 {
			var oldOrg int64
			if e := tx.QueryRow(r.Context(), `SELECT org_id,role,group_id,active FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&oldOrg, &oldRole, &oldGroup, &oldActive); e != nil {
				return e
			}
			if u.Role != "SUPER_ADMIN" && (oldOrg != u.OrgID || oldRole == platform.RoleSuperAdmin || oldRole == platform.RoleOrgAdmin) {
				return platform.ErrForbidden
			}
			if oldOrg != in.OrgID {
				return platform.Invalid("已有用户不能变更所属机构，请新建用户保留来源归属")
			}
			if oldRole == "SUPER_ADMIN" && (!in.Active || in.Role != "SUPER_ADMIN") {
				var n int
				if e := tx.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE role='SUPER_ADMIN' AND active`).Scan(&n); e != nil {
					return e
				}
				if n <= 1 {
					return platform.Invalid("必须保留至少一名启用的高级管理员")
				}
			}
		}
		var usernameTaken bool
		if e := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE lower(username)=lower($1) AND id<>$2)`, in.Username, id).Scan(&usernameTaken); e != nil {
			return e
		}
		if usernameTaken {
			return platform.Invalid("登录账号已存在，账号不区分大小写")
		}
		var kind string
		if e := tx.QueryRow(r.Context(), `SELECT kind FROM organizations WHERE id=$1 AND active`, in.OrgID).Scan(&kind); e != nil {
			return platform.Invalid("请选择启用的机构")
		}
		if in.Role == platform.RoleSuperAdmin && kind != "BEIKE" {
			return platform.Invalid("全局管理员必须属于贝壳")
		}
		pw := ""
		if in.Password != "" {
			h, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if e != nil {
				return e
			}
			pw = string(h)
		}
		mustChange := id != u.ID && (id == 0 || in.Password != "")
		if id == 0 {
			if e := tx.QueryRow(r.Context(), `INSERT INTO users(org_id,group_id,username,nickname,password_hash,role,can_import,active,must_change_password,activation_expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,now()+interval '7 days') RETURNING id`, in.OrgID, in.GroupID, in.Username, in.Nickname, pw, in.Role, in.CanImport, in.Active, mustChange).Scan(&id); e != nil {
				return platform.Invalid("账号已存在，或群组不属于所选机构")
			}
		} else {
			if _, e := tx.Exec(r.Context(), `UPDATE users SET group_id=$2,username=$3,nickname=$4,password_hash=CASE WHEN $5='' THEN password_hash ELSE $5 END,role=$6,can_import=$7,active=$8,must_change_password=CASE WHEN $9 THEN true ELSE must_change_password END,activation_expires_at=CASE WHEN $9 THEN now()+interval '7 days' WHEN $5<>'' THEN NULL ELSE activation_expires_at END WHERE id=$1`, id, in.GroupID, in.Username, in.Nickname, pw, in.Role, in.CanImport, in.Active, mustChange); e != nil {
				return platform.Invalid("账号已存在，或群组不属于所选机构")
			}
			if pw != "" || in.Role != oldRole || in.Active != oldActive || !sameOptionalID(oldGroup, in.GroupID) {
				if _, e := tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id); e != nil {
					return e
				}
			}
		}
		return platform.Audit(r.Context(), tx, u, "用户权限更新", map[string]any{"user_id": id, "role": in.Role, "can_import": in.CanImport, "active": in.Active})
	})
	if e != nil {
		return e
	}
	response := map[string]any{"id": id}
	if creating {
		response["activation_password"] = in.Password
		w.Header().Set("Cache-Control", "no-store")
	}
	platform.Respond(w, 200, response)
	return nil
}
func Settings(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var douyin, xhs, works int64
	if e := platform.DB.QueryRow(r.Context(), `SELECT min_followers_douyin,min_followers_xiaohongshu,min_works FROM settings WHERE id=1`).Scan(&douyin, &xhs, &works); e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]any{"min_followers_douyin": douyin, "min_followers_xiaohongshu": xhs, "min_works": works})
	return nil
}
func SaveSettings(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" {
		return platform.ErrForbidden
	}
	var in struct {
		MinFollowersDouyin      int64 `json:"min_followers_douyin"`
		MinFollowersXiaohongshu int64 `json:"min_followers_xiaohongshu"`
		MinWorks                int64 `json:"min_works"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	if in.MinFollowersDouyin < 0 || in.MinFollowersXiaohongshu < 0 || in.MinWorks < 0 {
		return platform.Invalid("准入门槛不能为负数")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `UPDATE settings SET min_followers_douyin=$1,min_followers_xiaohongshu=$2,min_works=$3 WHERE id=1`, in.MinFollowersDouyin, in.MinFollowersXiaohongshu, in.MinWorks); e != nil {
			return e
		}
		return platform.Audit(r.Context(), tx, u, "准入规则更新", in)
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, in)
	return nil
}
func Logs(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Manage() {
		return platform.ErrForbidden
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	var out []map[string]any
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT a.id,u.nickname,a.action,a.detail,a.created_at FROM audit_logs a JOIN users u ON u.id=a.actor_id WHERE ($1='' OR u.nickname ILIKE '%'||$1||'%' OR a.action ILIKE '%'||$1||'%' OR a.detail::text ILIKE '%'||$1||'%') AND ($2='' OR a.action ILIKE '%'||$2||'%') ORDER BY a.id DESC LIMIT 100`, q, action)
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}

// UserStats 返回指定成员的任务汇总统计（参考站用户管理行内展开统计），严格按机构隔离。
func UserStats(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Manage() {
		return platform.ErrForbidden
	}
	id := platform.PathID(r)
	if id <= 0 {
		return platform.Invalid("无效的用户 ID")
	}
	var res struct {
		UserID           int64 `json:"user_id"`
		Total            int64 `json:"total"`
		Pending          int64 `json:"pending"`
		Ready            int64 `json:"ready"`
		Exported         int64 `json:"exported"`
		Rejected         int64 `json:"rejected"`
		Distributed      int64 `json:"distributed"`
		CustomerApproved int64 `json:"customer_approved"`
		CustomerRejected int64 `json:"customer_rejected"`
		CustomerSA       int64 `json:"customer_sa"`
		ReviewedTotal    int64 `json:"reviewed_total"`
	}
	res.UserID = id
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var targetOrg int64
		if err := tx.QueryRow(r.Context(), `SELECT org_id FROM users WHERE id=$1`, id).Scan(&targetOrg); err != nil {
			return err
		}
		if !u.Global() && targetOrg != u.OrgID {
			return platform.ErrForbidden
		}
		if err := tx.QueryRow(r.Context(), `SELECT
			count(*),
			count(*) FILTER (WHERE a.status='READY' AND a.review_state='PENDING'),
			count(*) FILTER (WHERE a.status='READY' AND a.review_state='APPROVED'),
			count(*) FILTER (WHERE a.status='EXPORTED'),
			count(*) FILTER (WHERE a.status='REJECTED'),
			count(*) FILTER (WHERE a.distributed_at IS NOT NULL),
			count(*) FILTER (WHERE a.customer_audit_status='审核通过'),
			count(*) FILTER (WHERE a.customer_audit_status='审核不通过'),
			count(*) FILTER (WHERE a.customer_audit_status='审核通过' AND a.customer_level IN ('S','A'))
			FROM accounts a WHERE a.actor_id=$1 AND ($2 OR a.org_id=$3)`, id, u.Global(), u.OrgID).Scan(
			&res.Total,
			&res.Pending,
			&res.Ready,
			&res.Exported,
			&res.Rejected,
			&res.Distributed,
			&res.CustomerApproved,
			&res.CustomerRejected,
			&res.CustomerSA,
		); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM account_reviews r WHERE r.actor_id=$1 AND ($2 OR r.org_id=$3)`, id, u.Global(), u.OrgID).Scan(&res.ReviewedTotal); err != nil {
			return err
		}
		return nil
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, res)
	return nil
}

func historyConditions(batchID int64, status, plat, search string) (string, []any) {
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
	if plat != "" {
		args = append(args, plat)
		where += fmt.Sprintf(` AND s.platform=$%d`, len(args))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		where += fmt.Sprintf(` AND (s.nickname ILIKE $%d OR s.account_id ILIKE $%d OR s.homepage ILIKE $%d)`, len(args), len(args), len(args))
	}
	return where, args
}

func HistoryAccounts(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "ACCEPTED" && status != "DUPLICATE" && status != "REJECTED" {
		return platform.Invalid("无效的历史数据状态")
	}
	plat := r.URL.Query().Get("platform")
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	batchID := platform.QueryID(r, "batch_id")
	var items []map[string]any
	var total int64
	var summaryTotal, accepted, duplicate, rejected int64
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if search == "" && plat == "" {
			if e := tx.QueryRow(r.Context(), `SELECT COALESCE(sum(total),0),COALESCE(sum(accepted),0),COALESCE(sum(duplicates),0),COALESCE(sum(rejected),0) FROM imports WHERE state='COMPLETED' AND kind IN ('HISTORY','SUPPLIER') AND ($1::bigint=0 OR id=$1)`, batchID).Scan(&summaryTotal, &accepted, &duplicate, &rejected); e != nil {
				return e
			}
		} else {
			where, args := historyConditions(batchID, "", plat, search)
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
		if search == "" && plat == "" {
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
		where, args := historyConditions(batchID, status, plat, search)
		args = append(args, platform.QueryID(r, "after"))
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT s.id,s.platform,s.nickname,s.account_id,s.homepage,s.outcome,s.reason,i.id batch_id,i.filename,i.created_at submitted_at FROM source_rows s JOIN imports i ON i.id=s.batch_id%s AND s.id>$%d ORDER BY s.id LIMIT 51`, where, len(args)), args...)
		if e != nil {
			return e
		}
		items, e = platform.Records(rows)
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
	platform.Respond(w, 200, map[string]any{"items": items, "total": total, "next": next, "summary": map[string]int64{"total": summaryTotal, "accepted": accepted, "duplicate": duplicate, "rejected": rejected}})
	return nil
}

func DeleteOrganization(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" {
		return platform.ErrForbidden
	}
	id := platform.PathID(r)
	if id == u.OrgID {
		return platform.Invalid("不能删除当前账号所属机构")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var kind string
		if e := tx.QueryRow(r.Context(), `SELECT kind FROM organizations WHERE id=$1 FOR UPDATE`, id).Scan(&kind); e != nil {
			return e
		}
		if kind == "BEIKE" {
			return platform.Invalid("贝壳管理机构不能删除")
		}
		tag, e := tx.Exec(r.Context(), `DELETE FROM organizations WHERE id=$1`, id)
		if e != nil {
			return platform.Invalid("该机构仍有关联的成员、二级机构或业务记录，请先处理关联数据，或将机构停用")
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return platform.Audit(r.Context(), tx, u, "机构删除", map[string]any{"id": id})
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func DeleteGroup(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" && u.Role != "ORG_ADMIN" {
		return platform.ErrForbidden
	}
	id := platform.PathID(r)
	if r.Method == http.MethodPut && id <= 0 {
		return platform.Invalid("无效的编辑 ID")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var org int64
		if e := tx.QueryRow(r.Context(), `SELECT org_id FROM groups WHERE id=$1 FOR UPDATE`, id).Scan(&org); e != nil {
			return e
		}
		if u.Role != "SUPER_ADMIN" && org != u.OrgID {
			return platform.ErrForbidden
		}
		if _, e := tx.Exec(r.Context(), `DELETE FROM groups WHERE id=$1`, id); e != nil {
			return platform.Invalid("该二级机构仍有关联成员或业务记录，不能删除")
		}
		return platform.Audit(r.Context(), tx, u, "二级机构删除", map[string]any{"id": id})
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}

func DeleteUser(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Manage() {
		return platform.ErrForbidden
	}
	id := platform.PathID(r)
	if id <= 0 {
		return platform.Invalid("无效的用户 ID")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var oldOrg int64
		var oldRole string
		var oldActive bool
		if e := tx.QueryRow(r.Context(), `SELECT org_id,role,active FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&oldOrg, &oldRole, &oldActive); e != nil {
			return e
		}
		if oldRole == platform.RoleSuperAdmin {
			var activeN, totalN int
			if e := tx.QueryRow(r.Context(), `SELECT count(*) FILTER (WHERE active), count(*) FROM users WHERE role='SUPER_ADMIN'`).Scan(&activeN, &totalN); e != nil {
				return e
			}
			if oldActive && activeN <= 1 {
				return platform.Invalid("必须保留至少一名启用的高级管理员")
			}
			if totalN <= 1 {
				return platform.Invalid("必须保留至少一名高级管理员")
			}
		}
		if id == u.ID {
			return platform.Invalid("不能删除当前登录账号")
		}
		if u.Role != "SUPER_ADMIN" && (oldOrg != u.OrgID || oldRole != platform.RoleOperator) {
			return platform.ErrForbidden
		}
		if _, e := tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id); e != nil {
			return e
		}
		tag, e := tx.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id)
		if e != nil {
			return platform.Invalid("该用户仍有提报、审核、导出或操作记录，不能删除")
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return platform.Audit(r.Context(), tx, u, "用户删除", map[string]any{"id": id})
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}

func sameOptionalID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
