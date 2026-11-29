-- Freeze the five retired video IDs and known equivalent channel routes.
CREATE TEMP TABLE "RetiredVideoRoute_20261122" AS
WITH retired(id) AS (
    VALUES ('grok-imagine-video'), ('grok-imagine-video-1.5'), ('grok-imagine-video-1.5-preview'),
           ('grok-imagine-video-1-5'), ('grok-imagine-video-1-5-preview'),
           ('omni_flash-10s'), ('omni-flash-10s'), ('veo3.1-components'), ('veo-3.1-components')
), prefixes(prefix) AS (
    VALUES (''), ('net-')
), resolutions(suffix) AS (
    VALUES (''), ('-2k'), ('-4k')
), route_ids(id) AS (
    SELECT "canonicalModelId" FROM "ChannelModelBinding"
    UNION SELECT "upstreamModelId" FROM "ChannelModelBinding"
    UNION SELECT "modelId" FROM "ModelPrice"
), normalized(id, route) AS (
    SELECT id, lower(trim(id)) FROM route_ids
)
SELECT DISTINCT id FROM normalized
WHERE route = 'google/gemini-omni-1.1-flash' OR route GLOB '*:google/gemini-omni-1.1-flash'
UNION
SELECT DISTINCT normalized.id
FROM normalized
JOIN retired
JOIN prefixes
JOIN resolutions
WHERE route = prefixes.prefix || retired.id || resolutions.suffix
   OR route GLOB '*[/:]' || prefixes.prefix || retired.id || resolutions.suffix;

DELETE FROM "ChannelModelBinding"
WHERE "canonicalModelId" IN (SELECT id FROM "RetiredVideoRoute_20261122")
   OR "upstreamModelId" IN (SELECT id FROM "RetiredVideoRoute_20261122");

UPDATE "ModelPrice"
SET "enabled" = 0, "archived" = 1
WHERE "modelId" IN (SELECT id FROM "RetiredVideoRoute_20261122");

DROP TABLE "RetiredVideoRoute_20261122";
