-- B-BR-FIS-029. A declaration records the company's proposed classification.
-- The organization lock protects the inventory lookup and next SKU revision.
CREATE FUNCTION org_fiscal_valid_gtin(code text)
RETURNS boolean LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE
SET search_path = pg_catalog AS $$
DECLARE
    n integer := octet_length(code);
    total integer := 0;
BEGIN
    IF n NOT IN (8,12,13,14) OR code COLLATE "C" !~ '^[0-9]+$' THEN
        RETURN false;
    END IF;
    -- GS1 includes the check digit at the rightmost position with weight 1.
    FOR i IN 1..n LOOP
        total := total + substr(code,i,1)::integer * CASE WHEN (n-i)%2=0 THEN 1 ELSE 3 END;
    END LOOP;
    RETURN total > 0 AND total%10=0;
END $$;

CREATE TABLE org_fiscal_products (
 org_id uuid NOT NULL,
 operation_id uuid NOT NULL,
 actor_membership_id uuid NOT NULL,
 sku text NOT NULL CHECK (sku COLLATE "C" ~ '^[A-Z0-9][A-Z0-9_.-]{0,39}$'),
 revision bigint NOT NULL CHECK (revision BETWEEN 1 AND 9007199254740991),
 description text NOT NULL CHECK (description=btrim(description)
   AND description COLLATE "C" ~ U&'^[\0020-\007E\00A1-\00AC\00AE-\00FF]{1,120}$'),
 ncm text NOT NULL CHECK (ncm COLLATE "C" ~ '^[0-9]{8}$' AND ncm<>'00000000'),
 origin text NOT NULL CHECK (origin COLLATE "C" ~ '^[0-8]$'),
 gtin text NOT NULL CHECK (gtin='SEM GTIN' OR org_fiscal_valid_gtin(gtin)),
 cest text NOT NULL CHECK (cest='' OR (cest COLLATE "C" ~ '^[0-9]{7}$' AND cest<>'0000000')),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp() CHECK (isfinite(recorded_at)),
 PRIMARY KEY (org_id,operation_id),
 UNIQUE (org_id,sku,revision),
 FOREIGN KEY (org_id,operation_id) REFERENCES org_audit_events(org_id,operation_id),
 FOREIGN KEY (org_id,actor_membership_id) REFERENCES org_memberships(org_id,id)
);

-- Separate policies keep history immutable while default schema privileges
-- are converging to the release's SELECT and INSERT grants.
ALTER TABLE org_fiscal_products ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_fiscal_products FORCE ROW LEVEL SECURITY;
CREATE POLICY org_fiscal_products_read ON org_fiscal_products FOR SELECT
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
CREATE POLICY org_fiscal_products_insert ON org_fiscal_products FOR INSERT
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_fiscal_products FROM PUBLIC;
