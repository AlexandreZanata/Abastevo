-- Anonymous, append-only publication receipts. No organization identifier,
-- file location, requester or report data survives in the public projection.
CREATE TABLE report_issuances (
    serial_hash text PRIMARY KEY CHECK (serial_hash ~ '^[0-9a-f]{64}$'),
    file_sha256 text UNIQUE NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    issued_at timestamptz NOT NULL CHECK (isfinite(issued_at)),
    text_sha256 text[] NOT NULL,
    image_sha256 text[] NOT NULL,
    CHECK (cardinality(text_sha256) BETWEEN 1 AND 32 AND
           cardinality(text_sha256) = cardinality(image_sha256) AND
           array_ndims(text_sha256) = 1 AND array_lower(text_sha256,1) = 1 AND
           array_ndims(image_sha256) = 1 AND array_lower(image_sha256,1) = 1)
);
REVOKE ALL ON report_issuances FROM PUBLIC;

-- The exporter may register only a freshly published first-party PDF in
-- its current RLS scope. Old PDFs never receive proofs retroactively.
CREATE FUNCTION report_issuance_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        RAISE EXCEPTION USING ERRCODE='42501', MESSAGE='immutable report issuance';
    END IF;
    IF EXISTS (SELECT FROM unnest(NEW.text_sha256 || NEW.image_sha256) d
               WHERE d IS NULL OR d !~ '^[0-9a-f]{64}$') THEN
        RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='invalid report digest';
    END IF;
    IF NOT EXISTS (
        SELECT FROM public.org_export_jobs j
        WHERE j.org_id = NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
          AND j.state = 'READY' AND j.media_type = 'application/pdf'
          AND j.kind IN ('rpt.trip_logbook.pdf','rpt.fueling_statement.pdf','rpt.period_summary.pdf')
          AND j.ready_at = NEW.issued_at AND j.ready_at >= transaction_timestamp()
          AND j.object_sha256 = NEW.file_sha256
          AND encode(sha256(convert_to(left(encode(sha256(convert_to(
              'abastevo-report-v1:' || j.id::text, 'UTF8')), 'hex'), 32), 'UTF8')), 'hex') = NEW.serial_hash
    ) THEN
        RAISE EXCEPTION USING ERRCODE='42501', MESSAGE='report issuance denied';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER report_issuance_insert BEFORE INSERT ON report_issuances
    FOR EACH ROW EXECUTE FUNCTION report_issuance_guard();
CREATE TRIGGER report_issuance_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON report_issuances
    FOR EACH STATEMENT EXECUTE FUNCTION report_issuance_guard();
