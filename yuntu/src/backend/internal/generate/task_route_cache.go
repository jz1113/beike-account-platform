package generate

import (
	"strings"
	"sync"
)

const (
	maxVideoQueryCacheEntries    = 512
	maxImageTemplateCacheEntries = 512
	maxSeedanceAssetCacheEntries = 1024
)

type boundedOrderItem struct {
	key any
	seq uint64
}

type boundedSyncOrder struct {
	mu      sync.Mutex
	seq     uint64
	latest  map[any]uint64
	entries []boundedOrderItem
}

// storeBoundedSyncMap 在保留 sync.Map 并发读语义的前提下限制缓存条目上限，防止长期运行进程内存无限增长。
func storeBoundedSyncMap(target *sync.Map, order *boundedSyncOrder, maxEntries int, key, value any) {
	if maxEntries <= 0 {
		target.Store(key, value)
		return
	}
	order.mu.Lock()
	defer order.mu.Unlock()
	if order.latest == nil {
		order.latest = make(map[any]uint64)
	}
	order.seq++
	seq := order.seq
	order.latest[key] = seq
	order.entries = append(order.entries, boundedOrderItem{key: key, seq: seq})
	target.Store(key, value)

	// 先弹出队首已失效的旧序号条目，再按 FIFO 淘汰超出上限的最早键；若重复覆盖累积过多则原地压缩。
	for len(order.entries) > 0 {
		head := order.entries[0]
		if cur, ok := order.latest[head.key]; !ok || cur != head.seq {
			copy(order.entries, order.entries[1:])
			order.entries[len(order.entries)-1] = boundedOrderItem{}
			order.entries = order.entries[:len(order.entries)-1]
			continue
		}
		if len(order.latest) <= maxEntries {
			break
		}
		copy(order.entries, order.entries[1:])
		order.entries[len(order.entries)-1] = boundedOrderItem{}
		order.entries = order.entries[:len(order.entries)-1]
		delete(order.latest, head.key)
		target.Delete(head.key)
	}
	if len(order.entries) > maxEntries*2 {
		kept := order.entries[:0]
		for _, item := range order.entries {
			if cur, ok := order.latest[item.key]; ok && cur == item.seq {
				kept = append(kept, item)
			}
		}
		for i := len(kept); i < len(order.entries); i++ {
			order.entries[i] = boundedOrderItem{}
		}
		order.entries = kept
	}
}

var (
	videoQueries      sync.Map
	videoQueriesOrder boundedSyncOrder
)

func rememberVideoQuery(base, taskID, template string) {
	storeBoundedSyncMap(&videoQueries, &videoQueriesOrder, maxVideoQueryCacheEntries, strings.TrimRight(base, "/")+":"+taskID, template)
}

func videoQueryTemplate(base, taskID string) string {
	value, ok := videoQueries.Load(strings.TrimRight(base, "/") + ":" + taskID)
	if !ok {
		return ""
	}
	text, _ := value.(string)
	return text
}
