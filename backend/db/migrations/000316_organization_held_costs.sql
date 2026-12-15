-- B-BR-EMP-637, EDR-401. A fueling or direct expense that the company may
-- still owe keeps its canonical signed operation until one reviewer accepts
-- or refuses it. A held cost is never a fueling, an expense, a reading, a
-- budget use or a review entry. Accepting stores the original fact through the
-- ordinary insert with its original receipt; the record stays SUBMITTED.

CREATE TABLE org_held_costs (
    org_id UUID NOT NULL,
    review_item_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('fueling','expense')),
    entity_id UUID NOT NULL,
    asset_id UUID NOT NULL,
    canonical_operation BYTEA NOT NULL CHECK (octet_length(canonical_operation) BETWEEN 1 AND 8192),
    PRIMARY KEY (org_id,review_item_id),
    UNIQUE (org_id,operation_id),
    UNIQUE (org_id,entity_type,entity_id),
    FOREIGN KEY (org_id,review_item_id,operation_id) REFERENCES org_sync_review_items(org_id,id,operation_id),
    FOREIGN KEY (org_id,asset_id) REFERENCES org_assets(org_id,id)
);
ALTER TABLE org_held_costs ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_held_costs FORCE ROW LEVEL SECURITY;
CREATE POLICY org_held_costs_scope ON org_held_costs
    USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_held_costs_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_held_costs
    FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();
REVOKE ALL ON org_held_costs FROM PUBLIC;
CREATE INDEX org_held_costs_asset_lookup ON org_held_costs(org_id,asset_id);

-- Every owner that retains one signed cost operation.
CREATE FUNCTION org_held_cost(selected_org UUID,selected_operation UUID)
 RETURNS TABLE(review_item_id UUID,entity_type TEXT,entity_id UUID,asset_id UUID,canonical_operation BYTEA)
 LANGUAGE SQL VOLATILE SET search_path=pg_catalog AS $$
 SELECT c.review_item_id,c.entity_type,c.entity_id,c.asset_id,c.canonical_operation FROM public.org_held_costs c
  WHERE (c.org_id,c.operation_id)=(selected_org,selected_operation)
 UNION ALL
 SELECT f.review_item_id,'fueling',f.fueling_id,f.asset_id,f.canonical_operation FROM public.org_held_fuelings f
  WHERE (f.org_id,f.operation_id)=(selected_org,selected_operation)
 UNION ALL
 SELECT t.review_item_id,t.entity_type,t.entity_id,t.asset_id,t.canonical_operation FROM public.org_trip_orphan_costs t
  WHERE (t.org_id,t.operation_id)=(selected_org,selected_operation)
$$;

-- The original receipt of one accepted held cost, or NULL. An ordinary
-- insert has no review receipt and reads no review table.
CREATE FUNCTION org_held_cost_receipt(selected_org UUID,selected_operation UUID,selected_type TEXT,selected_entity UUID) RETURNS TIMESTAMPTZ
 LANGUAGE plpgsql VOLATILE SET search_path=pg_catalog AS $$
DECLARE received TIMESTAMPTZ;
BEGIN
 SELECT a.received_at INTO received FROM public.org_sync_acknowledgements a
  WHERE (a.org_id,a.operation_id,a.result)=(selected_org,selected_operation,'ACCEPTED_FOR_REVIEW');
 IF NOT FOUND THEN RETURN NULL;END IF;
 IF EXISTS(SELECT 1 FROM public.org_held_cost(selected_org,selected_operation) h
  JOIN public.org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(selected_org,h.review_item_id)
  WHERE h.entity_type=selected_type AND h.entity_id=selected_entity AND z.outcome='ACCEPTED' AND z.entity_revision=1) THEN RETURN received;END IF;
 RETURN NULL;
END $$;

CREATE FUNCTION org_held_cost_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE o public.org_sync_operations%ROWTYPE;code TEXT;employee UUID;raw JSONB;disposal TIMESTAMPTZ;current_source BOOLEAN;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 SELECT i.code,i.author_employee_id INTO code,employee FROM public.org_sync_review_items i
  JOIN public.org_sync_operations x USING(org_id,operation_id,operation_type,operation_schema,payload_digest)
  WHERE (i.org_id,i.id,i.operation_id)=(NEW.org_id,NEW.review_item_id,NEW.operation_id) AND i.operation_schema=1;
 IF NOT FOUND OR code NOT IN('ACCESS_ENDED_BEFORE_RECEIPT','ORG_SUSPENDED_GRACE','PLAN_CHANGED','PERMISSION_CHANGED','ASSET_UNAVAILABLE')
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost source unavailable';END IF;
 SELECT * INTO o FROM public.org_sync_operations WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id;
 SELECT m.state='ACTIVE' AND d.state='ENROLLED' INTO current_source FROM public.org_memberships m
  JOIN public.org_device_enrollments d ON(d.org_id,d.membership_id)=(m.org_id,m.id)
  WHERE (m.org_id,m.id,m.account_id,m.employee_id,d.id)=(o.org_id,o.membership_id,o.owner_account_id,employee,o.enrollment_id);
 -- The late and state intake guards prove their own codes from history; a
 -- current member's changed rights or disposed asset need a current device.
 IF NOT FOUND OR o.operation_type<>NEW.entity_type||'.submit' OR o.entity_type<>NEW.entity_type OR o.entity_id<>NEW.entity_id
 OR(NOT current_source AND code<>'ACCESS_ENDED_BEFORE_RECEIPT')
 OR EXISTS(SELECT 1 FROM public.org_fuelings f WHERE f.org_id=NEW.org_id AND(f.operation_id=NEW.operation_id OR(NEW.entity_type='fueling' AND f.id=NEW.entity_id)))
 OR EXISTS(SELECT 1 FROM public.org_expenses e WHERE e.org_id=NEW.org_id AND(e.operation_id=NEW.operation_id OR(NEW.entity_type='expense' AND e.id=NEW.entity_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost source unavailable';END IF;
 SELECT disposed_at INTO disposal FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 raw=convert_from(NEW.canonical_operation,'UTF8')::jsonb;
 IF (raw->>'org_id',raw->>'operation_id',raw->>'owner_account_id',raw->>'api_origin',raw->>'membership_id',raw->>'enrollment_id',
     raw->>'type',raw->>'operation_schema',raw->'entity'->>'type',raw->'entity'->>'id',raw->>'payload_digest',raw->'payload'->>'asset_id')
    IS DISTINCT FROM (NEW.org_id::text,NEW.operation_id::text,o.owner_account_id::text,o.api_origin,o.membership_id::text,o.enrollment_id::text,
     o.operation_type,'1',NEW.entity_type,NEW.entity_id::text,o.payload_digest,NEW.asset_id::text)
 OR raw->>'occurred_at' IS NULL
 OR(code='ASSET_UNAVAILABLE' AND(disposal IS NULL OR(raw->>'occurred_at')::timestamptz<disposal))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost proof unavailable';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_held_cost_source BEFORE INSERT ON org_held_costs
    FOR EACH ROW EXECUTE FUNCTION org_held_cost_source();
CREATE CONSTRAINT TRIGGER org_held_cost_complete AFTER INSERT ON org_held_costs
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_sync_review_complete();

ALTER FUNCTION org_sync_review_source_valid(UUID,UUID,TEXT,BIGINT) RENAME TO org_sync_review_source_through_315;
CREATE OR REPLACE FUNCTION org_sync_review_source_valid(org UUID,review UUID,owner_type TEXT,owner_schema BIGINT) RETURNS BOOLEAN
 LANGUAGE plpgsql VOLATILE SET search_path=pg_catalog AS $$
BEGIN
 IF owner_schema=1 AND owner_type IN('fueling.submit','expense.submit') AND EXISTS(
   SELECT 1 FROM public.org_sync_review_items i
   JOIN public.org_held_costs h ON(h.org_id,h.review_item_id,h.operation_id)=(i.org_id,i.id,i.operation_id)
   JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.result,a.code,a.review_proof_version)
      =(i.org_id,i.operation_id,i.id,i.acknowledgement_result,i.code,i.proof_version)
   WHERE i.org_id=org AND i.id=review AND i.operation_type=owner_type AND i.operation_schema=owner_schema
     AND owner_type=h.entity_type||'.submit') THEN RETURN true;END IF;
 RETURN public.org_sync_review_source_through_315(org,review,owner_type,owner_schema);
END $$;

-- One decision per held item (B-BR-EMP-637). A held correction or
-- cancellation names a record that moved on, so it can only be refused.

CREATE OR REPLACE FUNCTION org_sync_review_resolution_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE i public.org_sync_review_items%ROWTYPE;o public.org_sync_operations%ROWTYPE;h public.org_meter_held_readings%ROWTYPE;s public.org_trip_held_starts%ROWTYPE;
 j JSONB;employee UUID;author UUID;driver UUID;raw JSONB;received TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND state='ACTIVE' AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept review decisions';END IF;
 SELECT * INTO i FROM public.org_sync_review_items WHERE org_id=NEW.org_id AND id=NEW.review_item_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private review not found';END IF;
 SELECT * INTO o FROM public.org_sync_operations WHERE org_id=i.org_id AND operation_id=i.operation_id;
 IF i.operation_type='meter.reading.record' THEN
  SELECT * INTO h FROM public.org_meter_held_readings WHERE org_id=i.org_id AND review_item_id=i.id;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';END IF;
  IF NEW.outcome='ACCEPTED' AND NEW.reading_id IS DISTINCT FROM h.reading_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review applied reading unavailable';END IF;
 ELSIF i.operation_type='trip.start' THEN
  SELECT * INTO s FROM public.org_trip_held_starts WHERE org_id=i.org_id AND review_item_id=i.id AND operation_id=i.operation_id;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';END IF;
  IF NEW.outcome='ACCEPTED' AND NEW.reading_id IS DISTINCT FROM s.reading_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review applied reading unavailable';END IF;
  driver=public.org_sync_review_employee_canonical(s.org_id,s.driver_employee_id);
  IF driver IS NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reviewer source unavailable';END IF;
 ELSIF i.operation_type IN('trip.finish','trip.event.record','trip.submit','trip.pause','trip.resume','trip.cancel') THEN
  IF NOT((i.operation_type='trip.finish' AND EXISTS(SELECT 1 FROM public.org_trip_held_finishes x WHERE x.org_id=i.org_id AND x.review_item_id=i.id AND x.operation_id=i.operation_id))
  OR(i.operation_type='trip.event.record' AND EXISTS(SELECT 1 FROM public.org_trip_held_events x WHERE x.org_id=i.org_id AND x.review_item_id=i.id AND x.operation_id=i.operation_id))
  OR(i.operation_type='trip.submit' AND EXISTS(SELECT 1 FROM public.org_trip_held_submissions x WHERE x.org_id=i.org_id AND x.review_item_id=i.id AND x.operation_id=i.operation_id))
  OR(i.operation_type IN('trip.pause','trip.resume','trip.cancel') AND EXISTS(SELECT 1 FROM public.org_trip_held_transitions x WHERE x.org_id=i.org_id AND x.review_item_id=i.id AND x.operation_id=i.operation_id)))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';END IF;
  IF NEW.outcome<>'REFUSED' OR NEW.reading_id IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held trip fact can only be refused';END IF;
 ELSIF i.operation_type IN('fueling.submit','expense.submit') THEN
  SELECT convert_from(c.canonical_operation,'UTF8')::jsonb->'payload' INTO raw FROM public.org_held_cost(i.org_id,i.operation_id) c
  WHERE c.review_item_id=i.id AND i.operation_type=c.entity_type||'.submit';
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';END IF;
  IF NEW.outcome='ACCEPTED' AND NEW.reading_id IS DISTINCT FROM(raw->'reading'->>'reading_id')::uuid THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review applied reading unavailable';END IF;
  IF i.operation_type='fueling.submit' THEN
   driver=public.org_sync_review_employee_canonical(i.org_id,(raw->>'responsible_employee_id')::uuid);
   IF driver IS NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reviewer source unavailable';END IF;
  END IF;
 ELSIF i.operation_type IN('fueling.correct','fueling.cancel') THEN
  IF NOT EXISTS(SELECT 1 FROM public.org_fueling_change_holds x WHERE(x.org_id,x.review_item_id,x.operation_id)=(i.org_id,i.id,i.operation_id))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';END IF;
  IF NEW.outcome<>'REFUSED' OR NEW.reading_id IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held fueling change can only be refused';END IF;
 ELSE
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='actual held review source unavailable';
 END IF;
 SELECT public.org_sync_review_employee_canonical(p.org_id,p.employee_id) INTO employee FROM public.org_memberships p JOIN public.company_web_sessions c ON c.id=NEW.reviewer_session_id AND c.account_id=p.account_id
 WHERE p.org_id=NEW.org_id AND p.id=NEW.reviewer_membership_id AND p.account_id=NEW.reviewer_account_id AND p.state='ACTIVE';
 author=public.org_sync_review_employee_canonical(i.org_id,i.author_employee_id);
 IF employee IS NULL OR author IS NULL OR employee IS DISTINCT FROM NEW.reviewer_employee_id THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reviewer source unavailable';END IF;
 IF NEW.reviewer_account_id=o.owner_account_id OR NEW.reviewer_membership_id=o.membership_id OR employee=author OR(driver IS NOT NULL AND employee=driver) THEN RAISE EXCEPTION USING ERRCODE='P9006',MESSAGE='self review is not allowed';END IF;
 SELECT a.received_at INTO received FROM public.org_sync_acknowledgements a WHERE a.org_id=i.org_id AND a.operation_id=i.operation_id AND a.review_item_id=i.id AND a.review_proof_version=i.proof_version;
 IF NOT FOUND OR NEW.resolved_at<received OR NEW.resolved_at>clock_timestamp() THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review decision time unavailable';END IF;
 j=convert_from(NEW.canonical_resolution,'UTF8')::jsonb;
 IF jsonb_typeof(j)<>'object' OR NOT(j ?& ARRAY['schema_version','operation_id','payload_digest','review_item_id','resolution_id','review_revision','outcome','reason','resolved_at','entity_revision'])
 OR j-ARRAY['schema_version','operation_id','payload_digest','review_item_id','resolution_id','review_revision','outcome','reason','resolved_at','entity_revision']<>'{}'::jsonb
 OR j->'schema_version' IS DISTINCT FROM '1'::jsonb OR j->>'operation_id' IS DISTINCT FROM o.operation_id::text OR j->>'payload_digest' IS DISTINCT FROM o.payload_digest
 OR j->>'review_item_id' IS DISTINCT FROM i.id::text OR j->>'resolution_id' IS DISTINCT FROM NEW.id::text OR j->'review_revision' IS DISTINCT FROM '2'::jsonb
 OR j->>'outcome' IS DISTINCT FROM NEW.outcome OR j->>'reason' IS DISTINCT FROM NEW.reason OR(j->>'resolved_at')::timestamptz IS DISTINCT FROM NEW.resolved_at
 OR j->'entity_revision' IS DISTINCT FROM COALESCE(to_jsonb(NEW.entity_revision),'null'::jsonb)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution source unavailable';END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION org_sync_review_resolution_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE kind TEXT;
BEGIN
 SELECT operation_type INTO kind FROM public.org_sync_review_items WHERE org_id=NEW.org_id AND id=NEW.review_item_id;
 IF NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE a.org_id=NEW.org_id AND a.operation_id=NEW.id AND a.actor_id=NEW.reviewer_account_id AND a.action='offl.review.resolved' AND a.target_type='offl.review' AND a.target_id=NEW.review_item_id AND a.request_hash=NEW.request_hash)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';END IF;
 IF NEW.outcome<>'ACCEPTED' THEN RETURN NULL;END IF;
 IF kind='meter.reading.record' THEN
  IF NOT EXISTS(SELECT 1 FROM public.org_meter_readings r JOIN public.org_meter_held_readings h ON(h.org_id,h.review_item_id)=(r.org_id,NEW.review_item_id) JOIN public.org_sync_review_items i ON(i.org_id,i.id)=(h.org_id,h.review_item_id) JOIN public.org_sync_operations o ON(o.org_id,o.operation_id)=(i.org_id,i.operation_id)
  JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id)=(o.org_id,o.operation_id)
  WHERE r.org_id=NEW.org_id AND r.id=NEW.reading_id AND r.review_resolution_id=NEW.id AND r.operation_id=o.operation_id AND r.meter_id=h.meter_id AND r.segment_id=h.segment_id AND r.value=h.value
  AND(r.occurred_at,r.occurred_submicro)=(h.occurred_at,h.occurred_submicro) AND r.author_membership_id=o.membership_id AND r.capture_kind='ENROLLED_DEVICE' AND r.enrollment_id=o.enrollment_id AND r.received_at=a.received_at)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';END IF;
 ELSIF kind='trip.start' THEN
  IF NOT EXISTS(SELECT 1 FROM public.org_trip_held_starts h JOIN public.org_trips t ON(t.org_id,t.id,t.operation_id)=(h.org_id,h.trip_id,h.operation_id)
  JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id)=(h.org_id,h.operation_id)
  WHERE h.org_id=NEW.org_id AND h.review_item_id=NEW.review_item_id AND t.received_at=a.received_at
  AND((h.reading_id IS NULL AND NEW.reading_id IS NULL) OR EXISTS(SELECT 1 FROM public.org_meter_readings r WHERE r.org_id=h.org_id AND r.id=h.reading_id AND r.id=NEW.reading_id
   AND r.review_resolution_id=NEW.id AND r.operation_id=h.operation_id AND r.origin='TRIP_START' AND r.received_at=a.received_at)))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';END IF;
 ELSIF kind IN('fueling.submit','expense.submit') THEN
  IF NOT EXISTS(SELECT 1 FROM public.org_sync_review_items i CROSS JOIN LATERAL public.org_held_cost(i.org_id,i.operation_id) h
  JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id)=(i.org_id,i.operation_id)
  WHERE i.org_id=NEW.org_id AND i.id=NEW.review_item_id AND h.review_item_id=i.id
  AND((h.entity_type='fueling' AND EXISTS(SELECT 1 FROM public.org_fuelings f WHERE(f.org_id,f.id,f.operation_id,f.received_at)=(i.org_id,h.entity_id,i.operation_id,a.received_at) AND f.reading_id IS NOT DISTINCT FROM NEW.reading_id
    AND(f.reading_id IS NULL OR EXISTS(SELECT 1 FROM public.org_meter_readings r WHERE r.org_id=f.org_id AND r.id=f.reading_id AND r.review_resolution_id=NEW.id AND r.received_at=a.received_at))))
   OR(h.entity_type='expense' AND NEW.reading_id IS NULL AND EXISTS(SELECT 1 FROM public.org_expenses e WHERE(e.org_id,e.id,e.operation_id,e.received_at)=(i.org_id,h.entity_id,i.operation_id,a.received_at)))))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';END IF;
 ELSE
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_sync_effects e JOIN public.org_sync_review_items i ON(i.org_id,i.operation_id)=(e.org_id,e.operation_id) WHERE i.org_id=NEW.org_id AND i.id=NEW.review_item_id AND e.entity_revision=NEW.entity_revision)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='review resolution publication unavailable';END IF;
 RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION org_sync_effect_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM public.org_sync_acknowledgements a WHERE a.org_id=NEW.org_id AND a.operation_id=NEW.operation_id AND a.result='ACCEPTED' AND a.entity_revision=NEW.entity_revision) THEN RETURN NEW;END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_sync_review_items i JOIN public.org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(i.org_id,i.id)
 WHERE i.org_id=NEW.org_id AND i.operation_id=NEW.operation_id AND z.outcome='ACCEPTED' AND z.entity_revision=NEW.entity_revision)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='intake applied effect source unavailable';END IF;
 IF EXISTS(SELECT 1 FROM public.org_sync_review_items i JOIN public.org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(i.org_id,i.id)
 JOIN public.org_meter_held_readings h ON(h.org_id,h.review_item_id)=(i.org_id,i.id) JOIN public.org_meter_readings r ON(r.org_id,r.id,r.review_resolution_id)=(z.org_id,z.reading_id,z.id)
 JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
 WHERE i.org_id=NEW.org_id AND i.operation_id=NEW.operation_id AND z.outcome='ACCEPTED' AND z.entity_revision=NEW.entity_revision AND r.operation_id=i.operation_id AND r.id=h.reading_id) THEN RETURN NEW;END IF;
 IF EXISTS(SELECT 1 FROM public.org_sync_review_items i JOIN public.org_sync_review_resolutions z ON(z.org_id,z.review_item_id)=(i.org_id,i.id)
 JOIN public.org_trip_held_starts h ON(h.org_id,h.review_item_id,h.operation_id)=(i.org_id,i.id,i.operation_id) JOIN public.org_trips t ON(t.org_id,t.id,t.operation_id)=(h.org_id,h.trip_id,h.operation_id)
 JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
 WHERE i.org_id=NEW.org_id AND i.operation_id=NEW.operation_id AND z.outcome='ACCEPTED' AND z.entity_revision=NEW.entity_revision) THEN RETURN NEW;END IF;
 IF EXISTS(SELECT 1 FROM public.org_sync_operations o WHERE(o.org_id,o.operation_id)=(NEW.org_id,NEW.operation_id) AND o.operation_type IN('fueling.submit','expense.submit')
  AND public.org_held_cost_receipt(o.org_id,o.operation_id,o.entity_type,o.entity_id) IS NOT NULL
  AND((o.entity_type='fueling' AND EXISTS(SELECT 1 FROM public.org_fuelings f WHERE(f.org_id,f.id,f.operation_id)=(o.org_id,o.entity_id,o.operation_id)))
   OR(o.entity_type='expense' AND EXISTS(SELECT 1 FROM public.org_expenses e WHERE(e.org_id,e.id,e.operation_id)=(o.org_id,o.entity_id,o.operation_id))))) THEN RETURN NEW;END IF;
 RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='intake applied effect source unavailable';
END $$;

-- An accepted fueling stores its signed reading once, at the original receipt.

CREATE OR REPLACE FUNCTION org_meter_observation_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE m public.org_meters%ROWTYPE;s public.org_meter_segments%ROWTYPE;original_received TIMESTAMPTZ;kind TEXT;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 SELECT * INTO m FROM public.org_meters WHERE org_id=NEW.org_id AND id=NEW.meter_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private meter not found';END IF;
 SELECT * INTO s FROM public.org_meter_segments WHERE org_id=NEW.org_id AND meter_id=NEW.meter_id AND id=NEW.segment_id;
 IF NOT FOUND OR(NEW.occurred_at,NEW.occurred_submicro)<(m.installed_at,m.installed_submicro) OR(m.removed_at IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>=(m.removed_at,m.removed_submicro))
 OR(NEW.occurred_at,NEW.occurred_submicro)<(s.opened_at,s.opened_submicro) OR(s.closed_at IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>=(s.closed_at,s.closed_submicro))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='observation outside meter service interval';END IF;
 IF NEW.value>(CASE m.kind WHEN 'ODOMETER' THEN 1000000000000 ELSE 3600000000 END) OR(m.modulus IS NOT NULL AND NEW.value>=m.modulus)
 OR NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=NEW.entry_zone)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid meter observation';END IF;
 IF NEW.review_resolution_id IS NOT NULL THEN
  SELECT i.operation_type INTO kind FROM public.org_sync_review_resolutions z JOIN public.org_sync_review_items i ON(i.org_id,i.id)=(z.org_id,z.review_item_id)
  WHERE z.org_id=NEW.org_id AND z.id=NEW.review_resolution_id;
  IF kind='trip.start' THEN
   SELECT a.received_at INTO original_received FROM public.org_sync_review_resolutions z JOIN public.org_sync_review_items i ON(i.org_id,i.id)=(z.org_id,z.review_item_id)
   JOIN public.org_trip_held_starts h ON(h.org_id,h.review_item_id,h.operation_id)=(i.org_id,i.id,i.operation_id) JOIN public.org_sync_operations o ON(o.org_id,o.operation_id)=(i.org_id,i.operation_id)
   JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
   WHERE z.org_id=NEW.org_id AND z.id=NEW.review_resolution_id AND z.outcome='ACCEPTED' AND z.reading_id=NEW.id AND NEW.id=h.reading_id
   AND NEW.meter_id=h.meter_id AND NEW.segment_id=h.segment_id AND NEW.value=h.reading_value AND(NEW.occurred_at,NEW.occurred_submicro)=(h.occurred_at,h.occurred_submicro)
   AND NEW.entry_zone=h.entry_zone AND NEW.device_offset_seconds=h.device_offset_seconds AND NEW.operation_id=o.operation_id
   AND NEW.author_membership_id=o.membership_id AND NEW.capture_kind='ENROLLED_DEVICE' AND NEW.enrollment_id=o.enrollment_id AND NEW.web_session_id IS NULL AND NEW.origin='TRIP_START' AND NEW.method='TYPED' AND NEW.state IN('VALID','SUSPECT');
  ELSIF kind='fueling.submit' THEN
   SELECT a.received_at INTO original_received FROM public.org_sync_review_resolutions z JOIN public.org_sync_review_items i ON(i.org_id,i.id)=(z.org_id,z.review_item_id)
   JOIN public.org_sync_operations o ON(o.org_id,o.operation_id)=(i.org_id,i.operation_id)
   JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
   CROSS JOIN LATERAL public.org_held_cost(i.org_id,i.operation_id) h CROSS JOIN LATERAL(SELECT convert_from(h.canonical_operation,'UTF8')::jsonb AS raw) c
   WHERE z.org_id=NEW.org_id AND z.id=NEW.review_resolution_id AND z.outcome='ACCEPTED' AND z.reading_id=NEW.id AND h.review_item_id=i.id AND h.entity_type='fueling' AND h.asset_id=m.asset_id
   AND(c.raw->'payload'->'reading'->>'reading_id',c.raw->'payload'->'reading'->>'meter_id',c.raw->'payload'->'reading'->>'segment_id',c.raw->'payload'->'reading'->>'kind',c.raw->'payload'->'reading'->>'value')
    =(NEW.id::text,NEW.meter_id::text,NEW.segment_id::text,m.kind,NEW.value::text)
   AND c.raw->>'entry_zone'=NEW.entry_zone AND(c.raw->>'device_offset_seconds')::bigint=NEW.device_offset_seconds AND NEW.operation_id=o.operation_id
   AND abs(extract(epoch FROM(c.raw->>'occurred_at')::timestamptz-NEW.occurred_at))<=0.000001
   AND NEW.author_membership_id=o.membership_id AND NEW.capture_kind='ENROLLED_DEVICE' AND NEW.enrollment_id=o.enrollment_id AND NEW.web_session_id IS NULL AND NEW.origin='FUELING' AND NEW.method='TYPED' AND NEW.state IN('VALID','SUSPECT');
  ELSE
   SELECT a.received_at INTO original_received FROM public.org_sync_review_resolutions z JOIN public.org_sync_review_items i ON(i.org_id,i.id)=(z.org_id,z.review_item_id)
   JOIN public.org_meter_held_readings h ON(h.org_id,h.review_item_id)=(i.org_id,i.id) JOIN public.org_sync_operations o ON(o.org_id,o.operation_id)=(i.org_id,i.operation_id)
   JOIN public.org_sync_acknowledgements a ON(a.org_id,a.operation_id,a.review_item_id,a.review_proof_version)=(i.org_id,i.operation_id,i.id,i.proof_version)
   WHERE z.org_id=NEW.org_id AND z.id=NEW.review_resolution_id AND z.outcome='ACCEPTED' AND z.reading_id=NEW.id AND NEW.id=h.reading_id
   AND NEW.meter_id=h.meter_id AND NEW.segment_id=h.segment_id AND NEW.value=h.value AND(NEW.occurred_at,NEW.occurred_submicro)=(h.occurred_at,h.occurred_submicro)
   AND NEW.entry_zone=h.entry_zone AND NEW.device_offset_seconds=h.device_offset_seconds AND NEW.operation_id=o.operation_id AND NEW.request_hash=h.request_hash
   AND NEW.author_membership_id=o.membership_id AND NEW.capture_kind='ENROLLED_DEVICE' AND NEW.enrollment_id=o.enrollment_id AND NEW.web_session_id IS NULL AND NEW.origin=h.origin AND NEW.method=h.method AND NEW.state IN('VALID','SUSPECT');
  END IF;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reviewed observation source unavailable';END IF;
  NEW.received_at=original_received;RETURN NEW;
 END IF;
 IF EXISTS(SELECT 1 FROM public.org_meter_held_readings WHERE org_id=NEW.org_id AND(reading_id=NEW.id OR operation_id=NEW.operation_id)) THEN RAISE EXCEPTION USING ERRCODE='23505',CONSTRAINT='org_meter_readings_pkey',MESSAGE='meter reading identity unavailable';END IF;
 IF EXISTS(SELECT 1 FROM public.org_assets a WHERE a.org_id=NEW.org_id AND a.id=m.asset_id AND a.disposed_at IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>=(a.disposed_at,a.disposed_submicro)) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='observation after asset disposal requires review';END IF;
 IF NEW.capture_kind='ENROLLED_DEVICE' THEN
  IF NOT EXISTS(SELECT 1 FROM public.org_device_enrollments WHERE org_id=NEW.org_id AND id=NEW.enrollment_id AND membership_id=NEW.author_membership_id AND state='ENROLLED') THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='observation source not found';END IF;
 ELSE
  IF NOT EXISTS(SELECT 1 FROM public.company_web_sessions c JOIN public.org_memberships p ON p.account_id=c.account_id WHERE p.org_id=NEW.org_id AND p.id=NEW.author_membership_id AND c.id=NEW.web_session_id) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='observation source not found';END IF;
 END IF;
 NEW.received_at=clock_timestamp();RETURN NEW;
END $$;

-- The ordinary fueling and expense guards also accept the exact cost of an
-- accepted item. Its author may have left and its responsible employee may be
-- inactive; every value, allocation and reading check stays.

CREATE OR REPLACE FUNCTION org_fueling_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE o public.org_sync_operations%ROWTYPE;asset_state TEXT;actual_unit UUID;actual_centre UUID;original TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 original=public.org_held_cost_receipt(NEW.org_id,NEW.operation_id,'fueling',NEW.id);
 SELECT * INTO o FROM public.org_sync_operations WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id;
 IF NOT FOUND OR o.operation_type<>'fueling.submit' OR o.operation_schema<>1 OR o.entity_type<>'fueling' OR o.entity_id<>NEW.id
 OR o.payload_digest<>NEW.payload_digest OR o.membership_id<>NEW.author_membership_id OR o.enrollment_id<>NEW.enrollment_id
 OR NOT EXISTS(SELECT 1 FROM public.org_memberships m JOIN public.org_device_enrollments e ON(e.org_id,e.membership_id)=(m.org_id,m.id)
  WHERE m.org_id=NEW.org_id AND m.id=NEW.author_membership_id AND m.employee_id=NEW.author_employee_id AND m.account_id=o.owner_account_id AND e.id=NEW.enrollment_id AND(e.state='ENROLLED' OR original IS NOT NULL))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling source unavailable';END IF;
 SELECT state INTO asset_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF asset_state='DRAFT' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='draft asset does not accept fuelings';END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_employee_identities WHERE org_id=NEW.org_id AND id=NEW.responsible_employee_id AND(original IS NOT NULL OR(state='ACTIVE' AND merged_into IS NULL)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='responsible employee unavailable';END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=NEW.entry_zone) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid fueling declaration';END IF;
 -- BR-AUTH-005: the stored snapshot is the FLEET-005 allocation at the
 -- declared instant (microsecond floor, half-open periods), never current.
 SELECT p.unit_id INTO actual_unit FROM public.org_asset_unit_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
 SELECT p.cost_centre_id INTO actual_centre FROM public.org_asset_cost_centre_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
 IF NEW.unit_id IS DISTINCT FROM actual_unit OR NEW.cost_centre_id IS DISTINCT FROM(CASE WHEN actual_unit IS NULL THEN NULL ELSE actual_centre END)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling allocation snapshot unavailable';END IF;
 NEW.received_at=COALESCE(original,clock_timestamp());RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION org_fueling_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE f public.org_fuelings%ROWTYPE;prior_org TEXT;
BEGIN
 prior_org=current_setting('anpfuel.org_id',true);PERFORM set_config('anpfuel.org_id',NEW.org_id::text,true);
 SELECT * INTO f FROM public.org_fuelings WHERE org_id=NEW.org_id AND id=NEW.id;
 IF NOT FOUND
 OR NOT EXISTS(SELECT 1 FROM public.org_sync_acknowledgements a JOIN public.org_sync_effects e USING(org_id,operation_id)
  WHERE a.org_id=f.org_id AND a.operation_id=f.operation_id AND e.entity_revision=1
  AND((a.result='ACCEPTED' AND a.entity_revision=1 AND a.received_at>=f.received_at) OR public.org_held_cost_receipt(f.org_id,f.operation_id,'fueling',f.id)=f.received_at))
 OR NOT EXISTS(SELECT 1 FROM public.org_fueling_review_entries r WHERE r.org_id=f.org_id AND r.fueling_id=f.id AND r.sequence=1)
 OR(COALESCE(f.difference_centavos,0)>1)<>EXISTS(SELECT 1 FROM public.org_fueling_warnings w WHERE w.org_id=f.org_id AND w.fueling_id=f.id AND w.code='ARITHMETIC_MISMATCH')
 OR(f.reading_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM public.org_meter_readings r JOIN public.org_meters m ON(m.org_id,m.id)=(r.org_id,r.meter_id)
  WHERE r.org_id=f.org_id AND r.meter_id=f.meter_id AND r.id=f.reading_id AND r.segment_id=f.segment_id AND m.asset_id=f.asset_id
  AND r.origin='FUELING' AND r.operation_id=f.operation_id AND r.author_membership_id=f.author_membership_id AND r.capture_kind='ENROLLED_DEVICE' AND r.enrollment_id=f.enrollment_id
  AND(r.occurred_at,r.occurred_submicro)=(f.occurred_at,f.occurred_submicro) AND r.entry_zone=f.entry_zone AND r.device_offset_seconds=f.device_offset_seconds))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling publication unavailable';END IF;
 PERFORM set_config('anpfuel.org_id',COALESCE(prior_org,''),true);RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION org_expense_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE f public.org_fuelings%ROWTYPE;o public.org_sync_operations%ROWTYPE;asset_state TEXT;actual_unit UUID;actual_centre UUID;zone TEXT;original TIMESTAMPTZ;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF NEW.origin_kind='FUELING' THEN
  SELECT * INTO f FROM public.org_fuelings WHERE org_id=NEW.org_id AND id=NEW.fueling_id;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  IF f.operation_id<>NEW.operation_id OR f.payload_digest<>NEW.payload_digest OR f.revision<>NEW.source_revision OR f.asset_id<>NEW.asset_id
  OR f.author_membership_id<>NEW.author_membership_id OR f.author_employee_id<>NEW.author_employee_id OR f.enrollment_id<>NEW.enrollment_id
  OR(f.occurred_at,f.occurred_submicro,f.entry_zone,f.device_offset_seconds)<>(NEW.occurred_at,NEW.occurred_submicro,NEW.entry_zone,NEW.device_offset_seconds)
  OR NEW.category<>'FUEL' OR f.paid_centavos<>NEW.paid_centavos OR NEW.company_centavos<>f.paid_centavos OR f.payer<>NEW.payer
  OR f.unit_id IS DISTINCT FROM NEW.unit_id OR f.cost_centre_id IS DISTINCT FROM NEW.cost_centre_id OR f.review_state<>NEW.review_state
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling expense source unavailable';END IF;
  original=public.org_held_cost_receipt(NEW.org_id,NEW.operation_id,'fueling',NEW.fueling_id);
 ELSE
  original=public.org_held_cost_receipt(NEW.org_id,NEW.operation_id,'expense',NEW.id);
  SELECT * INTO o FROM public.org_sync_operations WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id;
  IF NOT FOUND OR o.operation_type<>'expense.submit' OR o.operation_schema<>1 OR o.entity_type<>'expense' OR o.entity_id<>NEW.id
  OR o.payload_digest<>NEW.payload_digest OR o.membership_id<>NEW.author_membership_id OR o.enrollment_id<>NEW.enrollment_id
  OR NOT EXISTS(SELECT 1 FROM public.org_memberships m JOIN public.org_device_enrollments e ON(e.org_id,e.membership_id)=(m.org_id,m.id)
   WHERE m.org_id=NEW.org_id AND m.id=NEW.author_membership_id AND m.employee_id=NEW.author_employee_id AND m.account_id=o.owner_account_id AND e.id=NEW.enrollment_id AND(e.state='ENROLLED' OR original IS NOT NULL))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense source unavailable';END IF;
  SELECT state INTO asset_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  IF asset_state='DRAFT' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='draft asset does not accept expenses';END IF;
  IF NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=NEW.entry_zone) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid expense declaration';END IF;
  -- BR-AUTH-005: the FLEET-005 allocation at the competence instant.
  SELECT p.unit_id INTO actual_unit FROM public.org_asset_unit_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
  SELECT p.cost_centre_id INTO actual_centre FROM public.org_asset_cost_centre_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
  IF NEW.unit_id IS DISTINCT FROM actual_unit OR NEW.cost_centre_id IS DISTINCT FROM(CASE WHEN actual_unit IS NULL THEN NULL ELSE actual_centre END)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense allocation snapshot unavailable';END IF;
 END IF;
 IF NEW.unit_id IS NULL THEN SELECT time_zone INTO zone FROM public.organizations WHERE org_id=NEW.org_id;
 ELSE SELECT time_zone INTO zone FROM public.org_units WHERE org_id=NEW.org_id AND id=NEW.unit_id;END IF;
 IF zone IS NULL OR NEW.reporting_zone<>zone OR NEW.reporting_source<>(CASE WHEN NEW.unit_id IS NULL THEN 'organization' ELSE 'unit' END)
 OR NEW.reporting_day<>(NEW.occurred_at AT TIME ZONE zone)::date THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense reporting attribution unavailable';END IF;
 NEW.received_at=COALESCE(original,clock_timestamp());RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION org_expense_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE x public.org_expenses%ROWTYPE;prior_org TEXT;
BEGIN
 prior_org=current_setting('anpfuel.org_id',true);PERFORM set_config('anpfuel.org_id',NEW.org_id::text,true);
 SELECT * INTO x FROM public.org_expenses WHERE org_id=NEW.org_id AND id=NEW.id;
 IF NOT FOUND
 OR NOT EXISTS(SELECT 1 FROM public.org_sync_acknowledgements a JOIN public.org_sync_effects e USING(org_id,operation_id)
  WHERE a.org_id=x.org_id AND a.operation_id=x.operation_id AND e.entity_revision=1
  AND((a.result='ACCEPTED' AND a.entity_revision=1 AND(x.origin_kind='FUELING' OR a.received_at>=x.received_at))
   OR public.org_held_cost_receipt(x.org_id,x.operation_id,CASE x.origin_kind WHEN 'FUELING' THEN 'fueling' ELSE 'expense' END,COALESCE(x.fueling_id,x.id)) IS NOT NULL))
 OR(x.origin_kind='FUELING' AND NOT EXISTS(SELECT 1 FROM public.org_fuelings f WHERE f.org_id=x.org_id AND f.id=x.fueling_id AND f.operation_id=x.operation_id))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense publication unavailable';END IF;
 PERFORM set_config('anpfuel.org_id',COALESCE(prior_org,''),true);RETURN NULL;
END $$;

-- A held cost reserves its identity until exactly its own operation is accepted.
CREATE OR REPLACE FUNCTION org_fueling_respect_held_identity() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.org_held_fuelings h WHERE h.org_id=NEW.org_id AND h.fueling_id=NEW.id AND h.operation_id<>NEW.operation_id)
    OR EXISTS (SELECT 1 FROM public.org_held_costs h WHERE (h.org_id,h.entity_type,h.entity_id)=(NEW.org_id,'fueling',NEW.id) AND h.operation_id<>NEW.operation_id)
    OR EXISTS (SELECT 1 FROM public.org_trip_orphan_costs h WHERE (h.org_id,h.entity_type,h.entity_id)=(NEW.org_id,'fueling',NEW.id) AND h.operation_id<>NEW.operation_id)
    OR (EXISTS (SELECT 1 FROM public.org_held_cost(NEW.org_id,NEW.operation_id)) AND public.org_held_cost_receipt(NEW.org_id,NEW.operation_id,'fueling',NEW.id) IS NULL) THEN
        RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='fueling review identity reserved';
    END IF;
    RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION org_trip_orphan_reserve_identity() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE kind TEXT:=CASE NEW.origin_kind WHEN 'FUELING' THEN 'fueling' ELSE 'expense' END;entity UUID:=COALESCE(NEW.fueling_id,NEW.id);
BEGIN
    IF EXISTS (SELECT 1 FROM public.org_trip_orphan_costs h WHERE h.org_id=NEW.org_id AND h.operation_id<>NEW.operation_id AND
        ((h.entity_type='expense' AND h.entity_id=NEW.id) OR (h.entity_type='fueling' AND h.entity_id=NEW.fueling_id)))
    OR EXISTS (SELECT 1 FROM public.org_held_costs h WHERE h.org_id=NEW.org_id AND h.operation_id<>NEW.operation_id AND
        ((h.entity_type='expense' AND h.entity_id=NEW.id) OR (h.entity_type='fueling' AND h.entity_id=NEW.fueling_id)))
    OR ((EXISTS (SELECT 1 FROM public.org_trip_orphan_costs h WHERE (h.org_id,h.operation_id)=(NEW.org_id,NEW.operation_id))
      OR EXISTS (SELECT 1 FROM public.org_held_costs h WHERE (h.org_id,h.operation_id)=(NEW.org_id,NEW.operation_id)))
     AND public.org_held_cost_receipt(NEW.org_id,NEW.operation_id,kind,entity) IS NULL) THEN
        RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='review identity reserved';
    END IF;
    RETURN NEW;
END $$;

-- A held cost is asset usage, like the other retained facts.

CREATE OR REPLACE FUNCTION org_asset_current_usage(selected_org UUID,selected_asset UUID) RETURNS JSONB
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF selected_org IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=selected_org AND has_snapshot FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM public.org_assets WHERE org_id=selected_org AND id=selected_asset) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF EXISTS(SELECT 1 FROM pg_constraint c WHERE c.contype='f' AND c.confrelid='public.org_assets'::regclass
 AND NOT((c.conrelid='public.org_asset_tanks'::regclass AND c.conname='org_asset_tanks_asset_fkey')
 OR(c.conrelid='public.org_asset_expected'::regclass AND c.conname='org_asset_expected_asset_fkey')
 OR(c.conrelid='public.org_asset_unit_allocations'::regclass AND c.conname='org_asset_allocation_asset_fkey')
 OR(c.conrelid='public.org_asset_revisions'::regclass AND c.conname='org_asset_revision_asset_fkey')
 OR(c.conrelid='public.org_meters'::regclass AND c.conname='org_meters_asset_fkey')
 OR(c.conrelid='public.org_meter_held_readings'::regclass AND c.conname='org_meter_held_readings_asset_fkey')
 OR(c.conrelid='public.org_asset_unit_periods'::regclass AND c.conname='org_asset_unit_periods_asset_fkey')
 OR(c.conrelid='public.org_asset_cost_centre_periods'::regclass AND c.conname='org_asset_cost_centre_periods_asset_fkey')
 OR(c.conrelid='public.org_role_assignments'::regclass AND c.conname='org_role_assignments_scope_asset_fkey')
 OR(c.conrelid=to_regclass('public.org_document_links') AND c.conname='org_document_links_asset_fkey')
 OR(c.conrelid='public.org_asset_assignments'::regclass AND c.conname='org_asset_assignments_asset_fkey')
 OR(c.conrelid='public.org_fuelings'::regclass AND c.conname='org_fuelings_asset_fkey')
 OR(c.conrelid='public.org_asset_reservations'::regclass AND c.conname='org_asset_reservations_asset_fkey')
 OR(c.conrelid='public.org_asset_blocks'::regclass AND c.conname='org_asset_blocks_asset_fkey')
 OR(c.conrelid='public.org_trips'::regclass AND c.conname='org_trips_asset_fkey')
 OR(c.conrelid='public.org_trip_held_starts'::regclass AND c.conname='org_trip_held_starts_asset_fkey')
 OR(c.conrelid='public.org_asset_implement_attachments'::regclass AND c.conname='org_asset_implement_attachments_implement_fkey')
 OR(c.conrelid='public.org_asset_implement_attachments'::regclass AND c.conname='org_asset_implement_attachments_powered_fkey')
 OR(c.conrelid='public.org_checklist_template_targets'::regclass AND c.conname='org_checklist_template_targets_asset_fkey')
 OR(c.conrelid='public.org_trip_missions'::regclass AND c.conname='org_trip_missions_asset_fkey')
 OR(c.conrelid='public.org_incident_reports'::regclass AND c.conname='org_incident_reports_asset_fkey')
 OR(c.conrelid='public.org_trip_mission_vehicles'::regclass AND c.conname='org_trip_mission_vehicles_previous_fkey')
 OR(c.conrelid='public.org_trip_mission_vehicles'::regclass AND c.conname='org_trip_mission_vehicles_asset_fkey')
 OR(c.conrelid='public.org_expenses'::regclass AND c.conname='org_expenses_asset_fkey')
 OR(c.conrelid='public.org_budget_lines'::regclass AND c.conname='org_budget_lines_org_id_asset_id_fkey')
 OR(c.conrelid='public.org_trip_orphan_costs'::regclass AND c.conname='org_trip_orphan_costs_org_id_asset_id_fkey')
 OR(c.conrelid='public.org_held_costs'::regclass AND c.conname='org_held_costs_org_id_asset_id_fkey')
 OR(c.conrelid='public.org_checklist_runs'::regclass AND c.conname='org_checklist_runs_asset_fkey')
 OR(c.conrelid='public.org_fuel_authorizations'::regclass AND c.conname='org_fuel_authorizations_asset_fkey')
 OR(c.conrelid='public.org_held_fuelings'::regclass AND c.conname='org_held_fuelings_org_id_asset_id_fkey'))) THEN RAISE EXCEPTION USING ERRCODE='P7904',MESSAGE='asset usage source unavailable';END IF;
 RETURN jsonb_build_object(
   'readings', (SELECT count(*) FROM public.org_meter_readings r
       JOIN public.org_meters m ON(m.org_id,m.id)=(r.org_id,r.meter_id)
       WHERE m.org_id=selected_org AND m.asset_id=selected_asset),
   'operations', (SELECT count(*) FROM public.org_sync_operations o
       JOIN public.org_sync_effects e USING(org_id,operation_id)
       WHERE o.org_id=selected_org AND o.entity_id=selected_asset AND o.entity_type='fleet_asset')
     + (SELECT count(*) FROM public.org_meter_held_readings h WHERE h.org_id=selected_org AND h.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_fuelings f WHERE f.org_id=selected_org AND f.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_trips t WHERE t.org_id=selected_org AND t.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_trip_held_starts h WHERE h.org_id=selected_org AND h.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_asset_implement_attachments i
         WHERE i.org_id=selected_org AND (i.implement_id=selected_asset OR i.powered_asset_id=selected_asset))
     + (SELECT count(*) FROM public.org_held_fuelings h WHERE h.org_id=selected_org AND h.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_trip_orphan_costs h WHERE h.org_id=selected_org AND h.asset_id=selected_asset)
     + (SELECT count(*) FROM public.org_held_costs h WHERE h.org_id=selected_org AND h.asset_id=selected_asset)
 );
END $$;
