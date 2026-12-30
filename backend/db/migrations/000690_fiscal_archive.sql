-- B-BR-FIS-251 and 252. One row says which stored XML a finished document
-- has. The file itself is in private storage, never here. The composite keys
-- accept only the MATCHED step of the same company, so a draft, a refusal or
-- an uncertain reply can never look like an archived document.
CREATE TABLE org_fiscal_archive (
 org_id uuid NOT NULL,
 document_id uuid NOT NULL,
 command_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 model text NOT NULL CHECK (model IN ('55','65','NFSE')),
 -- 2 is the restricted environment of both authorities. The beta has no other.
 environment smallint NOT NULL CHECK (environment=2),
 series integer NOT NULL CHECK (series BETWEEN 0 AND 99999),
 document_no bigint NOT NULL CHECK (document_no>0),
 nfe_operation_id uuid,
 dps_operation_id uuid,
 matched_revision integer NOT NULL,
 matched_stage text NOT NULL CHECK (matched_stage='MATCHED'),
 matched_checks integer NOT NULL,
 content_sha256 text NOT NULL CHECK (content_sha256 ~ '^[0-9a-f]{64}$'),
 content_bytes integer NOT NULL CHECK (content_bytes BETWEEN 1 AND 1048576),
 -- The instant the authority wrote on its receipt, and its day in the offset
 -- of that receipt. It is a fact, not the legal start of a retention term.
 received_at timestamptz NOT NULL,
 starts_on date NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id,document_id),
 UNIQUE (org_id,command_id),
 FOREIGN KEY (org_id,command_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,nfe_operation_id,matched_revision,matched_stage,matched_checks)
  REFERENCES org_fiscal_nfe_steps(org_id,operation_id,revision,stage,checks),
 FOREIGN KEY (org_id,dps_operation_id,matched_revision,matched_stage,matched_checks)
  REFERENCES org_fiscal_dps_steps(org_id,operation_id,revision,stage,checks),
 CHECK ((model='NFSE')=(dps_operation_id IS NOT NULL)),
 CHECK ((model<>'NFSE')=(nfe_operation_id IS NOT NULL)),
 CHECK (document_id=COALESCE(nfe_operation_id,dps_operation_id))
);
CREATE INDEX org_fiscal_archive_month ON org_fiscal_archive(org_id,starts_on,document_id);

-- B-BR-FIS-253. A legal hold is a history too. Each row is the next revision
-- of one document; an odd revision places the hold and an even one releases it.
CREATE TABLE org_fiscal_archive_holds (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 document_id uuid NOT NULL,
 revision integer NOT NULL CHECK (revision>0),
 action text NOT NULL,
 reason text NOT NULL CHECK (reason IN ('TAX_AUDIT','LITIGATION','INTERNAL_REVIEW')),
 actor_membership_id uuid NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id,document_id,revision),
 UNIQUE (org_id,operation_id),
 CHECK (action=CASE WHEN revision%2=1 THEN 'PLACE' ELSE 'RELEASE' END),
 FOREIGN KEY (org_id,document_id) REFERENCES org_fiscal_archive(org_id,document_id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);

ALTER TABLE org_fiscal_archive ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_archive FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_archive_read ON org_fiscal_archive FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_archive_append ON org_fiscal_archive FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
ALTER TABLE org_fiscal_archive_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_archive_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_archive_holds_read ON org_fiscal_archive_holds FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_archive_holds_append ON org_fiscal_archive_holds FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

-- The default privileges of the runtime role reach every new table. Nobody
-- changes this history, and only the restricted operator adds a document:
-- the serving login reads the register and appends holds.
REVOKE ALL ON org_fiscal_archive,org_fiscal_archive_holds FROM PUBLIC;
DO $$
DECLARE held record;
BEGIN
 FOR held IN
  SELECT DISTINCT c.oid::regclass AS target,quote_ident(r.rolname) AS holder,c.relname
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid IN ('public.org_fiscal_archive'::regclass,'public.org_fiscal_archive_holds'::regclass) AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER ON TABLE %s FROM %s',held.target,held.holder);
  IF held.relname='org_fiscal_archive' THEN
   EXECUTE pg_catalog.format('REVOKE INSERT ON TABLE %s FROM %s',held.target,held.holder);
  END IF;
 END LOOP;
 IF EXISTS (
  SELECT FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  WHERE a.grantee<>c.relowner AND (
   c.oid='public.org_fiscal_archive'::regclass AND a.privilege_type<>'SELECT'
   OR c.oid='public.org_fiscal_archive_holds'::regclass AND a.privilege_type NOT IN ('SELECT','INSERT'))
 ) THEN
  RAISE EXCEPTION 'the Fiscal archive still accepts changes';
 END IF;
END $$;
