package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/novelops"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/sign"
)

// Config 数据库与上传目录配置
type Config struct {
	DBPath       string
	DatabaseURL  string
	DataDir      string
	MaxOpenConns int
	MaxIdleConns int
}

// Store 全业务数据访问层（支持 PostgreSQL 云数据库并发引擎与 SQLite 本地回退）
type Store struct {
	db            *dbAdapter
	dialect       string
	dbPath        string
	dataDir       string
	sysMon        *systemMonitor
	cache         *perfCache
	quarkAuthMu       sync.Mutex
	userDeleteMu      sync.Mutex
	aiTaskMu          sync.RWMutex
	jdUsageBackfillMu sync.Mutex
	jdUsageChecked    bool
	visualStatsMu     sync.RWMutex
	visualStatsCache  *jdVisualStatsCacheEntry
	onAiTaskSaved     func(model.AiTask)
}

// InvalidateStatsCache 手动递增数据库写代际，使全部统计/列表缓存立即失效
func (s *Store) InvalidateStatsCache() {
	if s != nil {
		s.InvalidateJdVisualAssetStatsCache()
		if s.db != nil {
			s.db.InvalidateSeqs()
		}
	}
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) DBPath() string {
	return s.dbPath
}

// NovelsDir 返回标准小说 TXT 存储目录（<data>/novels）
func (s *Store) NovelsDir() string {
	if s.dataDir == "" {
		return filepath.Join("./data", "novels")
	}
	return filepath.Join(filepath.Dir(s.dataDir), "novels")
}

func (s *Store) Dialect() string {
	return s.dialect
}

func (s *Store) isPostgres() bool {
	return s.dialect == DialectPostgres
}

func (s *Store) Ping() error {
	return s.db.Ping()
}

func New(dbPath string) (*Store, error) {
	return NewWithConfig(Config{DBPath: dbPath})
}

// ResolveDefaultSQLitePath 优先沿用已有数据库文件（优先 beike_aigc.db，若存在旧库 novel.db 则无缝沿用，全新环境默认创建 beike_aigc.db）
func ResolveDefaultSQLitePath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = "./data"
	}
	newPath := filepath.Join(dir, "beike_aigc.db")
	if _, err := os.Stat(newPath); err == nil {
		return newPath
	}
	legacyPath := filepath.Join(dir, "novel.db")
	if _, err := os.Stat(legacyPath); err == nil {
		return legacyPath
	}
	return newPath
}

// RuntimeConfig 统一解析服务与维护命令的数据库和文件存储位置。
func RuntimeConfig(dbPath, databaseURL string) Config {
	dbPath = strings.TrimSpace(dbPath)
	databaseURL = strings.TrimSpace(databaseURL)
	if dbPath == "" {
		dbPath = strings.TrimSpace(os.Getenv("DB_PATH"))
	}
	if databaseURL == "" {
		databaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	dataDir := strings.TrimSpace(os.Getenv("BEIKE_DATA_DIR"))
	if dbPath == "" && dataDir == "" {
		mode := strings.TrimSpace(os.Getenv("BEIKE_ENV"))
		if mode == "" {
			mode = strings.TrimSpace(os.Getenv("APP_ENV"))
		}
		if strings.EqualFold(mode, "production") {
			if info, err := os.Stat("/var/lib/beike-aigc"); err == nil && info.IsDir() {
				dataDir = "/var/lib/beike-aigc"
			}
		}
	}
	if dbPath == "" {
		dbPath = ResolveDefaultSQLitePath(dataDir)
	}
	return Config{DBPath: dbPath, DatabaseURL: databaseURL, DataDir: dataDir}
}

func NewWithConfig(cfg Config) (*Store, error) {
	dbPath := strings.TrimSpace(cfg.DBPath)
	baseDir := strings.TrimSpace(cfg.DataDir)
	if dbPath == "" {
		if baseDir != "" {
			dbPath = ResolveDefaultSQLitePath(baseDir)
		} else {
			dbPath = ResolveDefaultSQLitePath("./data")
		}
	}
	if baseDir == "" {
		baseDir = filepath.Dir(dbPath)
	}
	uploadDir := filepath.Join(baseDir, "uploads")
	for _, sub := range []string{"skills", "materials", "jd", "skill-envs", "skill-cache", "ai-outputs"} {
		if err := os.MkdirAll(filepath.Join(uploadDir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Join(baseDir, "novels"), 0o755); err != nil {
		return nil, err
	}

	dbURL := strings.TrimSpace(cfg.DatabaseURL)
	// 显式配置的连接串由 pgx 解析（支持 URL 和 key=value），配置错误时禁止回退新建本地库。
	if dbURL != "" {
		rawDB, err := sql.Open("pgx", dbURL)
		if err != nil {
			return nil, fmt.Errorf("打开 PostgreSQL 连接失败: %w", err)
		}
		maxOpen := cfg.MaxOpenConns
		if maxOpen <= 0 {
			maxOpen = 64
		}
		maxIdle := cfg.MaxIdleConns
		if maxIdle <= 0 {
			maxIdle = 24
		}
		if maxIdle > maxOpen {
			maxIdle = maxOpen
		}
		rawDB.SetMaxOpenConns(maxOpen)
		rawDB.SetMaxIdleConns(maxIdle)
		rawDB.SetConnMaxLifetime(30 * time.Minute)
		rawDB.SetConnMaxIdleTime(10 * time.Minute)
		if err := rawDB.Ping(); err != nil {
			_ = rawDB.Close()
			return nil, fmt.Errorf("连通 PostgreSQL 失败: %w", err)
		}
		s := &Store{
			db:      &dbAdapter{raw: rawDB, dialect: DialectPostgres},
			dialect: DialectPostgres,
			dbPath:  "",
			dataDir: uploadDir,
			cache:   newPerfCache(512),
		}
		if err := s.migratePostgres(); err != nil {
			_ = rawDB.Close()
			return nil, err
		}
		if err := s.seedIfEmpty(); err != nil {
			_ = rawDB.Close()
			return nil, err
		}
		s.syncPostgresSerials()
		// 异步刷新 PostgreSQL 优化器统计信息（直连 raw.Exec，不触发写代际递增）
		go func(db *sql.DB) {
			_, _ = db.Exec("ANALYZE")
		}(rawDB)
		s.initSystemMonitor()
		return s, nil
	}

	if !sqliteDriverAvailable {
		return nil, errors.New("当前二进制以无 CGO 纯静态模式编译，请配置 DATABASE_URL 使用 PostgreSQL，或使用 CGO_ENABLED=1 编译以启用 SQLite")
	}
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_busy_timeout=15000&_synchronous=NORMAL&_txlock=immediate&_foreign_keys=on&_secure_delete=true", dbPath)
	rawDB, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	rawDB.SetMaxOpenConns(8)

	s := &Store{
		db:      &dbAdapter{raw: rawDB, dialect: DialectSQLite},
		dialect: DialectSQLite,
		dbPath:  dbPath,
		dataDir: uploadDir,
		cache:   newPerfCache(512),
	}
	if err := s.migrate(); err != nil {
		_ = rawDB.Close()
		return nil, err
	}
	if err := s.seedIfEmpty(); err != nil {
		_ = rawDB.Close()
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
	ai_budget_micros INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	UNIQUE(biz_line, name)
);

CREATE TABLE IF NOT EXISTS quota_approval_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	org_id INTEGER NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	target_user_id INTEGER NOT NULL DEFAULT 0,
	target_user_name TEXT NOT NULL DEFAULT '',
	requester_id INTEGER NOT NULL DEFAULT 0,
	requester_name TEXT NOT NULL DEFAULT '',
	biz_line TEXT NOT NULL DEFAULT '',
	old_micros INTEGER NOT NULL DEFAULT 0,
	delta_micros INTEGER NOT NULL DEFAULT 0,
	new_micros INTEGER NOT NULL DEFAULT 0,
	reason TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	reviewer_id INTEGER NOT NULL DEFAULT 0,
	reviewer_name TEXT NOT NULL DEFAULT '',
	review_note TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	reviewed_at INTEGER NOT NULL DEFAULT 0,
	yuntu_enabled INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_quota_approvals_status ON quota_approval_requests(status, id);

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
	min_works INTEGER NOT NULL DEFAULT 50,
	reject_reasons_json TEXT NOT NULL DEFAULT ''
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

CREATE TABLE IF NOT EXISTS quark_distribution_requests (
	actor_id INTEGER NOT NULL,
	request_key TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	result_json TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (actor_id, request_key)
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
	account_level TEXT NOT NULL DEFAULT '',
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

CREATE TABLE IF NOT EXISTS quark_public_pool (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	serial_no TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL,
	invalid_data TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL DEFAULT '',
	url_key TEXT NOT NULL DEFAULT '',
	cross_platform_dup TEXT NOT NULL DEFAULT '',
	external_id TEXT NOT NULL DEFAULT '',
	account_level TEXT NOT NULL DEFAULT '',
	followers_total TEXT NOT NULL DEFAULT '',
	works_total TEXT NOT NULL DEFAULT '',
	audit_status TEXT NOT NULL DEFAULT '',
	duplicate_status TEXT NOT NULL DEFAULT '',
	submit_time TEXT NOT NULL DEFAULT '',
	upload_status TEXT NOT NULL DEFAULT '',
	machine_reject_reason TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	raw_json TEXT NOT NULL DEFAULT '{}',
	distribution_status TEXT NOT NULL DEFAULT 'AVAILABLE',
	assigned_org_id INTEGER NOT NULL DEFAULT 0,
	assigned_supplier TEXT NOT NULL DEFAULT '',
	assigned_at INTEGER NOT NULL DEFAULT 0,
	last_review_note TEXT NOT NULL DEFAULT '',
	offshelf_note TEXT NOT NULL DEFAULT '',
	offshelf_by TEXT NOT NULL DEFAULT '',
	offshelf_at INTEGER NOT NULL DEFAULT 0,
	source_batch_id INTEGER NOT NULL DEFAULT 0,
	source_filename TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	UNIQUE(platform, url_key)
);
CREATE INDEX IF NOT EXISTS idx_qpp_status ON quark_public_pool(distribution_status, id DESC);
CREATE INDEX IF NOT EXISTS idx_qpp_org ON quark_public_pool(assigned_org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qpp_ext ON quark_public_pool(platform, external_id);

CREATE TABLE IF NOT EXISTS quark_public_pool_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL,
	applicant_org_id INTEGER NOT NULL,
	applicant_org_name TEXT NOT NULL DEFAULT '',
	applicant_user_id INTEGER NOT NULL DEFAULT 0,
	applicant_user_name TEXT NOT NULL DEFAULT '',
	request_note TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'PENDING',
	review_note TEXT NOT NULL DEFAULT '',
	reviewer_id INTEGER NOT NULL DEFAULT 0,
	reviewer_name TEXT NOT NULL DEFAULT '',
	reviewed_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qppr_status ON quark_public_pool_requests(status, id DESC);
CREATE INDEX IF NOT EXISTS idx_qppr_org ON quark_public_pool_requests(applicant_org_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_qppr_pending_unique ON quark_public_pool_requests(item_id, applicant_org_id) WHERE status = 'PENDING';

CREATE TABLE IF NOT EXISTS quark_public_pool_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL,
	actor_id INTEGER NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qppe_item ON quark_public_pool_events(item_id, id DESC);

-- AI效能中心（Skill技能与AI数据库真实文件存储）
CREATE TABLE IF NOT EXISTS center_skills (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	skill_code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '',
	biz_scope TEXT NOT NULL DEFAULT '通用',
	version TEXT NOT NULL DEFAULT 'v1.0.0',
	description TEXT NOT NULL DEFAULT '',
	trigger_desc TEXT NOT NULL DEFAULT '',
	auto_invoke INTEGER NOT NULL DEFAULT 1,
	prompt_content TEXT NOT NULL DEFAULT '',
	linked_material_ids TEXT NOT NULL DEFAULT '[]',
	builtin_tools_json TEXT NOT NULL DEFAULT '[]',
	capabilities_json TEXT NOT NULL DEFAULT '[]',
	required_tools_json TEXT NOT NULL DEFAULT '[]',
	env_status TEXT NOT NULL DEFAULT 'none',
	env_dir TEXT NOT NULL DEFAULT '',
	env_log TEXT NOT NULL DEFAULT '',
	env_updated_at INTEGER NOT NULL DEFAULT 0,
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
	asset_code TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '',
	biz_scope TEXT NOT NULL DEFAULT '通用',
	category TEXT NOT NULL DEFAULT 'SOP作业规范',
	tags TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	full_text TEXT NOT NULL DEFAULT '',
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

-- 分业务三方平台拉取网关与交付凭证配置
CREATE TABLE IF NOT EXISTS platform_pull_configs (
	biz_line TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 1,
	supplier_name TEXT NOT NULL DEFAULT '贝壳AIGC内容管理平台',
	supplier_code TEXT NOT NULL DEFAULT '',
	protocol TEXT NOT NULL DEFAULT 'https',
	host TEXT NOT NULL DEFAULT '',
	auth_mode TEXT NOT NULL DEFAULT 'hmac_sha256',
	app_key TEXT NOT NULL DEFAULT '',
	app_secret TEXT NOT NULL DEFAULT '',
	app_sever_auth_static_key TEXT NOT NULL DEFAULT '',
	strict_sign_check INTEGER NOT NULL DEFAULT 1,
	required_date_param TEXT NOT NULL DEFAULT '',
	ip_whitelist TEXT NOT NULL DEFAULT '',
	rate_limit_qps INTEGER NOT NULL DEFAULT 50,
	contact_note TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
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

CREATE TABLE IF NOT EXISTS jd_sku_pool (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_type TEXT NOT NULL DEFAULT 'graphic',
	sku_id TEXT NOT NULL,
	sku_name TEXT NOT NULL DEFAULT '',
	cat_l1 TEXT NOT NULL DEFAULT '',
	cat_l2 TEXT NOT NULL DEFAULT '',
	cat_l3 TEXT NOT NULL DEFAULT '',
	max_count INTEGER NOT NULL DEFAULT 5,
	assign_date TEXT NOT NULL DEFAULT '',
	source_sheet TEXT NOT NULL DEFAULT '',
	collected_title TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	cover_url TEXT NOT NULL DEFAULT '',
	price REAL NOT NULL DEFAULT 0,
	brand TEXT NOT NULL DEFAULT '',
	shop_name TEXT NOT NULL DEFAULT '',
	main_images_json TEXT NOT NULL DEFAULT '[]',
	sku_images_json TEXT NOT NULL DEFAULT '[]',
	detail_images_json TEXT NOT NULL DEFAULT '[]',
	props_json TEXT NOT NULL DEFAULT '{}',
	sku_specs_json TEXT NOT NULL DEFAULT '{}',
	directions_json TEXT NOT NULL DEFAULT '[]',
	image_filter_json TEXT NOT NULL DEFAULT '{}',
	multiview_json TEXT NOT NULL DEFAULT '{}',
	collect_status TEXT NOT NULL DEFAULT 'pending',
	collect_attempts INTEGER NOT NULL DEFAULT 0,
	collect_source TEXT NOT NULL DEFAULT '',
	collect_error TEXT NOT NULL DEFAULT '',
	collected_at INTEGER NOT NULL DEFAULT 0,
	org_id INTEGER NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	creator_id INTEGER NOT NULL DEFAULT 0,
	creator_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE(biz_type, org_id, assign_date, sku_id)
);
CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_updated ON jd_sku_pool(biz_type, org_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS jd_video_jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	job_code TEXT NOT NULL UNIQUE,
	sku_pool_id INTEGER NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	org_id INTEGER NOT NULL DEFAULT 0,
	slot_index INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'PENDING',
	audio_mode TEXT NOT NULL DEFAULT 'voiceover',
	voice_pool_id TEXT NOT NULL DEFAULT '',
	engine_used TEXT NOT NULL DEFAULT '',
	keyframe_url TEXT NOT NULL DEFAULT '',
	magi_ai_task_id TEXT NOT NULL DEFAULT '',
	magi_upstream_id TEXT NOT NULL DEFAULT '',
	raw_video_path TEXT NOT NULL DEFAULT '',
	muxed_video_path TEXT NOT NULL DEFAULT '',
	vtt_path TEXT NOT NULL DEFAULT '',
	cover_path TEXT NOT NULL DEFAULT '',
	duration_sec INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	voiceover_json TEXT NOT NULL DEFAULT '[]',
	overlay_badges_json TEXT NOT NULL DEFAULT '[]',
	timeline_prompt TEXT NOT NULL DEFAULT '',
	recipe_json TEXT NOT NULL DEFAULT '{}',
	content_id INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	creator_id INTEGER NOT NULL DEFAULT 0,
	creator_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_video_jobs_sku_updated ON jd_video_jobs(sku_pool_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_jd_video_jobs_content ON jd_video_jobs(content_id);

CREATE TABLE IF NOT EXISTS jd_audit_feedback (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	content_id INTEGER NOT NULL DEFAULT 0,
	sku_pool_id INTEGER NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	slot_index INTEGER NOT NULL DEFAULT 1,
	action_type TEXT NOT NULL DEFAULT 'reject',
	reasons_json TEXT NOT NULL DEFAULT '[]',
	custom_note TEXT NOT NULL DEFAULT '',
	scene_group_id TEXT NOT NULL DEFAULT '',
	affected_pose_uids_json TEXT NOT NULL DEFAULT '[]',
	asset_dispositions_json TEXT NOT NULL DEFAULT '[]',
	deleted_media_json TEXT NOT NULL DEFAULT '[]',
	auditor_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_audit_fb_sku ON jd_audit_feedback(sku_pool_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_jd_audit_fb_content ON jd_audit_feedback(content_id);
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

CREATE TABLE IF NOT EXISTS biz_project_registry (
	project_key TEXT PRIMARY KEY,
	dept_code TEXT NOT NULL,
	dept_label TEXT NOT NULL,
	project_label TEXT NOT NULL,
	unit_label TEXT NOT NULL DEFAULT '条',
	databank_enabled INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 100,
	enabled INTEGER NOT NULL DEFAULT 1,
	ai_enabled INTEGER NOT NULL DEFAULT 1,
	ai_capabilities_json TEXT NOT NULL DEFAULT '[]',
	ai_remark TEXT NOT NULL DEFAULT '',
	ai_updated_by TEXT NOT NULL DEFAULT '',
	ai_updated_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS biz_import_templates (
	biz_line TEXT NOT NULL,
	kind TEXT NOT NULL,
	version INTEGER NOT NULL,
	columns_json TEXT NOT NULL,
	workbook BLOB,
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (biz_line, kind, version)
);

CREATE TABLE IF NOT EXISTS biz_databank_batches (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_line TEXT NOT NULL,
	databank_kind TEXT NOT NULL DEFAULT 'HISTORY',
	filename TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	total INTEGER NOT NULL DEFAULT 0,
	accepted INTEGER NOT NULL DEFAULT 0,
	duplicates INTEGER NOT NULL DEFAULT 0,
	rejected INTEGER NOT NULL DEFAULT 0,
	keys_added INTEGER NOT NULL DEFAULT 0,
	actor_id INTEGER NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bdb_batches_biz ON biz_databank_batches(biz_line, databank_kind, id DESC);

CREATE TABLE IF NOT EXISTS biz_databank_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	batch_id INTEGER NOT NULL DEFAULT 0,
	biz_line TEXT NOT NULL,
	databank_kind TEXT NOT NULL DEFAULT 'HISTORY',
	channel TEXT NOT NULL DEFAULT '',
	primary_code TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	sub_title TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL DEFAULT '',
	online_id TEXT NOT NULL DEFAULT '',
	status_tag TEXT NOT NULL DEFAULT '',
	extra_note TEXT NOT NULL DEFAULT '',
	filename TEXT NOT NULL DEFAULT '',
	actor_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_kind ON biz_databank_items(biz_line, databank_kind, id DESC);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_code ON biz_databank_items(biz_line, primary_code);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_title ON biz_databank_items(biz_line, title);

CREATE TABLE IF NOT EXISTS biz_databank_keys (
	biz_line TEXT NOT NULL,
	databank_kind TEXT NOT NULL DEFAULT 'HISTORY',
	key_kind TEXT NOT NULL,
	key_val TEXT NOT NULL,
	item_id INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (biz_line, databank_kind, key_kind, key_val)
);
CREATE INDEX IF NOT EXISTS idx_bdb_keys_item ON biz_databank_keys(item_id);

CREATE VIEW IF NOT EXISTS gov_orgs AS SELECT * FROM quark_orgs;
CREATE VIEW IF NOT EXISTS gov_groups AS SELECT * FROM quark_groups;

CREATE TABLE IF NOT EXISTS ai_provider_sites (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	base_url TEXT NOT NULL,
	api_key TEXT NOT NULL DEFAULT '',
	protocol_mode TEXT NOT NULL DEFAULT 'auto',
	region TEXT NOT NULL DEFAULT 'cn',
	supported_models_json TEXT NOT NULL DEFAULT '[]',
	model_mapping_json TEXT NOT NULL DEFAULT '{}',
	model_prices_json TEXT NOT NULL DEFAULT '{}',
	allow_any_model INTEGER NOT NULL DEFAULT 1,
	priority INTEGER NOT NULL DEFAULT 100,
	enabled INTEGER NOT NULL DEFAULT 1,
	source TEXT NOT NULL DEFAULT 'manual',
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '[]',
	group_name TEXT NOT NULL DEFAULT '',
	lock_models INTEGER NOT NULL DEFAULT 0,
	last_check_status TEXT NOT NULL DEFAULT '',
	last_check_msg TEXT NOT NULL DEFAULT '',
	last_check_at INTEGER NOT NULL DEFAULT 0,
	remark TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_ai_sites_priority ON ai_provider_sites(enabled, priority DESC, id ASC);

CREATE TABLE IF NOT EXISTS ai_model_catalog (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	model_id TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL,
	modality TEXT NOT NULL,
	vendor TEXT NOT NULL DEFAULT '',
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '',
	fixed_resolution TEXT NOT NULL DEFAULT '',
	fixed_quality TEXT NOT NULL DEFAULT '',
	region_note TEXT NOT NULL DEFAULT '',
	pe_enabled INTEGER NOT NULL DEFAULT 1,
	aliases_json TEXT NOT NULL DEFAULT '[]',
	spec_json TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 100,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_ai_models_mod ON ai_model_catalog(modality, sort_order ASC, id ASC);

CREATE TABLE IF NOT EXISTS ai_tasks (
	task_id TEXT PRIMARY KEY,
	modality TEXT NOT NULL,
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_key TEXT NOT NULL DEFAULT '',
	model_id TEXT NOT NULL,
	wire_model TEXT NOT NULL DEFAULT '',
	site_id INTEGER NOT NULL DEFAULT 0,
	site_name TEXT NOT NULL DEFAULT '',
	site_base_url TEXT NOT NULL DEFAULT '',
	upstream_task_id TEXT NOT NULL DEFAULT '',
	submit_url TEXT NOT NULL DEFAULT '',
	poll_url TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'PENDING',
	progress TEXT NOT NULL DEFAULT '0%',
	pe_enabled INTEGER NOT NULL DEFAULT 1,
	pe_mode TEXT NOT NULL DEFAULT '',
	raw_prompt TEXT NOT NULL DEFAULT '',
	final_prompt TEXT NOT NULL DEFAULT '',
	request_json TEXT NOT NULL DEFAULT '{}',
	result_urls_json TEXT NOT NULL DEFAULT '[]',
	result_text TEXT NOT NULL DEFAULT '',
	raw_response_json TEXT NOT NULL DEFAULT '{}',
	error_msg TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	estimated_cost_rmb REAL NOT NULL DEFAULT 0,
	poll_count INTEGER NOT NULL DEFAULT 0,
	last_polled_at INTEGER NOT NULL DEFAULT 0,
	created_by TEXT NOT NULL DEFAULT '',
	owner_subject TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_ai_tasks_status_poll ON ai_tasks(status, last_polled_at);
CREATE INDEX IF NOT EXISTS idx_ai_tasks_created ON ai_tasks(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_tasks_upstream ON ai_tasks(upstream_task_id);

CREATE TABLE IF NOT EXISTS daily_report_configs (
	biz_line TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	channel_type TEXT NOT NULL DEFAULT 'wecom',
	webhook_url TEXT NOT NULL DEFAULT '',
	deadline TEXT NOT NULL DEFAULT '18:00',
	skip_weekend INTEGER NOT NULL DEFAULT 0,
	last_sent_date TEXT NOT NULL DEFAULT '',
	last_sent_at INTEGER NOT NULL DEFAULT 0,
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS daily_report_auto_locks (
	biz_line TEXT NOT NULL,
	report_date TEXT NOT NULL,
	sent_at INTEGER NOT NULL,
	PRIMARY KEY (biz_line, report_date)
);

CREATE TABLE IF NOT EXISTS daily_report_sends (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_line TEXT NOT NULL,
	report_date TEXT NOT NULL,
	trigger_type TEXT NOT NULL DEFAULT 'auto',
	deadline TEXT NOT NULL DEFAULT '18:00',
	status TEXT NOT NULL DEFAULT 'ok',
	content_preview TEXT NOT NULL DEFAULT '',
	error_msg TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_daily_report_sends_biz_id ON daily_report_sends(biz_line, id DESC);

-- B2B 批量工单：内部主管派发 → 创作空间领取 → 投递回填 → 质检闭环
CREATE TABLE IF NOT EXISTS biz_work_orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	biz_line TEXT NOT NULL,
	org_id INTEGER NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	assignee_user_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	book_id TEXT NOT NULL DEFAULT '',
	book_title TEXT NOT NULL DEFAULT '',
	sku_id TEXT NOT NULL DEFAULT '',
	product_name TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	duration_sec INTEGER NOT NULL DEFAULT 0,
	aspect_ratio TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'open',
	delivered_record_id TEXT NOT NULL DEFAULT '',
	idempotency_key TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_biz_work_orders_scope ON biz_work_orders(biz_line, status, org_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_biz_work_orders_idem ON biz_work_orders(biz_line, idempotency_key) WHERE idempotency_key <> '';

-- 创作空间投递幂等回执缓存：(user_id, idempotency_key) 唯一
CREATE TABLE IF NOT EXISTS delivery_idempotency (
	user_id INTEGER NOT NULL,
	idempotency_key TEXT NOT NULL,
	target_project TEXT NOT NULL DEFAULT '',
	result_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, idempotency_key)
);

-- 京东图文实拍线稿与空镜视觉资产库
CREATE TABLE IF NOT EXISTS jd_visual_assets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	asset_uid TEXT NOT NULL UNIQUE,
	asset_kind TEXT NOT NULL,
	slot TEXT NOT NULL DEFAULT '',
	cat_l3 TEXT NOT NULL DEFAULT '',
	product_mode TEXT NOT NULL DEFAULT 'wearable',
	gender TEXT NOT NULL DEFAULT '',
	has_back_pose INTEGER NOT NULL DEFAULT 0,
	prompt_text TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}',
	file_path TEXT NOT NULL DEFAULT '',
	file_url TEXT NOT NULL DEFAULT '',
	source_batch TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_visual_assets_kind_cat ON jd_visual_assets(asset_kind, cat_l3, enabled);
CREATE INDEX IF NOT EXISTS idx_jd_visual_assets_slot_mode ON jd_visual_assets(slot, product_mode, enabled);

-- 京东图文视觉资产持久化使用频次账本（支持全库均衡调度、7日滑动窗口与组合冷却）
CREATE TABLE IF NOT EXISTS jd_visual_asset_usage_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	content_id INTEGER NOT NULL DEFAULT 0,
	sku_pool_id INTEGER NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	slot_index INTEGER NOT NULL DEFAULT 0,
	asset_uid TEXT NOT NULL,
	asset_kind TEXT NOT NULL DEFAULT '',
	scene_group_id TEXT NOT NULL DEFAULT '',
	paired_scene_group_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_asset ON jd_visual_asset_usage_events(asset_uid, created_at);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_group ON jd_visual_asset_usage_events(scene_group_id, created_at);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_content ON jd_visual_asset_usage_events(content_id);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_pair ON jd_visual_asset_usage_events(paired_scene_group_id, asset_uid);

-- 云卡算力实时状态、异步任务进度与异步日志流
CREATE TABLE IF NOT EXISTS cloud_gpu_nodes (
	node_id TEXT PRIMARY KEY,
	node_name TEXT NOT NULL DEFAULT '',
	gpu_name TEXT NOT NULL DEFAULT '',
	endpoint TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'idle',
	online INTEGER NOT NULL DEFAULT 1,
	vram_used_mib REAL NOT NULL DEFAULT 0,
	vram_total_mib REAL NOT NULL DEFAULT 0,
	peak_vram_mib REAL NOT NULL DEFAULT 0,
	gpu_util_pct REAL NOT NULL DEFAULT 0,
	temp_c REAL NOT NULL DEFAULT 0,
	power_w REAL NOT NULL DEFAULT 0,
	queued_jobs INTEGER NOT NULL DEFAULT 0,
	active_batch_json TEXT NOT NULL DEFAULT '{}',
	stats_json TEXT NOT NULL DEFAULT '{}',
	source_mode TEXT NOT NULL DEFAULT 'push_telemetry',
	heartbeat_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cloud_gpu_jobs (
	job_id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL DEFAULT '',
	job_type TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	stage TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'RUNNING',
	done_count INTEGER NOT NULL DEFAULT 0,
	total_count INTEGER NOT NULL DEFAULT 0,
	cached_count INTEGER NOT NULL DEFAULT 0,
	gpu_count INTEGER NOT NULL DEFAULT 0,
	failed_count INTEGER NOT NULL DEFAULT 0,
	concurrency INTEGER NOT NULL DEFAULT 0,
	rate_per_min REAL NOT NULL DEFAULT 0,
	eta_sec INTEGER NOT NULL DEFAULT 0,
	detail_json TEXT NOT NULL DEFAULT '{}',
	error_msg TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL DEFAULT 0,
	finished_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_cloud_gpu_jobs_updated ON cloud_gpu_jobs(updated_at DESC);

CREATE TABLE IF NOT EXISTS cloud_gpu_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id TEXT NOT NULL DEFAULT '',
	node_id TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'system',
	level TEXT NOT NULL DEFAULT 'INFO',
	stage TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_cloud_gpu_logs_job ON cloud_gpu_logs(job_id, id DESC);
`
	if _, err := s.db.Exec(schema + handoffTicketSchema); err != nil {
		return err
	}

	// 平滑升级已有表新增列
	var hasTaskOwner bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('ai_tasks') WHERE name='owner_subject')").Scan(&hasTaskOwner); err != nil {
		return err
	}
	if !hasTaskOwner {
		if _, err := s.db.Exec("ALTER TABLE ai_tasks ADD COLUMN owner_subject TEXT NOT NULL DEFAULT ''"); err != nil {
			// 并发启动时，另一个进程可能已经完成这项迁移。
			if err := s.db.QueryRow("SELECT COUNT(*) FROM (SELECT owner_subject FROM ai_tasks LIMIT 0)").Scan(new(int)); err != nil {
				return err
			}
		}
	}

	s.addColumnIfMissing("users", "biz_line TEXT NOT NULL DEFAULT 'meituan_novel'")
	s.addColumnIfMissing("users", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("users", "group_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_orgs", "biz_line TEXT NOT NULL DEFAULT 'quark_account'")
	s.addColumnIfMissing("books", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("books", "org_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "uploader_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "source_url TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "source_book_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "recommend_title TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "target_word_count INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("books", "content_status TEXT NOT NULL DEFAULT 'complete'")
	s.addColumnIfMissing("books", "txt_file_path TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("jd_contents", "org_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "slot_index INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("jd_contents", "direction_tag TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "quality_grade TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "cat_l1 TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "cat_l2 TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "cat_l3 TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_contents", "sku_pool_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("jd_contents", "assign_date TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_sku_pool", "assign_date TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_sku_pool", "source_sheet TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("jd_audit_feedback", "deleted_media_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("biz_databank_items", "online_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("quark_settings", "min_followers_bilibili INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_settings", "reject_reasons_json TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("quark_imports", "min_followers_bilibili INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_accounts", "batch_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_accounts", "imported_at INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_distribution_batches", "skipped_unexported INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("ai_provider_sites", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("ai_provider_sites", "project_keys TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("ai_provider_sites", "group_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("ai_provider_sites", "lock_models INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("ai_provider_sites", "model_prices_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("ai_tasks", "estimated_cost_rmb REAL NOT NULL DEFAULT 0")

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
		CREATE INDEX IF NOT EXISTS idx_qacc_created ON quark_accounts(created_at);
		CREATE INDEX IF NOT EXISTS idx_qrev_created ON quark_account_reviews(created_at);
		CREATE INDEX IF NOT EXISTS idx_qexp_created ON quark_exports(created_at);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_norm ON users (LOWER(TRIM(username)));
		CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_uniq ON users (TRIM(phone)) WHERE TRIM(phone) <> '';
		CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_uniq ON users (LOWER(TRIM(email))) WHERE LOWER(TRIM(email)) <> '';
		CREATE UNIQUE INDEX IF NOT EXISTS idx_qorgs_biz_name_norm ON quark_orgs (biz_line, LOWER(TRIM(name)));
		CREATE UNIQUE INDEX IF NOT EXISTS idx_qgroups_org_name_norm ON quark_groups (org_id, LOWER(TRIM(name)));
		CREATE UNIQUE INDEX IF NOT EXISTS idx_qacc_active_plat_url_uniq ON quark_accounts (platform, url_key) WHERE status <> 'REJECTED' AND url_key <> '';
		CREATE UNIQUE INDEX IF NOT EXISTS idx_books_name_author_uniq ON books (LOWER(TRIM(book_name)), LOWER(TRIM(author_name)));
	`)
	s.addColumnIfMissing("books", "audit_status TEXT NOT NULL DEFAULT 'approved'")
	_, _ = s.db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_books_org ON books(org_id);
		CREATE INDEX IF NOT EXISTS idx_books_pub ON books(published_to_meituan, audit_status);
		CREATE INDEX IF NOT EXISTS idx_books_src ON books(source_book_id);
	`)
	s.addColumnIfMissing("pull_logs", "channel TEXT NOT NULL DEFAULT '美团-小说业务'")
	s.addColumnIfMissing("pull_logs", "direction TEXT NOT NULL DEFAULT 'inbound'")
	s.addColumnIfMissing("pull_logs", "scope_type TEXT NOT NULL DEFAULT 'project'")
	s.addColumnIfMissing("pull_logs", "model_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("pull_logs", "task_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("tech_api_keys", "direction TEXT NOT NULL DEFAULT 'outbound'")
	s.addColumnIfMissing("tech_api_keys", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("tech_api_keys", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("quark_authorizations", "org_id INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("quark_batches", "org_id INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("quark_high_value", "assigned_org_id INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_high_value", "assigned_at INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quark_high_value", "account_level TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "storage_dir TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "files_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "file_count INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_skills", "total_size INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_skills", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("center_skills", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "trigger_desc TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "auto_invoke INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("center_skills", "linked_material_ids TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "builtin_tools_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "capabilities_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "required_tools_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "env_status TEXT NOT NULL DEFAULT 'none'")
	s.addColumnIfMissing("center_skills", "env_dir TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "env_log TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "env_updated_at INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_materials", "asset_code TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("center_materials", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "full_text TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "file_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "file_path TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "mime_type TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "file_size INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_materials", "file_sha256 TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("users", "dept_code TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("users", "project_scopes TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("users", "token_version INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("users", "must_change_pwd INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("users", "yuntu_enabled INTEGER NOT NULL DEFAULT -1")
	s.addColumnIfMissing("users", "ai_quota_micros INTEGER NOT NULL DEFAULT -1")
	s.addColumnIfMissing("quark_orgs", "project_scopes TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_enabled INTEGER NOT NULL DEFAULT 1")
	s.addColumnIfMissing("biz_project_registry", "ai_capabilities_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("biz_project_registry", "ai_config_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("biz_project_registry", "ai_remark TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_updated_by TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_updated_at INTEGER NOT NULL DEFAULT 0")
	_, _ = s.db.Exec(`
		UPDATE quark_orgs
		SET project_scopes = CASE WHEN biz_line IN ('', 'quark_supplier') THEN 'quark_account' ELSE biz_line END
		WHERE TRIM(project_scopes) = ''`)

	if err := s.ensureQuarkOrgsCompositeUnique(); err != nil {
		return err
	}
	s.migrateUserDeptsIfNeeded()
	s.addColumnIfMissing("quark_orgs", "ai_budget_micros INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quota_approval_requests", "yuntu_enabled INTEGER NOT NULL DEFAULT 0")
	s.migrateLegacyDedupAndDatesIfNeeded()
	s.migrateAiCenterScopesIfNeeded()
	if err := s.migrateJdSkuPoolDateUnique(); err != nil {
		return err
	}
	s.addColumnIfMissing("jd_sku_pool", "image_filter_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("jd_sku_pool", "multiview_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("jd_sku_pool", "collect_attempts INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("jd_sku_pool", "biz_type TEXT NOT NULL DEFAULT 'graphic'")
	_, _ = s.db.Exec(`UPDATE jd_sku_pool SET collect_attempts = 10 WHERE collect_status = 'failed' AND collect_attempts < 10`)
	if err := s.migrateJdSkuPoolBizTypeUnique(); err != nil {
		return err
	}

	return s.migrateQuarkDedupCount()
}

// migrateJdSkuPoolDateUnique 为存量 jd_sku_pool 回填所属日期，并将 SQLite 唯一键从 (org_id, sku_id) 平滑升级为 (org_id, assign_date, sku_id)
func (s *Store) migrateJdSkuPoolDateUnique() error {
	todayStr := time.Now().Format("2006-01-02")
	if s.isPostgres() {
		_, _ = s.db.Exec(
			`UPDATE jd_sku_pool SET assign_date = ? WHERE TRIM(assign_date) = ''`,
			todayStr,
		)
		_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_date ON jd_sku_pool(org_id, assign_date DESC, id ASC)`)
		return nil
	}

	_, _ = s.db.Exec(`
		UPDATE jd_sku_pool
		SET assign_date = CASE
			WHEN created_at > 0 THEN strftime('%Y-%m-%d', created_at / 1000, 'unixepoch', 'localtime')
			ELSE ?
		END
		WHERE TRIM(assign_date) = ''`, todayStr)

	var createSQL string
	err := s.db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'table' AND name = 'jd_sku_pool'`).Scan(&createSQL)
	if err != nil || createSQL == "" {
		return nil
	}
	if strings.Contains(createSQL, "UNIQUE(org_id, assign_date, sku_id)") ||
		strings.Contains(createSQL, "UNIQUE (org_id, assign_date, sku_id)") ||
		strings.Contains(createSQL, "UNIQUE(biz_type, org_id, assign_date, sku_id)") ||
		strings.Contains(createSQL, "UNIQUE (biz_type, org_id, assign_date, sku_id)") {
		_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_date ON jd_sku_pool(org_id, assign_date DESC, id ASC)`)
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
		CREATE TABLE jd_sku_pool_v2 (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			sku_id TEXT NOT NULL,
			sku_name TEXT NOT NULL DEFAULT '',
			cat_l1 TEXT NOT NULL DEFAULT '',
			cat_l2 TEXT NOT NULL DEFAULT '',
			cat_l3 TEXT NOT NULL DEFAULT '',
			max_count INTEGER NOT NULL DEFAULT 5,
			assign_date TEXT NOT NULL DEFAULT '',
			source_sheet TEXT NOT NULL DEFAULT '',
			collected_title TEXT NOT NULL DEFAULT '',
			product_url TEXT NOT NULL DEFAULT '',
			cover_url TEXT NOT NULL DEFAULT '',
			price REAL NOT NULL DEFAULT 0,
			brand TEXT NOT NULL DEFAULT '',
			shop_name TEXT NOT NULL DEFAULT '',
			main_images_json TEXT NOT NULL DEFAULT '[]',
			sku_images_json TEXT NOT NULL DEFAULT '[]',
			detail_images_json TEXT NOT NULL DEFAULT '[]',
			props_json TEXT NOT NULL DEFAULT '{}',
			sku_specs_json TEXT NOT NULL DEFAULT '{}',
			directions_json TEXT NOT NULL DEFAULT '[]',
			collect_status TEXT NOT NULL DEFAULT 'pending',
			collect_source TEXT NOT NULL DEFAULT '',
			collect_error TEXT NOT NULL DEFAULT '',
			collected_at INTEGER NOT NULL DEFAULT 0,
			org_id INTEGER NOT NULL DEFAULT 0,
			org_name TEXT NOT NULL DEFAULT '',
			creator_id INTEGER NOT NULL DEFAULT 0,
			creator_name TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			UNIQUE(org_id, assign_date, sku_id)
		)`); err != nil {
		return err
	}

	if _, err := tx.Exec(`
		INSERT INTO jd_sku_pool_v2 (
			id, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count, assign_date, source_sheet,
			collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json,
			collect_status, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		)
		SELECT
			id, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count,
			COALESCE(NULLIF(TRIM(assign_date), ''), ?), COALESCE(source_sheet, ''),
			collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json,
			collect_status, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		FROM jd_sku_pool`, todayStr); err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TABLE jd_sku_pool`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE jd_sku_pool_v2 RENAME TO jd_sku_pool`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_updated ON jd_sku_pool(org_id, updated_at DESC)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_date ON jd_sku_pool(org_id, assign_date DESC, id ASC)`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateJdSkuPoolBizTypeUnique 将 jd_sku_pool 唯一键升级为 (biz_type, org_id, assign_date, sku_id)，确保京东图文与京东视频 SKU 彻底物理隔离且同 SKU 可分别入池。
func (s *Store) migrateJdSkuPoolBizTypeUnique() error {
	if s.isPostgres() {
		_, _ = s.db.Exec(`UPDATE jd_sku_pool SET biz_type = 'graphic' WHERE TRIM(COALESCE(biz_type, '')) = ''`)
		_, _ = s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_jd_sku_pool_biz_org_date_sku ON jd_sku_pool(biz_type, org_id, assign_date, sku_id)`)
		_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_biz_org_date ON jd_sku_pool(biz_type, org_id, assign_date DESC, id ASC)`)
		return nil
	}

	_, _ = s.db.Exec(`UPDATE jd_sku_pool SET biz_type = 'graphic' WHERE TRIM(COALESCE(biz_type, '')) = ''`)

	var createSQL string
	err := s.db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'table' AND name = 'jd_sku_pool'`).Scan(&createSQL)
	if err != nil || createSQL == "" {
		return nil
	}
	if strings.Contains(createSQL, "UNIQUE(biz_type, org_id, assign_date, sku_id)") || strings.Contains(createSQL, "UNIQUE (biz_type, org_id, assign_date, sku_id)") {
		_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_biz_org_date ON jd_sku_pool(biz_type, org_id, assign_date DESC, id ASC)`)
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
		CREATE TABLE jd_sku_pool_v3 (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			biz_type TEXT NOT NULL DEFAULT 'graphic',
			sku_id TEXT NOT NULL,
			sku_name TEXT NOT NULL DEFAULT '',
			cat_l1 TEXT NOT NULL DEFAULT '',
			cat_l2 TEXT NOT NULL DEFAULT '',
			cat_l3 TEXT NOT NULL DEFAULT '',
			max_count INTEGER NOT NULL DEFAULT 5,
			assign_date TEXT NOT NULL DEFAULT '',
			source_sheet TEXT NOT NULL DEFAULT '',
			collected_title TEXT NOT NULL DEFAULT '',
			product_url TEXT NOT NULL DEFAULT '',
			cover_url TEXT NOT NULL DEFAULT '',
			price REAL NOT NULL DEFAULT 0,
			brand TEXT NOT NULL DEFAULT '',
			shop_name TEXT NOT NULL DEFAULT '',
			main_images_json TEXT NOT NULL DEFAULT '[]',
			sku_images_json TEXT NOT NULL DEFAULT '[]',
			detail_images_json TEXT NOT NULL DEFAULT '[]',
			props_json TEXT NOT NULL DEFAULT '{}',
			sku_specs_json TEXT NOT NULL DEFAULT '{}',
			directions_json TEXT NOT NULL DEFAULT '[]',
			image_filter_json TEXT NOT NULL DEFAULT '{}',
			multiview_json TEXT NOT NULL DEFAULT '{}',
			collect_status TEXT NOT NULL DEFAULT 'pending',
			collect_attempts INTEGER NOT NULL DEFAULT 0,
			collect_source TEXT NOT NULL DEFAULT '',
			collect_error TEXT NOT NULL DEFAULT '',
			collected_at INTEGER NOT NULL DEFAULT 0,
			org_id INTEGER NOT NULL DEFAULT 0,
			org_name TEXT NOT NULL DEFAULT '',
			creator_id INTEGER NOT NULL DEFAULT 0,
			creator_name TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			UNIQUE(biz_type, org_id, assign_date, sku_id)
		)`); err != nil {
		return err
	}

	if _, err := tx.Exec(`
		INSERT INTO jd_sku_pool_v3 (
			id, biz_type, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count, assign_date, source_sheet,
			collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json, image_filter_json, multiview_json,
			collect_status, collect_attempts, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		)
		SELECT
			id, COALESCE(NULLIF(TRIM(biz_type), ''), 'graphic'), sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count,
			assign_date, source_sheet, collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json, image_filter_json, multiview_json,
			collect_status, collect_attempts, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		FROM jd_sku_pool`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TABLE jd_sku_pool`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE jd_sku_pool_v3 RENAME TO jd_sku_pool`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_updated ON jd_sku_pool(biz_type, org_id, updated_at DESC)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_date ON jd_sku_pool(org_id, assign_date DESC, id ASC)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_biz_org_date ON jd_sku_pool(biz_type, org_id, assign_date DESC, id ASC)`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateLegacyDedupAndDatesIfNeeded 幂等统一存量 ID 查重键为小写，并标准化存量夸克授权时间字符串
func (s *Store) migrateLegacyDedupAndDatesIfNeeded() {
	if s.isPostgres() {
		_, _ = s.db.Exec(`
			DELETE FROM quark_dedup_keys a
			USING quark_dedup_keys b
			WHERE a.kind = 'ID' AND b.kind = 'ID'
			  AND a.platform = b.platform
			  AND LOWER(a.key_val) = LOWER(b.key_val)
			  AND a.key_val <> LOWER(a.key_val)`)
		_, _ = s.db.Exec(`UPDATE quark_dedup_keys SET key_val = LOWER(key_val) WHERE kind = 'ID' AND key_val <> LOWER(key_val)`)
	} else {
		_, _ = s.db.Exec(`UPDATE OR IGNORE quark_dedup_keys SET key_val = LOWER(key_val) WHERE kind = 'ID' AND key_val <> LOWER(key_val)`)
		_, _ = s.db.Exec(`DELETE FROM quark_dedup_keys WHERE kind = 'ID' AND key_val <> LOWER(key_val)`)
	}

	normalizeDateCols := func(table string) {
		querySQL := fmt.Sprintf(`
			SELECT id, submit_auth_at, linked_at FROM %s
			WHERE submit_auth_at LIKE '%%/%%' OR linked_at LIKE '%%/%%'
			   OR (submit_auth_at GLOB '[0-9][0-9][0-9][0-9][0-9]*' AND submit_auth_at NOT LIKE '%%-%%')
			   OR (linked_at GLOB '[0-9][0-9][0-9][0-9][0-9]*' AND linked_at NOT LIKE '%%-%%')
			LIMIT 2000`, table)
		if s.isPostgres() {
			querySQL = fmt.Sprintf(`
				SELECT id, submit_auth_at, linked_at FROM %s
				WHERE submit_auth_at LIKE '%%/%%' OR linked_at LIKE '%%/%%'
				   OR (submit_auth_at ~ '^[0-9]{5,}' AND submit_auth_at NOT LIKE '%%-%%')
				   OR (linked_at ~ '^[0-9]{5,}' AND linked_at NOT LIKE '%%-%%')
				LIMIT 2000`, table)
		}
		rows, err := s.db.Query(querySQL)
		if err != nil {
			return
		}
		type item struct {
			id             int64
			submit, linked string
		}
		var todo []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.id, &it.submit, &it.linked) == nil {
				todo = append(todo, it)
			}
		}
		rows.Close()
		for _, it := range todo {
			sNorm, ok1 := quarknorm.NormalizeBeijingDateTime(it.submit)
			lNorm, ok2 := quarknorm.NormalizeBeijingDateTime(it.linked)
			if !ok1 {
				sNorm = it.submit
			}
			if !ok2 {
				lNorm = it.linked
			}
			if sNorm != it.submit || lNorm != it.linked {
				_, _ = s.db.Exec(fmt.Sprintf(`UPDATE %s SET submit_auth_at = ?, linked_at = ? WHERE id = ?`, table), sNorm, lNorm, it.id)
			}
		}
	}
	normalizeDateCols("quark_authorizations")
	normalizeDateCols("quark_auth_library")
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

// ensureQuarkOrgsCompositeUnique 将旧版单列 name UNIQUE 升级为 UNIQUE(biz_line, name)，并保留现有机构 ID 与 project_scopes 不变
func (s *Store) ensureQuarkOrgsCompositeUnique() error {
	var createSQL string
	err := s.db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'table' AND name = 'quark_orgs'`).Scan(&createSQL)
	if err != nil || createSQL == "" {
		return nil
	}
	if strings.Contains(createSQL, "UNIQUE(biz_line, name)") || strings.Contains(createSQL, "UNIQUE (biz_line, name)") {
		return nil
	}
	hasScopes := false
	if cRows, cErr := s.db.Query(`PRAGMA table_info(quark_orgs)`); cErr == nil {
		for cRows.Next() {
			var cid int
			var colName, colType string
			var notNull int
			var dflt sql.NullString
			var pk int
			if cRows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk) == nil && colName == "project_scopes" {
				hasScopes = true
			}
		}
		cRows.Close()
	}
	scopesExpr := "''"
	if hasScopes {
		scopesExpr = "COALESCE(project_scopes, '')"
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
			project_scopes TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL,
			UNIQUE(biz_line, name)
		)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO quark_orgs_v2 (id, name, kind, biz_line, project_scopes, active, created_at)
		SELECT id, name, kind, COALESCE(NULLIF(biz_line, ''), 'quark_account'), ` + scopesExpr + `, active, created_at FROM quark_orgs`); err != nil {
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

func generateRandomPassword(length int) string {
	const charset = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			out[i] = charset[i%len(charset)]
			continue
		}
		out[i] = charset[n.Int64()]
	}
	return string(out)
}

func (s *Store) seedIfEmpty() error {
	now := time.Now().UnixMilli()

	// 已有超管或同名业务账号时，保留现有身份，不按用户名改变角色。
	var adminOrNameExists bool
	if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM users WHERE role = 'admin' OR username = '金卓')`).Scan(&adminOrNameExists); err != nil {
		return fmt.Errorf("检查初始管理员失败: %w", err)
	}
	if !adminOrNameExists {
		initPwd := strings.TrimSpace(os.Getenv("ADMIN_INIT_PASSWORD"))
		mustChange := 0
		if initPwd == "" {
			initPwd = generateRandomPassword(16)
			mustChange = 1
			credDir := filepath.Dir(s.dbPath)
			if s.dataDir != "" {
				credDir = filepath.Dir(s.dataDir)
			}
			if credDir == "" || credDir == "." {
				credDir = "./data"
			}
			_ = os.MkdirAll(credDir, 0o755)
			credPath := filepath.Join(credDir, "admin-init-password.txt")
			if wErr := os.WriteFile(credPath, []byte("初始超级管理员账号: 金卓\n初始随机密码: "+initPwd+"\n请首次登录后立即修改密码。\n"), 0o600); wErr != nil {
				log.Printf("[警告] 写入初始超级管理员密码文件失败 (%s): %v；请配置 ADMIN_INIT_PASSWORD 环境变量或检查数据目录写权限", credPath, wErr)
			} else {
				log.Printf("已初始化超级管理员「金卓」，随机初始密码已保存至: %s", credPath)
			}
		}
		salt := auth.GenerateSalt()
		pwd := auth.HashPassword(initPwd, salt)
		_, err := s.db.Exec(`
			INSERT INTO users (username, password, salt, nickname, email, phone, department, title, avatar_color, bio, role, biz_line, org_id, group_id, status, token_version, must_change_pwd, last_login_at, created_at)
			VALUES ('金卓', ?, ?, '金卓', '', '', '平台管理部', '平台总负责人', '#1677ff', '', 'admin', 'ALL', 0, 0, 1, 0, ?, ?, ?)`,
			pwd, salt, mustChange, now, now,
		)
		if err != nil {
			return err
		}
	}

	// 2. 初始化默认本方机构与准入规则行（仅当机构表为空时插入，避免覆盖线上已迁移机构）
	var orgCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_orgs`).Scan(&orgCount)
	if orgCount == 0 {
		_, _ = s.db.Exec(`INSERT INTO quark_orgs (id, name, kind, biz_line, project_scopes, active, created_at) VALUES (1, '贝壳', 'BEIKE', 'quark_account', 'quark_account', 1, ?) ON CONFLICT (id) DO NOTHING`, now)
	}
	_, _ = s.db.Exec(`INSERT INTO quark_settings (id, min_followers_douyin, min_followers_xiaohongshu, min_works) VALUES (1, 0, 0, 50) ON CONFLICT (id) DO NOTHING`)

	// 3. 初始化网关基础配置行（生产环境严禁自动填入公开文档示例密钥）
	isProd := strings.EqualFold(strings.TrimSpace(os.Getenv("BEIKE_ENV")), "production") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	var cfgCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM configs`).Scan(&cfgCount); err != nil {
		return err
	}
	if cfgCount == 0 {
		defSecret := "7231efeff1776f10663a8c7bf7a624e5"
		defStaticKey := "8HqMITUN"
		if isProd {
			defSecret = ""
			defStaticKey = ""
			log.Printf("[安全提示] 生产环境首次初始化美团接口配置，已留空示例密钥；请在上线后登录管理后台「API -> 平台接口」配置正式美团 AppSecret")
		}
		_, err := s.db.Exec(`
			INSERT INTO configs (id, supplier_name, protocol, host, app_secret, app_sever_auth_static_key, strict_sign_check, required_date_param)
			VALUES (1, '贝壳AGI', 'https', '', ?, ?, 1, '')
		`, defSecret, defStaticKey)
		if err != nil {
			return err
		}
	} else {
		_, _ = s.db.Exec(`UPDATE configs SET host = '' WHERE host IN ('gateway.beike-aigc.cn', 'novel-gateway.example.com')`)
		if !isProd {
			_, _ = s.db.Exec(`
				UPDATE configs
				SET app_secret = '7231efeff1776f10663a8c7bf7a624e5',
				    app_sever_auth_static_key = '8HqMITUN'
				WHERE id = 1 AND TRIM(app_secret) = '' AND TRIM(app_sever_auth_static_key) = ''`)
		}
	}

	// 4. 幂等初始化业务线与子项目元数据注册表（便于后期多部门扩展）
	defaultProjects := []struct {
		key, dept, deptLabel, projLabel, unit string
		sort                                  int
	}{
		{"quark_account", "ali", "阿里业务", "夸克引入", "个", 10},
		{"meituan_novel", "meituan", "美团业务", "美团小说", "本", 20},
		{"jd_graphic", "jd", "京东业务", "京东图文", "篇", 30},
		{"jd_video", "jd", "京东业务", "京东视频", "条", 40},
	}
	for _, p := range defaultProjects {
		_, _ = s.db.Exec(`
			INSERT INTO biz_project_registry (project_key, dept_code, dept_label, project_label, unit_label, databank_enabled, sort_order, enabled, created_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, 1, ?)
			ON CONFLICT (project_key) DO NOTHING`,
			p.key, p.dept, p.deptLabel, p.projLabel, p.unit, p.sort, now,
		)
	}
	s.ensureDefaultProjectAiCapabilities()
	s.ensurePlatformPullConfigs()
	return nil
}

// ==================== 用户与认证 ====================

func scanUser(scanner interface{ Scan(dest ...any) error }) (model.User, error) {
	var u model.User
	var mustChange int
	var rawYuntuEnabled int
	var rawQuotaMicros int64
	err := scanner.Scan(
		&u.ID, &u.Username, &u.Password, &u.Salt, &u.Nickname,
		&u.Email, &u.Phone, &u.Department, &u.Title, &u.AvatarColor,
		&u.Bio, &u.Role, &u.BizLine, &u.DeptCode, &u.ProjectScopes,
		&u.OrgID, &u.OrgName, &u.GroupID, &u.GroupName, &u.Status,
		&u.TokenVersion, &mustChange, &rawYuntuEnabled, &rawQuotaMicros, &u.LastLoginAt, &u.CreatedAt,
	)
	if err != nil {
		return u, err
	}
	u.MustChangePwd = mustChange == 1
	u.HydrateDeptAndScopes()
	u.HydrateQuotaFromRaw(rawYuntuEnabled, rawQuotaMicros)
	return u, nil
}

const userSelectFrom = `
	SELECT u.id, u.username, u.password, u.salt, u.nickname, u.email, u.phone, u.department, u.title, u.avatar_color,
	       u.bio, u.role, u.biz_line, u.dept_code, u.project_scopes,
	       u.org_id, COALESCE(o.name, ''), u.group_id, COALESCE(g.name, ''), u.status,
	       u.token_version, u.must_change_pwd, u.yuntu_enabled, u.ai_quota_micros, u.last_login_at, u.created_at
	FROM users u
	LEFT JOIN quark_orgs o ON o.id = u.org_id
	LEFT JOIN quark_groups g ON g.id = u.group_id`

func (s *Store) GetUserByUsername(username string) (*model.User, error) {
	row := s.db.QueryRow(userSelectFrom+` WHERE LOWER(TRIM(u.username)) = LOWER(TRIM(?))`, username)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByPhone(phone string) (*model.User, error) {
	cleanPhone := strings.TrimSpace(phone)
	if cleanPhone == "" {
		return nil, sql.ErrNoRows
	}
	row := s.db.QueryRow(userSelectFrom+` WHERE TRIM(u.phone) = TRIM(?)`, cleanPhone)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByEmail(email string) (*model.User, error) {
	cleanEmail := strings.TrimSpace(email)
	if cleanEmail == "" {
		return nil, sql.ErrNoRows
	}
	row := s.db.QueryRow(userSelectFrom+` WHERE LOWER(TRIM(u.email)) = LOWER(TRIM(?))`, cleanEmail)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByID(id int64) (*model.User, error) {
	if id <= 0 {
		return nil, sql.ErrNoRows
	}
	u, err := cacheLoadData(s, fmt.Sprintf("user:%d", id), 2*time.Minute, func() (*model.User, error) {
		row := s.db.QueryRow(userSelectFrom+` WHERE u.id = ?`, id)
		loaded, err := scanUser(row)
		if err != nil {
			return nil, err
		}
		return &loaded, nil
	})
	if err != nil {
		return nil, err
	}
	return cloneUserPtr(u), nil
}

func (s *Store) TouchUserLogin(id int64) {
	// 仅更新最后登录时间字段（直接走 raw.Exec，避免登录动作无谓清空全平台业务统计缓存；用户列表与账号自身登录时间由下次读取按需加载）
	_, _ = s.db.raw.Exec(rebindSQL(s.dialect, `UPDATE users SET last_login_at = ? WHERE id = ?`), time.Now().UnixMilli(), id)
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

// validateUserUniqueness 规范化并检查系统账号、绑定手机号与邮箱的全局唯一性（大小写与首尾空格不敏感）
func (s *Store) validateUserUniqueness(excludeID int64, u *model.User, checkUsername bool) error {
	u.Username = strings.TrimSpace(u.Username)
	u.Nickname = strings.TrimSpace(u.Nickname)
	u.Phone = strings.TrimSpace(u.Phone)
	u.Email = strings.TrimSpace(u.Email)

	if checkUsername {
		if len(u.Username) < 2 || len(u.Username) > 64 {
			return errors.New("登录账号长度需在 2~64 个字符之间")
		}
		for _, r := range u.Username {
			if r <= 32 || r == 127 {
				return errors.New("登录账号禁止包含空格或控制字符")
			}
		}
		var dupID int64
		if err := s.db.QueryRow(`SELECT id FROM users WHERE LOWER(TRIM(username)) = LOWER(?) AND id <> ? LIMIT 1`, u.Username, excludeID).Scan(&dupID); err == nil && dupID > 0 {
			return errors.New("该登录账号已存在（不区分大小写）")
		}
	}
	if u.Phone != "" {
		var dupID int64
		if err := s.db.QueryRow(`SELECT id FROM users WHERE TRIM(phone) = ? AND id <> ? LIMIT 1`, u.Phone, excludeID).Scan(&dupID); err == nil && dupID > 0 {
			return errors.New("该手机号已被其他账号绑定")
		}
	}
	if u.Email != "" {
		var dupID int64
		if err := s.db.QueryRow(`SELECT id FROM users WHERE LOWER(TRIM(email)) = LOWER(?) AND id <> ? LIMIT 1`, u.Email, excludeID).Scan(&dupID); err == nil && dupID > 0 {
			return errors.New("该邮箱已被其他账号绑定")
		}
	}
	return nil
}

func mapUserWriteErr(err error) error {
	if err == nil {
		return nil
	}
	if IsUniqueViolation(err) {
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "phone"):
			return errors.New("该手机号已被其他账号绑定")
		case strings.Contains(msg, "email"):
			return errors.New("该邮箱已被其他账号绑定")
		default:
			return errors.New("该登录账号已存在")
		}
	}
	return err
}

func (s *Store) CreateUser(u model.User, plainPassword string) (*model.User, error) {
	if err := s.validateUserUniqueness(0, &u, true); err != nil {
		return nil, err
	}
	salt := auth.GenerateSalt()
	hashed := auth.HashPassword(plainPassword, salt)
	now := time.Now().UnixMilli()
	if u.AvatarColor == "" {
		u.AvatarColor = "#1677ff"
	}
	if u.Role == "" {
		u.Role = "biz_uploader"
	}
	if u.IsExternalSupplier() {
		if u.OrgID <= 1 {
			return nil, errors.New("外部供应商账号必须绑定一个合作供应商机构")
		}
		if u.Role != "biz_lead" && u.Role != "biz_auditor" && u.Role != "biz_uploader" {
			u.Role = "biz_uploader"
		}
		if u.Department == "" || u.Department == "供应商协作部" {
			u.Department = "外部合作供应商"
		}
	}
	u.HydrateDeptAndScopes()
	yuntuEnabledVal := 0
	locked := model.OnlyQuarkProject(u.AllowedProjects)
	if locked && u.YuntuEnabled {
		return nil, model.ErrQuarkCreativeStudioLocked
	}
	quotaMicrosVal := int64(0)
	if u.HasExplicitYuntu {
		if u.YuntuEnabled {
			yuntuEnabledVal = 1
		}
		if u.AiQuotaMicros > 0 {
			quotaMicrosVal = u.AiQuotaMicros
		}
	} else if !u.IsExternalSupplier() {
		yuntuEnabledVal = boolToInt(!locked)
		quotaMicrosVal = u.DefaultInitialQuotaMicros()
	}
	id, err := s.db.InsertReturningID(`
		INSERT INTO users (username, password, salt, nickname, email, phone, department, title, avatar_color, bio, role, biz_line, dept_code, project_scopes, org_id, group_id, status, yuntu_enabled, ai_quota_micros, last_login_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
		u.Username, hashed, salt, u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Bio, u.Role, u.BizLine, u.DeptCode, u.ProjectScopes, u.OrgID, u.GroupID, u.Status, yuntuEnabledVal, quotaMicrosVal, now,
	)
	if err != nil {
		return nil, mapUserWriteErr(err)
	}
	return s.GetUserByID(id)
}

// UpdateUserYuntuQuota 单独更新账号的云图访问开关（特批白名单）与 AI 总额度（微积分）
func (s *Store) UpdateUserYuntuQuota(id int64, yuntuEnabled bool, quotaMicros int64) error {
	if id <= 0 {
		return errors.New("无效的用户 ID")
	}
	if quotaMicros < 0 {
		quotaMicros = 0
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := lockQuotaUser(tx, id)
	if err != nil {
		return err
	}
	if yuntuEnabled && model.OnlyQuarkProject(current.AllowedProjects) {
		return model.ErrQuarkCreativeStudioLocked
	}
	if err := updateQuotaInTx(tx, current, yuntuEnabled, quotaMicros); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateUserProfile(id int64, u model.User, allowDeptTitle bool) (*model.User, error) {
	if err := s.validateUserUniqueness(id, &u, false); err != nil {
		return nil, err
	}
	if allowDeptTitle {
		_, err := s.db.Exec(`
			UPDATE users SET nickname = ?, email = ?, phone = ?, department = ?, title = ?, avatar_color = ?, bio = ?
			WHERE id = ?`,
			u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Bio, id,
		)
		if err != nil {
			return nil, mapUserWriteErr(err)
		}
		return s.GetUserByID(id)
	}
	_, err := s.db.Exec(`
		UPDATE users SET nickname = ?, email = ?, phone = ?, avatar_color = ?, bio = ?
		WHERE id = ?`,
		u.Nickname, u.Email, u.Phone, u.AvatarColor, u.Bio, id,
	)
	if err != nil {
		return nil, mapUserWriteErr(err)
	}
	return s.GetUserByID(id)
}

func (s *Store) AdminUpdateUser(id int64, u model.User) (*model.User, error) {
	if err := s.validateUserUniqueness(id, &u, false); err != nil {
		return nil, err
	}
	if u.IsExternalSupplier() {
		if u.OrgID <= 1 {
			return nil, errors.New("外部供应商账号必须绑定一个合作供应商机构")
		}
		if u.Role != "biz_lead" && u.Role != "biz_auditor" && u.Role != "biz_uploader" {
			u.Role = "biz_uploader"
		}
		if u.Department == "" || u.Department == "供应商协作部" {
			u.Department = "外部合作供应商"
		}
	}
	u.HydrateDeptAndScopes()
	locked := model.OnlyQuarkProject(u.AllowedProjects)
	if locked && u.YuntuEnabled {
		return nil, model.ErrQuarkCreativeStudioLocked
	}
	_, err := s.db.Exec(`
		UPDATE users SET nickname = ?, email = ?, phone = ?, department = ?, title = ?, avatar_color = ?, role = ?, biz_line = ?, dept_code = ?, project_scopes = ?, org_id = ?, group_id = ?, status = ?,
		    yuntu_enabled = CASE WHEN ? = 1 THEN 0 ELSE yuntu_enabled END
		WHERE id = ?`,
		u.Nickname, u.Email, u.Phone, u.Department, u.Title, u.AvatarColor, u.Role, u.BizLine, u.DeptCode, u.ProjectScopes, u.OrgID, u.GroupID, u.Status, boolToInt(locked), id,
	)
	if err != nil {
		return nil, mapUserWriteErr(err)
	}
	return s.GetUserByID(id)
}

func (s *Store) UpgradeUserPasswordHash(id int64, plainPassword string) {
	hashed := auth.HashPassword(plainPassword, "")
	if auth.IsBcryptHash(hashed) {
		_, _ = s.db.Exec(`UPDATE users SET password = ?, salt = '' WHERE id = ?`, hashed, id)
	}
}

func (s *Store) BumpUserTokenVersion(id int64) {
	_, _ = s.db.Exec(`UPDATE users SET token_version = token_version + 1 WHERE id = ?`, id)
}

func (s *Store) UpdateUserPassword(id int64, newPlainPassword string) error {
	salt := auth.GenerateSalt()
	hashed := auth.HashPassword(newPlainPassword, salt)
	_, err := s.db.Exec(`UPDATE users SET password = ?, salt = ?, token_version = token_version + 1, must_change_pwd = 0 WHERE id = ?`, hashed, salt, id)
	return err
}

func (s *Store) ValidateGroupForOrg(groupID, orgID int64) (bool, error) {
	if groupID <= 0 {
		return true, nil
	}
	var gOrgID int64
	err := s.db.QueryRow(`SELECT org_id FROM quark_groups WHERE id = ?`, groupID).Scan(&gOrgID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return gOrgID == orgID, nil
}

func (s *Store) DeleteUser(id int64) error {
	s.userDeleteMu.Lock()
	defer s.userDeleteMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var role string
	if err := tx.QueryRow(`SELECT role FROM users WHERE id = ?`, id).Scan(&role); err != nil {
		return err
	}
	if role == "admin" {
		var adminCount int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
			return err
		}
		if adminCount <= 1 {
			return errors.New("平台管理部至少需保留一名管理员")
		}
		res, err := tx.Exec(`DELETE FROM users WHERE id = ? AND (SELECT COUNT(*) FROM users WHERE role = 'admin') > 1`, id)
		if err != nil {
			return err
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return errors.New("平台管理部至少需保留一名管理员")
		}
	} else {
		if _, err := tx.Exec(`DELETE FROM users WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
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
	cleanHost := sanitizeGatewayHost(c.Host)
	proto := strings.ToLower(strings.TrimSpace(c.Protocol))
	if proto != "http" {
		proto = "https"
	}
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`
		UPDATE configs SET supplier_name = ?, protocol = ?, host = ?, app_secret = ?, app_sever_auth_static_key = ?, strict_sign_check = ?, required_date_param = ?
		WHERE id = 1`,
		c.SupplierName, proto, cleanHost, c.AppSecret, c.AppSeverAuthStaticKey, strict, c.RequiredDateParam,
	)
	// 同步更新分业务拉取网关表里的美团小说配置
	_, _ = s.db.Exec(`
		UPDATE platform_pull_configs
		SET supplier_name = ?, protocol = ?, host = ?, app_secret = ?, app_sever_auth_static_key = ?, strict_sign_check = ?, required_date_param = ?, updated_at = ?
		WHERE biz_line = 'meituan_novel'`,
		c.SupplierName, proto, cleanHost, c.AppSecret, c.AppSeverAuthStaticKey, strict, c.RequiredDateParam, now,
	)
	// 同步更新技术中心密钥仓里的美团网关条目
	_, _ = s.db.Exec(`
		UPDATE tech_api_keys SET endpoint = ?, app_key = ?, app_secret = ?, updated_at = ?
		WHERE channel = '美团-小说业务'`,
		proto+"://"+cleanHost, c.AppSeverAuthStaticKey, c.AppSecret, now,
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
		&b.OrgID, &b.OrgName, &b.UploaderName,
		&b.SourceURL, &b.SourceBookID, &b.RecommendTitle,
		&b.TargetWordCount, &b.ContentStatus, &b.TxtFilePath,
		&b.ChapterCount,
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
	if b.ContentStatus == "" {
		b.ContentStatus = "complete"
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
		       b.source_url, b.source_book_id, b.recommend_title,
		       b.target_word_count, b.content_status, b.txt_file_path,
		       COALESCE(cc.cnt, 0) AS chapter_count
		FROM books b
		LEFT JOIN (SELECT book_id, COUNT(*) AS cnt FROM chapters GROUP BY book_id) cc ON cc.book_id = b.book_id
		WHERE %s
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
	return list, rows.Err()
}

func (s *Store) GetBook(bookID string) (*model.Book, error) {
	row := s.db.QueryRow(`
		SELECT b.book_id, b.book_name, b.author_name, b.cover_image_url, b.introduction,
		       b.cate1_name, b.cate2_name, b.cate3_name, b.word_count, b.keyword,
		       b.book_tag, b.book_status, b.rank, b.grade, b.is_short, b.is_paid,
		       b.price_type, b.price, b.last_chapter_update_time, b.published_to_meituan,
		       b.audit_status, b.org_id, b.org_name, b.uploader_name,
		       b.source_url, b.source_book_id, b.recommend_title,
		       b.target_word_count, b.content_status, b.txt_file_path,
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
	if b.ContentStatus == "" {
		if b.WordCount == 0 {
			b.ContentStatus = "empty"
		} else if b.TargetWordCount > 0 && float64(b.WordCount) < float64(b.TargetWordCount)*0.85 {
			b.ContentStatus = "partial_preview"
		} else {
			b.ContentStatus = "complete"
		}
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
			org_id, org_name, uploader_name,
			source_url, source_book_id, recommend_title, target_word_count, content_status, txt_file_path
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
			org_id = books.org_id,
			org_name = CASE WHEN books.org_name = '' THEN excluded.org_name ELSE books.org_name END,
			uploader_name = CASE WHEN books.uploader_name = '' THEN excluded.uploader_name ELSE books.uploader_name END,
			source_url = CASE WHEN excluded.source_url <> '' THEN excluded.source_url ELSE books.source_url END,
			source_book_id = CASE WHEN excluded.source_book_id <> '' THEN excluded.source_book_id ELSE books.source_book_id END,
			recommend_title = CASE WHEN excluded.recommend_title <> '' THEN excluded.recommend_title ELSE books.recommend_title END,
			target_word_count = CASE WHEN excluded.target_word_count > 0 THEN excluded.target_word_count ELSE books.target_word_count END,
			content_status = excluded.content_status,
			txt_file_path = CASE WHEN excluded.txt_file_path <> '' THEN excluded.txt_file_path ELSE books.txt_file_path END
	`,
		b.BookID, b.BookName, b.AuthorName, b.CoverImageURL, b.Introduction,
		b.Cate1Name, b.Cate2Name, b.Cate3Name, b.WordCount, b.Keyword,
		b.BookTag, b.BookStatus, b.Rank, b.Grade, boolToInt(b.IsShort), boolToInt(b.IsPaid),
		pt, pr, b.LastChapterUpdateTime, boolToInt(b.PublishedToMeituan), b.AuditStatus,
		b.OrgID, b.OrgName, b.UploaderName,
		b.SourceURL, b.SourceBookID, b.RecommendTitle, b.TargetWordCount, b.ContentStatus, b.TxtFilePath,
	)
	if err != nil {
		if IsUniqueViolation(err) {
			return errors.New("已存在同名同作者书籍，请勿重复创建")
		}
		return err
	}

	var volCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM volumes WHERE book_id = ?`, b.BookID).Scan(&volCount)
	if volCount == 0 {
		_ = s.SaveVolume(model.Volume{BookID: b.BookID, VolumeID: "-1", VolumeName: "正文", VolumeIndex: 1})
	}
	_, _ = s.SyncBookTxtFile(b.BookID)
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
	_, err := s.db.Exec(`UPDATE books SET audit_status = ?, published_to_meituan = CASE WHEN ? IN ('rejected', 'pending') THEN 0 ELSE published_to_meituan END WHERE book_id = ?`, status, status, bookID)
	return err
}

// DemoteBookToPending 当外部供应商或上传运营修改已上架/已审核书籍内容或定价时，强制下架并退回待审核
func (s *Store) DemoteBookToPending(bookID string) error {
	_, err := s.db.Exec(`UPDATE books SET published_to_meituan = 0, audit_status = 'pending' WHERE book_id = ?`, bookID)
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
	if err := tx.Commit(); err != nil {
		return err
	}
	novelops.RemoveBookTxt(s.NovelsDir(), bookID)
	return nil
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
	return list, rows.Err()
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
	var targetWords int64
	_ = s.db.QueryRow(`SELECT target_word_count FROM books WHERE book_id = ?`, bookID).Scan(&targetWords)

	wc := int64(0)
	if totalWords.Valid {
		wc = totalWords.Int64
	}
	status := "complete"
	if wc == 0 {
		status = "empty"
	} else if targetWords > 0 && float64(wc) < float64(targetWords)*0.85 {
		status = "partial_preview"
	}

	if totalWords.Valid && maxTime.Valid {
		_, _ = s.db.Exec(`UPDATE books SET word_count = ?, last_chapter_update_time = ?, content_status = ? WHERE book_id = ?`,
			wc, maxTime.Int64, status, bookID)
	} else {
		_, _ = s.db.Exec(`UPDATE books SET word_count = ?, content_status = ? WHERE book_id = ?`, wc, status, bookID)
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
	return list, rows.Err()
}

// GetFirstPaidChapterMap 轻量查询每本书首个收费章节元数据（不加载正文字段，防止大书库导出 OOM）
func (s *Store) GetFirstPaidChapterMap() (map[string][]model.Chapter, error) {
	rows, err := s.db.Query(`
		SELECT book_id, chapter_id, volume_id, chapter_name, chapter_index,
		       word_count, update_time, is_paid, price, free_view_rate
		FROM chapters WHERE is_paid = 1 ORDER BY book_id ASC, chapter_index ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]model.Chapter)
	for rows.Next() {
		var c model.Chapter
		var isPaid int
		var price, rate sql.NullInt64
		if err := rows.Scan(
			&c.BookID, &c.ChapterID, &c.VolumeID, &c.ChapterName, &c.ChapterIndex,
			&c.WordCount, &c.UpdateTime, &isPaid, &price, &rate,
		); err != nil {
			return nil, err
		}
		if _, exists := out[c.BookID]; exists {
			continue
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
		out[c.BookID] = []model.Chapter{c}
	}
	return out, nil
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
	_, _ = s.SyncBookTxtFile(c.BookID)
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
	_, _ = s.SyncBookTxtFile(bookID)
	return len(items), nil
}

// ReplaceBookChapters 用解析后的整本章节全量覆盖指定书籍的章节，并同步重算字数与标准 TXT 文件
func (s *Store) ReplaceBookChapters(bookID, volumeID string, items []novelops.ParsedChapter) (int, error) {
	if strings.TrimSpace(volumeID) == "" {
		volumeID = "-1"
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM chapters WHERE book_id = ?`, bookID); err != nil {
		return 0, err
	}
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
		chID := fmt.Sprintf("CH_%s_%03d", bookID, i)
		if _, err := stmt.Exec(bookID, chID, volumeID, strings.TrimSpace(item.ChapterName), i, words, now+int64(i), norm); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.recalcBookStats(bookID)
	_, _ = s.SyncBookTxtFile(bookID)
	return len(items), nil
}

// SyncBookTxtFile 将指定书籍（书头元信息+简介+全章节）同步落盘为起点/番茄标准 UTF-8 TXT 文件
func (s *Store) SyncBookTxtFile(bookID string) (string, error) {
	bk, err := s.GetBook(bookID)
	if err != nil || bk == nil {
		return "", err
	}
	vols, err := s.ListVolumes(bookID)
	if err != nil {
		return "", err
	}
	chs, err := s.ListChapters(bookID)
	if err != nil {
		return "", err
	}
	relPath, err := novelops.WriteBookTxt(s.NovelsDir(), *bk, vols, chs)
	if err != nil {
		return "", err
	}
	if relPath != "" && relPath != bk.TxtFilePath {
		_, _ = s.db.Exec(`UPDATE books SET txt_file_path = ? WHERE book_id = ?`, relPath, bookID)
	}
	return relPath, nil
}

// SyncAllBookTxtManifest 刷新 novels/manifest.json 书库索引
func (s *Store) SyncAllBookTxtManifest() error {
	books, err := s.ListBooks(false)
	if err != nil {
		return err
	}
	return novelops.WriteManifest(s.NovelsDir(), books)
}

// FindBookBySourceOrName 按源站 ID / 源站链接 / 书名查重并返回已有书籍
func (s *Store) FindBookBySourceOrName(sourceBookID, sourceURL, bookName string) (*model.Book, error) {
	var bookID string
	if sid := strings.TrimSpace(sourceBookID); sid != "" {
		if err := s.db.QueryRow(`SELECT book_id FROM books WHERE source_book_id = ? LIMIT 1`, sid).Scan(&bookID); err == nil && bookID != "" {
			return s.GetBook(bookID)
		}
	}
	if su := strings.TrimSpace(sourceURL); su != "" {
		if err := s.db.QueryRow(`SELECT book_id FROM books WHERE source_url = ? LIMIT 1`, su).Scan(&bookID); err == nil && bookID != "" {
			return s.GetBook(bookID)
		}
	}
	if bn := strings.TrimSpace(bookName); bn != "" {
		if err := s.db.QueryRow(`SELECT book_id FROM books WHERE book_name = ? LIMIT 1`, bn).Scan(&bookID); err == nil && bookID != "" {
			return s.GetBook(bookID)
		}
	}
	return nil, nil
}

func (s *Store) DeleteChapter(bookID, chapterID string) error {
	if _, err := s.db.Exec(`DELETE FROM chapters WHERE book_id = ? AND chapter_id = ?`, bookID, chapterID); err != nil {
		return err
	}
	s.recalcBookStats(bookID)
	_, _ = s.SyncBookTxtFile(bookID)
	return nil
}

// ApplyBookPricingNode 事务批量配置书籍的付费模式（免费 / 整本付费 / 分章付费）与付费节点起始章
func (s *Store) ApplyBookPricingNode(
	bookID string,
	isPaid bool,
	priceType int,
	bookPriceFen int,
	startPaidChapterOrder int,
	chapterPriceFen int,
	freeViewRate int,
) (freeCount int, paidCount int, effectiveStart int, err error) {
	bk, err := s.GetBook(bookID)
	if err != nil || bk == nil {
		return 0, 0, 0, fmt.Errorf("书籍不存在")
	}
	chs, err := s.ListChapters(bookID)
	if err != nil {
		return 0, 0, 0, err
	}

	if freeViewRate < 0 {
		freeViewRate = 0
	} else if freeViewRate > 100 {
		freeViewRate = 100
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, 0, err
	}
	defer tx.Rollback()

	if !isPaid {
		if _, err := tx.Exec(`UPDATE books SET is_paid = 0, price_type = NULL, price = NULL WHERE book_id = ?`, bookID); err != nil {
			return 0, 0, 0, err
		}
		if _, err := tx.Exec(`UPDATE chapters SET is_paid = 0, price = NULL, free_view_rate = NULL WHERE book_id = ?`, bookID); err != nil {
			return 0, 0, 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, 0, 0, err
		}
		return len(chs), 0, 0, nil
	}

	if priceType != 1 && priceType != 2 {
		return 0, 0, 0, fmt.Errorf("付费类型 priceType 必须为 1(分章) 或 2(整本)")
	}
	if priceType == 2 && bookPriceFen <= 0 {
		return 0, 0, 0, fmt.Errorf("整本购买模式下整本价格必须大于 0 分")
	}
	if priceType == 1 && chapterPriceFen <= 0 {
		return 0, 0, 0, fmt.Errorf("分章购买模式下单章价格必须大于 0 分")
	}

	var bPrice interface{}
	if priceType == 2 {
		bPrice = bookPriceFen
	}
	if _, err := tx.Exec(`UPDATE books SET is_paid = 1, price_type = ?, price = ? WHERE book_id = ?`, priceType, bPrice, bookID); err != nil {
		return 0, 0, 0, err
	}

	if len(chs) > 0 {
		effectiveStart = startPaidChapterOrder
		if effectiveStart <= 0 {
			effectiveStart = 1
		}
		if effectiveStart > len(chs) {
			effectiveStart = len(chs)
		}

		for idx, ch := range chs {
			order := idx + 1
			if order < effectiveStart {
				if _, err := tx.Exec(`UPDATE chapters SET is_paid = 0, price = NULL, free_view_rate = NULL WHERE book_id = ? AND chapter_id = ?`, bookID, ch.ChapterID); err != nil {
					return 0, 0, 0, err
				}
				freeCount++
			} else {
				var chPrice interface{}
				if priceType == 1 {
					chPrice = chapterPriceFen
				}
				if _, err := tx.Exec(`UPDATE chapters SET is_paid = 1, price = ?, free_view_rate = ? WHERE book_id = ? AND chapter_id = ?`, chPrice, freeViewRate, bookID, ch.ChapterID); err != nil {
					return 0, 0, 0, err
				}
				paidCount++
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, 0, err
	}
	return freeCount, paidCount, effectiveStart, nil
}

// ==================== 审计日志 ====================

func (s *Store) InsertPullLog(l model.PullLog) error {
	if l.CreatedAt == 0 {
		l.CreatedAt = time.Now().UnixMilli()
	}
	if l.Channel == "" {
		l.Channel = "美团-小说业务"
	}
	if l.Direction == "" {
		l.Direction = "inbound"
	}
	if l.ScopeType == "" {
		if strings.Contains(l.Channel, "通用") || strings.Contains(l.Channel, "模型") {
			l.ScopeType = "global"
		} else {
			l.ScopeType = "project"
		}
	}
	_, err := s.db.Exec(`
		INSERT INTO pull_logs (direction, scope_type, channel, endpoint, model_name, task_id, query, client_ip, sign_valid, status_code, message, duration_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.Direction, l.ScopeType, l.Channel, l.Endpoint, l.ModelName, l.TaskID, l.Query, l.ClientIP, boolToInt(l.SignValid), l.StatusCode, l.Message, l.DurationMs, l.CreatedAt,
	)
	return err
}

func (s *Store) ListPullLogs(limit int) ([]model.PullLog, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, direction, scope_type, channel, endpoint, model_name, task_id, query, client_ip, sign_valid, status_code, message, duration_ms, created_at
		FROM pull_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.PullLog, 0)
	for rows.Next() {
		var l model.PullLog
		var valid int
		if err := rows.Scan(&l.ID, &l.Direction, &l.ScopeType, &l.Channel, &l.Endpoint, &l.ModelName, &l.TaskID, &l.Query, &l.ClientIP, &valid, &l.StatusCode, &l.Message, &l.DurationMs, &l.CreatedAt); err != nil {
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
