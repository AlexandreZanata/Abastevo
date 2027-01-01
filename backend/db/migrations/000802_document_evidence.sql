-- BR-FIND-003 (FT-001 / FT-005): immutable document evidence extracted or
-- confirmed for a stored receipt (44-digit fiscal access key, document total
-- in centavos, and issuer mismatch flag). Kept in a dedicated forced-RLS table
-- so org_documents itself remains unchanged for existing snapshot tests.
CREATE TABLE org_document_evidence(
 org_id UUID NOT NULL REFERENCES organizations(org_id),
 document_id UUID NOT NULL,
 fiscal_access_key TEXT CHECK(fiscal_access_key IS NULL OR fiscal_access_key~'^[0-9]{44}$'),
 document_total_centavos BIGINT CHECK(document_total_centavos IS NULL OR document_total_centavos BETWEEN 0 AND 1000000000000),
 issuer_mismatch BOOLEAN NOT NULL DEFAULT false,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() CHECK(isfinite(recorded_at)),
 PRIMARY KEY(org_id,document_id),
 FOREIGN KEY(org_id,document_id) REFERENCES org_documents(org_id,id),
 CHECK(fiscal_access_key IS NOT NULL OR document_total_centavos IS NOT NULL OR issuer_mismatch)
);
CREATE INDEX org_document_evidence_fiscal_key ON org_document_evidence(org_id,fiscal_access_key)
 WHERE fiscal_access_key IS NOT NULL;
ALTER TABLE org_document_evidence ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_document_evidence FORCE ROW LEVEL SECURITY;
CREATE POLICY org_document_evidence_scope ON org_document_evidence
 USING(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK(org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_document_evidence FROM PUBLIC;

CREATE FUNCTION org_document_evidence_guard() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.org_id IS DISTINCT FROM NULLIF(current_setting('anpfuel.org_id',true),'')::uuid THEN
  RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='organization scope denied';
 END IF;
 PERFORM 1 FROM public.org_documents d
 WHERE d.org_id=NEW.org_id AND d.id=NEW.document_id AND d.storage_state='STORED';
 IF NOT FOUND THEN
  RAISE EXCEPTION USING ERRCODE='23503',MESSAGE='stored document required';
 END IF;
 NEW.recorded_at=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER org_document_evidence_check BEFORE INSERT ON org_document_evidence
 FOR EACH ROW EXECUTE FUNCTION org_document_evidence_guard();
CREATE TRIGGER org_document_evidence_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_document_evidence
 FOR EACH STATEMENT EXECUTE FUNCTION org_document_link_keep();
