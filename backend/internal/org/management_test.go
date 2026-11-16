package org

import "testing"

func TestSameOptionalID(t *testing.T) {
	a, b, c := int64(10), int64(10), int64(20)
	if !sameOptionalID(nil, nil) {
		t.Fatal("both nil should match")
	}
	if sameOptionalID(&a, nil) || sameOptionalID(nil, &a) {
		t.Fatal("nil and non-nil should differ")
	}
	if !sameOptionalID(&a, &b) || sameOptionalID(&a, &c) {
		t.Fatal("pointer value comparison failed")
	}
}

func TestHistoryConditions(t *testing.T) {
	where, args := historyConditions(42, "ACCEPTED", "抖音", "测试")
	if len(args) != 4 || args[0] != int64(42) || args[1] != "ACCEPTED" || args[2] != "抖音" || args[3] != "%测试%" {
		t.Fatalf("unexpected args: %#v", args)
	}
	if where == "" {
		t.Fatal("expected non-empty where clause")
	}
}
