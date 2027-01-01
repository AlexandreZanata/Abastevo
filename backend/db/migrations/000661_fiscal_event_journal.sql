-- B-BR-FIS-215 to 222. Private journal of cancellation (110111), correction
-- letter (110110) and cancellation by substitution (110112) for the synthetic
-- NF-e 55 and NFC-e 65 records. No serving grant and no permit row.
ALTER TABLE public.fiscal_journal_permits
 DROP CONSTRAINT fiscal_journal_permits_family_check,
 ADD CONSTRAINT fiscal_journal_permits_family_check CHECK (family IN ('NFE','DPS','EVENT'));

-- An event names the exact issuer key and model of its document.
ALTER TABLE org_fiscal_nfe_issuers
 ADD CONSTRAINT org_fiscal_nfe_issuers_key_model UNIQUE (org_id, issuer_key, model);
ALTER TABLE org_fiscal_nfe_jobs
 ADD CONSTRAINT org_fiscal_nfe_jobs_issuer UNIQUE (org_id, operation_id, issuer_key);

-- Cancellation and substitution share one slot, so a document has a single
-- history of ends. Each letter sequence is another history.
CREATE TABLE org_fiscal_event_jobs (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 document_operation_id uuid NOT NULL,
 document_revision integer NOT NULL,
 document_stage text NOT NULL CHECK (document_stage='MATCHED'),
 document_checks integer NOT NULL,
 issuer_key text NOT NULL,
 model text NOT NULL,
 kind text NOT NULL,
 slot text NOT NULL GENERATED ALWAYS AS (CASE WHEN kind='110110' THEN 'LETTER' ELSE 'END' END) STORED,
 sequence integer NOT NULL,
 attempt integer NOT NULL CHECK (attempt BETWEEN 1 AND 5),
 lot_no bigint NOT NULL CHECK (lot_no BETWEEN 1 AND 999999999999999),
 prior_operation_id uuid,
 prior_sequence integer,
 prior_attempt integer,
 prior_revision integer,
 prior_stage text,
 prior_checks integer,
 source_box bytea NOT NULL CHECK (octet_length(source_box) BETWEEN 34 AND 1048609),
 PRIMARY KEY (org_id, operation_id),
 UNIQUE (org_id, document_operation_id, slot, sequence, attempt),
 UNIQUE (org_id, document_operation_id, slot, sequence, attempt, operation_id),
 UNIQUE (org_id, prior_operation_id),
 UNIQUE (issuer_key, lot_no),
 CONSTRAINT org_fiscal_event_jobs_kind CHECK (
  (kind='110110' AND model='55' AND sequence BETWEEN 1 AND 20)
  OR (kind='110111' AND model IN ('55','65') AND sequence=1)
  OR (kind='110112' AND model='65' AND sequence=1)),
 -- The first event has no predecessor. A new attempt follows the refused or
 -- abandoned one. A new letter follows the registered letter before it.
 CONSTRAINT org_fiscal_event_jobs_chain CHECK (
  (sequence=1 AND attempt=1 AND prior_operation_id IS NULL AND prior_sequence IS NULL AND prior_attempt IS NULL
   AND prior_revision IS NULL AND prior_stage IS NULL AND prior_checks IS NULL)
  OR (prior_operation_id IS NOT NULL AND prior_sequence IS NOT NULL AND prior_attempt IS NOT NULL
   AND prior_revision IS NOT NULL AND prior_stage IS NOT NULL AND prior_checks IS NOT NULL
   AND ((attempt>1 AND prior_sequence=sequence AND prior_attempt=attempt-1 AND prior_stage IN ('REJECTED','ABANDONED'))
     OR (attempt=1 AND sequence>1 AND prior_sequence=sequence-1 AND prior_stage='MATCHED')))),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id),
 FOREIGN KEY (org_id, document_operation_id, document_revision, document_stage, document_checks)
  REFERENCES org_fiscal_nfe_steps(org_id, operation_id, revision, stage, checks),
 FOREIGN KEY (org_id, document_operation_id, issuer_key)
  REFERENCES org_fiscal_nfe_jobs(org_id, operation_id, issuer_key),
 FOREIGN KEY (org_id, issuer_key, model) REFERENCES org_fiscal_nfe_issuers(org_id, issuer_key, model),
 CONSTRAINT org_fiscal_event_jobs_same_chain
  FOREIGN KEY (org_id, document_operation_id, slot, prior_sequence, prior_attempt, prior_operation_id)
  REFERENCES org_fiscal_event_jobs(org_id, document_operation_id, slot, sequence, attempt, operation_id)
);

-- The same stages and limits as the invoice journal after migration 625.
CREATE TABLE org_fiscal_event_steps (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 revision integer NOT NULL CHECK (revision > 0),
 actor_membership_id uuid NOT NULL,
 stage text NOT NULL,
 checks integer NOT NULL CHECK (checks BETWEEN 0 AND 6),
 prior_revision integer,
 prior_stage text,
 prior_checks integer,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 evidence_box bytea CHECK (octet_length(evidence_box) BETWEEN 34 AND 1048609),
 command_id uuid,
 PRIMARY KEY (org_id, operation_id, revision),
 UNIQUE (org_id, operation_id, revision, stage, checks),
 UNIQUE (org_id, command_id),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_fiscal_event_jobs(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id),
 FOREIGN KEY (org_id, command_id) REFERENCES org_audit_events(org_id, operation_id),
 FOREIGN KEY (org_id, operation_id, prior_revision, prior_stage, prior_checks)
  REFERENCES org_fiscal_event_steps(org_id, operation_id, revision, stage, checks),
 CONSTRAINT org_fiscal_event_steps_evidence CHECK (
  stage='UNCERTAIN' OR (evidence_box IS NOT NULL) = (stage IN ('SIGNED','MATCHED','REJECTED'))),
 CONSTRAINT org_fiscal_event_steps_command CHECK (
  (command_id IS NOT NULL) = (stage='ABANDONED' OR (stage='CHECKING' AND prior_stage IS NOT DISTINCT FROM 'REVIEW'))),
 CONSTRAINT org_fiscal_event_steps_transition CHECK (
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
 )
);
CREATE UNIQUE INDEX org_fiscal_event_one_send ON org_fiscal_event_steps(org_id,operation_id) WHERE stage='SENDING';
CREATE UNIQUE INDEX org_fiscal_event_signed ON org_fiscal_event_steps(org_id,operation_id) WHERE stage='SIGNED';
ALTER TABLE org_fiscal_event_jobs ADD CONSTRAINT org_fiscal_event_jobs_prior_step
 FOREIGN KEY (org_id, prior_operation_id, prior_revision, prior_stage, prior_checks)
 REFERENCES org_fiscal_event_steps(org_id, operation_id, revision, stage, checks);

-- B-BR-FIS-221. A reference between two facts that already exist. It moves no
-- stock and no money.
CREATE TABLE org_fiscal_event_returns (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 event_operation_id uuid NOT NULL,
 event_revision integer NOT NULL,
 event_stage text NOT NULL CHECK (event_stage='MATCHED'),
 event_checks integer NOT NULL,
 entry_id uuid NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id, operation_id),
 UNIQUE (org_id, event_operation_id),
 UNIQUE (org_id, entry_id),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id),
 FOREIGN KEY (org_id, event_operation_id, event_revision, event_stage, event_checks)
  REFERENCES org_fiscal_event_steps(org_id, operation_id, revision, stage, checks),
 FOREIGN KEY (org_id, entry_id) REFERENCES org_fiscal_entries(org_id, operation_id)
);

DO $$
DECLARE
 name text;
BEGIN
 FOREACH name IN ARRAY ARRAY['org_fiscal_event_jobs','org_fiscal_event_steps','org_fiscal_event_returns'] LOOP
  EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY',name);
  EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY',name);
  EXECUTE format('CREATE POLICY %I ON public.%I FOR SELECT USING (org_id=NULLIF(current_setting(''anpfuel.org_id'',true),'''')::uuid)',name||'_read',name);
  EXECUTE format('CREATE POLICY %I ON public.%I FOR INSERT WITH CHECK (org_id=NULLIF(current_setting(''anpfuel.org_id'',true),'''')::uuid)',name||'_append',name);
 END LOOP;
END $$;

-- The restore fence of migration 613 for the family EVENT. A recovery login
-- sees one event and can only record what a lookup observed.
CREATE POLICY org_fiscal_event_jobs_permit_read ON public.org_fiscal_event_jobs AS RESTRICTIVE FOR SELECT
 USING (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND (p.access_mode='PRIMARY'
  OR (p.org_id=org_fiscal_event_jobs.org_id AND p.operation_id=org_fiscal_event_jobs.operation_id))));
CREATE POLICY org_fiscal_event_jobs_permit_append ON public.org_fiscal_event_jobs AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND p.access_mode='PRIMARY'));
CREATE POLICY org_fiscal_event_returns_permit_read ON public.org_fiscal_event_returns AS RESTRICTIVE FOR SELECT
 USING (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND (p.access_mode='PRIMARY'
  OR (p.org_id=org_fiscal_event_returns.org_id AND p.operation_id=org_fiscal_event_returns.event_operation_id))));
CREATE POLICY org_fiscal_event_returns_permit_append ON public.org_fiscal_event_returns AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND p.access_mode='PRIMARY'));
CREATE POLICY org_fiscal_event_steps_permit_read ON public.org_fiscal_event_steps AS RESTRICTIVE FOR SELECT
 USING (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND (p.access_mode='PRIMARY'
  OR (p.org_id=org_fiscal_event_steps.org_id AND p.operation_id=org_fiscal_event_steps.operation_id))));
CREATE POLICY org_fiscal_event_steps_permit_append ON public.org_fiscal_event_steps AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.family='EVENT' AND (p.access_mode='PRIMARY'
  OR (p.access_mode='RECOVERY' AND p.org_id=org_fiscal_event_steps.org_id AND p.operation_id=org_fiscal_event_steps.operation_id
   AND p.member_id=org_fiscal_event_steps.actor_membership_id
   AND ((stage='CHECKING' AND prior_stage IN ('SENDING','CHECKING','UNCERTAIN'))
     OR (stage IN ('MATCHED','UNCERTAIN') AND prior_stage='CHECKING')
     OR (stage='REVIEW' AND prior_stage IN ('CHECKING','UNCERTAIN') AND checks=3))))));

REVOKE ALL ON org_fiscal_event_jobs,org_fiscal_event_steps,org_fiscal_event_returns FROM PUBLIC;
-- Default privileges of the migration owner may have granted DML. Strip them
-- before commit, as migration 612 does.
DO $$
DECLARE
 journal constant oid[] := ARRAY['public.org_fiscal_event_jobs'::regclass::oid,
  'public.org_fiscal_event_steps'::regclass::oid,'public.org_fiscal_event_returns'::regclass::oid];
 grant_row record;
BEGIN
 FOR grant_row IN
  SELECT DISTINCT c.relname, r.rolname FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid=ANY(journal) AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.%I FROM %I',grant_row.relname,grant_row.rolname);
 END LOOP;
 IF EXISTS (SELECT FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  WHERE c.oid=ANY(journal) AND a.grantee<>c.relowner) THEN
  RAISE EXCEPTION 'unexpected grant on a restricted fiscal event relation';
 END IF;
END $$;
