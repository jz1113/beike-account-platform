-- 应用角色需要清理过期的登录失败记录。会话删除权限已在基线迁移中授予。
GRANT DELETE ON login_attempts TO beike_app;
