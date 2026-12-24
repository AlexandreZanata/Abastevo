
-- Restricted quality queue; no report body, owner or document references.
-- name: ListQualityReviewCases :many
SELECT * FROM moderation_cases WHERE target_type='QUALITY_REPORT'
AND status IN ('OPEN','IN_REVIEW') AND id> @after_id ORDER BY id LIMIT 101;

-- A substantiated unresolved case on an eligible anchor or its photo
-- (docs/backend/community-pricing.md, consensus-community-v3). An OPEN
-- case is only a report. Two index probes, no rows returned.
-- name: HasCaseInReview :one
SELECT EXISTS (
    SELECT 1 FROM moderation_cases
    WHERE status = 'IN_REVIEW' AND target_type = 'OBSERVATION'
        AND target_id = ANY(@observation_ids::text[])
) OR EXISTS (
    SELECT 1 FROM moderation_cases
    WHERE status = 'IN_REVIEW' AND target_type = 'EVIDENCE'
        AND target_id = ANY(@evidence_ids::text[])
);
