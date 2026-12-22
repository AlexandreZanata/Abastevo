-- EMP-TRIP-006 (B-BR-EMP-703). The company lists its trips from the latest
-- start. The existing indexes order trips by asset or by identifier, so each
-- page would sort every trip of the organization.
CREATE INDEX org_trips_start ON org_trips(org_id,occurred_at,occurred_submicro,id);
