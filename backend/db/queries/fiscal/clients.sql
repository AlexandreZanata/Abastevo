-- name: FiscalOwnerMandate :one
SELECT id::text AS assignment_id FROM org_role_assignments
WHERE org_id=sqlc.arg(org_id)::text::uuid AND membership_id=sqlc.arg(owner_id)::text::uuid AND role='OWNER'
 AND scope_type='ORG' AND scope_target=org_id AND ended_at IS NULL
 AND valid_from<=statement_timestamp() AND (valid_to IS NULL OR valid_to>statement_timestamp())
 AND (sqlc.arg(assignment_id)::text='' OR id=NULLIF(sqlc.arg(assignment_id)::text,'')::uuid)
ORDER BY valid_from DESC,id LIMIT 1;

-- name: GrantFiscalClient :exec
INSERT INTO org_fiscal_clients(org_id,client_id,owner_id,assignment_id,account_id,public_key,scopes,created_at,expires_at)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(owner_id)::text::uuid,
 sqlc.arg(assignment_id)::text::uuid,sqlc.arg(account_id)::text::uuid,sqlc.arg(public_key),sqlc.arg(scopes),
 statement_timestamp(),statement_timestamp()+sqlc.arg(days)::integer*interval '24 hours');

-- name: RevokeFiscalClient :execrows
INSERT INTO org_fiscal_client_revocations(org_id,client_id,operation_id)
SELECT org_id,client_id,sqlc.arg(operation_id)::text::uuid FROM org_fiscal_clients
WHERE org_id=sqlc.arg(org_id)::text::uuid AND client_id=sqlc.arg(client_id)::text::uuid
ON CONFLICT DO NOTHING;

-- name: FiscalActiveClients :many
SELECT c.client_id::text AS client_id,c.scopes,c.public_key,c.created_at,c.expires_at
FROM org_fiscal_clients c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.expires_at>statement_timestamp()
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_client_revocations r WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id))
ORDER BY c.created_at DESC,c.client_id LIMIT 21;

-- name: FiscalClientProof :one
SELECT c.account_id::text AS account_id,c.owner_id::text AS owner_id,c.assignment_id::text AS assignment_id,
 c.scopes,c.public_key,c.created_at,c.expires_at
FROM org_fiscal_clients c
WHERE c.org_id=sqlc.arg(org_id)::text::uuid AND c.client_id=sqlc.arg(client_id)::text::uuid
 AND c.created_at<=statement_timestamp() AND c.expires_at>statement_timestamp()
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_client_revocations r WHERE (r.org_id,r.client_id)=(c.org_id,c.client_id));

-- name: FiscalClientUsed :one
SELECT used,plan,term_end FROM org_fiscal_usage
WHERE org_id=sqlc.arg(org_id)::text::uuid AND term_start=sqlc.arg(term_start);

-- name: ChargeFiscalCall :one
-- PostgreSQL rechecks the predicate under the row lock. Losing a race
-- for the final unit rolls back the business command in the same transaction.
INSERT INTO org_fiscal_usage AS u(org_id,term_start,term_end,plan,used)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(term_start),sqlc.arg(term_end),sqlc.arg(plan),1)
ON CONFLICT(org_id,term_start) DO UPDATE SET used=u.used+1
 WHERE u.used<sqlc.arg(allowance)::bigint AND u.term_end=excluded.term_end AND u.plan=excluded.plan
RETURNING used;

-- name: RecordFiscalRequest :execrows
INSERT INTO org_fiscal_requests(org_id,client_id,request_id,term_start,action,operation_id,charged)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(request_id)::text::uuid,
 sqlc.arg(term_start),sqlc.arg(action),NULLIF(sqlc.arg(operation_id)::text,'')::uuid,sqlc.arg(charged))
ON CONFLICT DO NOTHING;

-- name: FiscalRequestSeen :one
SELECT EXISTS(SELECT 1 FROM org_fiscal_requests WHERE org_id=sqlc.arg(org_id)::text::uuid
 AND client_id=sqlc.arg(client_id)::text::uuid AND request_id=sqlc.arg(request_id)::text::uuid)::boolean AS seen;

-- name: EnsureFiscalReplayTerm :exec
INSERT INTO org_fiscal_usage(org_id,term_start,term_end,plan,used)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(term_start),sqlc.arg(term_end),sqlc.arg(plan),0)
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

-- name: ReserveFiscalAttempt :execrows
INSERT INTO org_fiscal_attempts(org_id,client_id,request_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(client_id)::text::uuid,sqlc.arg(request_id)::text::uuid)
ON CONFLICT DO NOTHING;

-- name: ExpireFiscalAttempts :exec
DELETE FROM org_fiscal_attempts a USING (
 SELECT org_id,client_id,request_id FROM org_fiscal_attempts
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND expires_at<statement_timestamp()
 ORDER BY expires_at LIMIT 32 FOR UPDATE SKIP LOCKED
) old WHERE (a.org_id,a.client_id,a.request_id)=(old.org_id,old.client_id,old.request_id);
