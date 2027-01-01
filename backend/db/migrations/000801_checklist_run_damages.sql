-- BR-CHECK-009: each NOT_OK answer of an accepted checklist run links one
-- DAMAGE report in org_incident_reports, created atomically in the same
-- transaction unless the author explicitly referenced an open damage already
-- reported for the same asset and item.
ALTER TABLE org_incident_reports
 ADD COLUMN checklist_run_id UUID,
 ADD COLUMN checklist_position INTEGER,
 DROP CONSTRAINT org_incident_reports_operation_key,
 ADD CONSTRAINT org_incident_reports_checklist_origin_fkey
  FOREIGN KEY(org_id,checklist_run_id) REFERENCES org_checklist_runs(org_id,id),
 ADD CONSTRAINT org_incident_reports_checklist_origin_check CHECK(
  (checklist_run_id IS NULL AND checklist_position IS NULL)
  OR(checklist_run_id IS NOT NULL AND checklist_position BETWEEN 1 AND 40
     AND report_type='DAMAGE' AND incident_kind IS NULL AND NOT blocks_use AND trip_id IS NULL));

CREATE UNIQUE INDEX org_incident_reports_operation_direct_key
 ON org_incident_reports(org_id,operation_id) WHERE checklist_run_id IS NULL;
CREATE UNIQUE INDEX org_incident_reports_checklist_origin_key
 ON org_incident_reports(org_id,checklist_run_id,checklist_position) WHERE checklist_run_id IS NOT NULL;

ALTER TABLE org_checklist_run_answers
 ADD COLUMN damage_id UUID,
 ADD COLUMN known_run_id UUID,
 ADD CONSTRAINT org_checklist_run_answers_damage_fkey
  FOREIGN KEY(org_id,damage_id) REFERENCES org_incident_reports(org_id,id),
 ADD CONSTRAINT org_checklist_run_answers_known_run_fkey
  FOREIGN KEY(org_id,known_run_id) REFERENCES org_checklist_runs(org_id,id),
 ADD CONSTRAINT org_checklist_run_answers_damage_check
  CHECK(answer='NOT_OK' OR(damage_id IS NULL AND known_run_id IS NULL));

-- Preserve 100% of 000243 for direct check.incident.report rows, and allow
-- checklist-generated DAMAGE rows that match their uncommitted parent run.
CREATE OR REPLACE FUNCTION org_incident_report_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE a public.org_assets%ROWTYPE;t public.org_trips%ROWTYPE;f public.org_trip_finishes%ROWTYPE;r public.org_checklist_runs%ROWTYPE;actual_unit UUID;actual_centre UUID;rm UUID;re UUID;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF NEW.checklist_run_id IS NOT NULL THEN
  SELECT * INTO r FROM public.org_checklist_runs WHERE org_id=NEW.org_id AND id=NEW.checklist_run_id;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  IF NEW.report_type<>'DAMAGE' OR NEW.incident_kind IS NOT NULL OR NEW.blocks_use OR NEW.trip_id IS NOT NULL
   OR NEW.state<>'REPORTED' OR NEW.revision<>1 OR r.revision<>1
   OR NEW.operation_id<>r.operation_id OR NEW.payload_digest<>r.payload_digest
   OR NEW.asset_id<>r.asset_id OR NEW.unit_id IS DISTINCT FROM r.unit_id OR NEW.cost_centre_id IS DISTINCT FROM r.cost_centre_id
   OR NEW.reporter_account_id<>r.author_account_id OR NEW.reporter_membership_id<>r.author_membership_id
   OR NEW.reporter_employee_id<>r.author_employee_id OR NEW.enrollment_id<>r.enrollment_id
   OR NEW.occurred_at<>r.occurred_at OR NEW.occurred_submicro<>r.occurred_submicro
   OR NEW.entry_zone<>r.entry_zone OR NEW.device_offset_seconds<>r.device_offset_seconds
   OR EXISTS(SELECT 1 FROM public.org_sync_acknowledgements k WHERE k.org_id=r.org_id AND k.operation_id=r.operation_id)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='checklist damage source unavailable';END IF;
  NEW.received_at=clock_timestamp();NEW.updated_at=NEW.received_at;RETURN NEW;
 END IF;
 IF NOT public.org_incident_report_operation_valid(NEW.org_id,NEW.operation_id,NEW.id,NEW.payload_digest,NEW.reporter_membership_id,NEW.enrollment_id,NEW.reporter_account_id,NEW.reporter_employee_id)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='incident report source unavailable';END IF;
 SELECT * INTO a FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF a.state='DRAFT' OR NEW.state<>'REPORTED' OR NEW.revision<>1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset does not accept a report';END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_timezone_names WHERE name=NEW.entry_zone) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid incident report declaration';END IF;
 -- BR-AUTH-005: the FLEET-005 allocation at the declared instant.
 SELECT p.unit_id INTO actual_unit FROM public.org_asset_unit_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
 SELECT p.cost_centre_id INTO actual_centre FROM public.org_asset_cost_centre_periods p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.valid_from<=NEW.occurred_at AND(p.valid_to IS NULL OR NEW.occurred_at<p.valid_to);
 IF NEW.unit_id IS DISTINCT FROM actual_unit OR NEW.cost_centre_id IS DISTINCT FROM(CASE WHEN actual_unit IS NULL THEN NULL ELSE actual_centre END)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='incident report allocation snapshot unavailable';END IF;
 IF NEW.trip_id IS NOT NULL THEN
  SELECT * INTO t FROM public.org_trips WHERE org_id=NEW.org_id AND id=NEW.trip_id FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  SELECT * INTO f FROM public.org_trip_finishes WHERE org_id=NEW.org_id AND trip_id=NEW.trip_id;
  -- EMP-TRIP-012: the member responsible for the trip at the declared instant.
  SELECT r.membership_id,r.employee_id INTO rm,re FROM public.org_trip_responsible(NEW.org_id,NEW.trip_id,NEW.occurred_at,NEW.occurred_submicro) r;
  IF t.asset_id<>NEW.asset_id OR rm IS DISTINCT FROM NEW.reporter_membership_id OR(NEW.occurred_at,NEW.occurred_submicro)<(t.occurred_at,t.occurred_submicro)
  OR(f.trip_id IS NOT NULL AND(NEW.occurred_at,NEW.occurred_submicro)>(f.occurred_at,f.occurred_submicro))
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='incident report trip unavailable';END IF;
 END IF;
 NEW.received_at=clock_timestamp();NEW.updated_at=NEW.received_at;RETURN NEW;
END $$;

-- Keep all 000242 checks and validate optional damage/known_run links against
-- the same organization and asset.
CREATE OR REPLACE FUNCTION org_checklist_run_answer_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE r public.org_checklist_runs%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 SELECT * INTO r FROM public.org_checklist_runs WHERE org_id=NEW.org_id AND id=NEW.run_id;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF r.revision<>1 OR EXISTS(SELECT 1 FROM public.org_sync_acknowledgements k WHERE k.org_id=r.org_id AND k.operation_id=r.operation_id)
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='checklist run answers are immutable';END IF;
 IF NEW.damage_id IS NOT NULL THEN
  IF NEW.answer<>'NOT_OK' OR NOT EXISTS(SELECT 1 FROM public.org_incident_reports i
   WHERE i.org_id=NEW.org_id AND i.id=NEW.damage_id AND i.asset_id=r.asset_id AND i.report_type='DAMAGE')
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid checklist damage link';END IF;
 END IF;
 IF NEW.known_run_id IS NOT NULL THEN
  IF NEW.answer<>'NOT_OK' OR NEW.known_run_id=NEW.run_id OR NOT EXISTS(SELECT 1 FROM public.org_checklist_runs k
   WHERE k.org_id=NEW.org_id AND k.id=NEW.known_run_id AND k.asset_id=r.asset_id)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid known checklist run reference';END IF;
 END IF;
 RETURN NEW;
END $$;
