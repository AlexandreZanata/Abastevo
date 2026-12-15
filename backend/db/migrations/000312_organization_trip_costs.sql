-- B-BR-EMP-633. The existing expense operation is shared by a fueling
-- and its one projected cost. The optional link never creates another cost.
CREATE TABLE org_trip_cost_links (
    org_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    trip_id UUID NOT NULL,
    PRIMARY KEY (org_id,operation_id),
    FOREIGN KEY (org_id,trip_id) REFERENCES org_trips(org_id,id),
    FOREIGN KEY (org_id,operation_id) REFERENCES org_expenses(org_id,operation_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX org_trip_cost_links_by_trip ON org_trip_cost_links(org_id,trip_id);
ALTER TABLE org_trip_cost_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_trip_cost_links FORCE ROW LEVEL SECURITY;
CREATE POLICY org_trip_cost_links_scope ON org_trip_cost_links
    USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_trip_cost_links_history BEFORE UPDATE OR DELETE OR TRUNCATE ON org_trip_cost_links
    FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

CREATE FUNCTION org_trip_cost_complete() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.org_trips t JOIN public.org_expenses x
        ON (x.org_id,x.asset_id,x.author_membership_id,x.author_employee_id)
          =(t.org_id,t.asset_id,t.author_membership_id,t.driver_employee_id)
        WHERE (t.org_id,t.id,x.operation_id)=(NEW.org_id,NEW.trip_id,NEW.operation_id)
          AND t.author_employee_id=t.driver_employee_id AND t.state<>'CANCELLED'
    ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='trip cost source unavailable'; END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_trip_cost_complete AFTER INSERT ON org_trip_cost_links
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_trip_cost_complete();

-- A missing target yields a review item instead of an applied cost. Only
-- the original sealed operation retains the untrusted reference.
CREATE TABLE org_trip_orphan_costs (
    org_id UUID NOT NULL,
    review_item_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    entity_type TEXT NOT NULL CHECK(entity_type IN ('fueling','expense')),
    entity_id UUID NOT NULL,
    asset_id UUID NOT NULL,
    canonical_operation BYTEA NOT NULL CHECK(octet_length(canonical_operation) BETWEEN 1 AND 8192),
    PRIMARY KEY (org_id,review_item_id),
    UNIQUE (org_id,operation_id),
    UNIQUE (org_id,entity_type,entity_id),
    FOREIGN KEY (org_id,review_item_id,operation_id) REFERENCES org_sync_review_items(org_id,id,operation_id),
    FOREIGN KEY (org_id,asset_id) REFERENCES org_assets(org_id,id)
);
ALTER TABLE org_trip_orphan_costs ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_trip_orphan_costs FORCE ROW LEVEL SECURITY;
CREATE POLICY org_trip_orphan_costs_scope ON org_trip_orphan_costs
    USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_trip_orphan_costs_history BEFORE UPDATE OR DELETE OR TRUNCATE ON org_trip_orphan_costs
    FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

CREATE FUNCTION org_trip_orphan_cost_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE raw JSONB; operation public.org_sync_operations%ROWTYPE;
BEGIN
    SELECT o.* INTO operation FROM public.org_sync_operations o
      JOIN public.org_sync_review_items i USING(org_id,operation_id,operation_type,operation_schema,payload_digest)
      JOIN public.org_memberships m ON (m.org_id,m.id,m.account_id,m.employee_id)
        =(o.org_id,o.membership_id,o.owner_account_id,i.author_employee_id)
      JOIN public.org_device_enrollments d ON (d.org_id,d.id,d.membership_id)=(o.org_id,o.enrollment_id,o.membership_id)
      WHERE (o.org_id,o.operation_id,i.id,o.entity_type,o.entity_id)=(NEW.org_id,NEW.operation_id,NEW.review_item_id,NEW.entity_type,NEW.entity_id)
        AND i.code='ORPHAN_REFERENCE' AND o.operation_type=NEW.entity_type || '.submit'
        AND o.operation_schema=1 AND m.state='ACTIVE' AND d.state='ENROLLED';
    IF NOT FOUND OR EXISTS (SELECT 1 FROM public.org_expenses e WHERE e.org_id=NEW.org_id AND
       (e.operation_id=NEW.operation_id OR (NEW.entity_type='expense' AND e.id=NEW.entity_id) OR
        (NEW.entity_type='fueling' AND e.fueling_id=NEW.entity_id))) THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='orphan cost unavailable';
    END IF;
    raw=convert_from(NEW.canonical_operation,'UTF8')::jsonb;
    IF (raw->>'org_id',raw->>'operation_id',raw->>'owner_account_id',raw->>'api_origin',
        raw->>'membership_id',raw->>'enrollment_id',raw->>'type',raw->>'operation_schema',
        raw->'entity'->>'type',raw->'entity'->>'id',raw->>'payload_digest',raw->'payload'->>'asset_id',
        raw->'soft_references'->0->>'type',jsonb_array_length(raw->'soft_references'))
      IS DISTINCT FROM (NEW.org_id::text,NEW.operation_id::text,operation.owner_account_id::text,operation.api_origin,
        operation.membership_id::text,operation.enrollment_id::text,operation.operation_type,'1',NEW.entity_type,
        NEW.entity_id::text,operation.payload_digest,NEW.asset_id::text,'trip',1)
      OR (raw->'soft_references'->0->>'id')::uuid IS NULL THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='orphan cost proof unavailable';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER org_trip_orphan_cost_source BEFORE INSERT ON org_trip_orphan_costs
    FOR EACH ROW EXECUTE FUNCTION org_trip_orphan_cost_source();

-- Keep all previously installed meter, trip and plan-change proofs.
ALTER FUNCTION org_sync_review_source_valid(UUID,UUID,TEXT,BIGINT) RENAME TO org_sync_review_source_through_307;
CREATE OR REPLACE FUNCTION org_sync_review_source_valid(org UUID,review UUID,owner_type TEXT,owner_schema BIGINT) RETURNS BOOLEAN
 LANGUAGE plpgsql VOLATILE SET search_path=pg_catalog AS $$
BEGIN
 IF owner_type NOT IN ('fueling.submit','expense.submit') OR owner_schema<>1 OR NOT EXISTS(
     SELECT 1 FROM public.org_sync_review_items i WHERE i.org_id=org AND i.id=review AND i.code='ORPHAN_REFERENCE'
 ) THEN
   RETURN public.org_sync_review_source_through_307(org,review,owner_type,owner_schema);
 END IF;
 RETURN EXISTS(
    SELECT 1 FROM public.org_sync_review_items i
    JOIN public.org_trip_orphan_costs h ON(h.org_id,h.review_item_id,h.operation_id)=(i.org_id,i.id,i.operation_id)
    JOIN public.org_sync_acknowledgements a ON (a.org_id,a.operation_id,a.review_item_id,a.result,a.code,a.review_proof_version)
       =(i.org_id,i.operation_id,i.id,i.acknowledgement_result,i.code,i.proof_version)
    WHERE i.org_id=org AND i.id=review AND i.operation_type=owner_type AND i.operation_schema=owner_schema
      AND i.code='ORPHAN_REFERENCE');
END $$;
CREATE CONSTRAINT TRIGGER org_trip_orphan_cost_complete AFTER INSERT ON org_trip_orphan_costs
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_sync_review_complete();

CREATE FUNCTION org_trip_orphan_reserve_identity() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.org_trip_orphan_costs h WHERE h.org_id=NEW.org_id AND
        (h.operation_id=NEW.operation_id OR (h.entity_type='expense' AND h.entity_id=NEW.id)
         OR (h.entity_type='fueling' AND h.entity_id=NEW.fueling_id))) THEN
        RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='review identity reserved';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER org_trip_orphan_reserve_identity BEFORE INSERT ON org_expenses
    FOR EACH ROW EXECUTE FUNCTION org_trip_orphan_reserve_identity();
