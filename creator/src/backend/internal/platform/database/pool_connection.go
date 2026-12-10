package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
)

type pooledConnector struct {
	pool *dbPool
}

func (c *pooledConnector) Connect(ctx context.Context) (driver.Conn, error) {
	raw, st, err := c.pool.get(ctx)
	if err != nil {
		return nil, err
	}
	return &pooledConn{pool: c.pool, raw: raw, stat: st}, nil
}

func (c *pooledConnector) Driver() driver.Driver {
	drv, _ := baseSQLiteDriver()
	return drv
}

type pooledConn struct {
	pool      *dbPool
	raw       *rawPooledConn
	stat      os.FileInfo
	inTx      bool
	manualTx  bool
	writeHeld atomic.Bool
	dirty     bool
	closed    atomic.Bool
}

func (c *pooledConn) acquireWriteLock(ctx context.Context) error {
	if err := c.pool.acquireWrite(ctx); err != nil {
		return err
	}
	c.writeHeld.Store(true)
	return nil
}

func (c *pooledConn) releaseWriteLock() {
	if c.writeHeld.CompareAndSwap(true, false) {
		c.pool.releaseWrite()
	}
}

func (c *pooledConn) Prepare(query string) (driver.Stmt, error) {
	return c.raw.conn.Prepare(query)
}

func (c *pooledConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if prep, ok := c.raw.conn.(driver.ConnPrepareContext); ok {
		return prep.PrepareContext(ctx, query)
	}
	return c.raw.conn.Prepare(query)
}

func (c *pooledConn) Close() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	if c.inTx || c.manualTx {
		if _, err := c.rawExec(context.Background(), `ROLLBACK`, nil); err != nil {
			c.dirty = true
		}
		c.inTx = false
		c.manualTx = false
	}
	c.releaseWriteLock()
	if c.dirty {
		return c.raw.conn.Close()
	}
	c.pool.put(c.raw, c.stat)
	return nil
}

func (c *pooledConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *pooledConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if c.inTx || c.manualTx {
		return nil, errors.New("sqlite connection already has an active transaction")
	}
	writeHeld := !c.pool.key.readOnly && !opts.ReadOnly
	if writeHeld {
		if err := c.acquireWriteLock(ctx); err != nil {
			return nil, err
		}
		if _, err := c.rawExec(ctx, `BEGIN IMMEDIATE`, nil); err != nil {
			c.releaseWriteLock()
			if errors.Is(err, driver.ErrBadConn) {
				c.dirty = true
			}
			return nil, err
		}
		c.inTx = true
		return &pooledTx{conn: c, writeHeld: true}, nil
	}
	if bt, ok := c.raw.conn.(driver.ConnBeginTx); ok {
		tx, err := bt.BeginTx(ctx, opts)
		if err != nil {
			if errors.Is(err, driver.ErrBadConn) {
				c.dirty = true
			}
			return nil, err
		}
		c.inTx = true
		return &pooledTx{conn: c, inner: tx}, nil
	}
	tx, err := c.raw.conn.Begin()
	if err != nil {
		return nil, err
	}
	c.inTx = true
	return &pooledTx{conn: c, inner: tx}, nil
}

type writeLockRows struct {
	driver.Rows
	conn     *pooledConn
	released atomic.Bool
}

func (r *writeLockRows) Close() error {
	err := r.Rows.Close()
	if r.released.CompareAndSwap(false, true) {
		r.conn.releaseWriteLock()
	}
	return err
}

func isReadOnlySQLKeyword(kw string) bool {
	switch kw {
	case "", "SELECT", "PRAGMA", "EXPLAIN", "VALUES":
		return true
	default:
		return false
	}
}

func (c *pooledConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := c.raw.conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	locked := false
	if !c.inTx && !c.manualTx && !c.pool.key.readOnly && !isReadOnlySQLKeyword(leadingSQLKeyword(query)) {
		if err := c.acquireWriteLock(ctx); err != nil {
			return nil, err
		}
		locked = true
	}
	rows, err := qc.QueryContext(ctx, query, args)
	if err != nil {
		if locked {
			c.releaseWriteLock()
		}
		if errors.Is(err, driver.ErrBadConn) {
			c.dirty = true
		}
		return nil, err
	}
	if locked {
		return &writeLockRows{Rows: rows, conn: c}, nil
	}
	return rows, nil
}

func (c *pooledConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	kw := leadingSQLKeyword(query)
	if c.manualTx {
		res, err := c.rawExec(ctx, query, args)
		switch kw {
		case "COMMIT", "END":
			if err == nil {
				c.manualTx = false
				c.releaseWriteLock()
			} else {
				c.dirty = true
			}
		case "ROLLBACK":
			c.manualTx = false
			if err != nil {
				c.dirty = true
			}
			c.releaseWriteLock()
		}
		return res, err
	}
	if kw == "BEGIN" {
		if !c.pool.key.readOnly {
			if err := c.acquireWriteLock(ctx); err != nil {
				return nil, err
			}
			actual := query
			if strings.EqualFold(strings.TrimSpace(query), "BEGIN") {
				actual = "BEGIN IMMEDIATE"
			}
			res, err := c.rawExec(ctx, actual, args)
			if err != nil {
				c.releaseWriteLock()
				return nil, err
			}
			c.manualTx = true
			return res, nil
		}
		res, err := c.rawExec(ctx, query, args)
		if err == nil {
			c.manualTx = true
		}
		return res, err
	}
	if c.inTx {
		return c.rawExec(ctx, query, args)
	}
	if !c.pool.key.readOnly && !isReadOnlySQLKeyword(kw) {
		if err := c.acquireWriteLock(ctx); err != nil {
			return nil, err
		}
		defer c.releaseWriteLock()
	}
	return c.rawExec(ctx, query, args)
}

func (c *pooledConn) rawExec(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ec, ok := c.raw.conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	res, err := ec.ExecContext(ctx, query, args)
	if err != nil && (errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.EOF)) {
		c.dirty = true
	}
	return res, err
}

func (c *pooledConn) ResetSession(ctx context.Context) error {
	if c.dirty {
		c.releaseWriteLock()
		return driver.ErrBadConn
	}
	if c.inTx || c.manualTx {
		_, err := c.rawExec(context.Background(), `ROLLBACK`, nil)
		c.inTx = false
		c.manualTx = false
		c.releaseWriteLock()
		if err != nil {
			c.dirty = true
			return driver.ErrBadConn
		}
	}
	c.releaseWriteLock()
	if sr, ok := c.raw.conn.(driver.SessionResetter); ok {
		if err := sr.ResetSession(ctx); err != nil {
			c.dirty = true
			return err
		}
	}
	return nil
}

func (c *pooledConn) IsValid() bool {
	if c.dirty {
		return false
	}
	if v, ok := c.raw.conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

type pooledTx struct {
	conn      *pooledConn
	inner     driver.Tx
	writeHeld bool
	done      bool
}

func (t *pooledTx) Commit() error {
	if t.done {
		return sql.ErrTxDone
	}
	t.done = true
	var err error
	if t.inner != nil {
		err = t.inner.Commit()
	} else {
		_, err = t.conn.rawExec(context.Background(), `COMMIT`, nil)
		if err != nil {
			_, _ = t.conn.rawExec(context.Background(), `ROLLBACK`, nil)
		}
	}
	if err != nil {
		t.conn.dirty = true
	}
	t.conn.inTx = false
	if t.writeHeld {
		t.writeHeld = false
		t.conn.releaseWriteLock()
	}
	return err
}

func (t *pooledTx) Rollback() error {
	if t.done {
		return nil
	}
	t.done = true
	var err error
	if t.inner != nil {
		err = t.inner.Rollback()
	} else {
		_, err = t.conn.rawExec(context.Background(), `ROLLBACK`, nil)
	}
	if err != nil {
		t.conn.dirty = true
	}
	t.conn.inTx = false
	if t.writeHeld {
		t.writeHeld = false
		t.conn.releaseWriteLock()
	}
	return err
}

func leadingSQLKeyword(query string) string {
	trimmed := strings.TrimSpace(query)
	for strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "/*") {
		if strings.HasPrefix(trimmed, "--") {
			if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
				trimmed = strings.TrimSpace(trimmed[idx+1:])
				continue
			}
			return ""
		}
		if end := strings.Index(trimmed, "*/"); end >= 0 {
			trimmed = strings.TrimSpace(trimmed[end+2:])
			continue
		}
		return ""
	}
	end := 0
	for end < len(trimmed) {
		ch := trimmed[end]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ';' {
			break
		}
		end++
	}
	return strings.ToUpper(trimmed[:end])
}
