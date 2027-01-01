-- Owned by stationprofile (proof intake, P30-T04). Hash-bound
-- immutable metadata; bytes live in private object storage behind
-- server-generated keys. One proof binds per declaration; expiry and
-- deletion purge bytes while rows stay as audit.

-- name: CreateProof :one
INSERT INTO claim_proofs (id, claim_id, declaration_id, sha256, bytes_size, format, evidence_kind, object_key, expires_at)
VALUES (@id, @claim_id, @declaration_id, @sha256, @bytes_size, @format, @evidence_kind, @object_key, @expires_at)
ON CONFLICT (declaration_id) WHERE status NOT IN ('rejected', 'deleted') DO NOTHING
RETURNING id, claim_id, declaration_id, sha256, bytes_size, format, evidence_kind, object_key, status, expires_at, created_at;

-- name: GetProofByHash :one
SELECT id, claim_id, declaration_id, sha256, bytes_size, format, evidence_kind, object_key, status, expires_at, created_at
FROM claim_proofs
WHERE claim_id = @claim_id AND sha256 = @sha256 AND status NOT IN ('rejected', 'deleted');

-- name: ListExpiredProofs :many
SELECT id, claim_id, declaration_id, sha256, bytes_size, format, evidence_kind, object_key, status, expires_at, created_at
FROM claim_proofs
WHERE status NOT IN ('expired', 'deleted') AND expires_at <= now()
ORDER BY expires_at ASC
LIMIT @page_limit::int;

-- name: MarkProofExpired :execrows
UPDATE claim_proofs
SET status = 'expired'
WHERE id = @id AND status NOT IN ('expired', 'deleted');

-- name: MarkProofDeleted :execrows
UPDATE claim_proofs
SET status = 'deleted'
WHERE id = @id AND status NOT IN ('deleted');

-- name: GetProof :one
SELECT id, claim_id, declaration_id, sha256, bytes_size, format, evidence_kind, object_key, status, expires_at, created_at
FROM claim_proofs
WHERE id = @id;

-- name: SetProofStatus :execrows
UPDATE claim_proofs
SET status = @status
WHERE id = @id AND status = 'received';

-- A document returns to its declaration when its bytes could not be deleted.
-- name: RestoreProof :exec
UPDATE claim_proofs SET status = 'received' WHERE id = @id AND status = 'rejected';

-- name: NoteReceivedProof :exec
INSERT INTO station_claim_events (claim_id, actor, action, target_id, reason)
SELECT p.claim_id, 'ACCOUNT', 'claim.proof.received', p.id, 'requested' FROM claim_proofs p WHERE p.id = @proof_id
ON CONFLICT (claim_id, action, target_id) DO NOTHING;

-- What the person who sent a document may see of it: never its content, its
-- name or its digest (BR-CLAIM-012). One that was not kept is not listed.
-- name: ListClaimProofs :many
SELECT id, evidence_kind, bytes_size, created_at, status, expires_at FROM claim_proofs
WHERE claim_id = @claim_id AND status <> 'deleted'
ORDER BY created_at DESC, id LIMIT 50;

-- name: CountLiveAccountProofs :one
SELECT count(*)::int FROM claim_proofs p JOIN profile_claims c ON c.id = p.claim_id
WHERE c.account_id = @account_id AND p.status NOT IN ('expired', 'deleted');

-- The documents that a reviewer can still open.
-- name: UsableProofs :many
SELECT id::text FROM claim_proofs
WHERE claim_id = @claim_id AND status IN ('received', 'verified') AND expires_at > now();

-- A closed request keeps its documents for a shorter time, never longer.
-- name: ShortenProofs :execrows
UPDATE claim_proofs SET expires_at = LEAST(expires_at, @until::timestamptz)
WHERE claim_id = @claim_id AND status NOT IN ('expired', 'deleted');

-- name: ExpireAccountProofs :execrows
UPDATE claim_proofs SET expires_at = LEAST(expires_at, now())
WHERE status NOT IN ('expired', 'deleted')
  AND claim_id IN (SELECT id FROM profile_claims WHERE account_id = @account_id);
