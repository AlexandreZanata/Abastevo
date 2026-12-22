-- EMP-EXP-006 (B-BR-EMP-800..808). The approved company amount of a direct
-- expense may be divided among cost centres or among vehicles. A split is a
-- version of its own with exact parts, never another expense: the expense and
-- its review do not change. Nothing is backfilled, so every figure starts
-- exactly as it was.
CREATE TABLE org_expense_splits(
 org_id UUID NOT NULL,expense_id UUID NOT NULL,
 version BIGINT NOT NULL CHECK(version>=1),
 -- The approval that was divided. A later entry of the review ends the effect.
 review_sequence BIGINT NOT NULL CHECK(review_sequence>=2),
 -- NONE ends the split before it and has no parts.
 dimension TEXT NOT NULL CHECK(dimension IN('COST_CENTRE','ASSET','NONE')),
 company_centavos BIGINT NOT NULL CHECK(company_centavos BETWEEN 1 AND 1000000000000),
 reason TEXT NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 operation_id UUID NOT NULL,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,expense_id,version),
 UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE TABLE org_expense_split_parts(
 org_id UUID NOT NULL,expense_id UUID NOT NULL,version BIGINT NOT NULL,
 line SMALLINT NOT NULL CHECK(line BETWEEN 1 AND 50),
 cost_centre_id UUID,asset_id UUID,
 company_centavos BIGINT NOT NULL CHECK(company_centavos BETWEEN 1 AND 1000000000000),
 PRIMARY KEY(org_id,expense_id,version,line),
 UNIQUE(org_id,expense_id,version,cost_centre_id),
 UNIQUE(org_id,expense_id,version,asset_id),
 CHECK(num_nonnulls(cost_centre_id,asset_id)=1),
 FOREIGN KEY(org_id,expense_id,version) REFERENCES org_expense_splits(org_id,expense_id,version),
 CONSTRAINT org_expense_split_parts_cost_centre_fkey FOREIGN KEY(org_id,cost_centre_id) REFERENCES org_cost_centres(org_id,id),
 CONSTRAINT org_expense_split_parts_asset_fkey FOREIGN KEY(org_id,asset_id) REFERENCES org_assets(org_id,id)
);
ALTER TABLE org_expense_splits ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_expense_splits FORCE ROW LEVEL SECURITY;
CREATE POLICY org_expense_splits_scope ON org_expense_splits
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_expense_splits FROM PUBLIC;
ALTER TABLE org_expense_split_parts ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_expense_split_parts FORCE ROW LEVEL SECURITY;
CREATE POLICY org_expense_split_parts_scope ON org_expense_split_parts
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_expense_split_parts FROM PUBLIC;
CREATE TRIGGER org_expense_splits_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_expense_splits
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();
CREATE TRIGGER org_expense_split_parts_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_expense_split_parts
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- Whether an active member other than who recorded a direct expense, and not on
-- behalf of them, changes it by this operation (BR-REV-003).
CREATE FUNCTION org_expense_other_person(selected_org UUID,selected_expense UUID,selected_member UUID,selected_operation UUID) RETURNS BOOLEAN
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS(SELECT 1 FROM public.org_expenses e
  JOIN public.org_sync_operations o ON(o.org_id,o.operation_id)=(e.org_id,e.operation_id)
  JOIN public.org_memberships m ON(m.org_id,m.id)=(e.org_id,selected_member) AND m.state='ACTIVE' AND m.account_id IS NOT NULL
  CROSS JOIN LATERAL(SELECT public.org_sync_review_employee_canonical(e.org_id,e.author_employee_id) AS employee) author
  WHERE(e.org_id,e.id)=(selected_org,selected_expense) AND e.origin_kind='DIRECT' AND author.employee IS NOT NULL
   AND m.id<>e.author_membership_id AND m.account_id<>o.owner_account_id
   AND public.org_sync_review_employee_canonical(e.org_id,m.employee_id) IS DISTINCT FROM author.employee
   AND public.org_approval_giver(e.org_id,selected_operation) IS DISTINCT FROM author.employee);
$$;

-- The same people, month and organization rules as the approval of the expense.
-- The organization row serializes splits, approvals and archives.
CREATE FUNCTION org_expense_split_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 e public.org_expenses%ROWTYPE;
 head public.org_expense_review_entries%ROWTYPE;
 last public.org_expense_splits%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO e FROM public.org_expenses WHERE(org_id,id)=(NEW.org_id,NEW.expense_id) AND origin_kind='DIRECT';
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='expense unavailable';END IF;
 IF EXISTS(SELECT 1 FROM public.org_finance_periods WHERE org_id=NEW.org_id AND period_month=date_trunc('month',e.reporting_day)::date AND state='LOCKED')
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='expense reporting period locked';END IF;
 SELECT * INTO head FROM public.org_expense_review_entries WHERE(org_id,expense_id)=(NEW.org_id,NEW.expense_id) ORDER BY sequence DESC LIMIT 1;
 IF head.state IS DISTINCT FROM 'APPROVED' OR(head.sequence,head.company_centavos)<>(NEW.review_sequence,NEW.company_centavos)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the split does not divide the approved amount';END IF;
 SELECT * INTO last FROM public.org_expense_splits WHERE(org_id,expense_id)=(NEW.org_id,NEW.expense_id) ORDER BY version DESC LIMIT 1;
 IF NEW.version<>COALESCE(last.version,0)+1
  OR(NEW.dimension='NONE' AND(last.review_sequence IS DISTINCT FROM NEW.review_sequence OR last.dimension='NONE'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the split does not follow the last one';END IF;
 IF NOT public.org_expense_other_person(NEW.org_id,NEW.expense_id,NEW.actor_membership_id,NEW.operation_id)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a JOIN public.org_memberships m ON m.account_id=a.actor_id AND(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id)
   WHERE(a.org_id,a.operation_id,a.target_id,a.target_type,a.action)=(NEW.org_id,NEW.operation_id,NEW.expense_id,'expense.split','expense.split.changed'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='split actor or audit unavailable';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_expense_split_source BEFORE INSERT ON org_expense_splits FOR EACH ROW EXECUTE FUNCTION org_expense_split_source();

-- A complete split adds up and every part has at least one centavo, so no part
-- fits a version that was already committed.
CREATE FUNCTION org_expense_split_part_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE s public.org_expense_splits%ROWTYPE;used NUMERIC;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 SELECT * INTO s FROM public.org_expense_splits WHERE(org_id,expense_id,version)=(NEW.org_id,NEW.expense_id,NEW.version);
 SELECT COALESCE(sum(p.company_centavos),0) INTO used FROM public.org_expense_split_parts p WHERE(p.org_id,p.expense_id,p.version)=(NEW.org_id,NEW.expense_id,NEW.version);
 IF s.dimension IS DISTINCT FROM(CASE WHEN NEW.asset_id IS NULL THEN 'COST_CENTRE' ELSE 'ASSET' END) OR used+NEW.company_centavos>s.company_centavos
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the part does not fit the split';END IF;
 IF NOT EXISTS(SELECT 1 FROM public.org_cost_centres c WHERE(c.org_id,c.id)=(NEW.org_id,NEW.cost_centre_id) AND c.state='ACTIVE')
  AND NOT EXISTS(SELECT 1 FROM public.org_assets a WHERE(a.org_id,a.id)=(NEW.org_id,NEW.asset_id) AND a.state NOT IN('DRAFT','ARCHIVED'))
 THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_expense_split_part_source BEFORE INSERT ON org_expense_split_parts FOR EACH ROW EXECUTE FUNCTION org_expense_split_part_source();

-- B-BR-EMP-802..803. As in 000315, except that a line of a vehicle or a cost
-- centre reads the parts while the split in effect uses that dimension. Same
-- columns, still one row per line and expense.
CREATE OR REPLACE VIEW org_budget_facts WITH (security_invoker=true) AS
 SELECT l.org_id,l.id AS line_id,e.id AS expense_id,e.origin_kind,e.source_id,
        COALESCE(p.company_centavos,d.company_centavos,h.corrected_paid_centavos,e.company_centavos) AS company_centavos,
        COALESCE(d.state,h.state,e.review_state) AS review_state
 FROM org_budget_lines l JOIN org_expenses e ON l.org_id=e.org_id
   AND e.reporting_day>=l.period_start AND e.reporting_day<l.period_end
 LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(e.org_id,e.fueling_id)
 LEFT JOIN LATERAL (
   SELECT a.state,a.category,a.company_centavos,a.sequence FROM org_expense_review_entries a
   WHERE e.origin_kind='DIRECT' AND (a.org_id,a.expense_id)=(e.org_id,e.id)
   ORDER BY a.sequence DESC LIMIT 1
 ) d ON true
 LEFT JOIN LATERAL (
   SELECT a.state,a.corrected_paid_centavos FROM org_fueling_review_entries a
   WHERE e.origin_kind='FUELING' AND (a.org_id,a.fueling_id)=(e.org_id,e.fueling_id)
   ORDER BY a.sequence DESC LIMIT 1
 ) h ON true
 LEFT JOIN LATERAL (
   SELECT x.version,x.dimension FROM org_expense_splits x
   WHERE d.state='APPROVED' AND (l.cost_centre_id IS NOT NULL OR l.asset_id IS NOT NULL)
     AND (x.org_id,x.expense_id,x.review_sequence)=(e.org_id,e.id,d.sequence)
   ORDER BY x.version DESC LIMIT 1
 ) s ON s.dimension=(CASE WHEN l.asset_id IS NULL THEN 'COST_CENTRE' ELSE 'ASSET' END)
 LEFT JOIN org_expense_split_parts p ON (p.org_id,p.expense_id,p.version)=(e.org_id,e.id,s.version)
   AND (p.cost_centre_id=l.cost_centre_id OR p.asset_id=l.asset_id)
 WHERE (l.category IS NULL OR l.category=COALESCE(d.category,e.category))
  AND (l.unit_id IS NULL OR l.unit_id=e.unit_id)
  AND (l.cost_centre_id IS NULL OR CASE WHEN s.version IS NULL THEN l.cost_centre_id=e.cost_centre_id ELSE p.line IS NOT NULL END)
  AND (l.asset_id IS NULL OR CASE WHEN s.version IS NULL THEN l.asset_id=e.asset_id ELSE p.line IS NOT NULL END)
  AND (l.employee_id IS NULL OR l.employee_id=COALESCE(f.responsible_employee_id,e.author_employee_id));

-- At the commit, when every part is there: the exact sum, and the budget of the
-- lines that receive more than before (B-BR-EMP-806). Lines are locked in the
-- order of the approval guard.
CREATE FUNCTION org_expense_split_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 e public.org_expenses%ROWTYPE;
 earlier public.org_expense_splits%ROWTYPE;
 parts BIGINT;total NUMERIC;line RECORD;before BIGINT;consumed NUMERIC;
BEGIN
 SELECT count(*),COALESCE(sum(p.company_centavos),0) INTO parts,total FROM public.org_expense_split_parts p
  WHERE(p.org_id,p.expense_id,p.version)=(NEW.org_id,NEW.expense_id,NEW.version);
 IF(NEW.dimension='NONE' AND parts<>0) OR(NEW.dimension<>'NONE' AND(parts<2 OR total<>NEW.company_centavos))
 THEN RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_expense_split_total',MESSAGE='the parts do not add up to the approved amount';END IF;
 SELECT * INTO e FROM public.org_expenses WHERE(org_id,id)=(NEW.org_id,NEW.expense_id);
 SELECT * INTO earlier FROM public.org_expense_splits s WHERE(s.org_id,s.expense_id,s.review_sequence)=(NEW.org_id,NEW.expense_id,NEW.review_sequence)
  AND s.version<NEW.version ORDER BY s.version DESC LIMIT 1;
 FOR line IN
  SELECT l.id,l.limit_centavos,l.asset_id,l.cost_centre_id,f.company_centavos AS receives FROM public.org_budget_lines l
  JOIN public.org_budget_facts f ON(f.org_id,f.line_id)=(l.org_id,l.id)
  WHERE l.org_id=NEW.org_id AND(l.asset_id IS NOT NULL OR l.cost_centre_id IS NOT NULL)
   AND f.expense_id=NEW.expense_id AND f.review_state='APPROVED'
  ORDER BY l.id FOR UPDATE OF l
 LOOP
  before=NULL;
  IF earlier.dimension=(CASE WHEN line.asset_id IS NULL THEN 'COST_CENTRE' ELSE 'ASSET' END) THEN
   SELECT p.company_centavos INTO before FROM public.org_expense_split_parts p
    WHERE(p.org_id,p.expense_id,p.version)=(earlier.org_id,earlier.expense_id,earlier.version)
     AND(p.asset_id=line.asset_id OR p.cost_centre_id=line.cost_centre_id);
  ELSE
   before=CASE WHEN line.asset_id=e.asset_id OR line.cost_centre_id=e.cost_centre_id THEN NEW.company_centavos END;
  END IF;
  CONTINUE WHEN line.receives<=COALESCE(before,0);
  SELECT sum(f.company_centavos) INTO consumed FROM public.org_budget_facts f
   WHERE(f.org_id,f.line_id)=(NEW.org_id,line.id) AND f.review_state='APPROVED';
  IF consumed>line.limit_centavos THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_budget_limit',MESSAGE='budget capacity exceeded';
  END IF;
 END LOOP;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_expense_split_complete AFTER INSERT ON org_expense_splits
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_expense_split_complete();

-- The two functions that decide whether a place may be archived refuse a
-- foreign key that they do not know. They are the ones of 000316 and 000313
-- with the parts of a split added; a part is history and is not counted as use.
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
 OR(c.conrelid='public.org_held_fuelings'::regclass AND c.conname='org_held_fuelings_org_id_asset_id_fkey')
 OR(c.conrelid='public.org_expense_split_parts'::regclass AND c.conname='org_expense_split_parts_asset_fkey'))) THEN RAISE EXCEPTION USING ERRCODE='P7904',MESSAGE='asset usage source unavailable';END IF;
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
   OR(c.conrelid='public.org_checklist_runs'::regclass AND c.conname='org_checklist_runs_cost_centre_fkey')
   OR(c.conrelid='public.org_expense_split_parts'::regclass AND c.conname='org_expense_split_parts_cost_centre_fkey'))) THEN
  RAISE EXCEPTION USING ERRCODE='P7804',MESSAGE='cost-centre usage source unavailable';
 END IF;
 RETURN jsonb_build_object('assets',(SELECT count(DISTINCT p.asset_id) FROM public.org_asset_cost_centre_periods p JOIN public.org_assets a ON(a.org_id,a.id)=(p.org_id,p.asset_id)
  WHERE p.org_id=selected_org AND p.cost_centre_id=selected_centre AND(p.valid_to IS NULL OR p.valid_to>clock_timestamp()) AND a.state='ACTIVE'),'employees',0,'budgets',
   (SELECT count(*) FROM public.org_budget_lines b
    JOIN public.organizations o ON o.org_id=b.org_id
    WHERE b.org_id=selected_org AND b.cost_centre_id=selected_centre
      AND b.period_end>(clock_timestamp() AT TIME ZONE o.time_zone)::date),'operations',0);
END $$;
