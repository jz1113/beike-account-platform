-- Freeze the seven retired drawing models and their upstream aliases in this version.
CREATE TEMP TABLE "RetiredImageRoute_20261122" AS
WITH retired(id) AS (
    VALUES ('gemini-3-pro-image'), ('gemini-3.1-flash-image'), ('gemini-3.1-flash-lite-image'),
           ('gpt-image-2-all'), ('qwen-image-3'), ('wan2.7-image'), ('wan2.7-image-pro'),
           ('gemini-3-pro-image-preview'), ('gemini-3.1-flash-image-preview'),
           ('gemini-3.1-flash-lite-image-preview'),
           ('nano-banana-2'), ('nano-banana-pro'), ('nano-banana-2-lite'), ('nano-banana-lite')
), prefixes(prefix) AS (
    VALUES (''), ('net-')
), resolutions(suffix) AS (
    VALUES (''), ('-512px'), ('-1k'), ('-2k'), ('-4k'), ('-hd')
), modes(suffix) AS (
    VALUES (''), ('/edit'), ('/text-to-image')
), route_ids(id) AS (
    SELECT "canonicalModelId" FROM "ChannelModelBinding"
    UNION SELECT "upstreamModelId" FROM "ChannelModelBinding"
    UNION SELECT "modelId" FROM "ModelPrice"
)
SELECT DISTINCT route_ids.id
FROM route_ids
JOIN retired
JOIN prefixes
JOIN resolutions
JOIN modes
WHERE lower(trim(route_ids.id)) = prefixes.prefix || retired.id || resolutions.suffix || modes.suffix
   OR lower(trim(route_ids.id)) GLOB '*[/:]' || prefixes.prefix || retired.id || resolutions.suffix || modes.suffix;

DELETE FROM "ChannelModelBinding"
WHERE "canonicalModelId" IN (SELECT id FROM "RetiredImageRoute_20261122")
   OR "upstreamModelId" IN (SELECT id FROM "RetiredImageRoute_20261122");

UPDATE "ModelPrice"
SET "enabled" = 0, "archived" = 1
WHERE "modelId" IN (SELECT id FROM "RetiredImageRoute_20261122");

DROP TABLE "RetiredImageRoute_20261122";
