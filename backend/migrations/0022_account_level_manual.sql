-- 记录夸克授权账号等级是否经管理员人工修订，防止后续自动校准覆盖人工结论。
ALTER TABLE quark_authorizations ADD COLUMN IF NOT EXISTS account_level_manual boolean NOT NULL DEFAULT false;
