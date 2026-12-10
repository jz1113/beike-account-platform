package store

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
)

// perfCacheEntry 存储带双代际版本号与过期时间的内存缓存条目
type perfCacheEntry struct {
	val       any
	dataSeq   uint64
	logSeq    uint64
	expiresAt time.Time
}

type perfFlight struct {
	done chan struct{}
	val  any
	seqD uint64
	seqL uint64
	err  error
}

// perfCache 线程安全的写代际驱动缓存（支持 singleflight 并发合并与容量上限淘汰）
type perfCache struct {
	mu      sync.RWMutex
	items   map[string]perfCacheEntry
	flights map[string]*perfFlight
	maxSize int
}

func newPerfCache(maxSize int) *perfCache {
	if maxSize <= 0 {
		maxSize = 512
	}
	return &perfCache{
		items:   make(map[string]perfCacheEntry, maxSize),
		flights: make(map[string]*perfFlight, 32),
		maxSize: maxSize,
	}
}

func (c *perfCache) evictIfNeededLocked() {
	if len(c.items) < c.maxSize {
		return
	}
	now := time.Now()
	for k, e := range c.items {
		if now.After(e.expiresAt) {
			delete(c.items, k)
		}
	}
	if len(c.items) < c.maxSize {
		return
	}
	var oldestKey string
	var oldestExp time.Time
	first := true
	for k, e := range c.items {
		if first || e.expiresAt.Before(oldestExp) {
			oldestKey = k
			oldestExp = e.expiresAt
			first = false
		}
	}
	if oldestKey != "" {
		delete(c.items, oldestKey)
	}
}

// cacheLoadData 基于业务数据写代际（忽略纯日志表写入）缓存只读查询，并发请求自动合并执行
func cacheLoadData[T any](s *Store, key string, ttl time.Duration, loader func() (T, error)) (T, error) {
	return cacheLoadWithSeq(s, key, ttl, false, loader)
}

// cacheLoadDataAndLog 同时基于业务与日志写代际缓存查询（适用于 pull_logs / system_status / dashboard_stats）
func cacheLoadDataAndLog[T any](s *Store, key string, ttl time.Duration, loader func() (T, error)) (T, error) {
	return cacheLoadWithSeq(s, key, ttl, true, loader)
}

func cacheLoadWithSeq[T any](s *Store, key string, ttl time.Duration, trackLog bool, loader func() (T, error)) (T, error) {
	if s == nil || s.cache == nil || s.db == nil {
		return loader()
	}
	c := s.cache
	curD := s.db.DataSeq()
	curL := uint64(0)
	if trackLog {
		curL = s.db.LogSeq()
	}

	now := time.Now()
	c.mu.RLock()
	if ent, ok := c.items[key]; ok && ent.dataSeq == curD && (!trackLog || ent.logSeq == curL) && now.Before(ent.expiresAt) {
		if typed, ok2 := ent.val.(T); ok2 {
			c.mu.RUnlock()
			return typed, nil
		}
	}
	c.mu.RUnlock()

	for {
		c.mu.Lock()
		curD = s.db.DataSeq()
		curL = 0
		if trackLog {
			curL = s.db.LogSeq()
		}
		now = time.Now()
		if ent, ok := c.items[key]; ok && ent.dataSeq == curD && (!trackLog || ent.logSeq == curL) && now.Before(ent.expiresAt) {
			if typed, ok2 := ent.val.(T); ok2 {
				c.mu.Unlock()
				return typed, nil
			}
		}
		if fl, inFlight := c.flights[key]; inFlight {
			c.mu.Unlock()
			<-fl.done
			if fl.err != nil {
				var zero T
				return zero, fl.err
			}
			// 若并发合并执行期间没有发生新的相关写入，直接复用合并结果
			nowD := s.db.DataSeq()
			nowL := uint64(0)
			if trackLog {
				nowL = s.db.LogSeq()
			}
			if fl.seqD == nowD && (!trackLog || fl.seqL == nowL) {
				if typed, ok2 := fl.val.(T); ok2 {
					return typed, nil
				}
			}
			// 合并期间恰巧发生新写入，重新进入循环获取最新快照
			continue
		}
		fl := &perfFlight{done: make(chan struct{})}
		c.flights[key] = fl
		c.mu.Unlock()

		var (
			val    T
			err    error
			startD uint64
			startL uint64
			endD   uint64
			endL   uint64
			loaded bool
		)
		defer func() {
			c.mu.Lock()
			delete(c.flights, key)
			if !loaded {
				fl.err = errors.New("perf cache loader panicked")
			} else {
				fl.val = val
				fl.err = err
				fl.seqD = startD
				fl.seqL = startL
				// 仅当查询成功且查询期间未发生并发写入时才写入缓存，严防脏数据入库缓存
				if err == nil && startD == endD && (!trackLog || startL == endL) {
					c.evictIfNeededLocked()
					c.items[key] = perfCacheEntry{
						val:       val,
						dataSeq:   endD,
						logSeq:    endL,
						expiresAt: time.Now().Add(ttl),
					}
				}
			}
			c.mu.Unlock()
			close(fl.done)
		}()

		startD = s.db.DataSeq()
		if trackLog {
			startL = s.db.LogSeq()
		}
		val, err = loader()
		endD = s.db.DataSeq()
		if trackLog {
			endL = s.db.LogSeq()
		}
		loaded = true
		return val, err
	}
}

// ---------- 返回值副本隔离（防止调用方修改 slice / map 污染缓存内部状态） ----------

func cloneUserPtr(u *model.User) *model.User {
	if u == nil {
		return nil
	}
	cp := *u
	cp.AllowedProjects = slices.Clone(u.AllowedProjects)
	return &cp
}

func cloneQuarkDashboardAnalytics(v model.QuarkDashboardAnalytics) model.QuarkDashboardAnalytics {
	cp := v
	cp.LevelStats = maps.Clone(v.LevelStats)
	cp.Organizations = slices.Clone(v.Organizations)
	cp.Makers = slices.Clone(v.Makers)
	return cp
}

func cloneQuarkReviewFilterOptions(v model.QuarkReviewFilterOptions) model.QuarkReviewFilterOptions {
	cp := v
	cp.Users = slices.Clone(v.Users)
	cp.Dates = slices.Clone(v.Dates)
	return cp
}

func cloneQuarkReviewDailyOrgStat(v model.QuarkReviewDailyOrgStat) model.QuarkReviewDailyOrgStat {
	cp := v
	cp.TopReasons = slices.Clone(v.TopReasons)
	return cp
}

func cloneQuarkReviewDailyStats(v model.QuarkReviewDailyStats) model.QuarkReviewDailyStats {
	cp := v
	cp.Orgs = make([]model.QuarkReviewDailyOrgStat, len(v.Orgs))
	for i := range v.Orgs {
		cp.Orgs[i] = cloneQuarkReviewDailyOrgStat(v.Orgs[i])
	}
	if v.TopRejectedOrg != nil {
		topRej := cloneQuarkReviewDailyOrgStat(*v.TopRejectedOrg)
		cp.TopRejectedOrg = &topRej
	}
	if v.TopApprovedOrg != nil {
		topApp := cloneQuarkReviewDailyOrgStat(*v.TopApprovedOrg)
		cp.TopApprovedOrg = &topApp
	}
	return cp
}

func cloneGovernanceDatabankSummary(v model.GovernanceDatabankSummary) model.GovernanceDatabankSummary {
	cp := v
	cp.ByBiz = slices.Clone(v.ByBiz)
	for i := range cp.ByBiz {
		cp.ByBiz[i].Channels = slices.Clone(cp.ByBiz[i].Channels)
	}
	return cp
}

func cloneAdminSuppliersOverview(v model.AdminSuppliersOverview) model.AdminSuppliersOverview {
	cp := v
	cp.ByBiz = slices.Clone(v.ByBiz)
	cp.Organizations = slices.Clone(v.Organizations)
	for i := range cp.Organizations {
		cp.Organizations[i].AllowedProjects = slices.Clone(cp.Organizations[i].AllowedProjects)
	}
	cp.Groups = slices.Clone(v.Groups)
	cp.Users = slices.Clone(v.Users)
	for i := range cp.Users {
		cp.Users[i].AllowedProjects = slices.Clone(cp.Users[i].AllowedProjects)
	}
	return cp
}

func cloneDashboardStats(v model.DashboardStats) model.DashboardStats {
	cp := v
	cp.Cate1Counts = maps.Clone(v.Cate1Counts)
	cp.RecentLogs = slices.Clone(v.RecentLogs)
	cp.RecentBooks = slices.Clone(v.RecentBooks)
	cp.RecentQuarkAccounts = slices.Clone(v.RecentQuarkAccounts)
	cp.RecentQuark = slices.Clone(v.RecentQuark)
	cp.RecentJdGraphic = slices.Clone(v.RecentJdGraphic)
	cp.RecentJdVideo = slices.Clone(v.RecentJdVideo)
	return cp
}
