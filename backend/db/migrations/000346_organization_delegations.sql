-- EMP-AUTH-007 (B-BR-EMP-720..728). A member passes, for a limited time, a
-- role that one of their own live assignments contains. A row grants nothing
-- by itself: the authority queries join it to that assignment and to both
-- people on every read, so it stops with them. The source is always a row of
-- org_role_assignments, never another delegation: there is no chain.
CREATE TABLE org_delegations(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 id UUID NOT NULL CHECK(id<>'00000000-0000-0000-0000-000000000000'::uuid),
 source_assignment_id UUID NOT NULL,
 delegator_membership_id UUID NOT NULL,
 delegate_membership_id UUID NOT NULL,
 role TEXT NOT NULL CHECK(role IN('FLEET_MANAGER','SUPERVISOR','FINANCE','APPROVER')),
 scope_type TEXT NOT NULL CHECK(scope_type IN('ORG','UNIT','COST_CENTRE','TEAM','ASSET')),
 -- Proven by the guard, like the assets of 000339 and 000341: a foreign key
 -- would make the fail-closed usage sources of 000206 count a right as use.
 scope_target UUID NOT NULL,
 valid_from TIMESTAMPTZ NOT NULL CHECK(isfinite(valid_from)),
 valid_to TIMESTAMPTZ NOT NULL CHECK(isfinite(valid_to)),
 reason TEXT NOT NULL CHECK(length(btrim(reason)) BETWEEN 1 AND 280 AND reason !~ '[[:cntrl:]]'),
 request_hash TEXT NOT NULL CHECK(request_hash~'^[a-f0-9]{64}$'),
 revision BIGINT NOT NULL DEFAULT 1 CHECK(revision IN(1,2)),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 ended_at TIMESTAMPTZ CHECK(isfinite(ended_at)),
 ended_by UUID,
 end_operation_id UUID,
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,end_operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,source_assignment_id) REFERENCES org_role_assignments(org_id,id),
 FOREIGN KEY(org_id,delegator_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,delegate_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,ended_by) REFERENCES org_memberships(org_id,id),
 CONSTRAINT org_delegations_not_oneself CHECK(delegator_membership_id<>delegate_membership_id),
 CONSTRAINT org_delegations_target CHECK((scope_type='ORG')=(scope_target=org_id)),
 -- BR-AUTH-008: the company setting may be lower, never higher.
 CONSTRAINT org_delegations_period CHECK(valid_to>valid_from AND valid_to-valid_from<=interval '4320 hours'),
 CONSTRAINT org_delegations_end CHECK((revision=2)=(ended_at IS NOT NULL) AND(ended_at IS NULL)=(ended_by IS NULL) AND(ended_at IS NULL)=(end_operation_id IS NULL))
);
-- The one read added to every authority decision: what this member received
-- and nobody ended. Empty for a company that never delegated.
CREATE INDEX org_delegations_received ON org_delegations(org_id,delegate_membership_id,valid_to) WHERE ended_at IS NULL;
CREATE INDEX org_delegations_given ON org_delegations(org_id,delegator_membership_id);
ALTER TABLE org_delegations ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_delegations FORCE ROW LEVEL SECURITY;
CREATE POLICY org_delegations_scope ON org_delegations
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_delegations FROM PUBLIC;
CREATE TRIGGER org_delegations_keep BEFORE DELETE OR TRUNCATE ON org_delegations
 FOR EACH STATEMENT EXECUTE FUNCTION org_identity_keep_history();

-- Second wall behind the application. Accounts first, in order, then the
-- organization: the order of every other change of access, so a creation, an
-- end, a role change and a suspension wait for each other.
CREATE FUNCTION org_delegation_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE source RECORD;target_state TEXT;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 IF TG_OP='UPDATE' THEN
  PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id FOR UPDATE;
  IF OLD.ended_at IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='delegation ended';END IF;
  IF NEW.revision<>OLD.revision+1 OR NEW.ended_at IS NULL
   OR ROW(NEW.org_id,NEW.id,NEW.source_assignment_id,NEW.delegator_membership_id,NEW.delegate_membership_id,NEW.role,NEW.scope_type,NEW.scope_target,NEW.valid_from,NEW.valid_to,NEW.reason,NEW.request_hash,NEW.created_at)
    IS DISTINCT FROM ROW(OLD.org_id,OLD.id,OLD.source_assignment_id,OLD.delegator_membership_id,OLD.delegate_membership_id,OLD.role,OLD.scope_type,OLD.scope_target,OLD.valid_from,OLD.valid_to,OLD.reason,OLD.request_hash,OLD.created_at)
  THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='delegation history cannot be rewritten';END IF;
  NEW.ended_at=clock_timestamp();
  RETURN NEW;
 END IF;
 PERFORM 1 FROM public.accounts a WHERE a.id IN(SELECT m.account_id FROM public.org_memberships m WHERE m.org_id=NEW.org_id AND m.id IN(NEW.delegator_membership_id,NEW.delegate_membership_id)) ORDER BY a.id FOR SHARE;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state IN('PENDING_SETUP','ACTIVE') FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept delegations';END IF;
 IF NEW.revision<>1 OR NEW.ended_at IS NOT NULL THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='invalid initial delegation';END IF;
 IF(SELECT count(*) FROM public.org_memberships m JOIN public.org_employee_identities e ON(e.org_id,e.id)=(m.org_id,m.employee_id) AND e.state='ACTIVE'
  JOIN public.accounts a ON a.id=m.account_id AND a.status='active'
  WHERE m.org_id=NEW.org_id AND m.id IN(NEW.delegator_membership_id,NEW.delegate_membership_id) AND m.state='ACTIVE'
   AND NOT EXISTS(SELECT 1 FROM public.payment_billing_exits x WHERE x.account_id=m.account_id AND x.reason='ACCOUNT_DELETION'))<>2
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='membership does not accept a delegation';END IF;
 -- The delegator holds the source now, and it contains role and scope. The
 -- pairs repeat the containment that the permission catalog proves.
 SELECT r.role,r.scope_type,r.scope_target INTO source FROM public.org_role_assignments r
 WHERE r.org_id=NEW.org_id AND r.id=NEW.source_assignment_id AND r.membership_id=NEW.delegator_membership_id AND r.ended_at IS NULL
  AND r.valid_from<=clock_timestamp() AND(r.valid_to IS NULL OR r.valid_to>clock_timestamp());
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='delegator does not hold the assignment';END IF;
 IF 'SELF' IN(source.scope_type,NEW.scope_type) OR NOT(source.scope_type='ORG' OR(source.scope_type,source.scope_target)=(NEW.scope_type,NEW.scope_target))
  OR NOT(source.role=NEW.role OR source.role='OWNER' OR source.role='ADMIN' AND NEW.role<>'FINANCE' OR source.role='FLEET_MANAGER' AND NEW.role='SUPERVISOR')
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='delegation exceeds the assignment';END IF;
 IF NEW.valid_from<clock_timestamp()-interval '5 minutes' OR NEW.valid_to<=GREATEST(NEW.valid_from,clock_timestamp()) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='delegation must start now or later and end after that';END IF;
 IF NEW.scope_type<>'ORG' THEN
  CASE NEW.scope_type
   WHEN 'UNIT' THEN SELECT state INTO target_state FROM public.org_units WHERE org_id=NEW.org_id AND id=NEW.scope_target;
   WHEN 'COST_CENTRE' THEN SELECT state INTO target_state FROM public.org_cost_centres WHERE org_id=NEW.org_id AND id=NEW.scope_target;
   WHEN 'TEAM' THEN SELECT state INTO target_state FROM public.org_teams WHERE org_id=NEW.org_id AND id=NEW.scope_target;
   ELSE SELECT state INTO target_state FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.scope_target;
  END CASE;
  IF target_state IS NULL THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
  IF NOT(target_state='ACTIVE' OR NEW.scope_type='ASSET' AND target_state IN('INACTIVE','DISPOSED')) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='scope target does not accept a delegation';END IF;
 END IF;
 IF EXISTS(SELECT 1 FROM public.org_delegations g WHERE g.org_id=NEW.org_id AND g.source_assignment_id=NEW.source_assignment_id AND g.id<>NEW.id AND g.ended_at IS NULL
  AND(g.delegate_membership_id,g.role,g.scope_type,g.scope_target)=(NEW.delegate_membership_id,NEW.role,NEW.scope_type,NEW.scope_target)
  AND tstzrange(g.valid_from,g.valid_to,'[)')&&tstzrange(NEW.valid_from,NEW.valid_to,'[)'))
 THEN RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='delegation interval overlaps';END IF;
 NEW.created_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_delegation_guard BEFORE INSERT OR UPDATE ON org_delegations FOR EACH ROW EXECUTE FUNCTION org_delegation_guard();
