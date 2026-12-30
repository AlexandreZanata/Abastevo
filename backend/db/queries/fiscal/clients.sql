-- name: FiscalOwnerMandate :one
SELECT id::text AS assignment_id FROM org_role_assignments
WHERE org_id=sqlc.arg(org_id)::text::uuid AND membership_id=sqlc.arg(owner_id)::text::uuid AND role='OWNER'
 AND scope_type='ORG' AND scope_target=org_id AND ended_at IS NULL
 AND valid_from<=statement_timestamp() AND (valid_to IS NULL OR valid_to>statement_timestamp())
 AND (sqlc.arg(assignment_id)::text='' OR id=NULLIF(sqlc.arg(assignment_id)::text,'')::uuid)
ORDER BY valid_from DESC,id LIMIT 1;

-- name: GrantFiscalClient :exec
INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,establishment_ids,created_at,expires_at)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(owner_id)::text::uuid,
 sqlc.arg(assignment_id)::text::uuid,sqlc.arg(account_id)::text::uuid,sqlc.arg(public_key),sqlc.arg(scopes),
 NULLIF(sqlc.arg(establishment_ids)::text[],'{}')::uuid[],statement_timestamp(),statement_timestamp()+sqlc.arg(days)::integer*interval '24 hours');

-- name: RevokeFiscalClient :execrows
INSERT INTO org_fiscal_client_revocations(org_id,client_id,operation_id)
SELECT org_id,client_id,sqlc.arg(operation_id)::text::uuid FROM org_fiscal_clients
WHERE org_id=sqlc.arg(org_id)::text::uuid AND client_id=sqlc.arg(client_id)::text::uuid
ON CONFLICT DO NOTHING;

-- name: FiscalActiveClients :many
SELECT c.client_id::text AS client_id,c.scopes,coalesce(c.establishment_ids::text[],'{}')::text[] AS establishment_ids,c.public_key,c.created_at,c.expires_at
FROM org_fiscal_clients c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.expires_at>statement_timestamp()
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_client_revocations r WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id))
ORDER BY c.created_at DESC,c.client_id LIMIT 21;

-- name: FiscalClientProof :one
SELECT c.account_id::text AS account_id,c.owner_id::text AS owner_id,c.assignment_id::text AS assignment_id,
 c.scopes,coalesce(c.establishment_ids::text[],'{}')::text[] AS establishment_ids,c.public_key,c.created_at,c.expires_at
FROM org_fiscal_clients c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.client_id=sqlc.arg(client_id)::text::uuid
 AND c.created_at<=statement_timestamp() AND c.expires_at>statement_timestamp()
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_client_revocations r WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id));

-- name: ConfirmFiscalMandate :one
-- After acquiring the authority locks, check the original immutable
-- grant and the exact OWNER assignment at the same database instant.
-- No row means the grant is gone. A false flag means lost authority.
SELECT floor(extract(epoch FROM statement_timestamp()))::bigint AS epoch,
 EXISTS(SELECT 1 FROM org_role_assignments a
   WHERE a.org_id=c.org_id AND a.membership_id=c.owner_id AND a.id=c.assignment_id
    AND a.role='OWNER' AND a.scope_type='ORG' AND a.scope_target=a.org_id AND a.ended_at IS NULL
    AND a.valid_from<=statement_timestamp() AND (a.valid_to IS NULL OR a.valid_to>statement_timestamp())
 ) AS active_owner
FROM org_fiscal_clients c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.client_id=sqlc.arg(client_id)::text::uuid
 AND c.owner_id=sqlc.arg(owner_id)::text::uuid AND c.account_id=sqlc.arg(account_id)::text::uuid
 AND c.assignment_id=sqlc.arg(assignment_id)::text::uuid
 AND c.created_at<=statement_timestamp() AND c.expires_at>statement_timestamp()
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_client_revocations r WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id));

-- name: FiscalClientUsed :one
SELECT used,plan,term_end,observed_from,replays,refusals,quota_exceeded,rate_limited FROM org_fiscal_usage
WHERE org_id=sqlc.arg(org_id)::text::uuid AND term_start=sqlc.arg(term_start);

-- name: RecordFiscalOutcome :one
-- Serialize one outcome per committed proof, including the first refusal
-- or recovery of a new term. Only a new success spends a unit.
INSERT INTO org_fiscal_usage AS u(org_id,term_start,term_end,plan,observed_from,
 used,replays,refusals,quota_exceeded,rate_limited)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(term_start),sqlc.arg(term_end),sqlc.arg(plan),sqlc.arg(observed_from),
 (sqlc.arg(outcome)::text='charged')::integer,
 (sqlc.arg(outcome)::text='replay')::integer,
 (sqlc.arg(outcome)::text IN ('quota','rate','refused'))::integer,
 (sqlc.arg(outcome)::text='quota')::integer,
 (sqlc.arg(outcome)::text='rate')::integer)
ON CONFLICT(org_id,term_start) DO UPDATE SET
 used=u.used+excluded.used,
 observed_from=least(nullif(u.observed_from,0),excluded.observed_from),
 replays=u.replays+excluded.replays,refusals=u.refusals+excluded.refusals,
 quota_exceeded=u.quota_exceeded+excluded.quota_exceeded,
 rate_limited=u.rate_limited+excluded.rate_limited
 WHERE u.used+excluded.used<=sqlc.arg(allowance)::bigint
 AND u.term_end=excluded.term_end AND u.plan=excluded.plan
RETURNING used;

-- name: RecordFiscalRequest :execrows
INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(request_id)::text::uuid,
 sqlc.arg(term_start),sqlc.arg(action),NULLIF(sqlc.arg(operation_id)::text,'')::uuid,sqlc.arg(charged))
ON CONFLICT DO NOTHING;

-- name: FiscalReplayLimited :one
-- The caller holds the organization write lock through receipt insertion.
-- A new client or billing term cannot reset a command's rolling window.
SELECT (EXISTS(SELECT 1 FROM org_fiscal_requests
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND operation_id=sqlc.arg(operation_id)::text::uuid
 AND NOT charged AND recorded_at>statement_timestamp()-interval '1 minute'
 OFFSET 1 LIMIT 1)
 OR EXISTS(SELECT 1 FROM org_fiscal_requests
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND client_id=sqlc.arg(client_id)::text::uuid
 AND NOT charged AND recorded_at>statement_timestamp()-interval '1 minute'
 OFFSET 119 LIMIT 1))::boolean AS limited;

-- name: ReserveFiscalAttempt :one
-- A durable receipt must still block reuse after its temporary row expires.
-- For new attempts read the meter in the same statement. The final upsert
-- still arbitrates concurrent charges under the row lock.
WITH reserved AS (
 INSERT INTO org_fiscal_attempts(org_id,client_id,request_id)
 SELECT sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(request_id)::text::uuid
 WHERE NOT EXISTS (SELECT 1 FROM org_fiscal_requests r
  WHERE r.org_id=sqlc.arg(org_id)::text::uuid AND r.client_id=sqlc.arg(client_id)::text::uuid
   AND r.request_id=sqlc.arg(request_id)::text::uuid)
 ON CONFLICT DO NOTHING
 RETURNING org_id
)
SELECT coalesce(u.used,0)::bigint AS used,
 (u.org_id IS NULL OR (u.term_end=sqlc.arg(term_end)::bigint AND u.plan=sqlc.arg(plan)::text))::boolean AS matched
FROM reserved LEFT JOIN org_fiscal_usage u
 ON u.org_id=reserved.org_id AND u.term_start=sqlc.arg(term_start)::bigint;

-- name: ExpireFiscalAttempts :exec
DELETE FROM org_fiscal_attempts a USING (
 SELECT org_id,client_id,request_id FROM org_fiscal_attempts
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND expires_at<statement_timestamp()
 ORDER BY expires_at LIMIT 32 FOR UPDATE SKIP LOCKED
) old WHERE (a.org_id,a.client_id,a.request_id)=(old.org_id,old.client_id,old.request_id);

-- name: FiscalOperationStatus :one
-- The caller holds the organization lock, so a write in progress has either
-- committed before this statement or has not started.
SELECT statement_timestamp()::timestamptz AS checked_at,coalesce(e.action,'')::text AS action,
 coalesce(e.recorded_at,statement_timestamp())::timestamptz AS recorded_at,
 EXISTS(SELECT 1 FROM org_fiscal_requests r WHERE r.org_id=e.org_id AND r.operation_id=e.operation_id
  AND r.client_id=sqlc.arg(client_id)::text::uuid)::boolean AS same_client,
 -- A panel order owns every child receipt, including the draft and
 -- each settlement. A signed client cannot recover these operations.
 (EXISTS(SELECT 1 FROM org_fiscal_orders o WHERE o.org_id=e.org_id AND o.order_id=e.target_id)
  OR EXISTS(SELECT 1 FROM org_fiscal_cash c WHERE c.org_id=e.org_id AND c.operation_id=e.operation_id
   AND c.kind IN ('SETTLE','WRITE_OFF') AND c.principal_centavos IS NOT NULL))::boolean AS panel_only,
 coalesce((SELECT p.establishment_id::text FROM org_fiscal_entries p WHERE p.org_id=e.org_id AND p.operation_id=coalesce(
   (SELECT c.entry_id FROM org_fiscal_cash c WHERE c.org_id=e.org_id AND c.operation_id=e.operation_id),
   (SELECT s.entry_id FROM org_fiscal_schedules s WHERE s.org_id=e.org_id AND s.operation_id=e.operation_id),
   (SELECT d.sale_id FROM org_fiscal_drafts d WHERE d.org_id=e.org_id AND d.operation_id=e.operation_id),e.operation_id)),'')::text AS establishment_id
FROM (SELECT) asked LEFT JOIN org_audit_events e
 ON e.org_id=sqlc.arg(org_id)::text::uuid AND e.operation_id=sqlc.arg(operation_id)::text::uuid;
