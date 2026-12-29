-- Capture the active account binding for the already verified signing key.
-- name: OCREvaluationBinding :one
SELECT b.binding_instance_id
FROM account_contributor_bindings b
JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
JOIN identity_contributors i ON i.id = @contributor_id::uuid AND i.status = 'active'
JOIN identity_keys k ON k.contributor_id = i.id AND k.fingerprint = b.key_fingerprint
    AND k.revoked_at IS NULL
WHERE b.contributor_id = @contributor_id::text
  AND k.fingerprint = @key_fingerprint
  AND NOT EXISTS (SELECT 1 FROM account_erasure_intents e WHERE e.contributor_id = b.contributor_id);

-- The current disclosure applies to an active account's signed contributor.
-- Hold the existing owner rows until the grant commits so a concurrent
-- account deletion or unbind cannot leave an authorized decision behind.
-- name: LockOCREvaluationOwner :one
SELECT b.binding_instance_id
FROM account_contributor_bindings b
JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
JOIN identity_contributors i ON i.id = @contributor_id::uuid AND i.status = 'active'
JOIN identity_keys k ON k.contributor_id = i.id AND k.fingerprint = b.key_fingerprint
    AND k.revoked_at IS NULL
WHERE b.contributor_id = @contributor_id::text
  AND i.attribution_token = @contributor_ref
  AND b.binding_instance_id = @binding_instance_id
  AND k.fingerprint = @key_fingerprint
  AND NOT EXISTS (SELECT 1 FROM account_erasure_intents e WHERE e.contributor_id = b.contributor_id)
FOR SHARE OF a, b, i, k;

-- The owner and binding locks are held when this clock is read.
-- name: OCREvaluationDecisionAt :one
SELECT clock_timestamp()::timestamptz AS decided_at;

-- Status must fail closed after a real rebind even when the grant and
-- the new binding have the same timestamp. Its revision remains usable for
-- withdrawal or a fresh decision.
-- name: OCREvaluationGrantBindingCurrent :one
SELECT EXISTS (
    SELECT 1
    FROM privacy_training_consents c
    JOIN account_contributor_bindings b ON b.contributor_id = c.contributor_id
        AND b.binding_instance_id = c.ocr_evaluation_binding_id
    JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
    JOIN identity_contributors i ON i.id::text = c.contributor_id
        AND i.attribution_token = c.contributor_ref AND i.status = 'active'
    JOIN identity_keys k ON k.contributor_id = i.id AND k.fingerprint = b.key_fingerprint
        AND k.revoked_at IS NULL
    WHERE c.contributor_id = @contributor_id AND c.revision = @revision
      AND (sqlc.narg(key_fingerprint)::text IS NULL OR k.fingerprint = sqlc.narg(key_fingerprint))
      AND c.state = 'GRANTED' AND c.purpose = 'OCR_EVALUATION'
      AND NOT EXISTS (SELECT 1 FROM privacy_training_revocations r
                      WHERE r.contributor_id = c.contributor_id AND r.revision >= c.revision)
      AND NOT EXISTS (SELECT 1 FROM account_erasure_intents e WHERE e.contributor_id = c.contributor_id)
) AS current;

-- Eligibility is a single-candidate check for private evaluation. Use the
-- existing verified copy only while all original evidence deadlines hold.
-- Neither the source locator nor any contributor data leaves this query.
-- name: CanEvaluateOCR :one
SELECT EXISTS (
    SELECT 1
    FROM community_photo_captures p
    JOIN evidence_sessions s ON s.id = p.evidence_session_id
        AND s.photo_capture_id = p.id AND s.contributor_ref = p.contributor_ref
    JOIN evidence_objects o ON o.session_id = s.id AND o.bound_capture_id = p.id
    JOIN evidence_final_outputs f ON f.session_id = s.id AND f.final_key = o.final_key
    JOIN identity_contributors i ON i.attribution_token = p.contributor_ref AND i.status = 'active'
    JOIN account_contributor_bindings b ON b.contributor_id = i.id::text
    JOIN accounts a ON a.id = b.account_id AND a.status = 'active'
    JOIN identity_keys k ON k.contributor_id = i.id AND k.id::text = p.key_id
        AND k.fingerprint = b.key_fingerprint AND k.revoked_at IS NULL
    JOIN privacy_training_consents c ON c.contributor_id = b.contributor_id
        AND c.contributor_ref = p.contributor_ref AND c.revision = s.ocr_evaluation_consent_revision
    WHERE p.id = @capture_id::uuid AND p.policy_version = 'photo-capture-community-v2'
      AND c.state = 'GRANTED' AND c.purpose = 'OCR_EVALUATION'
      AND c.terms_version = @terms_version AND c.terms_digest = @terms_digest
      AND b.binding_instance_id = c.ocr_evaluation_binding_id AND p.issued_at > c.granted_at
      AND p.captured_at >= p.issued_at AND p.captured_at < p.camera_expires_at
      AND s.created_at >= p.captured_at AND p.expires_at > statement_timestamp()
      AND s.status = 'READY' AND s.expires_at > statement_timestamp()
      AND o.final_deleted_at IS NULL AND f.state = 'READY' AND f.deadline_at > statement_timestamp()
      AND NOT EXISTS (SELECT 1 FROM privacy_training_revocations r
                      WHERE r.contributor_id = c.contributor_id AND r.revision >= c.revision)
      AND NOT EXISTS (SELECT 1 FROM account_erasure_intents e WHERE e.contributor_id = c.contributor_id)
) AS eligible;
