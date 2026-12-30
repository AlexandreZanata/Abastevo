-- A proposal is not a payment. The immutable finance entry is the only source of a settlement.
CREATE TABLE org_advance_proposals(
 org_id uuid NOT NULL, id uuid NOT NULL, advance_id uuid NOT NULL, expense_id uuid NOT NULL, proposer uuid NOT NULL,
 amount_centavos bigint NOT NULL CHECK(amount_centavos BETWEEN 1 AND 1000000000000),
 advance_revision bigint NOT NULL CHECK(advance_revision>0),expense_revision bigint NOT NULL CHECK(expense_revision>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,advance_id) REFERENCES org_advance_entries(org_id,id),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
 FOREIGN KEY(org_id,proposer) REFERENCES org_memberships(org_id,id)
);
CREATE INDEX org_advance_proposal_cost ON org_advance_proposals(org_id,expense_id,expense_revision);
CREATE INDEX org_advance_proposal_history ON org_advance_proposals(org_id,advance_id,created_at DESC,id DESC);
CREATE TABLE org_advance_proposal_decisions(
 org_id uuid NOT NULL,id uuid NOT NULL,proposal_id uuid NOT NULL,reviewer uuid NOT NULL,settlement_id uuid,
 decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,id),UNIQUE(org_id,proposal_id),
 CHECK(settlement_id IS NULL OR settlement_id=id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,proposal_id) REFERENCES org_advance_proposals(org_id,id),
 FOREIGN KEY(org_id,reviewer) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,settlement_id) REFERENCES org_advance_entries(org_id,id)
);
ALTER TABLE org_advance_proposals ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_advance_proposals FORCE ROW LEVEL SECURITY;
ALTER TABLE org_advance_proposal_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_advance_proposal_decisions FORCE ROW LEVEL SECURITY;
CREATE POLICY org_advance_proposal_scope ON org_advance_proposals
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_advance_proposal_decision_scope ON org_advance_proposal_decisions
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_advance_proposals,org_advance_proposal_decisions FROM PUBLIC;
CREATE TRIGGER org_advance_proposal_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_advance_proposals
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();
CREATE TRIGGER org_advance_proposal_decision_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_advance_proposal_decisions
 FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

CREATE FUNCTION org_advance_proposal_check() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF TG_TABLE_NAME='org_advance_proposals' THEN
  IF NOT EXISTS (
   SELECT 1 FROM public.org_advances a
   JOIN public.org_reimbursements r ON (r.org_id,r.expense_id)=(a.org_id,NEW.expense_id)
   JOIN public.org_memberships m ON (m.org_id,m.id)=(a.org_id,NEW.proposer)
   JOIN public.org_audit_events e ON (e.org_id,e.actor_id,e.operation_id)=(m.org_id,m.account_id,NEW.id)
   WHERE (a.org_id,a.advance_id)=(NEW.org_id,NEW.advance_id) AND m.state='ACTIVE'
    AND (e.target_type,e.target_id,e.action)=('expense.advance',a.advance_id,'expense.advance.proposed')
    AND public.org_sync_review_employee_canonical(a.org_id,a.employee_id)=public.org_sync_review_employee_canonical(m.org_id,m.employee_id)
    AND public.org_sync_review_employee_canonical(r.org_id,r.employee_id)=public.org_sync_review_employee_canonical(m.org_id,m.employee_id)
    AND a.entries=NEW.advance_revision AND r.entries+1=NEW.expense_revision
    AND NEW.amount_centavos<=least(a.open_centavos,r.due_centavos-r.paid_centavos)
  ) THEN RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='invalid advance proposal'; END IF;
 ELSE
  IF NOT EXISTS (
   SELECT 1 FROM public.org_advance_proposals p
   JOIN public.org_memberships m ON (m.org_id,m.id)=(p.org_id,NEW.reviewer)
   JOIN public.org_memberships proposer ON (proposer.org_id,proposer.id)=(p.org_id,p.proposer)
   JOIN public.org_audit_events e ON (e.org_id,e.actor_id,e.operation_id)=(m.org_id,m.account_id,NEW.id)
   WHERE (p.org_id,p.id)=(NEW.org_id,NEW.proposal_id) AND m.state='ACTIVE'
    AND m.id<>p.proposer AND m.account_id IS DISTINCT FROM proposer.account_id
    AND public.org_sync_review_employee_canonical(m.org_id,m.employee_id) IS DISTINCT FROM public.org_sync_review_employee_canonical(proposer.org_id,proposer.employee_id)
    AND (NEW.settlement_id IS NULL AND (e.target_type,e.target_id,e.action)=('expense.advance',p.advance_id,'expense.advance.declined')
     OR NEW.settlement_id IS NOT NULL AND EXISTS(
      SELECT 1 FROM public.org_advance_movements s WHERE (s.org_id,s.id)=(p.org_id,NEW.settlement_id)
       AND (s.advance_id,s.expense_id,s.amount_centavos,s.kind)=(p.advance_id,p.expense_id,p.amount_centavos,'SETTLEMENT')))
  ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid advance decision'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_advance_proposal_check BEFORE INSERT ON org_advance_proposals
 FOR EACH ROW EXECUTE FUNCTION org_advance_proposal_check();
CREATE TRIGGER org_advance_decision_check BEFORE INSERT ON org_advance_proposal_decisions
 FOR EACH ROW EXECUTE FUNCTION org_advance_proposal_check();
