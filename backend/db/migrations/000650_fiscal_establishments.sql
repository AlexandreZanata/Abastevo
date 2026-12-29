-- B-BR-FIS-200..206. Every posting belongs to one establishment. The zero key
-- is the default establishment of the company: earlier rows keep it and are
-- never rewritten. Cash, schedules and drafts follow the posting they name.
ALTER TABLE org_fiscal_entries
 ADD COLUMN establishment_id uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
 ADD COLUMN establishment_ref uuid GENERATED ALWAYS AS (NULLIF(establishment_id,'00000000-0000-0000-0000-000000000000'::uuid)) STORED,
 ADD COLUMN transfer_id uuid,
 ADD CONSTRAINT org_fiscal_entries_establishment_fkey FOREIGN KEY (org_id,establishment_ref) REFERENCES org_establishments(org_id,id),
 ADD CONSTRAINT org_fiscal_entries_transfer_fkey FOREIGN KEY (org_id,transfer_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 DROP CONSTRAINT org_fiscal_entries_org_id_sku_sequence_no_key,
 ADD CONSTRAINT org_fiscal_entries_pool UNIQUE (org_id,establishment_id,sku,sequence_no),
 DROP CONSTRAINT org_fiscal_entries_kind_check,
 ADD CONSTRAINT org_fiscal_entries_kind_check CHECK (kind IN
  ('PURCHASE','SALE','SERVICE','WITHDRAWAL','COUNT','EXPENSE','RETURN','REVERSAL','CORRECTION',
   'OPENING','OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH','TRANSFER')),
 ADD CONSTRAINT org_fiscal_entries_transfer CHECK (
  CASE WHEN transfer_id IS NULL THEN kind<>'TRANSFER'
   ELSE kind IN ('TRANSFER','REVERSAL') AND sku<>'' AND quantity_before<>quantity_after
    AND revenue=0 AND cost=0 AND expense=0 AND adjustment=0 AND opening=0 AND corrects_id IS NULL END);
DROP INDEX org_fiscal_item_sequence;
CREATE INDEX org_fiscal_item_sequence ON org_fiscal_entries(org_id,establishment_id,sku,sequence_no DESC)
 INCLUDE(recorded_at,unit,quantity_after,value_after) WHERE sku<>'';
-- One unit per item in the whole company.
CREATE INDEX org_fiscal_item_unit ON org_fiscal_entries(org_id,sku,unit,recorded_at DESC) WHERE sku<>'';
CREATE INDEX org_fiscal_transfer_sides ON org_fiscal_entries(org_id,transfer_id) WHERE transfer_id IS NOT NULL;

-- B-BR-FIS-200, 203, 205, 206. A stock movement continues the last one of its
-- own pool, and a follow-up stays where its original is. Both sides of a
-- transfer exist at commit and add up to zero. This also stops an older API,
-- which knows no establishment, from mixing two pools or undoing one side.
CREATE FUNCTION org_fiscal_entry_place() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
 sides record;
BEGIN
 IF NEW.sku<>'' AND NOT (CASE WHEN NEW.sequence_no=1 THEN NEW.quantity_before=0 AND NEW.value_before=0
  ELSE EXISTS(SELECT 1 FROM public.org_fiscal_entries p WHERE p.org_id=NEW.org_id AND p.establishment_id=NEW.establishment_id AND p.sku=NEW.sku
   AND p.sequence_no=NEW.sequence_no-1 AND p.quantity_after=NEW.quantity_before AND p.value_after=NEW.value_before) END) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fiscal movement left its stock pool';
 END IF;
 IF EXISTS(SELECT 1 FROM public.org_fiscal_entries o WHERE o.org_id=NEW.org_id AND o.operation_id IN (NEW.original_id,NEW.corrects_id)
  AND (o.establishment_id<>NEW.establishment_id OR (o.transfer_id IS NULL)<>(NEW.transfer_id IS NULL))) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fiscal follow-up left its original';
 END IF;
 IF NEW.transfer_id IS NULL THEN
  RETURN NULL;
 END IF;
 SELECT count(*) AS n,count(DISTINCT e.establishment_id) AS places,count(DISTINCT (e.kind,e.sku,e.unit,e.recorded_at,e.reporting_day)) AS facts,
  sum(e.quantity_after-e.quantity_before) AS quantity,sum(e.value_after-e.value_before) AS value,
  count(DISTINCT o.transfer_id) AS origins,count(DISTINCT o.operation_id) AS undone,bool_and(e.kind='REVERSAL') AS undo INTO sides
 FROM public.org_fiscal_entries e LEFT JOIN public.org_fiscal_entries o ON o.org_id=e.org_id AND o.operation_id=e.original_id
 WHERE e.org_id=NEW.org_id AND e.transfer_id=NEW.transfer_id;
 IF sides.n<>2 OR sides.places<>2 OR sides.facts<>1 OR sides.quantity<>0 OR sides.value<>0
  OR (CASE WHEN sides.undo THEN sides.origins<>1 OR sides.undone<>2 ELSE sides.undone<>0 END) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fiscal transfer does not balance';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_fiscal_entry_place AFTER INSERT ON org_fiscal_entries
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.sku<>'' OR NEW.original_id IS NOT NULL OR NEW.corrects_id IS NOT NULL)
 EXECUTE FUNCTION org_fiscal_entry_place();

-- B-BR-FIS-201. What the zero key means, once per company. The operation is
-- either the explicit choice or the first posting with one establishment.
CREATE TABLE org_fiscal_default_establishments (
 org_id uuid PRIMARY KEY REFERENCES organizations(org_id),
 establishment_id uuid NOT NULL CHECK (establishment_id<>'00000000-0000-0000-0000-000000000000'::uuid),
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 FOREIGN KEY (org_id,establishment_id) REFERENCES org_establishments(org_id,id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
ALTER TABLE org_fiscal_default_establishments ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_default_establishments FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_default_establishments_read ON org_fiscal_default_establishments FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_default_establishments_append ON org_fiscal_default_establishments FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_default_establishments FROM PUBLIC;

-- A default ACL of the migration owner can grant update or delete on each new
-- table. Remove it here (B-BR-FIS-191). The release grants restore the rest.
DO $$
DECLARE grantee_name name;
BEGIN
 FOR grantee_name IN
  SELECT DISTINCT r.rolname
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid='public.org_fiscal_default_establishments'::regclass AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.org_fiscal_default_establishments FROM %I',grantee_name);
 END LOOP;
END $$;
