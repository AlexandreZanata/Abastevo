-- B-BR-FIS-230 to 236. Customers and suppliers of the Fiscal beta. The first
-- table is history without a value of the person. The second holds those
-- values, so that an erasure removes them and leaves the history readable.
CREATE TABLE org_fiscal_parties (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 party_id uuid NOT NULL CHECK (party_id<>'00000000-0000-0000-0000-000000000000'),
 revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 9007199254740991),
 state text NOT NULL CHECK (state='ACTIVE' OR state='ERASED' AND revision>1),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(recorded_at)),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,party_id,revision),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);
CREATE UNIQUE INDEX org_fiscal_parties_erased ON org_fiscal_parties(org_id,party_id) WHERE state='ERASED';

-- The city must start with the IBGE code of a state. The address is complete
-- or absent. The application checks the digits of the CPF and of the CNPJ.
CREATE TABLE org_fiscal_party_details (
 org_id uuid NOT NULL,
 party_id uuid NOT NULL,
 revision bigint NOT NULL,
 role text NOT NULL CHECK (role IN ('CUSTOMER','SUPPLIER','BOTH')),
 name text NOT NULL CHECK (name COLLATE "C" ~ U&'^[\0021-\007E\00A1-\00AC\00AE-\00FF][\0020-\007E\00A1-\00AC\00AE-\00FF]{0,158}[\0021-\007E\00A1-\00AC\00AE-\00FF]$'),
 document text NOT NULL CHECK (document COLLATE "C" ~ '^([0-9]{11}|[0-9A-Z]{12}[0-9]{2})?$'),
 ie_indicator text NOT NULL,
 state_registration text NOT NULL CHECK (state_registration COLLATE "C" ~ '^([0-9]{2,14})?$'),
 street text NOT NULL CHECK (street COLLATE "C" ~ U&'^([\0020-\007E\00A1-\00AC\00AE-\00FF]{2,60})?$'),
 street_number text NOT NULL CHECK (street_number COLLATE "C" ~ U&'^([\0020-\007E\00A1-\00AC\00AE-\00FF]{1,60})?$'),
 complement text NOT NULL CHECK (complement COLLATE "C" ~ U&'^([\0020-\007E\00A1-\00AC\00AE-\00FF]{1,60})?$'),
 district text NOT NULL CHECK (district COLLATE "C" ~ U&'^([\0020-\007E\00A1-\00AC\00AE-\00FF]{2,60})?$'),
 postal_code text NOT NULL CHECK (postal_code COLLATE "C" ~ '^([0-9]{8})?$' AND postal_code<>'00000000'),
 municipality_code text NOT NULL CHECK (municipality_code COLLATE "C" ~ '^((1[1-7]|2[1-9]|3[1235]|4[1-3]|5[0-3])[0-9]{5})?$'),
 supplier_id uuid,
 PRIMARY KEY (org_id,party_id,revision),
 FOREIGN KEY (org_id,party_id,revision) REFERENCES org_fiscal_parties(org_id,party_id,revision),
 FOREIGN KEY (org_id,supplier_id) REFERENCES org_suppliers(org_id,id),
 CONSTRAINT org_fiscal_party_registration CHECK (CASE ie_indicator
  WHEN '1' THEN state_registration<>'' WHEN '2' THEN state_registration='' ELSE ie_indicator='9' END),
 CONSTRAINT org_fiscal_party_address CHECK (CASE WHEN street=''
  THEN street_number='' AND district='' AND postal_code='' AND complement=''
  ELSE street_number<>'' AND district<>'' AND postal_code<>'' AND municipality_code<>'' END),
 CONSTRAINT org_fiscal_party_supplier CHECK (supplier_id IS NULL OR role<>'CUSTOMER')
);
CREATE INDEX org_fiscal_party_names ON org_fiscal_party_details(org_id,lower(name),party_id);
CREATE INDEX org_fiscal_party_documents ON org_fiscal_party_details(org_id,document) WHERE document<>'';

-- B-BR-FIS-233. The current choice of a draft is its highest one. A row
-- without a party removes the choice.
CREATE TABLE org_fiscal_draft_parties (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 draft_id uuid NOT NULL,
 choice bigint NOT NULL CHECK (choice BETWEEN 1 AND 9007199254740991),
 party_id uuid,
 party_revision bigint,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(recorded_at)),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,draft_id,choice),
 CHECK ((party_id IS NULL)=(party_revision IS NULL)),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id),
 FOREIGN KEY (org_id,draft_id) REFERENCES org_fiscal_drafts(org_id,operation_id),
 FOREIGN KEY (org_id,party_id,party_revision) REFERENCES org_fiscal_parties(org_id,party_id,revision)
);

ALTER TABLE org_fiscal_parties ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_parties FORCE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_party_details ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_party_details FORCE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_draft_parties ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_draft_parties FORCE ROW LEVEL SECURITY;

CREATE POLICY org_fiscal_parties_read ON org_fiscal_parties FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_parties_append ON org_fiscal_parties FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_draft_parties_read ON org_fiscal_draft_parties FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_draft_parties_append ON org_fiscal_draft_parties FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_party_details_read ON org_fiscal_party_details FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
-- Values never return to an erased party, and only an erased one loses them.
CREATE POLICY org_fiscal_party_details_append ON org_fiscal_party_details FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
  AND NOT EXISTS (SELECT 1 FROM org_fiscal_parties p WHERE p.org_id=org_fiscal_party_details.org_id
   AND p.party_id=org_fiscal_party_details.party_id AND p.state='ERASED'));
CREATE POLICY org_fiscal_party_details_erase ON org_fiscal_party_details FOR DELETE
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid
  AND EXISTS (SELECT 1 FROM org_fiscal_parties p WHERE p.org_id=org_fiscal_party_details.org_id
   AND p.party_id=org_fiscal_party_details.party_id AND p.state='ERASED'));

-- B-BR-FIS-191. An earlier runtime role script grants every command on new
-- tables by default. Keep reading and appending, and the erasure of values.
DO $$
DECLARE
 held record;
BEGIN
 FOR held IN
  SELECT DISTINCT c.oid::regclass AS target,c.relname,CASE WHEN a.grantee=0 THEN 'PUBLIC' ELSE quote_ident(r.rolname) END AS holder
  FROM pg_catalog.pg_class c CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a LEFT JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid IN ('public.org_fiscal_parties'::regclass,'public.org_fiscal_party_details'::regclass,'public.org_fiscal_draft_parties'::regclass)
   AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE UPDATE,TRUNCATE ON TABLE %s FROM %s',held.target,held.holder);
  IF held.relname<>'org_fiscal_party_details' THEN
   EXECUTE pg_catalog.format('REVOKE DELETE ON TABLE %s FROM %s',held.target,held.holder);
  END IF;
 END LOOP;
END $$;
REVOKE ALL ON org_fiscal_parties,org_fiscal_party_details,org_fiscal_draft_parties FROM PUBLIC;
