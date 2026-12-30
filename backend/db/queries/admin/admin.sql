-- Owned by admin. Sessions keep a deterministic lookup digest plus a salted
-- hash; login counters are locked before evaluation; mutations store only a
-- request hash and their safe outcome. Audit rows are append-only.

-- name: InsertSession :exec
INSERT INTO admin_sessions
    (id, token_lookup, token_salt, token_hash, csrf_salt, csrf_hash,
     key_fingerprint, created_at, last_seen_at, expires_at, member_id)
VALUES (@id, @token_lookup, @token_salt, @token_hash, @csrf_salt, @csrf_hash,
    @key_fingerprint, @created_at, @last_seen_at, @expires_at, sqlc.narg('member_id')::uuid);

-- The person and their permissions are read with the session on every request
-- (B-BR-BO-02). A session whose person may not work returns no row, and the
-- refused request does not count as activity.
-- name: TouchSession :one
WITH touched AS (
    UPDATE admin_sessions s
    SET last_seen_at = @now
    WHERE s.token_lookup = @token_lookup
      AND s.revoked_at IS NULL
      AND s.expires_at > @now
      AND s.last_seen_at > @idle_cutoff
      AND (s.member_id IS NULL OR EXISTS (
          SELECT 1 FROM backoffice_members b
          WHERE b.id = s.member_id AND b.state = 'ACTIVE'
            AND (b.access_until IS NULL OR b.access_until > @now)))
    RETURNING s.*
)
SELECT t.id, t.token_salt, t.token_hash, t.csrf_salt, t.csrf_hash, t.key_fingerprint,
    t.created_at, t.last_seen_at, t.expires_at, t.member_id,
    COALESCE(m.name, '')::text AS member_name,
    ARRAY(SELECT DISTINCT p FROM backoffice_member_roles mr
          JOIN backoffice_roles r ON r.id = mr.role_id AND r.archived_at IS NULL,
          unnest(r.permissions) AS p
          WHERE mr.member_id = t.member_id)::text[] AS permissions
FROM touched t
LEFT JOIN backoffice_members m ON m.id = t.member_id;

-- name: RevokeSession :execrows
UPDATE admin_sessions SET revoked_at = @now
WHERE id = @id AND revoked_at IS NULL;

-- A login ends the session that the same browser held (B-BR-ADM-05).
-- name: RevokeReplacedSession :exec
UPDATE admin_sessions SET revoked_at = @now
WHERE token_lookup = @token_lookup AND revoked_at IS NULL;

-- name: RevokeAllSessions :execrows
UPDATE admin_sessions SET revoked_at = @now
WHERE revoked_at IS NULL;

-- name: LockLoginWindow :one
INSERT INTO admin_login_attempts (scope, subject, window_start, failures)
VALUES (@scope, @subject, @window_start, 0)
ON CONFLICT (scope, subject, window_start)
DO UPDATE SET failures = admin_login_attempts.failures
RETURNING failures, blocked_until;

-- name: AddLoginFailure :exec
UPDATE admin_login_attempts SET failures = failures + 1
WHERE scope = @scope AND subject = @subject AND window_start = @window_start;

-- name: SumLoginFailures :one
SELECT COALESCE(sum(failures), 0)::int AS failures,
       COALESCE(min(window_start), @since::timestamptz)::timestamptz AS oldest
FROM admin_login_attempts
WHERE scope = @scope AND subject = @subject
  AND window_start > @since::timestamptz AND failures > 0;

-- Only a complete login writes this action. The index on (action, at) bounds
-- the read.
-- name: AddressLoggedInSince :one
SELECT EXISTS (
    SELECT 1 FROM admin_audit_events
    WHERE action = 'admin.login' AND at > @since::timestamptz
      AND client_ip_hash = @client_ip_hash
);

-- name: BlockLoginWindow :exec
UPDATE admin_login_attempts SET blocked_until = @blocked_until
WHERE scope = @scope AND subject = @subject AND window_start = @window_start;

-- name: InsertAudit :exec
INSERT INTO admin_audit_events
    (session_id, action, target_type, target_id, reason, before, after,
     request_id, client_ip_hash)
VALUES (@session_id, @action, @target_type, @target_id, @reason,
    sqlc.narg('before')::jsonb, sqlc.narg('after')::jsonb,
    @request_id, @client_ip_hash);

-- name: ReserveMutation :one
INSERT INTO admin_idempotency (session_id, key, action, request_hash)
VALUES (@session_id, @key, @action, @request_hash)
ON CONFLICT (session_id, key) DO NOTHING
RETURNING session_id, key, action, request_hash, response_code, response_body,
    created_at;

-- name: LockMutation :one
SELECT session_id, key, action, request_hash, response_code, response_body,
    created_at
FROM admin_idempotency
WHERE session_id = @session_id AND key = @key
FOR UPDATE;

-- name: CompleteMutation :exec
UPDATE admin_idempotency
SET response_code = @response_code, response_body = @response_body
WHERE session_id = @session_id AND key = @key AND response_code IS NULL;

-- name: DeleteMutation :exec
DELETE FROM admin_idempotency WHERE session_id = @session_id AND key = @key;

-- Only its own session can ask for a stored answer again (B-BR-ADM-12).
-- name: PurgeCommandAnswers :one
WITH due AS (
    SELECT i.session_id, i.key, s.expires_at
    FROM admin_idempotency i JOIN admin_sessions s ON s.id = i.session_id
    WHERE s.expires_at < @expired_before
    ORDER BY s.expires_at, i.created_at, i.key
    LIMIT @batch
    FOR UPDATE OF i SKIP LOCKED
), gone AS (
    DELETE FROM admin_idempotency i USING due
    WHERE i.session_id = due.session_id AND i.key = due.key
    RETURNING i.key
)
SELECT (SELECT count(*) FROM gone) AS purged,
       (SELECT min(due.expires_at) FROM due)::timestamptz AS oldest;

-- name: LockAccount :one
SELECT id, alias, status, created_at FROM accounts
WHERE id = @id FOR UPDATE;

-- name: GetAccount :one
SELECT id, alias, display_name, status, created_at FROM accounts
WHERE id = @id;

-- name: SearchAccounts :many
SELECT a.id, a.alias, a.display_name, a.status, a.created_at
FROM accounts a
WHERE a.id = sqlc.narg('id')::uuid
   OR a.alias = sqlc.arg('query')::text
   OR (char_length(sqlc.arg('query')::text) >= 3
       AND a.alias LIKE sqlc.arg('prefix')::text ESCAPE '\')
   OR a.id IN (
       SELECT account_id FROM account_addresses
       WHERE address_hash = sqlc.arg('address_hash')::text
   )
ORDER BY a.alias, a.id
LIMIT 20;

-- name: AccountPaidSummary :one
SELECT count(*)::int AS paid_active, max(p.valid_until)::timestamptz AS paid_until
FROM subscription_purchases p
JOIN accounts a ON a.id = p.account_id AND a.status = 'active'
WHERE p.account_id = sqlc.arg('account_id')::uuid
  AND NOT p.retired AND NOT p.refresh_required
  AND p.state IN ('ACTIVE', 'CANCELED', 'GRACE')
  AND isfinite(p.valid_until) AND p.valid_until > statement_timestamp()
  AND p.verified_at <= statement_timestamp()
  AND p.verified_at > statement_timestamp() - interval '15 minutes';

-- name: ListAuditEvents :many
SELECT e.id, e.at, e.session_id, e.action, e.target_type, e.target_id, e.reason, e.before, e.after,
    e.request_id, e.client_ip_hash, s.member_id, COALESCE(m.name, '')::text AS member_name
FROM admin_audit_events e
LEFT JOIN admin_sessions s ON s.id = e.session_id
LEFT JOIN backoffice_members m ON m.id = s.member_id
WHERE (sqlc.narg('action')::text IS NULL OR e.action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_id')::text IS NULL OR e.target_id = sqlc.narg('target_id')::text)
  AND (sqlc.narg('member_id')::uuid IS NULL OR s.member_id = sqlc.narg('member_id')::uuid)
  AND (NOT @by_owner::boolean OR (s.id IS NOT NULL AND s.member_id IS NULL))
  AND (sqlc.narg('before_at')::timestamptz IS NULL OR
       (e.at, e.id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::bigint))
ORDER BY e.at DESC, e.id DESC
LIMIT @row_limit;

-- name: LockFreshOperatorSession :one
SELECT id FROM admin_sessions
WHERE id=sqlc.arg('session_id')::uuid AND revoked_at IS NULL
 AND created_at<=clock_timestamp() AND created_at>clock_timestamp()-interval '15 minutes'
 AND last_seen_at>clock_timestamp()-interval '30 minutes' AND expires_at>clock_timestamp()
FOR UPDATE;

-- name: ListAccounts :many
WITH directory AS (
    SELECT a.id, a.alias, a.display_name, a.status, a.created_at,
           (a.status = 'active' AND EXISTS (
               SELECT 1 FROM entitlement_grants g
               WHERE g.account_id = a.id AND g.state = 'ACTIVE'
                 AND g.policy_version = sqlc.arg('policy_version')::integer
                 AND g.start_at <= statement_timestamp()
                 AND (g.end_at IS NULL OR g.end_at > statement_timestamp())
           ))::boolean AS granted,
           (a.status = 'active' AND EXISTS (
               SELECT 1 FROM subscription_purchases p
               WHERE p.account_id = a.id
                 AND NOT p.retired AND NOT p.refresh_required
                 AND p.state IN ('ACTIVE', 'CANCELED', 'GRACE')
                 AND isfinite(p.valid_until) AND p.valid_until > statement_timestamp()
                 AND p.verified_at <= statement_timestamp()
                 AND p.verified_at > statement_timestamp() - interval '15 minutes'
           ))::boolean AS paid
    FROM accounts a
    WHERE (sqlc.arg('status')::text = '' OR a.status = sqlc.arg('status')::text)
      AND (sqlc.narg('before_created')::timestamptz IS NULL OR
           (a.created_at, a.id) < (sqlc.narg('before_created')::timestamptz, sqlc.narg('before_id')::uuid))
      AND (sqlc.arg('query')::text = ''
           OR a.id = sqlc.narg('id')::uuid
           OR a.alias ILIKE sqlc.arg('prefix')::text ESCAPE '\'
           OR a.display_name ILIKE sqlc.arg('prefix')::text ESCAPE '\'
           OR a.id IN (SELECT ad.account_id FROM account_addresses ad
                       WHERE ad.address_hash = sqlc.arg('address_hash')::text))
)
SELECT id, alias, display_name, status, created_at, granted, paid
FROM directory
WHERE sqlc.arg('access')::text = ''
   OR (sqlc.arg('access')::text = 'paid' AND paid)
   OR (sqlc.arg('access')::text = 'granted' AND granted)
   OR (sqlc.arg('access')::text = 'none' AND NOT paid AND NOT granted)
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: LockGrantOperator :one
SELECT id FROM admin_sessions
WHERE id = sqlc.arg('session_id')::uuid AND revoked_at IS NULL
  AND created_at <= clock_timestamp() AND expires_at > clock_timestamp()
  AND last_seen_at > clock_timestamp() - interval '30 minutes'
FOR UPDATE;
