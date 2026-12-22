-- EMP-FIN-007 (B-BR-EMP-820..829, EDR-446, EDR-447). What the company owes its
-- suppliers for approved expenses that it pays. Only the record, its payments,
-- their reversals and its cancellation are stored; the amount is always the sum
-- of what its expenses cost now. No stored row, trigger, function or view is
-- changed.

CREATE TABLE org_payable_entries (
 org_id UUID NOT NULL,
 payable_id UUID NOT NULL,
 sequence BIGINT NOT NULL CHECK(sequence>=1),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 kind TEXT NOT NULL CHECK(kind IN('RECORDED','PAYMENT','REVERSAL','CANCELLATION')),
 supplier_id UUID,
 document_number TEXT CHECK(document_number='' OR org_asset_text_valid(document_number,60,true)),
 due_on DATE CHECK(due_on BETWEEN '2000-01-01' AND '2099-12-31'),
 line_count SMALLINT CHECK(line_count BETWEEN 1 AND 100),
 amount_centavos BIGINT CHECK(amount_centavos BETWEEN 1 AND 1000000000000),
 paid_on DATE,
 method TEXT CHECK(method IN('PIX','TRANSFER','BANK_SLIP','CARD','CASH','OTHER')),
 note TEXT NOT NULL,
 reversed_id UUID,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,payable_id,sequence),
 CONSTRAINT org_payable_operation UNIQUE(org_id,id),
 CONSTRAINT org_payable_reversed_once UNIQUE(org_id,reversed_id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,payable_id) REFERENCES org_payable_entries(org_id,id),
 FOREIGN KEY(org_id,reversed_id) REFERENCES org_payable_entries(org_id,id),
 FOREIGN KEY(org_id,supplier_id) REFERENCES org_suppliers(org_id,id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_payable_shape CHECK((kind='RECORDED')=(payable_id=id) AND (kind='RECORDED')=(sequence=1)
  AND (kind='RECORDED')=(supplier_id IS NOT NULL) AND (kind='RECORDED')=(document_number IS NOT NULL) AND (kind='RECORDED')=(line_count IS NOT NULL)
  AND (kind='RECORDED' OR due_on IS NULL) AND (kind='REVERSAL')=(reversed_id IS NOT NULL)
  AND (kind IN('PAYMENT','REVERSAL'))=(amount_centavos IS NOT NULL) AND (kind IN('PAYMENT','REVERSAL'))=(paid_on IS NOT NULL)
  AND (kind IN('PAYMENT','REVERSAL'))=(method IS NOT NULL)
  AND CASE WHEN kind='RECORDED' THEN note='' ELSE org_asset_text_valid(note,280,true) OR (kind='PAYMENT' AND note='') END)
);
ALTER TABLE org_payable_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_payable_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY org_payable_entry_scope ON org_payable_entries
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_payable_entries FROM PUBLIC;
CREATE TRIGGER org_payable_entry_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_payable_entries
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- The expenses of a payable. Its record says how many there are, and each
-- position exists once, so none can be added later.
CREATE TABLE org_payable_lines (
 org_id UUID NOT NULL,
 payable_id UUID NOT NULL,
 position SMALLINT NOT NULL CHECK(position>=1),
 expense_id UUID NOT NULL,
 PRIMARY KEY(org_id,payable_id,position),
 UNIQUE(org_id,payable_id,expense_id),
 FOREIGN KEY(org_id,payable_id) REFERENCES org_payable_entries(org_id,id),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id)
);
CREATE INDEX org_payable_line_expense ON org_payable_lines(org_id,expense_id);
ALTER TABLE org_payable_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_payable_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY org_payable_line_scope ON org_payable_lines
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_payable_lines FROM PUBLIC;
CREATE TRIGGER org_payable_line_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_payable_lines
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- What each expense costs the company now, zero while it is not approved or when
-- an employee paid it, and the payable that has it, if any. A cancelled one has
-- no expense.
CREATE VIEW org_company_costs WITH (security_invoker=true) AS
 SELECT e.org_id,e.id AS expense_id,e.origin_kind,e.fueling_id,e.asset_id,e.reporting_day,
  COALESCE(d.category,e.category) AS category,
  CASE WHEN COALESCE(d.state,h.state,e.review_state)='APPROVED' AND COALESCE(d.payer,e.payer)='COMPANY'
   THEN COALESCE(d.company_centavos,h.corrected_paid_centavos,e.company_centavos) ELSE 0 END AS cost_centavos,
  (SELECT l.payable_id FROM org_payable_lines l WHERE (l.org_id,l.expense_id)=(e.org_id,e.id)
    AND NOT EXISTS (SELECT 1 FROM org_payable_entries c WHERE (c.org_id,c.payable_id,c.kind)=(l.org_id,l.payable_id,'CANCELLATION')) LIMIT 1) AS payable_id
 FROM org_expenses e
 LEFT JOIN LATERAL (
  SELECT a.state,a.category,a.payer,a.company_centavos FROM org_expense_review_entries a
  WHERE e.origin_kind='DIRECT' AND (a.org_id,a.expense_id)=(e.org_id,e.id)
  ORDER BY a.sequence DESC LIMIT 1
 ) d ON true
 LEFT JOIN LATERAL (
  SELECT a.state,a.corrected_paid_centavos FROM org_fueling_review_entries a
  WHERE e.origin_kind='FUELING' AND (a.org_id,a.fueling_id)=(e.org_id,e.fueling_id)
  ORDER BY a.sequence DESC LIMIT 1
 ) h ON true;
REVOKE ALL ON org_company_costs FROM PUBLIC;

-- The one definition of a balance. A cancelled payable owes zero.
CREATE VIEW org_payables WITH (security_invoker=true) AS
 SELECT r.org_id,r.payable_id,r.supplier_id,r.document_number,r.due_on,r.line_count,r.recorded_at,c.first_day,
  CASE WHEN p.cancelled THEN 0 ELSE c.cost_centavos END AS owed_centavos,p.paid_centavos,p.cancelled,p.entries
 FROM org_payable_entries r
 CROSS JOIN LATERAL (
  SELECT COALESCE(sum(k.cost_centavos),0)::bigint AS cost_centavos,min(k.reporting_day) AS first_day
  FROM org_payable_lines l JOIN org_company_costs k ON (k.org_id,k.expense_id)=(l.org_id,l.expense_id)
  WHERE (l.org_id,l.payable_id)=(r.org_id,r.payable_id)
 ) c
 CROSS JOIN LATERAL (
  SELECT COALESCE(sum(CASE e.kind WHEN 'PAYMENT' THEN e.amount_centavos WHEN 'REVERSAL' THEN -e.amount_centavos END),0)::bigint AS paid_centavos,
   bool_or(e.kind='CANCELLATION') AS cancelled,count(*) AS entries
  FROM org_payable_entries e WHERE (e.org_id,e.payable_id)=(r.org_id,r.payable_id)
 ) p WHERE r.kind='RECORDED';
REVOKE ALL ON org_payables FROM PUBLIC;

CREATE FUNCTION org_payable_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 held public.org_payables%ROWTYPE;
 paid public.org_payable_entries%ROWTYPE;
 today DATE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 SELECT timezone(time_zone,clock_timestamp())::date INTO today FROM public.organizations
  WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='payable organization unavailable';
 END IF;
 IF NOT EXISTS (SELECT 1 FROM public.org_memberships m JOIN public.org_audit_events a ON (a.org_id,a.actor_id)=(m.org_id,m.account_id)
   WHERE (m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id) AND m.state='ACTIVE' AND a.operation_id=NEW.id AND a.target_id=NEW.payable_id
    AND a.target_type='expense.payable' AND a.action='expense.payable.'||lower(NEW.kind)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='payable actor or audit unavailable';
 END IF;
 NEW.recorded_at=clock_timestamp();
 IF NEW.kind='RECORDED' THEN
  RETURN NEW;
 END IF;
 SELECT * INTO held FROM public.org_payables WHERE (org_id,payable_id)=(NEW.org_id,NEW.payable_id);
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='payable unavailable';
 END IF;
 IF held.cancelled OR NEW.sequence<>held.entries+1 THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='payable revision unavailable';
 END IF;
 IF NEW.kind='PAYMENT' AND (NEW.amount_centavos>held.owed_centavos-held.paid_centavos OR NEW.paid_on NOT BETWEEN held.first_day AND today)
   OR NEW.kind='CANCELLATION' AND held.paid_centavos<>0 THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_payable_bounds',MESSAGE='payable amount, day or payment unavailable';
 END IF;
 IF NEW.kind='REVERSAL' THEN
  SELECT * INTO paid FROM public.org_payable_entries
   WHERE (org_id,payable_id,id,kind)=(NEW.org_id,NEW.payable_id,NEW.reversed_id,'PAYMENT');
  IF NOT FOUND THEN
   RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='payable payment unavailable';
  END IF;
  NEW.amount_centavos=paid.amount_centavos; NEW.method=paid.method; NEW.paid_on=paid.paid_on;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_payable_source BEFORE INSERT ON org_payable_entries
 FOR EACH ROW EXECUTE FUNCTION org_payable_source();
CREATE TRIGGER org_supplier_choice BEFORE INSERT ON org_payable_entries
 FOR EACH ROW EXECUTE FUNCTION org_supplier_choice();

CREATE FUNCTION org_payable_line_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE cost public.org_company_costs%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='payable organization unavailable';
 END IF;
 SELECT * INTO cost FROM public.org_company_costs WHERE (org_id,expense_id)=(NEW.org_id,NEW.expense_id);
 IF NOT FOUND OR cost.cost_centavos=0
   OR NOT EXISTS (SELECT 1 FROM public.org_payable_entries r WHERE (r.org_id,r.id,r.kind)=(NEW.org_id,NEW.payable_id,'RECORDED') AND r.line_count>=NEW.position) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_payable_line_cost',MESSAGE='payable expense unavailable';
 END IF;
 IF cost.payable_id IS NOT NULL THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_payable_expense_once',MESSAGE='expense already in a payable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_payable_line_source BEFORE INSERT ON org_payable_lines
 FOR EACH ROW EXECUTE FUNCTION org_payable_line_source();

CREATE FUNCTION org_payable_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF (SELECT count(*) FROM public.org_payable_lines l WHERE (l.org_id,l.payable_id)=(NEW.org_id,NEW.payable_id))<>NEW.line_count
   OR NOT EXISTS (SELECT 1 FROM public.org_payables p WHERE (p.org_id,p.payable_id)=(NEW.org_id,NEW.payable_id) AND p.owed_centavos<=1000000000000) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_payable_complete',MESSAGE='payable without all of its expenses';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_payable_complete AFTER INSERT ON org_payable_entries
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.kind='RECORDED') EXECUTE FUNCTION org_payable_complete();
