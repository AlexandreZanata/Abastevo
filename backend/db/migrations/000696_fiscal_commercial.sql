-- B-BR-FIS-278..279. A document is identified by its first net sale.
-- Entries and the account keep the regular journal and audit references.
CREATE TABLE org_fiscal_orders (
 org_id uuid NOT NULL,
 order_id uuid NOT NULL,
 establishment_id uuid NOT NULL,
 draft_id uuid NOT NULL,
 external_number text NOT NULL CHECK(external_number ~ '^[1-9][0-9]{0,8}$'),
 model text NOT NULL CHECK(model IN ('55','65')),
 discount_centavos bigint NOT NULL CHECK(discount_centavos BETWEEN 0 AND 1000000000000),
 freight_centavos bigint NOT NULL CHECK(freight_centavos BETWEEN 0 AND 1000000000000),
 total_centavos bigint NOT NULL CHECK(total_centavos BETWEEN 1 AND 1000000000000),
 line_count integer NOT NULL CHECK(line_count BETWEEN 1 AND 20),
 payment_count integer NOT NULL CHECK(payment_count BETWEEN 1 AND 4),
 PRIMARY KEY (org_id,order_id),
 UNIQUE(org_id,establishment_id,external_number),
 UNIQUE(org_id,draft_id),
 FOREIGN KEY (org_id,order_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 FOREIGN KEY (org_id,draft_id) REFERENCES org_fiscal_drafts(org_id,operation_id),
 CHECK(model<>'65' OR freight_centavos=0 AND total_centavos<1000000)
);
CREATE TABLE org_fiscal_order_lines (
 org_id uuid NOT NULL,
 order_id uuid NOT NULL,
 line_no integer NOT NULL CHECK(line_no BETWEEN 1 AND 20),
 sale_id uuid NOT NULL,
 gross_centavos bigint NOT NULL CHECK(gross_centavos BETWEEN 1 AND 1000000000000),
 discount_centavos bigint NOT NULL CHECK(discount_centavos BETWEEN 0 AND gross_centavos),
 freight_centavos bigint NOT NULL CHECK(freight_centavos BETWEEN 0 AND gross_centavos),
 PRIMARY KEY(org_id,order_id,line_no),
 UNIQUE(org_id,sale_id),
 FOREIGN KEY(org_id,order_id) REFERENCES org_fiscal_orders(org_id,order_id),
 FOREIGN KEY(org_id,sale_id) REFERENCES org_fiscal_entries(org_id,operation_id),
 CHECK((order_id=sale_id)=(line_no=1))
);
CREATE TABLE org_fiscal_order_payments (
 org_id uuid NOT NULL,
 order_id uuid NOT NULL,
 payment_no integer NOT NULL CHECK(payment_no BETWEEN 1 AND 4),
 cash_id uuid NOT NULL,
 method text NOT NULL CHECK(method IN ('CASH','PIX','CREDIT_CARD','DEBIT_CARD')),
 amount_centavos bigint NOT NULL CHECK(amount_centavos BETWEEN 1 AND 1000000000000),
 PRIMARY KEY(org_id,order_id,payment_no),
 UNIQUE(org_id,cash_id),
 FOREIGN KEY(org_id,order_id) REFERENCES org_fiscal_orders(org_id,order_id),
 FOREIGN KEY(org_id,order_id,cash_id) REFERENCES org_fiscal_cash(org_id,entry_id,operation_id)
);
ALTER TABLE org_fiscal_orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_orders FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_orders_read ON org_fiscal_orders FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_orders_append ON org_fiscal_orders FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_orders FROM PUBLIC;
ALTER TABLE org_fiscal_order_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_order_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_order_lines_read ON org_fiscal_order_lines FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_order_lines_append ON org_fiscal_order_lines FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_order_lines FROM PUBLIC;
ALTER TABLE org_fiscal_order_payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_order_payments FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_order_payments_read ON org_fiscal_order_payments FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_order_payments_append ON org_fiscal_order_payments FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_order_payments FROM PUBLIC;
-- Remove inherited write privileges until the release grants are applied.
DO $$
DECLARE row_acl record;
BEGIN
 FOR row_acl IN
  SELECT DISTINCT c.relname,r.rolname
  FROM pg_catalog.pg_class c
  CROSS JOIN LATERAL pg_catalog.aclexplode(c.relacl) a
  JOIN pg_catalog.pg_roles r ON r.oid=a.grantee
  WHERE c.oid IN ('public.org_fiscal_orders'::regclass,'public.org_fiscal_order_lines'::regclass,
   'public.org_fiscal_order_payments'::regclass) AND a.grantee<>c.relowner
 LOOP
  EXECUTE pg_catalog.format('REVOKE ALL ON TABLE public.%I FROM %I',row_acl.relname,row_acl.rolname);
 END LOOP;
END $$;
