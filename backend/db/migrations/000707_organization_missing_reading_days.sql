-- BR-MAINT-009. The company chooses after how many days without a reading its
-- managers are told. A server from before this migration keeps its 30 days.
ALTER TABLE org_finding_settings ADD COLUMN missing_reading_days INTEGER NOT NULL DEFAULT 30 CHECK(missing_reading_days BETWEEN 7 AND 90);
