package store

import (
	"fmt"
	"time"
)

// QuarkAccountTracks 为账号提报页六个筛选项的精确计数。
type QuarkAccountTracks struct {
	Total            int `json:"total"`
	PendingReview    int `json:"pendingReview"`
	ReadyExport      int `json:"readyExport"`
	Rejected         int `json:"rejected"`
	CustomerApproved int `json:"customerApproved"`
	CustomerRejected int `json:"customerRejected"`
}

func (s *Store) GetQuarkAccountTracks(orgID int64) (QuarkAccountTracks, error) {
	if orgID != 0 {
		// 机构查询沿用机构范围内的聚合，覆盖该机构的所有筛选计数。
		sum, err := s.GetQuarkAccountSummary(orgID)
		return QuarkAccountTracks{
			Total: sum.Total, PendingReview: sum.PendingReview, ReadyExport: sum.ReadyExport,
			Rejected: sum.Rejected, CustomerApproved: sum.CustomerApproved, CustomerRejected: sum.CustomerRejected,
		}, err
	}

	return cacheLoadData(s, "quark:account_tracks", 2*time.Minute, func() (QuarkAccountTracks, error) {
		// 全平台各分项使用已有状态索引，在同一个查询快照内计数。
		var out QuarkAccountTracks
		err := s.db.QueryRow(`
			SELECT (SELECT COUNT(*) FROM quark_accounts),
			       (SELECT COUNT(*) FROM quark_accounts WHERE status = 'READY' AND review_state = 'PENDING'),
			       (SELECT COUNT(*) FROM quark_accounts WHERE status = 'READY' AND review_state = 'APPROVED'),
			       (SELECT COUNT(*) FROM quark_accounts WHERE status = 'REJECTED'),
			       (SELECT COUNT(*) FROM quark_accounts WHERE customer_audit_status = '审核通过'),
			       (SELECT COUNT(*) FROM quark_accounts WHERE customer_audit_status = '审核不通过')`).Scan(
			&out.Total, &out.PendingReview, &out.ReadyExport, &out.Rejected, &out.CustomerApproved, &out.CustomerRejected,
		)
		return out, err
	})
}

func (s *Store) quarkAccountListTotal(orgID int64, where string, args []any) (int, error) {
	count := func() (int, error) {
		query := "SELECT COUNT(*) FROM quark_accounts a"
		// SQLite 对无条件 COUNT(*) 可直接统计索引页；加上恒真谓词会逐行遍历。
		if where != "1=1" {
			query += " WHERE " + where
		}
		var total int
		err := s.db.QueryRow(query, args...).Scan(&total)
		return total, err
	}
	// 常用状态页只含固定谓词及可选机构参数，复用精确分页总数。
	if len(args) == 0 || (orgID != 0 && len(args) == 1) {
		key := fmt.Sprintf("quark:account_list_total:%d:%s", orgID, where)
		return cacheLoadData(s, key, 2*time.Minute, count)
	}
	return count()
}
