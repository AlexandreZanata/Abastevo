-- EMP-BUDG-002. The approved review is the one posting per expense.
-- A line created over existing facts includes them without a backfill.
CREATE TABLE org_budget_lines (
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 actor_membership_id UUID NOT NULL,
 period_start DATE NOT NULL,
 period_end DATE NOT NULL,
 dimension TEXT NOT NULL CHECK(dimension IN('ORGANIZATION','UNIT','COST_CENTRE','ASSET','EMPLOYEE')),
 unit_id UUID,
 cost_centre_id UUID,
 asset_id UUID,
 employee_id UUID,
 category TEXT CHECK(category IN('TOLL','PARKING','MAINTENANCE','LEASE','INSURANCE','FINE','OTHER','FUEL')),
 limit_centavos BIGINT NOT NULL CHECK(limit_centavos BETWEEN 0 AND 1000000000000),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,unit_id) REFERENCES org_units(org_id,id),
 FOREIGN KEY(org_id,cost_centre_id) REFERENCES org_cost_centres(org_id,id),
 FOREIGN KEY(org_id,asset_id) REFERENCES org_assets(org_id,id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id),
 CHECK(period_start>=DATE '0001-01-01' AND period_start<period_end AND period_end<=DATE '9999-12-31'),
 CHECK((dimension='UNIT')=(unit_id IS NOT NULL) AND (dimension='COST_CENTRE')=(cost_centre_id IS NOT NULL)
   AND (dimension='ASSET')=(asset_id IS NOT NULL) AND (dimension='EMPLOYEE')=(employee_id IS NOT NULL))
);
CREATE INDEX org_budget_periods ON org_budget_lines(org_id,period_start,period_end);
ALTER TABLE org_budget_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_budget_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY org_budget_scope ON org_budget_lines
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_budget_lines FROM PUBLIC;
CREATE TRIGGER org_budget_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_budget_lines
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

CREATE FUNCTION org_budget_line_origin() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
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
 NEW.created_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_budget_line_origin BEFORE INSERT ON org_budget_lines
 FOR EACH ROW EXECUTE FUNCTION org_budget_line_origin();

-- Share the exact scope predicate across reads and posting checks. Physical
-- origin uniqueness and latest review selection prevent double charging.
CREATE VIEW org_budget_facts WITH (security_invoker=true) AS
 SELECT l.org_id,l.id AS line_id,e.id AS expense_id,e.origin_kind,e.source_id,
        COALESCE(d.company_centavos,e.company_centavos) AS company_centavos,
        COALESCE(d.state,h.state,e.review_state) AS review_state
 FROM org_budget_lines l JOIN org_expenses e ON l.org_id=e.org_id
   AND e.reporting_day>=l.period_start AND e.reporting_day<l.period_end
 LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(e.org_id,e.fueling_id)
 LEFT JOIN LATERAL (
   SELECT a.state,a.category,a.company_centavos FROM org_expense_review_entries a
   WHERE e.origin_kind='DIRECT' AND (a.org_id,a.expense_id)=(e.org_id,e.id)
   ORDER BY a.sequence DESC LIMIT 1
 ) d ON true
 LEFT JOIN LATERAL (
   SELECT a.state FROM org_fueling_review_entries a
   WHERE e.origin_kind='FUELING' AND (a.org_id,a.fueling_id,a.revision)=(e.org_id,e.fueling_id,e.source_revision)
   ORDER BY a.sequence DESC LIMIT 1
 ) h ON true
 WHERE (l.category IS NULL OR l.category=COALESCE(d.category,e.category))
  AND (l.unit_id IS NULL OR l.unit_id=e.unit_id)
  AND (l.cost_centre_id IS NULL OR l.cost_centre_id=e.cost_centre_id)
  AND (l.asset_id IS NULL OR l.asset_id=e.asset_id)
  AND (l.employee_id IS NULL OR l.employee_id=COALESCE(f.responsible_employee_id,e.author_employee_id));
REVOKE ALL ON org_budget_facts FROM PUBLIC;

-- Run after the source transition, inside its transaction. A failing check
-- also rolls back its audit. This protects earlier deployed review writers.
CREATE FUNCTION org_budget_guard_approval() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 source_kind text;
 source_key uuid;
 line record;
 consumed numeric;
BEGIN
 IF TG_TABLE_NAME='org_fueling_review_entries' THEN
   source_kind='FUELING'; source_key=NEW.fueling_id;
 ELSE
   source_kind='DIRECT'; source_key=NEW.expense_id;
 END IF;
 FOR line IN
  SELECT l.id,l.limit_centavos FROM public.org_budget_lines l
  JOIN public.org_budget_facts f ON (f.org_id,f.line_id)=(l.org_id,l.id)
  WHERE l.org_id=NEW.org_id AND f.origin_kind=source_kind AND f.source_id=source_key
    AND f.review_state='APPROVED' AND f.company_centavos>0
  ORDER BY l.id FOR UPDATE OF l
 LOOP
  SELECT sum(f.company_centavos) INTO consumed FROM public.org_budget_facts f
   WHERE (f.org_id,f.line_id)=(NEW.org_id,line.id) AND f.review_state='APPROVED';
  IF consumed>line.limit_centavos THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_budget_limit',MESSAGE='budget capacity exceeded';
  END IF;
 END LOOP;
 RETURN NEW;
END $$;
CREATE TRIGGER org_budget_expense_posting AFTER INSERT ON org_expense_review_entries
 FOR EACH ROW WHEN (NEW.state='APPROVED') EXECUTE FUNCTION org_budget_guard_approval();
CREATE TRIGGER org_budget_fueling_posting AFTER INSERT ON org_fueling_review_entries
 FOR EACH ROW WHEN (NEW.state='APPROVED') EXECUTE FUNCTION org_budget_guard_approval();
