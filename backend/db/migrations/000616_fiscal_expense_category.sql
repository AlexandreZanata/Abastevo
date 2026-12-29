-- B-BR-FIS-045. The empty sentinel preserves earlier receipts and old
-- writers. Corrections derive their bucket from the immutable source.
ALTER TABLE org_fiscal_entries
 ADD COLUMN expense_category text NOT NULL DEFAULT '',
 ADD CONSTRAINT org_fiscal_entries_expense_category CHECK (
   expense_category='' OR (kind='EXPENSE' AND expense_category IN
     ('RENT','UTILITIES','PAYROLL','TAXES','SERVICES','MAINTENANCE','TRANSPORT','OTHER'))
 );
