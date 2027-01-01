-- B-BR-FIS-130..131. A correction points to its purchase and stores the
-- purchase as it stands afterwards. The purchase row itself never changes.
-- The reversal of a correction carries the restored state and the same link.
ALTER TABLE org_fiscal_entries
 ADD COLUMN corrects_id uuid,
 ADD COLUMN acquired_quantity bigint CHECK (acquired_quantity BETWEEN 0 AND 1000000000),
 ADD COLUMN acquired_value bigint CHECK (acquired_value BETWEEN 0 AND 1000000000000),
 DROP CONSTRAINT org_fiscal_entries_kind_check,
 ADD CONSTRAINT org_fiscal_entries_kind_check CHECK (kind IN
  ('PURCHASE','SALE','SERVICE','WITHDRAWAL','COUNT','EXPENSE','RETURN','REVERSAL','CORRECTION')),
 ADD CONSTRAINT org_fiscal_entries_corrects_fkey FOREIGN KEY (org_id,corrects_id)
  REFERENCES org_fiscal_entries(org_id,operation_id),
 ADD CONSTRAINT org_fiscal_entries_correction CHECK (
  CASE WHEN corrects_id IS NULL THEN kind<>'CORRECTION' AND acquired_quantity IS NULL AND acquired_value IS NULL
   ELSE kind IN ('CORRECTION','REVERSAL') AND corrects_id<>operation_id AND revenue=0 AND cost=0 AND expense=0
    AND acquired_quantity IS NOT NULL AND acquired_value IS NOT NULL AND (acquired_quantity=0)=(acquired_value=0) END);
CREATE INDEX org_fiscal_entry_corrections ON org_fiscal_entries(org_id,corrects_id,sequence_no DESC)
 INCLUDE (kind,acquired_quantity,acquired_value,recorded_at) WHERE corrects_id IS NOT NULL;
