-- B-BR-FIS-120..125. Exits for the two private journals. No serving grants,
-- no new table and no rewrite of stored evidence. The restrictive permit
-- policies of 000613 stay as they are: they already refuse ABANDONED and
-- REVIEW to CHECKING under a recovery permit.
ALTER TABLE org_fiscal_dps_steps ADD COLUMN command_id uuid;
ALTER TABLE org_fiscal_nfe_steps ADD COLUMN command_id uuid;

ALTER TABLE org_fiscal_dps_steps
 DROP CONSTRAINT org_fiscal_dps_steps_checks_check,
 DROP CONSTRAINT org_fiscal_dps_steps_check,
 DROP CONSTRAINT org_fiscal_dps_steps_check1,
 ADD CONSTRAINT org_fiscal_dps_steps_checks CHECK (checks BETWEEN 0 AND 6),
 ADD CONSTRAINT org_fiscal_dps_steps_evidence CHECK (
  stage='UNCERTAIN' OR (evidence_box IS NOT NULL) = (stage IN ('SIGNED','MATCHED','REJECTED'))),
 ADD CONSTRAINT org_fiscal_dps_steps_command CHECK (
  (command_id IS NOT NULL) = (stage='ABANDONED' OR (stage='CHECKING' AND prior_stage IS NOT DISTINCT FROM 'REVIEW'))),
 ADD CONSTRAINT org_fiscal_dps_steps_one_command UNIQUE (org_id, command_id),
 ADD CONSTRAINT org_fiscal_dps_steps_audited FOREIGN KEY (org_id, command_id)
  REFERENCES org_audit_events(org_id, operation_id),
 -- One linear history: SENDING has no way back to a stage that can be abandoned.
 ADD CONSTRAINT org_fiscal_dps_steps_transition CHECK (
    (revision=1 AND stage='RESERVED' AND checks=0 AND prior_revision IS NULL
     AND prior_stage IS NULL AND prior_checks IS NULL)
 OR (revision>1 AND prior_revision IS NOT NULL AND prior_revision=revision-1
     AND prior_stage IS NOT NULL AND prior_checks IS NOT NULL
     AND checks=prior_checks + CASE WHEN stage='CHECKING' THEN 1 ELSE 0 END
     AND (
       (prior_stage IN ('RESERVED','SIGNING') AND stage='SIGNING')
       OR (prior_stage='SIGNING' AND stage='SIGNED')
       OR (prior_stage='SIGNED' AND stage='SENDING')
       OR (prior_stage IN ('RESERVED','SIGNING','SIGNED') AND stage='ABANDONED' AND checks=0)
       OR (prior_stage IN ('SENDING','CHECKING') AND stage IN ('MATCHED','UNCERTAIN'))
       OR (prior_stage='SENDING' AND stage='REJECTED')
       OR (prior_stage IN ('SENDING','CHECKING','UNCERTAIN') AND stage='CHECKING' AND checks<=3)
       OR (prior_stage='REVIEW' AND stage='CHECKING' AND checks BETWEEN 4 AND 6)
       OR (prior_stage IN ('CHECKING','UNCERTAIN') AND stage='REVIEW' AND checks>=3)
     ))
 );

ALTER TABLE org_fiscal_nfe_steps
 DROP CONSTRAINT org_fiscal_nfe_steps_checks_check,
 DROP CONSTRAINT org_fiscal_nfe_steps_check,
 DROP CONSTRAINT org_fiscal_nfe_steps_check1,
 ADD CONSTRAINT org_fiscal_nfe_steps_checks CHECK (checks BETWEEN 0 AND 6),
 ADD CONSTRAINT org_fiscal_nfe_steps_evidence CHECK (
  stage='UNCERTAIN' OR (evidence_box IS NOT NULL) = (stage IN ('SIGNED','MATCHED','REJECTED'))),
 ADD CONSTRAINT org_fiscal_nfe_steps_command CHECK (
  (command_id IS NOT NULL) = (stage='ABANDONED' OR (stage='CHECKING' AND prior_stage IS NOT DISTINCT FROM 'REVIEW'))),
 ADD CONSTRAINT org_fiscal_nfe_steps_one_command UNIQUE (org_id, command_id),
 ADD CONSTRAINT org_fiscal_nfe_steps_audited FOREIGN KEY (org_id, command_id)
  REFERENCES org_audit_events(org_id, operation_id),
 ADD CONSTRAINT org_fiscal_nfe_steps_transition CHECK (
    (revision=1 AND stage='RESERVED' AND checks=0 AND prior_revision IS NULL
     AND prior_stage IS NULL AND prior_checks IS NULL)
 OR (revision>1 AND prior_revision IS NOT NULL AND prior_revision=revision-1
     AND prior_stage IS NOT NULL AND prior_checks IS NOT NULL
     AND checks=prior_checks + CASE WHEN stage='CHECKING' THEN 1 ELSE 0 END
     AND (
       (prior_stage IN ('RESERVED','SIGNING') AND stage='SIGNING')
       OR (prior_stage='SIGNING' AND stage='SIGNED')
       OR (prior_stage='SIGNED' AND stage='SENDING')
       OR (prior_stage IN ('RESERVED','SIGNING','SIGNED') AND stage='ABANDONED' AND checks=0)
       OR (prior_stage IN ('SENDING','CHECKING') AND stage IN ('MATCHED','UNCERTAIN'))
       OR (prior_stage='SENDING' AND stage='REJECTED')
       OR (prior_stage IN ('SENDING','CHECKING','UNCERTAIN') AND stage='CHECKING' AND checks<=3)
       OR (prior_stage='REVIEW' AND stage='CHECKING' AND checks BETWEEN 4 AND 6)
       OR (prior_stage IN ('CHECKING','UNCERTAIN') AND stage='REVIEW' AND checks>=3)
     ))
 );

-- B-BR-FIS-123. At most two attempts per draft. The second one references
-- the exact REJECTED step of the other attempt for the same draft.
ALTER TABLE org_fiscal_dps_jobs
 ADD COLUMN attempt integer NOT NULL DEFAULT 1,
 ADD COLUMN prior_operation_id uuid,
 ADD COLUMN prior_revision integer,
 ADD COLUMN prior_stage text,
 ADD COLUMN prior_checks integer,
 DROP CONSTRAINT org_fiscal_dps_jobs_org_id_draft_id_key,
 ADD CONSTRAINT org_fiscal_dps_jobs_attempt UNIQUE (org_id, draft_id, attempt),
 ADD CONSTRAINT org_fiscal_dps_jobs_draft_operation UNIQUE (org_id, draft_id, operation_id),
 ADD CONSTRAINT org_fiscal_dps_jobs_successor CHECK (
  (attempt=1 AND prior_operation_id IS NULL AND prior_revision IS NULL AND prior_stage IS NULL AND prior_checks IS NULL)
  OR (attempt=2 AND prior_operation_id IS NOT NULL AND prior_operation_id<>operation_id AND prior_revision IS NOT NULL
      AND prior_stage IS NOT NULL AND prior_stage='REJECTED' AND prior_checks IS NOT NULL)),
 ADD CONSTRAINT org_fiscal_dps_jobs_same_draft FOREIGN KEY (org_id, draft_id, prior_operation_id)
  REFERENCES org_fiscal_dps_jobs(org_id, draft_id, operation_id),
 ADD CONSTRAINT org_fiscal_dps_jobs_rejected FOREIGN KEY (org_id, prior_operation_id, prior_revision, prior_stage, prior_checks)
  REFERENCES org_fiscal_dps_steps(org_id, operation_id, revision, stage, checks);

ALTER TABLE org_fiscal_nfe_jobs
 ADD COLUMN attempt integer NOT NULL DEFAULT 1,
 ADD COLUMN prior_operation_id uuid,
 ADD COLUMN prior_revision integer,
 ADD COLUMN prior_stage text,
 ADD COLUMN prior_checks integer,
 DROP CONSTRAINT org_fiscal_nfe_jobs_org_id_draft_id_key,
 ADD CONSTRAINT org_fiscal_nfe_jobs_attempt UNIQUE (org_id, draft_id, attempt),
 ADD CONSTRAINT org_fiscal_nfe_jobs_draft_operation UNIQUE (org_id, draft_id, operation_id),
 ADD CONSTRAINT org_fiscal_nfe_jobs_successor CHECK (
  (attempt=1 AND prior_operation_id IS NULL AND prior_revision IS NULL AND prior_stage IS NULL AND prior_checks IS NULL)
  OR (attempt=2 AND prior_operation_id IS NOT NULL AND prior_operation_id<>operation_id AND prior_revision IS NOT NULL
      AND prior_stage IS NOT NULL AND prior_stage='REJECTED' AND prior_checks IS NOT NULL)),
 ADD CONSTRAINT org_fiscal_nfe_jobs_same_draft FOREIGN KEY (org_id, draft_id, prior_operation_id)
  REFERENCES org_fiscal_nfe_jobs(org_id, draft_id, operation_id),
 ADD CONSTRAINT org_fiscal_nfe_jobs_rejected FOREIGN KEY (org_id, prior_operation_id, prior_revision, prior_stage, prior_checks)
  REFERENCES org_fiscal_nfe_steps(org_id, operation_id, revision, stage, checks);
