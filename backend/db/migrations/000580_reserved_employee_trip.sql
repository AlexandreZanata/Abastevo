-- Fleet section 6.4 (B-BR-EMP-414): the trip of the reserved employee uses the
-- reservation too, not only the trip of a reserving mission. Before this, a
-- confirmed reservation of an employee always ended as NO_SHOW. The guard is
-- the body of 000249 with only its FULFILLED source widened. No row changes,
-- and the previous binary keeps writing what it wrote.
ALTER TABLE org_asset_reservations DROP CONSTRAINT org_asset_reservations_fulfilled_check,
 ADD CONSTRAINT org_asset_reservations_fulfilled_check CHECK((state='FULFILLED')=(trip_id IS NOT NULL) AND(trip_id IS NULL)=(fulfilled_at IS NULL)
  AND(trip_id IS NULL OR mission_id IS NOT NULL OR employee_id IS NOT NULL) AND(mission_id IS NULL OR employee_id IS NULL) AND(fulfilled_at IS NULL OR isfinite(fulfilled_at)));

CREATE OR REPLACE FUNCTION org_asset_reservation_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE asset_state TEXT;asset_revision BIGINT;employee_state TEXT;now_at TIMESTAMPTZ:=transaction_timestamp();
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 IF TG_OP='INSERT' THEN
  PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept reservation changes';END IF;
  SELECT state INTO asset_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',CONSTRAINT='org_asset_reservations_asset_fkey',MESSAGE='private reference not found';END IF;
  IF NEW.employee_id IS NOT NULL THEN
   SELECT state INTO employee_state FROM public.org_employee_identities WHERE org_id=NEW.org_id AND id=NEW.employee_id;
   IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',CONSTRAINT='org_asset_reservations_employee_fkey',MESSAGE='private reference not found';END IF;
   IF employee_state<>'ACTIVE' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='employee does not accept reservation';END IF;
  END IF;
  IF asset_state<>'ACTIVE' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset does not accept reservation';END IF;
  IF NEW.state NOT IN('REQUESTED','CONFIRMED') OR NEW.revision<>1 OR NEW.starts_at<=now_at
   OR NEW.end_cause<>'' OR NEW.ended_at IS NOT NULL OR NEW.end_operation_id IS NOT NULL OR NEW.ended_by IS NOT NULL OR NEW.end_reason<>'' OR NEW.source_revision IS NOT NULL
   OR(NEW.state='REQUESTED' AND(NEW.confirm_operation_id IS NOT NULL OR NEW.confirmed_by IS NOT NULL))
   OR(NEW.state='CONFIRMED' AND(NEW.confirm_operation_id IS DISTINCT FROM NEW.operation_id OR NEW.confirmed_by IS DISTINCT FROM NEW.requested_by)) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial reservation';
  END IF;
  IF NEW.state='CONFIRMED' AND public.org_asset_reservation_blocked(NEW.org_id,NEW.asset_id,NEW.starts_at,NEW.ends_at) THEN
   RAISE EXCEPTION USING ERRCODE='23P01',CONSTRAINT='org_asset_reservations_block_overlap',MESSAGE='reservation window conflicts';
  END IF;
  -- EMP-TRIP-023 (EDR-266): nothing is created fulfilled; a mission's
  -- reservation comes only from the mission's RESERVE revision of the same
  -- operation, REQUESTED, without a reserved employee, for the mission's
  -- vehicle and planned window.
  IF NEW.trip_id IS NOT NULL OR NEW.fulfilled_at IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial reservation';END IF;
  IF NEW.mission_id IS NOT NULL THEN
   IF NEW.state<>'REQUESTED' OR NEW.employee_id IS NOT NULL OR NOT EXISTS(SELECT 1 FROM public.org_trip_missions m
    JOIN public.org_trip_mission_transitions x ON(x.org_id,x.mission_id)=(m.org_id,m.id)
    WHERE m.org_id=NEW.org_id AND m.id=NEW.mission_id AND m.asset_id=NEW.asset_id AND m.starts_at=NEW.starts_at AND m.ends_at=NEW.ends_at
    AND x.kind='RESERVE' AND x.operation_id=NEW.operation_id AND x.revision=m.revision+1) THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='mission reservation source unavailable';
   END IF;
  END IF;
  NEW.requested_at=clock_timestamp();
  NEW.confirmed_at=CASE WHEN NEW.state='CONFIRMED' THEN NEW.requested_at END;
  RETURN NEW;
 END IF;
 IF ROW(NEW.org_id,NEW.id,NEW.asset_id,NEW.employee_id,NEW.purpose,NEW.starts_at,NEW.ends_at,NEW.no_show_tolerance,NEW.operation_id,NEW.requested_by,NEW.requested_at)
   IS DISTINCT FROM ROW(OLD.org_id,OLD.id,OLD.asset_id,OLD.employee_id,OLD.purpose,OLD.starts_at,OLD.ends_at,OLD.no_show_tolerance,OLD.operation_id,OLD.requested_by,OLD.requested_at)
  OR NEW.revision IS DISTINCT FROM OLD.revision+1 THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation is immutable';
 END IF;
 -- EMP-TRIP-023: the mission link never changes; the trip and its instant
 -- are written once, by the FULFILLED transition below.
 IF NEW.mission_id IS DISTINCT FROM OLD.mission_id OR OLD.trip_id IS NOT NULL OR OLD.fulfilled_at IS NOT NULL
  OR NEW.state<>'FULFILLED' AND(NEW.trip_id IS NOT NULL OR NEW.fulfilled_at IS NOT NULL) THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation is immutable';
 END IF;
 IF OLD.state='REQUESTED' AND NEW.state='CONFIRMED' THEN
  PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept reservation changes';END IF;
  IF now_at>=OLD.starts_at OR NEW.confirm_operation_id IS NULL OR NEW.confirmed_by IS NULL OR NEW.end_cause<>'' OR NEW.ended_at IS NOT NULL
   OR NEW.end_operation_id IS NOT NULL OR NEW.ended_by IS NOT NULL OR NEW.end_reason<>'' OR NEW.source_revision IS NOT NULL THEN
   RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation transition unavailable';
  END IF;
  SELECT state INTO asset_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id;
  IF asset_state IS DISTINCT FROM 'ACTIVE' THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='asset does not accept reservation';END IF;
  IF public.org_asset_reservation_blocked(NEW.org_id,NEW.asset_id,NEW.starts_at,NEW.ends_at) THEN
   RAISE EXCEPTION USING ERRCODE='23P01',CONSTRAINT='org_asset_reservations_block_overlap',MESSAGE='reservation window conflicts';
  END IF;
  NEW.confirmed_at=clock_timestamp();
  RETURN NEW;
 END IF;
 IF ROW(NEW.confirm_operation_id,NEW.confirmed_by,NEW.confirmed_at) IS DISTINCT FROM ROW(OLD.confirm_operation_id,OLD.confirmed_by,OLD.confirmed_at) THEN
  RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation is immutable';
 END IF;
 IF OLD.state IN('REQUESTED','CONFIRMED') AND NEW.state='CANCELLED' THEN
  IF OLD.state='REQUESTED' AND now_at>=OLD.starts_at OR OLD.state='CONFIRMED' AND now_at>=public.org_asset_reservation_deadline(OLD.starts_at,OLD.ends_at,OLD.no_show_tolerance) THEN
   RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation already ended';
  END IF;
  IF NEW.end_cause='CANCELLED' THEN
   PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
   IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept reservation changes';END IF;
   IF NEW.end_operation_id IS NULL OR NEW.ended_by IS NULL OR NEW.source_revision IS NOT NULL THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation end source unavailable';
   END IF;
  ELSIF NEW.end_cause='ASSET_LEFT_SERVICE' THEN
   SELECT state,revision INTO asset_state,asset_revision FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id;
   IF asset_state NOT IN('INACTIVE','DISPOSED','ARCHIVED') OR asset_revision IS DISTINCT FROM NEW.source_revision
    OR NEW.end_operation_id IS NOT NULL OR NEW.ended_by IS NOT NULL OR NEW.end_reason<>'' THEN
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation end source unavailable';
   END IF;
  ELSE
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation end source unavailable';
  END IF;
  NEW.ended_at=clock_timestamp();
  RETURN NEW;
 END IF;
 IF(OLD.state='REQUESTED' AND NEW.state='EXPIRED' AND now_at>=OLD.starts_at)
  OR(OLD.state='CONFIRMED' AND NEW.state='NO_SHOW' AND now_at>=public.org_asset_reservation_deadline(OLD.starts_at,OLD.ends_at,OLD.no_show_tolerance)) THEN
  IF NEW.end_cause<>'TIME' OR NEW.end_operation_id IS NOT NULL OR NEW.ended_by IS NOT NULL OR NEW.end_reason<>'' OR NEW.source_revision IS NOT NULL THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation end source unavailable';
  END IF;
  NEW.ended_at=clock_timestamp();
  RETURN NEW;
 END IF;
 -- B-BR-EMP-414: CONFIRMED -> FULFILLED before the no-show deadline, by an
 -- IN_PROGRESS trip on its asset whose declared start lies in
 -- [start - 30 minutes, end): the one linked to the reservation's mission, or
 -- the one that the reserved employee drives.
 IF OLD.state='CONFIRMED' AND NEW.state='FULFILLED' THEN
  IF now_at>=public.org_asset_reservation_deadline(OLD.starts_at,OLD.ends_at,OLD.no_show_tolerance) OR NEW.trip_id IS NULL
   OR NEW.end_cause<>'' OR NEW.ended_at IS NOT NULL OR NEW.end_operation_id IS NOT NULL OR NEW.ended_by IS NOT NULL OR NEW.end_reason<>'' OR NEW.source_revision IS NOT NULL THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation fulfilment source unavailable';
  END IF;
  IF NOT EXISTS(SELECT 1 FROM public.org_trips t WHERE t.org_id=NEW.org_id AND t.id=NEW.trip_id AND t.asset_id=OLD.asset_id AND t.state='IN_PROGRESS'
   AND t.occurred_at>=OLD.starts_at-interval '30 minutes' AND t.occurred_at<OLD.ends_at
   AND CASE WHEN OLD.mission_id IS NULL THEN t.driver_employee_id=OLD.employee_id
    ELSE EXISTS(SELECT 1 FROM public.org_trip_mission_links l WHERE l.org_id=NEW.org_id AND l.trip_id=t.id AND l.mission_id=OLD.mission_id) END) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reservation fulfilment source unavailable';
  END IF;
  NEW.fulfilled_at=clock_timestamp();
  RETURN NEW;
 END IF;
 RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='reservation transition unavailable';
END $$;
