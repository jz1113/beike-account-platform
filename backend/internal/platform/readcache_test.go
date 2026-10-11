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
