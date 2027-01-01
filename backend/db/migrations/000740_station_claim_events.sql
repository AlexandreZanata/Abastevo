-- 000740: what happens to a request to represent a station is audited also when
-- no reviewer acts, and a person who lost a representation reads why.
--
-- station_claim_events (BR-CLAIM-038): one append-only record for each change
-- that an account or the system makes: the request, its cancellation, a received
-- document and the end of a representation with its account. A reviewer's
-- decision stays in claim_decisions and admin_audit_events. The record names
-- the request and the changed thing, never a document, a CPF or a person, and
-- lives as long as its request, as claim_decisions does.
CREATE TABLE station_claim_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    claim_id UUID NOT NULL REFERENCES profile_claims (id) ON DELETE RESTRICT,
    actor TEXT NOT NULL CHECK (actor IN ('ACCOUNT', 'SYSTEM')),
    action TEXT NOT NULL CHECK (action IN ('claim.claim.submitted', 'claim.claim.cancelled', 'claim.proof.received', 'claim.authority.revoked')),
    -- The request itself, the document or the representation.
    target_id UUID NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('requested', 'account-deleted')),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- A delivery that is confirmed twice is one document.
CREATE UNIQUE INDEX station_claim_events_once ON station_claim_events (claim_id, action, target_id);

CREATE FUNCTION station_claim_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'station claim events are append-only';
END $$;
CREATE TRIGGER station_claim_events_keep BEFORE UPDATE OR DELETE ON station_claim_events
FOR EACH ROW EXECUTE FUNCTION station_claim_events_append_only();
CREATE TRIGGER station_claim_events_keep_all BEFORE TRUNCATE ON station_claim_events
FOR EACH STATEMENT EXECUTE FUNCTION station_claim_events_append_only();

-- What the reviewer tells the person about the last change of a representation
-- (BR-CLAIM-020). The reasons written before this migration were internal, so
-- they stay in status_reason and nobody but the back office reads them.
ALTER TABLE representation_grants ADD COLUMN status_message TEXT NOT NULL DEFAULT '';

-- The sweep erases a challenge 24 hours after it ended without use (BR-CLAIM-036).
CREATE INDEX claim_declarations_erasure ON claim_declarations (expires_at) WHERE declaration <> '';
