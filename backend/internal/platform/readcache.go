package platform

import (
	"strconv"
	"sync"
	"sync/atomic"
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

type dashboardSlot struct {
	key  string
	done chan struct{}
}

var (
	readGeneration atomic.Uint64
	readMu         sync.Mutex
	readCache      = map[string]readEntry{}
	staleCache     = map[string]any{}
	flights        sync.Map
	dashboardNow   *dashboardSlot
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
	WriteCacheFor(key, value, readCacheTTL)
}

// WriteCacheFor 按指定时长保留读结果。
func WriteCacheFor(key string, value any, ttl time.Duration) {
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
	readCache[key] = readEntry{value: value, expires: time.Now().Add(ttl)}
}

// ReadStale 返回最近一次成功的结果，即使新鲜缓存已经过期。
func ReadStale(key string) (any, bool) {
	readMu.Lock()
	defer readMu.Unlock()
	value, ok := staleCache[key]
	return value, ok
}

// WriteStale 记住最近一次成功结果，供下一次请求先返回。
func WriteStale(key string, value any) {
	readMu.Lock()
	defer readMu.Unlock()
	if len(staleCache) > 512 {
		for existing := range staleCache {
			if existing != key {
				delete(staleCache, existing)
				break
			}
		}
	}
	staleCache[key] = value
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

// VersionedReadKey isolates in-flight queries across a committed data change.
// A slow query can finish for its original caller without repopulating the new cache.
func VersionedReadKey(key string) string {
	return strconv.FormatUint(readGeneration.Load(), 10) + "|" + key
}

// InvalidateReadCache 在导入、终审、导出和评级修改后丢掉读缓存。
func InvalidateReadCache() {
	readMu.Lock()
	readGeneration.Add(1)
	readCache = map[string]readEntry{}
	staleCache = map[string]any{}
	readMu.Unlock()
}

// LoadDashboard 同时只计算一份看板。相同筛选等待这一次的结果，不同筛选立即返回忙。
func LoadDashboard(key string, ttl time.Duration, compute func() (any, error)) (any, error) {
	key = VersionedReadKey(key)
	if value, ok := ReadCache(key); ok {
		return value, nil
	}
	release, wait, err := acquireDashboard(key)
	if err != nil {
		return nil, err
	}
	if release == nil {
		<-wait
		if value, ok := ReadCache(key); ok {
			return value, nil
		}
		return nil, Invalid("看板正在统计，请稍后再试")
	}
	defer release()
	if value, ok := ReadCache(key); ok {
		return value, nil
	}
	value, err := compute()
	if err != nil {
		return nil, err
	}
	WriteCacheFor(key, value, ttl)
	return value, nil
}

func acquireDashboard(key string) (release func(), wait <-chan struct{}, err error) {
	readMu.Lock()
	defer readMu.Unlock()
	if dashboardNow == nil {
		done := make(chan struct{})
		dashboardNow = &dashboardSlot{key: key, done: done}
		return func() {
			readMu.Lock()
			if dashboardNow != nil && dashboardNow.done == done {
				close(done)
				dashboardNow = nil
			}
			readMu.Unlock()
		}, nil, nil
	}
	if dashboardNow.key == key {
		return nil, dashboardNow.done, nil
	}
	return nil, nil, Invalid("看板正在统计，请稍后再试")
}
