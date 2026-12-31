-- Second step of 000571 to 000573: read the stored rows. VALIDATE stops neither
-- reads nor writes of the table. A row that breaks a check stops the release
-- here, with the checks already in force for new rows; correct the row and run
-- the migration again.
ALTER TABLE community_observations VALIDATE CONSTRAINT community_observations_fuel_unit_check;
ALTER TABLE community_current_prices VALIDATE CONSTRAINT community_current_prices_fuel_unit_check;
ALTER TABLE official_city_weeks VALIDATE CONSTRAINT official_city_weeks_fuel_unit_check;
ALTER TABLE official_price_comparisons
    VALIDATE CONSTRAINT official_price_comparisons_fuel_unit_check,
    VALIDATE CONSTRAINT official_price_comparisons_municipality_code_check;
ALTER TABLE map_assertion_prices VALIDATE CONSTRAINT map_assertion_prices_fuel_unit_check;
ALTER TABLE org_fuel_redemptions VALIDATE CONSTRAINT org_fuel_redemptions_fuel_unit_check;
ALTER TABLE org_internal_fuelings VALIDATE CONSTRAINT org_internal_fuelings_fuel_unit_check;
ALTER TABLE registry_assertions VALIDATE CONSTRAINT registry_assertions_municipality_code_check;
