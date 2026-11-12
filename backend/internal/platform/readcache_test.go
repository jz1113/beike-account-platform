package platform

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadCacheExpiresAndClears(t *testing.T) {
	InvalidateReadCache()
	WriteCache("dash", 7)
	got, ok := ReadCache("dash")
	if !ok || got.(int) != 7 {
		t.Fatalf("cache miss: %v %v", got, ok)
	}
	InvalidateReadCache()
	if _, ok = ReadCache("dash"); ok {
		t.Fatal("cache still present after invalidation")
	}
}

func TestLoadDashboardRejectsOtherFilterAndCaches(t *testing.T) {
	InvalidateReadCache()
	started := make(chan struct{})
	releaseHold := make(chan struct{})
	var calls atomic.Int32
	var group sync.WaitGroup
	group.Add(2)
	go func() {
		defer group.Done()
		got, err := LoadDashboard("dash-a", time.Minute, func() (any, error) {
			calls.Add(1)
			close(started)
			<-releaseHold
			return 1, nil
		})
		if err != nil || got.(int) != 1 {
			t.Errorf("owner %v %v", got, err)
		}
	}()
	<-started
	go func() {
		defer group.Done()
		got, err := LoadDashboard("dash-a", time.Minute, func() (any, error) {
			calls.Add(1)
			return 9, nil
		})
		if err != nil || got.(int) != 1 {
			t.Errorf("same filter %v %v", got, err)
		}
	}()
	_, err := LoadDashboard("dash-b", time.Minute, func() (any, error) {
		t.Errorf("other filter should not compute")
		return 2, nil
	})
	if err == nil || err.Error() != "看板正在统计，请稍后再试" {
		t.Fatalf("other filter: %v", err)
	}
	close(releaseHold)
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("compute ran %d times", calls.Load())
	}
	got, err := LoadDashboard("dash-a", time.Minute, func() (any, error) {
		t.Fatal("cached dashboard recomputed")
		return nil, nil
	})
	if err != nil || got.(int) != 1 {
		t.Fatalf("cache %v %v", got, err)
	}
}

func TestReadStaleSurvivesFreshExpiry(t *testing.T) {
	InvalidateReadCache()
	WriteCacheFor("total", 4, time.Millisecond)
	WriteStale("total", 4)
	time.Sleep(5 * time.Millisecond)
	if _, ok := ReadCache("total"); ok {
		t.Fatal("fresh cache should expire")
	}
	got, ok := ReadStale("total")
	if !ok || got.(int) != 4 {
		t.Fatalf("stale %v %v", got, ok)
	}
	InvalidateReadCache()
	if _, ok = ReadStale("total"); ok {
		t.Fatal("stale still present")
	}
}

func TestLoadOrComputeRunsOnce(t *testing.T) {
	InvalidateReadCache()
	var calls atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 32; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			got, err := LoadOrCompute("once", func() (any, error) {
				calls.Add(1)
				time.Sleep(20 * time.Millisecond)
				return 3, nil
			})
			if err != nil || got.(int) != 3 {
				t.Errorf("result %v %v", got, err)
			}
		}()
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("compute ran %d times", calls.Load())
	}
}

func TestInvalidationDuringSlowRead(t *testing.T) {
	for _, dashboard := range []bool{false, true} {
		started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		read := func(compute func() (any, error)) (any, error) {
			if dashboard {
				return LoadDashboard("race", time.Minute, compute)
			}
			return LoadOrCompute(VersionedReadKey("race"), compute)
		}
		InvalidateReadCache()
		go func() { defer close(done); read(func() (any, error) { close(started); <-finish; return 1, nil }) }()
		<-started
		InvalidateReadCache()
		if !dashboard {
			v, e := read(func() (any, error) { return 2, nil })
			if e != nil || v != 2 {
				t.Errorf("new request joined stale count: %v, %v", v, e)
			}
		}
		close(finish)
		<-done
		v, e := read(func() (any, error) { return 2, nil })
		if e != nil || v != 2 {
			t.Fatalf("in-flight result repopulated current cache: %v, %v", v, e)
		}
	}
}
