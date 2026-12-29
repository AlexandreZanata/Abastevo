-- B-BR-FIS-039. Restricted Sorriso NF-e 55 only. No serving grants.
-- Lots share an issuer namespace across series. The issuer hash binds
-- environment, UF, full establishment CNPJ and model across organizations.
CREATE TABLE org_fiscal_nfe_issuers (
 org_id uuid NOT NULL,
 issuer_key text PRIMARY KEY CHECK (issuer_key ~ '^[0-9a-f]{64}$'),
 establishment_id uuid NOT NULL,
 first_lot bigint NOT NULL CHECK (first_lot BETWEEN 1 AND 999999999999999),
 UNIQUE (org_id, issuer_key),
 UNIQUE (org_id, establishment_id),
 FOREIGN KEY (org_id, establishment_id) REFERENCES org_establishments(org_id, id)
);

CREATE TABLE org_fiscal_nfe_series (
 org_id uuid NOT NULL,
 issuer_key text NOT NULL,
 series integer NOT NULL CHECK (series BETWEEN 1 AND 889),
 first_no bigint NOT NULL CHECK (first_no BETWEEN 1 AND 999999999),
 PRIMARY KEY (issuer_key, series),
 UNIQUE (org_id, issuer_key, series),
 FOREIGN KEY (org_id, issuer_key) REFERENCES org_fiscal_nfe_issuers(org_id, issuer_key)
);

CREATE TABLE org_fiscal_nfe_jobs (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 draft_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 issuer_key text NOT NULL,
 series integer NOT NULL,
 nfe_no bigint NOT NULL CHECK (nfe_no BETWEEN 1 AND 999999999),
 lot_no bigint NOT NULL CHECK (lot_no BETWEEN 1 AND 999999999999999),
 source_box bytea NOT NULL CHECK (octet_length(source_box) BETWEEN 34 AND 1048609),
 PRIMARY KEY (org_id, operation_id),
 UNIQUE (org_id, draft_id),
 UNIQUE (issuer_key, series, nfe_no),
 UNIQUE (issuer_key, lot_no),
 FOREIGN KEY (org_id, issuer_key, series) REFERENCES org_fiscal_nfe_series(org_id, issuer_key, series),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id),
 FOREIGN KEY (org_id, draft_id) REFERENCES org_fiscal_drafts(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id)
);

-- A unique successor fences stale workers without holding a lock over I/O.
CREATE TABLE org_fiscal_nfe_steps (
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
 FOREIGN KEY (org_id, operation_id) REFERENCES org_fiscal_nfe_jobs(org_id, operation_id),
 FOREIGN KEY (org_id, actor_membership_id) REFERENCES org_memberships(org_id, id),
 FOREIGN KEY (org_id, operation_id, prior_revision, prior_stage, prior_checks)
    REFERENCES org_fiscal_nfe_steps(org_id, operation_id, revision, stage, checks),
 CHECK ((evidence_box IS NOT NULL) = (stage IN ('SIGNED','MATCHED'))),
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
       OR (prior_stage IN ('SENDING','CHECKING','UNCERTAIN') AND stage='CHECKING')
       OR (prior_stage IN ('CHECKING','UNCERTAIN') AND stage='REVIEW' AND checks=3)
     ))
 )
);
CREATE UNIQUE INDEX org_fiscal_nfe_one_send ON org_fiscal_nfe_steps(org_id,operation_id)
 WHERE stage='SENDING';
CREATE UNIQUE INDEX org_fiscal_nfe_signed ON org_fiscal_nfe_steps(org_id,operation_id)
 WHERE stage='SIGNED';

ALTER TABLE org_fiscal_nfe_issuers ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_nfe_issuers FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_nfe_issuers_read ON org_fiscal_nfe_issuers FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_nfe_issuers_append ON org_fiscal_nfe_issuers FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_nfe_series ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_nfe_series FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_nfe_series_read ON org_fiscal_nfe_series FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_nfe_series_append ON org_fiscal_nfe_series FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_nfe_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_nfe_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_nfe_jobs_read ON org_fiscal_nfe_jobs FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_nfe_jobs_append ON org_fiscal_nfe_jobs FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_nfe_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_nfe_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_nfe_steps_read ON org_fiscal_nfe_steps FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_nfe_steps_append ON org_fiscal_nfe_steps FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_nfe_issuers,org_fiscal_nfe_series,org_fiscal_nfe_jobs,org_fiscal_nfe_steps FROM PUBLIC;

-- A prior runtime-role installation can grant DML on each new public
-- table through the migration owner's default ACL. Remove direct grants
-- before commit without changing defaults, roles or existing relations.
DO $$
DECLARE
 journal oid[] := ARRAY['public.org_fiscal_nfe_issuers'::regclass::oid,
                         'public.org_fiscal_nfe_series'::regclass::oid,
                         'public.org_fiscal_nfe_jobs'::regclass::oid,
                         'public.org_fiscal_nfe_steps'::regclass::oid];
 grant_row record;
BEGIN
 FOR grant_row IN
   SELECT DISTINCT c.relname, r.rolname
   FROM pg_catalog.pg_class c
   CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
   JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
   WHERE c.oid=ANY(journal) AND a.grantee<>c.relowner
 LOOP
   EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.%I FROM %I',grant_row.relname,grant_row.rolname);
 END LOOP;
 IF EXISTS (
   SELECT FROM pg_catalog.pg_class c
   CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
   WHERE c.oid=ANY(journal) AND a.grantee<>c.relowner
 ) THEN
   RAISE EXCEPTION 'unexpected grant on a restricted NF-e journal relation';
 END IF;
END $$;
