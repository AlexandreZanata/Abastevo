-- Preserve tenant RLS, existing grants and retention. Stop checkpoints on
-- the 24-hour live projection contain only (sequence, ordinal) references
-- to immutable raw segments. A missing reference forces reconstruction.
ALTER TABLE org_tracking_live_positions
    ADD COLUMN stop_refs integer[] CHECK (cardinality(stop_refs) IN (0, 6)),
    ADD COLUMN stop_radius double precision CHECK (stop_radius BETWEEN 0 AND 500),
    ADD COLUMN silence_due_at timestamptz DEFAULT 'epoch'::timestamptz;
-- Previously active rows enter scheduled revalidation once. New writes are
-- scheduled by the trigger after the live position guard enforces ordering.
ALTER TABLE org_tracking_live_positions ALTER COLUMN silence_due_at DROP DEFAULT;
CREATE INDEX org_tracking_silence_due ON org_tracking_live_positions(org_id, silence_due_at, trip_id)
    WHERE silence_due_at IS NOT NULL;
CREATE INDEX org_tracking_stop_tail ON org_tracking_segments(org_id, session_id, last_at DESC, seq DESC)
    WHERE last_at IS NOT NULL;
CREATE INDEX org_tracking_ended ON org_tracking_transitions(org_id, session_id) WHERE state='ENDED';

-- The device sequence is not the order of acceptance. Allocate a revision
-- after the trip guard takes its row lock. Existing segments share revision
-- zero and are included on the first full read without rewriting history.
ALTER TABLE org_tracking_segments ADD COLUMN replay_revision bigint NOT NULL DEFAULT 0;
CREATE FUNCTION org_tracking_segment_revision() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    NEW.replay_revision := nextval('public.org_tracking_live_revision_seq');
    RETURN NEW;
END $$;
CREATE TRIGGER org_tracking_segment_revision BEFORE INSERT ON org_tracking_segments
    FOR EACH ROW EXECUTE FUNCTION org_tracking_segment_revision();
CREATE INDEX org_tracking_replay_delta ON org_tracking_segments(org_id, trip_id, replay_revision);

-- Silence is measured in whole seconds and must strictly exceed the policy.
CREATE FUNCTION org_tracking_schedule_silence() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    NEW.silence_due_at := NULL;
    IF NEW.expires_at IS NULL THEN
        SELECT greatest(s.opened_at,NEW.last_communication_at)
            + (coalesce(cfg.stale_tracker_seconds,900)+1)*interval '1 second'
        INTO NEW.silence_due_at
        FROM public.org_tracking_sessions s
        JOIN public.org_trips t ON (t.org_id,t.id)=(s.org_id,s.trip_id)
        LEFT JOIN public.org_tracking_settings cfg ON cfg.org_id=s.org_id
        WHERE s.org_id=NEW.org_id AND s.id=NEW.session_id AND t.state='IN_PROGRESS'
          AND (SELECT tr.state FROM public.org_tracking_transitions tr
               WHERE tr.org_id=s.org_id AND tr.session_id=s.id ORDER BY tr.seq DESC LIMIT 1)='RECORDING';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER org_tracking_schedule_silence BEFORE INSERT OR UPDATE OF last_communication_at, expires_at
    ON org_tracking_live_positions FOR EACH ROW EXECUTE FUNCTION org_tracking_schedule_silence();

-- A trip can pause independently of a device notification. Re-evaluate
-- deadlines without manufacturing a GPS sample or a communication.
CREATE FUNCTION org_tracking_reschedule_silence() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
BEGIN
    IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
    END IF;
    IF TG_TABLE_NAME='org_trips' THEN
        UPDATE public.org_tracking_live_positions SET last_communication_at=last_communication_at
        WHERE org_id=NEW.org_id AND trip_id=NEW.id AND expires_at IS NULL;
    ELSE
        UPDATE public.org_tracking_live_positions SET last_communication_at=last_communication_at
        WHERE org_id=NEW.org_id AND expires_at IS NULL;
    END IF;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION org_tracking_reschedule_silence() FROM PUBLIC;
CREATE TRIGGER org_tracking_trip_silence AFTER UPDATE OF state ON org_trips
    FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state AND NEW.state IN ('IN_PROGRESS','PAUSED'))
    EXECUTE FUNCTION org_tracking_reschedule_silence();
CREATE TRIGGER org_tracking_policy_silence AFTER INSERT OR UPDATE OF stale_tracker_seconds ON org_tracking_settings
    FOR EACH ROW EXECUTE FUNCTION org_tracking_reschedule_silence();
