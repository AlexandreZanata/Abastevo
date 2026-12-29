-- B-BR-FIS-141..143. What the company had before it started to use Fiscal.
-- The amount of an opening account or of the opening cash has its own column,
-- so no sum of revenue, cost, expense or adjustment can include it.
ALTER TABLE org_fiscal_entries
 ADD COLUMN opening bigint NOT NULL DEFAULT 0 CHECK (opening BETWEEN -1000000000000 AND 1000000000000),
 DROP CONSTRAINT org_fiscal_entries_kind_check,
 ADD CONSTRAINT org_fiscal_entries_kind_check CHECK (kind IN
  ('PURCHASE','SALE','SERVICE','WITHDRAWAL','COUNT','EXPENSE','RETURN','REVERSAL','CORRECTION',
   'OPENING','OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH')),
 -- The unnamed product check from migration 600, with the new kinds.
 DROP CONSTRAINT org_fiscal_entries_check3,
 ADD CONSTRAINT org_fiscal_entries_product CHECK (
  (sku='' AND unit='' AND kind IN ('EXPENSE','SERVICE','RETURN','REVERSAL','OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH')
    AND quantity_before=0 AND quantity_after=0)
  OR (sku ~ '^[A-Z0-9][A-Z0-9_.-]{0,39}$' AND unit IN ('UN','KG','L','M')
    AND kind NOT IN ('EXPENSE','SERVICE','OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH'))),
 ADD CONSTRAINT org_fiscal_entries_opening CHECK (
  CASE WHEN kind IN ('OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH') THEN opening>0
    WHEN kind='REVERSAL' THEN opening=0 OR opening<0 AND sku='' ELSE opening=0 END
  AND (kind<>'OPENING' OR quantity_before=0 AND quantity_after>0 AND value_after>0)
  AND (opening=0 AND kind<>'OPENING' OR revenue=0 AND cost=0 AND expense=0 AND adjustment=0));
DROP INDEX org_fiscal_cash_month;
CREATE INDEX org_fiscal_cash_month ON org_fiscal_entries(org_id,date_trunc('month',reporting_day::timestamp),recorded_at DESC,operation_id DESC)
 WHERE kind IN ('PURCHASE','EXPENSE','SALE','SERVICE','OPENING_RECEIVABLE','OPENING_PAYABLE');
CREATE INDEX org_fiscal_opening_cash ON org_fiscal_entries(org_id,sequence_no DESC) WHERE kind='OPENING_CASH';
