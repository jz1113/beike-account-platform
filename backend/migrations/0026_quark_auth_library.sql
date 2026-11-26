-- 夸克授权库：独立沉淀客户授权表同步数据，支持新数据覆盖旧数据；
-- 并支持已完成/失败后的相同客户授权表重新上传覆盖，取消已完成任务的文件哈希独占。
CREATE TABLE IF NOT EXISTS quark_auth_library (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  platform text NOT NULL CHECK (platform IN ('抖音', '小红书')),
  url_key text NOT NULL CHECK (url_key <> ''),
  homepage text NOT NULL DEFAULT '',
  external_id text NOT NULL DEFAULT '',
  account_name text NOT NULL DEFAULT '',
  author_name text NOT NULL DEFAULT '',
  domain text NOT NULL DEFAULT '',
  customer_level text NOT NULL DEFAULT '',
  submit_auth_at timestamptz,
  linked_at timestamptz,
  auth_douyin text NOT NULL DEFAULT '',
  auth_xiaohongshu text NOT NULL DEFAULT '',
  auth_dianping text NOT NULL DEFAULT '',
  auth_ctrip text NOT NULL DEFAULT '',
  batch_id bigint REFERENCES quark_batches(id) ON DELETE SET NULL,
  filename text NOT NULL DEFAULT '',
  actor_id bigint REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (platform, url_key)
);

CREATE INDEX IF NOT EXISTS quark_auth_library_id_desc ON quark_auth_library(id DESC);
CREATE INDEX IF NOT EXISTS quark_auth_library_submit_at ON quark_auth_library(submit_auth_at);
CREATE INDEX IF NOT EXISTS quark_auth_library_linked_at ON quark_auth_library(linked_at);

-- 行级安全：贝壳全局管理员可读写全库；供应商在登记事务设置 app.quark_supplier_claim_lookup='true' 时仅可只读匹配。
ALTER TABLE quark_auth_library ENABLE ROW LEVEL SECURITY;
ALTER TABLE quark_auth_library FORCE ROW LEVEL SECURITY;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'quark_auth_library' AND policyname = 'quark_library_scope') THEN
    CREATE POLICY quark_library_scope ON quark_auth_library
      USING (
        COALESCE(current_setting('app.global', true), 'false') = 'true'
        OR current_setting('app.quark_supplier_claim_lookup', true) = 'true'
      )
      WITH CHECK (
        COALESCE(current_setting('app.global', true), 'false') = 'true'
      );
  END IF;
END $$;

GRANT SELECT, INSERT, UPDATE, DELETE ON quark_auth_library TO beike_app;
GRANT USAGE, SELECT ON SEQUENCE quark_auth_library_id_seq TO beike_app;
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'beike_app_test') THEN
    GRANT SELECT, INSERT, UPDATE, DELETE ON quark_auth_library TO beike_app_test;
    GRANT USAGE, SELECT ON SEQUENCE quark_auth_library_id_seq TO beike_app_test;
  END IF;
END $$;

-- 幂等回填已有客户授权校准数据（同平台同主页取最近更新记录）。
INSERT INTO quark_auth_library (
  platform, url_key, homepage, external_id, account_name, author_name, domain,
  customer_level, submit_auth_at, linked_at,
  auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
  actor_id, created_at, updated_at
)
SELECT DISTINCT ON (platform, url_key)
  platform,
  url_key,
  homepage,
  external_id,
  external_nickname,
  external_nickname,
  domain,
  customer_level,
  submit_auth_at,
  linked_at,
  auth_douyin,
  auth_xiaohongshu,
  auth_dianping,
  auth_ctrip,
  actor_id,
  created_at,
  updated_at
FROM quark_authorizations
WHERE url_key <> ''
  AND (
    source = 'CUSTOMER'
    OR submit_auth_at IS NOT NULL
    OR linked_at IS NOT NULL
    OR auth_douyin <> ''
    OR auth_xiaohongshu <> ''
    OR auth_dianping <> ''
    OR auth_ctrip <> ''
    OR customer_level <> ''
  )
ORDER BY platform, url_key, updated_at DESC, id DESC
ON CONFLICT (platform, url_key) DO NOTHING;

-- 仅对进行中的客户表任务做文件哈希去重，已完成或失败后再次上传允许新建任务执行覆盖。
ALTER TABLE quark_customer_jobs DROP CONSTRAINT IF EXISTS quark_customer_jobs_org_id_file_hash_key;
CREATE UNIQUE INDEX IF NOT EXISTS quark_customer_jobs_active_hash
  ON quark_customer_jobs(org_id, file_hash)
  WHERE state IN ('QUEUED', 'RUNNING');
