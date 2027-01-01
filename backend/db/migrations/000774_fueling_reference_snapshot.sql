-- An accepted fueling owns one immutable basis per source. Historical rows
-- without capture_version predate the writer and retain their prior meaning.
ALTER TABLE org_price_comparisons
 ADD COLUMN capture_version smallint,
 ADD COLUMN station_id uuid,
 ADD COLUMN municipality_code text,
 ADD COLUMN source_revision_id uuid,
 ADD COLUMN period_start timestamptz,
 ADD COLUMN period_end timestamptz,
 ADD COLUMN age_days integer,
 ADD COLUMN maximum_age_days integer,
 ADD COLUMN minimum_coverage integer,
 ADD COLUMN rounding_rule text,
 ADD COLUMN previous_comparison_id uuid,
 ADD CONSTRAINT org_price_comparison_previous FOREIGN KEY (org_id,previous_comparison_id)
  REFERENCES org_price_comparisons(org_id,id),
 ADD CONSTRAINT org_price_capture_valid CHECK (capture_version IS NULL OR (
  capture_version=1 AND num_nonnulls(maximum_age_days,minimum_coverage,rounding_rule)=3
  AND maximum_age_days BETWEEN 7 AND 28 AND minimum_coverage BETWEEN 1 AND 10
  AND rounding_rule='HALF_UP' AND quantity_milli>0 AND paid_cents>=0
  AND (station_id IS NULL)=(place_rule='UNKNOWN')
  AND (period_start IS NULL)=(period_end IS NULL)
  AND (period_start IS NULL OR period_start<period_end)
  AND (reference_unit_price_milli IS NULL OR (reference_unit_price_milli>0
    AND period_start IS NOT NULL AND coverage_stations>0 AND age_days IS NOT NULL))
  AND ((status='INSUFFICIENT_DATA' AND insufficiency_reason<>''
    AND num_nonnulls(reference_cents,difference_cents,difference_per_unit_milli)=0)
   OR (status='COMPUTED' AND station_id IS NOT NULL AND insufficiency_reason=''
    AND price_condition=reference_condition AND price_condition<>''
    AND num_nonnulls(reference_unit_price_milli,reference_cents,difference_cents,difference_per_unit_milli)=4
    AND difference_cents=paid_cents-reference_cents
    AND difference_per_unit_milli=effective_unit_price_milli-reference_unit_price_milli))));
CREATE UNIQUE INDEX org_price_capture_once
 ON org_price_comparisons(org_id,fueling_id,fueling_revision,reference_source,methodology_version)
 WHERE capture_version IS NOT NULL;
CREATE TRIGGER org_price_capture_immutable BEFORE UPDATE OR DELETE ON org_price_comparisons
 FOR EACH ROW WHEN (OLD.capture_version IS NOT NULL) EXECUTE FUNCTION org_f6_keep_history();
