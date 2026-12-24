-- Ownership joins are reviewed module ports: rules check station existence
-- via directory_stations without importing adapters.
-- name: RuleStation :one
SELECT id FROM directory_stations WHERE id=$1;

-- name: GetRule :one
SELECT payload,revision,content_revision,enabled,deleted FROM alert_rules WHERE account_id=$1 AND rule_id=$2 FOR UPDATE;

-- Evaluation reads without a row lock and locks only to write (B-BR-PR37).
-- name: ReadRule :one
SELECT payload,revision,content_revision,enabled,deleted FROM alert_rules WHERE account_id=$1 AND rule_id=$2;

-- name: CountRules :one
SELECT count(*) FROM alert_rules WHERE account_id=$1 AND NOT deleted;

-- name: SaveRule :one
INSERT INTO alert_rules(account_id,rule_id,payload,enabled)
VALUES(sqlc.arg(account_id)::uuid,sqlc.arg(rule_id)::uuid,sqlc.arg(payload)::jsonb,sqlc.arg(enabled)::boolean)
ON CONFLICT(account_id,rule_id) DO UPDATE SET payload=EXCLUDED.payload,enabled=EXCLUDED.enabled,revision=alert_rules.revision+1,content_revision=alert_rules.revision+1,updated_at=clock_timestamp()
WHERE NOT alert_rules.deleted
RETURNING revision,enabled;

-- name: SetRuleEnabled :one
UPDATE alert_rules SET enabled=sqlc.arg(enabled)::boolean,revision=revision+1,updated_at=clock_timestamp()
WHERE account_id=sqlc.arg(account_id)::uuid AND rule_id=sqlc.arg(rule_id)::uuid AND NOT deleted RETURNING revision;

-- name: DeleteRule :one
UPDATE alert_rules SET deleted=true,revision=revision+1,updated_at=clock_timestamp()
WHERE account_id=$1 AND rule_id=$2 AND NOT deleted RETURNING revision;

-- name: GetAlertOperation :one
SELECT payload_hash,receipt FROM alert_operations WHERE account_id=$1 AND operation_id=$2;

-- name: SaveAlertOperation :exec
INSERT INTO alert_operations(account_id,operation_id,payload_hash,receipt) VALUES($1,$2,$3,$4);

-- Delivered items only (B-BR-PR34).
-- name: ListInbox :many
SELECT inbox_id,rule_id,payload,status FROM alert_inbox WHERE account_id=$1 AND dispatched_at IS NOT NULL AND NOT payload ? 'retired' ORDER BY dispatched_at DESC,inbox_id DESC LIMIT $2;

-- name: ListRules :many
SELECT rule_id,revision,enabled,payload FROM alert_rules WHERE account_id=$1 AND NOT deleted ORDER BY rule_id;

-- Due candidates, read without locks: each is then settled in its own
-- transaction, locking account, rule and inbox item in that order (B-BR-PR33).
-- name: DueInbox :many
SELECT account_id,inbox_id,rule_id,payload,created_at FROM alert_inbox
WHERE status='evaluated' AND due_at<=sqlc.arg(now)::timestamptz
 AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id=alert_inbox.account_id AND a.status='deleted')
ORDER BY due_at,inbox_id LIMIT sqlc.arg(row_limit)::int;

-- name: LockDueInbox :one
SELECT account_id,inbox_id,rule_id,payload,created_at FROM alert_inbox
WHERE account_id=$1 AND inbox_id=$2 AND status='evaluated' AND due_at<=sqlc.arg(now)::timestamptz FOR UPDATE SKIP LOCKED;

-- name: MarkInbox :execrows
UPDATE alert_inbox SET status=$3,payload=$4,dispatched_at=sqlc.narg(dispatched_at) WHERE account_id=$1 AND inbox_id=$2 AND status='evaluated';

-- name: DeferInbox :execrows
UPDATE alert_inbox SET due_at=$3 WHERE account_id=$1 AND inbox_id=$2 AND status='evaluated';

-- name: MarkInboxSent :execrows
UPDATE alert_inbox SET status='sent',payload=$3 WHERE account_id=$1 AND inbox_id=$2 AND status='dispatched';

-- name: LastDispatch :one
SELECT MAX(dispatched_at)::timestamptz FROM alert_inbox WHERE account_id=$1 AND rule_id=$2 AND dispatched_at IS NOT NULL;

-- name: EnrollPushToken :exec
INSERT INTO alert_push_tokens(account_id,token,revoked_at) VALUES($1,$2,NULL) ON CONFLICT(account_id,token) DO UPDATE SET revoked_at=NULL;

-- name: RevokePushToken :execrows
UPDATE alert_push_tokens SET revoked_at=clock_timestamp() WHERE account_id=$1 AND token=$2 AND revoked_at IS NULL;

-- name: GetPushToken :one
SELECT revoked_at FROM alert_push_tokens WHERE account_id=$1 AND token=$2;

-- name: GetInboxRow :one
SELECT rule_id,payload,status FROM alert_inbox WHERE account_id=$1 AND inbox_id=$2 FOR UPDATE;

-- The public current price of each station (B-BR-PR28) with the baseline of a
-- change predicate (B-BR-PR31) in the same pass. baseline_hours 0 reads none.
-- name: CommunityPrices :many
SELECT p.station_id, p.qualifier_key, p.amount_milli_brl::bigint AS amount_milli_brl, o.id AS observation_id, o.received_at AS priced_at, p.expires_at,
 COALESCE(low.amount_milli_brl,0)::bigint AS baseline_milli_brl, b.received_at AS baseline_at
FROM community_current_prices p
JOIN community_observations o ON o.id=p.representative_observation_id
LEFT JOIN LATERAL (
 SELECT h.received_at FROM community_observations h
 WHERE sqlc.arg(baseline_hours)::int>0 AND h.station_id=p.station_id AND h.fuel_product=p.fuel_product AND h.unit=p.unit
  AND h.condition_kind=p.condition_kind AND h.qualifier_key=p.qualifier_key
  AND h.received_at<=o.received_at-make_interval(hours => sqlc.arg(baseline_hours)::int)
  AND h.received_at>=o.received_at-make_interval(hours => sqlc.arg(baseline_hours)::int+sqlc.arg(slack_hours)::int)
  AND h.hidden_at IS NULL AND h.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=h.id ORDER BY d.sequence DESC LIMIT 1)='VALIDATED'
  AND NOT EXISTS (SELECT 1 FROM community_observations x WHERE x.contributor_ref=h.contributor_ref AND x.supersedes_id=h.id)
  AND NOT EXISTS (SELECT 1 FROM trust_current t WHERE t.contributor_ref=h.contributor_ref AND t.tier='BLOCKED')
 ORDER BY h.received_at DESC,h.id LIMIT 1
) b ON true
LEFT JOIN LATERAL (
 SELECT min(h.amount_milli_brl)::bigint AS amount_milli_brl FROM community_observations h
 WHERE b.received_at IS NOT NULL AND h.station_id=p.station_id AND h.fuel_product=p.fuel_product AND h.unit=p.unit
  AND h.condition_kind=p.condition_kind AND h.qualifier_key=p.qualifier_key
  AND h.received_at<=b.received_at
  AND h.received_at>=b.received_at-make_interval(hours => sqlc.arg(window_hours)::int)
  AND h.hidden_at IS NULL AND h.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=h.id ORDER BY d.sequence DESC LIMIT 1)='VALIDATED'
  AND NOT EXISTS (SELECT 1 FROM community_observations x WHERE x.contributor_ref=h.contributor_ref AND x.supersedes_id=h.id)
  AND NOT EXISTS (SELECT 1 FROM trust_current t WHERE t.contributor_ref=h.contributor_ref AND t.tier='BLOCKED')
) low ON true
WHERE p.station_id=ANY(sqlc.arg(stations)::uuid[]) AND p.fuel_product=sqlc.arg(fuel_product) AND p.unit=sqlc.arg(unit) AND p.condition_kind=sqlc.arg(condition_kind)
 AND p.availability='AVAILABLE' AND p.amount_milli_brl IS NOT NULL
 AND p.anchor_received_at<=sqlc.arg(now)::timestamptz AND p.expires_at>sqlc.arg(now)::timestamptz
 AND o.hidden_at IS NULL AND o.deleted_at IS NULL
 AND COALESCE((SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=o.id ORDER BY d.sequence DESC LIMIT 1),'')<>'REJECTED'
 AND NOT EXISTS (SELECT 1 FROM community_observations x WHERE x.contributor_ref=o.contributor_ref AND x.supersedes_id=o.id)
ORDER BY p.station_id,p.qualifier_key LIMIT sqlc.arg(row_limit)::int;

-- The newest price of each station in a current published revision, with the
-- baseline collected baseline_days before it. baseline_days 0 reads none.
-- name: OfficialPrices :many
SELECT s.id AS station_id, cur.id AS price_id, cur.amount_milli_brl, cur.collected_on,
 COALESCE(base.amount_milli_brl,0)::bigint AS baseline_milli_brl, base.collected_on AS baseline_on
FROM directory_stations s
CROSS JOIN LATERAL (
 SELECT p.id,p.amount_milli_brl,p.collected_on FROM official_station_prices p
 JOIN official_current_revisions c ON c.revision_id=p.revision_id
 JOIN official_revisions r ON r.id=c.revision_id AND r.status='published'
 WHERE p.station_id=s.id AND p.fuel_product=sqlc.arg(fuel_product) AND p.unit=sqlc.arg(unit)
  AND p.collected_on>=sqlc.arg(since)::date AND p.collected_on<=sqlc.arg(today)::date
 ORDER BY p.collected_on DESC,p.id LIMIT 1
) cur
LEFT JOIN LATERAL (
 SELECT p.amount_milli_brl,p.collected_on FROM official_station_prices p
 JOIN official_current_revisions c ON c.revision_id=p.revision_id
 JOIN official_revisions r ON r.id=c.revision_id AND r.status='published'
 WHERE sqlc.arg(baseline_days)::int>0 AND p.station_id=s.id AND p.fuel_product=sqlc.arg(fuel_product) AND p.unit=sqlc.arg(unit)
  AND p.collected_on<=cur.collected_on-sqlc.arg(baseline_days)::int
  AND p.collected_on>=cur.collected_on-sqlc.arg(baseline_days)::int-sqlc.arg(slack_days)::int
 ORDER BY p.collected_on DESC,p.id LIMIT 1
) base ON true
WHERE s.id=ANY(sqlc.arg(stations)::uuid[])
ORDER BY s.id;

-- name: InsertInboxCandidate :execrows
INSERT INTO alert_inbox(account_id,inbox_id,rule_id,payload,status,created_at,due_at)
VALUES(sqlc.arg(account_id),sqlc.arg(inbox_id),sqlc.arg(rule_id),sqlc.arg(payload),'evaluated',sqlc.arg(now)::timestamptz,sqlc.arg(now)::timestamptz)
ON CONFLICT(account_id,inbox_id) DO UPDATE SET status='evaluated',payload=EXCLUDED.payload,created_at=EXCLUDED.created_at,due_at=EXCLUDED.due_at
WHERE alert_inbox.status='dropped';

-- What the rule already said (B-BR-PR33): every official item and the latest
-- community item of each price series and amount, with the last delivery of
-- that series and amount by any item. Retention bounds it to 30 days.
-- name: RuleItems :many
SELECT DISTINCT ON (COALESCE(payload->>'series',inbox_id::text),payload->>'milli') inbox_id,status,payload,dispatched_at,
 (max(dispatched_at) OVER same)::timestamptz AS delivered_at,
 (max((payload->>'seen')::timestamptz) FILTER (WHERE dispatched_at IS NOT NULL) OVER same)::timestamptz AS delivered_seen
FROM alert_inbox
WHERE account_id=$1 AND rule_id=$2
WINDOW same AS (PARTITION BY COALESCE(payload->>'series',inbox_id::text),payload->>'milli')
ORDER BY COALESCE(payload->>'series',inbox_id::text),payload->>'milli',created_at DESC,inbox_id DESC;

-- name: PatchInbox :exec
UPDATE alert_inbox SET payload=payload||sqlc.arg(patch)::jsonb WHERE account_id=sqlc.arg(account_id)::uuid AND inbox_id=sqlc.arg(inbox_id)::uuid;

-- Whether reports of the amount followed each other without a gap longer than
-- the consensus window since the given one.
-- name: PriceStayedCurrent :one
WITH seen AS (
 SELECT sqlc.arg(since)::timestamptz AS at
 UNION ALL
 SELECT h.received_at FROM community_observations h
 WHERE h.station_id=sqlc.arg(station_id)::uuid AND h.fuel_product=sqlc.arg(fuel_product) AND h.unit=sqlc.arg(unit)
  AND h.condition_kind=sqlc.arg(condition_kind) AND h.qualifier_key=sqlc.arg(qualifier_key) AND h.amount_milli_brl=sqlc.arg(amount_milli_brl)
  AND h.received_at>sqlc.arg(since)::timestamptz AND h.received_at<=sqlc.arg(now)::timestamptz
  AND h.hidden_at IS NULL AND h.deleted_at IS NULL
  AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=h.id ORDER BY d.sequence DESC LIMIT 1)='VALIDATED'
  AND NOT EXISTS (SELECT 1 FROM trust_current t WHERE t.contributor_ref=h.contributor_ref AND t.tier='BLOCKED')
)
SELECT COALESCE(bool_and(COALESCE(g.gap<=make_interval(hours => sqlc.arg(window_hours)::int),true)),true)::boolean
FROM (SELECT at-lag(at) OVER (ORDER BY at) AS gap FROM seen) g;

-- name: EraseAlertRules :exec
UPDATE alert_rules SET payload='{}',deleted=true,revision=revision+1,updated_at=clock_timestamp() WHERE account_id=$1 AND (NOT deleted OR payload<>'{}');

-- name: EraseAlertInbox :exec
DELETE FROM alert_inbox WHERE account_id=$1;

-- name: PurgeAlertOperations :exec
DELETE FROM alert_operations WHERE account_id=$1;

-- The owner's erasure takes the account first and alone, so no rule change,
-- evaluation or dispatch of the account runs inside it (B-BR-PR33).
-- name: LockAccount :one
SELECT id FROM accounts WHERE id=$1 FOR NO KEY UPDATE;

-- Writers share the account row while they insert, so nothing is accepted once
-- the deletion is committed (B-BR-PR12a). Share mode: it is taken after the
-- entitlement check, which already holds the row for update.
-- name: LockLiveAccount :one
SELECT id FROM accounts WHERE id=$1 AND status<>'deleted' FOR SHARE;

-- name: PurgeAlertPushTokens :exec
DELETE FROM alert_push_tokens WHERE account_id=$1;

-- The batch erasure is irreversible: it starts only on a deleted account and
-- holds the row, so the status cannot change under it.
-- name: LockDeletedAccount :one
SELECT id FROM accounts WHERE id=$1 AND status='deleted' FOR SHARE;

-- The account erasure worker removes one bounded batch of each kind per
-- transaction.
-- name: EraseAlertRulesBatch :execrows
UPDATE alert_rules SET payload='{}',deleted=true,revision=revision+1,updated_at=clock_timestamp()
WHERE account_id=sqlc.arg(account_id)::uuid AND rule_id IN (
 SELECT r.rule_id FROM alert_rules r WHERE r.account_id=sqlc.arg(account_id)::uuid AND (NOT r.deleted OR r.payload<>'{}') LIMIT sqlc.arg(row_limit)::int);

-- name: EraseAlertInboxBatch :execrows
DELETE FROM alert_inbox WHERE account_id=sqlc.arg(account_id)::uuid AND inbox_id IN (
 SELECT i.inbox_id FROM alert_inbox i WHERE i.account_id=sqlc.arg(account_id)::uuid LIMIT sqlc.arg(row_limit)::int);

-- name: PurgeAlertOperationsBatch :execrows
DELETE FROM alert_operations WHERE account_id=sqlc.arg(account_id)::uuid AND operation_id IN (
 SELECT o.operation_id FROM alert_operations o WHERE o.account_id=sqlc.arg(account_id)::uuid LIMIT sqlc.arg(row_limit)::int);

-- name: PurgeAlertPushTokensBatch :execrows
DELETE FROM alert_push_tokens WHERE account_id=sqlc.arg(account_id)::uuid AND token IN (
 SELECT k.token FROM alert_push_tokens k WHERE k.account_id=sqlc.arg(account_id)::uuid LIMIT sqlc.arg(row_limit)::int);

-- Which of these accounts still hold alert content (counts only upstream).
-- name: AlertContentAccounts :many
SELECT a.id::uuid AS id FROM unnest(sqlc.arg(account_ids)::uuid[]) AS a(id)
WHERE EXISTS (SELECT 1 FROM alert_rules r WHERE r.account_id=a.id AND (NOT r.deleted OR r.payload<>'{}'))
 OR EXISTS (SELECT 1 FROM alert_inbox i WHERE i.account_id=a.id)
 OR EXISTS (SELECT 1 FROM alert_operations o WHERE o.account_id=a.id)
 OR EXISTS (SELECT 1 FROM alert_push_tokens k WHERE k.account_id=a.id);

-- Retention (B-BR-PR34): one batch of the oldest items past the horizon. A
-- delivered community item whose price still stands stays as what was already
-- said: out of the inbox and looked at again one retention later. A deleted
-- account keeps no such marker. The account is shared so that its status holds;
-- an item whose account is busy waits for a later batch, and nothing here ever
-- waits for a lock.
-- name: PurgeInbox :one
WITH doomed AS (
 SELECT i.account_id,i.inbox_id,i.rule_id,i.payload,i.dispatched_at,i.created_at,o.status AS owner_status
 FROM alert_inbox i JOIN accounts o ON o.id=i.account_id
 WHERE i.created_at<=sqlc.arg(cutoff)::timestamptz
 ORDER BY i.created_at LIMIT sqlc.arg(row_limit)::int FOR UPDATE OF i SKIP LOCKED FOR SHARE OF o SKIP LOCKED
), standing AS (
 SELECT d.account_id,d.inbox_id FROM doomed d
 JOIN alert_rules r ON r.account_id=d.account_id AND r.rule_id=d.rule_id AND NOT r.deleted
  AND r.content_revision::text=split_part(d.payload->>'series','|',2)
 WHERE d.owner_status<>'deleted' AND d.dispatched_at IS NOT NULL AND d.payload->>'ended' IS DISTINCT FROM 'true'
  AND ((d.payload->>'until')::timestamptz>sqlc.arg(now)::timestamptz OR EXISTS(
   SELECT 1 FROM community_current_prices p WHERE p.station_id=(d.payload->>'station_id')::uuid
    AND p.fuel_product=d.payload->>'fuel' AND p.unit=d.payload->>'unit' AND p.condition_kind=d.payload->>'condition'
    AND p.qualifier_key=d.payload->>'qualifier' AND p.amount_milli_brl=(d.payload->>'milli')::bigint
    AND p.availability='AVAILABLE' AND p.expires_at>sqlc.arg(now)::timestamptz))
), kept AS (
 UPDATE alert_inbox a SET created_at=sqlc.arg(now)::timestamptz,payload=a.payload||'{"retired":true}'
 FROM standing s WHERE a.account_id=s.account_id AND a.inbox_id=s.inbox_id
), gone AS (
 DELETE FROM alert_inbox a USING doomed d WHERE a.account_id=d.account_id AND a.inbox_id=d.inbox_id
  AND NOT EXISTS(SELECT 1 FROM standing s WHERE s.account_id=d.account_id AND s.inbox_id=d.inbox_id)
)
SELECT count(*) AS purged, min(created_at)::timestamptz AS oldest FROM doomed;

-- Fan-out (B-BR-PR37): one page of the enabled rules of every account.
-- name: ScanRules :many
SELECT account_id,rule_id,payload FROM alert_rules
WHERE enabled AND NOT deleted AND (account_id,rule_id)>(sqlc.arg(after_account)::uuid,sqlc.arg(after_rule)::uuid)
ORDER BY account_id,rule_id LIMIT sqlc.arg(row_limit)::int;

-- The stations of a page that have a current price of any fuel; a rule with
-- none of them has nothing to evaluate. Fuel, source and revision are checked
-- by the evaluation itself. The scalar subqueries keep one index probe per
-- station: written as EXISTS, the planner reads every recent price of the
-- country to hash them, once per page of rules.
-- name: PricedStations :many
SELECT s.id FROM directory_stations s
WHERE s.id=ANY(sqlc.arg(stations)::uuid[]) AND COALESCE(
 (SELECT true FROM community_current_prices p WHERE p.station_id=s.id AND p.availability='AVAILABLE' AND p.expires_at>sqlc.arg(now)::timestamptz LIMIT 1),
 (SELECT true FROM official_station_prices o WHERE o.station_id=s.id AND o.collected_on>=sqlc.arg(since)::date LIMIT 1),
 false);
