-- Owned by moderation. Cases are insert-only in T01: retries converge
-- on the open target, duplicate reports return the open case, and the
-- queue lists actionable cases by priority then age. No UPDATE or DELETE
-- path exists in this file: status moves through audited actions in
-- P07-T02, and history is never edited.

-- name: InsertCase :one
INSERT INTO moderation_cases
    (id, target_type, target_id, status, priority, reason, detail,
     evidence_id, opened_at, policy_version)
VALUES (@id, @target_type, @target_id, @status, @priority, @reason,
    @detail, @evidence_id, @opened_at, @policy_version)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: GetCase :one
SELECT id, target_type, target_id, status, priority, reason, detail,
    evidence_id, opened_at, policy_version
FROM moderation_cases
WHERE id = @id;

-- name: GetOpenCase :one
SELECT id, target_type, target_id, status, priority, reason, detail,
    evidence_id, opened_at, policy_version
FROM moderation_cases
WHERE target_type = @target_type AND target_id = @target_id
    AND status IN ('OPEN', 'IN_REVIEW');

-- name: ListOpenCases :many
SELECT id, target_type, target_id, status, priority, reason, detail,
    evidence_id, opened_at, policy_version
FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW')
    AND (
        CASE priority WHEN 'P1' THEN 0 WHEN 'P2' THEN 1 ELSE 2 END,
        opened_at, id
    ) > (sqlc.arg(cursor_rank)::INT, sqlc.arg(cursor_opened_at)::TIMESTAMPTZ, sqlc.arg(cursor_id)::UUID)
ORDER BY
    CASE priority WHEN 'P1' THEN 0 WHEN 'P2' THEN 1 ELSE 2 END ASC,
    opened_at ASC, id ASC
LIMIT sqlc.arg(page_limit);

-- Actions are insert-only. The case status moves exactly once per
-- action through TransitionCase below: the only UPDATE path in this
-- file, guarded to actionable states so closed cases never reopen.

-- name: InsertAction :one
INSERT INTO moderation_actions
    (id, case_id, actor_id, action, reason, occurred_at, policy_version)
VALUES (@id, @case_id, @actor_id, @action, @reason, @occurred_at,
    @policy_version)
RETURNING id;

-- name: GetAction :one
SELECT id, case_id, actor_id, action, reason, occurred_at, policy_version
FROM moderation_actions
WHERE id = @id;

-- name: ListActionsByCase :many
SELECT id, case_id, actor_id, action, reason, occurred_at, policy_version
FROM moderation_actions
WHERE case_id = @case_id
ORDER BY occurred_at ASC, id ASC;

-- name: TransitionCase :one
UPDATE moderation_cases SET status = @status
WHERE id = @id AND status IN ('OPEN', 'IN_REVIEW')
RETURNING id;

-- Retention (P07-T05): purge long-closed cases with their audit rows.
-- Accountability retention is 12 months initially (SECURITY_PRIVACY), counted
-- from the closing: a closed case takes no further action, so its last action
-- is the one that closed it. A closed case without any action counts from its
-- opening. No case closes before it opens, so the opening date bounds both
-- reads to moderation_cases_closed_idx.

-- name: OldestClosedCase :one
SELECT COALESCE(last_action.occurred_at, c.opened_at)::timestamptz AS closed_at
FROM moderation_cases c
CROSS JOIN LATERAL (SELECT max(a.occurred_at) AS occurred_at
    FROM moderation_actions a WHERE a.case_id = c.id) last_action
WHERE c.status IN ('RESOLVED', 'REJECTED') AND c.opened_at < @cutoff
    AND COALESCE(last_action.occurred_at, c.opened_at) < @cutoff
ORDER BY closed_at
LIMIT 1;

-- One batch: these cases, their audit rows and the cases themselves leave in
-- one transaction. The caller continues after the last row, also when another
-- session holds a case of the batch.
-- name: DueClosedCases :many
SELECT c.id, c.opened_at
FROM moderation_cases c
CROSS JOIN LATERAL (SELECT max(a.occurred_at) AS occurred_at
    FROM moderation_actions a WHERE a.case_id = c.id) last_action
WHERE c.status IN ('RESOLVED', 'REJECTED') AND c.opened_at < @cutoff
    AND (c.opened_at, c.id) > (@after_opened_at::timestamptz, @after_id::uuid)
    AND COALESCE(last_action.occurred_at, c.opened_at) < @cutoff
ORDER BY c.opened_at, c.id
LIMIT @batch;

-- A case in use waits for the next run. The lock is a statement of its own
-- because a locking read needs the right to update every table that it names,
-- and nothing may update an audit row.
-- name: LockCases :many
SELECT id FROM moderation_cases WHERE id = ANY(@case_ids::uuid[])
FOR UPDATE SKIP LOCKED;

-- name: PurgeCaseActions :execrows
DELETE FROM moderation_actions WHERE case_id = ANY(@case_ids::uuid[]);

-- name: PurgeCases :execrows
DELETE FROM moderation_cases WHERE id = ANY(@case_ids::uuid[]);
