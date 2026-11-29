package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxIdleRW = 4
	maxIdleRO = 8
)

type poolKey struct {
	path     string
	readOnly bool
}

type dbPool struct {
	key     poolKey
	dsn     string
	writeCh chan struct{}

	walMu  sync.Mutex
	walSet bool

	mu     sync.Mutex
	stat   os.FileInfo
	idle   []*rawPooledConn
	closed bool
}

type rawPooledConn struct {
	conn driver.Conn
}

var (
	sqliteDriverOnce sync.Once
	sqliteBaseDriver driver.Driver
	sqliteDriverErr  error

	poolsMu sync.Mutex
	pools   = map[poolKey]*dbPool{}
)

func baseSQLiteDriver() (driver.Driver, error) {
	sqliteDriverOnce.Do(func() {
		probe, err := sql.Open("sqlite", "")
		if err != nil {
			sqliteDriverErr = err
			return
		}
		sqliteBaseDriver = probe.Driver()
		_ = probe.Close()
	})
	return sqliteBaseDriver, sqliteDriverErr
}

func normalizePoolPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || strings.HasPrefix(trimmed, "file:") {
		return trimmed
	}
	return filepath.Clean(trimmed)
}

func getPool(path string, readOnly bool, options string) (*dbPool, error) {
	if _, err := baseSQLiteDriver(); err != nil {
		return nil, err
	}
	norm := normalizePoolPath(path)
	key := poolKey{path: norm, readOnly: readOnly}
	dsn := SQLiteDSN(path, options)

	poolsMu.Lock()
	defer poolsMu.Unlock()
	if existing, ok := pools[key]; ok {
		existing.mu.Lock()
		closed := existing.closed
		existing.mu.Unlock()
		if !closed {
			return existing, nil
		}
	}
	p := &dbPool{
		key: key,
		dsn: dsn,
	}
	if !readOnly {
		p.writeCh = make(chan struct{}, 1)
	}
	pools[key] = p
	return p, nil
}

// ClosePath 关闭指定数据库路径上的所有空闲连接池句柄，便于维护操作或测试清理。
func ClosePath(path string) {
	norm := normalizePoolPath(path)
	if norm == "" {
		return
	}
	poolsMu.Lock()
	var targets []*dbPool
	for _, readOnly := range []bool{false, true} {
		k := poolKey{path: norm, readOnly: readOnly}
		if p, ok := pools[k]; ok {
			delete(pools, k)
			targets = append(targets, p)
		}
	}
	poolsMu.Unlock()
	for _, p := range targets {
		p.closeIdle()
	}
}

// CloseAll 在服务退出阶段释放进程内全部空闲 SQLite 连接。
func CloseAll() {
	poolsMu.Lock()
	targets := make([]*dbPool, 0, len(pools))
	for k, p := range pools {
		delete(pools, k)
		targets = append(targets, p)
	}
	poolsMu.Unlock()
	for _, p := range targets {
		p.closeIdle()
	}
}

func (p *dbPool) closeIdle() {
	p.mu.Lock()
	p.closed = true
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, item := range idle {
		_ = item.conn.Close()
	}
}

func (p *dbPool) acquireWrite(ctx context.Context) error {
	if p.writeCh == nil {
		return nil
	}
	select {
	case p.writeCh <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *dbPool) releaseWrite() {
	if p.writeCh == nil {
		return
	}
	select {
	case <-p.writeCh:
	default:
	}
}

func (p *dbPool) ensureWAL(ctx context.Context) error {
	if p.key.readOnly {
		return nil
	}
	p.walMu.Lock()
	defer p.walMu.Unlock()
	if p.walSet {
		return nil
	}
	drv, err := baseSQLiteDriver()
	if err != nil {
		return err
	}
	conn, err := drv.Open(p.dsn)
	if err != nil {
		return err
	}
	if execer, ok := conn.(driver.ExecerContext); ok {
		_, err = execer.ExecContext(ctx, `PRAGMA journal_mode = WAL`, nil)
	}
	if err != nil {
		_ = conn.Close()
		return err
	}
	p.walSet = true
	// 首条已完成初始化的连接直接放入空闲池复用，并同步记录新文件的 inode 信息。
	info, statErr := p.currentStat()
	if statErr == nil && info != nil {
		p.mu.Lock()
		if p.stat == nil {
			p.stat = info
		}
		p.mu.Unlock()
	}
	p.put(&rawPooledConn{conn: conn}, info)
	return nil
}

func (p *dbPool) currentStat() (os.FileInfo, error) {
	if strings.HasPrefix(p.key.path, "file:") {
		return nil, os.ErrNotExist
	}
	return os.Stat(p.key.path)
}

func (p *dbPool) get(ctx context.Context) (*rawPooledConn, os.FileInfo, error) {
	curStat, statErr := p.currentStat()
	p.mu.Lock()
	if p.stat != nil && statErr == nil && !os.SameFile(p.stat, curStat) {
		stale := p.idle
		p.idle = nil
		p.stat = curStat
		p.mu.Unlock()
		for _, item := range stale {
			_ = item.conn.Close()
		}
		p.walMu.Lock()
		p.walSet = false
		p.walMu.Unlock()
	} else {
		if n := len(p.idle); n > 0 && !p.closed {
			item := p.idle[n-1]
			p.idle[n-1] = nil
			p.idle = p.idle[:n-1]
			p.mu.Unlock()
			return item, curStat, nil
		}
		if p.stat == nil && statErr == nil {
			p.stat = curStat
		}
		p.mu.Unlock()
	}

	if err := p.ensureWAL(ctx); err != nil {
		return nil, nil, err
	}
	p.mu.Lock()
	if n := len(p.idle); n > 0 && !p.closed {
		item := p.idle[n-1]
		p.idle[n-1] = nil
		p.idle = p.idle[:n-1]
		if curStat == nil {
			curStat = p.stat
		}
		p.mu.Unlock()
		return item, curStat, nil
	}
	p.mu.Unlock()

	drv, err := baseSQLiteDriver()
	if err != nil {
		return nil, nil, err
	}
	raw, err := drv.Open(p.dsn)
	if err != nil {
		return nil, nil, err
	}
	curStat, _ = p.currentStat()
	p.mu.Lock()
	if p.stat == nil && curStat != nil {
		p.stat = curStat
	}
	p.mu.Unlock()
	return &rawPooledConn{conn: raw}, curStat, nil
}

func (p *dbPool) put(item *rawPooledConn, openStat os.FileInfo) {
	if item == nil || item.conn == nil {
		return
	}
	maxIdle := maxIdleRW
	if p.key.readOnly {
		maxIdle = maxIdleRO
	}
	p.mu.Lock()
	staleFile := openStat != nil && p.stat != nil && !os.SameFile(openStat, p.stat)
	if p.closed || staleFile || len(p.idle) >= maxIdle {
		p.mu.Unlock()
		_ = item.conn.Close()
		return
	}
	p.idle = append(p.idle, item)
	p.mu.Unlock()
}

func openPooledDB(path string, readOnly bool, options string) (*sql.DB, error) {
	p, err := getPool(path, readOnly, options)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(&pooledConnector{pool: p})
	// 查询结束后立刻将底层连接归还到进程级连接池，避免短生命周期 *sql.DB 滞留空闲句柄。
	db.SetMaxIdleConns(0)
	return db, nil
}
