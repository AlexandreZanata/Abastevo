-- B-BR-FIS-020..022. A bounded immutable schedule is one atomic version.
-- Empty arrays clear a plan. No nullable elements, holes or partial writes.
CREATE FUNCTION org_fiscal_valid_terms(face bigint, days date[], amounts bigint[], running bigint[])
RETURNS boolean LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE
SET search_path = pg_catalog AS $$
DECLARE
    n integer := cardinality(days);
    total bigint := 0;
BEGIN
    IF n > 60 OR cardinality(amounts) <> n OR cardinality(running) <> n THEN
        RETURN false;
    END IF;
    IF n = 0 THEN
        RETURN true;
    END IF;
    IF array_ndims(days) <> 1 OR array_ndims(amounts) <> 1 OR array_ndims(running) <> 1
        OR array_lower(days,1) <> 1 OR array_lower(amounts,1) <> 1 OR array_lower(running,1) <> 1 THEN
        RETURN false;
    END IF;
    FOR i IN 1..n LOOP
        IF days[i] IS NULL OR days[i] NOT BETWEEN DATE '2000-01-01' AND DATE '2099-12-31'
            OR (i > 1 AND days[i] <= days[i-1])
            OR amounts[i] IS NULL OR amounts[i] NOT BETWEEN 1 AND face-total THEN
            RETURN false;
        END IF;
        total := total + amounts[i];
        IF running[i] IS DISTINCT FROM total THEN
            RETURN false;
        END IF;
    END LOOP;
    RETURN total = face;
END $$;

CREATE TABLE org_fiscal_schedules (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 entry_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 source_revision bigint NOT NULL CHECK (source_revision BETWEEN 1 AND 9007199254740991),
 schedule_revision bigint NOT NULL CHECK (schedule_revision BETWEEN 1 AND 9007199254740991),
 face_centavos bigint NOT NULL CHECK (face_centavos BETWEEN 1 AND 1000000000000),
 due_dates date[] NOT NULL,
 amounts bigint[] NOT NULL,
 cumulative bigint[] NOT NULL,
 recorded_at timestamptz NOT NULL,
 reporting_day date NOT NULL,
 reporting_zone text NOT NULL CHECK (length(reporting_zone) BETWEEN 1 AND 80),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,entry_id,schedule_revision),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,entry_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 CHECK (reporting_day = (recorded_at AT TIME ZONE reporting_zone)::date),
 CHECK (org_fiscal_valid_terms(face_centavos,due_dates,amounts,cumulative))
);
CREATE INDEX org_fiscal_schedule_recent ON org_fiscal_schedules(org_id,recorded_at DESC);
CREATE UNIQUE INDEX org_fiscal_schedule_version ON org_fiscal_schedules(org_id,entry_id,recorded_at DESC);
ALTER TABLE org_fiscal_schedules ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_schedules FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_schedules_scope ON org_fiscal_schedules
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_schedules FROM PUBLIC;

ALTER TABLE org_fiscal_requests
 DROP CONSTRAINT org_fiscal_requests_action_check,
 DROP CONSTRAINT org_fiscal_requests_check,
 ADD CONSTRAINT org_fiscal_requests_action_check CHECK (action IN
   ('report/read','overview/read','entries/post','drafts/create','cash/read','cash/history','cash/record',
    'cash/terms','cash/agenda','cash/schedule')),
 ADD CONSTRAINT org_fiscal_requests_write_check CHECK
   ((operation_id IS NOT NULL)=(action IN ('entries/post','drafts/create','cash/record','cash/schedule')));

-- Existing cash grants retain their original authority. Reading balances by
-- due date or replacing a schedule requires a separately requested scope.
ALTER TABLE org_fiscal_clients DROP CONSTRAINT org_fiscal_clients_scopes_check,
 ADD CONSTRAINT org_fiscal_clients_scopes_check CHECK (
  cardinality(scopes) BETWEEN 1 AND 6 AND array_ndims(scopes)=1
  AND array_position(scopes,NULL) IS NULL
  AND scopes <@ ARRAY['ledger.read','ledger.write','cash.read','cash.write','schedule.read','schedule.write']);
