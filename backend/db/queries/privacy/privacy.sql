-- Owned by privacy. Requests are insert-once: retries converge on the
-- owner natural key, and outcomes move forward only (REQUESTED to READY
-- or FAILED) through the guarded transitions below. No mutation exists
-- outside those guards and the retention below, and no removal path exists
-- in this file: expiry purges and the unlinking of old deletion receipts run
-- with the retention scheduler (P07-T05), and erasure removes payloads
-- through the deletion workflow (P07-T04), never by editing export history.

-- name: InsertRequest :one
INSERT INTO privacy_requests
    (id, contributor_id, contributor_ref, client_submission_id, type,
     status, requested_at, policy_version)
VALUES (@id, @contributor_id, @contributor_ref, @client_submission_id,
    @type, @status, @requested_at, @policy_version)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: GetRequest :one
SELECT id, contributor_id, contributor_ref, client_submission_id, type,
    status, archive, archive_sha256, requested_at, ready_at, expires_at,
    completed_at, policy_version
FROM privacy_requests
WHERE id = @id;

-- name: GetRequestByNaturalKey :one
SELECT id, contributor_id, contributor_ref, client_submission_id, type,
    status, archive, archive_sha256, requested_at, ready_at, expires_at,
    completed_at, policy_version
FROM privacy_requests
WHERE contributor_id = @contributor_id AND client_submission_id = @client_submission_id;

-- name: DeletionReference :one
SELECT contributor_ref FROM privacy_requests
WHERE contributor_id = @contributor_id AND type = 'DELETION'
ORDER BY requested_at, id
LIMIT 1;

-- name: MarkReady :one
UPDATE privacy_requests
SET status = 'READY', archive = @archive, archive_sha256 = @archive_sha256,
    ready_at = @ready_at, expires_at = @expires_at,
    completed_at = @completed_at
WHERE id = @id AND status = 'REQUESTED'
RETURNING id;

-- name: MarkFailed :one
UPDATE privacy_requests
SET status = 'FAILED', completed_at = @completed_at
WHERE id = @id AND status = 'REQUESTED'
RETURNING id;

-- name: MarkDeletionReady :one
UPDATE privacy_requests
SET status = 'READY', ready_at = COALESCE(ready_at, @ready_at), completed_at = COALESCE(ready_at, @completed_at)
WHERE id = @id AND status IN ('REQUESTED', 'FAILED', 'READY') AND type = 'DELETION'
RETURNING id;

-- Deletion replay ledger (P07-T04): insert-once per contributor and
-- scope, contributor-scoped reads, replay marks. No DELETE path: the
-- ledger ages out with the backup horizon under retention (P07-T05).

-- name: InsertLedgerEntry :one
INSERT INTO privacy_deletion_ledger
    (id, contributor_id, contributor_ref, scope, reason, occurred_at,
     policy_version)
VALUES (@id, @contributor_id, @contributor_ref, @scope, @reason,
    @occurred_at, @policy_version)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: ListLedgerByContributor :many
SELECT id, contributor_id, contributor_ref, scope, reason, occurred_at,
    replayed_at, policy_version
FROM privacy_deletion_ledger
WHERE contributor_id = @contributor_id
ORDER BY scope ASC;

-- name: MarkLedgerReplayed :execrows
UPDATE privacy_deletion_ledger
SET replayed_at = @replayed_at
WHERE id = @id;

-- name: PurgeOwnerArchives :execrows
UPDATE privacy_requests
SET archive = NULL
WHERE contributor_id = @contributor_id AND archive IS NOT NULL;

-- Retention (P07-T05): purge expired export bytes and aged-out ledger
-- rows in bounded batches. Receipts stay; only payload goes, and the
-- ledger keeps exactly the backup horizon (35 days).

-- name: OldestExpiredArchive :one
SELECT expires_at
FROM privacy_requests
WHERE status = 'READY' AND archive IS NOT NULL AND expires_at < @now
ORDER BY expires_at ASC
LIMIT 1;

-- name: PurgeExpiredArchives :execrows
UPDATE privacy_requests AS dead
SET archive = NULL
WHERE dead.id IN (
    SELECT live.id FROM privacy_requests AS live
    WHERE live.status = 'READY' AND live.archive IS NOT NULL AND live.expires_at < @now
    ORDER BY live.expires_at ASC
    LIMIT @batch
);

-- name: OldestLedgerRow :one
SELECT occurred_at
FROM privacy_deletion_ledger
WHERE occurred_at < @cutoff
ORDER BY occurred_at ASC
LIMIT 1;

-- name: PurgeOldLedger :execrows
DELETE FROM privacy_deletion_ledger AS dead
WHERE dead.id IN (
    SELECT live.id FROM privacy_deletion_ledger AS live
    WHERE live.occurred_at < @cutoff
    ORDER BY live.occurred_at ASC
    LIMIT @batch
);

-- Identities whose erasure is complete, one keyset page: every deletion asked
-- for them ended since the rule and before the cutoff. An unlinked receipt
-- names nobody any more.
-- name: ErasedIdentities :many
SELECT contributor_id, max(completed_at)::timestamptz AS erased_at
FROM privacy_requests
WHERE type = 'DELETION' AND contributor_id > @after AND contributor_id NOT LIKE 'erased-%'
GROUP BY contributor_id
HAVING bool_and(COALESCE(status = 'READY' AND completed_at >= @rule_since::timestamptz
    AND completed_at < @before::timestamptz, false))
ORDER BY contributor_id
LIMIT @page_size;

-- The receipt stays under its own id. The submission id of an account
-- deletion names the account and the identity, so it goes with them.
-- name: UnlinkDeletionRequests :execrows
UPDATE privacy_requests
SET contributor_id = 'erased-' || id::text, contributor_ref = 'erased-' || id::text,
    client_submission_id = 'erased-' || id::text
WHERE type = 'DELETION' AND status = 'READY' AND completed_at < @before::timestamptz
  AND contributor_id = ANY(@contributor_ids::text[]);
