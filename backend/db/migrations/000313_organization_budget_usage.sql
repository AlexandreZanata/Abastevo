-- B-BR-EMP-60, B-BR-EMP-62 and EMP-BUDG-002. Retain every known
-- reference and fail closed for unrecognized new sources. An asset budget
-- is an association. Each held trip cost contributes one operation and
-- never an applied charge. Unit and centre use includes unexpired lines.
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
 );
END $$;

CREATE OR REPLACE FUNCTION org_unit_current_usage(selected_org UUID,selected_unit UUID) RETURNS JSONB LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE employee_count BIGINT;asset_count BIGINT;
BEGIN
 IF selected_org IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=selected_org AND has_snapshot FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM public.org_units WHERE org_id=selected_org AND id=selected_unit) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF EXISTS(SELECT 1 FROM pg_constraint c WHERE c.contype='f' AND c.confrelid='public.org_units'::regclass
 AND NOT((c.conrelid='public.org_onboarding_commands'::regclass AND c.conname='org_onboarding_commands_org_id_unit_id_fkey')
 OR(c.conrelid='public.org_unit_commands'::regclass AND c.conname='org_unit_commands_unit_fkey')
 OR(c.conrelid='public.org_employee_profiles'::regclass AND c.conname='org_employee_profile_unit_fkey')
 OR(c.conrelid='public.org_teams'::regclass AND c.conname='org_team_unit_fkey')
 OR(c.conrelid='public.org_assets'::regclass AND c.conname='org_asset_unit_fkey')
 OR(c.conrelid='public.org_asset_unit_allocations'::regclass AND c.conname='org_asset_allocation_unit_fkey')
 OR(c.conrelid='public.org_meter_held_readings'::regclass AND c.conname='org_meter_held_readings_unit_fkey')
 OR(c.conrelid='public.org_asset_unit_periods'::regclass AND c.conname='org_asset_unit_periods_unit_fkey')
 OR(c.conrelid='public.org_role_assignments'::regclass AND c.conname='org_role_assignments_scope_unit_fkey')
 OR(c.conrelid='public.org_fuelings'::regclass AND c.conname='org_fuelings_unit_fkey')
 OR(c.conrelid='public.org_trips'::regclass AND c.conname='org_trips_unit_fkey')
 OR(c.conrelid='public.org_trip_missions'::regclass AND c.conname='org_trip_missions_unit_fkey')
 OR(c.conrelid='public.org_incident_reports'::regclass AND c.conname='org_incident_reports_unit_fkey')
 OR(c.conrelid='public.org_trip_mission_plans'::regclass AND c.conname='org_trip_mission_plans_destination_unit_fkey')
 OR(c.conrelid='public.org_expenses'::regclass AND c.conname='org_expenses_unit_fkey')
 OR(c.conrelid='public.org_budget_lines'::regclass AND c.conname='org_budget_lines_org_id_unit_id_fkey')
 OR(c.conrelid='public.org_checklist_runs'::regclass AND c.conname='org_checklist_runs_unit_fkey'))) THEN RAISE EXCEPTION USING ERRCODE='P7704',MESSAGE='unit usage source unavailable';END IF;
 SELECT count(DISTINCT employee_id) INTO employee_count FROM(
 SELECT e.id AS employee_id FROM public.org_employee_profiles p JOIN public.org_employee_identities e ON(e.org_id,e.id)=(p.org_id,p.employee_id)
 WHERE p.org_id=selected_org AND p.home_unit_id=selected_unit AND e.state='ACTIVE'
 UNION
 SELECT e.id AS employee_id FROM public.org_team_links l JOIN public.org_teams t ON(t.org_id,t.id)=(l.org_id,l.team_id)
 JOIN public.org_employee_identities e ON(e.org_id,e.id)=(l.org_id,l.employee_id)
 WHERE l.org_id=selected_org AND t.unit_id=selected_unit AND l.ended_at IS NULL AND e.state='ACTIVE') current_employees;
 SELECT count(DISTINCT p.asset_id) INTO asset_count FROM public.org_asset_unit_periods p JOIN public.org_assets a ON(a.org_id,a.id)=(p.org_id,p.asset_id)
 WHERE p.org_id=selected_org AND p.unit_id=selected_unit AND(p.valid_to IS NULL OR p.valid_to>clock_timestamp()) AND a.state='ACTIVE';
 RETURN jsonb_build_object('assets',asset_count,'employees',employee_count,'budgets',
   (SELECT count(*) FROM public.org_budget_lines b
    JOIN public.org_units u ON (u.org_id,u.id)=(b.org_id,b.unit_id)
    WHERE b.org_id=selected_org AND b.unit_id=selected_unit
      AND b.period_end>(clock_timestamp() AT TIME ZONE u.time_zone)::date),'operations',0);
END $$;

CREATE OR REPLACE FUNCTION org_cost_centre_current_usage(selected_org UUID,selected_centre UUID) RETURNS JSONB
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF selected_org IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=selected_org AND has_snapshot FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM public.org_cost_centres WHERE org_id=selected_org AND id=selected_centre) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 IF EXISTS(SELECT 1 FROM pg_constraint c WHERE c.contype='f' AND c.confrelid IN('public.org_cost_centres'::regclass,'public.org_cost_centre_codes'::regclass)
  AND NOT((c.conrelid='public.org_cost_centre_codes'::regclass AND c.conname='org_cost_centre_codes_centre_fkey')
   OR(c.conrelid='public.org_cost_centre_commands'::regclass AND c.conname='org_cost_centre_commands_centre_fkey')
   OR(c.conrelid='public.org_cost_centres'::regclass AND c.conname='org_cost_centre_current_code_fkey')
   OR(c.conrelid='public.org_asset_cost_centre_periods'::regclass AND c.conname='org_asset_cost_centre_periods_centre_fkey')
   OR(c.conrelid='public.org_role_assignments'::regclass AND c.conname='org_role_assignments_scope_cost_centre_fkey')
   OR(c.conrelid='public.org_fuelings'::regclass AND c.conname='org_fuelings_cost_centre_fkey')
   OR(c.conrelid='public.org_trips'::regclass AND c.conname='org_trips_cost_centre_fkey')
   OR(c.conrelid='public.org_incident_reports'::regclass AND c.conname='org_incident_reports_cost_centre_fkey')
   OR(c.conrelid='public.org_trip_mission_plans'::regclass AND c.conname='org_trip_mission_plans_cost_centre_fkey')
   OR(c.conrelid='public.org_expenses'::regclass AND c.conname='org_expenses_cost_centre_fkey')
   OR(c.conrelid='public.org_budget_lines'::regclass AND c.conname='org_budget_lines_org_id_cost_centre_id_fkey')
   OR(c.conrelid='public.org_checklist_runs'::regclass AND c.conname='org_checklist_runs_cost_centre_fkey'))) THEN
  RAISE EXCEPTION USING ERRCODE='P7804',MESSAGE='cost-centre usage source unavailable';
 END IF;
 RETURN jsonb_build_object('assets',(SELECT count(DISTINCT p.asset_id) FROM public.org_asset_cost_centre_periods p JOIN public.org_assets a ON(a.org_id,a.id)=(p.org_id,p.asset_id)
  WHERE p.org_id=selected_org AND p.cost_centre_id=selected_centre AND(p.valid_to IS NULL OR p.valid_to>clock_timestamp()) AND a.state='ACTIVE'),'employees',0,'budgets',
   (SELECT count(*) FROM public.org_budget_lines b
    JOIN public.organizations o ON o.org_id=b.org_id
    WHERE b.org_id=selected_org AND b.cost_centre_id=selected_centre
      AND b.period_end>(clock_timestamp() AT TIME ZONE o.time_zone)::date),'operations',0);
END $$;

CREATE OR REPLACE FUNCTION org_budget_line_origin() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS (
   SELECT 1 FROM public.org_audit_events a
   JOIN public.org_memberships m ON (m.org_id,m.account_id)=(a.org_id,a.actor_id)
   WHERE (a.org_id,a.operation_id,a.target_id,m.id)=(NEW.org_id,NEW.id,NEW.id,NEW.actor_membership_id)
     AND a.action='budget.line.create' AND a.target_type='budget.line' AND m.state='ACTIVE'
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='budget actor or audit unavailable';
 END IF;
 -- A concurrent archive and a new open line cannot both commit.
 IF NEW.unit_id IS NOT NULL AND NOT EXISTS (
   SELECT 1 FROM public.org_units u WHERE (u.org_id,u.id)=(NEW.org_id,NEW.unit_id)
     AND (u.state='ACTIVE' OR NEW.period_end<=(clock_timestamp() AT TIME ZONE u.time_zone)::date)
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';
 END IF;
 IF NEW.cost_centre_id IS NOT NULL AND NOT EXISTS (
   SELECT 1 FROM public.org_cost_centres c JOIN public.organizations o ON o.org_id=c.org_id
   WHERE (c.org_id,c.id)=(NEW.org_id,NEW.cost_centre_id)
     AND (c.state='ACTIVE' OR NEW.period_end<=(clock_timestamp() AT TIME ZONE o.time_zone)::date)
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';
 END IF;
 NEW.created_at=clock_timestamp();
 RETURN NEW;
END $$;
