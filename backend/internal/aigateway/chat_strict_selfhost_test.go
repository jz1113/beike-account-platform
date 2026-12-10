package aigateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestInvokeMultimodalChatStrictSelfHostNeverFallsBackToPaidSite(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "chat_strict.db"), DataDir: dir})
	if err != nil {
		t.Fatalf("init store failed: %v", err)
	}
	defer st.Close()

	var paidHits, selfHostHits atomic.Int32
	paidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paidHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"paid response"}}]}`))
	}))
	defer paidGW.Close()

	selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHostHits.Add(1)
		http.Error(w, "self-host internal error", http.StatusInternalServerError)
	}))
	defer selfHostGW.Close()

	paidSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "商业付费对话站",
		BaseURL:         paidGW.URL,
		APIKey:          "sk-paid-chat",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"minimax-h3-image"},
		AllowAnyModel:   true,
		Priority:        200,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save paid site failed: %v", err)
	}
	selfHostSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "自建故障站",
		BaseURL:         selfHostGW.URL,
		APIKey:          "none",
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        100,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save self-host site failed: %v", err)
	}

	// 1. 自建站返回 500 时，StrictSelfHost 必须报错并绝不回退至高优先级商业付费站
	_, err = InvokeMultimodalChat(context.Background(), st, ChatInvokeRequest{
		Model:          "minimax-h3-image",
		Prompt:         "严格自建隔离测试",
		SiteID:         selfHostSiteID,
		StrictSelfHost: true,
		ExcludeSiteIDs: []int64{paidSiteID},
		ProjectKey:     "jd_graphic",
		ScopeType:      "project",
	})
	if err == nil {
		t.Fatal("自建站返回 500 时 InvokeMultimodalChat 应返回错误，但得到 nil")
	}
	if selfHostHits.Load() == 0 {
		t.Fatal("期望先尝试自建站，实际 selfHostHits=0")
	}
	if paidHits.Load() != 0 {
		t.Fatalf("StrictSelfHost 模式下商业付费站必须收到 0 次调用，实际=%d", paidHits.Load())
	}

	// 2. 当所有自建站均被 ExcludeSiteIDs 排除时，必须直接报错阻断且不访问商业站
	_, err = InvokeMultimodalChat(context.Background(), st, ChatInvokeRequest{
		Model:          "minimax-h3-image",
		Prompt:         "排除全部自建站测试",
		StrictSelfHost: true,
		ExcludeSiteIDs: []int64{selfHostSiteID},
		ProjectKey:     "jd_graphic",
		ScopeType:      "project",
	})
	if err == nil {
		t.Fatal("排除全部自建站时应直接报错阻断")
	}
	if paidHits.Load() != 0 {
		t.Fatalf("排除全部自建站后商业付费站仍应收到 0 次调用，实际=%d", paidHits.Load())
	}
}
