package store

const postgresSchemaSQL = `
CREATE TABLE IF NOT EXISTS users (
	id BIGSERIAL PRIMARY KEY,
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
	dept_code TEXT NOT NULL DEFAULT '',
	project_scopes TEXT NOT NULL DEFAULT '',
	org_id BIGINT NOT NULL DEFAULT 0,
	group_id BIGINT NOT NULL DEFAULT 0,
	status BIGINT NOT NULL DEFAULT 1,
	token_version BIGINT NOT NULL DEFAULT 0,
	must_change_pwd BIGINT NOT NULL DEFAULT 0,
	yuntu_enabled BIGINT NOT NULL DEFAULT -1,
	ai_quota_micros BIGINT NOT NULL DEFAULT -1,
	last_login_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS configs (
	id BIGINT PRIMARY KEY CHECK (id = 1),
	supplier_name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	host TEXT NOT NULL,
	app_secret TEXT NOT NULL,
	app_sever_auth_static_key TEXT NOT NULL,
	strict_sign_check BIGINT NOT NULL DEFAULT 1,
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
	word_count BIGINT NOT NULL DEFAULT 0,
	keyword TEXT NOT NULL DEFAULT '',
	book_tag TEXT NOT NULL DEFAULT '',
	book_status BIGINT NOT NULL DEFAULT 1,
	rank BIGINT NOT NULL DEFAULT 1,
	grade TEXT NOT NULL DEFAULT 'A',
	is_short BIGINT NOT NULL DEFAULT 0,
	is_paid BIGINT NOT NULL DEFAULT 0,
	price_type BIGINT,
	price BIGINT,
	last_chapter_update_time BIGINT NOT NULL,
	published_to_meituan BIGINT NOT NULL DEFAULT 1,
	audit_status TEXT NOT NULL DEFAULT 'approved',
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	uploader_name TEXT NOT NULL DEFAULT '',
	source_url TEXT NOT NULL DEFAULT '',
	source_book_id TEXT NOT NULL DEFAULT '',
	recommend_title TEXT NOT NULL DEFAULT '',
	target_word_count BIGINT NOT NULL DEFAULT 0,
	content_status TEXT NOT NULL DEFAULT 'complete',
	txt_file_path TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_books_org ON books(org_id);
CREATE INDEX IF NOT EXISTS idx_books_pub ON books(published_to_meituan, audit_status);
CREATE INDEX IF NOT EXISTS idx_books_src ON books(source_book_id);

CREATE TABLE IF NOT EXISTS volumes (
	book_id TEXT NOT NULL,
	volume_id TEXT NOT NULL,
	volume_name TEXT NOT NULL,
	volume_index BIGINT NOT NULL,
	PRIMARY KEY (book_id, volume_id)
);

CREATE TABLE IF NOT EXISTS chapters (
	book_id TEXT NOT NULL,
	chapter_id TEXT NOT NULL,
	volume_id TEXT NOT NULL DEFAULT '-1',
	chapter_name TEXT NOT NULL,
	chapter_index BIGINT NOT NULL,
	word_count BIGINT NOT NULL DEFAULT 0,
	update_time BIGINT NOT NULL,
	is_paid BIGINT NOT NULL DEFAULT 0,
	price BIGINT,
	free_view_rate BIGINT,
	content TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (book_id, chapter_id)
);
CREATE INDEX IF NOT EXISTS idx_chapters_book_idx ON chapters(book_id, chapter_index);

CREATE TABLE IF NOT EXISTS pull_logs (
	id BIGSERIAL PRIMARY KEY,
	channel TEXT NOT NULL DEFAULT '美团-小说业务',
	endpoint TEXT NOT NULL,
	query TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	sign_valid BIGINT NOT NULL DEFAULT 1,
	status_code BIGINT NOT NULL DEFAULT 200,
	message TEXT NOT NULL DEFAULT '',
	duration_ms BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_orgs (
	id BIGSERIAL PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'SUPPLIER',
	biz_line TEXT NOT NULL DEFAULT 'quark_account',
	project_scopes TEXT NOT NULL DEFAULT '',
	active BIGINT NOT NULL DEFAULT 1,
	ai_budget_micros BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL,
	UNIQUE(biz_line, name)
);

CREATE TABLE IF NOT EXISTS quota_approval_requests (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	target_user_id BIGINT NOT NULL DEFAULT 0,
	target_user_name TEXT NOT NULL DEFAULT '',
	requester_id BIGINT NOT NULL DEFAULT 0,
	requester_name TEXT NOT NULL DEFAULT '',
	biz_line TEXT NOT NULL DEFAULT '',
	old_micros BIGINT NOT NULL DEFAULT 0,
	delta_micros BIGINT NOT NULL DEFAULT 0,
	new_micros BIGINT NOT NULL DEFAULT 0,
	reason TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	reviewer_id BIGINT NOT NULL DEFAULT 0,
	reviewer_name TEXT NOT NULL DEFAULT '',
	review_note TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0,
	reviewed_at BIGINT NOT NULL DEFAULT 0,
	yuntu_enabled BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_quota_approvals_status ON quota_approval_requests(status, id);

CREATE TABLE IF NOT EXISTS quark_groups (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL,
	name TEXT NOT NULL,
	created_at BIGINT NOT NULL,
	UNIQUE(org_id, name)
);

CREATE TABLE IF NOT EXISTS quark_settings (
	id BIGINT PRIMARY KEY CHECK (id = 1),
	min_followers_douyin BIGINT NOT NULL DEFAULT 0,
	min_followers_xiaohongshu BIGINT NOT NULL DEFAULT 0,
	min_followers_bilibili BIGINT NOT NULL DEFAULT 0,
	min_works BIGINT NOT NULL DEFAULT 50,
	reject_reasons_json TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS quark_import_templates (
	kind TEXT NOT NULL,
	version BIGINT NOT NULL,
	columns_json TEXT NOT NULL,
	workbook BYTEA,
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (kind, version)
);

CREATE TABLE IF NOT EXISTS quark_imports (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL DEFAULT 1,
	group_id BIGINT NOT NULL DEFAULT 0,
	actor_id BIGINT NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	filename TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'COMPLETED',
	total BIGINT NOT NULL DEFAULT 0,
	accepted BIGINT NOT NULL DEFAULT 0,
	rejected BIGINT NOT NULL DEFAULT 0,
	duplicates BIGINT NOT NULL DEFAULT 0,
	keys_added BIGINT NOT NULL DEFAULT 0,
	min_followers_douyin BIGINT NOT NULL DEFAULT 0,
	min_followers_xiaohongshu BIGINT NOT NULL DEFAULT 0,
	min_followers_bilibili BIGINT NOT NULL DEFAULT 0,
	min_works BIGINT NOT NULL DEFAULT 50,
	error TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	UNIQUE(org_id, kind, file_hash)
);

CREATE TABLE IF NOT EXISTS quark_source_rows (
	id BIGSERIAL PRIMARY KEY,
	batch_id BIGINT NOT NULL,
	org_id BIGINT NOT NULL DEFAULT 1,
	row_no BIGINT NOT NULL,
	raw_json TEXT NOT NULL DEFAULT '[]',
	platform TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL DEFAULT '',
	url_key TEXT NOT NULL DEFAULT '',
	followers BIGINT,
	works TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	reporter TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_qsrc_batch ON quark_source_rows(batch_id, row_no);
CREATE INDEX IF NOT EXISTS idx_qsrc_url ON quark_source_rows(url_key);
CREATE INDEX IF NOT EXISTS idx_qsrc_outcome_id ON quark_source_rows(outcome, id DESC);

CREATE TABLE IF NOT EXISTS quark_accounts (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL DEFAULT 1,
	group_id BIGINT NOT NULL DEFAULT 0,
	actor_id BIGINT NOT NULL DEFAULT 0,
	batch_id BIGINT NOT NULL DEFAULT 0,
	source_row_id BIGINT NOT NULL UNIQUE,
	platform TEXT NOT NULL,
	nickname TEXT NOT NULL,
	account_id TEXT NOT NULL,
	homepage TEXT NOT NULL,
	url_key TEXT NOT NULL,
	followers BIGINT,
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
	customer_manual BIGINT NOT NULL DEFAULT 0,
	customer_manual_at BIGINT NOT NULL DEFAULT 0,
	distributed_at BIGINT NOT NULL DEFAULT 0,
	imported_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qacc_org ON quark_accounts(org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_url ON quark_accounts(url_key);
CREATE INDEX IF NOT EXISTS idx_qacc_review ON quark_accounts(status, review_state);
CREATE INDEX IF NOT EXISTS idx_qacc_id_desc ON quark_accounts(id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_org_stat ON quark_accounts(org_id, review_state, customer_audit_status);
CREATE INDEX IF NOT EXISTS idx_qacc_status_rev_id ON quark_accounts(status, review_state, id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_cust_status_id ON quark_accounts(customer_audit_status, id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_platform_id ON quark_accounts(platform, id DESC);

CREATE TABLE IF NOT EXISTS quark_dedup_keys (
	platform TEXT NOT NULL,
	kind TEXT NOT NULL,
	key_val TEXT NOT NULL,
	source_row_id BIGINT NOT NULL,
	export_id BIGINT NOT NULL DEFAULT 0,
	confirmed BIGINT NOT NULL DEFAULT 1,
	PRIMARY KEY (platform, kind, key_val)
);
CREATE INDEX IF NOT EXISTS idx_qdedup_src ON quark_dedup_keys(source_row_id);

CREATE TABLE IF NOT EXISTS quark_account_reviews (
	id BIGSERIAL PRIMARY KEY,
	account_id BIGINT NOT NULL,
	org_id BIGINT NOT NULL,
	actor_id BIGINT NOT NULL,
	reviewer TEXT NOT NULL DEFAULT '',
	decision TEXT NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qrev_org_id ON quark_account_reviews(org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qrev_id_desc ON quark_account_reviews(id DESC);

CREATE TABLE IF NOT EXISTS quark_exports (
	id BIGSERIAL PRIMARY KEY,
	actor_id BIGINT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	request_key TEXT NOT NULL,
	auto_confirm BIGINT NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	accepted BIGINT NOT NULL DEFAULT 0,
	rejected BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	content BYTEA,
	created_at BIGINT NOT NULL,
	UNIQUE(actor_id, request_key)
);

CREATE TABLE IF NOT EXISTS quark_export_items (
	export_id BIGINT NOT NULL,
	account_id BIGINT NOT NULL UNIQUE,
	PRIMARY KEY (export_id, account_id)
);

CREATE TABLE IF NOT EXISTS quark_distribution_batches (
	id BIGSERIAL PRIMARY KEY,
	actor_id BIGINT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	filename TEXT NOT NULL DEFAULT '',
	total BIGINT NOT NULL DEFAULT 0,
	matched BIGINT NOT NULL DEFAULT 0,
	synced BIGINT NOT NULL DEFAULT 0,
	skipped_unexported BIGINT NOT NULL DEFAULT 0,
	approved BIGINT NOT NULL DEFAULT 0,
	rejected BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_distribution_requests (
	actor_id BIGINT NOT NULL,
	request_key TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	result_json TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (actor_id, request_key)
);

CREATE TABLE IF NOT EXISTS quark_customer_edits (
	id BIGSERIAL PRIMARY KEY,
	account_id BIGINT NOT NULL,
	org_id BIGINT NOT NULL,
	actor_id BIGINT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL,
	before_json TEXT NOT NULL,
	after_json TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_rating_calibration (
	url_key TEXT PRIMARY KEY,
	platform TEXT NOT NULL,
	homepage TEXT NOT NULL,
	nickname TEXT NOT NULL,
	level TEXT NOT NULL,
	audit_status TEXT NOT NULL,
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_authorizations (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL DEFAULT 1,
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
	account_level_manual BIGINT NOT NULL DEFAULT 0,
		audit_status TEXT NOT NULL DEFAULT 'approved',
	audit_note TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'SUPPLIER',
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_quark_auth_url ON quark_authorizations(platform, url_key);
CREATE INDEX IF NOT EXISTS idx_qauth_org_id ON quark_authorizations(org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qauth_id_desc ON quark_authorizations(id DESC);

CREATE TABLE IF NOT EXISTS quark_auth_library (
	id BIGSERIAL PRIMARY KEY,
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
	batch_id BIGINT NOT NULL DEFAULT 0,
	filename TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL,
	UNIQUE(platform, url_key)
);
CREATE INDEX IF NOT EXISTS idx_qlib_id_desc ON quark_auth_library(id DESC);

CREATE TABLE IF NOT EXISTS quark_auth_events (
	id BIGSERIAL PRIMARY KEY,
	authorization_id BIGINT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_high_value (
	id BIGSERIAL PRIMARY KEY,
	platform TEXT NOT NULL,
	nickname TEXT NOT NULL DEFAULT '',
	homepage TEXT NOT NULL,
	url_key TEXT NOT NULL,
	external_id TEXT NOT NULL DEFAULT '',
	account_level TEXT NOT NULL DEFAULT '',
	assigned_org_id BIGINT NOT NULL DEFAULT 0,
	assigned_supplier TEXT NOT NULL DEFAULT '',
	assigned_at BIGINT NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL,
	UNIQUE(platform, url_key)
);

CREATE TABLE IF NOT EXISTS quark_hv_events (
	id BIGSERIAL PRIMARY KEY,
	account_id BIGINT NOT NULL,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	from_org TEXT NOT NULL DEFAULT '',
	to_org TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_batches (
	id BIGSERIAL PRIMARY KEY,
	org_id BIGINT NOT NULL DEFAULT 1,
	kind TEXT NOT NULL,
	filename TEXT NOT NULL,
	supplier_name TEXT NOT NULL DEFAULT '',
	operator_name TEXT NOT NULL DEFAULT '',
	total BIGINT NOT NULL DEFAULT 0,
	matched BIGINT NOT NULL DEFAULT 0,
	created_count BIGINT NOT NULL DEFAULT 0,
	rejected BIGINT NOT NULL DEFAULT 0,
	sheet_issues BIGINT NOT NULL DEFAULT 0,
	exceptions_json TEXT NOT NULL DEFAULT '[]',
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS quark_public_pool (
	id BIGSERIAL PRIMARY KEY,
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
	assigned_org_id BIGINT NOT NULL DEFAULT 0,
	assigned_supplier TEXT NOT NULL DEFAULT '',
	assigned_at BIGINT NOT NULL DEFAULT 0,
	last_review_note TEXT NOT NULL DEFAULT '',
	offshelf_note TEXT NOT NULL DEFAULT '',
	offshelf_by TEXT NOT NULL DEFAULT '',
	offshelf_at BIGINT NOT NULL DEFAULT 0,
	source_batch_id BIGINT NOT NULL DEFAULT 0,
	source_filename TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL,
	UNIQUE(platform, url_key)
);
CREATE INDEX IF NOT EXISTS idx_qpp_status ON quark_public_pool(distribution_status, id DESC);
CREATE INDEX IF NOT EXISTS idx_qpp_org ON quark_public_pool(assigned_org_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qpp_ext ON quark_public_pool(platform, external_id);

CREATE TABLE IF NOT EXISTS quark_public_pool_requests (
	id BIGSERIAL PRIMARY KEY,
	item_id BIGINT NOT NULL,
	applicant_org_id BIGINT NOT NULL,
	applicant_org_name TEXT NOT NULL DEFAULT '',
	applicant_user_id BIGINT NOT NULL DEFAULT 0,
	applicant_user_name TEXT NOT NULL DEFAULT '',
	request_note TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'PENDING',
	review_note TEXT NOT NULL DEFAULT '',
	reviewer_id BIGINT NOT NULL DEFAULT 0,
	reviewer_name TEXT NOT NULL DEFAULT '',
	reviewed_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qppr_status ON quark_public_pool_requests(status, id DESC);
CREATE INDEX IF NOT EXISTS idx_qppr_org ON quark_public_pool_requests(applicant_org_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_qppr_pending_unique ON quark_public_pool_requests(item_id, applicant_org_id) WHERE status = 'PENDING';

CREATE TABLE IF NOT EXISTS quark_public_pool_events (
	id BIGSERIAL PRIMARY KEY,
	item_id BIGINT NOT NULL,
	actor_id BIGINT NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_qppe_item ON quark_public_pool_events(item_id, id DESC);

CREATE TABLE IF NOT EXISTS center_skills (
	id BIGSERIAL PRIMARY KEY,
	skill_code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '',
	biz_scope TEXT NOT NULL DEFAULT '通用',
	version TEXT NOT NULL DEFAULT 'v1.0.0',
	description TEXT NOT NULL DEFAULT '',
	trigger_desc TEXT NOT NULL DEFAULT '',
	auto_invoke BIGINT NOT NULL DEFAULT 1,
	prompt_content TEXT NOT NULL DEFAULT '',
	linked_material_ids TEXT NOT NULL DEFAULT '[]',
	builtin_tools_json TEXT NOT NULL DEFAULT '[]',
	capabilities_json TEXT NOT NULL DEFAULT '[]',
	required_tools_json TEXT NOT NULL DEFAULT '[]',
	env_status TEXT NOT NULL DEFAULT 'none',
	env_dir TEXT NOT NULL DEFAULT '',
	env_log TEXT NOT NULL DEFAULT '',
	env_updated_at BIGINT NOT NULL DEFAULT 0,
	storage_dir TEXT NOT NULL DEFAULT '',
	files_json TEXT NOT NULL DEFAULT '[]',
	file_count BIGINT NOT NULL DEFAULT 0,
	total_size BIGINT NOT NULL DEFAULT 0,
	enabled BIGINT NOT NULL DEFAULT 1,
	updated_by TEXT NOT NULL DEFAULT '金卓',
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS center_materials (
	id BIGSERIAL PRIMARY KEY,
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
	file_size BIGINT NOT NULL DEFAULT 0,
	file_sha256 TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '金卓',
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS tech_api_keys (
	id BIGSERIAL PRIMARY KEY,
	channel TEXT NOT NULL,
	name TEXT NOT NULL,
	endpoint TEXT NOT NULL DEFAULT '',
	app_key TEXT NOT NULL DEFAULT '',
	app_secret TEXT NOT NULL DEFAULT '',
	extra_config TEXT NOT NULL DEFAULT '',
	enabled BIGINT NOT NULL DEFAULT 1,
	remark TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS platform_pull_configs (
	biz_line TEXT PRIMARY KEY,
	enabled BIGINT NOT NULL DEFAULT 1,
	supplier_name TEXT NOT NULL DEFAULT '贝壳AGI',
	supplier_code TEXT NOT NULL DEFAULT '',
	protocol TEXT NOT NULL DEFAULT 'https',
	host TEXT NOT NULL DEFAULT '',
	auth_mode TEXT NOT NULL DEFAULT 'hmac_sha256',
	app_key TEXT NOT NULL DEFAULT '',
	app_secret TEXT NOT NULL DEFAULT '',
	app_sever_auth_static_key TEXT NOT NULL DEFAULT '',
	strict_sign_check BIGINT NOT NULL DEFAULT 1,
	required_date_param TEXT NOT NULL DEFAULT '',
	ip_whitelist TEXT NOT NULL DEFAULT '',
	rate_limit_qps BIGINT NOT NULL DEFAULT 50,
	contact_note TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS jd_contents (
	id BIGSERIAL PRIMARY KEY,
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
	media_count BIGINT NOT NULL DEFAULT 0,
	total_size BIGINT NOT NULL DEFAULT 0,
	duration_sec BIGINT NOT NULL DEFAULT 0,
	aspect_ratio TEXT NOT NULL DEFAULT '',
	uploader_id BIGINT NOT NULL DEFAULT 0,
	uploader_name TEXT NOT NULL DEFAULT '',
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	audit_status TEXT NOT NULL DEFAULT 'pending',
	audit_note TEXT NOT NULL DEFAULT '',
	auditor_name TEXT NOT NULL DEFAULT '',
	audited_at BIGINT NOT NULL DEFAULT 0,
	published_online BIGINT NOT NULL DEFAULT 0,
	online_content_id TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL,
	updated_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jd_biz_status ON jd_contents(biz_type, audit_status, id DESC);

ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS slot_index BIGINT NOT NULL DEFAULT 0;
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS direction_tag TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS quality_grade TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS cat_l1 TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS cat_l2 TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS cat_l3 TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS sku_pool_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE jd_contents ADD COLUMN IF NOT EXISTS assign_date TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS jd_sku_pool (
	id BIGSERIAL PRIMARY KEY,
	biz_type TEXT NOT NULL DEFAULT 'graphic',
	sku_id TEXT NOT NULL,
	sku_name TEXT NOT NULL DEFAULT '',
	cat_l1 TEXT NOT NULL DEFAULT '',
	cat_l2 TEXT NOT NULL DEFAULT '',
	cat_l3 TEXT NOT NULL DEFAULT '',
	max_count BIGINT NOT NULL DEFAULT 5,
	assign_date TEXT NOT NULL DEFAULT '',
	source_sheet TEXT NOT NULL DEFAULT '',
	collected_title TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	cover_url TEXT NOT NULL DEFAULT '',
	price DOUBLE PRECISION NOT NULL DEFAULT 0,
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
	collect_attempts BIGINT NOT NULL DEFAULT 0,
	collect_source TEXT NOT NULL DEFAULT '',
	collect_error TEXT NOT NULL DEFAULT '',
	collected_at BIGINT NOT NULL DEFAULT 0,
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	creator_id BIGINT NOT NULL DEFAULT 0,
	creator_name TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0,
	UNIQUE(biz_type, org_id, assign_date, sku_id)
);
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS biz_type TEXT NOT NULL DEFAULT 'graphic';
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS assign_date TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS source_sheet TEXT NOT NULL DEFAULT '';
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS image_filter_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS multiview_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE jd_sku_pool ADD COLUMN IF NOT EXISTS collect_attempts BIGINT NOT NULL DEFAULT 0;
ALTER TABLE jd_sku_pool DROP CONSTRAINT IF EXISTS jd_sku_pool_org_id_assign_date_sku_id_key;
ALTER TABLE jd_sku_pool DROP CONSTRAINT IF EXISTS jd_sku_pool_org_id_sku_id_key;
UPDATE jd_sku_pool SET biz_type = 'graphic' WHERE TRIM(COALESCE(biz_type, '')) = '';
UPDATE jd_sku_pool SET collect_attempts = 10 WHERE collect_status = 'failed' AND collect_attempts < 10;
CREATE UNIQUE INDEX IF NOT EXISTS idx_jd_sku_pool_biz_org_date_sku ON jd_sku_pool(biz_type, org_id, assign_date, sku_id);
CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_updated ON jd_sku_pool(biz_type, org_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_jd_sku_pool_org_date ON jd_sku_pool(biz_type, org_id, assign_date DESC, id ASC);

CREATE TABLE IF NOT EXISTS jd_video_jobs (
	id BIGSERIAL PRIMARY KEY,
	job_code TEXT NOT NULL UNIQUE,
	sku_pool_id BIGINT NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	org_id BIGINT NOT NULL DEFAULT 0,
	slot_index BIGINT NOT NULL DEFAULT 1,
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
	duration_sec BIGINT NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	voiceover_json TEXT NOT NULL DEFAULT '[]',
	overlay_badges_json TEXT NOT NULL DEFAULT '[]',
	timeline_prompt TEXT NOT NULL DEFAULT '',
	recipe_json TEXT NOT NULL DEFAULT '{}',
	content_id BIGINT NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	creator_id BIGINT NOT NULL DEFAULT 0,
	creator_name TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_video_jobs_sku_updated ON jd_video_jobs(sku_pool_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_jd_video_jobs_content ON jd_video_jobs(content_id);

CREATE TABLE IF NOT EXISTS jd_audit_feedback (
	id BIGSERIAL PRIMARY KEY,
	content_id BIGINT NOT NULL DEFAULT 0,
	sku_pool_id BIGINT NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	slot_index BIGINT NOT NULL DEFAULT 1,
	action_type TEXT NOT NULL DEFAULT 'reject',
	reasons_json TEXT NOT NULL DEFAULT '[]',
	custom_note TEXT NOT NULL DEFAULT '',
	scene_group_id TEXT NOT NULL DEFAULT '',
	affected_pose_uids_json TEXT NOT NULL DEFAULT '[]',
	asset_dispositions_json TEXT NOT NULL DEFAULT '[]',
	deleted_media_json TEXT NOT NULL DEFAULT '[]',
	auditor_name TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0
);
ALTER TABLE jd_audit_feedback ADD COLUMN IF NOT EXISTS deleted_media_json TEXT NOT NULL DEFAULT '[]';
CREATE INDEX IF NOT EXISTS idx_jd_audit_fb_sku ON jd_audit_feedback(sku_pool_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_jd_audit_fb_content ON jd_audit_feedback(content_id);

CREATE TABLE IF NOT EXISTS biz_operation_logs (
	id BIGSERIAL PRIMARY KEY,
	biz_line TEXT NOT NULL,
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	actor_id BIGINT NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	action_type TEXT NOT NULL,
	target_title TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_biz_oplogs_line_id ON biz_operation_logs(biz_line, id DESC);
CREATE INDEX IF NOT EXISTS idx_biz_oplogs_org_id ON biz_operation_logs(biz_line, org_id, id DESC);

CREATE TABLE IF NOT EXISTS biz_rule_configs (
	biz_line TEXT PRIMARY KEY,
	config_json TEXT NOT NULL DEFAULT '{}',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS biz_project_registry (
	project_key TEXT PRIMARY KEY,
	dept_code TEXT NOT NULL,
	dept_label TEXT NOT NULL,
	project_label TEXT NOT NULL,
	unit_label TEXT NOT NULL DEFAULT '条',
	databank_enabled BIGINT NOT NULL DEFAULT 1,
	sort_order BIGINT NOT NULL DEFAULT 100,
	enabled BIGINT NOT NULL DEFAULT 1,
	ai_enabled BIGINT NOT NULL DEFAULT 1,
	ai_capabilities_json TEXT NOT NULL DEFAULT '[]',
	ai_remark TEXT NOT NULL DEFAULT '',
	ai_updated_by TEXT NOT NULL DEFAULT '',
	ai_updated_at BIGINT NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS biz_import_templates (
	biz_line TEXT NOT NULL,
	kind TEXT NOT NULL,
	version BIGINT NOT NULL,
	columns_json TEXT NOT NULL,
	workbook BYTEA,
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL,
	PRIMARY KEY (biz_line, kind, version)
);

CREATE TABLE IF NOT EXISTS biz_databank_batches (
	id BIGSERIAL PRIMARY KEY,
	biz_line TEXT NOT NULL,
	databank_kind TEXT NOT NULL DEFAULT 'HISTORY',
	filename TEXT NOT NULL,
	file_hash TEXT NOT NULL,
	total BIGINT NOT NULL DEFAULT 0,
	accepted BIGINT NOT NULL DEFAULT 0,
	duplicates BIGINT NOT NULL DEFAULT 0,
	rejected BIGINT NOT NULL DEFAULT 0,
	keys_added BIGINT NOT NULL DEFAULT 0,
	actor_id BIGINT NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bdb_batches_biz ON biz_databank_batches(biz_line, databank_kind, id DESC);

CREATE TABLE IF NOT EXISTS biz_databank_items (
	id BIGSERIAL PRIMARY KEY,
	batch_id BIGINT NOT NULL DEFAULT 0,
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
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_kind ON biz_databank_items(biz_line, databank_kind, id DESC);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_code ON biz_databank_items(biz_line, primary_code);
CREATE INDEX IF NOT EXISTS idx_bdb_items_biz_title ON biz_databank_items(biz_line, title);

CREATE TABLE IF NOT EXISTS biz_databank_keys (
	biz_line TEXT NOT NULL,
	databank_kind TEXT NOT NULL DEFAULT 'HISTORY',
	key_kind TEXT NOT NULL,
	key_val TEXT NOT NULL,
	item_id BIGINT NOT NULL DEFAULT 0,
	PRIMARY KEY (biz_line, databank_kind, key_kind, key_val)
);
CREATE INDEX IF NOT EXISTS idx_bdb_keys_item ON biz_databank_keys(item_id);

CREATE OR REPLACE VIEW gov_orgs AS SELECT * FROM quark_orgs;
CREATE OR REPLACE VIEW gov_groups AS SELECT * FROM quark_groups;

CREATE TABLE IF NOT EXISTS ai_provider_sites (
	id BIGSERIAL PRIMARY KEY,
	name TEXT NOT NULL,
	base_url TEXT NOT NULL,
	api_key TEXT NOT NULL DEFAULT '',
	protocol_mode TEXT NOT NULL DEFAULT 'auto',
	region TEXT NOT NULL DEFAULT 'cn',
	supported_models_json TEXT NOT NULL DEFAULT '[]',
	model_mapping_json TEXT NOT NULL DEFAULT '{}',
	model_prices_json TEXT NOT NULL DEFAULT '{}',
	allow_any_model BIGINT NOT NULL DEFAULT 1,
	priority BIGINT NOT NULL DEFAULT 100,
	enabled BIGINT NOT NULL DEFAULT 1,
	source TEXT NOT NULL DEFAULT 'manual',
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '[]',
	group_name TEXT NOT NULL DEFAULT '',
	lock_models BIGINT NOT NULL DEFAULT 0,
	last_check_status TEXT NOT NULL DEFAULT '',
	last_check_msg TEXT NOT NULL DEFAULT '',
	last_check_at BIGINT NOT NULL DEFAULT 0,
	remark TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL DEFAULT 0
);
ALTER TABLE ai_provider_sites ADD COLUMN IF NOT EXISTS scope_type TEXT NOT NULL DEFAULT 'global';
ALTER TABLE ai_provider_sites ADD COLUMN IF NOT EXISTS project_keys TEXT NOT NULL DEFAULT '[]';
ALTER TABLE ai_provider_sites ADD COLUMN IF NOT EXISTS group_name TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_provider_sites ADD COLUMN IF NOT EXISTS lock_models BIGINT NOT NULL DEFAULT 0;
ALTER TABLE ai_provider_sites ADD COLUMN IF NOT EXISTS model_prices_json TEXT NOT NULL DEFAULT '{}';
CREATE INDEX IF NOT EXISTS idx_ai_sites_priority ON ai_provider_sites(enabled, priority DESC, id ASC);

CREATE TABLE IF NOT EXISTS ai_model_catalog (
	id BIGSERIAL PRIMARY KEY,
	model_id TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL,
	modality TEXT NOT NULL,
	vendor TEXT NOT NULL DEFAULT '',
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_keys TEXT NOT NULL DEFAULT '',
	fixed_resolution TEXT NOT NULL DEFAULT '',
	fixed_quality TEXT NOT NULL DEFAULT '',
	region_note TEXT NOT NULL DEFAULT '',
	pe_enabled BIGINT NOT NULL DEFAULT 1,
	aliases_json TEXT NOT NULL DEFAULT '[]',
	spec_json TEXT NOT NULL DEFAULT '{}',
	enabled BIGINT NOT NULL DEFAULT 1,
	sort_order BIGINT NOT NULL DEFAULT 100,
	updated_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_ai_models_mod ON ai_model_catalog(modality, sort_order ASC, id ASC);

CREATE TABLE IF NOT EXISTS ai_tasks (
	task_id TEXT PRIMARY KEY,
	modality TEXT NOT NULL,
	scope_type TEXT NOT NULL DEFAULT 'global',
	project_key TEXT NOT NULL DEFAULT '',
	model_id TEXT NOT NULL,
	wire_model TEXT NOT NULL DEFAULT '',
	site_id BIGINT NOT NULL DEFAULT 0,
	site_name TEXT NOT NULL DEFAULT '',
	site_base_url TEXT NOT NULL DEFAULT '',
	upstream_task_id TEXT NOT NULL DEFAULT '',
	submit_url TEXT NOT NULL DEFAULT '',
	poll_url TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'PENDING',
	progress TEXT NOT NULL DEFAULT '0%',
	pe_enabled BIGINT NOT NULL DEFAULT 1,
	pe_mode TEXT NOT NULL DEFAULT '',
	raw_prompt TEXT NOT NULL DEFAULT '',
	final_prompt TEXT NOT NULL DEFAULT '',
	request_json TEXT NOT NULL DEFAULT '{}',
	result_urls_json TEXT NOT NULL DEFAULT '[]',
	result_text TEXT NOT NULL DEFAULT '',
	raw_response_json TEXT NOT NULL DEFAULT '{}',
	error_msg TEXT NOT NULL DEFAULT '',
	duration_ms BIGINT NOT NULL DEFAULT 0,
	poll_count BIGINT NOT NULL DEFAULT 0,
	last_polled_at BIGINT NOT NULL DEFAULT 0,
	created_by TEXT NOT NULL DEFAULT '',
	owner_subject TEXT NOT NULL DEFAULT '',
	estimated_cost_rmb DOUBLE PRECISION NOT NULL DEFAULT 0,
	created_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);
ALTER TABLE ai_tasks ADD COLUMN IF NOT EXISTS owner_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_tasks ADD COLUMN IF NOT EXISTS estimated_cost_rmb DOUBLE PRECISION NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_ai_tasks_status_poll ON ai_tasks(status, last_polled_at);
CREATE INDEX IF NOT EXISTS idx_ai_tasks_created ON ai_tasks(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_tasks_upstream ON ai_tasks(upstream_task_id);

CREATE TABLE IF NOT EXISTS daily_report_configs (
	biz_line TEXT PRIMARY KEY,
	enabled BIGINT NOT NULL DEFAULT 0,
	channel_type TEXT NOT NULL DEFAULT 'wecom',
	webhook_url TEXT NOT NULL DEFAULT '',
	deadline TEXT NOT NULL DEFAULT '18:00',
	skip_weekend BIGINT NOT NULL DEFAULT 0,
	last_sent_date TEXT NOT NULL DEFAULT '',
	last_sent_at BIGINT NOT NULL DEFAULT 0,
	last_status TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS daily_report_auto_locks (
	biz_line TEXT NOT NULL,
	report_date TEXT NOT NULL,
	sent_at BIGINT NOT NULL,
	PRIMARY KEY (biz_line, report_date)
);

CREATE TABLE IF NOT EXISTS daily_report_sends (
	id BIGSERIAL PRIMARY KEY,
	biz_line TEXT NOT NULL,
	report_date TEXT NOT NULL,
	trigger_type TEXT NOT NULL DEFAULT 'auto',
	deadline TEXT NOT NULL DEFAULT '18:00',
	status TEXT NOT NULL DEFAULT 'ok',
	content_preview TEXT NOT NULL DEFAULT '',
	error_msg TEXT NOT NULL DEFAULT '',
	duration_ms BIGINT NOT NULL DEFAULT 0,
	actor_name TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_daily_report_sends_biz_id ON daily_report_sends(biz_line, id DESC);

-- B2B 批量工单：内部主管派发 → 创作空间领取 → 投递回填 → 质检闭环
CREATE TABLE IF NOT EXISTS biz_work_orders (
	id BIGSERIAL PRIMARY KEY,
	biz_line TEXT NOT NULL,
	org_id BIGINT NOT NULL DEFAULT 0,
	org_name TEXT NOT NULL DEFAULT '',
	assignee_user_id BIGINT NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	book_id TEXT NOT NULL DEFAULT '',
	book_title TEXT NOT NULL DEFAULT '',
	sku_id TEXT NOT NULL DEFAULT '',
	product_name TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	duration_sec BIGINT NOT NULL DEFAULT 0,
	aspect_ratio TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'open',
	delivered_record_id TEXT NOT NULL DEFAULT '',
	idempotency_key TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_biz_work_orders_scope ON biz_work_orders(biz_line, status, org_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_biz_work_orders_idem ON biz_work_orders(biz_line, idempotency_key) WHERE idempotency_key <> '';

-- 创作空间投递幂等回执缓存：(user_id, idempotency_key) 唯一
CREATE TABLE IF NOT EXISTS delivery_idempotency (
	user_id BIGINT NOT NULL,
	idempotency_key TEXT NOT NULL,
	target_project TEXT NOT NULL DEFAULT '',
	result_json TEXT NOT NULL DEFAULT '{}',
	created_at BIGINT NOT NULL DEFAULT 0,
	PRIMARY KEY (user_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS jd_visual_assets (
	id BIGSERIAL PRIMARY KEY,
	asset_uid TEXT NOT NULL UNIQUE,
	asset_kind TEXT NOT NULL,
	slot TEXT NOT NULL DEFAULT '',
	cat_l3 TEXT NOT NULL DEFAULT '',
	product_mode TEXT NOT NULL DEFAULT 'wearable',
	gender TEXT NOT NULL DEFAULT '',
	has_back_pose BIGINT NOT NULL DEFAULT 0,
	prompt_text TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}',
	file_path TEXT NOT NULL DEFAULT '',
	file_url TEXT NOT NULL DEFAULT '',
	source_batch TEXT NOT NULL DEFAULT '',
	enabled BIGINT NOT NULL DEFAULT 1,
	created_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_visual_assets_kind_cat ON jd_visual_assets(asset_kind, cat_l3, enabled);
CREATE INDEX IF NOT EXISTS idx_jd_visual_assets_slot_mode ON jd_visual_assets(slot, product_mode, enabled);

CREATE TABLE IF NOT EXISTS jd_visual_asset_usage_events (
	id BIGSERIAL PRIMARY KEY,
	content_id BIGINT NOT NULL DEFAULT 0,
	sku_pool_id BIGINT NOT NULL DEFAULT 0,
	sku_id TEXT NOT NULL DEFAULT '',
	slot_index BIGINT NOT NULL DEFAULT 0,
	asset_uid TEXT NOT NULL,
	asset_kind TEXT NOT NULL DEFAULT '',
	scene_group_id TEXT NOT NULL DEFAULT '',
	paired_scene_group_id TEXT NOT NULL DEFAULT '',
	created_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_asset ON jd_visual_asset_usage_events(asset_uid, created_at);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_group ON jd_visual_asset_usage_events(scene_group_id, created_at);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_content ON jd_visual_asset_usage_events(content_id);
CREATE INDEX IF NOT EXISTS idx_jd_va_usage_pair ON jd_visual_asset_usage_events(paired_scene_group_id, asset_uid);

CREATE TABLE IF NOT EXISTS cloud_gpu_nodes (
	node_id TEXT PRIMARY KEY,
	node_name TEXT NOT NULL DEFAULT '',
	gpu_name TEXT NOT NULL DEFAULT '',
	endpoint TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'idle',
	online BIGINT NOT NULL DEFAULT 1,
	vram_used_mib DOUBLE PRECISION NOT NULL DEFAULT 0,
	vram_total_mib DOUBLE PRECISION NOT NULL DEFAULT 0,
	peak_vram_mib DOUBLE PRECISION NOT NULL DEFAULT 0,
	gpu_util_pct DOUBLE PRECISION NOT NULL DEFAULT 0,
	temp_c DOUBLE PRECISION NOT NULL DEFAULT 0,
	power_w DOUBLE PRECISION NOT NULL DEFAULT 0,
	queued_jobs BIGINT NOT NULL DEFAULT 0,
	active_batch_json TEXT NOT NULL DEFAULT '{}',
	stats_json TEXT NOT NULL DEFAULT '{}',
	source_mode TEXT NOT NULL DEFAULT 'push_telemetry',
	heartbeat_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cloud_gpu_jobs (
	job_id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL DEFAULT '',
	job_type TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	stage TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'RUNNING',
	done_count BIGINT NOT NULL DEFAULT 0,
	total_count BIGINT NOT NULL DEFAULT 0,
	cached_count BIGINT NOT NULL DEFAULT 0,
	gpu_count BIGINT NOT NULL DEFAULT 0,
	failed_count BIGINT NOT NULL DEFAULT 0,
	concurrency BIGINT NOT NULL DEFAULT 0,
	rate_per_min DOUBLE PRECISION NOT NULL DEFAULT 0,
	eta_sec BIGINT NOT NULL DEFAULT 0,
	detail_json TEXT NOT NULL DEFAULT '{}',
	error_msg TEXT NOT NULL DEFAULT '',
	started_at BIGINT NOT NULL DEFAULT 0,
	finished_at BIGINT NOT NULL DEFAULT 0,
	updated_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_cloud_gpu_jobs_updated ON cloud_gpu_jobs(updated_at DESC);

CREATE TABLE IF NOT EXISTS cloud_gpu_logs (
	id BIGSERIAL PRIMARY KEY,
	job_id TEXT NOT NULL DEFAULT '',
	node_id TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'system',
	level TEXT NOT NULL DEFAULT 'INFO',
	stage TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_cloud_gpu_logs_job ON cloud_gpu_logs(job_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_qacc_created ON quark_accounts(created_at);
CREATE INDEX IF NOT EXISTS idx_qrev_created ON quark_account_reviews(created_at);
CREATE INDEX IF NOT EXISTS idx_qexp_created ON quark_exports(created_at);

-- 数据库内核级唯一性巩固约束（防应用层竞态/并发绕过产生重复脏数据）
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_norm ON users (LOWER(TRIM(username)));
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_uniq ON users (TRIM(phone)) WHERE TRIM(phone) <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_uniq ON users (LOWER(TRIM(email))) WHERE LOWER(TRIM(email)) <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_qorgs_biz_name_norm ON quark_orgs (biz_line, LOWER(TRIM(name)));
CREATE UNIQUE INDEX IF NOT EXISTS idx_qgroups_org_name_norm ON quark_groups (org_id, LOWER(TRIM(name)));
CREATE UNIQUE INDEX IF NOT EXISTS idx_qacc_active_plat_url_uniq ON quark_accounts (platform, url_key) WHERE status <> 'REJECTED' AND url_key <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_books_name_author_uniq ON books (LOWER(TRIM(book_name)), LOWER(TRIM(author_name)));
`

func (s *Store) migratePostgres() error {
	if _, err := s.db.Exec(postgresSchemaSQL + handoffTicketSchema); err != nil {
		return err
	}
	s.addColumnIfMissing("quark_orgs", "ai_budget_micros BIGINT NOT NULL DEFAULT 0")
	s.addColumnIfMissing("quota_approval_requests", "yuntu_enabled BIGINT NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_skills", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("center_skills", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "trigger_desc TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "auto_invoke BIGINT NOT NULL DEFAULT 1")
	s.addColumnIfMissing("center_skills", "linked_material_ids TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "builtin_tools_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "capabilities_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "required_tools_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("center_skills", "env_status TEXT NOT NULL DEFAULT 'none'")
	s.addColumnIfMissing("center_skills", "env_dir TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "env_log TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_skills", "env_updated_at BIGINT NOT NULL DEFAULT 0")
	s.addColumnIfMissing("center_materials", "asset_code TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("center_materials", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("center_materials", "full_text TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("pull_logs", "direction TEXT NOT NULL DEFAULT 'inbound'")
	s.addColumnIfMissing("pull_logs", "scope_type TEXT NOT NULL DEFAULT 'project'")
	s.addColumnIfMissing("pull_logs", "model_name TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("pull_logs", "task_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("tech_api_keys", "direction TEXT NOT NULL DEFAULT 'outbound'")
	s.addColumnIfMissing("tech_api_keys", "scope_type TEXT NOT NULL DEFAULT 'global'")
	s.addColumnIfMissing("tech_api_keys", "project_keys TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_databank_items", "online_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "source_url TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "source_book_id TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "recommend_title TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("books", "target_word_count BIGINT NOT NULL DEFAULT 0")
	s.addColumnIfMissing("books", "content_status TEXT NOT NULL DEFAULT 'complete'")
	s.addColumnIfMissing("books", "txt_file_path TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_enabled BIGINT NOT NULL DEFAULT 1")
	s.addColumnIfMissing("biz_project_registry", "ai_capabilities_json TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("biz_project_registry", "ai_config_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("biz_project_registry", "ai_remark TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_updated_by TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("biz_project_registry", "ai_updated_at BIGINT NOT NULL DEFAULT 0")
	s.addColumnIfMissing("users", "yuntu_enabled BIGINT NOT NULL DEFAULT -1")
	s.addColumnIfMissing("users", "ai_quota_micros BIGINT NOT NULL DEFAULT -1")
	s.addColumnIfMissing("quark_high_value", "account_level TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("quark_settings", "reject_reasons_json TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("ai_provider_sites", "model_prices_json TEXT NOT NULL DEFAULT '{}'")
	s.addColumnIfMissing("ai_tasks", "estimated_cost_rmb DOUBLE PRECISION NOT NULL DEFAULT 0")
	s.migrateUserDeptsIfNeeded()
	s.migrateLegacyDedupAndDatesIfNeeded()
	s.migrateAiCenterScopesIfNeeded()
	return nil
}

// syncPostgresSerials 将显式指定 id 插入或迁移后的自增序列推进至 MAX(id)，防止后续 INSERT 撞主键
func (s *Store) syncPostgresSerials() {
	tables := []string{
		"users", "pull_logs", "quark_orgs", "quark_groups", "quark_imports",
		"quark_source_rows", "quark_accounts", "quark_account_reviews", "quark_exports",
		"quark_distribution_batches", "quark_customer_edits", "quark_authorizations",
		"quark_auth_library", "quark_auth_events", "quark_high_value", "quark_hv_events",
		"quark_batches", "quark_public_pool", "quark_public_pool_requests", "quark_public_pool_events",
		"center_skills", "center_materials", "tech_api_keys",
		"jd_contents", "jd_sku_pool", "jd_video_jobs", "jd_audit_feedback", "biz_operation_logs", "biz_databank_batches", "biz_databank_items",
		"ai_provider_sites", "ai_model_catalog", "daily_report_sends", "biz_work_orders", "jd_visual_assets", "jd_visual_asset_usage_events", "cloud_gpu_logs", "quota_approval_requests",
	}
	for _, tbl := range tables {
		_, _ = s.db.Exec(`SELECT setval(pg_get_serial_sequence('` + tbl + `', 'id'), GREATEST((SELECT COALESCE(MAX(id), 1) FROM ` + tbl + `), 1), true)`)
	}
}
