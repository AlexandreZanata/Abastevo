-- Team review of Abastevo Coins (B-BR-COIN-11, -13,
-- docs/product/community/coins.md). A review can be decided until its
-- deadline, when the photo expires.

-- name: CountWaitingCoinReviews :one
SELECT count(*) FROM coin_visits WHERE review_state = 'WAITING' AND review_deadline > now();

-- Photos whose time ends before the given moment (B-BR-BO-50). The alert
-- evaluator runs it too, with a login that reads only these two columns.
-- name: CountDueCoinReviews :one
SELECT count(*) FROM coin_visits
WHERE review_state = 'WAITING' AND review_deadline > now() AND review_deadline <= @due_before::timestamptz;

-- name: CoinReviewTimes :one
SELECT min(review_deadline)::timestamptz AS first_photo_until, min(received_at)::timestamptz AS oldest_received_at
FROM coin_visits WHERE review_state = 'WAITING' AND review_deadline > now();

-- name: CoinTotals :one
SELECT (SELECT COALESCE(sum(coins), 0) FROM coin_visits WHERE state = 'PENDING')::bigint AS pending,
    (SELECT COALESCE(sum(coins), 0) FROM coin_ledger WHERE kind = 'EARN')::bigint AS credited,
    (SELECT COALESCE(-sum(coins), 0) FROM coin_ledger WHERE kind = 'REDEEM')::bigint AS exchanged;

-- name: CoinReviews :many
SELECT v.id, v.station_id, s.display_name, COALESCE(s.state, '')::text AS uf, v.received_at, v.review_deadline, v.coins, v.flags, v.presence
FROM coin_visits v JOIN directory_stations s ON s.id = v.station_id
WHERE v.review_state = 'WAITING' AND v.review_deadline > now()
  AND (v.review_deadline, v.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY v.review_deadline, v.id LIMIT @page_limit::int;

-- name: CoinReview :one
SELECT v.id, v.account_id, v.capture_id, v.station_id, COALESCE(s.display_name, '')::text AS display_name, COALESCE(s.state, '')::text AS uf,
    v.received_at, v.review_deadline, v.state, v.coins, COALESCE(v.reason, '')::text AS reason, v.flags, v.presence, v.external_camera,
    v.review_state, v.decided_at, COALESCE(d.alias, '')::text AS public_alias, m.joined_at,
    (SELECT count(*) FROM coin_visits o WHERE o.account_id = v.account_id AND o.review_state = 'APPROVED')::int AS approved_visits,
    (SELECT count(*) FROM coin_visits o WHERE o.account_id = v.account_id AND o.review_state = 'REJECTED')::int AS rejected_visits,
    (SELECT count(*) FROM coin_visits o WHERE o.account_id = v.account_id AND o.review_state = 'FRAUD')::int AS fraud_visits,
    EXISTS (SELECT 1 FROM evidence_objects p JOIN evidence_final_outputs f ON f.final_key = p.final_key AND f.state = 'READY'
            WHERE p.bound_capture_id = v.capture_id AND p.final_deleted_at IS NULL AND f.deadline_at > now()) AS photo_stored
FROM coin_visits v JOIN coin_accounts m ON m.account_id = v.account_id
LEFT JOIN directory_stations s ON s.id = v.station_id
LEFT JOIN community_driver_aliases d ON d.account_id = v.account_id
WHERE v.id = @id AND v.review_state <> 'NONE';

-- Every price the board sent, also one that no longer counts.
-- name: CoinReviewPrices :many
SELECT o.fuel_product, o.unit, o.condition_kind, o.qualifier_key, o.amount_milli_brl,
    (o.hidden_at IS NULL AND o.deleted_at IS NULL AND (
        SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
        ORDER BY d.sequence DESC LIMIT 1) IS NOT DISTINCT FROM 'VALIDATED')::boolean AS counts,
    COALESCE((SELECT g.regional_band = 'DEVIANT' FROM community_observation_signals g WHERE g.observation_id = o.id), false)::boolean AS unusual
FROM community_observations o WHERE o.photo_capture_id = @capture_id::uuid ORDER BY o.fuel_product, o.id;

-- The photo of a pending visit, before the deadline of its review.
-- name: CoinReviewCapture :one
SELECT capture_id FROM coin_visits
WHERE id = @id AND review_state <> 'NONE' AND state = 'PENDING' AND review_deadline > now() AND capture_id IS NOT NULL;

-- name: CoinAccount :one
SELECT m.account_id, m.joined_at, m.left_at, m.terms_version, m.balance, m.suspended_at, m.suspended_until,
    COALESCE(m.suspension_reason, '')::text AS suspension_reason, a.status, COALESCE(d.alias, '')::text AS public_alias,
    v.pending_coins, v.pending, v.credited, v.approved, v.rejected, v.fraud
FROM coin_accounts m JOIN accounts a ON a.id = m.account_id
LEFT JOIN community_driver_aliases d ON d.account_id = m.account_id
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(o.coins) FILTER (WHERE o.state = 'PENDING'), 0)::int AS pending_coins,
        (count(*) FILTER (WHERE o.state = 'PENDING'))::int AS pending, (count(*) FILTER (WHERE o.state = 'CREDITED'))::int AS credited,
        (count(*) FILTER (WHERE o.review_state = 'APPROVED'))::int AS approved, (count(*) FILTER (WHERE o.review_state = 'REJECTED'))::int AS rejected,
        (count(*) FILTER (WHERE o.review_state = 'FRAUD'))::int AS fraud
    FROM coin_visits o WHERE o.account_id = m.account_id
) v
WHERE m.account_id = @account_id;

-- The lock that the coins module takes first, so the earlier suspension in the
-- audit is the one that the command replaced.
-- name: LockCoinAccount :one
SELECT id FROM accounts WHERE id = @account_id AND status <> 'deleted' FOR UPDATE;
