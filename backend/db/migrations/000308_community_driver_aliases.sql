-- The account alias can be a user-chosen login. Never use it for a
-- public ranking. Generate an unrelated pseudonym once per bound account.
CREATE TABLE community_driver_aliases (
    account_id UUID PRIMARY KEY REFERENCES accounts(id),
    alias TEXT NOT NULL UNIQUE DEFAULT regexp_replace(
        left(replace(gen_random_uuid()::text, '-', ''), 12),
        '^(.{4})(.{4})(.{4})$', '\1-\2-\3'
    ) CHECK (alias ~ '^[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}$')
);
CREATE FUNCTION assign_public_driver_alias() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- A second contributor bound to the same account retains the alias.
    -- Only a collision with another account needs a fresh random value.
    FOR attempt IN 1..4 LOOP
        INSERT INTO community_driver_aliases (account_id) VALUES (NEW.account_id)
        ON CONFLICT DO NOTHING;
        IF FOUND OR EXISTS (
            SELECT 1 FROM community_driver_aliases WHERE account_id = NEW.account_id
        ) THEN
            RETURN NEW;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'cannot allocate public driver alias';
END $$;
CREATE TRIGGER assign_public_driver_alias
    AFTER INSERT ON account_contributor_bindings
    FOR EACH ROW EXECUTE FUNCTION assign_public_driver_alias();

DO $$
BEGIN
    FOR attempt IN 1..4 LOOP
        INSERT INTO community_driver_aliases (account_id)
        SELECT DISTINCT b.account_id FROM account_contributor_bindings b
        JOIN accounts a ON a.id = b.account_id AND a.status <> 'deleted'
        WHERE NOT EXISTS (
            SELECT 1 FROM community_driver_aliases p WHERE p.account_id = b.account_id
        ) ON CONFLICT DO NOTHING;
        IF NOT EXISTS (
            SELECT 1 FROM account_contributor_bindings b
            JOIN accounts a ON a.id = b.account_id AND a.status <> 'deleted'
            LEFT JOIN community_driver_aliases p ON p.account_id = b.account_id
            WHERE p.account_id IS NULL
        ) THEN
            RETURN;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'incomplete public driver alias backfill';
END $$;

CREATE FUNCTION forget_public_driver_alias() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM community_driver_aliases WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
CREATE TRIGGER forget_public_driver_alias
    AFTER UPDATE OF status ON accounts
    FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION forget_public_driver_alias();
