-- B-BR-FIS-011..013. External cash observations and manual statement checks.
-- The face and current amount due remain derived from the original journal.
CREATE TABLE org_fiscal_cash (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 entry_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 source_revision bigint NOT NULL CHECK (source_revision BETWEEN 1 AND 9007199254740989),
 kind text NOT NULL CHECK (kind IN ('SETTLE','REFUND','MATCH','REVERSE')),
 original_id uuid,
 method text NOT NULL CHECK (method IN ('PIX','CARD','TRANSFER','CASH','OTHER')),
 direction text NOT NULL CHECK (direction IN ('IN','OUT')),
 amount_centavos bigint NOT NULL CHECK (amount_centavos BETWEEN 1 AND 1000000000000),
 reference_digest text NOT NULL,
 recorded_at timestamptz NOT NULL,
 reporting_day date NOT NULL,
 reporting_zone text NOT NULL CHECK (length(reporting_zone) BETWEEN 1 AND 80),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,entry_id,operation_id),
 UNIQUE (org_id,entry_id,source_revision),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,entry_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 FOREIGN KEY (org_id,entry_id,original_id) REFERENCES org_fiscal_cash(org_id,entry_id,operation_id),
 CHECK (original_id IS DISTINCT FROM operation_id),
 CHECK (reporting_day = (recorded_at AT TIME ZONE reporting_zone)::date),
 CHECK ((kind IN ('SETTLE','REFUND') AND original_id IS NULL AND reference_digest ~ '^[0-9a-f]{64}$')
    OR (kind IN ('MATCH','REVERSE') AND original_id IS NOT NULL AND reference_digest=''))
);
CREATE UNIQUE INDEX org_fiscal_cash_reference ON org_fiscal_cash(org_id,reference_digest) WHERE reference_digest<>'';
CREATE UNIQUE INDEX org_fiscal_cash_followup ON org_fiscal_cash(org_id,original_id,kind) WHERE original_id IS NOT NULL;
CREATE INDEX org_fiscal_cash_day ON org_fiscal_cash(org_id,reporting_day) INCLUDE (direction,amount_centavos) WHERE kind<>'MATCH';
CREATE INDEX org_fiscal_cash_recent ON org_fiscal_cash(org_id,recorded_at DESC);
CREATE INDEX org_fiscal_cash_month ON org_fiscal_entries(org_id,date_trunc('month',reporting_day::timestamp),recorded_at DESC,operation_id DESC)
 WHERE kind IN ('PURCHASE','EXPENSE','SALE','SERVICE');
ALTER TABLE org_fiscal_cash ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_cash FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_cash_scope ON org_fiscal_cash
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_cash FROM PUBLIC;
