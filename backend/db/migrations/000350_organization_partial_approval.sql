-- EMP-APPR-004 (B-BR-EMP-750..753). An approval of an expense may accept less
-- than the submitted company share, with a reason. The approval entry stores
-- the approved amount in company_centavos, where every total already reads it;
-- the entry before it and the signed receipt keep the submitted share.
ALTER TABLE org_approval_steps
 -- What this earlier approval accepted. NULL is the whole submitted share.
 ADD COLUMN approved_centavos BIGINT,
 ADD CONSTRAINT org_approval_steps_amount CHECK(approved_centavos IS NULL OR(approved_centavos>=1 AND source_kind='EXPENSE' AND reason<>''));

-- As in 000310, except for the company amount of an approval.
CREATE OR REPLACE FUNCTION org_expense_review_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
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
      ) OR (NEW.kind<>'RESUBMIT' AND (NEW.category,NEW.payer,NEW.paid_centavos)<>
        (last_entry.category,last_entry.payer,last_entry.paid_centavos))
      OR (NEW.kind<>'RESUBMIT' AND NEW.company_centavos<>last_entry.company_centavos
        AND NOT (NEW.kind='APPROVE' AND NEW.reason<>'' AND NEW.company_centavos>=1 AND NEW.company_centavos<last_entry.company_centavos)) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='expense review transition unavailable';
    END IF;
    NEW.recorded_at=clock_timestamp();
    RETURN NEW;
END $$;

-- As in 000349, and an approval in full (NULL) or above the lowest amount that
-- an earlier one gave is refused.
CREATE OR REPLACE FUNCTION org_approval_step_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 actor public.org_memberships%ROWTYPE;
 amount BIGINT;head_state TEXT;head_revision BIGINT;head_sequence BIGINT;people UUID[];author UUID;given INTEGER;lowest BIGINT;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 IF NEW.source_kind='FUELING' THEN
  SELECT r.state,r.revision,r.sequence,COALESCE(r.corrected_paid_centavos,f.paid_centavos),f.author_membership_id,
    ARRAY[public.org_sync_review_employee_canonical(f.org_id,f.author_employee_id),public.org_sync_review_employee_canonical(f.org_id,f.responsible_employee_id)]
   INTO head_state,head_revision,head_sequence,amount,author,people
   FROM public.org_fuelings f JOIN public.org_fueling_review_entries r ON(r.org_id,r.fueling_id)=(f.org_id,f.id)
   WHERE(f.org_id,f.id)=(NEW.org_id,NEW.source_id) ORDER BY r.sequence DESC LIMIT 1;
 ELSE
  SELECT r.state,r.revision,r.sequence,r.company_centavos,e.author_membership_id,ARRAY[public.org_sync_review_employee_canonical(e.org_id,e.author_employee_id)]
   INTO head_state,head_revision,head_sequence,amount,author,people
   FROM public.org_expenses e JOIN public.org_expense_review_entries r ON(r.org_id,r.expense_id)=(e.org_id,e.id)
   WHERE(e.org_id,e.id)=(NEW.org_id,NEW.source_id) ORDER BY r.sequence DESC LIMIT 1;
 END IF;
 IF head_state IS DISTINCT FROM 'IN_REVIEW' OR(head_revision,head_sequence)<>(NEW.revision,NEW.sequence) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the review does not accept an approval step';END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN NEW.employee_id=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 IF NEW.employee_id IS NULL OR actor.id=author OR NEW.employee_id=ANY(people)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.action)=
   (NEW.org_id,NEW.operation_id,actor.account_id,NEW.source_id,lower(NEW.source_kind)||'.review.approve'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approver is not available';END IF;
 SELECT count(*),min(s.approved_centavos) INTO given,lowest FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision);
 IF NEW.step<>given+1 OR NEW.step>=public.org_approval_levels(NEW.org_id,amount)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision) p(person)
   WHERE p.person IN(NEW.employee_id,public.org_approval_giver(NEW.org_id,NEW.operation_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approval step does not follow the last one';END IF;
 IF NEW.approved_centavos>=amount OR COALESCE(NEW.approved_centavos,amount)>lowest
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approved amount is not available',CONSTRAINT='org_approval_amount';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;

-- As in 000349, except that an expense is judged by the share that its author
-- submitted, which is in the entry before this one: a lower approved amount
-- never saves a person. The last approval keeps the lowest amount or lowers it.
CREATE OR REPLACE FUNCTION org_review_levels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE entry JSONB=to_jsonb(NEW);kind TEXT;source UUID;amount BIGINT;approved BIGINT;person UUID;given INTEGER;lowest BIGINT;
BEGIN
 IF TG_TABLE_NAME='org_fueling_review_entries' THEN
  kind='FUELING';source=(entry->>'fueling_id')::uuid;amount=(entry->>'corrected_paid_centavos')::bigint;
  IF amount IS NULL THEN SELECT f.paid_centavos INTO amount FROM public.org_fuelings f WHERE(f.org_id,f.id)=(NEW.org_id,source);END IF;
 ELSE
  kind='EXPENSE';source=(entry->>'expense_id')::uuid;approved=(entry->>'company_centavos')::bigint;
  SELECT r.company_centavos INTO amount FROM public.org_expense_review_entries r WHERE(r.org_id,r.expense_id,r.sequence)=(NEW.org_id,source,(entry->>'sequence')::bigint-1);
 END IF;
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO person FROM public.org_memberships m WHERE(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id);
 SELECT count(*),min(s.approved_centavos) INTO given,lowest FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,kind,source,NEW.revision);
 IF amount IS NULL OR person IS NULL OR given+1<public.org_approval_levels(NEW.org_id,amount)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,kind,source,NEW.revision) p(earlier)
   WHERE p.earlier IN(person,public.org_approval_giver(NEW.org_id,NEW.operation_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='another approval is needed',CONSTRAINT='org_approval_levels';END IF;
 IF approved>lowest THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approved amount is not available',CONSTRAINT='org_approval_amount';END IF;
 RETURN NEW;
END $$;
