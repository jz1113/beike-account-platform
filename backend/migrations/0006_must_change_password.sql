-- 新建账号和被重置密码的账号必须在下次登录后修改密码。
ALTER TABLE users ADD COLUMN IF NOT EXISTS must_change_password boolean NOT NULL DEFAULT false;
