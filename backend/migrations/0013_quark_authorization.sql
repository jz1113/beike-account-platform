-- 夸克授权是独立链路，不改动现有提报账号、审核和客户评级。
CREATE TABLE IF NOT EXISTS quark_authorizations(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  org_id bigint NOT NULL REFERENCES organizations(id),
  actor_id bigint NOT NULL REFERENCES users(id),
  nature text NOT NULL DEFAULT '' CHECK(nature IN('','普通账号','高价值账号')),
  reporter text NOT NULL DEFAULT '',
  quark_nickname text NOT NULL DEFAULT '',
  quark_id text NOT NULL DEFAULT '',
  domain text NOT NULL DEFAULT '',
  platform text NOT NULL CHECK(platform IN('抖音','小红书')),
  external_nickname text NOT NULL DEFAULT '',
  external_id text NOT NULL DEFAULT '',
  homepage text NOT NULL DEFAULT '',
  url_key text NOT NULL DEFAULT '',
  supplier_level text NOT NULL DEFAULT '',
  supplier_submit_text text NOT NULL DEFAULT '',
  submit_auth_at timestamptz,
  linked_at timestamptz,
  auth_douyin text NOT NULL DEFAULT '',
  auth_xiaohongshu text NOT NULL DEFAULT '',
  auth_dianping text NOT NULL DEFAULT '',
  auth_ctrip text NOT NULL DEFAULT '',
  customer_level text NOT NULL DEFAULT '',
  screenshot_key text NOT NULL DEFAULT '',
  source text NOT NULL CHECK(source IN('SUPPLIER','CUSTOMER')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
-- 同一主页可以同时有普通和高价值两条。空性质只留给客户表单独建档，同一主页只留一条。
CREATE UNIQUE INDEX IF NOT EXISTS quark_nature_url ON quark_authorizations(nature, platform, url_key) WHERE url_key<>'';
CREATE UNIQUE INDEX IF NOT EXISTS quark_nature_external ON quark_authorizations(nature, platform, external_id) WHERE external_id<>'';
CREATE UNIQUE INDEX IF NOT EXISTS quark_id_unique ON quark_authorizations(quark_id) WHERE quark_id<>'';
CREATE INDEX IF NOT EXISTS quark_auth_url ON quark_authorizations(platform, url_key);
CREATE INDEX IF NOT EXISTS quark_auth_org_page ON quark_authorizations(org_id, id DESC);
CREATE INDEX IF NOT EXISTS quark_auth_level ON quark_authorizations(customer_level);

CREATE TABLE IF NOT EXISTS quark_auth_events(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  authorization_id bigint REFERENCES quark_authorizations(id),
  org_id bigint NOT NULL REFERENCES organizations(id),
  actor_id bigint NOT NULL REFERENCES users(id),
  action text NOT NULL,
  before jsonb NOT NULL DEFAULT '{}'::jsonb,
  after jsonb NOT NULL DEFAULT '{}'::jsonb,
  batch_id bigint,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS quark_auth_events_auth ON quark_auth_events(authorization_id, id DESC);

CREATE TABLE IF NOT EXISTS quark_batches(
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  org_id bigint NOT NULL REFERENCES organizations(id),
  actor_id bigint NOT NULL REFERENCES users(id),
  kind text NOT NULL CHECK(kind IN('SUPPLIER','CUSTOMER')),
  filename text NOT NULL DEFAULT '',
  total integer NOT NULL DEFAULT 0,
  matched integer NOT NULL DEFAULT 0,
  created_count integer NOT NULL DEFAULT 0,
  rejected integer NOT NULL DEFAULT 0,
  exceptions jsonb NOT NULL DEFAULT '[]'::jsonb,
  truncated boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS quark_batches_org ON quark_batches(org_id, id DESC);

-- 未挂接的客户表记录（性质为空）对导入事务可见，列表接口再对供应商隐藏。
ALTER TABLE quark_authorizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_authorizations FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='quark_authorizations' AND policyname='org_scope') THEN
  CREATE POLICY org_scope ON quark_authorizations USING(scoped_org(org_id) OR nature='') WITH CHECK(scoped_org(org_id));
END IF; END $$;
ALTER TABLE quark_auth_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_auth_events FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='quark_auth_events' AND policyname='org_scope') THEN
  CREATE POLICY org_scope ON quark_auth_events USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id));
END IF; END $$;
ALTER TABLE quark_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_batches FORCE ROW LEVEL SECURITY;
DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_policies WHERE tablename='quark_batches' AND policyname='org_scope') THEN
  CREATE POLICY org_scope ON quark_batches USING(scoped_org(org_id)) WITH CHECK(scoped_org(org_id));
END IF; END $$;

GRANT SELECT,INSERT,UPDATE ON quark_authorizations,quark_auth_events,quark_batches TO beike_app;
GRANT USAGE,SELECT ON SEQUENCE quark_authorizations_id_seq,quark_auth_events_id_seq,quark_batches_id_seq TO beike_app;
