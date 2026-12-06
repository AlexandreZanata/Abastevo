-- 000305: dead-letter acknowledgements (jobs_dead alert, docs/operations/monitoring.md).
-- A dead job stays dead; an audited replay is the only way back to the
-- queue. When an operator has reviewed a dead job that must not be replayed
-- because it can never succeed, they acknowledge that exact death. The key
-- is the job's fencing lease token: every claim increments it and replay
-- keeps it, so a replayed job that dies again is unacknowledged and pages
-- again. The jobs_dead alert and gauge count only unacknowledged deaths.
-- Acknowledgements are append-only audit history. Like job_queue, no
-- foreign key couples them to another table.
CREATE TABLE job_dead_acknowledgements (
    job_id UUID NOT NULL,
    lease_token BIGINT NOT NULL,
    kind TEXT NOT NULL,
    reason TEXT NOT NULL,
    operator_id TEXT NOT NULL,
    acknowledged_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (job_id, lease_token),
    CONSTRAINT job_dead_acknowledgements_reason_check
        CHECK (length(btrim(reason)) BETWEEN 3 AND 500),
    CONSTRAINT job_dead_acknowledgements_operator_check
        CHECK (length(btrim(operator_id)) BETWEEN 1 AND 200)
);

-- Statement-level protection also blocks TRUNCATE and zero-row mutations.
CREATE FUNCTION job_dead_acknowledgements_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'dead job acknowledgements are append-only';
END $$;
CREATE TRIGGER job_dead_acknowledgements_immutable
BEFORE UPDATE OR DELETE OR TRUNCATE ON job_dead_acknowledgements
FOR EACH STATEMENT EXECUTE FUNCTION job_dead_acknowledgements_append_only();
