-- Old probe failures could include arbitrary upstream response bodies and transport details.
UPDATE "ChannelModelBinding"
SET "lastProbeError" = CASE
    WHEN "lastProbeError" GLOB '探活返回 HTTP [1-5][0-9][0-9]:*'
        THEN substr("lastProbeError", 1, length('探活返回 HTTP 000'))
    ELSE '上次探活失败，可重新检测查看状态'
END
WHERE "lastProbeError" <> '';

-- Preserve only exact, locally generated success messages. An upstream error could also start with [INFO].
UPDATE "RelayChannel"
SET "balanceSyncError" = CASE
    WHEN substr("balanceSyncError", 1, 7) = '[INFO] ' THEN '[INFO] 历史查额详情已隐藏，可重新同步'
    ELSE '上次查额失败，可重新同步查看状态'
END
WHERE "balanceSyncError" <> '' AND "balanceSyncError" NOT IN (
    '[INFO] 已通过 /api/user/self 同步',
    '[INFO] 已通过 /api/usage/token 同步',
    '[INFO] 已通过 /v1/token/quota 同步',
    '[INFO] 已通过 /v1/dashboard/billing/subscription 同步',
    '[INFO] 已通过 /v1/account/balance 同步'
);
