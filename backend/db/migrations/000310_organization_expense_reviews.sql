-- EMP-EXP-005 / UC-APPR-01. A DIRECT source row itself supplies SUBMIT
-- (sequence 1). Appending later decisions leaves old readers, intake and
-- the one-origin constraint intact. No historical data is rewritten.
CREATE TABLE org_expense_review_entries (
    org_id UUID NOT NULL,
    expense_id UUID NOT NULL,
    sequence BIGINT NOT NULL CHECK(sequence >= 2),
    revision BIGINT NOT NULL CHECK(revision >= 1),
    kind TEXT NOT NULL,
    state TEXT NOT NULL,
    reason TEXT NOT NULL,
    actor_membership_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    category TEXT NOT NULL CHECK(category IN ('TOLL','PARKING','MAINTENANCE','LEASE','INSURANCE','FINE','OTHER')),
    payer TEXT NOT NULL CHECK(payer IN ('EMPLOYEE','COMPANY')),
    paid_centavos BIGINT NOT NULL CHECK(paid_centavos BETWEEN 0 AND 1000000000000),
    company_centavos BIGINT NOT NULL CHECK(company_centavos BETWEEN 0 AND paid_centavos),
    PRIMARY KEY(org_id,expense_id,sequence),
    UNIQUE(org_id,operation_id),
    FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
    FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
    FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
    CHECK (
        ((kind,state) IN (('RESUBMIT','SUBMITTED'),('OPEN','IN_REVIEW')) AND reason='')
        OR (kind='APPROVE' AND state='APPROVED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
        OR ((kind,state) IN (('RETURN','RETURNED'),('REJECT','REJECTED')) AND org_asset_text_valid(reason,280,true))
    )
);
ALTER TABLE org_expense_review_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_expense_review_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY org_expense_review_scope ON org_expense_review_entries
    USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_expense_review_entries FROM PUBLIC;
CREATE TRIGGER org_expense_review_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_expense_review_entries
    FOR EACH STATEMENT EXECUTE FUNCTION org_expense_keep_history();

CREATE FUNCTION org_expense_review_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
    e public.org_expenses%ROWTYPE;
    last_entry public.org_expense_review_entries%ROWTYPE;
    actor public.org_memberships%ROWTYPE;
    author_employee UUID;
    author_account UUID;
BEGIN
    IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
    END IF;
    PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense organization unavailable';
    END IF;
    SELECT * INTO e FROM public.org_expenses
        WHERE (org_id,id)=(NEW.org_id,NEW.expense_id) AND origin_kind='DIRECT';
    IF NOT FOUND THEN
        RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='expense unavailable';
    END IF;
    IF EXISTS (SELECT 1 FROM public.org_finance_periods
        WHERE org_id=NEW.org_id AND period_month=date_trunc('month',e.reporting_day)::date AND state='LOCKED') THEN
        RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='expense reporting period locked';
    END IF;
    SELECT * INTO actor FROM public.org_memberships
        WHERE (org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
    IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM public.org_employee_identities
        WHERE (org_id,id)=(NEW.org_id,actor.employee_id) AND state='ACTIVE' AND merged_into IS NULL) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense actor unavailable';
    END IF;
    SELECT owner_account_id INTO author_account FROM public.org_sync_operations
        WHERE (org_id,operation_id)=(NEW.org_id,e.operation_id);
    author_employee=public.org_sync_review_employee_canonical(NEW.org_id,e.author_employee_id);
    IF author_account IS NULL OR author_employee IS NULL
      OR (NEW.kind='RESUBMIT' AND (actor.account_id,actor.id,actor.employee_id)<>(author_account,e.author_membership_id,author_employee))
      OR (NEW.kind<>'RESUBMIT' AND (actor.id=e.author_membership_id OR actor.account_id=author_account OR actor.employee_id=author_employee))
      OR NOT EXISTS (
        SELECT 1 FROM public.org_audit_events a
        WHERE (a.org_id,a.operation_id,a.actor_id,a.target_id)=(NEW.org_id,NEW.operation_id,actor.account_id,NEW.expense_id)
          AND a.target_type='expense.review' AND a.action='expense.review.'||lower(NEW.kind)
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense review actor or audit mismatch';
    END IF;
    SELECT * INTO last_entry FROM public.org_expense_review_entries
        WHERE (org_id,expense_id)=(NEW.org_id,NEW.expense_id) ORDER BY sequence DESC LIMIT 1;
    IF NOT FOUND THEN
        last_entry.sequence=1;
        last_entry.revision=e.revision;
        last_entry.state=e.review_state;
        last_entry.category=e.category;
        last_entry.payer=e.payer;
        last_entry.paid_centavos=e.paid_centavos;
        last_entry.company_centavos=e.company_centavos;
    END IF;
    IF NEW.sequence<>last_entry.sequence+1
      OR NEW.revision<>last_entry.revision+(CASE WHEN NEW.kind='RESUBMIT' THEN 1 ELSE 0 END)
      OR (last_entry.state,NEW.kind) NOT IN (
        ('SUBMITTED','OPEN'),('IN_REVIEW','APPROVE'),('IN_REVIEW','RETURN'),('IN_REVIEW','REJECT'),('RETURNED','RESUBMIT')
      ) OR (NEW.kind<>'RESUBMIT' AND (NEW.category,NEW.payer,NEW.paid_centavos,NEW.company_centavos)<>
        (last_entry.category,last_entry.payer,last_entry.paid_centavos,last_entry.company_centavos)) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense review transition unavailable';
    END IF;
    NEW.recorded_at=clock_timestamp();
    RETURN NEW;
END $$;
CREATE TRIGGER org_expense_review_source BEFORE INSERT ON org_expense_review_entries
    FOR EACH ROW EXECUTE FUNCTION org_expense_review_source();
