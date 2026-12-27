-- B-BR-F-OFFLINE-01. Only a comment creation needs a result identifier.
-- Neither a vote nor a report links this receipt to a target. The two
-- digests do not contain session credentials or store recoverable text.
CREATE TABLE feedback_offline_receipts (
    key_digest TEXT PRIMARY KEY CHECK (key_digest ~ '^[0-9a-f]{64}$'),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    intent_digest TEXT NOT NULL CHECK (intent_digest ~ '^[0-9a-f]{64}$'),
    created_comment_id UUID
);
CREATE INDEX feedback_offline_receipts_owner_idx
    ON feedback_offline_receipts(account_id, key_digest);
