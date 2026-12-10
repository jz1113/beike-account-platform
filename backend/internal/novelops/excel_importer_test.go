package novelops

import (
	"context"
	"net"
	"testing"
)

func TestBatchFetchUCStoresSingletonClientAndIPFilter(t *testing.T) {
	if sharedUCScrapeClient == nil || sharedUCScrapeClient.Transport != sharedUCScrapeTransport {
		t.Fatal("sharedUCScrapeClient must reuse package-level singleton sharedUCScrapeTransport")
	}

	blocked := []string{"127.0.0.1", "::1", "10.0.0.1", "172.16.0.5", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0"}
	for _, raw := range blocked {
		if !isBlockedUCScrapeIP(net.ParseIP(raw)) {
			t.Fatalf("expected IP %s to be blocked", raw)
		}
	}
	if isBlockedUCScrapeIP(net.ParseIP("1.1.1.1")) {
		t.Fatal("expected public IP 1.1.1.1 to be allowed")
	}

	res := BatchFetchUCStores(context.Background(), []ExcelBookRow{
		{RowNo: 2, BookName: "测试书", SourceURL: "https://example.com/not-uc"},
	}, 2)
	if len(res) != 1 || res[0].Source != "none" || res[0].Err != nil {
		t.Fatalf("unexpected non-UC result: %+v", res)
	}
}
