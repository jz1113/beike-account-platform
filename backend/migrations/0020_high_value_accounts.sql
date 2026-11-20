-- 高价值账号管理专用数据库：支撑导入、下发、收回/改派以及夸克授权高价值自动校准。
CREATE TABLE IF NOT EXISTS high_value_import_batches(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  actor_id bigint NOT NULL REFERENCES users(id),
  source_type text NOT NULL CHECK(source_type IN('FILE','TEXT')),
  filename text NOT NULL DEFAULT '',
  total integer NOT NULL DEFAULT 0,
  created_count integer NOT NULL DEFAULT 0,
  updated_count integer NOT NULL DEFAULT 0,
  rejected integer NOT NULL DEFAULT 0,
  exceptions jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS hv_batches_id_desc ON high_value_import_batches(id DESC);

CREATE TABLE IF NOT EXISTS high_value_accounts(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  platform text NOT NULL CHECK(platform IN('抖音','小红书','B站')),
  nickname text NOT NULL DEFAULT '',
  homepage text NOT NULL DEFAULT '',
  url_key text NOT NULL DEFAULT '',
  external_id text NOT NULL DEFAULT '',
  assigned_org_id bigint REFERENCES organizations(id),
  assigned_by bigint REFERENCES users(id),
  assigned_at timestamptz,
  imported_by bigint NOT NULL REFERENCES users(id),
  import_batch_id bigint REFERENCES high_value_import_batches(id),
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS hv_platform_url_key ON high_value_accounts(platform, url_key) WHERE url_key<>'';
CREATE INDEX IF NOT EXISTS hv_assigned_org_idx ON high_value_accounts(assigned_org_id, id DESC);
CREATE INDEX IF NOT EXISTS hv_id_desc_idx ON high_value_accounts(id DESC);
CREATE INDEX IF NOT EXISTS hv_nickname_trgm ON high_value_accounts USING gin (nickname gin_trgm_ops);
CREATE INDEX IF NOT EXISTS hv_homepage_trgm ON high_value_accounts USING gin (homepage gin_trgm_ops);

CREATE TABLE IF NOT EXISTS high_value_events(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  account_id bigint NOT NULL REFERENCES high_value_accounts(id) ON DELETE CASCADE,
  actor_id bigint NOT NULL REFERENCES users(id),
  action text NOT NULL,
  from_org_id bigint REFERENCES organizations(id),
  to_org_id bigint REFERENCES organizations(id),
  note text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS hv_events_account_idx ON high_value_events(account_id, id DESC);

-- 行级安全：贝壳高级管理员可读可写全库；供应商仅可查询当前已下发给本机构的记录。
ALTER TABLE high_value_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE high_value_accounts FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='high_value_accounts' AND policyname='hv_org_scope') THEN
  CREATE POLICY hv_org_scope ON high_value_accounts
    USING(COALESCE(current_setting('app.global',true),'false')='true' OR assigned_org_id=NULLIF(current_setting('app.org',true),'')::bigint)
    WITH CHECK(COALESCE(current_setting('app.global',true),'false')='true');
END IF; END $$;

ALTER TABLE high_value_import_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE high_value_import_batches FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='high_value_import_batches' AND policyname='hv_admin_only') THEN
  CREATE POLICY hv_admin_only ON high_value_import_batches
    USING(COALESCE(current_setting('app.global',true),'false')='true')
    WITH CHECK(COALESCE(current_setting('app.global',true),'false')='true');
END IF; END $$;

ALTER TABLE high_value_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE high_value_events FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='high_value_events' AND policyname='hv_admin_only') THEN
  CREATE POLICY hv_admin_only ON high_value_events
    USING(COALESCE(current_setting('app.global',true),'false')='true')
    WITH CHECK(COALESCE(current_setting('app.global',true),'false')='true');
END IF; END $$;

GRANT SELECT,INSERT,UPDATE,DELETE ON high_value_accounts,high_value_import_batches,high_value_events TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE high_value_accounts_id_seq,high_value_import_batches_id_seq,high_value_events_id_seq TO beike_app;
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'beike_app_test') THEN
    GRANT SELECT,INSERT,UPDATE,DELETE ON high_value_accounts,high_value_import_batches,high_value_events TO beike_app_test;
    GRANT USAGE,SELECT ON SEQUENCE high_value_accounts_id_seq,high_value_import_batches_id_seq,high_value_events_id_seq TO beike_app_test;
  END IF;
END $$;
