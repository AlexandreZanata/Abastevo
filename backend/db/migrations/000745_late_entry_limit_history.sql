-- 000745: the limit that a company had at the receipt decides the warning of a
-- late fueling (B-BR-EMP-743). A fueling that waited in the review of late
-- work is stored at its acceptance, when the company may have another limit.

-- Each item is a limit that ended, and when: {"days":7,"until":"..."}. The
-- limit that still runs stays in late_entry_days. Limits that ended before
-- this migration are not known, so their fuelings follow the present one.
ALTER TABLE org_finding_settings ADD COLUMN late_entry_past JSONB NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(late_entry_past)='array');

CREATE FUNCTION org_late_entry_limit_ended() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
-- A company without settings had seven days.
DECLARE ended INTEGER:=7;
BEGIN
 NEW.late_entry_past:='[]';
 IF TG_OP='UPDATE' THEN ended:=OLD.late_entry_days; NEW.late_entry_past:=OLD.late_entry_past; END IF;
 IF NEW.late_entry_days<>ended THEN
  NEW.late_entry_past:=NEW.late_entry_past||jsonb_build_object('days',ended,'until',clock_timestamp());
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_late_entry_limit_ended BEFORE INSERT OR UPDATE ON org_finding_settings FOR EACH ROW EXECUTE FUNCTION org_late_entry_limit_ended();

CREATE OR REPLACE FUNCTION org_fueling_late_warning() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_fueling_warnings(org_id,fueling_id,revision,code)
  SELECT NEW.org_id,NEW.id,1,'LATE_ENTRY' FROM public.org_sync_operations o
   WHERE (o.org_id,o.operation_id)=(NEW.org_id,NEW.operation_id) AND o.claimed_at-NEW.occurred_at>make_interval(hours=>24*COALESCE(
    (SELECT COALESCE((SELECT (p->>'days')::integer FROM jsonb_array_elements(s.late_entry_past) p
      WHERE (p->>'until')::timestamptz>o.claimed_at ORDER BY (p->>'until')::timestamptz LIMIT 1),s.late_entry_days)
     FROM public.org_finding_settings s WHERE s.org_id=NEW.org_id),7));
 RETURN NULL;
END $$;
