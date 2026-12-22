-- EMP-FLEET-008 (B-BR-EMP-675..678). Move one asset to another unit or cost
-- centre from a stated instant. The two period histories stay the only answer
-- to "where was it"; this table says who asked, why, and what was withdrawn
-- before it took effect. No existing row is written.

-- The unit of an asset at an instant: its period, or the proposed unit of a
-- record that has none yet. org_assets.unit_id stays the activation unit.
CREATE OR REPLACE FUNCTION org_asset_unit_at(selected_org UUID,selected_asset UUID,instant TIMESTAMPTZ) RETURNS UUID
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT COALESCE((SELECT p.unit_id FROM public.org_asset_unit_periods p WHERE p.org_id=a.org_id AND p.asset_id=a.id
  AND p.valid_from<=instant AND(p.valid_to IS NULL OR instant<p.valid_to)),a.unit_id)
 FROM public.org_assets a WHERE a.org_id=selected_org AND a.id=selected_asset
$$;

-- The row identity is the operation that asked for it. The asset, unit and
-- cost centre are proven by the periods written in the same transaction, so
-- the fail-closed usage sources of 000206 need no new exception.
CREATE TABLE org_asset_transfers(
 org_id UUID NOT NULL,
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 asset_id UUID NOT NULL,
 sequence BIGINT NOT NULL CHECK(sequence>=1),
 unit_id UUID NOT NULL,
 cost_centre_id UUID,
 effective_at TIMESTAMPTZ NOT NULL CHECK(isfinite(effective_at) AND effective_at>='0001-01-01 00:00:00+00'::timestamptz AND effective_at<'10000-01-01 00:00:00+00'::timestamptz),
 reason TEXT NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 request_hash TEXT NOT NULL CHECK(request_hash~'^[a-f0-9]{64}$'),
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 cancel_operation_id UUID,
 cancel_request_hash TEXT CHECK(cancel_request_hash~'^[a-f0-9]{64}$'),
 cancelled_by UUID,
 cancelled_at TIMESTAMPTZ,
 cancel_reason TEXT NOT NULL DEFAULT '' CHECK(cancel_reason='' OR org_asset_text_valid(cancel_reason,280,true)),
 PRIMARY KEY(org_id,id),
 CONSTRAINT org_asset_transfers_order UNIQUE(org_id,asset_id,sequence),
 CONSTRAINT org_asset_transfers_cancel_once UNIQUE(org_id,cancel_operation_id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,cancel_operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,cancelled_by) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_asset_transfers_cancel_shape CHECK((cancelled_at IS NULL)=(cancel_operation_id IS NULL) AND(cancelled_at IS NULL)=(cancelled_by IS NULL)
  AND(cancelled_at IS NULL)=(cancel_request_hash IS NULL) AND(cancelled_at IS NOT NULL OR cancel_reason=''))
);
ALTER TABLE org_asset_transfers ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_asset_transfers FORCE ROW LEVEL SECURITY;
CREATE POLICY org_asset_transfers_scope ON org_asset_transfers
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_asset_transfers FROM PUBLIC;

-- Insert: next in order, later than every transfer still standing. Update:
-- only withdrawing the last one, once, before its instant. Never delete.
CREATE FUNCTION org_asset_transfer_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE asset_state TEXT;last_sequence BIGINT;last_instant TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept transfers';END IF;
 IF TG_OP='INSERT' THEN
  SELECT state INTO asset_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  IF asset_state NOT IN('ACTIVE','INACTIVE') THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='asset does not accept a transfer';END IF;
  SELECT COALESCE(max(sequence),0),max(effective_at) FILTER(WHERE cancelled_at IS NULL) INTO last_sequence,last_instant FROM public.org_asset_transfers WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id;
  IF NEW.sequence<>last_sequence+1 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='another transfer was recorded';END IF;
  IF NEW.effective_at<=last_instant THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='transfer precedes the last one';END IF;
  IF NEW.cancelled_at IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial transfer';END IF;
  NEW.recorded_at=clock_timestamp();
  RETURN NEW;
 END IF;
 IF OLD.cancelled_at IS NOT NULL OR OLD.effective_at<=clock_timestamp()
  OR EXISTS(SELECT 1 FROM public.org_asset_transfers t WHERE t.org_id=OLD.org_id AND t.asset_id=OLD.asset_id AND t.sequence>OLD.sequence AND t.cancelled_at IS NULL)
  OR ROW(NEW.org_id,NEW.id,NEW.asset_id,NEW.sequence,NEW.unit_id,NEW.cost_centre_id,NEW.effective_at,NEW.reason,NEW.request_hash,NEW.actor_membership_id,NEW.recorded_at)
   IS DISTINCT FROM ROW(OLD.org_id,OLD.id,OLD.asset_id,OLD.sequence,OLD.unit_id,OLD.cost_centre_id,OLD.effective_at,OLD.reason,OLD.request_hash,OLD.actor_membership_id,OLD.recorded_at)
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='transfer is in effect or immutable';END IF;
 IF NEW.cancel_operation_id IS NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='transfer cancellation source unavailable';END IF;
 NEW.cancelled_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_asset_transfer_write BEFORE INSERT OR UPDATE ON org_asset_transfers FOR EACH ROW EXECUTE FUNCTION org_asset_transfer_guard();
CREATE TRIGGER org_asset_transfers_keep BEFORE DELETE OR TRUNCATE ON org_asset_transfers FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();

-- The periods move with the row, whoever writes it. A side that does not
-- change keeps its open period.
CREATE FUNCTION org_asset_transfer_effect() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE current_unit UUID;current_centre UUID;
BEGIN
 IF TG_OP='UPDATE' THEN
  DELETE FROM public.org_asset_unit_periods WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_from=NEW.effective_at;
  UPDATE public.org_asset_unit_periods SET valid_to=NULL WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to=NEW.effective_at;
  DELETE FROM public.org_asset_cost_centre_periods WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_from=NEW.effective_at;
  UPDATE public.org_asset_cost_centre_periods SET valid_to=NULL WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to=NEW.effective_at;
  RETURN NULL;
 END IF;
 SELECT unit_id INTO current_unit FROM public.org_asset_unit_periods WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to IS NULL AND valid_from<NEW.effective_at;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='transfer precedes the first allocation';END IF;
 SELECT cost_centre_id INTO current_centre FROM public.org_asset_cost_centre_periods WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to IS NULL AND valid_from<NEW.effective_at;
 IF current_unit=NEW.unit_id AND current_centre IS NOT DISTINCT FROM NEW.cost_centre_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='transfer changes nothing';END IF;
 IF current_unit<>NEW.unit_id THEN
  UPDATE public.org_asset_unit_periods SET valid_to=NEW.effective_at WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to IS NULL;
  INSERT INTO public.org_asset_unit_periods(org_id,asset_id,unit_id,valid_from) VALUES(NEW.org_id,NEW.asset_id,NEW.unit_id,NEW.effective_at);
 END IF;
 IF current_centre IS DISTINCT FROM NEW.cost_centre_id THEN
  UPDATE public.org_asset_cost_centre_periods SET valid_to=NEW.effective_at WHERE org_id=NEW.org_id AND asset_id=NEW.asset_id AND valid_to IS NULL;
  IF NEW.cost_centre_id IS NOT NULL THEN
   INSERT INTO public.org_asset_cost_centre_periods(org_id,asset_id,cost_centre_id,valid_from) VALUES(NEW.org_id,NEW.asset_id,NEW.cost_centre_id,NEW.effective_at);
  END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER org_asset_transfer_effect AFTER INSERT OR UPDATE ON org_asset_transfers FOR EACH ROW EXECUTE FUNCTION org_asset_transfer_effect();

-- The 000206 period guards, with one addition: a boundary still in the future
-- can be withdrawn. What has already applied stays immutable.
CREATE OR REPLACE FUNCTION org_asset_unit_period_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 IF TG_OP='UPDATE' THEN
  -- B-BR-EMP-677: an end that has not arrived may be withdrawn with its transfer.
  IF NOT(OLD.valid_to IS NULL AND NEW.valid_to IS NOT NULL OR OLD.valid_to>clock_timestamp() AND NEW.valid_to IS NULL) OR ROW(NEW.org_id,NEW.asset_id,NEW.unit_id,NEW.valid_from,NEW.recorded_at) IS DISTINCT FROM ROW(OLD.org_id,OLD.asset_id,OLD.unit_id,OLD.valid_from,OLD.recorded_at)
  THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='asset allocation history is immutable';END IF;
  PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept allocation changes';END IF;
  RETURN NEW;
 END IF;
 PERFORM public.org_unit_admit(NEW.org_id,NEW.unit_id);
 PERFORM public.org_asset_period_source(NEW.org_id,NEW.asset_id,NEW.valid_from);
 NEW.recorded_at=clock_timestamp();RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION org_asset_cost_centre_period_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 IF TG_OP='UPDATE' THEN
  -- B-BR-EMP-677: an end that has not arrived may be withdrawn with its transfer.
  IF NOT(OLD.valid_to IS NULL AND NEW.valid_to IS NOT NULL OR OLD.valid_to>clock_timestamp() AND NEW.valid_to IS NULL) OR ROW(NEW.org_id,NEW.asset_id,NEW.cost_centre_id,NEW.valid_from,NEW.recorded_at) IS DISTINCT FROM ROW(OLD.org_id,OLD.asset_id,OLD.cost_centre_id,OLD.valid_from,OLD.recorded_at)
  THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='asset allocation history is immutable';END IF;
  PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept allocation changes';END IF;
  RETURN NEW;
 END IF;
 PERFORM public.org_cost_centre_admit(NEW.org_id,NEW.cost_centre_id);
 PERFORM public.org_asset_period_source(NEW.org_id,NEW.asset_id,NEW.valid_from);
 NEW.recorded_at=clock_timestamp();RETURN NEW;
END $$;
CREATE FUNCTION org_asset_period_withdraw() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF OLD.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 IF OLD.valid_from<=clock_timestamp() OR OLD.valid_to IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='asset allocation history is immutable';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=OLD.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept allocation changes';END IF;
 RETURN OLD;
END $$;
DROP TRIGGER org_asset_unit_periods_immutable ON org_asset_unit_periods;
DROP TRIGGER org_asset_cost_centre_periods_immutable ON org_asset_cost_centre_periods;
CREATE TRIGGER org_asset_unit_periods_immutable BEFORE TRUNCATE ON org_asset_unit_periods FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
CREATE TRIGGER org_asset_cost_centre_periods_immutable BEFORE TRUNCATE ON org_asset_cost_centre_periods FOR EACH STATEMENT EXECUTE FUNCTION org_asset_keep_history();
CREATE TRIGGER org_asset_unit_period_withdraw BEFORE DELETE ON org_asset_unit_periods FOR EACH ROW EXECUTE FUNCTION org_asset_period_withdraw();
CREATE TRIGGER org_asset_cost_centre_period_withdraw BEFORE DELETE ON org_asset_cost_centre_periods FOR EACH ROW EXECUTE FUNCTION org_asset_period_withdraw();
CREATE OR REPLACE FUNCTION org_asset_unit_chain_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE selected_org UUID;selected_asset UUID;asset_state TEXT;initial TIMESTAMPTZ;
BEGIN
 IF TG_OP='DELETE' THEN selected_org=OLD.org_id;selected_asset=OLD.asset_id;
 ELSIF TG_TABLE_NAME='org_assets' THEN selected_org=NEW.org_id;selected_asset=NEW.id;
 ELSE selected_org=NEW.org_id;selected_asset=NEW.asset_id;END IF;
 SELECT state INTO asset_state FROM public.org_assets WHERE org_id=selected_org AND id=selected_asset;
 IF NOT FOUND THEN RETURN NULL;END IF;
 IF asset_state='DRAFT' THEN
  IF EXISTS(SELECT 1 FROM public.org_asset_unit_periods WHERE org_id=selected_org AND asset_id=selected_asset) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset unit allocation history incomplete';END IF;
  RETURN NULL;
 END IF;
 SELECT min(started_at) INTO initial FROM public.org_asset_unit_allocations WHERE org_id=selected_org AND asset_id=selected_asset;
 IF initial IS NULL
  OR(SELECT count(*) FROM public.org_asset_unit_periods WHERE org_id=selected_org AND asset_id=selected_asset AND valid_to IS NULL)<>1
  OR(SELECT min(valid_from) FROM public.org_asset_unit_periods WHERE org_id=selected_org AND asset_id=selected_asset) IS DISTINCT FROM initial
  OR EXISTS(SELECT 1 FROM public.org_asset_unit_periods p WHERE p.org_id=selected_org AND p.asset_id=selected_asset AND p.valid_to IS NOT NULL
   AND NOT EXISTS(SELECT 1 FROM public.org_asset_unit_periods q WHERE q.org_id=p.org_id AND q.asset_id=p.asset_id AND q.valid_from=p.valid_to))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset unit allocation history incomplete';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_asset_unit_periods_withdrawn AFTER DELETE ON org_asset_unit_periods DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_asset_unit_chain_complete();

-- The 000201 asset guard and the 000218 held-reading source, reading the
-- current unit and the unit at the observation from the periods.
CREATE OR REPLACE FUNCTION org_asset_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE selected_org UUID;root_state TEXT;usage JSONB;lifecycle BOOLEAN;
BEGIN
 selected_org=CASE WHEN TG_OP='DELETE' THEN OLD.org_id ELSE NEW.org_id END;
 IF selected_org IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 SELECT state INTO root_state FROM public.organizations WHERE org_id=selected_org AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF root_state NOT IN('PENDING_SETUP','ACTIVE') THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept asset changes';END IF;
 IF TG_OP='DELETE' THEN
  IF OLD.state<>'DRAFT' THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset is not an unused draft';END IF;
  usage=public.org_asset_current_usage(OLD.org_id,OLD.id);
  IF (usage->>'readings')::bigint<>0 OR(usage->>'operations')::bigint<>0 THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset is not an unused draft';END IF;
  RETURN OLD;
 END IF;
 IF NEW.fleet_key IS DISTINCT FROM public.org_asset_identifier(NEW.fleet_number,false) OR NEW.plate_key IS DISTINCT FROM public.org_asset_identifier(NEW.plate,true) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset identifier projection mismatch';END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.state<>'DRAFT' OR NEW.revision<>1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='assets start as draft';END IF;
  IF NEW.acquired_at IS NOT NULL OR NEW.acquired_submicro<>0 OR NEW.disposal_kind IS NOT NULL OR NEW.disposed_at IS NOT NULL OR NEW.disposed_submicro<>0 OR NEW.disposal_reason IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset lifecycle data starts empty';END IF;
  NEW.created_at=clock_timestamp();NEW.updated_at=NEW.created_at;
 ELSE
  IF NEW.org_id<>OLD.org_id OR NEW.id<>OLD.id OR OLD.revision=9223372036854775807 OR NEW.revision<>OLD.revision+1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid asset identity or revision';END IF;
  IF OLD.state='ARCHIVED' THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='archived asset is terminal';END IF;
  lifecycle=NEW.state IS DISTINCT FROM OLD.state;
  IF lifecycle AND NOT((OLD.state='DRAFT' AND NEW.state='ACTIVE') OR(OLD.state='ACTIVE' AND NEW.state='INACTIVE') OR(OLD.state='INACTIVE' AND NEW.state='ACTIVE')
   OR(OLD.state IN('ACTIVE','INACTIVE') AND NEW.state='DISPOSED') OR(OLD.state='DISPOSED' AND NEW.state IN('INACTIVE','ARCHIVED'))) THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset transition unavailable';END IF;
  IF (lifecycle AND OLD.state<>'DRAFT' OR OLD.state IN('INACTIVE','DISPOSED'))
   AND ROW(NEW.kind,NEW.category_id,NEW.name,NEW.fleet_number,NEW.plate,NEW.serial_number,NEW.fleet_key,NEW.plate_key,NEW.usage_basis,NEW.unit_id) IS DISTINCT FROM ROW(OLD.kind,OLD.category_id,OLD.name,OLD.fleet_number,OLD.plate,OLD.serial_number,OLD.fleet_key,OLD.plate_key,OLD.usage_basis,OLD.unit_id)
  THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset lifecycle command keeps its profile';END IF;
  IF ROW(NEW.disposal_kind,NEW.disposed_at,NEW.disposed_submicro,NEW.disposal_reason) IS DISTINCT FROM ROW(OLD.disposal_kind,OLD.disposed_at,OLD.disposed_submicro,OLD.disposal_reason)
   AND NOT((lifecycle AND NEW.state='DISPOSED') OR(OLD.state='DISPOSED' AND NEW.state='INACTIVE')) THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset disposal changes only by command';END IF;
  IF lifecycle AND NEW.state='DISPOSED' AND((NEW.disposed_at,NEW.disposed_submicro)>(clock_timestamp(),0)
   OR(NEW.acquired_at IS NOT NULL AND(NEW.disposed_at,NEW.disposed_submicro)<(NEW.acquired_at,NEW.acquired_submicro))) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid asset disposal instant';END IF;
  IF ROW(NEW.acquired_at,NEW.acquired_submicro) IS DISTINCT FROM ROW(OLD.acquired_at,OLD.acquired_submicro) THEN
   IF lifecycle OR NEW.state NOT IN('DRAFT','ACTIVE','INACTIVE') OR NEW.acquired_at IS NULL THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset acquisition changes only by command';END IF;
   IF (NEW.acquired_at,NEW.acquired_submicro)>(clock_timestamp(),0) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid asset acquisition instant';END IF;
  END IF;
  IF NEW.kind<>OLD.kind THEN
   usage=public.org_asset_current_usage(OLD.org_id,OLD.id);
   IF (usage->>'readings')::bigint<>0 OR(usage->>'operations')::bigint<>0 THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='asset kind fixed by accepted operation';END IF;
  END IF;
  IF NEW.state='ACTIVE' AND NEW.kind<>'IMPLEMENT' THEN
   IF NOT EXISTS(SELECT 1 FROM public.org_asset_tanks WHERE org_id=NEW.org_id AND asset_id=NEW.id) OR NOT EXISTS(SELECT 1 FROM public.org_meters WHERE org_id=NEW.org_id AND asset_id=NEW.id AND (installed_at,installed_submicro)<=(clock_timestamp(),0) AND removed_at IS NULL) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset activation evidence incomplete';END IF;
  END IF;
  IF OLD.state='ACTIVE' AND NEW.unit_id IS DISTINCT FROM OLD.unit_id THEN RAISE EXCEPTION USING ERRCODE='P7903',MESSAGE='active asset unit change unavailable';END IF;
  IF NEW.state='ACTIVE' AND OLD.state IN('DRAFT','INACTIVE') THEN
   PERFORM public.org_unit_admit(NEW.org_id,CASE WHEN OLD.state='DRAFT' THEN NEW.unit_id ELSE public.org_asset_unit_at(NEW.org_id,NEW.id,clock_timestamp()) END);
  END IF;
  NEW.created_at=OLD.created_at;NEW.updated_at=clock_timestamp();
 END IF;
 -- An out-of-service asset may keep a unit that was archived after it left
 -- service; DRAFT and ACTIVE keep the original active-unit requirement.
 -- After a transfer the current period, not the activation unit, answers.
 IF NEW.unit_id IS NOT NULL AND NEW.state IN('DRAFT','ACTIVE') AND NOT EXISTS(SELECT 1 FROM public.org_units WHERE org_id=NEW.org_id AND state='ACTIVE'
  AND id=CASE WHEN TG_OP='INSERT' OR NEW.state='DRAFT' THEN NEW.unit_id ELSE public.org_asset_unit_at(NEW.org_id,NEW.id,clock_timestamp()) END) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='active private reference not found';END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION org_meter_held_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE o public.org_sync_operations%ROWTYPE;i public.org_sync_review_items%ROWTYPE;m public.org_meters%ROWTYPE;s public.org_meter_segments%ROWTYPE;actual_unit UUID;disposal_at TIMESTAMPTZ;disposal_sub SMALLINT;late_end TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 SELECT * INTO i FROM public.org_sync_review_items WHERE org_id=NEW.org_id AND id=NEW.review_item_id AND operation_id=NEW.operation_id;
 IF NOT FOUND OR i.operation_type<>'meter.reading.record' OR i.operation_schema<>1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held meter intent unavailable';END IF;
 SELECT * INTO o FROM public.org_sync_operations WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id;
 IF NOT FOUND OR o.entity_type<>'meter_reading' OR o.entity_id<>NEW.reading_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held meter source unavailable';END IF;
 IF i.code='ACCESS_ENDED_BEFORE_RECEIPT' THEN
  SELECT l.ended_at INTO late_end FROM public.org_sync_late_end(o.org_id,o.membership_id,o.enrollment_id,o.owner_account_id) l;
  IF NOT FOUND OR late_end IS NULL OR NOT EXISTS(SELECT 1 FROM public.org_memberships p WHERE p.org_id=o.org_id AND p.id=o.membership_id AND p.employee_id=i.author_employee_id)
   OR NOT(o.claimed_at<late_end OR NEW.occurred_at<late_end)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held meter source unavailable';END IF;
 ELSIF NOT EXISTS(SELECT 1 FROM public.org_device_enrollments e JOIN public.org_memberships p ON(p.org_id,p.id)=(e.org_id,e.membership_id) WHERE e.org_id=o.org_id AND e.id=o.enrollment_id AND e.membership_id=o.membership_id AND e.state='ENROLLED' AND p.state='ACTIVE' AND p.account_id=o.owner_account_id AND p.employee_id=i.author_employee_id)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held meter source unavailable';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 -- The held fact reserves its reading identity; it cannot claim an applied one.
 IF EXISTS(SELECT 1 FROM public.org_meter_readings WHERE org_id=NEW.org_id AND(id=NEW.reading_id OR operation_id=NEW.operation_id)) THEN RAISE EXCEPTION USING ERRCODE='23505',CONSTRAINT='org_meter_readings_pkey',MESSAGE='meter reading identity unavailable';END IF;
 SELECT public.org_asset_unit_at(org_id,id,NEW.occurred_at),disposed_at,disposed_submicro INTO actual_unit,disposal_at,disposal_sub FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND OR NEW.unit_id IS DISTINCT FROM actual_unit THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held meter context unavailable';END IF;
 IF i.code='ASSET_UNAVAILABLE' AND(disposal_at IS NULL OR(NEW.occurred_at,NEW.occurred_submicro)<(disposal_at,disposal_sub)) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held asset unavailability unproven';END IF;
 SELECT * INTO m FROM public.org_meters WHERE org_id=NEW.org_id AND id=NEW.meter_id AND asset_id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private meter not found';END IF;
 SELECT * INTO s FROM public.org_meter_segments WHERE org_id=NEW.org_id AND id=NEW.segment_id AND meter_id=NEW.meter_id;
 IF NOT FOUND OR(NEW.occurred_at,NEW.occurred_submicro)<(m.installed_at,m.installed_submicro) OR(m.removed_at IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>=(m.removed_at,m.removed_submicro))
 OR(NEW.occurred_at,NEW.occurred_submicro)<(s.opened_at,s.opened_submicro) OR(s.closed_at IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>=(s.closed_at,s.closed_submicro))
 OR NEW.value>(CASE m.kind WHEN 'ODOMETER' THEN 1000000000000 ELSE 3600000000 END) OR(m.modulus IS NOT NULL AND NEW.value>=m.modulus)
 OR NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=NEW.entry_zone)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid held meter observation';END IF;
 RETURN NEW;
END $$;
