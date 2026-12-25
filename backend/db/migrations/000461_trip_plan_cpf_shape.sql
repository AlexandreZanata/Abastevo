-- 000461: the texts of a trip plan also refuse a CPF written with only its last
-- separator (B-BR-017, B-BR-EMP-382). A stored plan is checked again on every
-- read and when a backup is restored, and a new function body alone checks no
-- stored row. Making the constraints again does: a text that the rule now
-- refuses stops the release here, and the running version goes on.
CREATE OR REPLACE FUNCTION org_trip_mission_plan_text_valid(raw TEXT) RETURNS BOOLEAN
 LANGUAGE SQL IMMUTABLE PARALLEL SAFE SET search_path=pg_catalog AS $$
 SELECT public.org_asset_text_valid(raw,280,true) AND raw !~ '(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}\.[0-9]{3}\.[0-9]{3}-[0-9]{2})([^0-9A-Za-z]|$)'
 $$;
ALTER TABLE org_trip_mission_plans
 DROP CONSTRAINT org_trip_mission_plans_destination_text_check,
 ADD CONSTRAINT org_trip_mission_plans_destination_text_check CHECK(destination_text IS NULL OR org_trip_mission_plan_text_valid(destination_text)),
 DROP CONSTRAINT org_trip_mission_plans_reason_check,
 ADD CONSTRAINT org_trip_mission_plans_reason_check CHECK(org_trip_mission_plan_text_valid(reason)),
 DROP CONSTRAINT org_trip_mission_plans_cargo_description_check,
 ADD CONSTRAINT org_trip_mission_plans_cargo_description_check CHECK(cargo_description IS NULL OR org_trip_mission_plan_text_valid(cargo_description));
ALTER TABLE org_trip_mission_plan_stops
 DROP CONSTRAINT org_trip_mission_plan_stops_place_text_check,
 ADD CONSTRAINT org_trip_mission_plan_stops_place_text_check CHECK(org_trip_mission_plan_text_valid(place_text));
