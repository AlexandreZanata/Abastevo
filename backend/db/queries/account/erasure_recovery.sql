-- name: InsertAccountErasureRequest :exec
INSERT INTO account_erasure_requests(account_id, requested_at, next_attempt_at)
VALUES (@account_id, @at, @at) ON CONFLICT(account_id) DO NOTHING;

-- name: ClaimAccountErasure :one
WITH candidate AS (
 SELECT d.account_id FROM account_erasure_requests d
 WHERE d.completed_at IS NULL AND d.next_attempt_at <= @at
 AND (d.lease_until IS NULL OR d.lease_until <= @at)
 ORDER BY d.next_attempt_at, d.account_id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE account_erasure_requests r SET lease_nonce = @nonce, lease_until = @lease_until
FROM candidate c WHERE r.account_id = c.account_id RETURNING r.account_id, r.requested_at;

-- Every claim draws one of the identities still to erase, so one that keeps
-- failing never holds the others.
-- name: PendingAccountErasureContributor :many
SELECT contributor_id FROM account_erasure_intents
WHERE account_id = @account_id AND completed_at IS NULL
ORDER BY md5(contributor_id || @nonce::text), contributor_id LIMIT 1;

-- name: LockAccountErasureLease :one
SELECT account_id FROM account_erasure_requests WHERE account_id = @account_id
AND lease_nonce = @nonce AND lease_until > @at AND completed_at IS NULL FOR UPDATE;

-- name: CompleteAccountErasureContributor :exec
UPDATE account_erasure_intents SET completed_at = @at
WHERE account_id = @account_id AND contributor_id = @contributor_id AND completed_at IS NULL;

-- name: FinishAccountErasure :exec
UPDATE account_erasure_requests r SET lease_nonce = NULL, lease_until = NULL,
next_attempt_at = @next_at,
completed_at = CASE WHEN @succeeded::boolean AND NOT EXISTS (
 SELECT 1 FROM account_erasure_intents i WHERE i.account_id = r.account_id AND i.completed_at IS NULL
) THEN @at::timestamptz ELSE NULL END
WHERE r.account_id = @account_id AND lease_nonce = @nonce AND lease_until > @at;

-- Accounts already deleted with no erasure still to run, one keyset page.
-- name: ListErasedAccounts :many
SELECT a.id FROM accounts a
WHERE a.status='deleted' AND a.id > @after_id::uuid
 AND NOT EXISTS (SELECT 1 FROM account_erasure_requests r WHERE r.account_id=a.id AND r.completed_at IS NULL)
ORDER BY a.id LIMIT @page_size::int;

-- Of these accounts, those whose deletion was requested since the rule and is
-- completed: the request ended without erasing what they still hold. A request
-- counts for as long as it is kept (PurgeErasureRequests).
-- name: CountCompletedErasuresSince :one
SELECT count(*)::int FROM account_erasure_requests
WHERE account_id = ANY(@account_ids::uuid[]) AND completed_at IS NOT NULL
 AND requested_at >= @rule_since::timestamptz;

-- Requests still open, counted for the worker log: numbers and the oldest age.
-- name: OpenErasureRequests :one
WITH pending AS (
 SELECT requested_at FROM account_erasure_requests WHERE completed_at IS NULL LIMIT 10000
)
SELECT count(*)::int AS open_requests,
 count(*) FILTER (WHERE requested_at < @rule_since::timestamptz)::int AS before_rule,
 COALESCE(min(requested_at), clock_timestamp())::timestamptz AS oldest
FROM pending;

-- Of these erased identities, those whose deletions all ended before the
-- cutoff. One still open, or ended since, keeps the history of its identity.
-- name: SettledErasedIdentities :many
SELECT asked.id::text FROM unnest(@contributor_ids::text[]) AS asked(id)
WHERE NOT EXISTS (
 SELECT 1 FROM account_erasure_intents i WHERE i.contributor_id = asked.id
 AND (i.completed_at IS NULL OR i.completed_at >= @before::timestamptz)
);

-- The caller answers for the identities: the history of one in use tells its
-- holders apart and must stay (B-BR-EXP-08).
-- name: PurgeBindingHistory :execrows
DELETE FROM account_binding_audit WHERE id IN (
 SELECT h.id FROM account_binding_audit h WHERE h.contributor_id = ANY(@contributor_ids::text[])
 ORDER BY h.occurred_at, h.id LIMIT @batch_size
);

-- A cloud device names the account and the identity that synced. The keys of an
-- erased identity are revoked, so no request can use its devices any more.
-- name: PurgeErasedIdentityDevices :execrows
DELETE FROM cloud_devices WHERE id IN (
 SELECT d.id FROM cloud_devices d WHERE d.contributor_id::text = ANY(@contributor_ids::text[])
 ORDER BY d.created_at, d.id LIMIT @batch_size
);

-- name: PurgeErasureIntents :execrows
DELETE FROM account_erasure_intents
WHERE contributor_id = ANY(@contributor_ids::text[]) AND completed_at < @before::timestamptz;

-- name: PurgeErasureRequests :one
WITH gone AS (
 DELETE FROM account_erasure_requests WHERE account_id IN (
  SELECT r.account_id FROM account_erasure_requests r
  WHERE r.completed_at >= @rule_since::timestamptz AND r.completed_at < @before::timestamptz
  AND NOT EXISTS (SELECT 1 FROM account_erasure_intents i WHERE i.account_id = r.account_id)
  ORDER BY r.completed_at, r.account_id LIMIT @batch_size
 ) RETURNING completed_at
)
SELECT count(*) AS purged, min(gone.completed_at)::timestamptz AS oldest FROM gone;
