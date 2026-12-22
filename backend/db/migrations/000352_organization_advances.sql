-- EMP-FIN-003 (B-BR-EMP-770..779, EDR-437). Money given to an employee before
-- the expense, what came back and which reimbursement payments it covered. A
-- settlement is a payment of org_reimbursement_entries that this ledger names,
-- so both balances read one fact, and a release that knows only reimbursements
-- reverses it for both. No stored row, trigger or view is changed.
CREATE TABLE org_advance_entries (
 org_id UUID NOT NULL,
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 advance_id UUID NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN('GIVEN','SETTLEMENT','RETURN','REVERSAL')),
 employee_id UUID,
 payment_id UUID,
 reversed_id UUID,
 amount_centavos BIGINT NOT NULL CHECK(amount_centavos BETWEEN 1 AND 1000000000000),
 happened_on DATE NOT NULL CHECK(happened_on>='2000-01-01'),
 method TEXT NOT NULL CHECK(method IN('PIX','TRANSFER','CASH','PAYROLL','OTHER')),
 note TEXT NOT NULL,
 actor_membership_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),
 CONSTRAINT org_advance_reversed_once UNIQUE(org_id,reversed_id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,advance_id) REFERENCES org_advance_entries(org_id,id),
 FOREIGN KEY(org_id,reversed_id) REFERENCES org_advance_entries(org_id,id),
 FOREIGN KEY(org_id,payment_id) REFERENCES org_reimbursement_entries(org_id,id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_advance_shape CHECK((kind='GIVEN')=(employee_id IS NOT NULL) AND (kind='GIVEN')=(advance_id=id)
  AND (kind='SETTLEMENT')=(payment_id IS NOT NULL) AND (payment_id IS NULL OR payment_id=id) AND (kind='REVERSAL')=(reversed_id IS NOT NULL)
  AND (org_asset_text_valid(note,280,true) OR (kind IN('SETTLEMENT','RETURN') AND note='')))
);
CREATE INDEX org_advance_history ON org_advance_entries(org_id,advance_id);
CREATE INDEX org_advance_given ON org_advance_entries(org_id,happened_on,id) WHERE kind='GIVEN';
ALTER TABLE org_advance_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_advance_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY org_advance_scope ON org_advance_entries
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_advance_entries FROM PUBLIC;
CREATE TRIGGER org_advance_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_advance_entries
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

-- Every movement of an advance. part is what the movement changes: a reversal
-- changes the part of the entry it undoes. The reversal of a settlement is the
-- one of its payment.
CREATE VIEW org_advance_movements WITH (security_invoker=true) AS
 SELECT e.org_id,e.advance_id,e.id,e.kind,COALESCE(u.kind,e.kind) AS part,e.amount_centavos,e.happened_on,e.method,e.note,
  e.reversed_id,p.expense_id,e.recorded_at
 FROM org_advance_entries e
 LEFT JOIN org_advance_entries u ON (u.org_id,u.id)=(e.org_id,e.reversed_id)
 LEFT JOIN org_reimbursement_entries p ON (p.org_id,p.id)=(e.org_id,e.payment_id)
 UNION ALL
 SELECT s.org_id,s.advance_id,r.id,r.kind,s.kind,r.amount_centavos,r.paid_on,r.method,r.note,r.reversed_id,r.expense_id,r.recorded_at
 FROM org_advance_entries s JOIN org_reimbursement_entries r ON (r.org_id,r.reversed_id)=(s.org_id,s.payment_id);
REVOKE ALL ON org_advance_movements FROM PUBLIC;

-- The one definition of a balance. given = settled + returned + open.
CREATE VIEW org_advances WITH (security_invoker=true) AS
 SELECT g.org_id,g.id AS advance_id,g.employee_id,g.happened_on AS given_on,b.given_centavos,b.settled_centavos,b.returned_centavos,
  b.given_centavos-b.settled_centavos-b.returned_centavos AS open_centavos,b.entries
 FROM org_advance_entries g CROSS JOIN LATERAL (
  SELECT COALESCE(sum(v.change) FILTER(WHERE m.part='GIVEN'),0)::bigint AS given_centavos,
   COALESCE(sum(v.change) FILTER(WHERE m.part='SETTLEMENT'),0)::bigint AS settled_centavos,
   COALESCE(sum(v.change) FILTER(WHERE m.part='RETURN'),0)::bigint AS returned_centavos,count(*) AS entries
  FROM org_advance_movements m CROSS JOIN LATERAL (SELECT CASE m.kind WHEN 'REVERSAL' THEN -m.amount_centavos ELSE m.amount_centavos END AS change) v
  WHERE (m.org_id,m.advance_id)=(g.org_id,g.id)
 ) b WHERE g.kind='GIVEN';
REVOKE ALL ON org_advances FROM PUBLIC;

CREATE FUNCTION org_advance_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 held public.org_advances%ROWTYPE;
 undone public.org_advance_entries%ROWTYPE;
 paid public.org_reimbursement_entries%ROWTYPE;
 actor public.org_memberships%ROWTYPE;
 beneficiary UUID;
 today DATE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 -- The lock that also serializes every reimbursement entry.
 SELECT timezone(time_zone,clock_timestamp())::date INTO today FROM public.organizations
  WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='advance organization unavailable';
 END IF;
 IF NEW.kind<>'GIVEN' THEN
  SELECT * INTO held FROM public.org_advances WHERE (org_id,advance_id)=(NEW.org_id,NEW.advance_id);
  IF NOT FOUND THEN
   RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='advance unavailable';
  END IF;
 END IF;
 IF NEW.kind='SETTLEMENT' THEN
  -- Only a payment of this same command: an older one is not turned into a settlement.
  SELECT * INTO paid FROM public.org_reimbursement_entries
   WHERE (org_id,id,kind,method,actor_membership_id)=(NEW.org_id,NEW.payment_id,'PAYMENT','OTHER',NEW.actor_membership_id)
    AND recorded_at>=transaction_timestamp();
  IF NOT FOUND THEN
   RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='advance payment unavailable';
  END IF;
  NEW.amount_centavos=paid.amount_centavos; NEW.happened_on=paid.paid_on; NEW.method=paid.method; NEW.note=paid.note;
 END IF;
 SELECT * INTO actor FROM public.org_memberships
  WHERE (org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM public.org_audit_events a WHERE (a.org_id,a.operation_id,a.actor_id)=(NEW.org_id,NEW.id,actor.account_id)
   AND (a.target_type,a.target_id,a.action)=(CASE NEW.kind WHEN 'SETTLEMENT' THEN 'expense.reimbursement' ELSE 'expense.advance' END,
    CASE NEW.kind WHEN 'SETTLEMENT' THEN paid.expense_id ELSE NEW.advance_id END,
    CASE NEW.kind WHEN 'SETTLEMENT' THEN 'expense.reimbursement.payment' ELSE 'expense.advance.'||lower(NEW.kind) END)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='advance actor or audit unavailable';
 END IF;
 beneficiary=public.org_sync_review_employee_canonical(NEW.org_id,COALESCE(held.employee_id,NEW.employee_id));
 IF beneficiary IS NULL OR beneficiary=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id)
   OR EXISTS (SELECT 1 FROM public.org_memberships m WHERE m.org_id=NEW.org_id AND m.account_id=actor.account_id AND m.employee_id=beneficiary) THEN
  RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_advance_beneficiary',MESSAGE='advance recorded by its beneficiary';
 END IF;
 CASE NEW.kind
 WHEN 'GIVEN' THEN
  IF NEW.happened_on>today OR NOT EXISTS (SELECT 1 FROM public.org_employee_identities e WHERE (e.org_id,e.id)=(NEW.org_id,beneficiary) AND e.state='ACTIVE') THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_advance_bounds',MESSAGE='advance employee or day unavailable';
  END IF;
  NEW.employee_id=beneficiary;
 WHEN 'SETTLEMENT' THEN
  IF NEW.amount_centavos>held.open_centavos OR beneficiary IS DISTINCT FROM (SELECT public.org_sync_review_employee_canonical(r.org_id,r.employee_id)
    FROM public.org_reimbursements r WHERE (r.org_id,r.expense_id)=(NEW.org_id,paid.expense_id)) THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_advance_bounds',MESSAGE='advance amount or employee unavailable';
  END IF;
 WHEN 'RETURN' THEN
  IF NEW.amount_centavos>held.open_centavos OR NEW.happened_on NOT BETWEEN held.given_on AND today THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_advance_bounds',MESSAGE='advance amount or day unavailable';
  END IF;
 WHEN 'REVERSAL' THEN
  SELECT * INTO undone FROM public.org_advance_entries
   WHERE (org_id,advance_id,id)=(NEW.org_id,NEW.advance_id,NEW.reversed_id) AND kind IN('GIVEN','RETURN');
  IF NOT FOUND THEN
   RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='advance entry unavailable';
  END IF;
  IF undone.kind='GIVEN' AND held.open_centavos<>held.given_centavos THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_advance_bounds',MESSAGE='advance already settled or returned';
  END IF;
  NEW.amount_centavos=undone.amount_centavos; NEW.method=undone.method; NEW.happened_on=undone.happened_on;
 END CASE;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_advance_source BEFORE INSERT ON org_advance_entries
 FOR EACH ROW EXECUTE FUNCTION org_advance_source();
