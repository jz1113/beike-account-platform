package platform

import "testing"

func TestSupplierGroupNo(t *testing.T) {
	got := []string{SupplierGroupNo(0), SupplierGroupNo(1), SupplierGroupNo(2), SupplierGroupNo(3), SupplierGroupNo(10)}
	want := []string{"一组", "二组", "三组", "四组", "十一组"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d got %s want %s", i, got[i], want[i])
		}
	}
}
