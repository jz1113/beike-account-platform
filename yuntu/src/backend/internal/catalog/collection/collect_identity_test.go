package collection

import (
	"beike.local/cloud/src/backend/internal/platform/database"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedCollectionRequiresOriginalProductOrSKU(t *testing.T) {
	const id = "1234567"
	ctx := context.Background()
	const photo = "https://img.alicdn.com/a.jpg"
	for _, tc := range []struct {
		name, detail string
		wantStatus   int
	}{
		{"legacy SKU", `{"main":["https://img.alicdn.com/a.jpg"],"variantMetadata":{"version":1,"variants":[{"id":"color","label":"Blue","skuIds":["1234567"]}]}}`, 200},
		{"request only", `{"main":["https://img.alicdn.com/a.jpg"],"variantMetadata":{"version":1,"requestedSkuId":"1234567","selectedVariantId":"color","variants":[]}}`, 409},
		{"different SKU", `{"main":["https://img.alicdn.com/a.jpg"],"skuSpecs":{"8888888":{"color":"blue"}}}`, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openCollectDB(t)
			key, unlock, err := database.LockCollection(ctx, "product:jd:"+id)
			if err != nil {
				t.Fatal(err)
			}
			unlock()
			if err = database.SaveCollection(ctx, db, key, map[string]string{"Title": "原采集商品", "Cover": photo, "Detail": tc.detail}, 0); err != nil {
				t.Fatal(err)
			}
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
			defer srv.Close()
			result := collectForTest(ctx, db, "new-space", map[string]any{"url": id}, "key", "secret", redirectCollector(t, srv))
			var copies, cached int
			if err = db.QueryRow(`SELECT COUNT(*) FROM Product WHERE workspaceId='new-space'`).Scan(&copies); err != nil {
				t.Fatal(err)
			}
			if err = db.QueryRow(`SELECT COUNT(*) FROM CollectionCache`).Scan(&cached); err != nil {
				t.Fatal(err)
			}
			if result.Status != tc.wantStatus || calls != 0 || (copies == 1) != (tc.wantStatus == 200) || cached != 1 {
				t.Fatalf("status=%d calls=%d copies=%d shared=%d", result.Status, calls, copies, cached)
			}
		})
	}
	db := openCollectDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"item":{"title":"仅工作区商品","pic_url":"https://img.alicdn.com/a.jpg"}}`)
	}))
	defer srv.Close()
	result := collectForTest(ctx, db, "owner", map[string]any{"url": id}, "key", "secret", redirectCollector(t, srv))
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM CollectionCache`).Scan(&count); err != nil || count != 0 || result.Status != 200 {
		t.Fatalf("unidentified fresh product shared=%d status=%d err=%v", count, result.Status, err)
	}
	again := collectForTest(ctx, db, "owner", map[string]any{"url": id}, "", "", nil)
	if again.Status != 200 {
		t.Fatalf("workspace record was lost: %+v", again)
	}
}

func TestMismatchedCollectionIsNotSharedOrSaved(t *testing.T) {
	db := openCollectDB(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"item":{"num_iid":"9999999","title":"另一个商品","pic_url":"https://img.alicdn.com/a.jpg"}}`)
	}))
	defer srv.Close()
	result := collectForTest(context.Background(), db, "test", map[string]any{"platform": "taobao", "url": "https://item.taobao.com/item.htm?id=1234567"}, "key", "secret", redirectCollector(t, srv))
	var stored int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM Product)+(SELECT COUNT(*) FROM CollectionCache)`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if result.Status != 502 || calls != 1 || stored != 0 {
		t.Fatalf("identity mismatch: status=%d calls=%d written=%d", result.Status, calls, stored)
	}
}
