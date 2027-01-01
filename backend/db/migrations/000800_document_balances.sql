-- One immutable total and one audited addition per existing receipt link.
-- The source row is locked before the journal is read. The previous
-- revision is checked again in the database, including for direct SQL.
CREATE TABLE org_document_balances (
 org_id uuid NOT NULL,
 document_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 1001),
 operation_id uuid NOT NULL,
 created_by uuid NOT NULL,
 request_hash text NOT NULL CHECK (request_hash ~ '^[0-9a-f]{64}$'),
 total_centavos bigint NOT NULL CHECK (total_centavos BETWEEN 0 AND 1000000000000),
 allocated_centavos bigint NOT NULL CHECK (allocated_centavos BETWEEN 0 AND total_centavos),
 line_centavos bigint NOT NULL CHECK (line_centavos BETWEEN 0 AND allocated_centavos),
 target_kind text,
 target_id uuid,
 expense_id uuid,
 reconciliation_state text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,document_id,revision),
 UNIQUE(org_id,operation_id),
 UNIQUE(org_id,document_id,target_kind,target_id),
 UNIQUE(org_id,document_id,expense_id),
 FOREIGN KEY(org_id,expense_id) REFERENCES org_expenses(org_id,id),
 FOREIGN KEY(org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY(org_id,document_id) REFERENCES org_documents(org_id,id),
 FOREIGN KEY(org_id,document_id,target_kind,target_id) REFERENCES org_document_links(org_id,document_id,target_kind,target_id),
 CHECK((revision=1 AND allocated_centavos=0 AND target_kind IS NULL AND target_id IS NULL AND expense_id IS NULL) OR
       (revision>1 AND line_centavos>0 AND target_kind IS NOT NULL AND target_kind IN('FUELING','EXPENSE') AND target_id IS NOT NULL AND expense_id IS NOT NULL)),
 CHECK(reconciliation_state=CASE WHEN allocated_centavos=0 THEN 'UNALLOCATED'
       WHEN allocated_centavos=total_centavos THEN 'RECONCILED' ELSE 'PARTIALLY_ALLOCATED' END)
);
ALTER TABLE org_document_balances ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_document_balances FORCE ROW LEVEL SECURITY;
CREATE POLICY org_document_balances_scope ON org_document_balances
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_document_balances FROM PUBLIC;

CREATE FUNCTION org_document_balance_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE prior public.org_document_balances%ROWTYPE;
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 PERFORM 1 FROM public.org_documents WHERE org_id=NEW.org_id AND id=NEW.document_id AND storage_state='STORED' FOR UPDATE;
 IF NOT FOUND OR NOT EXISTS(SELECT 1 FROM public.org_audit_events WHERE org_id=NEW.org_id AND operation_id=NEW.operation_id
    AND action='document.balance.recorded' AND target_type='document' AND target_id=NEW.document_id AND request_hash=NEW.request_hash) THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='stored document and audit event required';
 END IF;
 IF NEW.revision>1 AND NOT EXISTS(SELECT 1 FROM public.org_expenses e WHERE e.org_id=NEW.org_id AND e.id=NEW.expense_id
  AND ((NEW.target_kind='EXPENSE' AND e.origin_kind='DIRECT' AND e.id=NEW.target_id)
   OR (NEW.target_kind='FUELING' AND e.origin_kind='FUELING' AND e.fueling_id=NEW.target_id))) THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='receipt link does not resolve to this expense';
 END IF;
 SELECT * INTO prior FROM public.org_document_balances WHERE org_id=NEW.org_id AND document_id=NEW.document_id ORDER BY revision DESC LIMIT 1;
 IF NEW.revision<>COALESCE(prior.revision,0)+1 OR NEW.allocated_centavos<>COALESCE(prior.allocated_centavos,0)+NEW.line_centavos
    OR NEW.total_centavos IS DISTINCT FROM COALESCE(prior.total_centavos,NEW.total_centavos) THEN
  RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='inconsistent document balance';
 END IF;
 NEW.created_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_document_balance_check BEFORE INSERT ON org_document_balances FOR EACH ROW EXECUTE FUNCTION org_document_balance_guard();
CREATE TRIGGER org_document_balance_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_document_balances FOR EACH STATEMENT EXECUTE FUNCTION org_document_link_keep();
