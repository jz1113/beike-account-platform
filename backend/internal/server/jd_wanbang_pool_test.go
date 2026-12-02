package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestJdWanbangPoolRoundRobinAcrossFiveHosts(t *testing.T) {
	const hostCount = 5
	servers := make([]*httptest.Server, hostCount)
	hits := make([]atomic.Int32, hostCount)
	hosts := make([]string, hostCount)

	sampleItem := map[string]any{
		"error_code": "0000",
		"item": map[string]any{
			"num_iid":   "100065130876",
			"title":     "探路蜂户外强光头灯",
			"price":     "79.9",
			"brand":     "探路蜂",
			"shop_name": "探路蜂官方旗舰店",
			"cat_name":  "户外照明",
			"pic_url":   "//img10.360buyimg.com/n1/s450x450_jfs/t1/100/1/main01.jpg",
			"item_imgs": []any{
				map[string]any{"url": "https://img14.360buyimg.com/n0/jfs/t1/100/2/main02.jpg"},
			},
			"prop_imgs": map[string]any{
				"prop_img": []any{
					map[string]any{"properties": "1:1", "url": "https://img11.360buyimg.com/n1/jfs/t1/100/3/sku01.jpg"},
				},
			},
			"props_list": map[string]any{
				"1:1": "颜色:暗夜黑",
				"2:1": "尺码:均码",
			},
			"skus": map[string]any{
				"sku": []any{
					map[string]any{
						"sku_id":          "100065130876",
						"properties":      "1:1;2:1",
						"properties_name": "1:1:颜色:暗夜黑;2:1:尺码:均码",
					},
				},
			},
			"desc": `<div><img src="https://img10.360buyimg.com/imgzone/blank.gif"/><img src="https://img10.360buyimg.com/s54x54_jfs/t1/icon.png"/><img data-lazyload="//img30.360buyimg.com/sku/jfs/t1/100/4/detail01.jpg"/></div>`,
		},
	}

	for i := 0; i < hostCount; i++ {
		idx := i
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits[idx].Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(sampleItem)
		}))
		defer srv.Close()
		servers[idx] = srv
		hosts[idx] = srv.Listener.Addr().String()
	}

	pool := newJdWanbangGatewayPool(hosts, "http", servers[0].Client())
	ctx := withJdSingleWanbangAttempt(context.Background())

	for reqIdx := 0; reqIdx < 10; reqIdx++ {
		item, status, err := pool.CollectJdProduct(ctx, "100065130876", "test-key", "test-secret", false)
		if err != nil || status != http.StatusOK || item == nil {
			t.Fatalf("第 %d 次轮询采集失败: status=%d err=%v", reqIdx+1, status, err)
		}
		if reqIdx == 0 {
			if item.CollectedTitle != "探路蜂户外强光头灯" || item.Brand != "探路蜂" || item.ShopName != "探路蜂官方旗舰店" {
				t.Fatalf("商详基础字段解析异常: %+v", item)
			}
			if len(item.MainImages) != 2 || len(item.SkuImages) != 1 || len(item.DetailImages) != 1 {
				t.Fatalf("图片分组去重或过滤异常: main=%v sku=%v detail=%v", item.MainImages, item.SkuImages, item.DetailImages)
			}
			if item.Props["颜色"] != "暗夜黑" || item.Props["尺码"] != "均码" {
				t.Fatalf("SKU 规格合并至 Props 异常: %+v", item.Props)
			}
			if item.SkuSpecs["100065130876"]["颜色"] != "暗夜黑" {
				t.Fatalf("SkuSpecs 解析异常: %+v", item.SkuSpecs)
			}
		}
	}

	for i := 0; i < hostCount; i++ {
		if got := hits[i].Load(); got != 2 {
			t.Fatalf("5 节点轮询分配不均衡: node[%d] hits=%d, want 2", i, got)
		}
	}
}

func TestJdWanbangPoolRateLimitFailoverAndExponentialBackoff(t *testing.T) {
	var hits [3]atomic.Int32

	s0 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[0].Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error_code":"4008","reason":"请求次数频繁，请稍后再试"}`))
	}))
	defer s0.Close()

	s1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[1].Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit"}`))
	}))
	defer s1.Close()

	s2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[2].Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error_code":"0000","item":{"num_iid":"100065130877","title":"健步跑步鞋","price":"199","pic_url":"https://img10.360buyimg.com/n0/jfs/t1/200/1/shoe.jpg"}}`))
	}))
	defer s2.Close()

	hosts := []string{
		s0.Listener.Addr().String(),
		s1.Listener.Addr().String(),
		s2.Listener.Addr().String(),
	}
	pool := newJdWanbangGatewayPool(hosts, "http", s0.Client())

	// 不带 singleShot 标记时，自动从 4008/429 频控节点容灾切换到第 3 个健康节点
	item, status, err := pool.CollectJdProduct(context.Background(), "100065130877", "k", "s", true)
	if err != nil || status != http.StatusOK || item == nil {
		t.Fatalf("跨节点频控容灾切换应成功，实际 status=%d err=%v", status, err)
	}
	if hits[0].Load() != 1 || hits[1].Load() != 1 || hits[2].Load() != 1 {
		t.Fatalf("期望依次探测 3 个节点并切换成功，实际命中=%d,%d,%d", hits[0].Load(), hits[1].Load(), hits[2].Load())
	}

	nowMs := time.Now().UnixMilli()
	if pool.nodes[0].cooldownUntilMs.Load() <= nowMs || pool.nodes[1].cooldownUntilMs.Load() <= nowMs {
		t.Fatalf("触发频控的节点 0/1 应进入指数冷却避让")
	}

	// 单次请求模式下也应优先跳过冷却中节点，直接命中健康的节点 2
	item2, status2, err2 := pool.CollectJdProduct(withJdSingleWanbangAttempt(context.Background()), "100065130877", "k", "s", false)
	if err2 != nil || status2 != http.StatusOK || item2 == nil {
		t.Fatalf("冷却避让后应直接命中健康节点成功: status=%d err=%v", status2, err2)
	}
	if hits[2].Load() != 2 || hits[0].Load() != 1 || hits[1].Load() != 1 {
		t.Fatalf("冷却中的节点不应被再次选中，实际命中=%d,%d,%d", hits[0].Load(), hits[1].Load(), hits[2].Load())
	}

	// 验证生产模式标准 2^n 指数退避曲线（1s -> 2s -> 4s -> 8s -> 16s -> 30s 封顶）
	expectedBaseSec := []int{1, 2, 4, 8, 16, 30, 30}
	for i, expSec := range expectedBaseSec {
		got := computeJdCollectExponentialBackoff(i+1, 0, http.StatusTooManyRequests, true)
		minD := time.Duration(expSec) * time.Second
		maxD := minD + 500*time.Millisecond
		if got < minD || got >= maxD {
			t.Fatalf("第 %d 次频控指数退避超出预期区间 [%v, %v): 实际=%v", i+1, minD, maxD, got)
		}
	}
}
