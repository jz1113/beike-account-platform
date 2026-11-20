-- 账号等级自动校准：在夸克授权新增校准等级列，并建立账号评级校准数据库的 URL 等级汇总表。
ALTER TABLE quark_authorizations ADD COLUMN IF NOT EXISTS account_level text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS quark_auth_account_level ON quark_authorizations(account_level) WHERE account_level<>'';

-- 存储「账号评级校准」同步过的全部有效主页等级（包含已导出匹配与库外/未导出记录），严格按截断后的 url_key 索引。
CREATE TABLE IF NOT EXISTS rating_calibration_levels (
  url_key text PRIMARY KEY,
  platform text NOT NULL DEFAULT '',
  homepage text NOT NULL DEFAULT '',
  nickname text NOT NULL DEFAULT '',
  level text NOT NULL DEFAULT '',
  audit_status text NOT NULL DEFAULT '',
  batch_id bigint REFERENCES distribution_batches(id) ON DELETE SET NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS rating_calibration_levels_level ON rating_calibration_levels(level) WHERE level<>'';

-- 行级安全：仅贝壳全局管理员可读写账号评级校准汇总表。
ALTER TABLE rating_calibration_levels ENABLE ROW LEVEL SECURITY;
ALTER TABLE rating_calibration_levels FORCE ROW LEVEL SECURITY;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename='rating_calibration_levels' AND policyname='rating_calibration_admin_only') THEN
    CREATE POLICY rating_calibration_admin_only ON rating_calibration_levels
      USING (COALESCE(current_setting('app.global', true), 'false') = 'true')
      WITH CHECK (COALESCE(current_setting('app.global', true), 'false') = 'true');
  END IF;
END $$;

GRANT SELECT,INSERT,UPDATE,DELETE ON rating_calibration_levels TO beike_app;
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'beike_app_test') THEN
    GRANT SELECT,INSERT,UPDATE,DELETE ON rating_calibration_levels TO beike_app_test;
  END IF;
END $$;

-- 幂等回填账号库中已有的评级数据（同 url_key 取最近一次人工修正或分发记录）。
INSERT INTO rating_calibration_levels(url_key, platform, homepage, nickname, level, audit_status, batch_id, updated_at)
SELECT DISTINCT ON (url_key)
  url_key,
  platform,
  url_key,
  nickname,
  UPPER(TRIM(customer_level)),
  customer_audit_status,
  distribution_batch_id,
  COALESCE(customer_manual_at, distributed_at, created_at)
FROM accounts
WHERE url_key<>'' AND TRIM(customer_level)<>'' AND status<>'REJECTED'
ORDER BY url_key, COALESCE(customer_manual_at, distributed_at, created_at) DESC, id DESC
ON CONFLICT (url_key) DO NOTHING;

-- 确保客户表建档后即便已被提前自动校准为高价值账号（nature='高价值账号', quark_id=''），供应商登记仍能命中待认领流程。
DROP POLICY IF EXISTS org_scope ON quark_authorizations;
CREATE POLICY org_scope ON quark_authorizations
  USING (scoped_org(org_id) OR nature='' OR (source='CUSTOMER' AND quark_id=''))
  WITH CHECK (scoped_org(org_id));
