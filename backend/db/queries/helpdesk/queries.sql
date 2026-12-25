-- Helpdesk (B-BR-HELP-01…10). Every owner statement filters by account.
-- Lock order: the account row (FOR SHARE) before any helpdesk row, so that a
-- deletion, which locks the account and then removes them, cannot deadlock.

-- name: LockQuota :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: LockActiveAccount :one
SELECT COALESCE(NULLIF(display_name, ''), alias)::text AS public_name
FROM accounts WHERE id = @id AND status = 'active' FOR SHARE;

-- name: LockSessionFamily :one
SELECT (revoked_at IS NULL)::boolean AS live
FROM account_session_families WHERE id = @id AND account_id = @account_id FOR SHARE;

-- name: ReportByToken :one
SELECT id, request_sha256 FROM helpdesk_reports
WHERE account_id = @account_id AND client_token = @client_token;

-- name: CountOpenReports :one
SELECT count(*) FROM helpdesk_reports
WHERE account_id = @account_id AND status IN ('WAITING_SUPPORT', 'WAITING_USER');

-- name: RecentReports :one
SELECT count(*) AS total, min(created_at)::timestamptz AS oldest FROM helpdesk_reports
WHERE account_id = @account_id AND created_at > @since;

-- name: RecentOwnerMessages :one
SELECT count(*) AS total, min(created_at)::timestamptz AS oldest FROM helpdesk_messages
WHERE account_id = @account_id AND created_at > @since AND author = 'OWNER';

-- name: InsertReport :exec
INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status,
    app_version, os_version, device_model, created_at, status_changed_at, last_message_at)
VALUES (@id, @account_id, @client_token, @request_sha256, @category, @subject, 'WAITING_SUPPORT',
    @app_version, @os_version, @device_model, @now, @now, @now);

-- name: OwnerReport :one
SELECT * FROM helpdesk_reports WHERE id = @id AND account_id = @account_id;

-- name: LockOwnerReport :one
SELECT * FROM helpdesk_reports WHERE id = @id AND account_id = @account_id FOR UPDATE;

-- name: ListReports :many
SELECT * FROM helpdesk_reports
WHERE account_id = @account_id AND (last_message_at, id) < (@after_at::timestamptz, @after_id::uuid)
ORDER BY last_message_at DESC, id DESC
LIMIT @batch;

-- name: MarkReportRead :exec
UPDATE helpdesk_reports SET owner_unread = false
WHERE id = @id AND account_id = @account_id AND owner_unread;

-- name: InsertMessage :exec
INSERT INTO helpdesk_messages (id, report_id, account_id, author, support_subject, client_token,
    request_sha256, body, created_at)
VALUES (@id, @report_id, @account_id, @author, @support_subject, @client_token,
    @request_sha256, @body, @now);

-- name: MessageByToken :one
SELECT report_id, request_sha256 FROM helpdesk_messages
WHERE account_id = @account_id AND client_token = @client_token AND author = 'OWNER';

-- name: RecordMessage :exec
UPDATE helpdesk_reports
SET status = @status, status_changed_at = @status_changed_at, last_message_at = @last_message_at,
    last_message_author = @last_message_author, last_message_preview = @last_message_preview,
    message_count = message_count + 1, owner_unread = @owner_unread
WHERE id = @id;

-- name: SetReportStatus :exec
UPDATE helpdesk_reports
SET status = @status::text, status_changed_at = @now::timestamptz,
    closed_at = CASE WHEN @status::text = 'CLOSED' THEN @now::timestamptz END
WHERE id = @id;

-- name: ReportMessages :many
SELECT id, author, support_subject, body, created_at FROM helpdesk_messages
WHERE report_id = @report_id
ORDER BY created_at, id
LIMIT 200;

-- name: ReportFiles :many
SELECT * FROM helpdesk_files
WHERE report_id = @report_id::uuid AND message_id IS NOT NULL
ORDER BY created_at, id;

-- name: CountReportFiles :one
SELECT count(*) FROM helpdesk_files WHERE report_id = @report_id::uuid;

-- name: LockOwnerFiles :many
SELECT * FROM helpdesk_files
WHERE account_id = @account_id AND id = ANY(@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: AttachFiles :execrows
UPDATE helpdesk_files SET report_id = @report_id::uuid, message_id = @message_id::uuid
WHERE account_id = @account_id AND id = ANY(@ids::uuid[]) AND message_id IS NULL AND state = 'READY';

-- name: FileByToken :one
SELECT * FROM helpdesk_files WHERE account_id = @account_id AND client_token = @client_token;

-- name: OwnerFile :one
SELECT * FROM helpdesk_files WHERE id = @id AND account_id = @account_id;

-- name: LockOwnerFile :one
SELECT * FROM helpdesk_files WHERE id = @id AND account_id = @account_id FOR UPDATE;

-- name: FileByID :one
SELECT * FROM helpdesk_files WHERE id = @id;

-- name: LockFile :one
SELECT * FROM helpdesk_files WHERE id = @id FOR UPDATE;

-- name: AccountUploads :one
-- A file holds its processed size once READY. Before that it holds what it
-- declared, a picture the largest one a person may send, and a reservation
-- only until it lapses.
SELECT count(*) FILTER (WHERE created_at > @hour_ago::timestamptz) AS recent,
    (min(created_at) FILTER (WHERE created_at > @hour_ago::timestamptz))::timestamptz AS recent_oldest,
    COALESCE(sum(declared_bytes) FILTER (WHERE created_at > @day_ago::timestamptz), 0)::bigint AS day_bytes,
    (min(created_at) FILTER (WHERE created_at > @day_ago::timestamptz))::timestamptz AS day_oldest,
    COALESCE(sum(CASE WHEN state = 'READY' THEN final_bytes + thumbnail_bytes
            WHEN kind = 'PICTURE' THEN @picture_bytes::bigint ELSE declared_bytes END)
        FILTER (WHERE state IN ('UPLOADED', 'READY') OR state = 'RESERVED' AND held_until > @now::timestamptz), 0)::bigint AS stored_bytes,
    COALESCE(sum(CASE WHEN kind = 'PICTURE' THEN @picture_bytes::bigint ELSE declared_bytes END)
        FILTER (WHERE state = 'RESERVED' AND held_until > @now::timestamptz), 0)::bigint AS waiting_bytes,
    (min(held_until) FILTER (WHERE state = 'RESERVED' AND held_until > @now::timestamptz))::timestamptz AS waiting_until
FROM helpdesk_files WHERE account_id = @account_id;

-- name: HeldBytes :one
SELECT COALESCE(sum(CASE WHEN state = 'READY' THEN final_bytes + thumbnail_bytes
        WHEN kind = 'PICTURE' THEN @picture_bytes::bigint ELSE declared_bytes END), 0)::bigint AS total
FROM helpdesk_files
WHERE state IN ('RESERVED', 'UPLOADED', 'READY') AND (state <> 'RESERVED' OR held_until > @now::timestamptz);

-- name: InsertFile :exec
INSERT INTO helpdesk_files (id, account_id, client_token, kind, declared_bytes, declared_sha256, state, created_at, held_until)
VALUES (@id, @account_id, @client_token, @kind, @declared_bytes, @declared_sha256, 'RESERVED', @now, @held_until);

-- name: RetireFile :execrows
-- A lapsed reservation gives its token to the one that replaces it and stays,
-- counted by the limits of its day, until the sweep removes it.
UPDATE helpdesk_files SET client_token = gen_random_uuid(), state = 'REMOVED'
WHERE id = @id AND account_id = @account_id AND state = 'RESERVED' AND held_until <= @now::timestamptz;

-- name: MarkPart :execrows
UPDATE helpdesk_files SET received_mask = received_mask | @bit::bigint, held_until = @held_until::timestamptz
WHERE id = @id AND state = 'RESERVED' AND held_until > @now::timestamptz;

-- name: MarkUploaded :exec
UPDATE helpdesk_files SET state = 'UPLOADED' WHERE id = @id AND state = 'RESERVED';

-- name: MarkReady :execrows
UPDATE helpdesk_files
SET state = 'READY', final_key = @final_key::text, final_bytes = @final_bytes,
    width = @width, height = @height, duration_ms = @duration_ms,
    thumbnail_key = sqlc.narg('thumbnail_key')::text, thumbnail_bytes = @thumbnail_bytes
WHERE id = @id AND state = 'UPLOADED';

-- name: MarkRefused :execrows
UPDATE helpdesk_files SET state = 'REFUSED' WHERE id = @id AND state = 'UPLOADED';

-- name: QueuePurge :exec
INSERT INTO helpdesk_purge (object_key, due_at) VALUES (@object_key, @due_at)
ON CONFLICT (object_key) DO UPDATE SET due_at = excluded.due_at;

-- name: ForgetPurge :exec
DELETE FROM helpdesk_purge WHERE object_key = @object_key;

-- name: DuePurge :many
SELECT object_key FROM helpdesk_purge WHERE due_at <= @now ORDER BY due_at LIMIT @batch;

-- name: CloseQuietReports :execrows
UPDATE helpdesk_reports
SET status = 'CLOSED', closed_at = @now::timestamptz, status_changed_at = @now::timestamptz
WHERE id IN (
    SELECT r.id FROM helpdesk_reports r
    WHERE r.status IN ('RESOLVED', 'WAITING_USER') AND r.status_changed_at <= @resolved_before::timestamptz
      AND (r.status = 'RESOLVED' OR r.status_changed_at <= @waiting_before::timestamptz)
    LIMIT @batch
    FOR UPDATE SKIP LOCKED);

-- name: ReleaseLapsedUploads :many
-- The parts of a lapsed reservation count in no limit, so they leave the
-- storage; the row stays for the limits of its day.
UPDATE helpdesk_files SET received_mask = 0
WHERE id IN (
    SELECT f.id FROM helpdesk_files f
    WHERE f.message_id IS NULL AND f.received_mask <> 0 AND f.state IN ('RESERVED', 'REMOVED')
        AND f.held_until <= @now::timestamptz
    LIMIT @batch
    FOR UPDATE SKIP LOCKED)
RETURNING id, declared_bytes;

-- name: ExpireUploads :many
DELETE FROM helpdesk_files
WHERE id IN (
    SELECT f.id FROM helpdesk_files f
    WHERE f.message_id IS NULL AND f.created_at <= @before::timestamptz
    LIMIT @batch
    FOR UPDATE SKIP LOCKED)
RETURNING id, declared_bytes;

-- name: RemoveAgedFiles :execrows
UPDATE helpdesk_files SET state = 'REMOVED', final_key = NULL, final_bytes = 0, thumbnail_key = NULL, thumbnail_bytes = 0
WHERE id IN (
    SELECT f.id FROM helpdesk_files f
    WHERE f.state = 'READY' AND f.created_at <= @before::timestamptz
    LIMIT @batch
    FOR UPDATE SKIP LOCKED);

-- name: RemoveClosedFiles :execrows
UPDATE helpdesk_files SET state = 'REMOVED', final_key = NULL, final_bytes = 0, thumbnail_key = NULL, thumbnail_bytes = 0
WHERE id IN (
    SELECT f.id FROM helpdesk_reports r
    JOIN helpdesk_files f ON f.report_id = r.id
    WHERE r.closed_at <= @before::timestamptz AND f.state = 'READY'
    LIMIT @batch
    FOR UPDATE OF f SKIP LOCKED);

-- name: DeleteOldReports :execrows
DELETE FROM helpdesk_reports
WHERE id IN (
    SELECT r.id FROM helpdesk_reports r
    WHERE r.closed_at <= @before::timestamptz
    LIMIT @batch
    FOR UPDATE SKIP LOCKED);

-- name: DeleteExpiredCodes :execrows
DELETE FROM helpdesk_web_codes WHERE expires_at <= @now;

-- name: DeleteExpiredSessions :execrows
DELETE FROM helpdesk_web_sessions WHERE expires_at <= @now;

-- name: ReplaceCode :exec
INSERT INTO helpdesk_web_codes (code_sha256, account_id, created_at, expires_at)
VALUES (@code_sha256, @account_id, @now, @expires_at)
ON CONFLICT (account_id) DO UPDATE
SET code_sha256 = excluded.code_sha256, created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: CodeAccount :one
SELECT account_id FROM helpdesk_web_codes WHERE code_sha256 = @code_sha256 AND expires_at > @now;

-- name: ConsumeCode :execrows
DELETE FROM helpdesk_web_codes WHERE code_sha256 = @code_sha256 AND expires_at > @now;

-- name: InsertSession :exec
INSERT INTO helpdesk_web_sessions (token_sha256, account_id, created_at, expires_at)
VALUES (@token_sha256, @account_id, @now, @expires_at);

-- name: SessionAccount :one
SELECT s.account_id FROM helpdesk_web_sessions s
JOIN accounts a ON a.id = s.account_id
WHERE s.token_sha256 = @token_sha256 AND s.expires_at > @now AND a.status = 'active';

-- name: EndSession :exec
DELETE FROM helpdesk_web_sessions WHERE token_sha256 = @token_sha256;

-- name: SupportQueue :many
SELECT r.id, r.number, r.category, r.subject, r.status, r.message_count, r.created_at,
    r.status_changed_at, r.last_message_at, r.last_message_author, r.last_message_preview,
    COALESCE(NULLIF(a.display_name, ''), a.alias)::text AS public_name
FROM helpdesk_reports r
JOIN accounts a ON a.id = r.account_id
WHERE r.status = @status AND (r.status_changed_at, r.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY r.status_changed_at, r.id
LIMIT @batch;

-- name: SupportReport :one
SELECT r.id, r.number, r.category, r.subject, r.status, r.message_count, r.created_at,
    r.last_message_at, r.app_version, r.os_version, r.device_model, r.closed_at,
    COALESCE(NULLIF(a.display_name, ''), a.alias)::text AS public_name
FROM helpdesk_reports r
JOIN accounts a ON a.id = r.account_id
WHERE r.id = @id;

-- name: LockReport :one
SELECT * FROM helpdesk_reports WHERE id = @id FOR UPDATE;

-- name: SupportFile :one
SELECT * FROM helpdesk_files WHERE id = @id AND message_id IS NOT NULL;

-- name: CountWaitingSupport :one
SELECT count(*) FROM helpdesk_reports WHERE status = 'WAITING_SUPPORT';
