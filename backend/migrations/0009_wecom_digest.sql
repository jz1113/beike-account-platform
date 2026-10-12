-- 企业微信每日日报：开关、群机器人地址，以及已成功发送的日期。
ALTER TABLE settings ADD COLUMN IF NOT EXISTS wecom_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE settings ADD COLUMN IF NOT EXISTS wecom_webhook_url text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS wecom_digest_sends(
  report_date date PRIMARY KEY,
  sent_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE ON wecom_digest_sends TO beike_app;

CREATE INDEX IF NOT EXISTS account_reviews_created ON account_reviews(created_at);
CREATE INDEX IF NOT EXISTS exports_created ON exports(created_at);
