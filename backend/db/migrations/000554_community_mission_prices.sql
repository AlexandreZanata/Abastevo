-- The first visible, validated entry of each station's index range is
-- its latest mission price. Keep older candidates for arbitrary week
-- boundaries and for immediate fallback on moderation or deletion.
-- Neither contributor identities nor prices enter this projection.
CREATE TABLE community_mission_prices (
    observation_id uuid PRIMARY KEY REFERENCES community_observations(id) ON DELETE CASCADE,
    station_id uuid NOT NULL,
    received_at timestamptz NOT NULL,
    visible boolean NOT NULL,
    decision_sequence bigint,
    validated boolean NOT NULL DEFAULT false
);
REVOKE ALL ON community_mission_prices FROM PUBLIC;

-- Decisions are append-only. Each trigger owns disjoint columns on conflict
-- so a concurrent visibility change cannot resurrect a hidden observation,
-- or overwrite the most recent decision with an older one.
CREATE FUNCTION mission_price_decided() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    INSERT INTO public.community_mission_prices AS p
        (observation_id, station_id, received_at, visible, decision_sequence, validated)
    SELECT id, station_id, received_at, hidden_at IS NULL AND deleted_at IS NULL,
           NEW.sequence, NEW.to_state = 'VALIDATED'
    FROM public.community_observations WHERE id = NEW.observation_id
    ON CONFLICT (observation_id) DO UPDATE
    SET decision_sequence = EXCLUDED.decision_sequence, validated = EXCLUDED.validated
    WHERE p.decision_sequence IS NULL OR p.decision_sequence < EXCLUDED.decision_sequence;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION mission_price_decided() FROM PUBLIC;

CREATE FUNCTION mission_price_visibility() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    INSERT INTO public.community_mission_prices(observation_id, station_id, received_at, visible)
    VALUES (NEW.id, NEW.station_id, NEW.received_at, NEW.hidden_at IS NULL AND NEW.deleted_at IS NULL)
    ON CONFLICT (observation_id) DO UPDATE SET visible = EXCLUDED.visible,
        received_at = EXCLUDED.received_at, station_id = EXCLUDED.station_id;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION mission_price_visibility() FROM PUBLIC;

-- Install both hooks before taking the backfill snapshot, in one migration.
CREATE TRIGGER mission_visibility_changed AFTER UPDATE OF hidden_at, deleted_at, received_at, station_id ON community_observations
    FOR EACH ROW EXECUTE FUNCTION mission_price_visibility();
CREATE TRIGGER mission_decision_added AFTER INSERT ON community_observation_decisions
    FOR EACH ROW EXECUTE FUNCTION mission_price_decided();

INSERT INTO community_mission_prices(observation_id, station_id, received_at, visible, decision_sequence, validated)
SELECT o.id, o.station_id, o.received_at, o.hidden_at IS NULL AND o.deleted_at IS NULL,
       d.sequence, d.to_state = 'VALIDATED'
FROM community_observations o JOIN LATERAL (
    SELECT sequence, to_state FROM community_observation_decisions
    WHERE observation_id=o.id ORDER BY sequence DESC LIMIT 1
) d ON true;
CREATE INDEX community_mission_latest_idx ON community_mission_prices(station_id, received_at DESC)
    WHERE visible AND validated;
