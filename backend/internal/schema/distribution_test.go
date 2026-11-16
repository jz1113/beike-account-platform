package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDistributionRowJSONContract(t *testing.T) {
	row := DistributionRow{
		RowNo:               1,
		Platform:            "抖音",
		AccountId:           "dy-001",
		AuditStatus:         "审核通过",
		Matched:             true,
		MatchedInternalId:   42,
		MatchedFromAccounts: true,
	}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(raw), "current_rating") {
		t.Fatalf("nil CurrentRating should be omitted: %s", raw)
	}
	var decoded DistributionRow
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.AccountId != row.AccountId || decoded.MatchedInternalId != 42 || !decoded.MatchedFromAccounts {
		t.Fatalf("round-trip mismatch: %+v", decoded)
	}
}
