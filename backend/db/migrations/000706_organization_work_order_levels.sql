-- BR-MAINT-022, BR-REV-008. The quote of a work order follows the approval
-- limits of the company (000349): an approval that is not the last one is a step,
-- and the order stays QUOTED. The rule holds in the database, so an application
-- image that does not know the steps cannot approve alone what needs two people.
ALTER TABLE org_approval_steps DROP CONSTRAINT org_approval_steps_source_kind_check,
 ADD CONSTRAINT org_approval_steps_source_kind_check CHECK(source_kind IN('FUELING','EXPENSE','FUELING_AMENDMENT','WORK_ORDER'));

-- The version that the approvals judge: the revision in which the quote of now
-- was chosen. A hold of the vehicle changes the revision of the order and not the
-- quote. The server before 000701 writes a quote on the order only, also after a
-- return to its version, so the last kept quote counts only while it is the quote
-- of the order. Without one, the order counts its own revision.
CREATE FUNCTION org_work_order_quote_version(selected_org UUID,selected_order UUID) RETURNS BIGINT LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT COALESCE((SELECT q.order_revision FROM (
   SELECT x.order_revision,x.supplier_id,x.total_cents,x.valid_until FROM public.org_work_order_quotes x
   WHERE (x.org_id,x.work_order_id)=(o.org_id,o.id) AND x.selected ORDER BY x.order_revision DESC LIMIT 1) q
  WHERE (q.supplier_id,q.total_cents,q.valid_until) IS NOT DISTINCT FROM (o.supplier_id,o.selected_quote_cents,o.quote_valid_until)),o.revision)
 FROM public.org_work_orders o WHERE (o.org_id,o.id)=(selected_org,selected_order)
$$;

CREATE FUNCTION org_work_order_step_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;requester UUID;o public.org_work_orders%ROWTYPE;given INTEGER;giver UUID=public.org_approval_giver(NEW.org_id,NEW.operation_id);
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 SELECT * INTO o FROM public.org_work_orders WHERE(org_id,id)=(NEW.org_id,NEW.source_id) FOR UPDATE;
 IF NOT FOUND OR o.state<>'QUOTED' OR o.selected_quote_cents IS NULL OR NEW.revision<>public.org_work_order_quote_version(NEW.org_id,o.id)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the work order does not accept an approval step';END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN NEW.employee_id=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO requester FROM public.org_memberships m WHERE(m.org_id,m.id)=(NEW.org_id,o.requester_membership_id);
 IF NEW.employee_id IS NULL OR actor.id=o.requester_membership_id OR requester IN(NEW.employee_id,giver)
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.target_type,a.action)=
   (NEW.org_id,NEW.operation_id,actor.account_id,o.id,'workorder','maint.workorder.reviewed'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approver is not available';END IF;
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision);
 IF NEW.step<>given+1 OR NEW.step>=public.org_approval_levels(NEW.org_id,o.selected_quote_cents)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision) p(person) WHERE p.person IN(NEW.employee_id,giver))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approval step does not follow the last one';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
DROP TRIGGER org_approval_step_guard ON org_approval_steps;
CREATE TRIGGER org_approval_step_guard BEFORE INSERT ON org_approval_steps FOR EACH ROW WHEN(NEW.source_kind NOT IN('FUELING_AMENDMENT','WORK_ORDER')) EXECUTE FUNCTION org_approval_step_guard();
CREATE TRIGGER org_work_order_step_guard BEFORE INSERT ON org_approval_steps FOR EACH ROW WHEN(NEW.source_kind='WORK_ORDER') EXECUTE FUNCTION org_work_order_step_guard();

-- The last approval needs the earlier ones, each from another person.
CREATE FUNCTION org_work_order_levels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE version BIGINT=public.org_work_order_quote_version(NEW.org_id,NEW.id);person UUID;given INTEGER;
BEGIN
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO person FROM public.org_memberships m WHERE(m.org_id,m.id)=(NEW.org_id,NEW.reviewer_membership_id);
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,'WORK_ORDER',NEW.id,version);
 IF NEW.approved_cents IS NULL OR given+1<public.org_approval_levels(NEW.org_id,NEW.approved_cents)
  OR given>0 AND(person IS NULL OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,'WORK_ORDER',NEW.id,version) p(earlier) WHERE p.earlier=person))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='another approval is needed',CONSTRAINT='org_approval_levels';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_work_order_levels BEFORE UPDATE OF state ON org_work_orders FOR EACH ROW WHEN(OLD.state='QUOTED' AND NEW.state='APPROVED') EXECUTE FUNCTION org_work_order_levels_guard();
