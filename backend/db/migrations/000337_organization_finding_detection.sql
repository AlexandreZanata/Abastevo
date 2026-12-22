-- B-BR-EMP-661. The detection job runs without a person: a run that nobody
-- asked for has no requesting member. The index serves "when did this company
-- last run" for the hourly job.
ALTER TABLE org_finding_runs ALTER COLUMN requested_by_membership_id DROP NOT NULL;
CREATE INDEX org_finding_runs_latest ON org_finding_runs(org_id,started_at DESC);
