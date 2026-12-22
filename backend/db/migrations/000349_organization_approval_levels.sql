-- EMP-APPR-002 (B-BR-EMP-746..749). A cost may need more than one approval.
-- The company says from which amount a second and a third person decide. Every
-- approval before the last one is a step of its own; the review stays open and
-- only the last approval counts the cost. The rule holds in the database, so an
-- application image that does not know the steps cannot skip them.
CREATE TABLE org_approval_policies(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 revision BIGINT NOT NULL CHECK(revision>=1),
 second_centavos BIGINT CHECK(second_centavos BETWEEN 1 AND 1000000000000),
 third_centavos BIGINT CHECK(third_centavos BETWEEN 1 AND 1000000000000),
 operation_id UUID NOT NULL,
 changed_by UUID NOT NULL,
 changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(changed_at)),
 PRIMARY KEY(org_id,revision),
 CHECK(third_centavos IS NULL OR(second_centavos IS NOT NULL AND third_centavos>second_centavos)),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,changed_by) REFERENCES org_memberships(org_id,id)
);
CREATE TABLE org_approval_steps(
 org_id UUID NOT NULL,
 source_kind TEXT NOT NULL CHECK(source_kind IN('FUELING','EXPENSE')),
 source_id UUID NOT NULL,
 -- The version of the record and the review sequence that this person judged.
 revision BIGINT NOT NULL CHECK(revision>=1),
 sequence BIGINT NOT NULL CHECK(sequence>=2),
 step SMALLINT NOT NULL CHECK(step BETWEEN 1 AND 2),
 reason TEXT NOT NULL CHECK(reason='' OR org_asset_text_valid(reason,280,true)),
 warning_notes JSONB NOT NULL CHECK(jsonb_typeof(warning_notes)='object'),
 actor_membership_id UUID NOT NULL,
 -- The guard writes the person behind the membership.
 employee_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,source_kind,source_id,revision,step),
 UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id)
);
ALTER TABLE org_approval_policies ENABLE ROW LEVEL SECURITY;ALTER TABLE org_approval_policies FORCE ROW LEVEL SECURITY;
ALTER TABLE org_approval_steps ENABLE ROW LEVEL SECURITY;ALTER TABLE org_approval_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY org_approval_policies_scope ON org_approval_policies
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_approval_steps_scope ON org_approval_steps
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_approval_policies,org_approval_steps FROM PUBLIC;
CREATE TRIGGER org_approval_policies_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_approval_policies FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();
CREATE TRIGGER org_approval_steps_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_approval_steps FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

-- How many approvals a cost of this amount needs now: the default of the
-- company settings, or more where the amount reaches a limit.
CREATE FUNCTION org_approval_levels(selected_org UUID,amount BIGINT) RETURNS INTEGER
LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT GREATEST(
  COALESCE((SELECT (v.settings_values->>'approval_levels_default')::integer FROM public.org_settings_heads h JOIN public.org_settings_versions v ON(v.org_id,v.revision)=(h.org_id,h.revision) WHERE h.org_id=selected_org),1),
  COALESCE((SELECT CASE WHEN amount>=p.third_centavos THEN 3 WHEN amount>=p.second_centavos THEN 2 ELSE 1 END
   FROM public.org_approval_policies p WHERE p.org_id=selected_org ORDER BY p.revision DESC LIMIT 1),1))
$$;
REVOKE ALL ON FUNCTION org_approval_levels(UUID,BIGINT) FROM PUBLIC;

-- Who passed the right that one recorded action used, if a delegation did
-- (B-BR-EMP-726).
CREATE FUNCTION org_approval_giver(selected_org UUID,operation UUID) RETURNS UUID LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) FROM public.org_audit_events a
 JOIN public.org_delegations g ON(g.org_id,g.id)=(a.org_id,a.delegation_id)
 JOIN public.org_memberships m ON(m.org_id,m.id)=(g.org_id,g.delegator_membership_id)
 WHERE(a.org_id,a.operation_id)=(selected_org,operation)
$$;
REVOKE ALL ON FUNCTION org_approval_giver(UUID,UUID) FROM PUBLIC;

-- The people behind the approvals of one version: who approved and who passed
-- the right. Neither gives another approval of it, alone or by a substitute.
CREATE FUNCTION org_approval_people(selected_org UUID,kind TEXT,source UUID,version BIGINT) RETURNS SETOF UUID LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 SELECT DISTINCT p.person FROM public.org_approval_steps s
 CROSS JOIN LATERAL(VALUES(public.org_sync_review_employee_canonical(s.org_id,s.employee_id)),(public.org_approval_giver(s.org_id,s.operation_id))) p(person)
 WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(selected_org,kind,source,version) AND p.person IS NOT NULL
$$;
REVOKE ALL ON FUNCTION org_approval_people(UUID,TEXT,UUID,BIGINT) FROM PUBLIC;

-- What the amount needs, what this version of the record has, and whether this
-- member is one of the people behind its approvals.
CREATE FUNCTION org_approval_standing(selected_org UUID,kind TEXT,source UUID,version BIGINT,amount BIGINT,member UUID)
RETURNS TABLE(required INTEGER,given INTEGER,mine BOOLEAN) LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 SELECT public.org_approval_levels(selected_org,amount),count(*)::integer,
  EXISTS(SELECT 1 FROM public.org_approval_people(selected_org,kind,source,version) p(person) WHERE p.person=
   (SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) FROM public.org_memberships m WHERE(m.org_id,m.id)=(selected_org,member)))
 FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(selected_org,kind,source,version)
$$;
REVOKE ALL ON FUNCTION org_approval_standing(UUID,TEXT,UUID,BIGINT,BIGINT,UUID) FROM PUBLIC;

CREATE FUNCTION org_approval_policy_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE last public.org_approval_policies%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO last FROM public.org_approval_policies WHERE org_id=NEW.org_id ORDER BY revision DESC LIMIT 1;
 IF NEW.revision<>COALESCE(last.revision,0)+1 OR(NEW.second_centavos,NEW.third_centavos) IS NOT DISTINCT FROM(last.second_centavos,last.third_centavos)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approval policy does not follow the last one';END IF;
 NEW.changed_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_approval_policy_guard BEFORE INSERT ON org_approval_policies FOR EACH ROW EXECUTE FUNCTION org_approval_policy_guard();

CREATE FUNCTION org_approval_step_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 actor public.org_memberships%ROWTYPE;
 amount BIGINT;head_state TEXT;head_revision BIGINT;head_sequence BIGINT;people UUID[];author UUID;given INTEGER;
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
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision);
 IF NEW.step<>given+1 OR NEW.step>=public.org_approval_levels(NEW.org_id,amount)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision) p(person)
   WHERE p.person IN(NEW.employee_id,public.org_approval_giver(NEW.org_id,NEW.operation_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approval step does not follow the last one';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_approval_step_guard BEFORE INSERT ON org_approval_steps FOR EACH ROW EXECUTE FUNCTION org_approval_step_guard();

-- The last approval needs the earlier ones, each from another person. It runs
-- after the guards of the review, which settle the amount of this version.
CREATE FUNCTION org_review_levels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE entry JSONB=to_jsonb(NEW);kind TEXT;source UUID;amount BIGINT;person UUID;given INTEGER;
BEGIN
 IF TG_TABLE_NAME='org_fueling_review_entries' THEN
  kind='FUELING';source=(entry->>'fueling_id')::uuid;amount=(entry->>'corrected_paid_centavos')::bigint;
  IF amount IS NULL THEN SELECT f.paid_centavos INTO amount FROM public.org_fuelings f WHERE(f.org_id,f.id)=(NEW.org_id,source);END IF;
 ELSE
  kind='EXPENSE';source=(entry->>'expense_id')::uuid;amount=(entry->>'company_centavos')::bigint;
 END IF;
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO person FROM public.org_memberships m WHERE(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id);
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,kind,source,NEW.revision);
 IF amount IS NULL OR person IS NULL OR given+1<public.org_approval_levels(NEW.org_id,amount)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,kind,source,NEW.revision) p(earlier)
   WHERE p.earlier IN(person,public.org_approval_giver(NEW.org_id,NEW.operation_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='another approval is needed',CONSTRAINT='org_approval_levels';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_review_levels BEFORE INSERT ON org_fueling_review_entries FOR EACH ROW WHEN(NEW.kind='APPROVE') EXECUTE FUNCTION org_review_levels_guard();
CREATE TRIGGER org_review_levels BEFORE INSERT ON org_expense_review_entries FOR EACH ROW WHEN(NEW.kind='APPROVE') EXECUTE FUNCTION org_review_levels_guard();
