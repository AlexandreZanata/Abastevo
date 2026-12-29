-- B-BR-FIS-002..004. Append-only operating journal. No issuance authority.
CREATE TABLE org_fiscal_entries (
 org_id uuid NOT NULL REFERENCES organizations(org_id),
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 sku text NOT NULL,
 unit text NOT NULL,
 sequence_no bigint NOT NULL CHECK (sequence_no BETWEEN 1 AND 9007199254740991),
 kind text NOT NULL CHECK (kind IN ('PURCHASE','SALE','SERVICE','WITHDRAWAL','COUNT','EXPENSE','RETURN','REVERSAL')),
 original_id uuid,
 quantity_before bigint NOT NULL CHECK (quantity_before BETWEEN 0 AND 1000000000),
 value_before bigint NOT NULL CHECK (value_before BETWEEN 0 AND 1000000000000),
 quantity_after bigint NOT NULL CHECK (quantity_after BETWEEN 0 AND 1000000000),
 value_after bigint NOT NULL CHECK (value_after BETWEEN 0 AND 1000000000000),
 revenue bigint NOT NULL CHECK (revenue BETWEEN -1000000000000 AND 1000000000000),
 cost bigint NOT NULL CHECK (cost BETWEEN -1000000000000 AND 1000000000000),
 expense bigint NOT NULL CHECK (expense BETWEEN -1000000000000 AND 1000000000000),
 adjustment bigint NOT NULL CHECK (adjustment BETWEEN -1000000000000 AND 1000000000000),
 recorded_at timestamptz NOT NULL,
 reporting_day date NOT NULL,
 reporting_zone text NOT NULL CHECK (length(reporting_zone) BETWEEN 1 AND 80),
 CHECK (reporting_day = (recorded_at AT TIME ZONE reporting_zone)::date),
 PRIMARY KEY (org_id, operation_id),
 UNIQUE (org_id, sku, sequence_no),
 UNIQUE (org_id, original_id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,original_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 CHECK ((kind IN ('RETURN','REVERSAL')) = (original_id IS NOT NULL)),
 CHECK (original_id IS DISTINCT FROM operation_id),
 CHECK ((sku='' AND unit='' AND kind IN ('EXPENSE','SERVICE','RETURN','REVERSAL') AND quantity_before=0 AND quantity_after=0)
     OR (sku ~ '^[A-Z0-9][A-Z0-9_.-]{0,39}$' AND unit IN ('UN','KG','L','M') AND kind NOT IN ('EXPENSE','SERVICE'))),
 CHECK ((quantity_before>0 OR value_before=0) AND (quantity_after>0 OR value_after=0))
);
CREATE INDEX org_fiscal_recent ON org_fiscal_entries(org_id,recorded_at DESC,operation_id DESC);
CREATE TABLE org_fiscal_drafts (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 sale_id uuid NOT NULL,
 model text NOT NULL CHECK(model IN ('55','65','NFSE')),
 recorded_at timestamptz NOT NULL,
 reporting_day date NOT NULL,
 reporting_zone text NOT NULL CHECK (length(reporting_zone) BETWEEN 1 AND 80),
 CHECK (reporting_day = (recorded_at AT TIME ZONE reporting_zone)::date),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,sale_id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,sale_id) REFERENCES org_fiscal_entries(org_id,operation_id)
);
CREATE INDEX org_fiscal_drafts_recent ON org_fiscal_drafts(org_id,recorded_at DESC,operation_id DESC);
ALTER TABLE org_fiscal_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_entries_scope ON org_fiscal_entries
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_drafts_scope ON org_fiscal_drafts
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_entries,org_fiscal_drafts FROM PUBLIC;
