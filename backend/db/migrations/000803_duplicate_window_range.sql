-- BR-FUEL-019: the suspected duplicate window is 5 to 240 minutes, the same
-- range that the fueling rule and the findings setting read. NOT VALID keeps
-- historical rows while every new or changed setting is enforced.
ALTER TABLE org_finding_settings DROP CONSTRAINT IF EXISTS org_finding_settings_duplicate_window_minutes_check;
ALTER TABLE org_finding_settings ADD CONSTRAINT org_finding_settings_duplicate_window_minutes_check CHECK(duplicate_window_minutes BETWEEN 5 AND 240) NOT VALID;
