-- B-BR-FIS-210. The issuer key already binds the model. Name it, so that one
-- establishment can hold one key for 55 and one for 65. Existing rows are 55
-- and a release that omits the column keeps writing 55.
ALTER TABLE org_fiscal_nfe_issuers
 ADD COLUMN model text NOT NULL DEFAULT '55' CHECK (model IN ('55','65')),
 DROP CONSTRAINT org_fiscal_nfe_issuers_org_id_establishment_id_key,
 ADD CONSTRAINT org_fiscal_nfe_issuers_model UNIQUE (org_id, establishment_id, model);
