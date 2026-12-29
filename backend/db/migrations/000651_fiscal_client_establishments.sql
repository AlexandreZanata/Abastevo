-- B-BR-FIS-208. A grant can name the establishments it reaches. Without the
-- list it reaches only the default one, and so does every earlier grant.
ALTER TABLE org_fiscal_clients
 ADD COLUMN establishment_ids uuid[] CHECK (cardinality(establishment_ids) BETWEEN 1 AND 20 AND array_ndims(establishment_ids)=1
  AND array_position(establishment_ids,NULL) IS NULL
  AND array_position(establishment_ids,'00000000-0000-0000-0000-000000000000'::uuid) IS NULL);
