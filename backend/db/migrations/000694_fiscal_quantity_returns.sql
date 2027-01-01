-- B-BR-FIS-275..277. Keep original_id unique for a full compensation.
-- Each quantity return carries the remaining quantity and face in the
-- indexed chain of corrections. A share can round to zero.
ALTER TABLE org_fiscal_entries
 DROP CONSTRAINT org_fiscal_entries_kind_check,
 ADD CONSTRAINT org_fiscal_entries_kind_check CHECK (kind IN
  ('PURCHASE','SALE','SERVICE','WITHDRAWAL','COUNT','EXPENSE','RETURN','REVERSAL','CORRECTION',
   'OPENING','OPENING_RECEIVABLE','OPENING_PAYABLE','OPENING_CASH','TRANSFER','CUSTOMER_RETURN','SUPPLIER_RETURN')),
 DROP CONSTRAINT org_fiscal_entries_correction,
 ADD CONSTRAINT org_fiscal_entries_correction CHECK (
  CASE WHEN corrects_id IS NULL THEN kind NOT IN ('CORRECTION','CUSTOMER_RETURN','SUPPLIER_RETURN')
    AND acquired_quantity IS NULL AND acquired_value IS NULL
   ELSE corrects_id<>operation_id AND expense=0 AND acquired_quantity IS NOT NULL AND acquired_value IS NOT NULL
    AND CASE WHEN kind='CUSTOMER_RETURN' THEN quantity_after>quantity_before AND value_after>=value_before
      AND cost=value_before-value_after AND revenue<=0 AND adjustment=0
     WHEN kind='SUPPLIER_RETURN' THEN quantity_after<quantity_before AND value_after<=value_before
      AND revenue=0 AND cost=0 AND adjustment>=value_after-value_before
     ELSE kind IN ('CORRECTION','REVERSAL') AND revenue=0 AND cost=0 AND (acquired_quantity=0)=(acquired_value=0)
    END END),
 ADD CONSTRAINT org_fiscal_entries_return_balance CHECK (
    kind NOT IN ('CUSTOMER_RETURN','SUPPLIER_RETURN') OR acquired_quantity>0 OR acquired_value=0);
