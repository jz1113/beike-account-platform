package gateway

import "testing"

func TestDeepSeekRoutingPolicies(t *testing.T) {
	tests := []struct {
		model, id                 string
		official, supported, byok bool
	}{
		{"deepseek-official:deepseek-flash", "deepseek-flash", true, true, true},
		{"deepseek-official:deepseek-v4-pro", "deepseek-v4-pro", true, true, true},
		{"deepseek-official:unknown", "unknown", true, false, true},
		{"deepseek-official:", "", true, false, true},
		{"DEEPSEEK-OFFICIAL:deepseek-flash", "DEEPSEEK-OFFICIAL:deepseek-flash", false, false, true},
		{"DEEPSEEK-FLASH-preview", "DEEPSEEK-FLASH-preview", false, false, true},
		{" deepseek-official:deepseek-flash", " deepseek-official:deepseek-flash", false, false, false},
		{"deepseek-v4-flash", "deepseek-v4-flash", false, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.model, func(t *testing.T) {
			id, official := SplitDeepSeekOfficialModel(tc.model)
			if id != tc.id || official != tc.official || IsDeepSeekOfficialModel(tc.model) != tc.official {
				t.Fatalf("split = (%q, %v), want (%q, %v)", id, official, tc.id, tc.official)
			}
			if got := SupportsDeepSeekOfficialModel(id); got != tc.supported {
				t.Fatalf("supported = %v, want %v", got, tc.supported)
			}
			if got := UsesDeepSeekBYOKDefault(tc.model); got != tc.byok {
				t.Fatalf("BYOK default = %v, want %v", got, tc.byok)
			}
		})
	}
}

func TestProviderBaseCompatibility(t *testing.T) {
	for _, tc := range []struct {
		base string
		want bool
	}{
		{"https://api.deepseek.com", true},
		{" https://api.deepseek.com/v1/// ", true},
		{"https://api.deepseek.com:443", false},
		{"https://API.DEEPSEEK.COM", false},
		{"https://api.deepseek.com.evil.test", false},
	} {
		if got := IsDeepSeekOfficialBase(tc.base); got != tc.want {
			t.Errorf("DeepSeek base %q = %v, want %v", tc.base, got, tc.want)
		}
	}
	for _, tc := range []struct{ base, nativeCatalog, textProtocol string }{
		{"https://generativelanguage.googleapis.com", "gemini", "gemini"},
		{"https://API.ANTHROPIC.COM", "anthropic", "anthropic"},
		{"https://region.googleapis.com", "", "gemini"},
		{"https://proxy.example/v1/messages", "", "anthropic"},
		{"https://api.anthropic.com.evil.test", "", "openai"},
	} {
		if got := NativeCatalogProtocol(tc.base); got != tc.nativeCatalog {
			t.Errorf("catalog %q = %q, want %q", tc.base, got, tc.nativeCatalog)
		}
		if got := ResolveTextProtocolForBase("alias", "auto", tc.base); got != tc.textProtocol {
			t.Errorf("text %q = %q, want %q", tc.base, got, tc.textProtocol)
		}
	}
}

func TestImageProtocolRouting(t *testing.T) {
	for _, tc := range []struct{ base, explicit, want string }{
		{"https://dashscope.aliyuncs.com", " OpenAI-Compatible ", "dashscope"},
		{"https://region.googleapis.com", "openai", "gemini"},
		{"https://ai.comfly.org/fal", "openai", "fal"},
		{"https://ai.comfly.org", "openai", "openai"},
		{"https://queue.fal.run:443", "", "openai"},
		{"https://dashscope.aliyuncs.com", "custom-template", "template"},
		{"https://region.googleapis.com", "qianwen", "dashscope"},
	} {
		if got := ResolveImageProtocol(tc.base, tc.explicit); got != tc.want {
			t.Errorf("image %s/%s = %s, want %s", tc.base, tc.explicit, got, tc.want)
		}
	}
}

func TestOfficialImageOriginIsStricterThanAdapterHost(t *testing.T) {
	for _, tc := range []struct {
		base           string
		origin, family bool
	}{
		{"https://API.OPENAI.COM:443/v1", true, true},
		{"https://api.openai.com:8443", false, true},
		{"https://api.openai.com/v1?key=value", false, true},
		{"https://proxy.api.openai.com", false, true},
		{"https://api.openai.com.evil.test", false, false},
	} {
		if got := IsOpenAIImageOrigin(tc.base); got != tc.origin {
			t.Errorf("origin %q = %v, want %v", tc.base, got, tc.origin)
		}
		if got := IsOpenAIImageBase(tc.base); got != tc.family {
			t.Errorf("family %q = %v, want %v", tc.base, got, tc.family)
		}
	}
}

func TestComflyHostPoliciesPreserveReservedSubdomains(t *testing.T) {
	for _, tc := range []struct {
		host                 string
		image, video, direct bool
	}{
		{"comfly.org", true, true, true},
		{"ai.comfly.org", true, true, true},
		{"AI.COMFLY.ORG", true, true, false},
		{"Aİ.COMFLY.ORG", true, false, false},
		{"relay.comfly.org", true, false, false},
		{"comfly.org.evil.test", false, false, false},
	} {
		base := "https://" + tc.host
		if img, vid, direct := IsComflyImageBase(base), IsComflyVideoBase(base), IsComflyRootOrAIHost(tc.host); img != tc.image || vid != tc.video || direct != tc.direct {
			t.Errorf("%q: got %v/%v/%v, want %v/%v/%v", tc.host, img, vid, direct, tc.image, tc.video, tc.direct)
		}
	}
}
