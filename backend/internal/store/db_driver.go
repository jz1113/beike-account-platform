package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	DialectSQLite   = "sqlite"
	DialectPostgres = "postgres"
)

// dbAdapter 统一封装 SQLite 与 PostgreSQL 的查询接口、占位符重写、写代际追踪与 RETURNING 主键获取
type dbAdapter struct {
	raw     *sql.DB
	dialect string
	dataSeq atomic.Uint64
	logSeq  atomic.Uint64
}

type txAdapter struct {
	raw       *sql.Tx
	dialect   string
	owner     *dbAdapter
	wroteData bool
	wroteLog  bool
}

type stmtAdapter struct {
	raw       *sql.Stmt
	dialect   string
	tx        *txAdapter
	isWrite   bool
	isLogOnly bool
}

func (a *dbAdapter) DataSeq() uint64 {
	return a.dataSeq.Load()
}

func (a *dbAdapter) LogSeq() uint64 {
	return a.logSeq.Load()
}

func (a *dbAdapter) InvalidateSeqs() {
	a.dataSeq.Add(1)
	a.logSeq.Add(1)
}

func (a *dbAdapter) recordWrite(isWrite, isLogOnly bool) {
	if !isWrite {
		return
	}
	a.logSeq.Add(1)
	if !isLogOnly {
		a.dataSeq.Add(1)
	}
}

// classifyWriteSQL 识别写操作及目标表是否仅属于高频日志/投递锁表，避免写入 pull_logs 误清百万行级业务统计缓存
func classifyWriteSQL(query string) (isWrite bool, isLogOnly bool) {
	tokens := scanSQLHeadTokens(query, 6)
	if len(tokens) == 0 {
		return false, false
	}
	verb := strings.ToUpper(tokens[0])
	switch verb {
	case "SELECT", "WITH", "SHOW", "EXPLAIN", "ANALYZE", "PRAGMA":
		// WITH ... INSERT/UPDATE/DELETE CTE 极少出现，保守检查是否含写动词
		if verb == "WITH" {
			upper := strings.ToUpper(query)
			if strings.Contains(upper, "INSERT ") || strings.Contains(upper, "UPDATE ") || strings.Contains(upper, "DELETE ") {
				return true, false
			}
		}
		return false, false
	case "INSERT", "REPLACE":
		table := ""
		for i := 1; i+1 < len(tokens); i++ {
			if strings.EqualFold(tokens[i], "INTO") {
				table = cleanSQLTableName(tokens[i+1])
				break
			}
		}
		return true, isLogOnlyTable(table)
	case "UPDATE":
		table := ""
		for i := 1; i < len(tokens); i++ {
			u := strings.ToUpper(tokens[i])
			if u == "OR" && i+1 < len(tokens) {
				i++
				continue
			}
			table = cleanSQLTableName(tokens[i])
			break
		}
		return true, isLogOnlyTable(table)
	case "DELETE":
		table := ""
		for i := 1; i < len(tokens); i++ {
			if strings.EqualFold(tokens[i], "FROM") {
				if i+1 < len(tokens) {
					table = cleanSQLTableName(tokens[i+1])
				}
				break
			}
		}
		if table == "" && len(tokens) > 1 {
			table = cleanSQLTableName(tokens[1])
		}
		return true, isLogOnlyTable(table)
	default:
		return true, false
	}
}

func isLogOnlyTable(table string) bool {
	switch table {
	case "pull_logs", "daily_report_auto_locks", "daily_report_sends", "cloud_gpu_nodes", "cloud_gpu_jobs", "cloud_gpu_logs":
		return true
	default:
		return false
	}
}

func cleanSQLTableName(tok string) string {
	tok = strings.Trim(tok, "`\"[]();")
	if idx := strings.LastIndexByte(tok, '.'); idx >= 0 {
		tok = tok[idx+1:]
	}
	return strings.ToLower(strings.Trim(tok, "`\"[]"))
}

func scanSQLHeadTokens(query string, limit int) []string {
	var out []string
	n := len(query)
	i := 0
	for i < n && len(out) < limit {
		c := query[i]
		if c <= ' ' {
			i++
			continue
		}
		if c == '-' && i+1 < n && query[i+1] == '-' {
			for i < n && query[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && query[i+1] == '*' {
			i += 2
			for i+1 < n && !(query[i] == '*' && query[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		start := i
		for i < n && query[i] > ' ' && query[i] != '(' && query[i] != ';' {
			i++
		}
		if i > start {
			out = append(out, query[start:i])
		} else {
			i++
		}
	}
	return out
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
	res, err := a.raw.Exec(rebindSQL(a.dialect, query), args...)
	if err == nil {
		isW, isLog := classifyWriteSQL(query)
		a.recordWrite(isW, isLog)
	}
	return res, err
}

func (a *dbAdapter) Query(query string, args ...any) (*sql.Rows, error) {
	return a.raw.Query(rebindSQL(a.dialect, query), args...)
}

func (a *dbAdapter) QueryRow(query string, args ...any) *sql.Row {
	isW, isLog := classifyWriteSQL(query)
	a.recordWrite(isW, isLog)
	return a.raw.QueryRow(rebindSQL(a.dialect, query), args...)
}

func (a *dbAdapter) InsertReturningID(query string, args ...any) (int64, error) {
	var id int64
	q := appendReturningID(query)
	err := a.raw.QueryRow(rebindSQL(a.dialect, q), args...).Scan(&id)
	if err == nil {
		isW, isLog := classifyWriteSQL(query)
		a.recordWrite(isW, isLog)
	}
	return id, err
}

func (a *dbAdapter) Begin() (*txAdapter, error) {
	tx, err := a.raw.Begin()
	if err != nil {
		return nil, err
	}
	return &txAdapter{raw: tx, dialect: a.dialect, owner: a}, nil
}

func (t *txAdapter) markWrite(isWrite, isLogOnly bool) {
	if !isWrite {
		return
	}
	t.wroteLog = true
	if !isLogOnly {
		t.wroteData = true
	}
}

func (t *txAdapter) Exec(query string, args ...any) (sql.Result, error) {
	res, err := t.raw.Exec(rebindSQL(t.dialect, query), args...)
	if err == nil {
		isW, isLog := classifyWriteSQL(query)
		t.markWrite(isW, isLog)
	}
	return res, err
}

func (t *txAdapter) Query(query string, args ...any) (*sql.Rows, error) {
	return t.raw.Query(rebindSQL(t.dialect, query), args...)
}

func (t *txAdapter) QueryRow(query string, args ...any) *sql.Row {
	isW, isLog := classifyWriteSQL(query)
	t.markWrite(isW, isLog)
	return t.raw.QueryRow(rebindSQL(t.dialect, query), args...)
}

func (t *txAdapter) InsertReturningID(query string, args ...any) (int64, error) {
	var id int64
	q := appendReturningID(query)
	err := t.raw.QueryRow(rebindSQL(t.dialect, q), args...).Scan(&id)
	if err == nil {
		isW, isLog := classifyWriteSQL(query)
		t.markWrite(isW, isLog)
	}
	return id, err
}

func (t *txAdapter) Prepare(query string) (*stmtAdapter, error) {
	st, err := t.raw.Prepare(rebindSQL(t.dialect, query))
	if err != nil {
		return nil, err
	}
	isW, isLog := classifyWriteSQL(query)
	return &stmtAdapter{raw: st, dialect: t.dialect, tx: t, isWrite: isW, isLogOnly: isLog}, nil
}

func (t *txAdapter) Commit() error {
	err := t.raw.Commit()
	if err == nil && t.owner != nil && (t.wroteData || t.wroteLog) {
		t.owner.recordWrite(true, !t.wroteData && t.wroteLog)
	}
	return err
}

func (t *txAdapter) Rollback() error {
	return t.raw.Rollback()
}

func (s *stmtAdapter) Exec(args ...any) (sql.Result, error) {
	res, err := s.raw.Exec(args...)
	if err == nil && s.tx != nil {
		s.tx.markWrite(s.isWrite, s.isLogOnly)
	}
	return res, err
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
