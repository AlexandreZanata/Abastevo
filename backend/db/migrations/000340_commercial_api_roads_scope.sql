-- 000340: let a commercial API key carry the roads.read scope (tolls, trip
-- cost, freight, vehicle consumption and energy tariffs). Existing keys keep
-- their scopes: rotation never widens them (BR-API-005).
ALTER TABLE commercial_api_keys DROP CONSTRAINT commercial_api_keys_scopes_check;
ALTER TABLE commercial_api_keys ADD CONSTRAINT commercial_api_keys_scopes_check CHECK (
    cardinality(scopes) >= 1
    AND array_position(scopes, NULL) IS NULL
    AND scopes <@ ARRAY['stations.read','prices.read','history.read','usage.read','regional.read','roads.read']::text[]
);
