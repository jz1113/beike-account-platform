package aigateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestFilterExcludedSitesAndSingleSiteFallback(t *testing.T) {
	candidates := []model.AiProviderSite{
		{ID: 10, Name: "SiteA"},
		{ID: 20, Name: "SiteB"},
		{ID: 30, Name: "SiteC"},
	}

	// 1. 多站点排除 SiteA 后应保留 SiteB 与 SiteC
	got := filterExcludedSites(candidates, []int64{10})
	if len(got) != 2 || got[0].ID != 20 || got[1].ID != 30 {
		t.Fatalf("排除 SiteA 后结果不符合预期: %+v", got)
	}

	// 2. 排除所有站点时必须保留原候选列表兜底，绝不返回空切片
	allExcluded := filterExcludedSites(candidates, []int64{10, 20, 30})
	if len(allExcluded) != 3 || allExcluded[0].ID != 10 {
		t.Fatalf("全排除时应保留原候选列表兜底: %+v", allExcluded)
	}

	// 3. 单站点模型即使在 ExcludeSiteIDs 中也必须允许原站重试
	single := []model.AiProviderSite{{ID: 99, Name: "OnlySite"}}
	singleFallback := filterExcludedSites(single, []int64{99})
	if len(singleFallback) != 1 || singleFallback[0].ID != 99 {
		t.Fatalf("单站点兜底失败: %+v", singleFallback)
	}

	// 4. 非正数或空排除列表直接原样返回
	unchanged := filterExcludedSites(candidates, []int64{0, -1})
	if len(unchanged) != 3 {
		t.Fatalf("无效排除 ID 不应过滤任何站点: %+v", unchanged)
	}
}

func TestSubmitImageGenerationExcludeSiteIDsFailover(t *testing.T) {
	var hitsA atomic.Int32
	var hitsB atomic.Int32

	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsA.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example.com/site-a.png"}]}`))
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example.com/site-b.png"}]}`))
	}))
	defer srvB.Close()

	// 1. 多站点场景：排除高优先级的站点 A，应自动切换到备选站点 B
	stMulti := openTestStore(t)
	siteAID, err := stMulti.SaveAiProviderSite(model.AiProviderSite{
		Name:            "RelayA",
		BaseURL:         srvA.URL,
		APIKey:          "sk-test-a",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2"},
		Priority:        100,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite A 失败: %v", err)
	}
	siteBID, err := stMulti.SaveAiProviderSite(model.AiProviderSite{
		Name:            "RelayB",
		BaseURL:         srvB.URL,
		APIKey:          "sk-test-b",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2"},
		Priority:        90,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite B 失败: %v", err)
	}

	taskMulti, err := SubmitImageGeneration(context.Background(), stMulti, ImageInvokeRequest{
		Model:          "gpt-image-2",
		Prompt:         "实拍运动外套",
		AspectRatio:    "3:4",
		ExcludeSiteIDs: []int64{siteAID},
		DisablePE:      true,
	})
	if err != nil {
		t.Fatalf("多站点排除故障站后提交失败: %v", err)
	}
	if taskMulti.SiteID != siteBID {
		t.Fatalf("期望路由至站点 B(%d)，实际命中站点 %d", siteBID, taskMulti.SiteID)
	}
	if hitsA.Load() != 0 || hitsB.Load() != 1 {
		t.Fatalf("期望 A 命中 0 次、B 命中 1 次，实际 A=%d B=%d", hitsA.Load(), hitsB.Load())
	}

	// 2. 单站点兜底场景：唯一站点在 ExcludeSiteIDs 内时仍保留原站重试，绝不报错空站点
	stSingle := openTestStore(t)
	onlyID, err := stSingle.SaveAiProviderSite(model.AiProviderSite{
		Name:            "OnlyRelayA",
		BaseURL:         srvA.URL,
		APIKey:          "sk-test-only",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2"},
		Priority:        100,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite Only 失败: %v", err)
	}

	taskSingle, err := SubmitImageGeneration(context.Background(), stSingle, ImageInvokeRequest{
		Model:          "gpt-image-2",
		Prompt:         "实拍运动外套",
		AspectRatio:    "3:4",
		ExcludeSiteIDs: []int64{onlyID},
		DisablePE:      true,
	})
	if err != nil {
		t.Fatalf("单站点兜底不应报错，实际错误: %v", err)
	}
	if taskSingle.SiteID != onlyID || hitsA.Load() != 1 {
		t.Fatalf("单站点兜底应允许原站重试: siteID=%d (want %d), hitsA=%d", taskSingle.SiteID, onlyID, hitsA.Load())
	}
}
