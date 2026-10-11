-- 看板和列表按日期筛选时避免扫全表。
CREATE INDEX IF NOT EXISTS account_org_created ON accounts (org_id, created_at);
CREATE INDEX IF NOT EXISTS account_created ON accounts (created_at);
CREATE INDEX IF NOT EXISTS import_org_kind_state_created ON imports (org_id, kind, state, created_at);
