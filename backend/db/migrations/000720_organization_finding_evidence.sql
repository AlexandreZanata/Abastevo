-- BR-FIND-006, 011 and BR-KPI-016. Additive: the previous release keeps
-- writing findings, runs and settings exactly as before.

-- The record that a confirmed finding sends to correction, as "fueling:<id>"
-- or "reading:<id>". Nothing changes that record here (BR-FIND-008).
ALTER TABLE org_findings ADD COLUMN followup_subject TEXT NOT NULL DEFAULT ''
    CHECK (followup_subject ~ '^((fueling|reading):[0-9a-f-]{36})?$');
-- A later run that no longer finds the difference of a decided finding: a note
-- beside the decision, never a change of it. It leaves when a run finds the
-- difference again.
ALTER TABLE org_findings ADD COLUMN unsupported_by_run_id UUID;

-- DISMISSED closes a finding without an analysis, with a written reason.
ALTER TABLE org_findings DROP CONSTRAINT org_findings_state_check;
ALTER TABLE org_findings ADD CONSTRAINT org_findings_state_check
    CHECK (state IN ('OPEN', 'IN_REVIEW', 'CONFIRMED', 'EXPLAINED', 'FALSE_POSITIVE', 'DISMISSED', 'SUPERSEDED'));
ALTER TABLE org_findings DROP CONSTRAINT org_findings_decided_reason;
ALTER TABLE org_findings ADD CONSTRAINT org_findings_decided_reason
    CHECK (state NOT IN ('CONFIRMED', 'EXPLAINED', 'FALSE_POSITIVE', 'DISMISSED') OR length(btrim(decision_reason)) >= 1);

-- The thresholds and the types that one run used.
ALTER TABLE org_finding_runs ADD COLUMN parameters_json JSONB NOT NULL DEFAULT '{}'::jsonb
    CHECK (jsonb_typeof(parameters_json) = 'object');

-- Closed intervals below which a rate is a small sample and no baseline.
ALTER TABLE org_finding_settings ADD COLUMN min_sample_intervals INTEGER NOT NULL DEFAULT 3
    CHECK (min_sample_intervals BETWEEN 2 AND 10);
