package platform

import (
	"testing"
	"time"
)

func TestParseDayRange(t *testing.T) {
	start, end, err := ParseDayRange("2026-10-01", "2026-10-03")
	if err != nil || start == nil || end == nil {
		t.Fatalf("valid range rejected: %v", err)
	}
	if !end.Equal(time.Date(2026, 10, 4, 0, 0, 0, 0, Beijing)) {
		t.Fatalf("end should be exclusive next day, got %v", end)
	}
	if s, e, err := ParseDayRange("", ""); err != nil || s != nil || e != nil {
		t.Fatal("empty range must be open-ended")
	}
	for _, c := range [][2]string{{"2026-13-01", ""}, {"", "bad"}, {"2026-10-05", "2026-10-01"}} {
		if _, _, err := ParseDayRange(c[0], c[1]); err == nil {
			t.Fatalf("range %v should be rejected", c)
		}
	}
}

func TestUserRoles(t *testing.T) {
	cases := []struct {
		role           string
		global, manage bool
	}{
		{RoleSuperAdmin, true, true},
		{RoleOrgAdmin, false, true},
		{RoleOperator, false, false},
		{"BEIKE_ADMIN", false, false}, // 已退役角色不再拥有任何权限
	}
	for _, c := range cases {
		u := User{Role: c.role}
		if u.Global() != c.global || u.Manage() != c.manage {
			t.Fatalf("%s: global=%v manage=%v", c.role, u.Global(), u.Manage())
		}
		if (RequireSuper(u) == nil) != c.global {
			t.Fatalf("%s: RequireSuper mismatch", c.role)
		}
	}
}
