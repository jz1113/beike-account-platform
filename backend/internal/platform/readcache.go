package platform

import (
	"sync"
	"time"
)

const readCacheTTL = 10 * time.Second

type readEntry struct {
	value   any
	expires time.Time
}

type readFlight struct {
	done chan struct{}
	val  any
	err  error
}

var (
	readMu    sync.Mutex
	readCache = map[string]readEntry{}
	flights   sync.Map
)

// ReadCache 返回尚未过期的看板或列表总数。
func ReadCache(key string) (any, bool) {
	readMu.Lock()
	defer readMu.Unlock()
	entry, ok := readCache[key]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.value, true
}

// WriteCache 把读结果保留 10 秒。相同筛选的并发点击共用这一份。
func WriteCache(key string, value any) {
	readMu.Lock()
	defer readMu.Unlock()
	if len(readCache) > 512 {
		now := time.Now()
		for k, entry := range readCache {
			if now.After(entry.expires) {
				delete(readCache, k)
			}
		}
	}
	readCache[key] = readEntry{value: value, expires: time.Now().Add(readCacheTTL)}
}

// LoadOrCompute 让同一键的并发请求只计算一次，其余等待这一次的结果。
func LoadOrCompute(key string, compute func() (any, error)) (any, error) {
	if value, ok := ReadCache(key); ok {
		return value, nil
	}
	flight := &readFlight{done: make(chan struct{})}
	actual, loaded := flights.LoadOrStore(key, flight)
	if loaded {
		existing := actual.(*readFlight)
		<-existing.done
		return existing.val, existing.err
	}
	defer func() {
		close(flight.done)
		flights.Delete(key)
	}()
	if value, ok := ReadCache(key); ok {
		flight.val = value
		return value, nil
	}
	flight.val, flight.err = compute()
	if flight.err == nil {
		WriteCache(key, flight.val)
	}
	return flight.val, flight.err
}

// InvalidateReadCache 在导入、终审、导出和评级修改后丢掉读缓存。
func InvalidateReadCache() {
	readMu.Lock()
	readCache = map[string]readEntry{}
	readMu.Unlock()
}
