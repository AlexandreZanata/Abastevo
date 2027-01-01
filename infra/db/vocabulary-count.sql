-- How many stored rows would the checks of 000542 and 000571 to 000573 refuse?
-- (docs/operations/capacity.md#count-the-rows-that-the-new-checks-refuse)
--
-- One read-only statement for the database before the release that brings them,
-- also on the read-only copy. It shows counts, never a row. Every count must be 0.
-- A test compares it with the checks. Remove both when the release is live.
WITH fuel_unit(fuel, unit) AS (
    VALUES ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13')
)
SELECT 'community_observations_fuel_unit_check' AS rule, count(*) AS refused_rows
    FROM community_observations WHERE (fuel_product, unit) NOT IN (SELECT fuel, unit FROM fuel_unit)
UNION ALL SELECT 'community_current_prices_fuel_unit_check', count(*)
    FROM community_current_prices WHERE (fuel_product, unit) NOT IN (SELECT fuel, unit FROM fuel_unit)
UNION ALL SELECT 'official_city_weeks_fuel_unit_check', count(*)
    FROM official_city_weeks WHERE (fuel_product, unit) NOT IN (SELECT fuel, unit FROM fuel_unit)
UNION ALL SELECT 'official_price_comparisons_fuel_unit_check', count(*)
    FROM official_price_comparisons WHERE (fuel_product, unit) NOT IN (SELECT fuel, unit FROM fuel_unit)
UNION ALL SELECT 'official_price_comparisons_municipality_code_check', count(*)
    FROM official_price_comparisons WHERE municipality_code !~ '^[0-9]{7}$'
UNION ALL SELECT 'map_assertion_prices_fuel_unit_check', count(*)
    FROM map_assertion_prices WHERE (CASE product WHEN 'ETHANOL' THEN '' WHEN 'ETHANOL_HYDRATED' THEN 'ETHANOL' ELSE product END, unit)
        NOT IN (SELECT fuel, unit FROM fuel_unit)
UNION ALL SELECT 'org_fuel_redemptions_fuel_unit_check', count(*)
    FROM org_fuel_redemptions WHERE unit NOT IN ('L', 'M3', 'KG_13') OR fuel_product NOT IN (
        'ETHANOL', 'GASOLINE_REGULAR', 'GASOLINE_ADDITIVED', 'DIESEL_S500', 'DIESEL_S10', 'CNG', 'LPG_P13')
UNION ALL SELECT 'org_internal_fuelings_fuel_unit_check', count(*)
    FROM org_internal_fuelings WHERE (product, unit) NOT IN (SELECT fuel, unit FROM fuel_unit WHERE fuel <> 'LPG_P13'
        UNION ALL VALUES ('ELECTRIC_DC', 'KWH'), ('ELECTRIC_AC', 'KWH'))
UNION ALL SELECT 'registry_assertions_municipality_code_check', count(*)
    FROM registry_assertions WHERE municipality_code !~ '^[0-9]{7}$'
UNION ALL SELECT 'directory_stations_state_check', count(*)
    FROM directory_stations WHERE state !~ '^[A-Z]{2}$'
UNION ALL SELECT 'directory_stations_municipality_code_check', count(*)
    FROM directory_stations WHERE municipality_code !~ '^[0-9]{7}$'
UNION ALL SELECT 'directory_stations_current_revision_fkey', count(*)
    FROM directory_stations AS s WHERE current_revision_id IS NOT NULL
        AND NOT EXISTS (SELECT FROM directory_location_revisions AS r WHERE r.id = s.current_revision_id);
