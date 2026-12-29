-- B-BR-FIS-137..138. A bank reference is free again after its payment was
-- reversed, and one transaction can cover parts of several accounts. NULL in
-- an earlier row means that the payment is the whole transaction.
ALTER TABLE org_fiscal_cash
 ADD COLUMN statement_centavos bigint CHECK (statement_centavos BETWEEN 1 AND 1000000000000),
 ADD COLUMN allocated_centavos bigint,
 ADD COLUMN reference_use bigint NOT NULL DEFAULT 1 CHECK (reference_use BETWEEN 1 AND 9007199254740991),
 ADD CONSTRAINT org_fiscal_cash_transaction CHECK (
  CASE WHEN statement_centavos IS NULL THEN allocated_centavos IS NULL
   ELSE reference_digest<>'' AND allocated_centavos IS NOT NULL AND allocated_centavos BETWEEN amount_centavos AND statement_centavos END);
-- Two writers that read the same state take the same number and one fails.
-- An older API always writes number one, so it can never reuse a reference.
DROP INDEX org_fiscal_cash_reference;
CREATE UNIQUE INDEX org_fiscal_cash_reference ON org_fiscal_cash(org_id,reference_digest,reference_use) WHERE reference_digest<>'';
