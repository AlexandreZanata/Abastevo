-- 000502: a company in the enforcement workbook may have letters in its CNPJ
-- (B-BR-ENF-04). 000111 accepts only digits, in a check that has no name of its
-- own, so it is found by its text. The new rule includes the old one: every
-- stored row stays valid, and the previous release goes on writing digits.
DO $$
DECLARE
    old TEXT[];
BEGIN
    SELECT array_agg(conname) INTO old FROM pg_constraint
    WHERE conrelid = 'quality_enforcement_source_records'::regclass AND contype = 'c'
      AND pg_get_constraintdef(oid) LIKE '%subject_cnpj ~ ''^[0-9]{14}$''%';
    IF cardinality(old) IS DISTINCT FROM 1 THEN
        RAISE EXCEPTION 'the subject check of 000111 is not there once: %', coalesce(old::text, 'none');
    END IF;
    EXECUTE format('ALTER TABLE quality_enforcement_source_records DROP CONSTRAINT %I', old[1]);
END $$;
ALTER TABLE quality_enforcement_source_records
    ADD CONSTRAINT quality_enforcement_source_records_subject_check
    CHECK ((subject_kind = 'company-shaped' AND subject_cnpj IS NOT NULL AND subject_cnpj ~ '^[0-9A-Z]{12}[0-9]{2}$')
        OR (subject_kind IN ('personal-shaped', 'other') AND subject_cnpj IS NULL)) NOT VALID;
ALTER TABLE quality_enforcement_source_records
    VALIDATE CONSTRAINT quality_enforcement_source_records_subject_check;
