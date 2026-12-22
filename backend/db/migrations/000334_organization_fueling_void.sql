-- B-BR-EMP-653 (BR-AMD-003, EMP-FUEL-015): an approved fueling can be voided
-- with a reason. The decision is one more entry of the same ledger, so every
-- reader of the latest state stops counting it and the history remains.
ALTER TABLE org_fueling_review_entries DROP CONSTRAINT org_fueling_review_shape;
ALTER TABLE org_fueling_review_entries ADD CONSTRAINT org_fueling_review_shape CHECK (
    sequence>=1 AND revision>=1 AND jsonb_typeof(warning_notes)='object'
    AND (kind='APPROVE' OR warning_notes='{}')
    AND (kind IN ('REJECT','VOID'))=(fuel_entered_tank IS NOT NULL)
    AND (kind IN ('CANCEL','VOID') OR NOT reading_needs_check)
    AND ((revision=1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill,receipt_document_id)=0)
      OR (revision>1 AND num_nonnulls(corrected_quantity,corrected_paid_centavos,corrected_fill)=3))
    AND ((kind='SUBMIT' AND sequence=1 AND revision=1 AND state='SUBMITTED' AND reason='')
      OR (kind='RESUBMIT' AND revision>1 AND state='SUBMITTED' AND reason='')
      OR (kind='OPEN' AND state='IN_REVIEW' AND reason='')
      OR (kind='APPROVE' AND state='APPROVED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
      OR (kind='CANCEL' AND state='CANCELLED' AND (reason='' OR org_asset_text_valid(reason,280,true)))
      OR ((kind,state) IN (('RETURN','RETURNED'),('REJECT','REJECTED'),('VOID','VOIDED')) AND org_asset_text_valid(reason,280,true)))
);

CREATE OR REPLACE FUNCTION org_fueling_review_decision_source()
 RETURNS trigger
 LANGUAGE plpgsql
 SET search_path TO 'pg_catalog'
AS $function$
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
    ('IN_REVIEW','RETURN'),('RETURNED','RESUBMIT'),('RETURNED','CANCEL'),('SUBMITTED','CANCEL'),('APPROVED','VOID')) THEN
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
 NEW.reading_needs_check=(NEW.kind IN ('CANCEL','VOID') AND f.reading_id IS NOT NULL);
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
END $function$
;

CREATE OR REPLACE FUNCTION org_fueling_duplicates(selected_org uuid, selected_fueling uuid)
 RETURNS TABLE(other_id uuid, revision bigint, other_revision bigint, other_sequence bigint, other_state text, other_quantity bigint, other_paid bigint, decided_reason text)
 LANGUAGE sql
 STABLE
 SET search_path TO 'pg_catalog'
AS $function$
 SELECT other.id,a.revision,b.revision,b.sequence,b.state,b.quantity,b.paid,d.reason
 FROM public.org_fuelings f
 JOIN public.organizations root ON root.org_id=f.org_id
 JOIN public.org_fuelings other ON (other.org_id,other.asset_id,other.product)=(f.org_id,f.asset_id,f.product) AND other.id<>f.id
 JOIN LATERAL (
   SELECT r.revision,COALESCE(r.corrected_quantity,f.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,f.paid_centavos) AS paid
   FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id)
   ORDER BY r.sequence DESC LIMIT 1
 ) a ON true
 JOIN LATERAL (
   SELECT r.revision,r.sequence,r.state,COALESCE(r.corrected_quantity,other.quantity) AS quantity,COALESCE(r.corrected_paid_centavos,other.paid_centavos) AS paid
   FROM public.org_fueling_review_entries r WHERE (r.org_id,r.fueling_id)=(other.org_id,other.id)
   ORDER BY r.sequence DESC LIMIT 1
 ) b ON true
 LEFT JOIN public.org_finding_settings cfg ON cfg.org_id=f.org_id
 LEFT JOIN public.org_fueling_duplicate_decisions d ON d.org_id=f.org_id
  AND (d.fueling_id,d.revision,d.other_id,d.other_revision)=
   (LEAST(f.id,other.id),CASE WHEN f.id<other.id THEN a.revision ELSE b.revision END,
    GREATEST(f.id,other.id),CASE WHEN f.id<other.id THEN b.revision ELSE a.revision END)
 WHERE (f.org_id,f.id)=(selected_org,selected_fueling) AND b.state NOT IN ('REJECTED','CANCELLED','VOIDED')
  AND (((other.occurred_at BETWEEN f.occurred_at-make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30))
                               AND f.occurred_at+make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30)))
     AND (a.quantity=b.quantity OR a.paid=b.paid))
    OR (timezone(root.time_zone,other.occurred_at)::date=timezone(root.time_zone,f.occurred_at)::date
        AND a.quantity=b.quantity AND a.paid=b.paid))
$function$
;
