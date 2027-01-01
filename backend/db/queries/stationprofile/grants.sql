-- Owned by stationprofile (review and grants, P31-T03). Audited
-- decisions plus narrowly scoped capability. Concurrent approvals
-- converge on the active-grant guard; reviewer/self, stale-operator
-- and dead-account cases fail before any write.

-- name: CreateClaimDecision :one
INSERT INTO claim_decisions (id, claim_id, reviewer, decision, reason, policy_version, proof_version, operator_cnpj, scopes)
VALUES (@id, @claim_id, @reviewer, @decision, @reason, @policy_version, @proof_version, @operator_cnpj, @scopes)
RETURNING id, claim_id, reviewer, decision, reason, policy_version, proof_version, operator_cnpj, scopes, decided_at;

-- name: CreateGrant :one
INSERT INTO representation_grants (id, account_id, station_id, operator_cnpj, role, scopes, version, claim_id, decision_id)
VALUES (@id, @account_id, @station_id, @operator_cnpj, @role, @scopes, @version, @claim_id, @decision_id)
ON CONFLICT (account_id, station_id) WHERE status = 'active' DO NOTHING
RETURNING id, account_id, station_id, operator_cnpj, role, scopes, version, status, claim_id, decision_id, valid_from, valid_to;

-- name: ActiveGrant :one
SELECT id, account_id, station_id, operator_cnpj, role, scopes, version, status, claim_id, decision_id, valid_from, valid_to
FROM representation_grants
WHERE account_id = @account_id AND station_id = @station_id AND status = 'active'
  AND valid_from <= now() AND (valid_to IS NULL OR valid_to > now());

-- name: HasSuspendedGrant :one
SELECT EXISTS (SELECT 1 FROM representation_grants WHERE account_id = @account_id AND station_id = @station_id AND status = 'suspended');

-- name: RepresentationCandidates :many
-- Bounded keyset pages for the public badge. Account liveness stays an injected port.
SELECT id, account_id
FROM representation_grants
WHERE station_id = @station_id AND operator_cnpj = @operator_cnpj
  AND status = 'active' AND valid_from <= now()
  AND (valid_to IS NULL OR valid_to > now()) AND id > @after_id
ORDER BY id
LIMIT 50;

-- Decisions lock the account first and then the request or the
-- representation, the order of an account deletion. The account of a row never
-- changes, so it can be read before the lock.
-- name: ClaimAccount :one
SELECT account_id FROM profile_claims WHERE id = @id;

-- name: GrantAccount :one
SELECT account_id FROM representation_grants WHERE id = @id;

-- name: LockClaim :one
SELECT id, account_id, station_id, operator_cnpj, operator_source, role, scopes, policy_version, state, client_key, created_at, updated_at
FROM profile_claims
WHERE id = @id
FOR UPDATE;

-- What the person reads now: why the representation stopped, or else the reason
-- of the latest decision (BR-CLAIM-018, BR-CLAIM-020).
-- name: ReviewOutcome :one
SELECT COALESCE(g.status, '')::text AS representation_status,
    COALESCE(NULLIF(CASE WHEN g.status IN ('suspended', 'revoked') THEN g.status_message ELSE '' END, ''),
        (SELECT d.reason FROM claim_decisions d WHERE d.claim_id = c.id ORDER BY d.decided_at DESC, d.id DESC LIMIT 1), '')::text AS message
FROM profile_claims c
LEFT JOIN representation_grants g ON g.claim_id = c.id
WHERE c.id = @claim_id
ORDER BY g.valid_from DESC NULLS LAST, g.id LIMIT 1;

-- name: LockGrant :one
SELECT id, account_id, station_id, operator_cnpj, role, status
FROM representation_grants
WHERE id = @id
FOR UPDATE;

-- An ended representation keeps the moment it stopped.
-- name: SetGrantStatus :exec
UPDATE representation_grants
SET status = @status, status_reason = @reason, status_message = @message, status_changed_at = now(),
    valid_to = CASE WHEN @status::text = 'revoked' THEN now() ELSE valid_to END
WHERE id = @id;

-- name: EndAccountGrants :execrows
WITH ended AS (
    UPDATE representation_grants
    SET status = 'revoked', status_reason = 'account deleted', status_message = '', status_changed_at = now(), valid_to = now()
    WHERE representation_grants.account_id = @account_id AND representation_grants.status IN ('active', 'suspended')
    RETURNING representation_grants.id, representation_grants.claim_id
)
INSERT INTO station_claim_events (claim_id, actor, action, target_id, reason)
SELECT ended.claim_id, 'SYSTEM', 'claim.authority.revoked', ended.id, 'account-deleted' FROM ended;
