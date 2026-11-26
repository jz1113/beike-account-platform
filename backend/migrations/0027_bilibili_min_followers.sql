-- 为账号准入规则与导入批次记录新增哔哩哔哩（B站）最低粉丝量门槛。
ALTER TABLE settings ADD COLUMN IF NOT EXISTS min_followers_bilibili bigint NOT NULL DEFAULT 0 CHECK(min_followers_bilibili>=0);
ALTER TABLE imports ADD COLUMN IF NOT EXISTS min_followers_bilibili bigint NOT NULL DEFAULT 0;
