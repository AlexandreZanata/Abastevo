-- A selection replaces the preceding term only when a new edition is made.
-- No article, visitor identifier, contact or history of cities is retained.
CREATE TABLE pauta_selections (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    live boolean NOT NULL,
    term_start timestamptz NOT NULL CHECK (isfinite(term_start)),
    brand text NOT NULL CHECK (char_length(brand) BETWEEN 2 AND 40),
    cities text[] NOT NULL CHECK (
        cardinality(cities) BETWEEN 1 AND 2 AND array_ndims(cities)=1 AND
        array_lower(cities,1)=1 AND array_position(cities,NULL) IS NULL AND
        cities[1] ~ '^[0-9]{7}$' AND
        (cardinality(cities)=1 OR (cities[2] ~ '^[0-9]{7}$' AND cities[2] <> cities[1]))
    ),
    PRIMARY KEY (account_id,live)
);
REVOKE ALL ON pauta_selections FROM PUBLIC;

-- The account closure path erases the brand inside the deleting transaction,
-- including when the subscription is now disabled.
CREATE FUNCTION erase_pauta_selection() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
    DELETE FROM public.pauta_selections WHERE account_id = NEW.id;
    RETURN NEW;
END;
$$;
CREATE TRIGGER account_erase_pauta_selection AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION erase_pauta_selection();
