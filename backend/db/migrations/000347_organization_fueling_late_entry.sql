-- BR-FUEL-022. A fueling that reaches the server long after it happened keeps
-- its real instant and gets a warning that the reviewer must answer.
-- Fuelings stored before this migration gain no warning.
ALTER TABLE org_finding_settings ADD COLUMN late_entry_days INTEGER NOT NULL DEFAULT 7 CHECK(late_entry_days BETWEEN 0 AND 90);
ALTER TABLE org_fueling_warnings DROP CONSTRAINT org_fueling_warnings_code_check,
 ADD CONSTRAINT org_fueling_warnings_code_check CHECK(code IN('ARITHMETIC_MISMATCH','PRODUCT_NOT_ACCEPTED','OVER_CAPACITY','LATE_ENTRY'));

-- The delay is measured to the first receipt of the signed operation, so a
-- record that waited in the company review queue is not late because of it.
-- The database records the warning, so the application image that is still
-- running while this migration is applied keeps storing fuelings.
CREATE FUNCTION org_fueling_late_warning() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_fueling_warnings(org_id,fueling_id,revision,code)
  SELECT NEW.org_id,NEW.id,1,'LATE_ENTRY' FROM public.org_sync_operations o
   WHERE (o.org_id,o.operation_id)=(NEW.org_id,NEW.operation_id) AND o.claimed_at-NEW.occurred_at>make_interval(hours=>24*COALESCE(
    (SELECT s.late_entry_days FROM public.org_finding_settings s WHERE s.org_id=NEW.org_id),7));
 RETURN NULL;
END $$;
CREATE TRIGGER org_fueling_late_warning AFTER INSERT ON org_fuelings FOR EACH ROW EXECUTE FUNCTION org_fueling_late_warning();
