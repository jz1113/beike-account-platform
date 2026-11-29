package store

type supplierProjectKey struct {
	orgID   int64
	project string
}

type supplierSubmissionCounts struct {
	Total, Pending, Approved, Online int
}

// 机构总量、审核和上线可由现有机构统计索引直接汇总。仅待审分组需要读取账号状态，
// 避免为所有已审账号读取整行。京东旧/新业务代码按产品业务线合并计数。
const adminSupplierSubmissionSQL = `
	SELECT 'quark_account', a.org_id, COUNT(*),
	       (SELECT COUNT(*) FROM quark_accounts p
	         WHERE p.org_id = a.org_id AND p.review_state = 'PENDING' AND p.status = 'READY'),
	       SUM(CASE WHEN a.review_state = 'APPROVED' THEN 1 ELSE 0 END),
	       SUM(CASE WHEN a.customer_audit_status = '审核通过' THEN 1 ELSE 0 END)
	FROM quark_accounts a
	WHERE a.org_id > 1
	GROUP BY a.org_id
	UNION ALL
	SELECT 'meituan_novel', org_id, COUNT(*),
	       SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END),
	       SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END),
	       SUM(CASE WHEN published_to_meituan = 1 THEN 1 ELSE 0 END)
	FROM books
	WHERE org_id > 1
	GROUP BY org_id
	UNION ALL
	SELECT CASE WHEN biz_type IN ('video', 'jd_video') THEN 'jd_video' ELSE 'jd_graphic' END,
	       org_id, COUNT(*),
	       SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END),
	       SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END),
	       SUM(CASE WHEN published_online = 1 THEN 1 ELSE 0 END)
	FROM jd_contents
	WHERE org_id > 1
	GROUP BY 1, 2`

func (s *Store) adminSupplierSubmissionCounts() (map[supplierProjectKey]supplierSubmissionCounts, error) {
	rows, err := s.db.Query(adminSupplierSubmissionSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[supplierProjectKey]supplierSubmissionCounts)
	for rows.Next() {
		var key supplierProjectKey
		var c supplierSubmissionCounts
		if err := rows.Scan(&key.project, &key.orgID, &c.Total, &c.Pending, &c.Approved, &c.Online); err != nil {
			return nil, err
		}
		counts[key] = c
	}
	return counts, rows.Err()
}
