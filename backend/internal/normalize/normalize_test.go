package normalize

import "testing"

func TestPlatform(t *testing.T) {
	if got := Platform(" Bilibili "); got != "B站" {
		t.Fatalf("unexpected platform: %q", got)
	}
	if !IsSupportedPlatform("抖音") || !IsSupportedPlatform("小红书") || !IsSupportedPlatform("B站") || IsSupportedPlatform("快手") {
		t.Fatal("IsSupportedPlatform returned unexpected result")
	}
}

func TestHomepageURL(t *testing.T) {
	cases := []struct {
		url, site, key string
		valid          bool
	}{
		{"https://xiaohongshu.com/user/profile/ABC/?xsec_token=123#share", "小红书", "https://www.xiaohongshu.com/user/profile/ABC", true},
		{"https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN?from_tab_name=main&vid=7676796725859749139", "抖音", "https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN", true},
		{"https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b?xsec_token=AB-3GDICTZQHlXhYM8BF6pkppkX7J39EB0ZBZeG3TEPPU=&xsec_source=pc_user", "小红书", "https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b", true},
		{"https://www.douyin.com/user/AbC", "抖音", "https://www.douyin.com/user/AbC", true},
		{"https://space.bilibili.com/12345/", "B站", "https://space.bilibili.com/12345", true},
		{"https://www.douyin.com.evil.test/user/abc", "", "", false},
		{"https://v.douyin.com/abc", "", "", false},
		{"https://www.douyin.com/video/123", "", "", false},
	}
	for _, c := range cases {
		site, key, err := HomepageURL(c.url)
		if (err == nil) != c.valid || site != c.site || key != c.key {
			t.Fatalf("%s: got (%q, %q, %v)", c.url, site, key, err)
		}
	}
}

func TestContainsEmoji(t *testing.T) {
	hasEmoji := []string{
		"黑俊❤️(六郎）",
		"黑俊❤(六郎）",
		"达人🔥",
		"✨小红书",
		"⭐精选",
		"👍点赞",
		"🎉祝贺",
		"🇨🇳中国",
		"👩‍💻开发者",
		"1️⃣第一",
		"版权©️",
	}
	for _, s := range hasEmoji {
		if !ContainsEmoji(s) {
			t.Errorf("ContainsEmoji(%q) = false, want true", s)
		}
	}
	clean := []string{
		"黑俊(六郎）",
		"张三_01【美妆】《精选》「测试」",
		"ABC-def·~!?@#&+-*/.,、，。：；",
		"こんにちは안녕하세요",
		"",
	}
	for _, s := range clean {
		if ContainsEmoji(s) {
			t.Errorf("ContainsEmoji(%q) = true, want false", s)
		}
	}
}

func TestAccountIDAndCells(t *testing.T) {
	if !IsValidAccountID("abc_123") || IsValidAccountID("a b") || IsValidAccountID("a\x00b") {
		t.Fatal("unexpected IsValidAccountID result")
	}
	if !NumericIDHasPrecisionRisk("1234567890123456") || !NumericIDHasPrecisionRisk("1.23e+15") || NumericIDHasPrecisionRisk("12345") {
		t.Fatal("unexpected NumericIDHasPrecisionRisk result")
	}
	if TrimCell([]string{"  a "}, 0) != "a" || Cell([]string{"a"}, 3) != "" {
		t.Fatal("unexpected cell helper behavior")
	}
	if !RowEmpty([]string{" ", "\t"}) || RowEmpty([]string{"", "x"}) {
		t.Fatal("unexpected RowEmpty behavior")
	}
}
