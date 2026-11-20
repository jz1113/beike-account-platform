-- 允许应用角色按账号覆盖旧分发快照，并为按账号定位旧快照建立部分索引。
GRANT DELETE ON distribution_items TO beike_app;
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'beike_app_test') THEN
    GRANT DELETE ON distribution_items TO beike_app_test;
  END IF;
END $$;
CREATE INDEX IF NOT EXISTS distribution_items_account ON distribution_items(account_id) WHERE account_id IS NOT NULL;
