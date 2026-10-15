package platform

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DB 是业务连接池（非 owner 角色，受行级安全约束）。
var DB *pgxpool.Pool

// Heavy 只给数据看板和分发确认使用，避免这两类慢语句占满登录和首页的连接。
var Heavy *pgxpool.Pool

// databaseURL 留给导入任务的专用连接，避免长期占住业务连接池。
var databaseURL string

const heavyAcquireTimeout = 300 * time.Millisecond

// OpenPool 创建业务连接池。32 条连接给页面点击；重查询另有 2 条；导入锁走 ConnectDedicated。
func OpenPool(ctx context.Context, dsn string) error {
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		return fmt.Errorf("database configuration invalid")
	}
	databaseURL = dsn
	cfg.MaxConns = 32
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "120000"
	if DB, e = pgxpool.NewWithConfig(ctx, cfg); e != nil {
		return fmt.Errorf("database unavailable")
	}
	heavyCfg := cfg.Copy()
	heavyCfg.MaxConns = 2
	if Heavy, e = pgxpool.NewWithConfig(ctx, heavyCfg); e != nil {
		DB.Close()
		DB = nil
		return fmt.Errorf("database unavailable")
	}
	return nil
}

// Close 关闭业务池和重查询池。
func Close() {
	if Heavy != nil {
		Heavy.Close()
		Heavy = nil
	}
	if DB != nil {
		DB.Close()
		DB = nil
	}
}

// ConnectDedicated 打开一条池外连接，供后台导入锁长期持有。
func ConnectDedicated(ctx context.Context) (*pgx.Conn, error) {
	if databaseURL == "" {
		return nil, fmt.Errorf("database unavailable")
	}
	conn, e := pgx.Connect(ctx, databaseURL)
	if e != nil {
		return nil, fmt.Errorf("database unavailable")
	}
	return conn, nil
}

// Transaction 在带机构上下文（app.org / app.global）的事务中执行 fn，
// 行级安全策略依赖这两个设置隔离机构数据。
func Transaction(ctx context.Context, u User, fn func(pgx.Tx) error) error {
	tx, e := DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `SELECT set_config('app.org',$1,true),set_config('app.global',$2,true)`, fmt.Sprint(u.OrgID), fmt.Sprint(u.Global()))
	if e != nil {
		return e
	}
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// HeavyTransaction 在重查询池上执行事务。池满时马上返回 busy，不占用业务池。
func HeavyTransaction(ctx context.Context, u User, busy error, fn func(pgx.Tx) error) error {
	if Heavy == nil {
		return fmt.Errorf("database unavailable")
	}
	acquireCtx, cancel := context.WithTimeout(ctx, heavyAcquireTimeout)
	conn, e := Heavy.Acquire(acquireCtx)
	cancel()
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if busy != nil {
			return busy
		}
		return e
	}
	defer conn.Release()
	tx, e := conn.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `SELECT set_config('app.org',$1,true),set_config('app.global',$2,true)`, fmt.Sprint(u.OrgID), fmt.Sprint(u.Global()))
	if e != nil {
		return e
	}
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// Audit 写入操作日志。
func Audit(ctx context.Context, tx pgx.Tx, u User, action string, detail any) error {
	_, e := tx.Exec(ctx, `INSERT INTO audit_logs(org_id,actor_id,action,detail) VALUES($1,$2,$3,$4)`, u.OrgID, u.ID, action, detail)
	return e
}

// QueryRecords 在带机构上下文的事务中执行查询并返回 map 列表。
func QueryRecords(ctx context.Context, u User, sql string, args ...any) ([]map[string]any, error) {
	var out []map[string]any
	e := Transaction(ctx, u, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, sql, args...)
		if e != nil {
			return e
		}
		out, e = Records(rows)
		return e
	})
	return out, e
}
