package platform

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"beike/migrations"
)

const migrationLock = 9811199

// migrate 按文件名顺序执行尚未应用的迁移，并记录到 schema_migrations。
func migrate(ctx context.Context, conn *pgx.Conn) error {
	if _, e := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); e != nil {
		return e
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLock)
	if _, e := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY,applied_at timestamptz NOT NULL DEFAULT now())`); e != nil {
		return e
	}
	entries, e := migrations.FS.ReadDir(".")
	if e != nil {
		return e
	}
	names := []string{}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		var applied bool
		if e = conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, name).Scan(&applied); e != nil {
			return e
		}
		if applied {
			continue
		}
		sql, e := migrations.FS.ReadFile(name)
		if e != nil {
			return e
		}
		tx, e := conn.Begin(ctx)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, string(sql)); e != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("%s: %w", name, e)
		}
		if _, e = tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, name); e != nil {
			tx.Rollback(ctx)
			return e
		}
		if e = tx.Commit(ctx); e != nil {
			return e
		}
	}
	return nil
}

// Initialize 准备数据库：建库、建应用角色、执行版本化迁移，并在空库时创建管理员。
func Initialize(ctx context.Context) error {
	dsn := os.Getenv("OWNER_DATABASE_URL")
	parsed, e := url.Parse(dsn)
	if e != nil {
		return e
	}
	databaseName := strings.TrimPrefix(parsed.Path, "/")
	if databaseName == "" {
		return errors.New("database name required")
	}
	parsed.Path = "/postgres"
	conn, e := pgx.Connect(ctx, parsed.String())
	if e != nil {
		return errors.New("new database is not running; run scripts/setup.py")
	}
	var exists bool
	conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, databaseName).Scan(&exists)
	if !exists {
		if _, e = conn.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{databaseName}.Sanitize()); e != nil {
			return e
		}
	}
	conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='beike_app')`).Scan(&exists)
	if !exists {
		pw := os.Getenv("APP_PASSWORD")
		if len(pw) != 48 || strings.Trim(pw, "0123456789abcdef") != "" {
			return errors.New("APP_PASSWORD must be 48 hex chars")
		}
		if _, e = conn.Exec(ctx, `CREATE ROLE beike_app LOGIN PASSWORD '`+pw+`'`); e != nil {
			return e
		}
	}
	conn.Close(ctx)
	conn, e = pgx.Connect(ctx, dsn)
	if e != nil {
		return e
	}
	defer conn.Close(ctx)
	if e = migrate(ctx, conn); e != nil {
		return fmt.Errorf("database migration failed: %w", e)
	}
	var n int
	if e = conn.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); e != nil {
		return e
	}
	if n == 0 {
		tx, e := conn.Begin(ctx)
		if e != nil {
			return e
		}
		defer tx.Rollback(ctx)
		var id int64
		if e = tx.QueryRow(ctx, `INSERT INTO organizations(name,kind) VALUES('贝壳','BEIKE') RETURNING id`).Scan(&id); e != nil {
			return e
		}
		pw := os.Getenv("ADMIN_PASSWORD")
		if len(pw) < 6 || len(pw) > 72 || pw == "123456" {
			return errors.New("set a non-default ADMIN_PASSWORD of 6–72 bytes for initial setup")
		}
		h, e := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO users(org_id,username,nickname,password_hash,role,can_import,must_change_password,activation_expires_at) VALUES($1,'金卓','金卓',$2,'SUPER_ADMIN',true,true,now()+interval '7 days')`, id, string(h)); e != nil {
			return e
		}
		if os.Getenv("SEED_SAMPLE_ORGS") == "true" {
			for _, name := range []string{"供应商机构一", "供应商机构二"} {
				if _, e = tx.Exec(ctx, `INSERT INTO organizations(name,kind) VALUES($1,'SUPPLIER')`, name); e != nil {
					return e
				}
			}
		}
		if e = tx.Commit(ctx); e != nil {
			return e
		}
	}
	return nil
}
