-- BR-RPT-007: a file that is one bare table cannot state its basis inside, so
-- the job keeps the manifest that accompanies it. It is written by the worker
-- with the file, answered while the file exists and removed with it. Formats
-- that carry their own manifest, and files from before, leave it empty.
ALTER TABLE org_export_jobs ADD COLUMN manifest TEXT
 CHECK(octet_length(manifest) BETWEEN 2 AND 8192 AND jsonb_typeof(manifest::jsonb)='object');

CREATE FUNCTION org_export_manifest_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.manifest IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='export manifest comes with the file'; END IF;
  RETURN NEW;
 END IF;
 IF NEW.manifest IS DISTINCT FROM OLD.manifest
  AND NOT(OLD.state='RUNNING' AND NEW.state='RUNNING' AND NEW.lease_token=OLD.lease_token AND NEW.object_sha256 IS NOT NULL)
  AND NOT(NEW.manifest IS NULL AND NEW.object_deleted_at IS NOT NULL) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='export manifest is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_export_manifest_guard BEFORE INSERT OR UPDATE OF manifest ON org_export_jobs
 FOR EACH ROW EXECUTE FUNCTION org_export_manifest_guard();
