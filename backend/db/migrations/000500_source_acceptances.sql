-- 000500: accepted refusals of a data source (B-BR-SOURCE-12).
-- The review keeps a doubtful edition of a source out. When somebody has read the
-- reasons and the edition is right, this table keeps who accepted which reasons
-- of which bytes, and the next import of those bytes publishes them. Later
-- sources share the table, so source and edition are names of their own.
-- Acceptances are append-only audit history. They hold no row of the source, no
-- CNPJ and no personal data. The previous release does not read them.
CREATE TABLE source_acceptances (
    id UUID PRIMARY KEY,
    source TEXT NOT NULL,
    source_checksum TEXT NOT NULL,
    -- The edition as the source counts it: the first day of a survey week.
    edition TEXT NOT NULL,
    -- The reasons that were shown, sorted, each once.
    reasons TEXT[] NOT NULL,
    note TEXT NOT NULL,
    operator_id TEXT NOT NULL,
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Two people who accept the same thing leave one record.
    CONSTRAINT source_acceptances_once UNIQUE (source, source_checksum, edition, reasons),
    CONSTRAINT source_acceptances_source_check CHECK (source ~ '^[a-z][a-z0-9-]{2,39}$'),
    CONSTRAINT source_acceptances_checksum_check CHECK (source_checksum ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT source_acceptances_edition_check CHECK (edition ~ '^[0-9A-Za-z.-]{4,40}$'),
    CONSTRAINT source_acceptances_reasons_check CHECK (
        cardinality(reasons) BETWEEN 1 AND 20 AND array_position(reasons, NULL) IS NULL
        AND array_to_string(reasons, ',') ~ '^[a-z][a-z0-9-]*(,[a-z][a-z0-9-]*)*$'
    ),
    CONSTRAINT source_acceptances_note_check CHECK (length(btrim(note)) BETWEEN 3 AND 500),
    CONSTRAINT source_acceptances_operator_check CHECK (length(btrim(operator_id)) BETWEEN 1 AND 200)
);

-- Statement-level protection also blocks TRUNCATE and zero-row mutations.
CREATE FUNCTION source_acceptances_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'source acceptances are append-only';
END $$;
CREATE TRIGGER source_acceptances_immutable
BEFORE UPDATE OR DELETE OR TRUNCATE ON source_acceptances
FOR EACH STATEMENT EXECUTE FUNCTION source_acceptances_append_only();
