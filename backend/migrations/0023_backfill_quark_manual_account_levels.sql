-- 根据最后一次实际改变等级的审计事件识别仍生效的历史人工评级。
SELECT pg_advisory_xact_lock(9811201);
SELECT set_config('app.global', 'true', true);

WITH latest_level_change AS (
  SELECT DISTINCT ON (authorization_id)
    authorization_id, action, after->>'account_level' AS level
  FROM quark_auth_events
  WHERE authorization_id IS NOT NULL
    AND action IN ('人工修改', '账号等级自动校准')
    AND before ? 'account_level' AND after ? 'account_level'
    AND before->>'account_level' IS DISTINCT FROM after->>'account_level'
  ORDER BY authorization_id, id DESC
)
UPDATE quark_authorizations AS a
SET account_level_manual = true
FROM latest_level_change AS event
WHERE a.id = event.authorization_id
  AND event.action = '人工修改'
  AND a.account_level <> ''
  AND a.account_level = event.level
  AND NOT a.account_level_manual;
