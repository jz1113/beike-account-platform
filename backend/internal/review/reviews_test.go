package review

import (
	"reflect"
	"testing"
)

func TestParseIDSlice(t *testing.T) {
	got := parseIDSlice("1, 2,abc,-3,0, 4")
	if !reflect.DeepEqual(got, []int64{1, 2, 4}) {
		t.Fatalf("got %v", got)
	}
	if parseIDSlice("") != nil {
		t.Fatal("empty input must return nil")
	}
}

func TestParseStringSlice(t *testing.T) {
	got := parseStringSlice(" 2026-10-01,, 2026-10-02 ")
	if !reflect.DeepEqual(got, []string{"2026-10-01", "2026-10-02"}) {
		t.Fatalf("got %v", got)
	}
}
