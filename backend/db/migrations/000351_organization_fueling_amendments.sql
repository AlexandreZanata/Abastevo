-- EMP-FUEL-015 (B-BR-EMP-760..766). An approved fueling is corrected through a
-- proposal that another person approves. The proposal is a record of its own.
-- Its approval is one AMEND entry of the review history, so every reader of
-- the last entry counts the new version once and nothing before that changes.
CREATE TABLE org_fueling_amendments(
 org_id UUID NOT NULL,
 -- The operation that proposed it.
 id UUID NOT NULL,
 fueling_id UUID NOT NULL,
 -- The entry of the approved version that it corrects.
 sequence BIGINT NOT NULL CHECK(sequence>=3),
 quantity BIGINT NOT NULL CHECK(quantity BETWEEN 1 AND 1000000000),
 paid_centavos BIGINT NOT NULL CHECK(paid_centavos BETWEEN 0 AND 1000000000000),
 fill TEXT NOT NULL CHECK(fill IN('FULL','PARTIAL','UNKNOWN')),
 reason TEXT NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 actor_membership_id UUID NOT NULL,
 -- The guard writes the person behind the membership.
 employee_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,id),
 FOREIGN KEY(org_id,id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,fueling_id,sequence) REFERENCES org_fueling_review_entries(org_id,fueling_id,sequence),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY(org_id,employee_id) REFERENCES org_employee_identities(org_id,id)
);
CREATE INDEX org_fueling_amendments_fueling ON org_fueling_amendments(org_id,fueling_id,sequence);
-- A proposal that ended without an approval. An approved one is ended by the
-- AMEND entry that follows the version it corrects.
CREATE TABLE org_fueling_amendment_ends(
 org_id UUID NOT NULL,
 amendment_id UUID NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN('REFUSED','WITHDRAWN')),
 reason TEXT NOT NULL CHECK(CASE outcome WHEN 'WITHDRAWN' THEN reason='' ELSE org_asset_text_valid(reason,280,true) END),
 actor_membership_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,amendment_id),
 UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,amendment_id) REFERENCES org_fueling_amendments(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
ALTER TABLE org_fueling_amendments ENABLE ROW LEVEL SECURITY;ALTER TABLE org_fueling_amendments FORCE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_amendment_ends ENABLE ROW LEVEL SECURITY;ALTER TABLE org_fueling_amendment_ends FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fueling_amendments_scope ON org_fueling_amendments
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fueling_amendment_ends_scope ON org_fueling_amendment_ends
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fueling_amendments,org_fueling_amendment_ends FROM PUBLIC;
CREATE TRIGGER org_fueling_amendments_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_amendments FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();
CREATE TRIGGER org_fueling_amendment_ends_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_amendment_ends FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

-- The proposal that waits for a decision. The functions that the earlier
-- application image reaches keep the execution right of every role.
CREATE FUNCTION org_fueling_amendment_open(selected_org UUID,selected_fueling UUID) RETURNS UUID LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT a.id FROM public.org_fueling_amendments a WHERE(a.org_id,a.fueling_id)=(selected_org,selected_fueling)
  AND a.sequence=(SELECT max(r.sequence) FROM public.org_fueling_review_entries r WHERE(r.org_id,r.fueling_id)=(selected_org,selected_fueling))
  AND NOT EXISTS(SELECT 1 FROM public.org_fueling_amendment_ends e WHERE(e.org_id,e.amendment_id)=(a.org_id,a.id))
$$;

-- Who has a part in the proposal and does not decide it: who proposed, who
-- passed the right used for it, the author and the responsible employee.
CREATE FUNCTION org_fueling_amendment_people(selected_org UUID,amendment UUID) RETURNS SETOF UUID LANGUAGE sql VOLATILE SET search_path=pg_catalog AS $$
 SELECT DISTINCT p.person FROM public.org_fueling_amendments a JOIN public.org_fuelings f ON(f.org_id,f.id)=(a.org_id,a.fueling_id)
 CROSS JOIN LATERAL(VALUES(public.org_sync_review_employee_canonical(a.org_id,a.employee_id)),(public.org_approval_giver(a.org_id,a.id)),
  (public.org_sync_review_employee_canonical(f.org_id,f.author_employee_id)),(public.org_sync_review_employee_canonical(f.org_id,f.responsible_employee_id))) p(person)
 WHERE(a.org_id,a.id)=(selected_org,amendment) AND p.person IS NOT NULL
$$;
REVOKE ALL ON FUNCTION org_fueling_amendment_people(UUID,UUID) FROM PUBLIC;

-- A card statement line proves the amount that was approved.
CREATE FUNCTION org_fueling_amount_locked(selected_org UUID,selected_fueling UUID) RETURNS BOOLEAN LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS(SELECT 1 FROM public.org_card_statement_lines l WHERE(l.org_id,l.fueling_id)=(selected_org,selected_fueling))
$$;
REVOKE ALL ON FUNCTION org_fueling_amount_locked(UUID,UUID) FROM PUBLIC;

-- The rule of migration 000334 for any quantity and amount of one fueling, so
-- that a proposal is compared like a stored version.
CREATE FUNCTION org_fueling_similar(selected_org UUID,selected_fueling UUID,selected_quantity BIGINT,selected_paid BIGINT)
RETURNS TABLE(other_id UUID,other_revision BIGINT,other_sequence BIGINT,other_state TEXT,other_quantity BIGINT,other_paid BIGINT)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT other.id,b.revision,b.sequence,b.state,b.quantity,b.paid
 FROM public.org_fuelings f
 JOIN public.organizations root ON root.org_id=f.org_id
 JOIN public.org_fuelings other ON (other.org_id,other.asset_id,other.product)=(f.org_id,f.asset_id,f.product) AND other.id<>f.id
 JOIN LATERAL (
   SELECT r.revision,r.sequence,r.state,COALESCE(r.corrected_quantity,other.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,other.paid_centavos) AS paid
   FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(other.org_id,other.id)
   ORDER BY r.sequence DESC LIMIT 1
 ) b ON true
 LEFT JOIN public.org_finding_settings cfg ON cfg.org_id=f.org_id
 WHERE (f.org_id,f.id)=(selected_org,selected_fueling) AND b.state NOT IN ('REJECTED','CANCELLED','VOIDED')
  AND (((other.occurred_at BETWEEN f.occurred_at-make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30))
                               AND f.occurred_at+make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30)))
     AND (selected_quantity=b.quantity OR selected_paid=b.paid))
    OR (timezone(root.time_zone,other.occurred_at)::date=timezone(root.time_zone,f.occurred_at)::date
        AND selected_quantity=b.quantity AND selected_paid=b.paid))
$$;
CREATE OR REPLACE FUNCTION org_fueling_duplicates(selected_org uuid, selected_fueling uuid)
 RETURNS TABLE(other_id uuid, revision bigint, other_revision bigint, other_sequence bigint, other_state text, other_quantity bigint, other_paid bigint, decided_reason text)
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT b.other_id,a.revision,b.other_revision,b.other_sequence,b.other_state,b.other_quantity,b.other_paid,d.reason
 FROM (
   SELECT f.org_id,f.id,r.revision,COALESCE(r.corrected_quantity,f.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,f.paid_centavos) AS paid
   FROM public.org_fuelings f JOIN public.org_fueling_review_entries r ON (r.org_id,r.fueling_id)=(f.org_id,f.id)
   WHERE (f.org_id,f.id)=(selected_org,selected_fueling) ORDER BY r.sequence DESC LIMIT 1
 ) a
 CROSS JOIN LATERAL public.org_fueling_similar(a.org_id,a.id,a.quantity,a.paid) b
 LEFT JOIN public.org_fueling_duplicate_decisions d ON d.org_id=a.org_id
  AND (d.fueling_id,d.revision,d.other_id,d.other_revision)=
   (LEAST(a.id,b.other_id),CASE WHEN a.id<b.other_id THEN a.revision ELSE b.other_revision END,
    GREATEST(a.id,b.other_id),CASE WHEN a.id<b.other_id THEN b.other_revision ELSE a.revision END)
$$;

-- The rule of migration 000317 for any quantity and amount of one fueling.
CREATE FUNCTION org_fueling_value_warnings(selected_org UUID,selected_fueling UUID,selected_quantity BIGINT,selected_paid BIGINT)
RETURNS TEXT[] LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT ARRAY(
   SELECT w.code FROM public.org_fueling_warnings w
    WHERE (w.org_id,w.fueling_id,w.revision)=(selected_org,selected_fueling,1) AND w.code NOT IN ('ARITHMETIC_MISMATCH','OVER_CAPACITY')
   UNION ALL
   SELECT c.code FROM public.org_fuelings f
    CROSS JOIN LATERAL (VALUES
     ('ARITHMETIC_MISMATCH',f.unit_price_milli_brl IS NOT NULL AND abs(selected_paid+COALESCE(f.discount_centavos,0)
        -(selected_quantity*f.unit_price_milli_brl+5000)/10000)>1),
     ('OVER_CAPACITY',COALESCE(selected_quantity>f.tank_limit,false))) c(code,raised)
    WHERE (f.org_id,f.id)=(selected_org,selected_fueling) AND c.raised
   ORDER BY code)
$$;
CREATE OR REPLACE FUNCTION org_fueling_warning_codes(selected_org uuid,selected_fueling uuid,selected_revision bigint)
RETURNS text[] LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT CASE WHEN selected_revision=1 THEN ARRAY(
   SELECT w.code FROM public.org_fueling_warnings w WHERE (w.org_id,w.fueling_id,w.revision)=(selected_org,selected_fueling,1) ORDER BY w.code)
  ELSE COALESCE((SELECT public.org_fueling_value_warnings(r.org_id,r.fueling_id,r.corrected_quantity,r.corrected_paid_centavos)
   FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id,r.revision)=(selected_org,selected_fueling,selected_revision)
    AND r.kind IN ('RESUBMIT','AMEND')),ARRAY[]::text[]) END
$$;
-- What the approver of a proposal answers.
CREATE FUNCTION org_fueling_amendment_warnings(selected_org UUID,amendment UUID) RETURNS TEXT[] LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT public.org_fueling_value_warnings(a.org_id,a.fueling_id,a.quantity,a.paid_centavos)
  ||CASE WHEN EXISTS(SELECT 1 FROM public.org_fueling_similar(a.org_id,a.fueling_id,a.quantity,a.paid_centavos)) THEN ARRAY['SIMILAR_FUELING'] ELSE ARRAY[]::text[] END
 FROM public.org_fueling_amendments a WHERE(a.org_id,a.id)=(selected_org,amendment)
$$;
REVOKE ALL ON FUNCTION org_fueling_amendment_warnings(UUID,UUID) FROM PUBLIC;

CREATE FUNCTION org_fueling_amendment_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;head RECORD;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN NEW.employee_id=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 IF NEW.employee_id IS NULL OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.target_type,a.action)=
   (NEW.org_id,NEW.id,actor.account_id,NEW.fueling_id,'fueling.review','fueling.review.amendment_proposed'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the proposer is not available';END IF;
 SELECT r.state,r.sequence,COALESCE(r.corrected_quantity,f.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,f.paid_centavos) AS paid,COALESCE(r.corrected_fill,f.fill) AS fill
  INTO head FROM public.org_fuelings f JOIN public.org_fueling_review_entries r ON(r.org_id,r.fueling_id)=(f.org_id,f.id)
  WHERE(f.org_id,f.id)=(NEW.org_id,NEW.fueling_id) ORDER BY r.sequence DESC LIMIT 1;
 IF NOT FOUND OR head.state<>'APPROVED' OR head.sequence<>NEW.sequence OR public.org_fueling_amendment_open(NEW.org_id,NEW.fueling_id) IS NOT NULL
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the fueling does not accept a correction';END IF;
 IF(head.quantity,head.paid,head.fill)=(NEW.quantity,NEW.paid_centavos,NEW.fill)
  OR head.paid<>NEW.paid_centavos AND public.org_fueling_amount_locked(NEW.org_id,NEW.fueling_id)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the corrected values are not accepted';END IF;
 IF NOT public.org_fueling_period_open(NEW.org_id,NEW.fueling_id) THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='fueling reporting period unavailable';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;

CREATE FUNCTION org_fueling_amendment_end_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;change public.org_fueling_amendments%ROWTYPE;person UUID;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 SELECT * INTO change FROM public.org_fueling_amendments WHERE(org_id,id)=(NEW.org_id,NEW.amendment_id);
 IF NOT FOUND OR public.org_fueling_amendment_open(change.org_id,change.fueling_id) IS DISTINCT FROM change.id
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the correction is not open';END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN person=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 IF person IS NULL OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.target_type,a.action)=
   (NEW.org_id,NEW.operation_id,actor.account_id,change.fueling_id,'fueling.review','fueling.review.amendment_'||lower(NEW.outcome)))
  OR(CASE NEW.outcome WHEN 'WITHDRAWN' THEN person IS DISTINCT FROM public.org_sync_review_employee_canonical(change.org_id,change.employee_id)
   ELSE EXISTS(SELECT 1 FROM public.org_fueling_amendment_people(change.org_id,change.id) p(barred) WHERE p.barred IN(person,public.org_approval_giver(NEW.org_id,NEW.operation_id))) END)
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the decider is not available';END IF;
 IF NOT public.org_fueling_period_open(change.org_id,change.fueling_id) THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='fueling reporting period unavailable';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;

-- The projected cost exists and its month is not locked.
CREATE FUNCTION org_fueling_period_open(selected_org UUID,selected_fueling UUID) RETURNS BOOLEAN LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS(SELECT 1 FROM public.org_expenses e WHERE(e.org_id,e.fueling_id)=(selected_org,selected_fueling)
  AND NOT EXISTS(SELECT 1 FROM public.org_finance_periods p WHERE p.org_id=e.org_id AND p.period_month=date_trunc('month',e.reporting_day)::date AND p.state='LOCKED'))
$$;
CREATE TRIGGER org_fueling_amendment_guard BEFORE INSERT ON org_fueling_amendments FOR EACH ROW EXECUTE FUNCTION org_fueling_amendment_guard();
CREATE TRIGGER org_fueling_amendment_end_guard BEFORE INSERT ON org_fueling_amendment_ends FOR EACH ROW EXECUTE FUNCTION org_fueling_amendment_end_guard();

-- The review history of 000334 with one more kind. The guard copies the values
-- of the open proposal, so no caller can approve other ones.
ALTER TABLE org_fueling_review_entries DROP CONSTRAINT org_fueling_review_shape;
ALTER TABLE org_fueling_review_entries ADD CONSTRAINT org_fueling_review_shape CHECK (
    sequence>=1 AND revision>=1 AND jsonb_typeof(warning_notes)='object'
    AND (kind IN ('APPROVE','AMEND') OR warning_notes='{}')
    AND (kind IN ('REJECT','VOID'))=(fuel_entered_tank IS NOT NULL)
    AND (kind IN ('CANCEL','VOID') OR NOT reading_needs_check)
    AND (kind<>'AMEND' OR revision>1 AND sequence>3)
    AND ((revision=1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill,receipt_document_id)=0)
      OR (revision>1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill)=3))
    AND ((kind='SUBMIT' AND sequence=1 AND revision=1 AND state='SUBMITTED' AND reason='')
      OR (kind='RESUBMIT' AND revision>1 AND state='SUBMITTED' AND reason='')
      OR (kind='OPEN' AND state='IN_REVIEW' AND reason='')
      OR (kind IN ('APPROVE','AMEND') AND state='APPROVED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
      OR (kind='CANCEL' AND state='CANCELLED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
      OR ((kind,state) IN (('RETURN','RETURNED'),('REJECT','REJECTED'),('VOID','VOIDED')) AND org_asset_text_valid(reason,280,true)))
);

CREATE OR REPLACE FUNCTION org_fueling_review_decision_source()
 RETURNS trigger
 LANGUAGE plpgsql
 SET search_path TO 'pg_catalog'
AS $function$
DECLARE f public.org_fuelings%ROWTYPE;actor public.org_memberships%ROWTYPE;person UUID;
 prior public.org_fueling_review_entries%ROWTYPE; warnings text[]; change public.org_fueling_amendments%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 SELECT * INTO f FROM public.org_fuelings WHERE (org_id,id)=(NEW.org_id,NEW.fueling_id);
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='fueling review unavailable'; END IF;
 NEW.recorded_at=clock_timestamp();
 IF NEW.kind='SUBMIT' THEN
  IF (NEW.operation_id,NEW.actor_membership_id)<>(f.operation_id,f.author_membership_id) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review source unavailable';
  END IF;
  RETURN NEW;
 END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review unavailable'; END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE (org_id,id)=(NEW.org_id,NEW.actor_membership_id)
    AND state='ACTIVE' AND account_id IS NOT NULL;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling actor unavailable'; END IF;
 person=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);
 SELECT * INTO prior FROM public.org_fueling_review_entries r
   WHERE (r.org_id,r.fueling_id)=(NEW.org_id,NEW.fueling_id) ORDER BY r.sequence DESC LIMIT 1;
 IF NOT FOUND OR NEW.sequence<>prior.sequence+1 OR person IS NULL OR person<>actor.employee_id
   OR NEW.revision<>prior.revision+(NEW.kind IN ('RESUBMIT','AMEND'))::integer
   OR (prior.state,NEW.kind) NOT IN (('SUBMITTED','OPEN'),('IN_REVIEW','APPROVE'),('IN_REVIEW','REJECT'),
    ('IN_REVIEW','RETURN'),('RETURNED','RESUBMIT'),('RETURNED','CANCEL'),('SUBMITTED','CANCEL'),('APPROVED','VOID'),('APPROVED','AMEND')) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review transition unavailable';
 END IF;
 IF NOT EXISTS (
   SELECT 1 FROM public.org_expenses e WHERE (e.org_id,e.fueling_id)=(NEW.org_id,NEW.fueling_id)
     AND NOT EXISTS (SELECT 1 FROM public.org_finance_periods p WHERE p.org_id=e.org_id
       AND p.period_month=date_trunc('month',e.reporting_day)::date AND p.state='LOCKED')
 ) THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='fueling reporting period unavailable'; END IF;
 IF NEW.kind IN ('RESUBMIT','CANCEL') THEN
  IF f.author_membership_id<>actor.id OR person IS DISTINCT FROM public.org_sync_review_employee_canonical(NEW.org_id,f.author_employee_id)
    OR NOT EXISTS (
      SELECT 1 FROM public.org_sync_operations o
      JOIN public.org_sync_operations original ON (original.org_id,original.operation_id,original.owner_account_id)=(o.org_id,f.operation_id,o.owner_account_id)
      JOIN public.org_device_enrollments d ON (d.org_id,d.id,d.membership_id)=(o.org_id,o.enrollment_id,o.membership_id)
      WHERE (o.org_id,o.operation_id,o.owner_account_id,o.membership_id,o.entity_type,o.entity_id)=
            (NEW.org_id,NEW.operation_id,actor.account_id,actor.id,'fueling',f.id)
        AND d.state='ENROLLED' AND o.operation_schema=1
        AND o.operation_type=CASE NEW.kind WHEN 'RESUBMIT' THEN 'fueling.correct' ELSE 'fueling.cancel' END
    ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling author unavailable'; END IF;
 ELSE
  IF person IS NOT DISTINCT FROM public.org_sync_review_employee_canonical(NEW.org_id,f.author_employee_id)
    OR person IS NOT DISTINCT FROM public.org_sync_review_employee_canonical(NEW.org_id,f.responsible_employee_id)
    OR EXISTS (SELECT 1 FROM public.org_memberships m WHERE (m.org_id,m.id,m.account_id)=(f.org_id,f.author_membership_id,actor.account_id))
    OR NOT EXISTS (
      SELECT 1 FROM public.org_audit_events a
      WHERE (a.org_id,a.operation_id,a.actor_id,a.target_id)=(NEW.org_id,NEW.operation_id,actor.account_id,NEW.fueling_id)
        AND a.target_type='fueling.review' AND a.action='fueling.review.'||lower(NEW.kind)
    ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling reviewer unavailable'; END IF;
 END IF;
 IF NEW.kind='VOID' AND public.org_fueling_amendment_open(NEW.org_id,NEW.fueling_id) IS NOT NULL THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling correction pending';
 END IF;
 IF NEW.kind='AMEND' THEN
  SELECT * INTO change FROM public.org_fueling_amendments a WHERE (a.org_id,a.id)=(NEW.org_id,public.org_fueling_amendment_open(NEW.org_id,NEW.fueling_id));
  IF NOT FOUND OR EXISTS (SELECT 1 FROM public.org_fueling_amendment_people(change.org_id,change.id) p(barred)
     WHERE p.barred IN (person,public.org_approval_giver(NEW.org_id,NEW.operation_id))) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling reviewer unavailable';
  END IF;
  IF change.paid_centavos<>COALESCE(prior.corrected_paid_centavos,f.paid_centavos) AND public.org_fueling_amount_locked(NEW.org_id,NEW.fueling_id) THEN
   RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling amount unavailable';
  END IF;
  NEW.corrected_quantity=change.quantity;
  NEW.corrected_paid_centavos=change.paid_centavos;
  NEW.corrected_fill=change.fill;
  NEW.receipt_document_id=prior.receipt_document_id;
 ELSIF NEW.kind='RESUBMIT' THEN
  NEW.receipt_document_id=COALESCE(NEW.receipt_document_id,prior.receipt_document_id);
 ELSE
  NEW.corrected_quantity=prior.corrected_quantity;
  NEW.corrected_paid_centavos=prior.corrected_paid_centavos;
  NEW.corrected_fill=prior.corrected_fill;
  NEW.receipt_document_id=prior.receipt_document_id;
 END IF;
 NEW.reading_needs_check=(NEW.kind IN ('CANCEL','VOID') AND f.reading_id IS NOT NULL);
 IF NEW.kind IN ('RESUBMIT','APPROVE') AND NEW.receipt_document_id IS NOT NULL AND NOT EXISTS (
   SELECT 1 FROM public.org_documents d JOIN public.org_document_links l ON (l.org_id,l.document_id)=(d.org_id,d.id)
   WHERE (d.org_id,d.id,l.target_kind,l.target_id)=(NEW.org_id,NEW.receipt_document_id,'FUELING',f.id)
    AND d.storage_state='STORED' AND d.created_by=f.author_membership_id
 ) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='fueling receipt unavailable'; END IF;
 IF NEW.kind IN ('APPROVE','AMEND') THEN
  warnings=CASE NEW.kind WHEN 'AMEND' THEN public.org_fueling_amendment_warnings(NEW.org_id,change.id)
   ELSE public.org_fueling_warning_codes(NEW.org_id,NEW.fueling_id,NEW.revision) END;
  IF NEW.kind='APPROVE' AND public.org_fueling_duplicate_pending(NEW.org_id,NEW.fueling_id)
    OR NOT (NEW.warning_notes ?& warnings)
    OR EXISTS (SELECT 1 FROM jsonb_each(NEW.warning_notes) n WHERE jsonb_typeof(n.value)<>'string'
        OR NOT public.org_asset_text_valid(n.value#>>'{}',280,true) OR NOT (n.key=ANY(warnings)))
   THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review evidence unavailable'; END IF;
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $function$;

-- An approval of a proposal that needs more people is a step of the proposal
-- (B-BR-EMP-747). The approved version keeps its own steps. The proposal has
-- guards of its own, so the shared ones of 000349 keep the body that the last
-- migration gave them.
ALTER TABLE org_approval_steps DROP CONSTRAINT org_approval_steps_source_kind_check,
 ADD CONSTRAINT org_approval_steps_source_kind_check CHECK(source_kind IN('FUELING','EXPENSE','FUELING_AMENDMENT'));
CREATE FUNCTION org_fueling_amendment_step_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;change RECORD;given INTEGER;giver UUID=public.org_approval_giver(NEW.org_id,NEW.operation_id);
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='organization does not accept changes';END IF;
 -- The approval becomes the version after the one that the proposal corrects.
 SELECT a.id,a.fueling_id,a.sequence,a.paid_centavos,r.revision+1 AS revision,f.author_membership_id AS author INTO change
  FROM public.org_fueling_amendments a JOIN public.org_fuelings f ON(f.org_id,f.id)=(a.org_id,a.fueling_id)
  JOIN public.org_fueling_review_entries r ON(r.org_id,r.fueling_id,r.sequence)=(a.org_id,a.fueling_id,a.sequence)
  WHERE(a.org_id,a.id)=(NEW.org_id,NEW.source_id) AND public.org_fueling_amendment_open(a.org_id,a.fueling_id)=a.id;
 IF NOT FOUND OR(change.revision,change.sequence)<>(NEW.revision,NEW.sequence) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the correction does not accept an approval step';END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE(org_id,id)=(NEW.org_id,NEW.actor_membership_id) AND state='ACTIVE' AND account_id IS NOT NULL;
 IF FOUND THEN NEW.employee_id=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);END IF;
 IF NEW.employee_id IS NULL OR actor.id=change.author
  OR EXISTS(SELECT 1 FROM public.org_fueling_amendment_people(NEW.org_id,change.id) p(barred) WHERE p.barred IN(NEW.employee_id,giver))
  OR NOT EXISTS(SELECT 1 FROM public.org_audit_events a WHERE(a.org_id,a.operation_id,a.actor_id,a.target_id,a.target_type,a.action)=
   (NEW.org_id,NEW.operation_id,actor.account_id,change.fueling_id,'fueling.review','fueling.review.amend'))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approver is not available';END IF;
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision);
 IF NEW.step<>given+1 OR NEW.step>=public.org_approval_levels(NEW.org_id,change.paid_centavos)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,NEW.source_kind,NEW.source_id,NEW.revision) p(person) WHERE p.person IN(NEW.employee_id,giver))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='the approval step does not follow the last one';END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
DROP TRIGGER org_approval_step_guard ON org_approval_steps;
CREATE TRIGGER org_approval_step_guard BEFORE INSERT ON org_approval_steps FOR EACH ROW WHEN(NEW.source_kind<>'FUELING_AMENDMENT') EXECUTE FUNCTION org_approval_step_guard();
CREATE TRIGGER org_fueling_amendment_step_guard BEFORE INSERT ON org_approval_steps FOR EACH ROW WHEN(NEW.source_kind='FUELING_AMENDMENT') EXECUTE FUNCTION org_fueling_amendment_step_guard();

-- The last approval of a proposal needs the earlier ones, each from another
-- person. It runs after the guard of the review, which copies the values.
CREATE FUNCTION org_fueling_amendment_levels_guard() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE change UUID=public.org_fueling_amendment_open(NEW.org_id,NEW.fueling_id);person UUID;given INTEGER;
BEGIN
 SELECT public.org_sync_review_employee_canonical(m.org_id,m.employee_id) INTO person FROM public.org_memberships m WHERE(m.org_id,m.id)=(NEW.org_id,NEW.actor_membership_id);
 SELECT count(*) INTO given FROM public.org_approval_steps s WHERE(s.org_id,s.source_kind,s.source_id,s.revision)=(NEW.org_id,'FUELING_AMENDMENT',change,NEW.revision);
 IF change IS NULL OR person IS NULL OR NEW.corrected_paid_centavos IS NULL OR given+1<public.org_approval_levels(NEW.org_id,NEW.corrected_paid_centavos)
  OR EXISTS(SELECT 1 FROM public.org_approval_people(NEW.org_id,'FUELING_AMENDMENT',change,NEW.revision) p(earlier)
   WHERE p.earlier IN(person,public.org_approval_giver(NEW.org_id,NEW.operation_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='another approval is needed',CONSTRAINT='org_approval_levels';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_review_levels_amend BEFORE INSERT ON org_fueling_review_entries FOR EACH ROW WHEN(NEW.kind='AMEND') EXECUTE FUNCTION org_fueling_amendment_levels_guard();

-- The rule of 000311. A line created over existing costs may start above its
-- limit, which must not refuse a correction that does not raise the amount.
CREATE OR REPLACE FUNCTION org_budget_guard_approval() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE
 source_kind text;
 source_key uuid;
 line record;
 consumed numeric;
BEGIN
 IF TG_TABLE_NAME='org_fueling_review_entries' THEN
   source_kind='FUELING'; source_key=NEW.fueling_id;
   IF NEW.kind='AMEND' AND NEW.corrected_paid_centavos<=(SELECT COALESCE(p.corrected_paid_centavos,f.paid_centavos)
     FROM public.org_fueling_review_entries p JOIN public.org_fuelings f ON (f.org_id,f.id)=(p.org_id,p.fueling_id)
     WHERE (p.org_id,p.fueling_id,p.sequence)=(NEW.org_id,NEW.fueling_id,NEW.sequence-1)) THEN RETURN NEW; END IF;
 ELSE
   source_kind='DIRECT'; source_key=NEW.expense_id;
 END IF;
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
   RAISE EXCEPTION USING ERRCODE='23514',CONSTRAINT='org_budget_limit',MESSAGE='budget capacity exceeded';
  END IF;
 END LOOP;
 RETURN NEW;
END $$;
