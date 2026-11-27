package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
)

// Store SQLite 全业务数据访问层
type Store struct {
	db      *sql.DB
	dataDir string
	sysMon  *systemMonitor
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func New(dbPath string) (*Store, error) {
	baseDir := filepath.Dir(dbPath)
	uploadDir := filepath.Join(baseDir, "uploads")
	for _, sub := range []string{"skills", "materials", "quark", "jd"} {
		if err := os.MkdirAll(filepath.Join(uploadDir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_busy_timeout=10000&_synchronous=NORMAL", dbPath)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)

	s := &Store{db: db, dataDir: uploadDir}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	if err := s.seedIfEmpty(); err != nil {
		return nil, err
	}
	s.initSystemMonitor()
	return s, nil
}

func (s *Store) Close() error {
	s.stopSystemMonitor()
	return s.db.Close()
}

func (s *Store) addColumnIfMissing(table, colDef string) {
	_, _ = s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s", table, colDef))
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password TEXT NOT NULL,
	salt TEXT NOT NULL,
	nickname TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	department TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	avatar_color TEXT NOT NULL DEFAULT '#1677ff',
	bio TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'biz_uploader',
	biz_line TEXT NOT NULL DEFAULT 'meituan_novel',
	status INTEGER NOT NULL DEFAULT 1,
	last_login_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS configs (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	supplier_name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	host TEXT NOT NULL,
	app_secret TEXT NOT NULL,
	app_sever_auth_static_key TEXT NOT NULL,
	strict_sign_check INTEGER NOT NULL DEFAULT 1,
	required_date_param TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS books (
	book_id TEXT PRIMARY KEY,
	book_name TEXT NOT NULL,
	author_name TEXT NOT NULL,
	cover_image_url TEXT NOT NULL,
	introduction TEXT NOT NULL,
	cate1_name TEXT NOT NULL,
	cate2_name TEXT NOT NULL,
	cate3_name TEXT NOT NULL DEFAULT '',
	word_count INTEGER NOT NULL DEFAULT 0,
	keyword TEXT NOT NULL DEFAULT '',
	book_tag TEXT NOT NULL DEFAULT '',
	book_status INTEGER NOT NULL DEFAULT 1,
	rank INTEGER NOT NULL DEFAULT 1,
	grade TEXT NOT NULL DEFAULT 'A',
	is_short INTEGER NOT NULL DEFAULT 0,
	is_paid INTEGER NOT NULL DEFAULT 0,
	price_type INTEGER,
	price INTEGER,
	last_chapter_update_time INTEGER NOT NULL,
	published_to_meituan INTEGER NOT NULL DEFAULT 1,
	audit_status TEXT NOT NULL DEFAULT 'approved'
);

CREATE TABLE IF NOT EXISTS volumes (
	book_id TEXT NOT NULL,
	volume_id TEXT NOT NULL,
	volume_name TEXT NOT NULL,
	volume_index INTEGER NOT NULL,
	PRIMARY KEY (book_id, volume_id)
);

CREATE TABLE IF NOT EXISTS chapters (
	book_id TEXT NOT NULL,
	chapter_id TEXT NOT NULL,
	volume_id TEXT NOT NULL DEFAULT '-1',
	chapter_name TEXT NOT NULL,
	chapter_index INTEGER NOT NULL,
	word_count INTEGER NOT NULL DEFAULT 0,
	update_time INTEGER NOT NULL,
	is_paid INTEGER NOT NULL DEFAULT 0,
	price INTEGER,
	free_view_rate INTEGER,
	content TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (book_id, chapter_id)
);

CREATE INDEX IF NOT EXISTS idx_chapters_book_idx ON chapters(book_id, chapter_index);

CREATE TABLE IF NOT EXISTS pull_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	channel TEXT NOT NULL DEFAULT '美团-小说业务',
	endpoint TEXT NOT NULL,
	query TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	sign_valid INTEGER NOT NULL DEFAULT 1,
	status_code INTEGER NOT NULL DEFAULT 200,
	message TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

-- 夸克及各子业务供应商机构表（按 biz_line + name 联合唯一，业务间供应商严格隔离）
CREATE TABLE IF NOT EXISTS quark_orgs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'SUPPLIER',
	biz_line TEXT NOT NULL DEFAULT 'quark_account',
	active INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL,
	UNIQUE(biz_line, name)
);

CREATE TABLE IF NOT EXISTS quark_groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	UNIQUE(org_id, name)
);

CREATE TABLE IF NOT EXISTS quark_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	min_followers_douyin INTEGER NOT NULL DEFAULT 0,
	min_followers_xiaohongshu INTEGER NOT NULL DEFAULT 0,
	min_followers_bilibili INTEGER NOT NULL DEFAULT 0,
	min_works INTEGER NOT NULL DEFAULT 50
);

CREATE TABLE IF NOT EXISTS quark_import_templates (
	kind TEXT NOT NULL,
	version INTEGER NOT NULL,
	columns_json TEXT NOT NULL,
	workbook BLOB,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (kind, version)
);

CREATE TABLE IF NOT EXISTS quark_imports (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL DEFAULT 1,
	group_id INTEGER NOT NULL DEFAULT 0,
	actor_id INTEGER NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	filename TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'COMPLETED',
	total INTEGER NOT NULL DEFAULT 0,
	accepted INTEGER NOT NULL DEFAULT 0,
	rejected INTEGER NOT NULL DEFAULT 0,
	duplicates INTEGER NOT NULL DEFAULT 0,
	keys_added INTEGER NOT NULL DEFAULT 0,
	min_followers_douyin INTEGER NOT NULL DEFAULT 0,
	min_followers_xiaohongshu INTEGER NOT NULL DEFAULT 0,
	min_followers_bilibili INTEGER NOT NULL DEFAULT 0,
	min_works INTEGER NOT NULL DEFAULT 50,
	error TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	UNIQUE(org_id, kind, file_hash)
);

CREATE TABLE IF NOT EXISTS quark_source_rows (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	batch_id INTEGER NOT NULL,
	org_id INTEGER NOT NULL DEFAULT 1,
	row_no INTEGER NOT NULL,
	raw_json TEXT NOT NULL DEFAULT '[]',
	platform TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL DEFAULT '',
	url_key TEXT NOT NULL DEFAULT '',
	followers INTEGER,
	works TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	reporter TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_qsrc_batch ON quark_source_rows(batch_id, row_no);
CREATE INDEX IF NOT EXISTS idx_qsrc_url ON quark_source_rows(url_key);

CREATE TABLE IF NOT EXISTS quark_accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL DEFAULT 1,
	group_id INTEGER NOT NULL DEFAULT 0,
	actor_id INTEGER NOT NULL DEFAULT 0,
	source_row_id INTEGER NOT NULL UNIQUE,
	platform TEXT NOT NULL,
	nickname TEXT NOT NULL,
	account_id TEXT NOT NULL,
	homepage TEXT NOT NULL,
	url_key TEXT NOT NULL,
	followers INTEGER,
	works TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	reporter TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'READY',
	review_state TEXT NOT NULL DEFAULT 'PENDING',
	reason TEXT NOT NULL DEFAULT '',
	customer_level TEXT NOT NULL DEFAULT '',
	customer_audit_status TEXT NOT NULL DEFAULT '',
	distribute_time TEXT NOT NULL DEFAULT '',
	customer_reject_reason TEXT NOT NULL DEFAULT '',
	customer_note TEXT NOT NULL DEFAULT '',
	customer_manual INTEGER NOT NULL DEFAULT 0,
	customer_manual_at INTEGER NOT NULL DEFAULT 0,
	distributed_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qacc_org ON quark_accounts(org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_url ON quark_accounts(url_key);
CREATE INDEX IF NOT EXISTS idx_qacc_review ON quark_accounts(status, review_state);

CREATE TABLE IF NOT EXISTS quark_dedup_keys (
	platform TEXT NOT NULL,
	kind TEXT NOT NULL,
	key_val TEXT NOT NULL,
	source_row_id INTEGER NOT NULL,
	export_id INTEGER NOT NULL DEFAULT 0,
	confirmed INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (platform, kind, key_val)
);
CREATE INDEX IF NOT EXISTS idx_qdedup_src ON quark_dedup_keys(source_row_id);

CREATE TABLE IF NOT EXISTS quark_account_reviews (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	org_id INTEGER NOT NULL,
	actor_id INTEGER NOT NULL,
	reviewer TEXT NOT NULL DEFAULT '',
	decision TEXT NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_exports (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	actor_id INTEGER NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	request_key TEXT NOT NULL,
	auto_confirm INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	accepted INTEGER NOT NULL DEFAULT 0,
	rejected INTEGER NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	content BLOB,
	created_at INTEGER NOT NULL,
	UNIQUE(actor_id, request_key)
);

CREATE TABLE IF NOT EXISTS quark_export_items (
	export_id INTEGER NOT NULL,
	account_id INTEGER NOT NULL UNIQUE,
	PRIMARY KEY (export_id, account_id)
);

CREATE TABLE IF NOT EXISTS quark_distribution_batches (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	actor_id INTEGER NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	filename TEXT NOT NULL DEFAULT '',
	total INTEGER NOT NULL DEFAULT 0,
	matched INTEGER NOT NULL DEFAULT 0,
	synced INTEGER NOT NULL DEFAULT 0,
	approved INTEGER NOT NULL DEFAULT 0,
	rejected INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_customer_edits (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	org_id INTEGER NOT NULL,
	actor_id INTEGER NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL,
	before_json TEXT NOT NULL,
	after_json TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_rating_calibration (
	url_key TEXT PRIMARY KEY,
	platform TEXT NOT NULL,
	homepage TEXT NOT NULL,
	nickname TEXT NOT NULL,
	level TEXT NOT NULL,
	audit_status TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_authorizations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL DEFAULT 1,
	supplier_name TEXT NOT NULL DEFAULT '',
	nature TEXT NOT NULL DEFAULT '普通账号',
	reporter TEXT NOT NULL DEFAULT '',
	quark_nickname TEXT NOT NULL DEFAULT '',
	quark_id TEXT NOT NULL DEFAULT '',
	domain TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '抖音',
	external_nickname TEXT NOT NULL DEFAULT '',
	external_id TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL DEFAULT '',
	url_key TEXT NOT NULL DEFAULT '',
	supplier_level TEXT NOT NULL DEFAULT '',
	submit_auth_at TEXT NOT NULL DEFAULT '',
	linked_at TEXT NOT NULL DEFAULT '',
	auth_douyin TEXT NOT NULL DEFAULT '',
	auth_xiaohongshu TEXT NOT NULL DEFAULT '',
	auth_dianping TEXT NOT NULL DEFAULT '',
	auth_ctrip TEXT NOT NULL DEFAULT '',
	customer_level TEXT NOT NULL DEFAULT '',
	account_level TEXT NOT NULL DEFAULT '',
	account_level_manual INTEGER NOT NULL DEFAULT 0,
	screenshot_url TEXT NOT NULL DEFAULT '',
	audit_status TEXT NOT NULL DEFAULT 'approved',
	audit_note TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'SUPPLIER',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_quark_auth_url ON quark_authorizations(platform, url_key);

CREATE TABLE IF NOT EXISTS quark_auth_library (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	platform TEXT NOT NULL,
	url_key TEXT NOT NULL,
	homepage TEXT NOT NULL DEFAULT '',
	external_id TEXT NOT NULL DEFAULT '',
	account_name TEXT NOT NULL DEFAULT '',
	author_name TEXT NOT NULL DEFAULT '',
	domain TEXT NOT NULL DEFAULT '',
	customer_level TEXT NOT NULL DEFAULT '',
	submit_auth_at TEXT NOT NULL DEFAULT '',
	linked_at TEXT NOT NULL DEFAULT '',
	auth_douyin TEXT NOT NULL DEFAULT '',
	auth_xiaohongshu TEXT NOT NULL DEFAULT '',
	auth_dianping TEXT NOT NULL DEFAULT '',
	auth_ctrip TEXT NOT NULL DEFAULT '',
	batch_id INTEGER NOT NULL DEFAULT 0,
	filename TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	UNIQUE(platform, url_key)
);

CREATE TABLE IF NOT EXISTS quark_auth_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	authorization_id INTEGER NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_high_value (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	platform TEXT NOT NULL,
	nickname TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL,
	url_key TEXT NOT NULL,
	external_id TEXT NOT NULL DEFAULT '',
	assigned_org_id INTEGER NOT NULL DEFAULT 0,
	assigned_supplier TEXT NOT NULL DEFAULT '',
	assigned_at INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	UNIQUE(platform, url_key)
);

CREATE TABLE IF NOT EXISTS quark_hv_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	from_org TEXT NOT NULL DEFAULT '',
	to_org TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_batches (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL DEFAULT 1,
	kind TEXT NOT NULL,
	filename TEXT NOT NULL,
	supplier_name TEXT NOT NULL DEFAULT '',
	operator_name TEXT NOT NULL DEFAULT '',
	total INTEGER NOT NULL DEFAULT 0,
	matched INTEGER NOT NULL DEFAULT 0,
	created_count INTEGER NOT NULL DEFAULT 0,
	rejected INTEGER NOT NULL DEFAULT 0,
	sheet_issues INTEGER NOT NULL DEFAULT 0,
	exceptions_json TEXT NOT NULL DEFAULT '[]',
	created_at INTEGER NOT NULL
);

-- 数据中心（中台：真实文件存储）
CREATE TABLE IF NOT EXISTS center_skills (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	skill_code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	biz_scope TEXT NOT NULL DEFAULT '通用',
	version TEXT NOT NULL DEFAULT 'v1.0.0',
	description TEXT NOT NULL DEFAULT '',
	prompt_content TEXT NOT NULL DEFAULT '',
	storage_dir TEXT NOT NULL DEFAULT '',
	files_json TEXT NOT NULL DEFAULT '[]',
	file_count INTEGER NOT NULL DEFAULT 0,
	total_size INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	updated_by TEXT NOT NULL DEFAULT '金卓',
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS center_materials (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	biz_scope TEXT NOT NULL DEFAULT '通用',
	category TEXT NOT NULL DEFAULT '渠道SOP',
	tags TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	file_name TEXT NOT NULL DEFAULT '',
	file_path TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	file_sha256 TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '金卓',
	updated_at INTEGER NOT NULL
);

-- 技术中心（全平台 API 密钥仓）
CREATE TABLE IF NOT EXISTS tech_api_keys (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	channel TEXT NOT NULL,
	name TEXT NOT NULL,
	endpoint TEXT NOT NULL DEFAULT '',
	app_key TEXT NOT NULL DEFAULT '',
	app_secret TEXT NOT NULL DEFAULT '',
	extra_config TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	remark TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS jd_contents (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_type TEXT NOT NULL,
	item_code TEXT NOT NULL UNIQUE,
	sku_id TEXT NOT NULL DEFAULT '',
	product_name TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	body_text TEXT NOT NULL DEFAULT '',
	cover_url TEXT NOT NULL DEFAULT '',
	media_files_json TEXT NOT NULL DEFAULT '[]',
	media_count INTEGER NOT NULL DEFAULT 0,
	total_size INTEGER NOT NULL DEFAULT 0,
	duration_sec INTEGER NOT NULL DEFAULT 0,
	aspect_ratio TEXT NOT NULL DEFAULT '',
	uploader_id INTEGER NOT NULL DEFAULT 0,
	uploader_name TEXT NOT NULL DEFAULT '',
	audit_status TEXT NOT NULL DEFAULT 'pending',
	audit_note TEXT NOT NULL DEFAULT '',
	auditor_name TEXT NOT NULL DEFAULT '',
	audited_at INTEGER NOT NULL DEFAULT 0,
	published_online INTEGER NOT NULL DEFAULT 0,
	online_content_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jd_biz_status ON jd_contents(biz_type, audit_status, id DESC);
CREATE TABLE IF NOT EXISTS biz_operation_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_line TEXT NOT NULL,
	org_id INTEGER NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	actor_id INTEGER NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	action_type TEXT NOT NULL,
	target_title TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_biz_oplogs_line_id ON biz_operation_logs(biz_line, id DESC);
CREATE INDEX IF NOT EXISTS idx_biz_oplogs_org_id ON biz_operation_logs(biz_line, org_id, id DESC);

CREATE TABLE IF NOT EXISTS biz_rule_configs (
	biz_line TEXT PRIMARY KEY,
	config_json TEXT NOT NULL DEFAULT '{}',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	// 平滑升级已有表新增列
	s.addColumnIfMissing("users", "biz_line TEXT NOT NULL DEFAULT 'meituan_novel'")
	s.addColumnIfMissing("users", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("users", "group_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_orgs", "biz_line TEXT NOT NULL DEFAULT 'quark_account'")
	s.addColumnIfMissing("books", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("books", "org_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "uploader_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("jd_contents", "org_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("quark_settings", "min_followers_bilibili INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_imports", "min_followers_bilibili INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_accounts", "batch_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_accounts", "imported_at INTEGER NOT NULL DEFAULT 0")

	// 百万级夸克真实业务表高性能复合索引
	_, _ = s.db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_qacc_id_desc ON quark_accounts(id DESC);
		CREATE INDEX IF NOT EXISTS idx_qacc_org_stat ON quark_accounts(org_id, review_state, customer_audit_status);
		CREATE INDEX IF NOT EXISTS idx_qacc_status_rev_id ON quark_accounts(status, review_state, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qacc_cust_status_id ON quark_accounts(customer_audit_status, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qacc_platform_id ON quark_accounts(platform, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qsrc_outcome_id ON quark_source_rows(outcome, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qrev_org_id ON quark_account_reviews(org_id, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qrev_id_desc ON quark_account_reviews(id DESC);
		CREATE INDEX IF NOT EXISTS idx_qauth_org_id ON quark_authorizations(org_id, id DESC);
		CREATE INDEX IF NOT EXISTS idx_qauth_id_desc ON quark_authorizations(id DESC);
		CREATE INDEX IF NOT EXISTS idx_qlib_id_desc ON quark_auth_library(id DESC);
	`)
	s.addColumnIfMissing("books", "audit_status TEXT NOT NULL DEFAULT 'approved'")
	s.addColumnIfMissing("pull_logs", "channel TEXT NOT NULL DEFAULT '美团-小说业务'")
	s.addColumnIfMissing("quark_authorizations", "org_id INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("quark_batches", "org_id INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("quark_high_value", "assigned_org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_high_value", "assigned_at INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_skills", "storage_dir TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "files_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "file_count INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_skills", "total_size INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_materials", "file_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "file_path TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "mime_type TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "file_size INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_materials", "file_sha256 TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("users", "dept_code TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("users", "project_scopes TEXT NOT NULL DEFAULT ''")

	if err := s.ensureQuarkOrgsCompositeUnique(); err != nil {
		return err
	}
	s.migrateUserDeptsIfNeeded()

	return nil
}

// migrateUserDeptsIfNeeded 幂等将存量员工与供应商账号归位至「平台 / 阿里 / 美团 / 京东」大厂一级部门架构
func (s *Store) migrateUserDeptsIfNeeded() {
	_, _ = s.db.Exec(`UPDATE users SET dept_code = 'platform', project_scopes = '*', department = '平台管理部' WHERE role = 'admin'`)
	_, _ = s.db.Exec(`
		UPDATE users
		SET dept_code = 'supplier',
		    project_scopes = CASE WHEN biz_line IN ('quark_supplier', 'quark_account', '') THEN 'quark_account' ELSE biz_line END
		WHERE role <> 'admin' AND (biz_line = 'quark_supplier' OR org_id > 1) AND dept_code = ''`)
	_, _ = s.db.Exec(`
		UPDATE users
		SET dept_code = 'ali',
		    project_scopes = 'quark_account',
		    department = CASE WHEN department IN ('', '夸克引入业务部') THEN '阿里业务部' ELSE department END
		WHERE role <> 'admin' AND org_id <= 1 AND biz_line = 'quark_account' AND dept_code = ''`)
	_, _ = s.db.Exec(`
		UPDATE users
		SET dept_code = 'meituan',
		    project_scopes = 'meituan_novel',
		    department = CASE WHEN department IN ('', '美团小说业务部') THEN '美团业务部' ELSE department END
		WHERE role <> 'admin' AND org_id <= 1 AND biz_line = 'meituan_novel' AND dept_code = ''`)
	_, _ = s.db.Exec(`
		UPDATE users
		SET dept_code = 'jd',
		    project_scopes = biz_line,
		    department = CASE WHEN department IN ('', '京东图文业务部', '京东视频业务部') THEN '京东业务部' ELSE department END
		WHERE role <> 'admin' AND org_id <= 1 AND biz_line IN ('jd_graphic', 'jd_video') AND dept_code = ''`)
}

// ensureQuarkOrgsCompositeUnique 将旧版单列 name UNIQUE 升级为 UNIQUE(biz_line, name)，并保留现有机构 ID 不变
func (s *Store) ensureQuarkOrgsCompositeUnique() error {
	var createSQL string
	err := s.db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'table' AND name = 'quark_orgs'`).Scan(&createSQL)
	if err != nil || createSQL == "" {
		return nil
	}
	if strings.Contains(createSQL, "UNIQUE(biz_line, name)") || strings.Contains(createSQL, "UNIQUE (biz_line, name)") {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		CREATE TABLE quark_orgs_v2 (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'SUPPLIER',
			biz_line TEXT NOT NULL DEFAULT 'quark_account',
			active INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL,
			UNIQUE(biz_line, name)
		)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO quark_orgs_v2 (id, name, kind, biz_line, active, created_at)
		SELECT id, name, kind, COALESCE(NULLIF(biz_line, ''), 'quark_account'), active, created_at FROM quark_orgs`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TABLE quark_orgs`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE quark_orgs_v2 RENAME TO quark_orgs`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) seedIfEmpty() error {
	now := time.Now().UnixMilli()

	// 1. 仅确保唯一超级管理员账号「金卓」存在
	var adminCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = '金卓'`).Scan(&adminCount)
	if adminCount == 0 {
		salt := auth.GenerateSalt()
		pwd := auth.HashPassword("123456", salt)
		_, err := s.db.Exec(`
			INSERT INTO users (username, password, salt, nickname, email, phone, department, title, avatar_color, bio, role, biz_line, org_id, group_id, status, last_login_at, created_at)
			VALUES ('金卓', ?, ?, '金卓', '', '', '平台管理部', '平台总负责人', '#1677ff', '', 'admin', 'ALL', 0, 0, 1, ?, ?)`,
			pwd, salt, now, now,
		)
		if err != nil {
			return err
		}
	} else {
		_, _ = s.db.Exec(`UPDATE users SET biz_line = 'ALL', role = 'admin', department = '平台管理部' WHERE username = '金卓'`)
	}

	// 2. 初始化默认本方机构与准入规则行（仅当机构表为空时插入，避免覆盖线上已迁移机构）
	var orgCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_orgs`).Scan(&orgCount)
	if orgCount == 0 {
		_, _ = s.db.Exec(`INSERT OR IGNORE INTO quark_orgs (id, name, kind, active, created_at) VALUES (1, '贝壳', 'BEIKE', 1, ?)`, now)
	}
	_, _ = s.db.Exec(`INSERT OR IGNORE INTO quark_settings (id, min_followers_douyin, min_followers_xiaohongshu, min_works) VALUES (1, 0, 0, 50)`)

	// 3. 初始化网关基础配置行（不含任何示例假域名）
	var cfgCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM configs`).Scan(&cfgCount); err != nil {
		return err
	}
	if cfgCount == 0 {
		_, err := s.db.Exec(`
			INSERT INTO configs (id, supplier_name, protocol, host, app_secret, app_sever_auth_static_key, strict_sign_check, required_date_param)
			VALUES (1, '贝壳AIGC内容管理平台', 'https', '', '', '', 1, '')
		`)
		if err != nil {
			return err
		}
	} else {
		_, _ = s.db.Exec(`UPDATE configs SET host = '' WHERE host IN ('gateway.beike-aigc.cn', 'novel-gateway.example.com')`)
	}
	return nil
}

// ==================== 用户与认证 ====================

func scanUser(scanner interface{ Scan(dest ...any) error }) (model.User, error) {
	var u model.User
	err := scanner.Scan(
		&u.ID, &u.Username, &u.Password, &u.Salt, &u.Nickname,
		&u.Email, &u.Phone, &u.Department, &u.Title, &u.AvatarColor,
		&u.Bio, &u.Role, &u.BizLine, &u.DeptCode, &u.ProjectScopes,
		&u.OrgID, &u.OrgName, &u.GroupID, &u.GroupName, &u.Status, &u.LastLoginAt, &u.CreatedAt,
	)
	if err != nil {
		return u, err
	}
	u.HydrateDeptAndScopes()
	return u, nil
}

const userSelectFrom = `
	SELECT u.id, u.username, u.password, u.salt, u.nickname, u.email, u.phone, u.department, u.title, u.avatar_color,
	       u.bio, u.role, u.biz_line, u.dept_code, u.project_scopes,
	       u.org_id, COALESCE(o.name, ''), u.group_id, COALESCE(g.name, ''), u.status, u.last_login_at, u.created_at
	FROM users u
	LEFT JOIN quark_orgs o ON o.id = u.org_id
	LEFT JOIN quark_groups g ON g.id = u.group_id`

func (s *Store) GetUserByUsername(username string) (*model.User, error) {
	row := s.db.QueryRow(userSelectFrom+` WHERE u.username = ?`, username)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByPhone(phone string) (*model.User, error) {
	row := s.db.QueryRow(userSelectFrom+` WHERE u.phone = ?`, phone)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByID(id int64) (*model.User, error) {
	row := s.db.QueryRow(userSelectFrom+` WHERE u.id = ?`, id)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) TouchUserLogin(id int64) {
	_, _ = s.db.Exec(`UPDATE users SET last_login_at = ? WHERE id = ?`, time.Now().UnixMilli(), id)
}

func (s *Store) ListUsers() ([]model.User, error) {
	rows, err := s.db.Query(userSelectFrom + ` ORDER BY u.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, nil
}

func (s *Store) ListUsersByOrg(orgID int64) ([]model.User, error) {
	rows, err := s.db.Query(userSelectFrom+` WHERE u.org_id = ? AND u.role <> 'admin' ORDER BY u.id ASC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, nil
}

func (s *Store) CreateUser(u model.User, plainPassword string) (*model.User, error) {
	salt := auth.GenerateSalt()
	hashed := auth.HashPassword(plainPassword, salt)
	now := time.Now().UnixMilli()
	if u.AvatarColor == "" {
		u.AvatarColor = "#1677ff"
	}
	if u.Role == "" {
		u.Role = "biz_uploader"
	}
	if u.BizLine == "quark_supplier" {
		if u.OrgID <= 1 {
			return nil, errors.New("夸克供应商账号必须绑定一个外部合作供应商机构")
		}
		if u.Role != "biz_lead" && u.Role != "biz_uploader" {
			u.Role = "biz_uploader"
		}
		if u.Department == "" || u.Department == "供应商协作部" {
			u.Department = "夸克引入供应商"
		}
	}
	u.HydrateDeptAndScopes()
	res, err := s.db.Exec(`
		INSERT INTO users (username, password, salt, nickname, email, phone, department, title, avatar_color, bio, role, biz_line, dept_code, project_scopes, org_id, group_id, status, last_login_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		u.Username, hashed, salt, u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Bio, u.Role, u.BizLine, u.DeptCode, u.ProjectScopes, u.OrgID, u.GroupID, u.Status, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetUserByID(id)
}

func (s *Store) UpdateUserProfile(id int64, u model.User) (*model.User, error) {
	_, err := s.db.Exec(`
		UPDATE users SET nickname = ?, email = ?, phone = ?, department = ?, title = ?, avatar_color = ?, bio = ?
		WHERE id = ?`,
		u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Bio, id,
	)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(id)
}

func (s *Store) AdminUpdateUser(id int64, u model.User) (*model.User, error) {
	if u.BizLine == "quark_supplier" {
		if u.OrgID <= 1 {
			return nil, errors.New("夸克供应商账号必须绑定一个外部合作供应商机构")
		}
		if u.Role != "biz_lead" && u.Role != "biz_uploader" {
			u.Role = "biz_uploader"
		}
		if u.Department == "" || u.Department == "供应商协作部" {
			u.Department = "夸克引入供应商"
		}
	}
	u.HydrateDeptAndScopes()
	_, err := s.db.Exec(`
		UPDATE users SET nickname = ?, email = ?, phone = ?, department = ?, title = ?, avatar_color = ?, role = ?, biz_line = ?, dept_code = ?, project_scopes = ?, org_id = ?, group_id = ?, status = ?
		WHERE id = ?`,
		u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Role, u.BizLine, u.DeptCode, u.ProjectScopes, u.OrgID, u.GroupID, u.Status, id,
	)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(id)
}

func (s *Store) UpdateUserPassword(id int64, newPlainPassword string) error {
	salt := auth.GenerateSalt()
	hashed := auth.HashPassword(newPlainPassword, salt)
	_, err := s.db.Exec(`UPDATE users SET password = ?, salt = ? WHERE id = ?`, hashed, salt, id)
	return err
}

func (s *Store) DeleteUser(id int64) error {
	var adminCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount)
	target, err := s.GetUserByID(id)
	if err != nil {
		return err
	}
	if target.Role == "admin" && adminCount <= 1 {
		return errors.New("平台管理部至少需保留一名管理员")
	}
	_, err = s.db.Exec(`DELETE FROM users WHERE id = ?`, id)
	return err
}

// ==================== 美团网关配置 ====================

func (s *Store) GetConfig() (model.SystemConfig, error) {
	var c model.SystemConfig
	var strict int
	err := s.db.QueryRow(`
		SELECT supplier_name, protocol, host, app_secret, app_sever_auth_static_key, strict_sign_check, required_date_param
		FROM configs WHERE id = 1`).Scan(
		&c.SupplierName, &c.Protocol, &c.Host, &c.AppSecret, &c.AppSeverAuthStaticKey, &strict, &c.RequiredDateParam,
	)
	c.StrictSignCheck = strict == 1
	return c, err
}

func (s *Store) UpdateConfig(c model.SystemConfig) error {
	strict := 0
	if c.StrictSignCheck {
		strict = 1
	}
	_, err := s.db.Exec(`
		UPDATE configs SET supplier_name = ?, protocol = ?, host = ?, app_secret = ?, app_sever_auth_static_key = ?, strict_sign_check = ?, required_date_param = ?
		WHERE id = 1`,
		c.SupplierName, c.Protocol, c.Host, c.AppSecret, c.AppSeverAuthStaticKey, strict, c.RequiredDateParam,
	)
	// 同步更新技术中心密钥仓里的美团网关条目
	_, _ = s.db.Exec(`
		UPDATE tech_api_keys SET endpoint = ?, app_key = ?, app_secret = ?, updated_at = ?
		WHERE channel = '美团-小说业务'`,
		c.Protocol+"://"+c.Host, c.AppSeverAuthStaticKey, c.AppSecret, time.Now().UnixMilli(),
	)
	return err
}

// ==================== 美团小说业务 ====================

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func scanBook(scanner interface{ Scan(dest ...any) error }) (model.Book, error) {
	var b model.Book
	var isShort, isPaid, pub int
	var priceType, price sql.NullInt64
	err := scanner.Scan(
		&b.BookID, &b.BookName, &b.AuthorName, &b.CoverImageURL, &b.Introduction,
		&b.Cate1Name, &b.Cate2Name, &b.Cate3Name, &b.WordCount, &b.Keyword,
		&b.BookTag, &b.BookStatus, &b.Rank, &b.Grade, &isShort, &isPaid,
		&priceType, &price, &b.LastChapterUpdateTime, &pub, &b.AuditStatus,
		&b.OrgID, &b.OrgName, &b.UploaderName, &b.ChapterCount,
	)
	if err != nil {
		return b, err
	}
	b.IsShort = isShort == 1
	b.IsPaid = isPaid == 1
	b.PublishedToMeituan = pub == 1
	if b.AuditStatus == "" {
		b.AuditStatus = "approved"
	}
	if priceType.Valid {
		v := int(priceType.Int64)
		b.PriceType = &v
	}
	if price.Valid {
		v := int(price.Int64)
		b.Price = &v
	}
	return b, nil
}

func (s *Store) ListBooks(onlyPublished bool) ([]model.Book, error) {
	return s.ListBooksScoped(onlyPublished, 0)
}

func (s *Store) ListBooksScoped(onlyPublished bool, orgID int64) ([]model.Book, error) {
	conds := []string{"1=1"}
	args := []any{}
	if onlyPublished {
		conds = append(conds, "b.published_to_meituan = 1")
	}
	if orgID > 0 {
		conds = append(conds, "b.org_id = ?")
		args = append(args, orgID)
	}
	query := fmt.Sprintf(`
		SELECT b.book_id, b.book_name, b.author_name, b.cover_image_url, b.introduction,
		       b.cate1_name, b.cate2_name, b.cate3_name, b.word_count, b.keyword,
		       b.book_tag, b.book_status, b.rank, b.grade, b.is_short, b.is_paid,
		       b.price_type, b.price, b.last_chapter_update_time, b.published_to_meituan,
		       b.audit_status, b.org_id, b.org_name, b.uploader_name,
		       (SELECT COUNT(*) FROM chapters c WHERE c.book_id = b.book_id) AS chapter_count
		FROM books b WHERE %s
		ORDER BY b.rank ASC, b.last_chapter_update_time DESC`, strings.Join(conds, " AND "))

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.Book, 0)
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, nil
}

func (s *Store) GetBook(bookID string) (*model.Book, error) {
	row := s.db.QueryRow(`
		SELECT b.book_id, b.book_name, b.author_name, b.cover_image_url, b.introduction,
		       b.cate1_name, b.cate2_name, b.cate3_name, b.word_count, b.keyword,
		       b.book_tag, b.book_status, b.rank, b.grade, b.is_short, b.is_paid,
		       b.price_type, b.price, b.last_chapter_update_time, b.published_to_meituan,
		       b.audit_status, b.org_id, b.org_name, b.uploader_name,
		       (SELECT COUNT(*) FROM chapters c WHERE c.book_id = b.book_id) AS chapter_count
		FROM books b WHERE b.book_id = ?`, bookID)
	b, err := scanBook(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &b, nil
}

func (s *Store) SaveBook(b model.Book) error {
	if b.LastChapterUpdateTime == 0 {
		b.LastChapterUpdateTime = time.Now().UnixMilli()
	}
	if b.AuditStatus == "" {
		b.AuditStatus = "pending"
	}
	var pt, pr interface{}
	if b.IsPaid && b.PriceType != nil {
		pt = *b.PriceType
		if *b.PriceType == 2 && b.Price != nil {
			pr = *b.Price
		}
	}
	_, err := s.db.Exec(`
		INSERT INTO books (
			book_id, book_name, author_name, cover_image_url, introduction,
			cate1_name, cate2_name, cate3_name, word_count, keyword,
			book_tag, book_status, rank, grade, is_short, is_paid,
			price_type, price, last_chapter_update_time, published_to_meituan, audit_status,
			org_id, org_name, uploader_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(book_id) DO UPDATE SET
			book_name = excluded.book_name,
			author_name = excluded.author_name,
			cover_image_url = excluded.cover_image_url,
			introduction = excluded.introduction,
			cate1_name = excluded.cate1_name,
			cate2_name = excluded.cate2_name,
			cate3_name = excluded.cate3_name,
			word_count = CASE WHEN excluded.word_count > 0 THEN excluded.word_count ELSE books.word_count END,
			keyword = excluded.keyword,
			book_tag = excluded.book_tag,
			book_status = excluded.book_status,
			rank = excluded.rank,
			grade = excluded.grade,
			is_short = excluded.is_short,
			is_paid = excluded.is_paid,
			price_type = excluded.price_type,
			price = excluded.price,
			published_to_meituan = excluded.published_to_meituan,
			audit_status = excluded.audit_status,
			org_id = CASE WHEN books.org_id = 0 THEN excluded.org_id ELSE books.org_id END,
			org_name = CASE WHEN books.org_name = '' THEN excluded.org_name ELSE books.org_name END,
			uploader_name = CASE WHEN books.uploader_name = '' THEN excluded.uploader_name ELSE books.uploader_name END
	`,
		b.BookID, b.BookName, b.AuthorName, b.CoverImageURL, b.Introduction,
		b.Cate1Name, b.Cate2Name, b.Cate3Name, b.WordCount, b.Keyword,
		b.BookTag, b.BookStatus, b.Rank, b.Grade, boolToInt(b.IsShort), boolToInt(b.IsPaid),
		pt, pr, b.LastChapterUpdateTime, boolToInt(b.PublishedToMeituan), b.AuditStatus,
		b.OrgID, b.OrgName, b.UploaderName,
	)
	if err != nil {
		return err
	}

	var volCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM volumes WHERE book_id = ?`, b.BookID).Scan(&volCount)
	if volCount == 0 {
		_ = s.SaveVolume(model.Volume{BookID: b.BookID, VolumeID: "-1", VolumeName: "正文", VolumeIndex: 1})
	}
	return nil
}

func (s *Store) SetBookPublish(bookID string, published bool) error {
	audit := "approved"
	if !published {
		_, err := s.db.Exec(`UPDATE books SET published_to_meituan = 0 WHERE book_id = ?`, bookID)
		return err
	}
	_, err := s.db.Exec(`UPDATE books SET published_to_meituan = 1, audit_status = ? WHERE book_id = ?`, audit, bookID)
	return err
}

func (s *Store) AuditBook(bookID, status string) error {
	pub := 0
	if status == "approved" {
		pub = 1
	}
	_, err := s.db.Exec(`UPDATE books SET audit_status = ?, published_to_meituan = CASE WHEN ? = 'rejected' THEN 0 ELSE published_to_meituan END WHERE book_id = ?`, status, status, bookID)
	_ = pub
	return err
}

func (s *Store) DeleteBook(bookID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM chapters WHERE book_id = ?`, bookID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM volumes WHERE book_id = ?`, bookID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM books WHERE book_id = ?`, bookID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListVolumes(bookID string) ([]model.Volume, error) {
	rows, err := s.db.Query(`
		SELECT book_id, volume_id, volume_name, volume_index
		FROM volumes WHERE book_id = ? ORDER BY volume_index ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.Volume, 0)
	for rows.Next() {
		var v model.Volume
		if err := rows.Scan(&v.BookID, &v.VolumeID, &v.VolumeName, &v.VolumeIndex); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, nil
}

func (s *Store) SaveVolume(v model.Volume) error {
	_, err := s.db.Exec(`
		INSERT INTO volumes (book_id, volume_id, volume_name, volume_index)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(book_id, volume_id) DO UPDATE SET
			volume_name = excluded.volume_name,
			volume_index = excluded.volume_index`,
		v.BookID, v.VolumeID, v.VolumeName, v.VolumeIndex,
	)
	return err
}

func (s *Store) DeleteVolume(bookID, volumeID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM volumes WHERE book_id = ? AND volume_id = ?`, bookID, volumeID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE chapters SET volume_id = '-1' WHERE book_id = ? AND volume_id = ?`, bookID, volumeID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) recalcBookStats(bookID string) {
	var totalWords, maxTime sql.NullInt64
	_ = s.db.QueryRow(`SELECT SUM(word_count), MAX(update_time) FROM chapters WHERE book_id = ?`, bookID).Scan(&totalWords, &maxTime)
	if totalWords.Valid {
		_, _ = s.db.Exec(`UPDATE books SET word_count = ?, last_chapter_update_time = ? WHERE book_id = ?`,
			totalWords.Int64, maxTime.Int64, bookID)
	} else {
		_, _ = s.db.Exec(`UPDATE books SET word_count = 0 WHERE book_id = ?`, bookID)
	}
}

func scanChapter(scanner interface{ Scan(dest ...any) error }) (model.Chapter, error) {
	var c model.Chapter
	var isPaid int
	var price, rate sql.NullInt64
	err := scanner.Scan(
		&c.BookID, &c.ChapterID, &c.VolumeID, &c.ChapterName, &c.ChapterIndex,
		&c.WordCount, &c.UpdateTime, &isPaid, &price, &rate, &c.Content,
	)
	if err != nil {
		return c, err
	}
	c.IsPaid = isPaid == 1
	if price.Valid {
		v := int(price.Int64)
		c.Price = &v
	}
	if rate.Valid {
		v := int(rate.Int64)
		c.FreeViewRate = &v
	}
	return c, nil
}

func (s *Store) ListChapters(bookID string) ([]model.Chapter, error) {
	rows, err := s.db.Query(`
		SELECT book_id, chapter_id, volume_id, chapter_name, chapter_index,
		       word_count, update_time, is_paid, price, free_view_rate, content
		FROM chapters WHERE book_id = ? ORDER BY chapter_index ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.Chapter, 0)
	for rows.Next() {
		c, err := scanChapter(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

func (s *Store) GetChapter(bookID, chapterID string) (*model.Chapter, error) {
	row := s.db.QueryRow(`
		SELECT book_id, chapter_id, volume_id, chapter_name, chapter_index,
		       word_count, update_time, is_paid, price, free_view_rate, content
		FROM chapters WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID)
	c, err := scanChapter(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

func (s *Store) SaveChapter(c model.Chapter) error {
	if c.VolumeID == "" {
		c.VolumeID = "-1"
	}
	c.Content = sign.NormalizeContent(c.Content)
	c.WordCount = sign.CountWords(c.Content)
	if c.UpdateTime == 0 {
		c.UpdateTime = time.Now().UnixMilli()
	}

	var pr, rate interface{}
	if c.IsPaid {
		if c.Price != nil {
			pr = *c.Price
		}
		if c.FreeViewRate != nil {
			rate = *c.FreeViewRate
		}
	}

	_, err := s.db.Exec(`
		INSERT INTO chapters (
			book_id, chapter_id, volume_id, chapter_name, chapter_index,
			word_count, update_time, is_paid, price, free_view_rate, content
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(book_id, chapter_id) DO UPDATE SET
			volume_id = excluded.volume_id,
			chapter_name = excluded.chapter_name,
			chapter_index = excluded.chapter_index,
			word_count = excluded.word_count,
			update_time = excluded.update_time,
			is_paid = excluded.is_paid,
			price = excluded.price,
			free_view_rate = excluded.free_view_rate,
			content = excluded.content`,
		c.BookID, c.ChapterID, c.VolumeID, c.ChapterName, c.ChapterIndex,
		c.WordCount, c.UpdateTime, boolToInt(c.IsPaid), pr, rate, c.Content,
	)
	if err != nil {
		return err
	}
	s.recalcBookStats(c.BookID)
	return nil
}

func (s *Store) BatchImportChapters(bookID, volumeID string, items []struct {
	ChapterName string `json:"chapterName"`
	Content     string `json:"content"`
}) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	if volumeID == "" {
		volumeID = "-1"
	}

	var maxIdx sql.NullInt64
	_ = s.db.QueryRow(`SELECT MAX(chapter_index) FROM chapters WHERE book_id = ?`, bookID).Scan(&maxIdx)
	startIdx := int64(0)
	if maxIdx.Valid {
		startIdx = maxIdx.Int64 + 1
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	stmt, err := tx.Prepare(`
		INSERT INTO chapters (book_id, chapter_id, volume_id, chapter_name, chapter_index, word_count, update_time, is_paid, content)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for i, item := range items {
		norm := sign.NormalizeContent(item.Content)
		words := sign.CountWords(norm)
		idx := startIdx + int64(i)
		chID := fmt.Sprintf("CH_%s_%d_%d", bookID, idx, (now+int64(i))%10000)
		if _, err := stmt.Exec(bookID, chID, volumeID, strings.TrimSpace(item.ChapterName), idx, words, now+int64(i), norm); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.recalcBookStats(bookID)
	return len(items), nil
}

func (s *Store) DeleteChapter(bookID, chapterID string) error {
	if _, err := s.db.Exec(`DELETE FROM chapters WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID); err != nil {
		return err
	}
	s.recalcBookStats(bookID)
	return nil
}

// ==================== 审计日志 ====================

func (s *Store) InsertPullLog(l model.PullLog) error {
	if l.CreatedAt == 0 {
		l.CreatedAt = time.Now().UnixMilli()
	}
	if l.Channel == "" {
		l.Channel = "美团-小说业务"
	}
	_, err := s.db.Exec(`
		INSERT INTO pull_logs (channel, endpoint, query, client_ip, sign_valid, status_code, message, duration_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Channel, l.Endpoint, l.Query, l.ClientIP, boolToInt(l.SignValid), l.StatusCode, l.Message, l.DurationMs, l.CreatedAt,
	)
	return err
}

func (s *Store) ListPullLogs(limit int) ([]model.PullLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT id, channel, endpoint, query, client_ip, sign_valid, status_code, message, duration_ms, created_at
		FROM pull_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.PullLog, 0)
	for rows.Next() {
		var l model.PullLog
		var valid int
		if err := rows.Scan(&l.ID, &l.Channel, &l.Endpoint, &l.Query, &l.ClientIP, &valid, &l.StatusCode, &l.Message, &l.DurationMs, &l.CreatedAt); err != nil {
			return nil, err
		}
		l.SignValid = valid == 1
		list = append(list, l)
	}
	return list, nil
}

func (s *Store) ClearPullLogs() error {
	_, err := s.db.Exec(`DELETE FROM pull_logs`)
	return err
}
