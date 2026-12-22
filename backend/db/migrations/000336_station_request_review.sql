-- Review of station representation requests in the backoffice (B-BR-BO-30..36).

ALTER TABLE claim_decisions DROP CONSTRAINT claim_decisions_decision_check;
ALTER TABLE claim_decisions ADD CONSTRAINT claim_decisions_decision_check
    CHECK (decision IN ('approved', 'denied', 'needs_information'));

ALTER TABLE representation_grants
    ADD COLUMN status_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN status_changed_at TIMESTAMPTZ;
CREATE INDEX representation_grants_status ON representation_grants (status, id);

CREATE INDEX profile_claims_open_queue ON profile_claims (created_at, id)
    WHERE state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review');
CREATE INDEX profile_claims_closed_queue ON profile_claims (updated_at DESC, id DESC)
    WHERE state IN ('approved', 'denied', 'cancelled', 'expired');
CREATE INDEX claim_proofs_claim ON claim_proofs (claim_id, created_at);
