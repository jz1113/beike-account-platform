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
