-- A separately authorized vehicle fix may update the expiring projection.
-- Raw phone segments retain their original PHONE-only constraint.
ALTER TABLE org_tracking_live_positions
    DROP CONSTRAINT org_tracking_live_positions_source_check,
    ADD CONSTRAINT org_tracking_live_positions_source_check
    CHECK (source IS NULL OR source IN ('PHONE','VEHICLE_GPS'));
