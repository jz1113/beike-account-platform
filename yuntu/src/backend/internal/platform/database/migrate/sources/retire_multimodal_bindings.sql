-- Freeze the retirement list for this migration. Future retirements use a new version.
CREATE TEMP TABLE "RetiredMultimodalRoute_20261122" AS
WITH retired(id) AS (
    VALUES ('claude-opus-4-8'), ('deepseek-v4.1-flash'),
           ('doubao-seed-2-0-code-preview-260215'),
           ('gpt-5.6-luna'), ('gpt-5.6-luna-2026-07-09'),
           ('gpt-5.6-sol'), ('gpt-5.6-sol-2026-07-09'),
           ('gpt-5.6-terra'), ('gpt-5.6-terra-2026-07-09'),
           ('kimi-k3.1-pro-highspeed'), ('mimo-v2-pro'), ('mimo-v2.5'),
           ('mimo-v2.5-pro'), ('mimo-v2.6-flash'), ('mimo-v2.6-pro')
), prefixes(prefix) AS (
    VALUES (''), ('net-'), ('fal-vision-'), ('net-fal-vision-')
), route_ids(id) AS (
    SELECT "canonicalModelId" FROM "ChannelModelBinding"
    UNION SELECT "upstreamModelId" FROM "ChannelModelBinding"
    UNION SELECT "modelId" FROM "ModelPrice"
)
SELECT DISTINCT route_ids.id
FROM route_ids
JOIN retired
JOIN prefixes
WHERE lower(trim(route_ids.id)) = prefixes.prefix || retired.id
   OR lower(trim(route_ids.id)) GLOB '*[/:]' || prefixes.prefix || retired.id;

DELETE FROM "ChannelModelBinding"
WHERE "canonicalModelId" IN (SELECT id FROM "RetiredMultimodalRoute_20261122")
   OR "upstreamModelId" IN (SELECT id FROM "RetiredMultimodalRoute_20261122");

UPDATE "ModelPrice"
SET "enabled" = 0, "archived" = 1
WHERE "modelId" IN (SELECT id FROM "RetiredMultimodalRoute_20261122");

DROP TABLE "RetiredMultimodalRoute_20261122";
