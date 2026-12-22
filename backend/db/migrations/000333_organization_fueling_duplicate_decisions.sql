-- EMP-FUEL-006, BR-FUEL-020. A reviewer records that two similar fuelings are
-- both real. The decision holds for the reviewed versions only: a corrected
-- fueling raises the suspicion again. Nothing is merged or removed.
CREATE TABLE org_fueling_duplicate_decisions (
 org_id uuid NOT NULL,
 fueling_id uuid NOT NULL,
 other_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 other_revision bigint NOT NULL CHECK(other_revision>0),
 -- The record the reviewer had open and the review sequence they saw.
 opened_id uuid NOT NULL,
 opened_sequence bigint NOT NULL CHECK(opened_sequence>0),
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 reason text NOT NULL CHECK(org_asset_text_valid(reason,280,true)),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,fueling_id,other_id,revision,other_revision),
 UNIQUE(org_id,operation_id),
 CHECK(fueling_id<other_id AND opened_id IN (fueling_id,other_id)),
 FOREIGN KEY(org_id,fueling_id) REFERENCES org_fuelings(org_id,id),
 FOREIGN KEY(org_id,other_id) REFERENCES org_fuelings(org_id,id),
 FOREIGN KEY(org_id,opened_id,opened_sequence) REFERENCES org_fueling_review_entries(org_id,fueling_id,sequence),
 FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE INDEX org_fueling_duplicate_decisions_other ON org_fueling_duplicate_decisions(org_id,other_id);
ALTER TABLE org_fueling_duplicate_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fueling_duplicate_decisions FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fueling_duplicate_decision_scope ON org_fueling_duplicate_decisions
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fueling_duplicate_decisions FROM PUBLIC;
CREATE TRIGGER org_fueling_duplicate_decision_keep BEFORE UPDATE OR DELETE OR TRUNCATE ON org_fueling_duplicate_decisions
 FOR EACH STATEMENT EXECUTE FUNCTION org_sync_keep_history();

-- The rule of migration 000315, now naming the other fueling. Rejected and
-- cancelled fuelings raise no suspicion.
CREATE FUNCTION org_fueling_duplicates(selected_org uuid,selected_fueling uuid)
RETURNS TABLE(other_id uuid,revision bigint,other_revision bigint,other_sequence bigint,other_state text,
 other_quantity bigint,other_paid bigint,decided_reason text)
LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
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
 WHERE (f.org_id,f.id)=(selected_org,selected_fueling) AND b.state NOT IN ('REJECTED','CANCELLED')
  AND (((other.occurred_at BETWEEN f.occurred_at-make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30))
                               AND f.occurred_at+make_interval(mins=>COALESCE(cfg.duplicate_window_minutes,30)))
     AND (a.quantity=b.quantity OR a.paid=b.paid))
    OR (timezone(root.time_zone,other.occurred_at)::date=timezone(root.time_zone,f.occurred_at)::date
        AND a.quantity=b.quantity AND a.paid=b.paid))
$$;

CREATE OR REPLACE FUNCTION org_fueling_duplicate_pending(org UUID, fueling UUID) RETURNS BOOLEAN LANGUAGE SQL STABLE SET search_path=pg_catalog AS $$
 SELECT EXISTS (SELECT 1 FROM public.org_fueling_duplicates(org,fueling) p WHERE p.decided_reason IS NULL)
$$;

-- The reviewer is independent of both records, as in an approval.
CREATE FUNCTION org_fueling_duplicate_decision_source() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE actor public.org_memberships%ROWTYPE;person uuid;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 PERFORM 1 FROM public.organizations WHERE org_id=NEW.org_id AND has_snapshot AND state='ACTIVE' FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling review unavailable'; END IF;
 SELECT * INTO actor FROM public.org_memberships WHERE (org_id,id)=(NEW.org_id,NEW.actor_membership_id)
  AND state='ACTIVE' AND account_id IS NOT NULL;
 IF NOT FOUND THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling actor unavailable'; END IF;
 person=public.org_sync_review_employee_canonical(NEW.org_id,actor.employee_id);
 IF person IS NULL OR person<>actor.employee_id OR EXISTS (
   SELECT 1 FROM public.org_fuelings f WHERE f.org_id=NEW.org_id AND f.id IN (NEW.fueling_id,NEW.other_id)
    AND (person IS NOT DISTINCT FROM public.org_sync_review_employee_canonical(NEW.org_id,f.author_employee_id)
     OR person IS NOT DISTINCT FROM public.org_sync_review_employee_canonical(NEW.org_id,f.responsible_employee_id)
     OR EXISTS (SELECT 1 FROM public.org_memberships m WHERE (m.org_id,m.id,m.account_id)=(f.org_id,f.author_membership_id,actor.account_id)))
  ) OR NOT EXISTS (
   SELECT 1 FROM public.org_audit_events a
   WHERE (a.org_id,a.operation_id,a.actor_id,a.target_id)=(NEW.org_id,NEW.operation_id,actor.account_id,NEW.opened_id)
     AND a.target_type='fueling.review' AND a.action='fueling.review.both_valid'
  ) THEN RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling reviewer unavailable'; END IF;
 IF NOT EXISTS (
   SELECT 1 FROM public.org_fueling_duplicates(NEW.org_id,NEW.fueling_id) p
   WHERE (p.other_id,p.revision,p.other_revision)=(NEW.other_id,NEW.revision,NEW.other_revision) AND p.decided_reason IS NULL
 ) OR NEW.opened_sequence IS DISTINCT FROM (SELECT max(r.sequence) FROM public.org_fueling_review_entries r
   WHERE (r.org_id,r.fueling_id)=(NEW.org_id,NEW.opened_id)) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fueling suspicion unavailable';
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_fueling_duplicate_decision_source BEFORE INSERT ON org_fueling_duplicate_decisions
 FOR EACH ROW EXECUTE FUNCTION org_fueling_duplicate_decision_source();
