-- B-BR-FIS-145..146. The declared day of the fact, beside the immutable
-- instant of the record. Without it the reporting day is the local day of the
-- record, as in every earlier row. With it the reporting day is that day, so
-- the period gate and each monthly read follow the occurrence.
ALTER TABLE org_fiscal_entries
 ADD COLUMN occurred_on date,
 DROP CONSTRAINT org_fiscal_entries_check,
 ADD CONSTRAINT org_fiscal_entries_day CHECK (
  CASE WHEN occurred_on IS NULL THEN reporting_day=(recorded_at AT TIME ZONE reporting_zone)::date
   ELSE reporting_day=occurred_on AND occurred_on BETWEEN DATE '2000-01-01' AND (recorded_at AT TIME ZONE reporting_zone)::date END);
ALTER TABLE org_fiscal_cash
 ADD COLUMN occurred_on date,
 DROP CONSTRAINT org_fiscal_cash_check1,
 ADD CONSTRAINT org_fiscal_cash_occurrence CHECK (kind<>'MATCH' OR occurred_on IS NULL),
 ADD CONSTRAINT org_fiscal_cash_day CHECK (
  CASE WHEN occurred_on IS NULL THEN reporting_day=(recorded_at AT TIME ZONE reporting_zone)::date
   ELSE reporting_day=occurred_on AND occurred_on BETWEEN DATE '2000-01-01' AND (recorded_at AT TIME ZONE reporting_zone)::date END);
