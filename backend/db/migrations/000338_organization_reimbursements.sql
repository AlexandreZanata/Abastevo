-- EMP-FIN-002, EMP-FIN-004 (B-BR-EMP-666..669). An approved employee-paid
-- expense already is the obligation, so only its payments and reversals are
-- stored. No historical row is rewritten.
CREATE TABLE org_reimbursement_entries (
 org_id UUID NOT NULL,
 expense_id UUID NOT NULL,
 sequence BIGINT NOT NULL CHECK(sequence>=1),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 kind TEXT NOT NULL CHECK(kind IN('PAYMENT','REVERSAL')),
 amount_centavos BIGINT NOT NULL CHECK(amount_centavos BETWEEN 1 AND 1000000000000),
 paid_on DATE NOT NULL,
 method TEXT NOT NULL CHECK(method IN('PIX','TRANSFER','CASH','PAYROLL','OTHER')),
 note TEXT NOT NULL,
 reversed_id UUID,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,expense_id,sequence),
 CONSTRAINT org_reimbursement_operation UNIQUE(org_id,id),
 CONSTRAINT org_reimbursement_reversed_once UNIQUE(org_id,reversed_id),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,reversed_id) REFERENCES org_reimbursement_entries(org_id,id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_reimbursement_shape CHECK((kind='REVERSAL')=(reversed_id IS NOT NULL)
  AND (org_asset_text_valid(note,280,true) OR (kind='PAYMENT' AND note='')))
);
ALTER TABLE org_reimbursement_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_reimbursement_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY org_reimbursement_scope ON org_reimbursement_entries
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_reimbursement_entries FROM PUBLIC;
CREATE TRIGGER org_reimbursement_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_reimbursement_entries
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- One row per expense that an employee paid: what the approved review says the
-- company owes now, and what is recorded as paid. Every reader and the write
-- guard use this one definition.
CREATE VIEW org_reimbursements WITH (security_invoker=true) AS
 SELECT e.org_id,e.id AS expense_id,e.origin_kind,e.asset_id,e.reporting_day,
  COALESCE(d.category,e.category) AS category,
  COALESCE(f.responsible_employee_id,e.author_employee_id) AS employee_id,
  CASE WHEN COALESCE(d.state,h.state,e.review_state)='APPROVED' AND COALESCE(d.payer,e.payer)='EMPLOYEE'
   THEN COALESCE(d.company_centavos,h.corrected_paid_centavos,e.company_centavos) ELSE 0 END AS due_centavos,
  p.paid_centavos,p.entries
 FROM org_expenses e
 LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(e.org_id,e.fueling_id)
 LEFT JOIN LATERAL (
  SELECT a.state,a.category,a.payer,a.company_centavos FROM org_expense_review_entries a
  WHERE e.origin_kind='DIRECT' AND (a.org_id,a.expense_id)=(e.org_id,e.id)
  ORDER BY a.sequence DESC LIMIT 1
 ) d ON true
 LEFT JOIN LATERAL (
  SELECT a.state,a.corrected_paid_centavos FROM org_fueling_review_entries a
  WHERE e.origin_kind='FUELING' AND (a.org_id,a.fueling_id)=(e.org_id,e.fueling_id)
  ORDER BY a.sequence DESC LIMIT 1
 ) h ON true
 CROSS JOIN LATERAL (
  SELECT COALESCE(sum(CASE r.kind WHEN 'PAYMENT' THEN r.amount_centavos ELSE -r.amount_centavos END),0)::bigint AS paid_centavos,
   count(*) AS entries
  FROM org_reimbursement_entries r WHERE (r.org_id,r.expense_id)=(e.org_id,e.id)
 ) p
 WHERE COALESCE(d.payer,e.payer)='EMPLOYEE';
REVOKE ALL ON org_reimbursements FROM PUBLIC;

CREATE FUNCTION org_reimbursement_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 owed public.org_reimbursements%ROWTYPE;
 paid public.org_reimbursement_entries%ROWTYPE;
 actor public.org_memberships%ROWTYPE;
 beneficiary UUID;
 today DATE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 SELECT timezone(time_zone,clock_timestamp())::date INTO today FROM public.organizations
  WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reimbursement organization unavailable';
 END IF;
 SELECT * INTO owed FROM public.org_reimbursements WHERE (org_id,expense_id)=(NEW.org_id,NEW.expense_id);
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='reimbursement unavailable';
 END IF;
 SELECT * INTO actor FROM public.org_memberships
  WHERE (org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM public.org_audit_events a
   WHERE (a.org_id,a.operation_id,a.actor_id,a.target_id)=(NEW.org_id,NEW.id,actor.account_id,NEW.expense_id)
    AND a.target_type='expense.reimbursement' AND a.action='expense.reimbursement.'||lower(NEW.kind)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reimbursement actor or audit unavailable';
 END IF;
 beneficiary=public.org_sync_review_employee_canonical(NEW.org_id,owed.employee_id);
 IF beneficiary IS NULL OR beneficiary=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id)
   OR EXISTS (SELECT 1 FROM public.org_memberships m WHERE m.org_id=NEW.org_id AND m.account_id=actor.account_id AND m.employee_id=beneficiary) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_reimbursement_beneficiary',MESSAGE='reimbursement recorded by its beneficiary';
 END IF;
 IF NEW.sequence<>owed.entries+1 THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='reimbursement revision unavailable';
 END IF;
 IF NEW.kind='PAYMENT' THEN
  IF NEW.amount_centavos>owed.due_centavos-owed.paid_centavos OR NEW.paid_on NOT BETWEEN owed.reporting_day AND today THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_reimbursement_bounds',MESSAGE='reimbursement amount or day unavailable';
  END IF;
 ELSE
  SELECT * INTO paid FROM public.org_reimbursement_entries
   WHERE (org_id,expense_id,id,kind)=(NEW.org_id,NEW.expense_id,NEW.reversed_id,'PAYMENT');
  IF NOT FOUND THEN
   RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='reimbursement payment unavailable';
  END IF;
  NEW.amount_centavos=paid.amount_centavos; NEW.method=paid.method; NEW.paid_on=paid.paid_on;
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_reimbursement_source BEFORE INSERT ON org_reimbursement_entries
 FOR EACH ROW EXECUTE FUNCTION org_reimbursement_source();
