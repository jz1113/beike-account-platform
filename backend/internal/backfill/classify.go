package backfill

import (
	"sort"
	"strings"
)

// libraryHit 是一条候选键在库里的占用情况。
type libraryHit struct {
	Existing    ExistingKey
	HasKey      bool
	AccountHit  bool
	KeyOrg      string
	AccountOrgs []string
}

// applyLibrary 按库内占用给仍可接受的行定性。
// 已提报且键属于历史导入：捞回。未提报但已占用，或键属于其他有效账号：整行记为重复，不建账号。
// reclaimBlank 为真时，未提报、未被内审驳回、且只命中可捞回历史键的行，按上传日期「/」视为已提报后再捞回。
func applyLibrary(rows []Row, hits map[string]libraryHit, reclaimBlank bool) {
	for i := range rows {
		row := &rows[i]
		if row.Outcome != outcomeAccepted {
			continue
		}
		blankEligible := reclaimBlank && !row.Submitted() && !row.InternalRejected && row.SubmitOK
		blocked := false
		reclaim := []ExistingKey{}
		orgs := map[string]bool{}
		for _, key := range row.dedupKeys() {
			hit, ok := hits[hitKey(key.Platform, key.Kind, key.Key)]
			if !ok || (!hit.HasKey && !hit.AccountHit) {
				continue
			}
			history := hit.HasKey && hit.Existing.ImportKind == "HISTORY" && !hit.Existing.LiveAccount && !hit.AccountHit
			if history && (row.Submitted() || blankEligible) {
				reclaim = append(reclaim, hit.Existing)
				continue
			}
			blocked = true
			if hit.AccountHit {
				for _, name := range hit.AccountOrgs {
					orgs[name] = true
				}
				continue
			}
			if hit.KeyOrg != "" {
				orgs[hit.KeyOrg] = true
			}
		}
		if blocked {
			row.Outcome = outcomeDuplicate
			row.BrokenKept = false
			row.Reclaim = nil
			row.BlockOrgs = orgNames(orgs)
			suffix := ""
			if len(row.BlockOrgs) > 0 {
				suffix = "（" + strings.Join(row.BlockOrgs, "、") + "）"
			}
			if row.Submitted() {
				row.Reason = "查重键已被其他机构的有效账号占用，未捞回" + suffix
			} else {
				row.Reason = "相同账号 ID 或主页已存在于历史查重库；未提报客户的记录不捞回" + suffix
			}
			continue
		}
		if blankEligible && len(reclaim) > 0 {
			row.UploadDate = row.SubmitDate
			row.UploadOK = true
			row.SlashAsSubmit = true
			row.BlankReclaimed = true
		}
		row.Reclaim = reclaim
	}
}

func orgNames(orgs map[string]bool) []string {
	out := make([]string, 0, len(orgs))
	for name := range orgs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func stringIn(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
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
