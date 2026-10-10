package backfill

import "strings"

// libraryHit 是一条候选键在库里的占用情况。
type libraryHit struct {
	Existing   ExistingKey
	HasKey     bool
	AccountHit bool
}

// applyLibrary 按库内占用给仍可接受的行定性。
// 已提报且键属于历史导入：捞回。未提报但已占用，或键属于其他有效账号：整行记为重复，不建账号。
func applyLibrary(rows []Row, hits map[string]libraryHit) {
	for i := range rows {
		row := &rows[i]
		if row.Outcome != outcomeAccepted {
			continue
		}
		blocked := false
		reclaim := []ExistingKey{}
		for _, key := range row.dedupKeys() {
			hit, ok := hits[hitKey(key.Platform, key.Kind, key.Key)]
			if !ok || (!hit.HasKey && !hit.AccountHit) {
				continue
			}
			history := hit.HasKey && hit.Existing.ImportKind == "HISTORY" && !hit.Existing.LiveAccount && !hit.AccountHit
			if history && row.Submitted() {
				reclaim = append(reclaim, hit.Existing)
				continue
			}
			blocked = true
		}
		if blocked {
			row.Outcome = outcomeDuplicate
			row.BrokenKept = false
			row.Reclaim = nil
			if row.Submitted() {
				row.Reason = "查重键已被其他机构的有效账号占用，未捞回"
			} else {
				row.Reason = "相同账号 ID 或主页已存在于历史查重库；未提报客户的记录不捞回"
			}
			continue
		}
		row.Reclaim = reclaim
	}
}

func (r Row) dedupKeys() []ExistingKey {
	if r.AccountID == "" || r.Platform == "" {
		return nil
	}
	keys := []ExistingKey{{Platform: r.Platform, Kind: "ID", Key: r.AccountID}}
	if r.URLKey != "" {
		keys = append(keys, ExistingKey{Platform: r.Platform, Kind: "URL", Key: r.URLKey})
	}
	return keys
}

func hitKey(platform, kind, key string) string {
	return platform + "\x00" + kind + "\x00" + key
}

func countOutcomes(rows []Row) (accepted, rejected, fileDup, libraryDup int) {
	for _, row := range rows {
		switch row.Outcome {
		case outcomeAccepted:
			accepted++
		case outcomeRejected:
			rejected++
		case outcomeDuplicate:
			if strings.HasPrefix(row.Reason, "本文件重复") {
				fileDup++
			} else {
				libraryDup++
			}
		}
	}
	return accepted, rejected, fileDup, libraryDup
}
