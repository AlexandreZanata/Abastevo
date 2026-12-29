-- B-BR-FIS-244. One row per document that a subscription term paid for. The
-- term and the plan are the ones of the reservation and never move.
CREATE TABLE org_fiscal_documents (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 term_start bigint NOT NULL CHECK (term_start>0),
 term_end bigint NOT NULL,
 plan text NOT NULL CHECK (plan IN ('STARTER','BUSINESS','SCALE')),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id, operation_id),
 CHECK (term_end>term_start),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id)
);
CREATE INDEX org_fiscal_documents_term ON org_fiscal_documents(org_id, term_start);

-- B-BR-FIS-246. The redacted state of every journal attempt: no number, name,
-- amount, person or evidence. The serving login reads this and never a journal.
CREATE TABLE org_fiscal_document_states (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 revision integer NOT NULL CHECK (revision>0),
 kind text NOT NULL CHECK (kind IN ('GOODS','SERVICE')),
 state text NOT NULL CHECK (state IN ('PREPARING','SENT','REVIEW','MATCHED','REJECTED','ABANDONED')),
 recorded_at timestamptz NOT NULL,
 PRIMARY KEY (org_id, operation_id, revision),
 FOREIGN KEY (org_id, operation_id) REFERENCES org_audit_events(org_id, operation_id)
);

ALTER TABLE org_fiscal_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_documents FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_documents_read ON org_fiscal_documents FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_documents_append ON org_fiscal_documents FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
-- Same fence as the numbers (000613): no allowance moves on a restored copy.
CREATE POLICY org_fiscal_documents_permit_append ON org_fiscal_documents AS RESTRICTIVE FOR INSERT
 WITH CHECK (EXISTS (SELECT FROM public.fiscal_journal_permits p WHERE p.access_mode='PRIMARY'));
ALTER TABLE org_fiscal_document_states ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_document_states FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_document_states_read ON org_fiscal_document_states FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_document_states_append ON org_fiscal_document_states FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);

-- Inherited default grants would let the serving login write both tables. The
-- release grants give SELECT back.
REVOKE ALL ON org_fiscal_documents, org_fiscal_document_states FROM PUBLIC;
DO $$
DECLARE held record;
BEGIN
 FOR held IN
  SELECT DISTINCT c.oid::regclass AS target, r.rolname AS holder
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid IN ('public.org_fiscal_documents'::regclass,'public.org_fiscal_document_states'::regclass) AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE %s FROM %I',held.target,held.holder);
 END LOOP;
END $$;

-- The journal is the only writer of the redacted state, in the transaction of
-- its own step. A login that appends a step needs no right on the copy. A
-- stage without a public state stops the step instead of hiding it.
CREATE FUNCTION public.org_fiscal_document_state() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog AS $$
DECLARE
 known constant jsonb:='{"RESERVED":"PREPARING","SIGNING":"PREPARING","SIGNED":"PREPARING","SENDING":"SENT","CHECKING":"SENT",
  "UNCERTAIN":"SENT","REVIEW":"REVIEW","MATCHED":"MATCHED","REJECTED":"REJECTED","ABANDONED":"ABANDONED"}';
BEGIN
 IF NOT known ? NEW.stage THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='fiscal stage without a public state';
 END IF;
 IF NEW.prior_stage IS NULL OR known->>NEW.stage IS DISTINCT FROM known->>NEW.prior_stage THEN
  INSERT INTO public.org_fiscal_document_states(org_id,operation_id,revision,kind,state,recorded_at)
  VALUES(NEW.org_id,NEW.operation_id,NEW.revision,TG_ARGV[0],known->>NEW.stage,NEW.recorded_at);
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION public.org_fiscal_document_state() FROM PUBLIC;
CREATE TRIGGER org_fiscal_dps_steps_state AFTER INSERT ON org_fiscal_dps_steps
 FOR EACH ROW EXECUTE FUNCTION org_fiscal_document_state('SERVICE');
CREATE TRIGGER org_fiscal_nfe_steps_state AFTER INSERT ON org_fiscal_nfe_steps
 FOR EACH ROW EXECUTE FUNCTION org_fiscal_document_state('GOODS');
