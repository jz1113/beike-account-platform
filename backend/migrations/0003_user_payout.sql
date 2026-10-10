-- 个人资料中的收款信息：真实姓名与支付宝账号，均可为空。
ALTER TABLE users ADD COLUMN IF NOT EXISTS real_name text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS alipay text NOT NULL DEFAULT '';
