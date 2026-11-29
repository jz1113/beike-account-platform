package store

import (
	"slices"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestSupplierDirectoryScopedCountsAndInvalidation(t *testing.T) {
	s := newPerfTestStore(t)
	write := func(sql string) {
		t.Helper()
		if _, err := s.db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	write(`INSERT INTO quark_orgs(id,name,kind,biz_line,project_scopes,active,created_at) VALUES
		(70,'测试多项目','SUPPLIER','quark_account','quark_account,jd_graphic,jd_video,meituan_novel',1,1),
		(71,'只授权小说','SUPPLIER','meituan_novel','meituan_novel',1,1)`)
	write(`INSERT INTO quark_accounts(org_id,source_row_id,platform,nickname,account_id,homepage,url_key,status,review_state,customer_audit_status,created_at) VALUES
		(70,701,'抖音','一','1','','a','READY','PENDING','',1),
		(70,702,'抖音','二','2','','b','REJECTED','PENDING','',1),
		(70,703,'抖音','三','3','','c','READY','APPROVED','审核通过',1),
		(71,704,'抖音','四','4','','d','READY','APPROVED','审核通过',1)`)
	write(`INSERT INTO books(book_id,book_name,author_name,cover_image_url,introduction,cate1_name,cate2_name,last_chapter_update_time,org_id,published_to_meituan,audit_status)
		VALUES('sup-novel','小说','作者','','','','',1,70,1,'approved')`)
	write(`INSERT INTO jd_contents(biz_type,item_code,title,org_id,audit_status,published_online,created_at,updated_at) VALUES
		('graphic','g1','图文',70,'pending',0,1,1),('jd_graphic','g2','旧图文',70,'approved',1,1,1),
		('video','v1','视频',70,'pending',0,1,1),('jd_video','v2','旧视频',70,'approved',1,1,1)`)
	write(`INSERT INTO quark_groups(org_id,name,created_at) VALUES(70,'小组',1)`)
	write(`INSERT INTO users(username,password,salt,nickname,role,biz_line,org_id,created_at)
		VALUES('supplier70','','','测试供应商','biz_uploader','quark_supplier',70,1),
		      ('supplierLegacy','','','旧供应商','biz_uploader','quark_supplier',0,1),
		      ('internalOnly','','','内部人员','biz_uploader','jd_video',0,1),
		      ('publicOld','','','公众账号','c_user','quark_supplier',70,1)`)
	write(`INSERT INTO users(username,password,salt,nickname,role,dept_code,biz_line,project_scopes,org_id,created_at)
		VALUES('deptLegacy','','','旧部门供应商','biz_uploader','supplier','quark_account','quark_account',0,1),
		      ('multiLegacy','','','旧多项目账号','biz_uploader','supplier','quark_supplier','jd_video,jd_graphic',0,1)`)

	orgs, groups, err := s.GetAdminSupplierDirectory()
	if err != nil {
		t.Fatal(err)
	}
	find := func(rows []model.AdminSupplierOrgItem, id int64) model.AdminSupplierOrgItem {
		t.Helper()
		for _, row := range rows {
			if row.ID == id {
				return row
			}
		}
		t.Fatalf("未找到机构 %d", id)
		return model.AdminSupplierOrgItem{}
	}
	org := find(orgs, 70)
	if org.TotalSubmitted != 8 || org.PendingReview != 3 || org.TotalApproved != 4 || org.TotalOnline != 4 || org.GroupCount != 1 || org.UserCount != 2 {
		t.Fatalf("多项目机构统计不符：%+v", org)
	}
	if len(groups) == 0 || find(orgs, 71).TotalSubmitted != 0 {
		t.Fatal("分组或授权项目隔离失败")
	}
	org.AllowedProjects[0] = "invalid"
	full, err := s.GetAdminSuppliersOverview()
	if err != nil {
		t.Fatal(err)
	}
	if find(full.Organizations, 70).AllowedProjects[0] != "quark_account" {
		t.Fatal("机构视图污染了共享快照")
	}
	for _, username := range []string{"supplier70", "supplierLegacy", "deptLegacy", "multiLegacy", "publicOld", "internalOnly"} {
		found := slices.ContainsFunc(full.Users, func(u model.AdminSupplierUserItem) bool { return u.Username == username })
		if found != (username == "supplier70" || username == "supplierLegacy" || username == "deptLegacy") {
			t.Fatalf("成员纳入条件异常：%s", username)
		}
	}

	write(`UPDATE quark_accounts SET review_state='APPROVED' WHERE org_id=70 AND account_id='1'`)
	orgs, _, err = s.GetAdminSupplierDirectory()
	if err != nil {
		t.Fatal(err)
	}
	org = find(orgs, 70)
	if org.PendingReview != 2 || org.TotalApproved != 5 {
		t.Fatal("审核写入后仍返回旧统计")
	}
}
