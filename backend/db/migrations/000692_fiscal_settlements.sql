-- B-BR-FIS-281 and 282. Keep the observed bank amount on every historic
-- payment. NULL principal means the old amount also cleared the debt.
ALTER TABLE org_fiscal_cash
 ADD COLUMN principal_centavos bigint CHECK (principal_centavos BETWEEN 1 AND 1000000000000),
 ADD COLUMN interest_centavos bigint NOT NULL DEFAULT 0 CHECK (interest_centavos BETWEEN 0 AND 1000000000000),
 ADD COLUMN discount_centavos bigint NOT NULL DEFAULT 0 CHECK (discount_centavos BETWEEN 0 AND 1000000000000),
 ADD COLUMN fee_centavos bigint NOT NULL DEFAULT 0 CHECK (fee_centavos BETWEEN 0 AND 1000000000000),
 ADD COLUMN write_off_reason text NOT NULL DEFAULT '',
 DROP CONSTRAINT org_fiscal_cash_kind_check,
 DROP CONSTRAINT org_fiscal_cash_amount_centavos_check,
 DROP CONSTRAINT org_fiscal_cash_check2,
 ADD CONSTRAINT org_fiscal_cash_kind_check CHECK (kind IN ('SETTLE','REFUND','MATCH','REVERSE','WRITE_OFF')),
 ADD CONSTRAINT org_fiscal_cash_amount_centavos_check CHECK (amount_centavos BETWEEN 0 AND 1000000000000),
 ADD CONSTRAINT org_fiscal_cash_evidence CHECK (
  CASE WHEN kind IN ('SETTLE','REFUND') THEN original_id IS NULL AND reference_digest ~ '^[0-9a-f]{64}$'
       WHEN kind='WRITE_OFF' THEN original_id IS NULL AND reference_digest=''
       ELSE original_id IS NOT NULL AND reference_digest='' END),
 ADD CONSTRAINT org_fiscal_cash_components CHECK (
  CASE WHEN principal_centavos IS NULL THEN
    amount_centavos>0 AND kind<>'WRITE_OFF' AND write_off_reason=''
    AND interest_centavos=0 AND discount_centavos=0 AND fee_centavos=0
   WHEN write_off_reason<>'' THEN
    kind IN ('WRITE_OFF','REVERSE') AND amount_centavos=0 AND method='OTHER'
    AND interest_centavos=0 AND discount_centavos=0 AND fee_centavos=0
    AND write_off_reason=CASE WHEN (direction='IN')=(kind='WRITE_OFF') THEN 'UNCOLLECTIBLE' ELSE 'FORGIVEN' END
   ELSE
    kind IN ('SETTLE','REVERSE') AND amount_centavos>0 AND discount_centavos<=principal_centavos
    AND amount_centavos=principal_centavos+interest_centavos-discount_centavos+
      CASE WHEN (direction='IN')=(kind='SETTLE') THEN -fee_centavos ELSE fee_centavos END
   END);
