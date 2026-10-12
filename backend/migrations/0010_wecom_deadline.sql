-- 企业微信日报的每日截止时间。到点推送当天 0 点至该时间的数据。
ALTER TABLE settings ADD COLUMN IF NOT EXISTS wecom_deadline time NOT NULL DEFAULT '18:00';
ALTER TABLE settings DROP CONSTRAINT IF EXISTS settings_wecom_deadline_check;
ALTER TABLE settings ADD CONSTRAINT settings_wecom_deadline_check CHECK (wecom_deadline >= time '00:00' AND wecom_deadline <= time '23:59');
