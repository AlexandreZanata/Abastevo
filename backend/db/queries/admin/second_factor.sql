-- Second factor of the backoffice (B-BR-BO-40..48). A null member is the
-- owner. Every write first locks the person's row, so one code or recovery code
-- is accepted once and refused codes are counted exactly.

-- name: LockSecondFactor :one
SELECT id, sealed_secret, confirmed_at, last_used_step, failed_at
FROM admin_second_factors
WHERE member_id IS NOT DISTINCT FROM sqlc.narg('member_id')::uuid
FOR UPDATE;

-- name: SecondFactorStatus :one
SELECT f.confirmed_at,
    (SELECT count(*) FROM admin_recovery_codes c
     WHERE c.factor_id = f.id AND c.used_at IS NULL)::int AS recovery_left
FROM admin_second_factors f
WHERE f.member_id IS NOT DISTINCT FROM sqlc.narg('member_id')::uuid;

-- A pending enrolment is replaced and keeps its refused codes; a confirmed one
-- is not touched and returns no row.
-- name: StartSecondFactor :one
INSERT INTO admin_second_factors (id, member_id, sealed_secret, created_at)
VALUES (@id, sqlc.narg('member_id')::uuid, @sealed_secret, @created_at)
ON CONFLICT (member_id) DO UPDATE
SET sealed_secret = EXCLUDED.sealed_secret, created_at = EXCLUDED.created_at, last_used_step = 0
WHERE admin_second_factors.confirmed_at IS NULL
RETURNING id;

-- The codes of a replaced pending enrolment.
-- name: DeleteRecoveryCodes :exec
DELETE FROM admin_recovery_codes WHERE factor_id = @factor_id;

-- name: ConfirmSecondFactor :exec
UPDATE admin_second_factors
SET confirmed_at = @confirmed_at::timestamptz, last_used_step = @last_used_step, failed_at = '{}'
WHERE id = @id;

-- name: AcceptSecondFactorCode :exec
UPDATE admin_second_factors SET last_used_step = @last_used_step, failed_at = '{}'
WHERE id = @id;

-- name: SetSecondFactorFailures :exec
UPDATE admin_second_factors SET failed_at = @failed_at::timestamptz[]
WHERE id = @id;

-- name: AddRecoveryCodes :exec
INSERT INTO admin_recovery_codes (factor_id, code_hash)
SELECT @factor_id, unnest(@code_hashes::text[]);

-- name: UseRecoveryCode :execrows
UPDATE admin_recovery_codes SET used_at = @used_at::timestamptz
WHERE factor_id = @factor_id AND code_hash = @code_hash AND used_at IS NULL;

-- Ends the sessions of one person, except the one that asks (B-BR-BO-44 and
-- 48). A null keep_id ends them all.
-- name: RevokePersonSessions :execrows
UPDATE admin_sessions SET revoked_at = @now::timestamptz
WHERE member_id IS NOT DISTINCT FROM sqlc.narg('member_id')::uuid
  AND id IS DISTINCT FROM sqlc.narg('keep_id')::uuid
  AND revoked_at IS NULL;

-- name: DeleteSecondFactor :execrows
DELETE FROM admin_second_factors
WHERE member_id IS NOT DISTINCT FROM sqlc.narg('member_id')::uuid;
