-- A hint to the corresponding dispatcher, never a delivery mechanism.
-- PostgreSQL folds duplicates inside the transaction and delivers only on
-- commit. No payload, worker, dedupe key, organization or job ID is sent.
CREATE FUNCTION wake_job_lane() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF NEW.status = 'queued' AND NEW.not_before <= clock_timestamp() THEN
        PERFORM pg_notify('anpfuel_jobs', encode(sha256(convert_to(NEW.kind, 'UTF8')), 'hex'));
    END IF;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION wake_job_lane() FROM PUBLIC;
CREATE TRIGGER queued_job_ready AFTER INSERT OR UPDATE OF status, not_before ON job_queue
    FOR EACH ROW WHEN (NEW.status = 'queued') EXECUTE FUNCTION wake_job_lane();
