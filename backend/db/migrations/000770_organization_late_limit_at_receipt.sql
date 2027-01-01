-- B-BR-EMP-743. The limit of days in force at the receipt decides if a fueling
-- is late. One that waits for a company decision (B-BR-EMP-637) is stored
-- later, so the receipt of the signed operation now keeps the limit.
-- The database writes it, so the application image that is still running while
-- this migration is applied keeps it too. A receipt stored before has none, and
-- its fueling goes on using the limit in force when it is stored.
ALTER TABLE org_sync_operations ADD COLUMN late_entry_days INTEGER;
CREATE FUNCTION org_sync_operation_late_limit() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 NEW.late_entry_days:=COALESCE((SELECT s.late_entry_days FROM public.org_finding_settings s WHERE s.org_id=NEW.org_id),7);
 RETURN NEW;
END $$;
CREATE TRIGGER org_sync_operation_late_limit BEFORE INSERT ON org_sync_operations FOR EACH ROW WHEN(NEW.operation_type='fueling.submit') EXECUTE FUNCTION org_sync_operation_late_limit();

CREATE OR REPLACE FUNCTION org_fueling_late_warning() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_fueling_warnings(org_id,fueling_id,revision,code)
  SELECT NEW.org_id,NEW.id,1,'LATE_ENTRY' FROM public.org_sync_operations o
   WHERE (o.org_id,o.operation_id)=(NEW.org_id,NEW.operation_id) AND o.claimed_at-NEW.occurred_at>make_interval(hours=>24*COALESCE(o.late_entry_days,
    (SELECT s.late_entry_days FROM public.org_finding_settings s WHERE s.org_id=NEW.org_id),7));
 RETURN NULL;
END $$;
