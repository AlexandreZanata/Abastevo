-- EMP-FUEL-003, UC-FUEL-03/04. The signed initial fueling and its one
-- expense remain immutable. Only an authorized author's resubmission can
-- supply new values. Subsequent decisions copy that revision's snapshot.
ALTER TABLE org_fueling_review_entries
 ADD COLUMN corrected_quantity bigint CHECK(corrected_quantity BETWEEN 1 AND 1000000000),
 ADD COLUMN corrected_paid_centavos bigint CHECK(corrected_paid_centavos BETWEEN 0 AND 1000000000000),
 ADD COLUMN corrected_fill text CHECK(corrected_fill IN ('FULL','PARTIAL','UNKNOWN')),
 ADD COLUMN receipt_document_id uuid,
 ADD COLUMN reading_needs_check boolean NOT NULL DEFAULT false,
 DROP CONSTRAINT org_fueling_review_shape,
 ADD CONSTRAINT org_fueling_review_shape CHECK (
   sequence>=1 AND revision>=1 AND jsonb_typeof(warning_notes)='object'
   AND (kind='APPROVE' OR warning_notes='{}')
   AND (kind='REJECT')=(fuel_entered_tank IS NOT NULL)
   AND (kind='CANCEL' OR NOT reading_needs_check)
   AND ((revision=1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill,receipt_document_id)=0)
     OR (revision>1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill)=3))
   AND ((kind='SUBMIT' AND sequence=1 AND revision=1 AND state='SUBMITTED' AND reason='')
    OR (kind='RESUBMIT' AND revision>1 AND state='SUBMITTED' AND reason='')
    OR (kind='OPEN' AND state='IN_REVIEW' AND reason='')
    OR (kind='APPROVE' AND state='APPROVED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
    OR (kind='CANCEL' AND state='CANCELLED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
    OR ((kind,state) IN (('RETURN','RETURNED'),('REJECT','REJECTED')) AND org_asset_text_valid(reason,280,true)))
 );

-- The product and tank facts do not change. Reconcile the corrected
-- quantity and amount against the original declared price and discount.
CREATE FUNCTION org_fueling_warning_codes(selected_org uuid,selected_fueling uuid,selected_revision bigint)
RETURNS text[] LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 SELECT ARRAY(
   SELECT code FROM public.org_fueling_warnings w
    WHERE (w.org_id,w.fueling_id,w.revision)=(selected_org,selected_fueling,1)
      AND (selected_revision=1 OR w.code<>'ARITHMETIC_MISMATCH')
   UNION ALL
   SELECT 'ARITHMETIC_MISMATCH' FROM public.org_fuelings f
    JOIN public.org_fueling_review_entries r ON (r.org_id,r.fueling_id)=(f.org_id,f.id)
    WHERE (f.org_id,f.id,r.revision)=(selected_org,selected_fueling,selected_revision)
      AND r.kind='RESUBMIT' AND f.unit_price_milli_brl IS NOT NULL
      AND abs(r.corrected_paid_centavos+COALESCE(f.discount_centavos,0)
        -(r.corrected_quantity*f.unit_price_milli_brl+5000)/10000)>1
   ORDER BY code)
$$;

CREATE OR REPLACE FUNCTION org_fueling_duplicate_pending(org UUID, fueling UUID) RETURNS BOOLEAN LANGUAGE SQL STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS (
   SELECT 1 FROM public.org_fuelings f
   JOIN public.organizations root ON root.org_id=f.org_id
   JOIN public.org_fuelings other ON (other.org_id,other.asset_id,other.product)=(f.org_id,f.asset_id,f.product) AND other.id<>f.id
   JOIN LATERAL (
     SELECT COALESCE(r.corrected_quantity,f.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,f.paid_centavos) AS paid
     FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id)
     ORDER BY r.sequence DESC LIMIT 1
   ) a ON true
   JOIN LATERAL (
     SELECT r.state,COALESCE(r.corrected_quantity,other.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,other.paid_centavos) AS paid
     FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(other.org_id,other.id)
     ORDER BY r.sequence DESC LIMIT 1
   ) b ON true
   LEFT JOIN public.org_finding_settings cfg ON cfg.org_id=f.org_id
   WHERE (f.org_id,f.id)=(org,fueling) AND b.state NOT IN ('REJECTED','CANCELLED')
    AND (((other.occurred_at BETWEEN f.occurred_at-make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30))
                                 AND f.occurred_at+make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30)))
       AND (a.quantity=b.quantity OR a.paid=b.paid))
      OR (timezone(root.time_zone,other.occurred_at)::date=timezone(root.time_zone,f.occurred_at)::date
          AND a.quantity=b.quantity AND a.paid=b.paid))
 )
$$;

CREATE OR REPLACE FUNCTION org_fueling_review_decision_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE f public.org_fuelings%ROWTYPE;actor public.org_memberships%ROWTYPE;person UUID;
 prior public.org_fueling_review_entries%ROWTYPE; warnings text[];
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
   OR NEW.revision<>prior.revision+(NEW.kind='RESUBMIT')::integer
   OR (prior.state,NEW.kind) NOT IN (('SUBMITTED','OPEN'),('IN_REVIEW','APPROVE'),('IN_REVIEW','REJECT'),
    ('IN_REVIEW','RETURN'),('RETURNED','RESUBMIT'),('RETURNED','CANCEL'),('SUBMITTED','CANCEL')) THEN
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
 IF NEW.kind='RESUBMIT' THEN
  NEW.receipt_document_id=COALESCE(NEW.receipt_document_id,prior.receipt_document_id);
 ELSE
  NEW.corrected_quantity=prior.corrected_quantity;
  NEW.corrected_paid_centavos=prior.corrected_paid_centavos;
  NEW.corrected_fill=prior.corrected_fill;
  NEW.receipt_document_id=prior.receipt_document_id;
 END IF;
 NEW.reading_needs_check=(NEW.kind='CANCEL' AND f.reading_id IS NOT NULL);
 IF NEW.kind IN ('RESUBMIT','APPROVE') AND NEW.receipt_document_id IS NOT NULL AND NOT EXISTS (
   SELECT 1 FROM public.org_documents d JOIN public.org_document_links l ON (l.org_id,l.document_id)=(d.org_id,d.id)
   WHERE (d.org_id,d.id,l.target_kind,l.target_id)=(NEW.org_id,NEW.receipt_document_id,'FUELING',f.id)
    AND d.storage_state='STORED' AND d.created_by=f.author_membership_id
 ) THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='fueling receipt unavailable'; END IF;
 IF NEW.kind='APPROVE' THEN
  warnings=public.org_fueling_warning_codes(NEW.org_id,NEW.fueling_id,NEW.revision);
  IF public.org_fueling_duplicate_pending(NEW.org_id,NEW.fueling_id)
    OR NOT (NEW.warning_notes ?& warnings)
    OR EXISTS (SELECT 1 FROM jsonb_each(NEW.warning_notes) n WHERE jsonb_typeof(n.value)<>'string'
        OR NOT public.org_asset_text_valid(n.value#>>'{}',280,true) OR NOT (n.key=ANY(warnings)))
   THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review evidence unavailable'; END IF;
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;

CREATE FUNCTION org_fueling_author_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NOT EXISTS (
   SELECT 1 FROM public.org_sync_acknowledgements a
   JOIN public.org_sync_effects e USING(org_id,operation_id,entity_revision)
   WHERE (a.org_id,a.operation_id,a.entity_revision,a.result)=(NEW.org_id,NEW.operation_id,NEW.revision,'ACCEPTED')
 ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling author receipt unavailable'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_fueling_author_complete AFTER INSERT ON org_fueling_review_entries
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.kind IN ('RESUBMIT','CANCEL')) EXECUTE FUNCTION org_fueling_author_complete();

-- A stale signed attempt has its own proof and never changes any cost.
CREATE TABLE org_fueling_change_holds (
 org_id uuid NOT NULL,review_item_id uuid NOT NULL,operation_id uuid NOT NULL,
 fueling_id uuid NOT NULL,expected_revision bigint NOT NULL CHECK(expected_revision>0),
 observed_sequence bigint NOT NULL CHECK(observed_sequence>0),
 canonical_operation bytea NOT NULL CHECK(octet_length(canonical_operation) BETWEEN 1 AND 32768),
 PRIMARY KEY(org_id,review_item_id),UNIQUE(org_id,operation_id),
 FOREIGN KEY(org_id,review_item_id,operation_id) REFERENCES org_sync_review_items(org_id,id,operation_id),
 FOREIGN KEY(org_id,fueling_id,observed_sequence) REFERENCES org_fueling_review_entries(org_id,fueling_id,sequence)
);
ALTER TABLE org_fueling_change_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_change_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fueling_change_hold_scope ON org_fueling_change_holds
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fueling_change_holds FROM PUBLIC;
CREATE TRIGGER org_fueling_change_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_change_holds
 FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

CREATE FUNCTION org_fueling_change_hold_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE raw jsonb;
BEGIN
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling unavailable'; END IF;
 raw=convert_from(NEW.canonical_operation,'UTF8')::jsonb;
 IF NOT EXISTS (
   SELECT 1 FROM public.org_sync_operations o
   JOIN public.org_sync_review_items i USING(org_id,operation_id,operation_type,operation_schema,payload_digest)
   JOIN public.org_fuelings f ON (f.org_id,f.id,f.author_membership_id)=(o.org_id,o.entity_id,o.membership_id)
   JOIN public.org_memberships m ON (m.org_id,m.id,m.account_id,m.employee_id)=(o.org_id,o.membership_id,o.owner_account_id,i.author_employee_id)
   JOIN public.org_device_enrollments d ON (d.org_id,d.id,d.membership_id)=(o.org_id,o.enrollment_id,o.membership_id)
   JOIN public.org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
   JOIN LATERAL (SELECT h.state,h.revision,h.sequence FROM public.org_fueling_review_entries h
     WHERE (h.org_id,h.fueling_id)=(f.org_id,f.id) ORDER BY h.sequence DESC LIMIT 1) r ON true
   WHERE (o.org_id,o.operation_id,i.id,o.entity_type,o.entity_id,r.sequence)=
    (NEW.org_id,NEW.operation_id,NEW.review_item_id,'fueling',NEW.fueling_id,NEW.observed_sequence)
    AND o.operation_type IN ('fueling.correct','fueling.cancel') AND o.operation_schema=1
    AND m.state='ACTIVE' AND d.state='ENROLLED'
    AND m.employee_id=public.org_sync_review_employee_canonical(f.org_id,f.author_employee_id)
    AND (raw->>'org_id',raw->>'operation_id',raw->>'owner_account_id',raw->>'api_origin',
       raw->>'membership_id',raw->>'enrollment_id',raw->>'type',raw->>'operation_schema',
       raw->'entity'->>'type',raw->'entity'->>'id',raw->'entity'->>'expected_revision',raw->>'payload_digest')
    =(o.org_id::text,o.operation_id::text,o.owner_account_id::text,o.api_origin,o.membership_id::text,
       o.enrollment_id::text,o.operation_type,'1',o.entity_type,o.entity_id::text,NEW.expected_revision::text,o.payload_digest)
    AND ((i.code='STALE_REVISION' AND (NEW.expected_revision<>r.revision OR
       (o.operation_type='fueling.correct' AND r.state<>'RETURNED') OR
       (o.operation_type='fueling.cancel' AND r.state NOT IN ('SUBMITTED','RETURNED'))))
      OR (i.code='PERIOD_LOCKED' AND EXISTS (SELECT 1 FROM public.org_finance_periods p
        WHERE p.org_id=e.org_id AND p.period_month=date_trunc('month',e.reporting_day)::date AND p.state='LOCKED')))
 ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling change proof unavailable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_change_hold_source BEFORE INSERT ON org_fueling_change_holds
 FOR EACH ROW EXECUTE FUNCTION org_fueling_change_hold_source();

ALTER FUNCTION org_sync_review_source_valid(UUID,UUID,TEXT,BIGINT) RENAME TO org_sync_review_source_through_314;
CREATE OR REPLACE FUNCTION org_sync_review_source_valid(org UUID,review UUID,owner_type TEXT,owner_schema BIGINT) RETURNS BOOLEAN
 LANGUAGE plpgsql VOLATILE SET search_path=pg_catalog AS $$
BEGIN
 IF owner_type NOT IN ('fueling.correct','fueling.cancel') OR owner_schema<>1 THEN
  RETURN public.org_sync_review_source_through_314(org,review,owner_type,owner_schema);
 END IF;
 RETURN EXISTS(
   SELECT 1 FROM public.org_sync_review_items i
   JOIN public.org_fueling_change_holds h ON (h.org_id,h.review_item_id,h.operation_id)=(i.org_id,i.id,i.operation_id)
   JOIN public.org_sync_acknowledgements a ON (a.org_id,a.operation_id,a.review_item_id,a.result,a.code,a.review_proof_version)
      =(i.org_id,i.operation_id,i.id,i.acknowledgement_result,i.code,i.proof_version)
   WHERE i.org_id=org AND i.id=review AND i.operation_type=owner_type AND i.operation_schema=owner_schema
     AND i.code IN ('STALE_REVISION','PERIOD_LOCKED'));
END $$;
CREATE CONSTRAINT TRIGGER org_fueling_change_hold_complete AFTER INSERT ON org_fueling_change_holds
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_sync_review_complete();

-- One expense owner, with the latest reviewed amount for the budget
-- and for statement confirmation.
CREATE OR REPLACE VIEW org_budget_facts WITH (security_invoker=true) AS
 SELECT l.org_id,l.id AS line_id,e.id AS expense_id,e.origin_kind,e.source_id,
        COALESCE(d.company_centavos,h.corrected_paid_centavos,e.company_centavos) AS company_centavos,
        COALESCE(d.state,h.state,e.review_state) AS review_state
 FROM org_budget_lines l JOIN org_expenses e ON l.org_id=e.org_id
   AND e.reporting_day>=l.period_start AND e.reporting_day<l.period_end
 LEFT JOIN org_fuelings f ON (f.org_id,f.id)=(e.org_id,e.fueling_id)
 LEFT JOIN LATERAL (
   SELECT a.state,a.category,a.company_centavos FROM org_expense_review_entries a
   WHERE e.origin_kind='DIRECT' AND (a.org_id,a.expense_id)=(e.org_id,e.id)
   ORDER BY a.sequence DESC LIMIT 1
 ) d ON true
 LEFT JOIN LATERAL (
   SELECT a.state,a.corrected_paid_centavos FROM org_fueling_review_entries a
   WHERE e.origin_kind='FUELING' AND (a.org_id,a.fueling_id)=(e.org_id,e.fueling_id)
   ORDER BY a.sequence DESC LIMIT 1
 ) h ON true
 WHERE (l.category IS NULL OR l.category=COALESCE(d.category,e.category))
  AND (l.unit_id IS NULL OR l.unit_id=e.unit_id)
  AND (l.cost_centre_id IS NULL OR l.cost_centre_id=e.cost_centre_id)
  AND (l.asset_id IS NULL OR l.asset_id=e.asset_id)
  AND (l.employee_id IS NULL OR l.employee_id=COALESCE(f.responsible_employee_id,e.author_employee_id));

CREATE OR REPLACE FUNCTION org_card_statement_proof() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND state='ACTIVE' AND has_snapshot FOR UPDATE;
    IF NOT FOUND OR NOT EXISTS (
        SELECT 1 FROM public.org_connections c
        JOIN public.org_connector_approvals a ON (a.org_id,a.id,a.revision)=(c.org_id,c.approval_id,c.approval_revision)
        WHERE (c.org_id,c.id)=(NEW.org_id,NEW.connection_id) AND c.state='ACTIVE'
          AND a.kind='FUEL_CARD_STATEMENT' AND a.decision='APPROVED' AND a.ready_at<=clock_timestamp()
          AND (a.provider_code,a.resource_id)=(NEW.provider_code,NEW.source_account_id)
          AND NOT EXISTS (SELECT 1 FROM public.org_connector_approvals n
                          WHERE (n.org_id,n.id)=(a.org_id,a.id) AND n.revision>a.revision)
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='card statement connection unavailable';
    END IF;
    IF NEW.fueling_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM public.org_fuelings f
        WHERE (f.org_id,f.id)=(NEW.org_id,NEW.fueling_id) AND f.payer='COMPANY' AND f.payment_method='FUEL_CARD'
          AND (f.occurred_at,f.occurred_submicro,COALESCE((
              SELECT r.corrected_paid_centavos FROM public.org_fueling_review_entries r
              WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) ORDER BY r.sequence DESC LIMIT 1),f.paid_centavos))=(NEW.occurred_at,NEW.occurred_submicro,NEW.paid_centavos)
          AND (SELECT e.state FROM public.org_fueling_review_entries e WHERE (e.org_id,e.fueling_id)=(f.org_id,f.id)
               ORDER BY e.sequence DESC LIMIT 1)='APPROVED'
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='card statement match unavailable';
    END IF;
    RETURN NEW;
END $$;
