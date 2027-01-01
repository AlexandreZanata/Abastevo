-- EMP-MAINT-005 (BR-MAINT-036): a fueling declared while its asset is in a
-- maintenance hold waits for the company like one declared after a disposal.
-- The source guard of held costs accepts that proof too; the rest is unchanged.
CREATE OR REPLACE FUNCTION org_held_cost_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE o public.org_sync_operations%ROWTYPE;code TEXT;employee UUID;raw JSONB;disposal TIMESTAMPTZ;current_source BOOLEAN;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 SELECT i.code,i.author_employee_id INTO code,employee FROM public.org_sync_review_items i
  JOIN public.org_sync_operations x USING(org_id,operation_id,operation_type,operation_schema,payload_digest)
  WHERE (i.org_id,i.id,i.operation_id)=(NEW.org_id,NEW.review_item_id,NEW.operation_id) AND i.operation_schema=1;
 IF NOT FOUND OR code NOT IN('ACCESS_ENDED_BEFORE_RECEIPT','ORG_SUSPENDED_GRACE','PLAN_CHANGED','PERMISSION_CHANGED','ASSET_UNAVAILABLE')
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost source unavailable';END IF;
 SELECT * INTO o FROM public.org_sync_operations WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id;
 SELECT m.state='ACTIVE' AND d.state='ENROLLED' INTO current_source FROM public.org_memberships m
  JOIN public.org_device_enrollments d ON(d.org_id,d.membership_id)=(m.org_id,m.id)
  WHERE (m.org_id,m.id,m.account_id,m.employee_id,d.id)=(o.org_id,o.membership_id,o.owner_account_id,employee,o.enrollment_id);
 -- The late and state intake guards prove their own codes from history; a
 -- current member's changed rights or disposed asset need a current device.
 IF NOT FOUND OR o.operation_type<>NEW.entity_type||'.submit' OR o.entity_type<>NEW.entity_type OR o.entity_id<>NEW.entity_id
 OR(NOT current_source AND code<>'ACCESS_ENDED_BEFORE_RECEIPT')
 OR EXISTS(SELECT 1 FROM public.org_fuelings f WHERE f.org_id=NEW.org_id AND(f.operation_id=NEW.operation_id OR(NEW.entity_type='fueling' AND f.id=NEW.entity_id)))
 OR EXISTS(SELECT 1 FROM public.org_expenses e WHERE e.org_id=NEW.org_id AND(e.operation_id=NEW.operation_id OR(NEW.entity_type='expense' AND e.id=NEW.entity_id)))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost source unavailable';END IF;
 SELECT disposed_at INTO disposal FROM public.org_assets WHERE org_id=NEW.org_id AND id=NEW.asset_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='private reference not found';END IF;
 raw=convert_from(NEW.canonical_operation,'UTF8')::jsonb;
 IF (raw->>'org_id',raw->>'operation_id',raw->>'owner_account_id',raw->>'api_origin',raw->>'membership_id',raw->>'enrollment_id',
     raw->>'type',raw->>'operation_schema',raw->'entity'->>'type',raw->'entity'->>'id',raw->>'payload_digest',raw->'payload'->>'asset_id')
    IS DISTINCT FROM (NEW.org_id::text,NEW.operation_id::text,o.owner_account_id::text,o.api_origin,o.membership_id::text,o.enrollment_id::text,
     o.operation_type,'1',NEW.entity_type,NEW.entity_id::text,o.payload_digest,NEW.asset_id::text)
 OR raw->>'occurred_at' IS NULL
 OR(code='ASSET_UNAVAILABLE' AND(disposal IS NULL OR(raw->>'occurred_at')::timestamptz<disposal) AND NOT(NEW.entity_type='fueling' AND(
  EXISTS(SELECT 1 FROM public.org_work_orders w WHERE w.org_id=NEW.org_id AND w.asset_id=NEW.asset_id AND w.hold_started_at<=(raw->>'occurred_at')::timestamptz
   AND(w.hold_open OR(raw->>'occurred_at')::timestamptz<=w.hold_ended_at))
  OR EXISTS(SELECT 1 FROM public.org_work_order_past_holds p WHERE p.org_id=NEW.org_id AND p.asset_id=NEW.asset_id AND p.started_at<=(raw->>'occurred_at')::timestamptz
   AND(raw->>'occurred_at')::timestamptz<=p.ended_at))))
 THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='held cost proof unavailable';END IF;
 RETURN NEW;
END $$;
