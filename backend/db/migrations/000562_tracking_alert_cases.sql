-- A coordinate-free alert remains immutable. Its first decision takes it
-- from virtual revision one (open) to revision two. The primary key is the
-- compare-and-set gate for competing claims.
CREATE TABLE org_tracking_alert_cases (
    org_id uuid NOT NULL,
    alert_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision>=2),
    operation_id uuid NOT NULL,
    actor_membership_id uuid NOT NULL,
    owner_membership_id uuid NOT NULL,
    action text NOT NULL CHECK(action IN ('CLAIM','SET_DUE','ESCALATE','RESOLVE','REOPEN')),
    status text NOT NULL CHECK(status IN ('ASSIGNED','ESCALATED','RESOLVED')),
    note text NOT NULL CHECK (char_length(note)<=280 AND note=btrim(note) AND note !~ '[[:cntrl:]]' AND (note<>'' OR action='CLAIM')),
    due_at timestamptz NOT NULL CHECK (isfinite(due_at)),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(recorded_at)),
    PRIMARY KEY(org_id,alert_id,revision),
    UNIQUE(org_id,operation_id),
    FOREIGN KEY(org_id,alert_id) REFERENCES org_tracking_alerts(org_id,id),
    FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
    FOREIGN KEY(org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
    FOREIGN KEY(org_id,owner_membership_id) REFERENCES org_memberships(org_id,id),
    CHECK((status='RESOLVED')=(action='RESOLVE') AND (status='ESCALATED')=(action='ESCALATE')),
    CHECK(action='ESCALATE' OR owner_membership_id=actor_membership_id)
);
ALTER TABLE org_tracking_alert_cases ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_tracking_alert_cases FORCE ROW LEVEL SECURITY;
CREATE POLICY org_tracking_alert_cases_scope ON org_tracking_alert_cases
    USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
    WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE TRIGGER org_tracking_alert_cases_keep_history BEFORE UPDATE OR DELETE OR TRUNCATE ON org_tracking_alert_cases
    FOR EACH STATEMENT EXECUTE FUNCTION org_tracking_keep_history();
REVOKE ALL ON org_tracking_alert_cases FROM PUBLIC;
