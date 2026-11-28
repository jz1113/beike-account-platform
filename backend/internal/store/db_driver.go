package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	DialectSQLite   = "sqlite"
	DialectPostgres = "postgres"
)

// dbAdapter 统一封装 SQLite 与 PostgreSQL 的查询接口、占位符重写与 RETURNING 主键获取
type dbAdapter struct {
	raw     *sql.DB
	dialect string
}

type txAdapter struct {
	raw     *sql.Tx
	dialect string
}

type stmtAdapter struct {
	raw     *sql.Stmt
	dialect string
}

func (a *dbAdapter) Ping() error {
	return a.raw.Ping()
}

func (a *dbAdapter) PingContext(ctx context.Context) error {
	return a.raw.PingContext(ctx)
}

func (a *dbAdapter) Close() error {
	return a.raw.Close()
}

func (a *dbAdapter) Exec(query string, args ...any) (sql.Result, error) {
	return a.raw.Exec(rebindSQL(a.dialect, query), args...)
}

func (a *dbAdapter) Query(query string, args ...any) (*sql.Rows, error) {
	return a.raw.Query(rebindSQL(a.dialect, query), args...)
}

func (a *dbAdapter) QueryRow(query string, args ...any) *sql.Row {
	return a.raw.QueryRow(rebindSQL(a.dialect, query), args...)
}

func (a *dbAdapter) InsertReturningID(query string, args ...any) (int64, error) {
	var id int64
	q := appendReturningID(query)
	err := a.raw.QueryRow(rebindSQL(a.dialect, q), args...).Scan(&id)
	return id, err
}

func (a *dbAdapter) Begin() (*txAdapter, error) {
	tx, err := a.raw.Begin()
	if err != nil {
		return nil, err
	}
	return &txAdapter{raw: tx, dialect: a.dialect}, nil
}

func (t *txAdapter) Exec(query string, args ...any) (sql.Result, error) {
	return t.raw.Exec(rebindSQL(t.dialect, query), args...)
}

func (t *txAdapter) Query(query string, args ...any) (*sql.Rows, error) {
	return t.raw.Query(rebindSQL(t.dialect, query), args...)
}

func (t *txAdapter) QueryRow(query string, args ...any) *sql.Row {
	return t.raw.QueryRow(rebindSQL(t.dialect, query), args...)
}

func (t *txAdapter) InsertReturningID(query string, args ...any) (int64, error) {
	var id int64
	q := appendReturningID(query)
	err := t.raw.QueryRow(rebindSQL(t.dialect, q), args...).Scan(&id)
	return id, err
}

func (t *txAdapter) Prepare(query string) (*stmtAdapter, error) {
	st, err := t.raw.Prepare(rebindSQL(t.dialect, query))
	if err != nil {
		return nil, err
	}
	return &stmtAdapter{raw: st, dialect: t.dialect}, nil
}

func (t *txAdapter) Commit() error {
	return t.raw.Commit()
}

func (t *txAdapter) Rollback() error {
	return t.raw.Rollback()
}

func (s *stmtAdapter) Exec(args ...any) (sql.Result, error) {
	return s.raw.Exec(args...)
}

func (s *stmtAdapter) Close() error {
	return s.raw.Close()
}

func appendReturningID(query string) string {
	trimmed := strings.TrimSpace(query)
	trimmed = strings.TrimSuffix(trimmed, ";")
	if strings.Contains(strings.ToUpper(trimmed), "RETURNING ") {
		return trimmed
	}
	return trimmed + " RETURNING id"
}

func rebindSQL(dialect, query string) string {
	if dialect != DialectPostgres {
		return query
	}
	return rebindPostgresSQL(query)
}

// rebindPostgresSQL 将仅出现在 SQL 语法位置（跳过单/双引号字符串与注释）的 ? 重写为 $1, $2 ...
func rebindPostgresSQL(query string) string {
	if !strings.Contains(query, "?") {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	paramIdx := 1
	n := len(query)
	for i := 0; i < n; i++ {
		c := query[i]
		// 跳过单引号字符串（含 '' 转义）
		if c == '\'' {
			b.WriteByte(c)
			for i+1 < n {
				i++
				b.WriteByte(query[i])
				if query[i] == '\'' {
					if i+1 < n && query[i+1] == '\'' {
						i++
						b.WriteByte(query[i])
						continue
					}
					break
				}
			}
			continue
		}
		// 跳过双引号标识符
		if c == '"' {
			b.WriteByte(c)
			for i+1 < n {
				i++
				b.WriteByte(query[i])
				if query[i] == '"' {
					if i+1 < n && query[i+1] == '"' {
						i++
						b.WriteByte(query[i])
						continue
					}
					break
				}
			}
			continue
		}
		// 跳过 -- 单行注释
		if c == '-' && i+1 < n && query[i+1] == '-' {
			for i < n && query[i] != '\n' {
				b.WriteByte(query[i])
				i++
			}
			if i < n {
				b.WriteByte(query[i])
			}
			continue
		}
		// 跳过 /* ... */ 块注释
		if c == '/' && i+1 < n && query[i+1] == '*' {
			b.WriteByte(c)
			i++
			b.WriteByte(query[i])
			for i+1 < n {
				i++
				b.WriteByte(query[i])
				if query[i] == '*' && i+1 < n && query[i+1] == '/' {
					i++
					b.WriteByte(query[i])
					break
				}
			}
			continue
		}
		if c == '?' {
			b.WriteByte('$')
			writeInt(&b, paramIdx)
			paramIdx++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func writeInt(b *strings.Builder, v int) {
	if v == 0 {
		b.WriteByte('0')
		return
	}
	var buf [12]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	b.Write(buf[pos:])
}

// IsUniqueViolation 统一识别 SQLite 与 PostgreSQL 的唯一键冲突错误
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "23505")
}
