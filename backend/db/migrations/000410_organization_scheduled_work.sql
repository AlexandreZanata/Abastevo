-- 000410: unattended company work (B-BR-EMP-850..853). Additive: nothing that
-- the previous release reads or writes changes its meaning.

-- A finding is told to the administrators once (B-BR-EMP-851). The mark is not
-- a change of the question, so it does not move the revision.
ALTER TABLE org_findings ADD COLUMN escalated_at TIMESTAMPTZ
    CHECK (escalated_at IS NULL OR isfinite(escalated_at));
-- Only what still can be told, oldest first.
CREATE INDEX org_findings_overdue_idx ON org_findings (org_id, created_at, id)
    WHERE state = 'OPEN' AND assigned_membership_id IS NULL AND escalated_at IS NULL;

-- The unread count reads only what is unread (B-BR-EMP-854), however long the
-- read history of a member is.
CREATE INDEX org_notification_notices_unread ON org_notification_notices (org_id, membership_id)
    WHERE read_at IS NULL;

-- A schedule runs only with a next due instant (B-BR-EMP-853). Stored ones
-- have none and stay idle. An ended schedule keeps its history.
ALTER TABLE org_report_schedules ADD COLUMN next_due_at TIMESTAMPTZ
    CHECK (next_due_at IS NULL OR isfinite(next_due_at));
-- A full export queue is waited for from its first refusal (B-BR-EMP-859). The
-- last refusal also puts the schedule behind the others due.
ALTER TABLE org_report_schedules ADD COLUMN queue_full_since TIMESTAMPTZ
    CHECK (queue_full_since IS NULL OR isfinite(queue_full_since));
ALTER TABLE org_report_schedules ADD COLUMN queue_refused_at TIMESTAMPTZ
    CHECK (queue_refused_at IS NULL OR isfinite(queue_refused_at));
ALTER TABLE org_report_schedules DROP CONSTRAINT org_report_schedules_state_check;
ALTER TABLE org_report_schedules ADD CONSTRAINT org_report_schedules_state_check
    CHECK (state IN ('ACTIVE', 'PAUSED', 'ENDED'));
ALTER TABLE org_report_schedules ADD CONSTRAINT org_report_schedules_ended_not_due
    CHECK (state <> 'ENDED' OR next_due_at IS NULL);
CREATE INDEX org_report_schedules_due_idx ON org_report_schedules (org_id, next_due_at, id)
    WHERE state = 'ACTIVE' AND next_due_at IS NOT NULL;

-- One row per schedule, period and recipient: the key makes a second run of
-- the same period impossible. REQUESTED has a file on its way, NOTIFIED was
-- told that it is ready; SKIPPED and FAILED say why in reason_code.
CREATE TABLE org_report_schedule_runs (
    org_id UUID NOT NULL REFERENCES organizations (org_id),
    schedule_id UUID NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    recipient_membership_id UUID NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('REQUESTED', 'NOTIFIED', 'SKIPPED', 'FAILED')),
    reason_code TEXT NOT NULL DEFAULT '' CHECK (reason_code ~ '^([A-Z][A-Z0-9_]{0,63})?$'),
    export_job_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(created_at)),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(updated_at)),
    PRIMARY KEY (org_id, schedule_id, period_start, recipient_membership_id),
    CHECK (period_end >= period_start),
    CHECK (state NOT IN ('REQUESTED', 'NOTIFIED') OR export_job_id IS NOT NULL),
    CHECK ((state IN ('SKIPPED', 'FAILED')) = (reason_code <> '')),
    CONSTRAINT org_report_schedule_runs_schedule_fkey FOREIGN KEY (org_id, schedule_id)
        REFERENCES org_report_schedules (org_id, id),
    CONSTRAINT org_report_schedule_runs_recipient_fkey FOREIGN KEY (org_id, recipient_membership_id)
        REFERENCES org_memberships (org_id, id),
    CONSTRAINT org_report_schedule_runs_export_fkey FOREIGN KEY (org_id, export_job_id)
        REFERENCES org_export_jobs (org_id, id)
);
-- The files still waited for, and nothing else.
CREATE INDEX org_report_schedule_runs_waiting_idx ON org_report_schedule_runs (org_id, created_at)
    WHERE state = 'REQUESTED';
CREATE TRIGGER org_report_schedule_runs_scope BEFORE INSERT OR UPDATE ON org_report_schedule_runs
    FOR EACH ROW EXECUTE FUNCTION org_f6_scope_guard();
ALTER TABLE org_report_schedule_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_report_schedule_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY org_report_schedule_runs_scope ON org_report_schedule_runs
    USING (org_id = NULLIF(current_setting('anpfuel.org_id', true), '')::uuid)
    WITH CHECK (org_id = NULLIF(current_setting('anpfuel.org_id', true), '')::uuid);
REVOKE ALL ON org_report_schedule_runs FROM PUBLIC;
