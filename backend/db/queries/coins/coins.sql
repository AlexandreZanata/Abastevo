-- Abastevo Coins (B-BR-COIN-01..20, docs/product/community/coins.md).
-- Lock order of every writer: the account row first, then the visit. Every
-- limit, balance and sequence is read and written under the account lock.
-- Facts of other modules are read here only, never written. A price counts
-- while its latest decision is VALIDATED and nobody hid or deleted it.

-- name: LockOwner :one
SELECT id FROM accounts WHERE id = sqlc.arg(account_id)::uuid AND status = 'active' FOR UPDATE;

-- name: LockSession :one
SELECT id FROM account_session_families
WHERE id = sqlc.arg(family_id)::uuid AND account_id = sqlc.arg(account_id)::uuid
  AND revoked_at IS NULL AND access_expires > clock_timestamp() FOR SHARE;

-- name: LockBinding :one
SELECT contributor_id FROM account_contributor_bindings
WHERE account_id = sqlc.arg(account_id)::uuid AND contributor_id = sqlc.arg(contributor_id)::text FOR SHARE;

-- name: LockSigningKey :one
SELECT k.id FROM identity_keys k JOIN identity_contributors c ON c.id = k.contributor_id
WHERE k.id = sqlc.arg(key_id)::uuid AND c.id = sqlc.arg(contributor_id)::uuid
  AND k.revoked_at IS NULL AND c.status = 'active' FOR SHARE OF k, c;

-- name: TryLockOwner :one
-- Sweeps skip an account that another command holds and return later.
SELECT id FROM accounts WHERE id = sqlc.arg(account_id)::uuid AND status = 'active' FOR UPDATE SKIP LOCKED;

-- name: TryLockAnyOwner :one
SELECT id FROM accounts WHERE id = sqlc.arg(account_id)::uuid AND status <> 'deleted' FOR UPDATE SKIP LOCKED;

-- name: LockAnyOwner :one
-- The team may decide about an account that is suspended as a whole.
SELECT id FROM accounts WHERE id = sqlc.arg(account_id)::uuid AND status <> 'deleted' FOR UPDATE;

-- name: Member :one
SELECT * FROM coin_accounts WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: JoinedContributor :one
-- Only a contributor of a joined, active account gets a presence band on its
-- photo receipt (B-BR-COIN-03).
SELECT EXISTS (
    SELECT 1 FROM account_contributor_bindings b
    JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
    JOIN coin_accounts m ON m.account_id = b.account_id AND m.left_at IS NULL
    WHERE b.contributor_id = sqlc.arg(contributor_id)::text)::boolean AS joined;

-- name: AccountOfContributor :one
SELECT account_id FROM account_contributor_bindings WHERE contributor_id = sqlc.arg(contributor_id)::text;

-- name: Installations :many
-- The data export says when each phone joined, never its digest.
SELECT first_seen_at FROM coin_installations WHERE account_id = sqlc.arg(account_id)::uuid
ORDER BY first_seen_at, installation_digest;

-- name: AccountCreatedAt :one
SELECT created_at FROM accounts WHERE id = sqlc.arg(account_id)::uuid;

-- name: SaveJoin :exec
-- Joining again starts a new period, so a receipt of the time in between
-- never becomes a visit. A repeated join of a joined account keeps its period.
INSERT INTO coin_accounts (account_id, joined_at, terms_version, terms_accepted_at, updated_at)
VALUES (sqlc.arg(account_id)::uuid, sqlc.arg(now)::timestamptz, sqlc.arg(terms_version)::text,
        sqlc.arg(now)::timestamptz, sqlc.arg(now)::timestamptz)
ON CONFLICT (account_id) DO UPDATE SET
    joined_at = CASE WHEN coin_accounts.left_at IS NULL THEN coin_accounts.joined_at ELSE EXCLUDED.joined_at END,
    left_at = NULL,
    terms_accepted_at = CASE WHEN coin_accounts.left_at IS NULL AND coin_accounts.terms_version = EXCLUDED.terms_version
                             THEN coin_accounts.terms_accepted_at ELSE EXCLUDED.terms_accepted_at END,
    terms_version = EXCLUDED.terms_version,
    updated_at = EXCLUDED.updated_at;

-- name: ClaimInstallation :exec
INSERT INTO coin_installations (installation_digest, account_id, first_seen_at)
VALUES (sqlc.arg(installation_digest)::text, sqlc.arg(account_id)::uuid, sqlc.arg(now)::timestamptz)
ON CONFLICT (installation_digest) DO NOTHING;

-- name: InstallationOwner :one
SELECT account_id FROM coin_installations WHERE installation_digest = sqlc.arg(installation_digest)::text;

-- name: SaveLeave :execrows
UPDATE coin_accounts SET left_at = GREATEST(sqlc.arg(now)::timestamptz, joined_at), show_guardian = false,
    updated_at = sqlc.arg(now)::timestamptz
WHERE account_id = sqlc.arg(account_id)::uuid AND left_at IS NULL;

-- name: SaveGuardian :execrows
UPDATE coin_accounts SET show_guardian = sqlc.arg(show_guardian)::boolean, updated_at = sqlc.arg(now)::timestamptz
WHERE account_id = sqlc.arg(account_id)::uuid AND left_at IS NULL;

-- name: SaveSuspension :exec
UPDATE coin_accounts SET suspended_at = sqlc.narg(suspended_at)::timestamptz,
    suspended_until = sqlc.narg(suspended_until)::timestamptz,
    suspension_reason = sqlc.narg(suspension_reason)::text, updated_at = sqlc.arg(now)::timestamptz
WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: AddToBalance :one
UPDATE coin_accounts SET balance = balance + sqlc.arg(coins)::int, updated_at = sqlc.arg(now)::timestamptz
WHERE account_id = sqlc.arg(account_id)::uuid
RETURNING balance;

-- name: InsertLedgerEntry :exec
INSERT INTO coin_ledger (account_id, sequence, kind, coins, balance_after, visit_id, operation_id, offer, premium_until, created_at)
SELECT sqlc.arg(account_id)::uuid, COALESCE(max(l.sequence), 0) + 1, sqlc.arg(kind)::text, sqlc.arg(coins)::int,
       sqlc.arg(balance_after)::int, sqlc.narg(visit_id)::uuid, sqlc.narg(operation_id)::uuid,
       sqlc.narg(offer)::text, sqlc.narg(premium_until)::timestamptz, sqlc.arg(created_at)::timestamptz
FROM coin_ledger l WHERE l.account_id = sqlc.arg(account_id)::uuid;

-- name: LedgerOperation :one
SELECT sequence, coins, balance_after, offer, premium_until, created_at FROM coin_ledger
WHERE account_id = sqlc.arg(account_id)::uuid AND operation_id = sqlc.arg(operation_id)::uuid;

-- name: LedgerPage :many
SELECT sequence, kind, coins, balance_after, visit_id, offer, premium_until, created_at FROM coin_ledger
WHERE account_id = sqlc.arg(account_id)::uuid
  AND (sqlc.arg(before)::bigint = 0 OR sequence < sqlc.arg(before)::bigint)
ORDER BY sequence DESC LIMIT sqlc.arg(row_limit)::int;

-- name: VisitPage :many
SELECT v.id, v.station_id, COALESCE(s.display_name, '')::text AS station_name, v.received_at, v.state, v.coins,
       v.reason, v.review_state, v.release_at, v.closed_at, v.presence, v.external_camera
FROM coin_visits v LEFT JOIN directory_stations s ON s.id = v.station_id
WHERE v.account_id = sqlc.arg(account_id)::uuid
  AND (sqlc.narg(before_at)::timestamptz IS NULL
       OR (v.received_at, v.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY v.received_at DESC, v.id DESC LIMIT sqlc.arg(row_limit)::int;

-- name: VisitTotals :one
SELECT count(*) FILTER (WHERE state = 'CREDITED')::int AS credited_visits,
       count(DISTINCT coin_day) FILTER (WHERE state = 'CREDITED')::int AS credited_days,
       count(*) FILTER (WHERE review_state = 'APPROVED')::int AS approved_visits,
       COALESCE(sum(coins) FILTER (WHERE state = 'PENDING'), 0)::int AS pending_coins,
       count(*) FILTER (WHERE state = 'PENDING')::int AS pending_visits
FROM coin_visits WHERE account_id = sqlc.arg(account_id)::uuid;

-- name: Usage :one
-- Pending and credited visits of one coin week weigh on the limits
-- (B-BR-COIN-09). A NULL station counts none of the station limits.
SELECT count(*) FILTER (WHERE coin_day = sqlc.arg(coin_day)::date)::int AS day_visits,
       count(*) FILTER (WHERE coin_day = sqlc.arg(coin_day)::date
                          AND station_id = sqlc.narg(station_id)::uuid)::int AS station_day_visits,
       count(*) FILTER (WHERE station_id = sqlc.narg(station_id)::uuid)::int AS station_week_visits,
       COALESCE(sum(coins), 0)::int AS week_coins
FROM coin_visits
WHERE account_id = sqlc.arg(account_id)::uuid AND coin_week = sqlc.arg(coin_week)::date
  AND state IN ('PENDING', 'CREDITED');

-- name: ReceiptOfObservation :one
-- The receipt behind one observation, only while the account that owns it had
-- joined when the receipt was issued and did not leave since (B-BR-COIN-01).
-- The receipt of the development preview is not an on-site capture. A review
-- ends when the evidence cleanup starts to delete the photo, whose life begins
-- with the upload and not with the receipt (B-BR-COIN-11). An identity that was
-- another account's when the receipt was issued pays nobody: the binding of
-- today does not say who took the photo. The audit holds whole seconds.
SELECT o.photo_capture_id AS capture_id, o.station_id, m.account_id,
       COALESCE(c.presence_band, 'UNKNOWN')::text AS presence,
       (c.camera_expires_at = c.issued_at + interval '10 minutes')::boolean AS external_camera,
       (SELECT min(x.received_at) FROM community_observations x
        WHERE x.photo_capture_id = o.photo_capture_id)::timestamptz AS received_at,
       (COALESCE((SELECT min(f.deadline_at) FROM evidence_final_outputs f
                  JOIN evidence_objects e ON e.final_key = f.final_key
                  WHERE e.id = o.evidence_id), c.expires_at) - sqlc.arg(cleanup_margin)::interval)::timestamptz AS review_deadline
FROM community_observations o
JOIN community_photo_captures c ON c.id = o.photo_capture_id AND c.contributor_ref = o.contributor_ref
JOIN identity_contributors i ON i.attribution_token = o.contributor_ref
JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
JOIN coin_accounts m ON m.account_id = b.account_id
WHERE o.id = sqlc.arg(observation_id)::uuid
  AND c.policy_version <> 'photo-capture-ui-test-v1'
  AND c.issued_at >= m.joined_at AND m.left_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM account_binding_audit h
      WHERE h.contributor_id = b.contributor_id AND h.account_id <> b.account_id
        AND h.occurred_at + interval '1 second' > c.issued_at);

-- name: InsertVisit :execrows
INSERT INTO coin_visits (id, account_id, capture_id, station_id, received_at, coin_day, coin_week, presence,
    external_camera, state, review_deadline, settle_after, release_at)
VALUES (sqlc.arg(id)::uuid, sqlc.arg(account_id)::uuid, sqlc.arg(capture_id)::uuid, sqlc.arg(station_id)::uuid,
    sqlc.arg(received_at)::timestamptz, sqlc.arg(coin_day)::date, sqlc.arg(coin_week)::date, sqlc.arg(presence)::text,
    sqlc.arg(external_camera)::boolean, 'OPEN', sqlc.arg(review_deadline)::timestamptz,
    sqlc.arg(settle_after)::timestamptz, sqlc.arg(release_at)::timestamptz)
ON CONFLICT (capture_id) DO NOTHING;

-- name: VisitsToSettle :many
SELECT v.id, v.account_id FROM coin_visits v
JOIN accounts a ON a.id = v.account_id AND a.status = 'active'
WHERE v.state = 'OPEN' AND v.settle_after <= sqlc.arg(now)::timestamptz
ORDER BY v.settle_after, v.id LIMIT sqlc.arg(row_limit)::int;

-- name: VisitOwner :one
SELECT account_id FROM coin_visits WHERE id = sqlc.arg(id)::uuid;

-- name: LockVisit :one
SELECT * FROM coin_visits WHERE id = sqlc.arg(id)::uuid AND account_id = sqlc.arg(account_id)::uuid FOR UPDATE;

-- name: VisitPrices :many
SELECT o.fuel_product, o.unit, o.condition_kind, o.qualifier_key, o.amount_milli_brl,
       COALESCE((SELECT s.regional_band = 'DEVIANT' FROM community_observation_signals s
                 WHERE s.observation_id = o.id), false)::boolean AS unusual
FROM community_observations o
WHERE o.photo_capture_id = sqlc.arg(capture_id)::uuid AND o.hidden_at IS NULL AND o.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
       ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
ORDER BY o.id;

-- name: EarlierReports :many
-- Prices that other receipts, or reports without a photo, sent for the
-- station in the days before the visit. A reporter is the account, or the
-- contributor reference when no account is bound.
SELECT o.fuel_product, o.unit, o.condition_kind, o.qualifier_key, o.amount_milli_brl, o.received_at,
       COALESCE(b.account_id::text, o.contributor_ref)::text AS reporter, (b.account_id IS NOT NULL)::boolean AS has_account,
       (o.photo_capture_id IS NOT NULL)::boolean AS has_photo
FROM community_observations o
LEFT JOIN identity_contributors i ON i.attribution_token = o.contributor_ref
LEFT JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
WHERE o.station_id = sqlc.arg(station_id)::uuid
  AND o.received_at < sqlc.arg(received_at)::timestamptz AND o.received_at > sqlc.arg(since)::timestamptz
  AND o.photo_capture_id IS DISTINCT FROM sqlc.arg(capture_id)::uuid
  AND o.hidden_at IS NULL AND o.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
       ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
ORDER BY o.received_at DESC, o.id DESC;

-- name: VisitStanding :one
-- Own station (B-BR-COIN-07), a contributor of the account that community
-- trust blocked, and a photo close to another remembered one (B-BR-COIN-05).
SELECT EXISTS (
        SELECT 1 FROM representation_grants g
        WHERE g.account_id = sqlc.arg(account_id)::uuid AND g.station_id = sqlc.arg(station_id)::uuid
          AND g.status IN ('active', 'suspended'))::boolean AS own_station,
    EXISTS (
        SELECT 1 FROM account_contributor_bindings b
        JOIN identity_contributors i ON i.id::text = b.contributor_id
        JOIN trust_current t ON t.contributor_ref = i.attribution_token
        WHERE b.account_id = sqlc.arg(account_id)::uuid AND t.tier = 'BLOCKED')::boolean AS blocked,
    EXISTS (
        SELECT 1 FROM evidence_objects mine JOIN evidence_objects other
          ON other.bound_capture_id <> mine.bound_capture_id
         AND bit_count((other.dhash # mine.dhash)::bit(64)) <= sqlc.arg(similar_bits)::int
        WHERE mine.id IN (SELECT o.evidence_id FROM community_observations o
                          WHERE o.photo_capture_id = sqlc.arg(capture_id)::uuid)
          AND mine.bound_capture_id = sqlc.arg(capture_id)::uuid)::boolean AS similar_photo;

-- name: OwnStations :many
-- The stations of VisitStanding.own_station, for the wallet (B-BR-COIN-07).
SELECT DISTINCT station_id FROM representation_grants
WHERE account_id = sqlc.arg(account_id)::uuid AND status IN ('active', 'suspended')
ORDER BY station_id LIMIT sqlc.arg(row_limit);

-- name: AccountBlocked :one
SELECT EXISTS (
    SELECT 1 FROM trust_current t
    JOIN identity_contributors i ON i.attribution_token = t.contributor_ref
    JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
    WHERE t.tier = 'BLOCKED' AND b.account_id = sqlc.arg(account_id)::uuid)::boolean AS blocked;

-- name: PhotoStored :one
-- An approval needs the photo that a person could compare (B-BR-COIN-11).
SELECT EXISTS (
    SELECT 1 FROM evidence_objects p JOIN evidence_final_outputs f ON f.final_key = p.final_key AND f.state = 'READY'
    WHERE p.bound_capture_id = sqlc.arg(capture_id)::uuid AND p.final_deleted_at IS NULL
      AND f.deadline_at > sqlc.arg(now)::timestamptz)::boolean AS stored;

-- name: SettlePending :execrows
UPDATE coin_visits SET state = 'PENDING', coins = sqlc.arg(coins)::int, flags = sqlc.arg(flags)::text[],
    review_state = sqlc.arg(review_state)::text, settled_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)::uuid AND state = 'OPEN';

-- name: SettleClosed :execrows
UPDATE coin_visits SET state = 'CLOSED', reason = sqlc.arg(reason)::text, flags = sqlc.arg(flags)::text[],
    settled_at = sqlc.arg(now)::timestamptz, closed_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)::uuid AND state = 'OPEN';

-- name: PendingVisits :many
-- The pending visits that may move now, with every fact of the release rule
-- (B-BR-COIN-11, -12), or one visit when only_visit is set. Visits that must
-- keep waiting are left out, so they never fill a bounded batch.
--   disputed: the team closes a report by closing the moderation case of the
--   price; a report without a case closed after it still holds the coins.
--   confirmed: another joined account near the same station sent the same
--   price later with a photo that nobody questioned.
--   suspended: a stored suspension that has not ended, also when it was stored
--   after the pass read its clock.
WITH blocked_accounts AS MATERIALIZED (
    SELECT DISTINCT b.account_id FROM trust_current t
    JOIN identity_contributors i ON i.attribution_token = t.contributor_ref
    JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
    WHERE t.tier = 'BLOCKED'
), pending AS (
    SELECT v.id, v.account_id, v.review_state, v.flags, v.received_at, v.review_deadline, v.release_at, v.coins,
        (m.suspended_at IS NOT NULL
            AND (m.suspended_until IS NULL OR m.suspended_until > sqlc.arg(now)::timestamptz)) AS suspended,
        v.account_id IN (SELECT x.account_id FROM blocked_accounts x) AS blocked,
        (SELECT count(*) FROM community_observations o
         WHERE o.photo_capture_id = v.capture_id AND o.hidden_at IS NULL AND o.deleted_at IS NULL
           AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
                ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED')::int AS prices_left,
        EXISTS (
            SELECT 1 FROM community_observations o
            JOIN community_disputes r ON r.target_observation_id = o.id
            WHERE o.photo_capture_id = v.capture_id AND o.hidden_at IS NULL AND o.deleted_at IS NULL
              AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
                   ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
              AND r.status = 'OPEN' AND r.reason <> 'PRICE_CHANGED'
              AND NOT EXISTS (
                  SELECT 1 FROM moderation_cases k JOIN moderation_actions x ON x.case_id = k.id
                  WHERE k.target_type = 'OBSERVATION' AND k.target_id = o.id::text
                    AND k.status IN ('RESOLVED', 'REJECTED') AND x.occurred_at >= r.received_at)) AS disputed,
        EXISTS (
            SELECT 1 FROM coin_visits w
            JOIN community_observations theirs ON theirs.photo_capture_id = w.capture_id
            JOIN community_observations own ON own.photo_capture_id = v.capture_id
             AND own.fuel_product = theirs.fuel_product AND own.unit = theirs.unit
             AND own.condition_kind = theirs.condition_kind AND own.qualifier_key = theirs.qualifier_key
             AND own.amount_milli_brl = theirs.amount_milli_brl
            WHERE w.station_id = v.station_id AND w.account_id <> v.account_id AND w.received_at > v.received_at
              AND w.presence = 'NEAR' AND w.state <> 'OPEN' AND w.review_state NOT IN ('REJECTED', 'FRAUD')
              AND (w.reason IS NULL OR w.reason NOT IN ('fraud', 'suspended', 'blocked'))
              AND w.account_id NOT IN (SELECT x.account_id FROM blocked_accounts x)
              AND (w.review_state = 'APPROVED' OR NOT 'similar-photo' = ANY (w.flags))
              AND theirs.hidden_at IS NULL AND theirs.deleted_at IS NULL
              AND own.hidden_at IS NULL AND own.deleted_at IS NULL
              AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = theirs.id
                   ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
              AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = own.id
                   ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED') AS confirmed
    FROM coin_visits v
    JOIN coin_accounts m ON m.account_id = v.account_id
    JOIN accounts a ON a.id = v.account_id AND a.status = 'active'
    WHERE v.state = 'PENDING'
      AND (sqlc.narg(only_visit)::uuid IS NULL OR v.id = sqlc.narg(only_visit)::uuid)
)
SELECT id, account_id, review_state, flags, received_at, review_deadline, release_at, coins, suspended::boolean AS suspended,
       blocked::boolean AS blocked, prices_left, disputed::boolean AS disputed, confirmed::boolean AS confirmed
FROM pending
WHERE prices_left = 0 OR blocked
   OR (review_state = 'WAITING' AND review_deadline <= sqlc.arg(now)::timestamptz)
   OR (review_state <> 'WAITING' AND NOT suspended AND NOT disputed
       AND (confirmed OR release_at <= sqlc.arg(now)::timestamptz))
ORDER BY release_at, id LIMIT sqlc.arg(row_limit)::int;

-- name: EndReview :execrows
UPDATE coin_visits SET review_state = 'EXPIRED'
WHERE id = sqlc.arg(id)::uuid AND state = 'PENDING' AND review_state = 'WAITING';

-- name: CreditVisit :execrows
UPDATE coin_visits SET state = 'CREDITED', closed_at = sqlc.arg(now)::timestamptz,
    confirmed_at = CASE WHEN sqlc.arg(confirmed)::boolean THEN sqlc.arg(now)::timestamptz END
WHERE id = sqlc.arg(id)::uuid AND state = 'PENDING' AND review_state <> 'WAITING';

-- name: CloseVisit :execrows
-- A review that still waited ends without a decision.
UPDATE coin_visits SET state = 'CLOSED', coins = 0, reason = sqlc.arg(reason)::text,
    settled_at = COALESCE(settled_at, sqlc.arg(now)::timestamptz), closed_at = sqlc.arg(now)::timestamptz,
    review_state = CASE WHEN review_state = 'WAITING' THEN 'EXPIRED' ELSE review_state END
WHERE id = sqlc.arg(id)::uuid AND state IN ('OPEN', 'PENDING');

-- name: ApproveVisit :execrows
UPDATE coin_visits SET review_state = 'APPROVED', decided_by = sqlc.arg(decided_by)::text,
    decided_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)::uuid AND state = 'PENDING' AND review_state = 'WAITING';

-- name: RefuseVisit :execrows
UPDATE coin_visits SET state = 'CLOSED', coins = 0, reason = sqlc.arg(reason)::text,
    review_state = sqlc.arg(review_state)::text, decided_by = sqlc.arg(decided_by)::text,
    decided_at = sqlc.arg(now)::timestamptz, closed_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id)::uuid AND state = 'PENDING';

-- name: CloseVisitsForFraud :execrows
UPDATE coin_visits SET state = 'CLOSED', coins = 0, reason = 'fraud',
    settled_at = COALESCE(settled_at, sqlc.arg(now)::timestamptz), closed_at = sqlc.arg(now)::timestamptz,
    review_state = CASE WHEN review_state = 'WAITING' THEN 'EXPIRED' ELSE review_state END
WHERE account_id = sqlc.arg(account_id)::uuid AND state IN ('OPEN', 'PENDING');

-- name: ForgetVisits :execrows
-- Only final visits; nothing else changes them, so no account lock is needed.
UPDATE coin_visits SET station_id = NULL, capture_id = NULL
WHERE id IN (
    SELECT v.id FROM coin_visits v
    WHERE v.capture_id IS NOT NULL AND v.state IN ('CREDITED', 'CLOSED')
      AND v.received_at <= sqlc.arg(cutoff)::timestamptz
    ORDER BY v.received_at, v.id LIMIT sqlc.arg(row_limit)::int FOR UPDATE SKIP LOCKED);

-- name: VisitsPastRetention :many
SELECT v.id, v.account_id FROM coin_visits v
WHERE v.state IN ('OPEN', 'PENDING') AND v.received_at <= sqlc.arg(cutoff)::timestamptz
ORDER BY v.received_at, v.id LIMIT sqlc.arg(row_limit)::int;
