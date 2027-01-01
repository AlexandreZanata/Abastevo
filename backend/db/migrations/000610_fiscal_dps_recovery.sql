-- B-BR-FIS-035. Restricted Sorriso DPS only. No grants to the serving role.
-- A shared namespace survives a second declaration of the same issuer.
CREATE TABLE org_fiscal_dps_series (
 org_id uuid NOT NULL,
 space_key text PRIMARY KEY CHECK (space_key ~ '^[0-9a-f]{64}$'),
 establishment_id uuid NOT NULL,
 series integer NOT NULL CHECK (series BETWEEN 1 AND 49999),
 first_no bigint NOT NULL CHECK (first_no BETWEEN 1 AND 999999999999999),
 UNIQUE (org_id, space_key),
 UNIQUE (org_id, establishment_id, series),
 FOREIGN KEY (org_id, establishment_id) REFERENCES org_establishments(org_id, id)
);

CREATE TABLE org_fiscal_dps_jobs (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 draft_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 space_key text NOT NULL,
 dps_no bigint NOT NULL CHECK (dps_no BETWEEN 1 AND 999999999999999),
 source_box bytea NOT NULL CHECK (octet_length(source_box) BETWEEN 34 AND 1048609),
 PRIMARY KEY (org_id, operation_id),
 UNIQUE (org_id, draft_id),
 UNIQUE (space_key, dps_no),
 FOREIGN KEY (org_id, space_key) REFERENCES org_fiscal_dps_series(org_id, space_key),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id),
 FOREIGN KEY (org_id, draft_id) REFERENCES org_fiscal_drafts(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id)
);

-- A unique successor fences stale workers without holding a lock over I/O.
CREATE TABLE org_fiscal_dps_steps (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 revision integer NOT NULL CHECK (revision > 0),
 actor_membership_id uuid NOT NULL,
 stage text NOT NULL,
 checks integer NOT NULL CHECK (checks BETWEEN 0 AND 3),
 prior_revision integer,
 prior_stage text,
 prior_checks integer,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 evidence_box bytea,
 PRIMARY KEY (org_id, operation_id, revision),
 UNIQUE (org_id, operation_id, revision, stage, checks),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_fiscal_dps_jobs(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id),
 FOREIGN KEY (org_id, operation_id, prior_revision, prior_stage, prior_checks)
    REFERENCES org_fiscal_dps_steps(org_id, operation_id, revision, stage, checks),
 CHECK ((evidence_box IS NOT NULL) = (stage IN ('SIGNED','MATCHED','REJECTED'))),
 CHECK (octet_length(evidence_box) BETWEEN 34 AND 1048609),
 CHECK (
    (revision=1 AND stage='RESERVED' AND checks=0 AND prior_revision IS NULL
     AND prior_stage IS NULL AND prior_checks IS NULL)
 OR (revision>1 AND prior_revision IS NOT NULL AND prior_revision=revision-1
     AND prior_stage IS NOT NULL AND prior_checks IS NOT NULL
     AND checks=prior_checks + CASE WHEN stage='CHECKING' THEN 1 ELSE 0 END
     AND (
       (prior_stage IN ('RESERVED','SIGNING') AND stage='SIGNING')
       OR (prior_stage='SIGNING' AND stage='SIGNED')
       OR (prior_stage='SIGNED' AND stage='SENDING')
       OR (prior_stage IN ('SENDING','CHECKING') AND stage IN ('MATCHED','UNCERTAIN'))
       OR (prior_stage='SENDING' AND stage='REJECTED')
       OR (prior_stage IN ('SENDING','CHECKING','UNCERTAIN') AND stage='CHECKING')
       OR (prior_stage IN ('CHECKING','UNCERTAIN') AND stage='REVIEW' AND checks=3)
     ))
 )
);
CREATE UNIQUE INDEX org_fiscal_dps_one_send ON org_fiscal_dps_steps(org_id,operation_id)
 WHERE stage='SENDING';
CREATE UNIQUE INDEX org_fiscal_dps_signed ON org_fiscal_dps_steps(org_id,operation_id)
 WHERE stage='SIGNED';

ALTER TABLE org_fiscal_dps_series ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_dps_series FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_dps_series_read ON org_fiscal_dps_series FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_dps_series_append ON org_fiscal_dps_series FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_dps_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_dps_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_dps_jobs_read ON org_fiscal_dps_jobs FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_dps_jobs_append ON org_fiscal_dps_jobs FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_dps_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_dps_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_dps_steps_read ON org_fiscal_dps_steps FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_dps_steps_append ON org_fiscal_dps_steps FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_dps_series,org_fiscal_dps_jobs,org_fiscal_dps_steps FROM PUBLIC;
