-- B-BR-FIS-133. A replacement is another draft row of the same sale. The
-- replaced row stays. Each sale has one first draft and each draft at most
-- one successor, so exactly one draft of a sale is current.
ALTER TABLE org_fiscal_drafts
 ADD COLUMN replaces_id uuid,
 ADD CONSTRAINT org_fiscal_drafts_sale UNIQUE (org_id,sale_id,operation_id),
 ADD CONSTRAINT org_fiscal_drafts_replaces_fkey FOREIGN KEY (org_id,sale_id,replaces_id)
  REFERENCES org_fiscal_drafts(org_id,sale_id,operation_id),
 ADD CONSTRAINT org_fiscal_drafts_replacement CHECK (replaces_id IS NULL OR replaces_id<>operation_id AND model IN ('55','65')),
 DROP CONSTRAINT org_fiscal_drafts_org_id_sale_id_key;
CREATE UNIQUE INDEX org_fiscal_drafts_first ON org_fiscal_drafts(org_id,sale_id) WHERE replaces_id IS NULL;
CREATE UNIQUE INDEX org_fiscal_drafts_successor ON org_fiscal_drafts(org_id,replaces_id) WHERE replaces_id IS NOT NULL;
-- A numbered job audits its draft as the target. The serving role cannot read
-- the job tables, so it recognizes a reserved draft by this private event.
CREATE INDEX org_fiscal_draft_uses ON org_audit_events(org_id,target_id)
 WHERE target_type IN ('fiscal.nfe','fiscal.dps');
