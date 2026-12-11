-- Channel monitoring is group-level: traffic is rolled up per routing group, so
-- the platform/model allow-list seeded by migration 197 is retired. Platform
-- inventory must come from live traffic, and every real model name is shown
-- (no folding into "__other__"), which is what an empty platforms list means.
--
-- Safe for operator configs: only the platforms column is reset, threat
-- thresholds / enabled flag / ignored error categories are left untouched.

UPDATE channel_monitor_v2_config
SET
    platforms = '[]'::jsonb,
    version = version + 1,
    updated_at = NOW()
WHERE platforms IS NOT NULL
  AND platforms <> '[]'::jsonb;
