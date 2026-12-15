-- One published and at most one staging object per owner. Store only an opaque
-- key and an integrity digest. An interrupted write always leaves a cleanup
-- ticket. Removing an account also works on an older API during rollback.
CREATE TABLE community_driver_photos (
    id UUID PRIMARY KEY,
    account_id UUID REFERENCES accounts(id),
    state TEXT NOT NULL CHECK (state IN ('pending','active','retired')),
    digest BYTEA,
    cleanup_after TIMESTAMPTZ,
    CHECK ((account_id IS NULL) = (state = 'retired')),
    CHECK ((digest IS NULL) = (state = 'retired')),
    CHECK (octet_length(digest) = 32),
    CHECK ((cleanup_after IS NULL) = (state = 'active'))
);
CREATE UNIQUE INDEX community_driver_photo_owner_state
    ON community_driver_photos (account_id, state) WHERE account_id IS NOT NULL;
CREATE INDEX community_driver_photo_cleanup
    ON community_driver_photos (cleanup_after, id) WHERE cleanup_after IS NOT NULL;

CREATE FUNCTION retire_deleted_driver_photos() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE community_driver_photos SET account_id = NULL, digest = NULL,
        state = 'retired', cleanup_after = COALESCE(cleanup_after, now())
    WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
CREATE TRIGGER retire_deleted_driver_photos
    AFTER UPDATE OF status ON accounts
    FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION retire_deleted_driver_photos();
