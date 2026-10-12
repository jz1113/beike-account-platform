package importjob

import (
	"strings"
	"testing"
)

func TestSingleDefaults(t *testing.T) {
	empty := singleSubmission{}
	if message := empty.applyDefaults("荭芯"); message != "" || empty.Category != "无" || empty.Reporter != "荭芯" {
		t.Fatalf("empty defaults: %+v %q", empty, message)
	}

	filled := singleSubmission{Category: "美妆", Reporter: "张三"}
	if message := filled.applyDefaults("荭芯"); message != "" || filled.Category != "美妆" || filled.Reporter != "张三" {
		t.Fatalf("filled values overwritten: %+v %q", filled, message)
	}

	longName := strings.Repeat("机", 51)
	overlong := singleSubmission{}
	if message := overlong.applyDefaults(longName); message != "机构名称超过 50 字，请手动填写提报人" {
		t.Fatalf("long org name: %q", message)
	}
}
