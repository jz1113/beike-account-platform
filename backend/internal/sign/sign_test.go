package sign

import "testing"

func TestComputeMatchesJavaSpec(t *testing.T) {
	appSecret := "7231efeff1776f10663a8c7bf7a624e5"
	staticKey := "8HqMITUN"
	params := map[string]string{
		"chapterId": "CH10001_0",
		"bookId":    "BK10001",
	}

	steps := Compute(params, appSecret, staticKey)
	if steps.JoinedStr != "bookId=BK10001&chapterId=CH10001_0" {
		t.Fatalf("排序拼接结果不符: %s", steps.JoinedStr)
	}
	if len(steps.Sign) != 32 {
		t.Fatalf("MD5 签名长度应为 32，实际为 %d", len(steps.Sign))
	}

	ok, _ := Verify(params, steps.Sign, appSecret, staticKey)
	if !ok {
		t.Fatal("合法签名校验应当通过")
	}

	badOk, _ := Verify(params, "00000000000000000000000000000000", appSecret, staticKey)
	if badOk {
		t.Fatal("错误签名校验应当被拦截")
	}
}

func TestNormalizeContentAndWordCount(t *testing.T) {
	raw := " 第一段内容 \r\n\r\n\n  第二段内容  \n"
	got := NormalizeContent(raw)
	want := "第一段内容\n\n第二段内容"
	if got != want {
		t.Fatalf("段落规范化错误: got %q, want %q", got, want)
	}
	if words := CountWords(got); words != 10 {
		t.Fatalf("字数统计错误: got %d, want 10", words)
	}
}
