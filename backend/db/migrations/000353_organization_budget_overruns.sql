-- EMP-BUDG-004 (B-BR-EMP-790..796). A company may let an approval pass a budget
-- line as an exception. The rule is append-only. An exception belongs to one
-- approval and names every line that it passes, by how much at that moment. It
-- changes no limit and no total: consumption stays what org_budget_facts reads.
CREATE TABLE org_budget_overrun_policies(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 revision BIGINT NOT NULL CHECK(revision>=1),
 allowed BOOLEAN NOT NULL,
 -- How far above its limit a line may stay after the approval. NULL has no maximum.
 maximum_centavos BIGINT CHECK(maximum_centavos BETWEEN 1 AND 1000000000000),
 operation_id UUID NOT NULL,
 changed_by UUID NOT NULL,
 changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(changed_at)),
 PRIMARY KEY(org_id,revision),
 CHECK(allowed OR maximum_centavos IS NULL),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,changed_by) REFERENCES org_memberships(org_id,id)
);
CREATE TABLE org_budget_exceptions(
 org_id UUID NOT NULL,
 -- The operation of the approval.
 operation_id UUID NOT NULL,
 source_kind TEXT NOT NULL CHECK(source_kind IN('FUELING','EXPENSE')),
 source_id UUID NOT NULL,
 -- The review entry that the approval adds.
 sequence BIGINT NOT NULL CHECK(sequence>=3),
 policy_revision BIGINT NOT NULL CHECK(policy_revision>=1),
 reason TEXT NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 actor_membership_id UUID NOT NULL,
 -- The guard writes the person behind the membership.
 employee_id UUID NOT NULL,
 -- The delegation of the budget right, when it is not the person's own. The
 -- audit event names the one of the review right.
 delegation_id UUID,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,operation_id),
 UNIQUE(org_id,source_kind,source_id,sequence),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 -- Checked at the end, so that the guard of the lines answers first.
 FOREIGN KEY(org_id,policy_revision) REFERENCES org_budget_overrun_policies(org_id,revision) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id),
 FOREIGN KEY(org_id,delegation_id) REFERENCES org_delegations(org_id,id)
);
CREATE TABLE org_budget_exception_lines(
 org_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 line_id UUID NOT NULL,
 -- The consumption with this approval, less the limit, which never changes.
 over_centavos BIGINT NOT NULL CHECK(over_centavos>=1),
 PRIMARY KEY(org_id,operation_id,line_id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_budget_exceptions(org_id,operation_id),
 FOREIGN KEY(org_id,line_id) REFERENCES org_budget_lines(org_id,id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX org_budget_exception_lines_line ON org_budget_exception_lines(org_id,line_id);
ALTER TABLE org_budget_overrun_policies ENABLE ROW LEVEL SECURITY;ALTER TABLE org_budget_overrun_policies FORCE ROW LEVEL SECURITY;
ALTER TABLE org_budget_exceptions ENABLE ROW LEVEL SECURITY;ALTER TABLE org_budget_exceptions FORCE ROW LEVEL SECURITY;
ALTER TABLE org_budget_exception_lines ENABLE ROW LEVEL SECURITY;ALTER TABLE org_budget_exception_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY org_budget_overrun_policies_scope ON org_budget_overrun_policies
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_budget_exceptions_scope ON org_budget_exceptions
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_budget_exception_lines_scope ON org_budget_exception_lines
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_budget_overrun_policies,org_budget_exceptions,org_budget_exception_lines FROM PUBLIC;
CREATE TRIGGER org_budget_overrun_policies_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_budget_overrun_policies FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();
CREATE TRIGGER org_budget_exceptions_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_budget_exceptions FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();
CREATE TRIGGER org_budget_exception_lines_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_budget_exception_lines FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

CREATE FUNCTION org_budget_overrun_policy_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE last public.org_budget_overrun_policies%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO last FROM public.org_budget_overrun_policies WHERE org_id=NEW.org_id ORDER BY revision DESC LIMIT 1;
 IF NEW.revision<>COALESCE(last.revision,0)+1 OR(NEW.allowed,NEW.maximum_centavos) IS NOT DISTINCT FROM(COALESCE(last.allowed,false),last.maximum_centavos)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a JOIN public.org_memberships m ON(m.org_id,m.account_id)=(a.org_id,a.actor_id)
   WHERE(a.org_id,a.operation_id,a.action,m.id,m.state)=(NEW.org_id,NEW.operation_id,'budget.overrun_policy.changed',NEW.changed_by,'ACTIVE'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the overrun rule does not follow the last one';END IF;
 NEW.changed_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_budget_overrun_policy_guard BEFORE INSERT ON org_budget_overrun_policies FOR EACH ROW EXECUTE FUNCTION org_budget_overrun_policy_guard();

-- Who has a part in the version under decision and makes no exception for it,
-- alone or by a substitute: the author, the responsible employee, who proposed
-- the correction, and who already approved this version.
CREATE FUNCTION org_budget_exception_people(selected_org UUID,selected_kind TEXT,selected_source UUID) RETURNS SETOF UUID LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 WITH fueling AS(
  SELECT f.org_id,f.id,f.author_employee_id AS author,f.responsible_employee_id AS responsible,public.org_fueling_amendment_open(f.org_id,f.id) AS proposal,
   (SELECT max(r.revision) FROM public.org_fueling_review_entries r WHERE(r.org_id,r.fueling_id)=(f.org_id,f.id)) AS judged
  FROM public.org_fuelings f WHERE selected_kind='FUELING' AND(f.org_id,f.id)=(selected_org,selected_source)
 ),expense AS(
  SELECT e.org_id,e.id,e.author_employee_id AS author,
   (SELECT max(r.revision) FROM public.org_expense_review_entries r WHERE(r.org_id,r.expense_id)=(e.org_id,e.id)) AS judged
  FROM public.org_expenses e WHERE selected_kind='EXPENSE' AND(e.org_id,e.id)=(selected_org,selected_source)
 )
 SELECT DISTINCT p.person FROM(
  SELECT public.org_sync_review_employee_canonical(e.org_id,e.author) FROM expense e
  UNION ALL SELECT public.org_sync_review_employee_canonical(f.org_id,f.author) FROM fueling f
  UNION ALL SELECT public.org_sync_review_employee_canonical(f.org_id,f.responsible) FROM fueling f
  UNION ALL SELECT a FROM fueling f CROSS JOIN LATERAL public.org_fueling_amendment_people(f.org_id,f.proposal) a
  UNION ALL SELECT a FROM expense e CROSS JOIN LATERAL public.org_approval_people(e.org_id,'EXPENSE',e.id,e.judged) a
  UNION ALL SELECT a FROM fueling f CROSS JOIN LATERAL public.org_approval_people(f.org_id,CASE WHEN f.proposal IS NULL THEN 'FUELING' ELSE 'FUELING_AMENDMENT' END,
   COALESCE(f.proposal,f.id),CASE WHEN f.proposal IS NULL THEN f.judged ELSE f.judged+1 END) a
 ) p(person) WHERE p.person IS NOT NULL
$$;
REVOKE ALL ON FUNCTION org_budget_exception_people(UUID,TEXT,UUID) FROM PUBLIC;

-- The exception comes before the entry of its approval, by the same person.
CREATE FUNCTION org_budget_exception_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;head BIGINT;people UUID[];giver UUID;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 IF NEW.source_kind='FUELING' THEN SELECT max(r.sequence) INTO head FROM public.org_fueling_review_entries r WHERE(r.org_id,r.fueling_id)=(NEW.org_id,NEW.source_id);
 ELSE SELECT max(r.sequence) INTO head FROM public.org_expense_review_entries r WHERE(r.org_id,r.expense_id)=(NEW.org_id,NEW.source_id);END IF;
 IF NEW.sequence IS DISTINCT FROM head+1 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the budget exception does not follow the review';END IF;
 SELECT array_agg(p) INTO people FROM public.org_budget_exception_people(NEW.org_id,NEW.source_kind,NEW.source_id) p;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN NEW.employee_id=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 IF NEW.employee_id IS NULL OR people IS NULL OR NEW.employee_id=ANY(people) OR public.org_approval_giver(NEW.org_id,NEW.operation_id)=ANY(people)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.reason_code)=
   (NEW.org_id,NEW.operation_id,actor.account_id,NEW.source_id,'budget_exception')
   AND a.action IN(lower(NEW.source_kind)||'.review.approve',lower(NEW.source_kind)||'.review.amend'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the person cannot make a budget exception';END IF;
 IF NEW.delegation_id IS NOT NULL THEN
  SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO giver FROM public.org_delegations g
   JOIN public.org_memberships m ON(m.org_id,m.id)=(g.org_id,g.delegator_membership_id)
   WHERE(g.org_id,g.id,g.delegate_membership_id)=(NEW.org_id,NEW.delegation_id,actor.id) AND g.ended_at IS NULL AND clock_timestamp()>=g.valid_from AND clock_timestamp()<g.valid_to;
  IF giver IS NULL OR giver=ANY(people) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the delegation does not reach a budget exception';END IF;
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_budget_exception_guard BEFORE INSERT ON org_budget_exceptions FOR EACH ROW EXECUTE FUNCTION org_budget_exception_guard();

-- Whether the approval of an exception is in the review history.
CREATE FUNCTION org_budget_exception_posted(selected_org UUID,operation UUID) RETURNS BOOLEAN LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 SELECT EXISTS(SELECT 1 FROM public.org_budget_exceptions x JOIN public.org_fueling_review_entries r ON(r.org_id,r.operation_id,r.fueling_id,r.sequence)=(x.org_id,x.operation_id,x.source_id,x.sequence)
   WHERE(x.org_id,x.operation_id,x.source_kind)=(selected_org,operation,'FUELING') AND r.state='APPROVED')
  OR EXISTS(SELECT 1 FROM public.org_budget_exceptions x JOIN public.org_expense_review_entries r ON(r.org_id,r.operation_id,r.expense_id,r.sequence)=(x.org_id,x.operation_id,x.source_id,x.sequence)
   WHERE(x.org_id,x.operation_id,x.source_kind)=(selected_org,operation,'EXPENSE') AND r.state='APPROVED')
$$;

-- The posting guard compares the lines, so none is added after it ran.
CREATE FUNCTION org_budget_exception_line_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF public.org_budget_exception_posted(NEW.org_id,NEW.operation_id) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the budget exception is closed';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_budget_exception_line_guard BEFORE INSERT ON org_budget_exception_lines FOR EACH ROW EXECUTE FUNCTION org_budget_exception_line_guard();

CREATE FUNCTION org_budget_exception_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NOT public.org_budget_exception_posted(NEW.org_id,NEW.operation_id) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='a budget exception needs its approval';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_budget_exception_complete AFTER INSERT ON org_budget_exceptions
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_budget_exception_complete();

-- The rule of 000311 and 000351 with the exception. Every line that the
-- approval passes is collected first. The approval stands when no line is
-- passed, or when its exception names the rule in force, these lines and these
-- amounts. The refusal carries the lines, which the application shows only to
-- who may decide.
CREATE OR REPLACE FUNCTION org_budget_guard_approval() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 source_kind text;
 source_key uuid;
 raised boolean=true;
 line record;
 consumed numeric;
 passed jsonb='[]';
 exception public.org_budget_exceptions%ROWTYPE;
 rule public.org_budget_overrun_policies%ROWTYPE;
BEGIN
 IF TG_TABLE_NAME='org_fueling_review_entries' THEN
   source_kind='FUELING'; source_key=NEW.fueling_id;
   IF NEW.kind='AMEND' AND NEW.corrected_paid_centavos<=(SELECT COALESCE(p.corrected_paid_centavos,f.paid_centavos)
     FROM public.org_fueling_review_entries p JOIN public.org_fuelings f ON (f.org_id,f.id)=(p.org_id,p.fueling_id)
     WHERE (p.org_id,p.fueling_id,p.sequence)=(NEW.org_id,NEW.fueling_id,NEW.sequence-1)) THEN raised=false; END IF;
 ELSE
   source_kind='DIRECT'; source_key=NEW.expense_id;
 END IF;
 IF raised THEN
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
    passed=passed||jsonb_build_object('line_id',line.id,'over_centavos',(consumed-line.limit_centavos)::text);
   END IF;
  END LOOP;
 END IF;
 SELECT * INTO exception FROM public.org_budget_exceptions x WHERE (x.org_id,x.operation_id)=(NEW.org_id,NEW.operation_id);
 IF passed='[]' THEN
  IF exception.operation_id IS NOT NULL THEN
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_budget_exception_unneeded',MESSAGE='the approval passes no budget line';
  END IF;
  RETURN NEW;
 END IF;
 SELECT * INTO rule FROM public.org_budget_overrun_policies p WHERE p.org_id=NEW.org_id ORDER BY p.revision DESC LIMIT 1;
 IF (exception.source_kind,exception.source_id,exception.sequence,exception.actor_membership_id,exception.policy_revision) IS NOT DISTINCT FROM
     (CASE source_kind WHEN 'DIRECT' THEN 'EXPENSE' ELSE source_kind END,source_key,NEW.sequence,NEW.actor_membership_id,rule.revision)
   AND rule.allowed
   AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(passed) p WHERE (p->>'over_centavos')::numeric>rule.maximum_centavos)
   AND passed=(SELECT jsonb_agg(jsonb_build_object('line_id',x.line_id,'over_centavos',x.over_centavos::text) ORDER BY x.line_id)
     FROM public.org_budget_exception_lines x WHERE (x.org_id,x.operation_id)=(NEW.org_id,NEW.operation_id)) THEN RETURN NEW; END IF;
 RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_budget_limit',MESSAGE='budget capacity exceeded',DETAIL=passed::text;
END $$;
