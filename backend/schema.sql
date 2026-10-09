CREATE TABLE IF NOT EXISTS organizations(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,name text NOT NULL UNIQUE,kind text NOT NULL CHECK(kind IN('BEIKE','SUPPLIER')),active boolean NOT NULL DEFAULT true,created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS groups(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations(id),name text NOT NULL,UNIQUE(org_id,name),UNIQUE(id,org_id));
CREATE TABLE IF NOT EXISTS users(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations(id),group_id bigint,username text NOT NULL UNIQUE,nickname text NOT NULL,password_hash text NOT NULL,role text NOT NULL CHECK(role IN('SUPER_ADMIN','BEIKE_ADMIN','ORG_ADMIN','GROUP_ADMIN','OPERATOR','VIEWER')),can_import boolean NOT NULL DEFAULT false,active boolean NOT NULL DEFAULT true,created_at timestamptz NOT NULL DEFAULT now(),FOREIGN KEY(group_id,org_id) REFERENCES groups(id,org_id));
CREATE TABLE IF NOT EXISTS sessions(token_hash text PRIMARY KEY,user_id bigint NOT NULL REFERENCES users(id),csrf text NOT NULL,expires_at timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS login_attempts(key text PRIMARY KEY,failures integer NOT NULL,window_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS settings(id integer PRIMARY KEY CHECK(id=1),min_followers bigint NOT NULL DEFAULT 0 CHECK(min_followers>=0));
INSERT INTO settings(id) VALUES(1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS imports(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations(id),group_id bigint,actor_id bigint NOT NULL REFERENCES users(id),kind text NOT NULL CHECK(kind IN('HISTORY','SUPPLIER')),filename text NOT NULL,file_hash text NOT NULL,blob_path text NOT NULL,state text NOT NULL DEFAULT 'QUEUED' CHECK(state IN('QUEUED','RUNNING','COMPLETED','FAILED')),total bigint NOT NULL DEFAULT 0,accepted bigint NOT NULL DEFAULT 0,rejected bigint NOT NULL DEFAULT 0,duplicates bigint NOT NULL DEFAULT 0,keys_added bigint NOT NULL DEFAULT 0,min_followers bigint NOT NULL,error text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now(),finished_at timestamptz,UNIQUE(org_id,kind,file_hash),FOREIGN KEY(group_id,org_id) REFERENCES groups(id,org_id),UNIQUE(id,org_id));
CREATE TABLE IF NOT EXISTS source_rows(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,batch_id bigint NOT NULL,org_id bigint NOT NULL,row_no integer NOT NULL,raw jsonb NOT NULL,platform text NOT NULL DEFAULT '',nickname text NOT NULL DEFAULT '',account_id text NOT NULL DEFAULT '',homepage text NOT NULL DEFAULT '',url_key text NOT NULL DEFAULT '',followers bigint,outcome text NOT NULL CHECK(outcome IN('ACCEPTED','REJECTED','DUPLICATE')),reason text NOT NULL DEFAULT '',UNIQUE(batch_id,row_no),FOREIGN KEY(batch_id,org_id) REFERENCES imports(id,org_id),UNIQUE(id,org_id));
CREATE TABLE IF NOT EXISTS accounts(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations(id),group_id bigint,actor_id bigint NOT NULL REFERENCES users(id),source_row_id bigint NOT NULL UNIQUE,platform text NOT NULL,nickname text NOT NULL,account_id text NOT NULL,homepage text NOT NULL,url_key text NOT NULL,followers bigint,status text NOT NULL CHECK(status IN('READY','REJECTED','EXPORTED')),reason text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now(),FOREIGN KEY(source_row_id,org_id) REFERENCES source_rows(id,org_id),FOREIGN KEY(group_id,org_id) REFERENCES groups(id,org_id));
CREATE INDEX IF NOT EXISTS account_org_page ON accounts(org_id,id);
CREATE INDEX IF NOT EXISTS account_id_lookup ON accounts(org_id,platform,account_id);
CREATE INDEX IF NOT EXISTS account_url_lookup ON accounts(org_id,platform,url_key);
CREATE TABLE IF NOT EXISTS exports(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,actor_id bigint NOT NULL REFERENCES users(id),request_key text NOT NULL,auto_confirm boolean NOT NULL,accepted bigint NOT NULL DEFAULT 0,rejected bigint NOT NULL DEFAULT 0,content bytea,created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(actor_id,request_key));
CREATE TABLE IF NOT EXISTS dedup_keys(platform text NOT NULL,kind text NOT NULL CHECK(kind IN('ID','URL')),key text NOT NULL,source_row_id bigint NOT NULL REFERENCES source_rows(id),export_id bigint REFERENCES exports(id),confirmed boolean NOT NULL DEFAULT true,PRIMARY KEY(platform,kind,key));
CREATE TABLE IF NOT EXISTS export_items(export_id bigint NOT NULL REFERENCES exports(id),account_id bigint NOT NULL UNIQUE REFERENCES accounts(id),PRIMARY KEY(export_id,account_id));
CREATE TABLE IF NOT EXISTS audit_logs(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,org_id bigint NOT NULL REFERENCES organizations(id),actor_id bigint NOT NULL REFERENCES users(id),action text NOT NULL,detail jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS source_batch_page ON source_rows(batch_id,id);
CREATE OR REPLACE FUNCTION scoped_org(wanted bigint) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT COALESCE(current_setting('app.global',true),'false')='true' OR wanted=NULLIF(current_setting('app.org',true),'')::bigint $$;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['imports','source_rows','accounts','audit_logs'] LOOP
EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename=t AND policyname='org_scope') THEN EXECUTE format('CREATE POLICY org_scope ON %I USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id))',t);END IF;
END LOOP; END $$;
GRANT SELECT,INSERT,UPDATE ON ALL TABLES IN SCHEMA public TO beike_app;
GRANT DELETE ON sessions,organizations,groups,source_rows,dedup_keys TO beike_app;
GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO beike_app;

CREATE INDEX IF NOT EXISTS account_global_id_lookup ON accounts(platform,account_id) WHERE status<>'REJECTED';
CREATE INDEX IF NOT EXISTS account_global_url_lookup ON accounts(platform,url_key) WHERE status<>'REJECTED';

-- Retire legacy roles without promoting their privileges.
DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE role IN ('BEIKE_ADMIN','GROUP_ADMIN','VIEWER'));
UPDATE users SET role='OPERATOR' WHERE role IN ('BEIKE_ADMIN','GROUP_ADMIN','VIEWER');
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK(role IN ('SUPER_ADMIN','ORG_ADMIN','OPERATOR'));

CREATE INDEX IF NOT EXISTS dedup_source_row_lookup ON dedup_keys(source_row_id);

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS review_state text NOT NULL DEFAULT 'PENDING' CHECK(review_state IN('PENDING','APPROVED','REJECTED'));
CREATE INDEX IF NOT EXISTS account_review_queue ON accounts(review_state,id) WHERE status='READY';
CREATE TABLE IF NOT EXISTS account_reviews(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,account_id bigint NOT NULL REFERENCES accounts(id),org_id bigint NOT NULL REFERENCES organizations(id),actor_id bigint NOT NULL REFERENCES users(id),decision text NOT NULL CHECK(decision IN('APPROVED','REJECTED')),note text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now());
ALTER TABLE account_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_reviews FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='account_reviews' AND policyname='org_scope') THEN CREATE POLICY org_scope ON account_reviews USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id)); END IF; END $$;
GRANT SELECT,INSERT ON account_reviews TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE account_reviews_id_seq TO beike_app;

CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS source_nickname_trgm ON source_rows USING gin (nickname gin_trgm_ops);
CREATE INDEX IF NOT EXISTS source_account_id_trgm ON source_rows USING gin (account_id gin_trgm_ops);
CREATE INDEX IF NOT EXISTS source_homepage_trgm ON source_rows USING gin (homepage gin_trgm_ops);
CREATE INDEX IF NOT EXISTS account_nickname_trgm ON accounts USING gin (nickname gin_trgm_ops);
CREATE INDEX IF NOT EXISTS account_account_id_trgm ON accounts USING gin (account_id gin_trgm_ops);
CREATE INDEX IF NOT EXISTS account_homepage_trgm ON accounts USING gin (homepage gin_trgm_ops);
ALTER TABLE source_rows ADD COLUMN IF NOT EXISTS category text NOT NULL DEFAULT '';
ALTER TABLE source_rows ADD COLUMN IF NOT EXISTS reporter text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS category text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS reporter text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS account_reporter_trgm ON accounts USING gin (reporter gin_trgm_ops);
CREATE INDEX IF NOT EXISTS account_category_trgm ON accounts USING gin (category gin_trgm_ops);
CREATE INDEX IF NOT EXISTS source_platform_outcome ON source_rows(platform, outcome);

ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_level text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_audit_status text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS distribute_time timestamptz;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_reject_reason text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_note text NOT NULL DEFAULT '';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS distributed_at timestamptz;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS distribution_batch_id bigint;
CREATE INDEX IF NOT EXISTS account_distribution_batch ON accounts(distribution_batch_id);
CREATE INDEX IF NOT EXISTS account_distribute_time ON accounts(distribute_time);
CREATE INDEX IF NOT EXISTS account_customer_audit_status ON accounts(customer_audit_status);

CREATE TABLE IF NOT EXISTS distribution_batches(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,actor_id bigint NOT NULL REFERENCES users(id),filename text NOT NULL DEFAULT '',total bigint NOT NULL DEFAULT 0,matched bigint NOT NULL DEFAULT 0,synced bigint NOT NULL DEFAULT 0,approved bigint NOT NULL DEFAULT 0,rejected bigint NOT NULL DEFAULT 0,created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS distribution_items(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,batch_id bigint NOT NULL REFERENCES distribution_batches(id),account_id bigint REFERENCES accounts(id),row_no integer NOT NULL,matched boolean NOT NULL DEFAULT false,snapshot jsonb NOT NULL,UNIQUE(batch_id,row_no));
CREATE INDEX IF NOT EXISTS distribution_items_batch ON distribution_items(batch_id);
GRANT SELECT,INSERT,UPDATE ON distribution_batches,distribution_items TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE distribution_batches_id_seq,distribution_items_id_seq TO beike_app;

ALTER TABLE settings ADD COLUMN IF NOT EXISTS min_followers_douyin bigint NOT NULL DEFAULT 0 CHECK(min_followers_douyin>=0);
ALTER TABLE settings ADD COLUMN IF NOT EXISTS min_followers_xiaohongshu bigint NOT NULL DEFAULT 0 CHECK(min_followers_xiaohongshu>=0);
ALTER TABLE settings ADD COLUMN IF NOT EXISTS min_works bigint NOT NULL DEFAULT 50 CHECK(min_works>=0);
ALTER TABLE imports ADD COLUMN IF NOT EXISTS min_followers_douyin bigint NOT NULL DEFAULT 0;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS min_followers_xiaohongshu bigint NOT NULL DEFAULT 0;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS min_works bigint NOT NULL DEFAULT 50;

-- 客户评级人工修正：标记、修改历史、匹配索引。
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_manual boolean NOT NULL DEFAULT false;
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_manual_by bigint REFERENCES users(id);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS customer_manual_at timestamptz;
CREATE TABLE IF NOT EXISTS account_customer_edits(id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,account_id bigint NOT NULL REFERENCES accounts(id),org_id bigint NOT NULL REFERENCES organizations(id),actor_id bigint NOT NULL REFERENCES users(id),source text NOT NULL CHECK(source IN('MANUAL','SHEET_OVERRIDE')),before jsonb NOT NULL,after jsonb NOT NULL,reason text NOT NULL DEFAULT '',created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS account_customer_edits_account ON account_customer_edits(account_id,id DESC);
ALTER TABLE account_customer_edits ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_customer_edits FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='account_customer_edits' AND policyname='org_scope') THEN CREATE POLICY org_scope ON account_customer_edits USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id)); END IF; END $$;
GRANT SELECT,INSERT ON account_customer_edits TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE account_customer_edits_id_seq TO beike_app;

-- 分发匹配按键集合查询所需索引（昵称使用 hash，避免超长昵称超出 btree 条目上限）。
CREATE INDEX IF NOT EXISTS account_url_key_lookup ON accounts(url_key);
CREATE INDEX IF NOT EXISTS account_platform_lower_id ON accounts(platform,lower(account_id));
CREATE INDEX IF NOT EXISTS account_nickname_hash ON accounts USING hash(nickname);
CREATE INDEX IF NOT EXISTS source_url_key_lookup ON source_rows(url_key);
CREATE INDEX IF NOT EXISTS source_platform_lower_id ON source_rows(platform,lower(account_id));
CREATE INDEX IF NOT EXISTS source_nickname_hash ON source_rows USING hash(nickname);
