-- B-BR-FIS-017..019. Immutable organization-local grants and consumption
-- receipts. The per-term counter is a transactional projection of charges.
CREATE TABLE org_fiscal_clients (
 org_id uuid NOT NULL,
 client_id uuid NOT NULL,
 owner_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 account_id uuid NOT NULL,
 public_key bytea NOT NULL CHECK (octet_length(public_key)=32),
 scopes text[] NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 4 AND array_ndims(scopes)=1
  AND array_position(scopes,NULL) IS NULL AND scopes <@ ARRAY['ledger.read','ledger.write','cash.read','cash.write']),
 created_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL,
 CHECK (isfinite(created_at) AND expires_at>created_at AND expires_at<=created_at+interval '2160 hours'),
 PRIMARY KEY (org_id,client_id),
 UNIQUE (org_id,public_key),
 FOREIGN KEY (org_id,client_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,owner_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,assignment_id) REFERENCES org_role_assignments(org_id,id)
);
CREATE INDEX org_fiscal_client_expiry ON org_fiscal_clients(org_id,expires_at);
CREATE TABLE org_fiscal_client_revocations (
 org_id uuid NOT NULL,
 client_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 revoked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id,client_id),
 UNIQUE (org_id,operation_id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,client_id) REFERENCES org_fiscal_clients(org_id,client_id)
);
CREATE TABLE org_fiscal_usage (
 org_id uuid NOT NULL REFERENCES organizations(org_id),
 term_start bigint NOT NULL CHECK(term_start>0),
 term_end bigint NOT NULL CHECK(term_end>term_start AND term_end-term_start<=2764800),
 plan text NOT NULL CHECK(plan IN ('STARTER','BUSINESS','SCALE')),
 used bigint NOT NULL CHECK(used BETWEEN 0 AND CASE plan WHEN 'STARTER' THEN 25000 WHEN 'BUSINESS' THEN 150000 ELSE 1000000 END),
 PRIMARY KEY (org_id,term_start)
);
CREATE TABLE org_fiscal_requests (
 org_id uuid NOT NULL,
 client_id uuid NOT NULL,
 request_id uuid NOT NULL CHECK(request_id<>'00000000-0000-0000-0000-000000000000'::uuid),
 term_start bigint NOT NULL,
 operation_id uuid,
 action text NOT NULL CHECK (action IN ('report/read','overview/read','entries/post','drafts/create','cash/read','cash/history','cash/record')),
 charged boolean NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (org_id,client_id,request_id),
 FOREIGN KEY (org_id,client_id) REFERENCES org_fiscal_clients(org_id,client_id),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,term_start) REFERENCES org_fiscal_usage(org_id,term_start),
 CHECK ((operation_id IS NOT NULL)=(action IN ('entries/post','drafts/create','cash/record'))),
 CHECK (charged OR operation_id IS NOT NULL)
);
CREATE INDEX org_fiscal_request_operation ON org_fiscal_requests(org_id,operation_id) WHERE operation_id IS NOT NULL;
CREATE INDEX org_fiscal_request_term ON org_fiscal_requests(org_id,term_start) WHERE charged;
CREATE INDEX org_fiscal_request_recent ON org_fiscal_requests(org_id,client_id,recorded_at DESC);
ALTER TABLE org_fiscal_clients ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_clients FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_clients_scope ON org_fiscal_clients
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_clients FROM PUBLIC;
ALTER TABLE org_fiscal_client_revocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_client_revocations FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_client_revocations_scope ON org_fiscal_client_revocations
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_client_revocations FROM PUBLIC;
ALTER TABLE org_fiscal_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_usage FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_usage_scope ON org_fiscal_usage
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_usage FROM PUBLIC;
ALTER TABLE org_fiscal_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_requests_scope ON org_fiscal_requests
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_requests FROM PUBLIC;

-- Short-lived signed attempt IDs survive a refused operation. Only expired
-- rows can be pruned. Durable successful request receipts are append-only.
CREATE TABLE org_fiscal_attempts (
 org_id uuid NOT NULL,
 client_id uuid NOT NULL,
 request_id uuid NOT NULL CHECK(request_id<>'00000000-0000-0000-0000-000000000000'::uuid),
 expires_at timestamptz NOT NULL DEFAULT statement_timestamp()+interval '125 seconds',
 PRIMARY KEY (org_id,client_id,request_id),
 FOREIGN KEY (org_id,client_id) REFERENCES org_fiscal_clients(org_id,client_id)
);
CREATE INDEX org_fiscal_attempt_expiry ON org_fiscal_attempts(org_id,expires_at);
ALTER TABLE org_fiscal_attempts ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_attempts FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_attempts_read ON org_fiscal_attempts FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_attempts_insert ON org_fiscal_attempts FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
  AND expires_at=statement_timestamp()+interval '125 seconds');
CREATE POLICY org_fiscal_attempts_expired ON org_fiscal_attempts FOR DELETE
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid AND expires_at<statement_timestamp());
REVOKE ALL ON org_fiscal_attempts FROM PUBLIC;
-- FOR UPDATE SKIP LOCKED in bounded pruning needs row-lock visibility.
-- No UPDATE can create a new version of a reservation.
CREATE POLICY org_fiscal_attempts_lock_expired ON org_fiscal_attempts FOR UPDATE
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid AND expires_at<statement_timestamp())
 WITH CHECK (false);
