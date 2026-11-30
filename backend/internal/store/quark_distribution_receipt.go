package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

// 仅保留原工作簿中没有的导出信息。分发机构、人工评级和字段绑定以提交事务为准。
type DistributionExport struct {
	Columns  map[string][]int                  `json:"columns"`
	Orgs     []int64                           `json:"orgs"`
	Retained map[int]model.CustomerRatingState `json:"retained,omitempty"`
	Day      string                            `json:"day"`
}

type distributionReceipt struct {
	DistributionResult
	Export *DistributionExport `json:"export"`
}

func newDistributionExport(columns map[string][]int, rows []model.DistributionRow, overrides map[int64]bool, day string) *DistributionExport {
	out := &DistributionExport{Columns: columns, Orgs: make([]int64, len(rows)), Retained: map[int]model.CustomerRatingState{}, Day: day}
	for i, r := range rows {
		out.Orgs[i] = -1
		if r.Matched {
			out.Orgs[i] = r.MatchedOrgID
		}
		if r.Conflict && r.CurrentRating != nil && !overrides[r.MatchedInternalID] {
			out.Retained[i] = *r.CurrentRating
		}
	}
	return out
}

func (s *Store) GetDistributionExport(actorID int64, requestKey, hash string) (*DistributionExport, error) {
	var raw string
	err := s.db.QueryRow(`SELECT result_json FROM quark_distribution_requests WHERE actor_id = ? AND request_key = ? AND file_hash = ?`, actorID, requestKey, hash).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("找不到与本次导入及原文件匹配的已确认批次")
	}
	if err != nil {
		return nil, err
	}
	var receipt distributionReceipt
	if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
		return nil, err
	}
	if receipt.Batch == nil || receipt.Export == nil || len(receipt.Export.Columns) == 0 {
		return nil, errors.New("批次缺少导出记录")
	}
	return receipt.Export, nil
}

func (e *DistributionExport) Restore(rows []model.DistributionRow) error {
	if len(e.Orgs) != len(rows) {
		return errors.New("回执行数与批次记录不一致")
	}
	for i := range rows {
		r := &rows[i]
		r.DistributeTime = e.Day
		r.Matched = e.Orgs[i] >= 0
		r.MatchedOrgID = e.Orgs[i]
		if r.Platform == "" && r.Matched {
			r.Platform, _, _, _ = quarknorm.NormalizeHomepage(r.Homepage, true)
		}
		if cur, ok := e.Retained[i]; ok {
			r.Level, r.AuditStatus, r.RejectReason, r.Note = cur.Level, cur.AuditStatus, cur.RejectReason, cur.Note
		}
	}
	return nil
}
