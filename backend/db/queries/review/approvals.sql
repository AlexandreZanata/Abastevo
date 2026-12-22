-- name: ApprovalPolicy :one
-- The limits in force. Revision 0 means that the company never set one.
SELECT COALESCE(p.revision,0)::bigint AS revision,COALESCE(p.second_centavos,0)::bigint AS second_centavos,COALESCE(p.third_centavos,0)::bigint AS third_centavos,
 p.changed_at,org_approval_levels(o.org_id,0)::integer AS default_levels
FROM organizations o LEFT JOIN LATERAL(SELECT a.revision,a.second_centavos,a.third_centavos,a.changed_at FROM org_approval_policies a WHERE a.org_id=o.org_id ORDER BY a.revision DESC LIMIT 1) p ON true
WHERE o.org_id=sqlc.arg(org_id)::text::uuid;

-- name: SaveApprovalPolicy :exec
INSERT INTO org_approval_policies(org_id,revision,second_centavos,third_centavos,operation_id,changed_by)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(revision)::bigint,NULLIF(sqlc.arg(second_centavos)::bigint,0),NULLIF(sqlc.arg(third_centavos)::bigint,0),sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: ApprovalPolicyByOperation :one
SELECT revision FROM org_approval_policies WHERE org_id=sqlc.arg(org_id)::text::uuid AND operation_id=sqlc.arg(operation_id)::text::uuid;

-- name: ApprovalStanding :one
-- The lowest amount is 0 while every approval of this version is in full.
SELECT required::integer AS required,given::integer AS given,mine::boolean AS mine,
 (SELECT COALESCE(min(s.approved_centavos),0) FROM org_approval_steps s
  WHERE (s.org_id,s.source_kind,s.source_id,s.revision)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(revision)::bigint))::bigint AS lowest
FROM org_approval_standing(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(amount)::bigint,sqlc.arg(member)::text::uuid);

-- name: EarlierApprovers :many
-- The people behind the approvals of the version that this review sequence
-- judges: who approved and who passed the right.
SELECT p.person::text AS person FROM(SELECT DISTINCT s.org_id,s.source_kind,s.source_id,s.revision FROM org_approval_steps s
 WHERE (s.org_id,s.source_kind,s.source_id,s.sequence)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(review_sequence)::bigint)) v
CROSS JOIN LATERAL org_approval_people(v.org_id,v.source_kind,v.source_id,v.revision) p(person);

-- name: ApprovalSteps :many
SELECT recorded_at,reason,warning_notes,COALESCE(approved_centavos::text,'')::text AS approved_centavos FROM org_approval_steps
WHERE (org_id,source_kind,source_id,revision)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(revision)::bigint) ORDER BY step;

-- name: RecordApprovalStep :exec
INSERT INTO org_approval_steps(org_id,source_kind,source_id,revision,sequence,step,reason,warning_notes,approved_centavos,actor_membership_id,operation_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(revision)::bigint,sqlc.arg(review_sequence)::bigint,sqlc.arg(step)::integer,sqlc.arg(reason)::text,sqlc.arg(warning_notes)::jsonb,NULLIF(sqlc.arg(approved_centavos)::bigint,0),
 sqlc.arg(member)::text::uuid,sqlc.arg(operation_id)::text::uuid);

-- name: ApprovalStepByOperation :one
-- Answers a replay of the same approval.
SELECT revision,sequence,step FROM org_approval_steps
WHERE (org_id,source_kind,source_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(source_kind)::text,sqlc.arg(source_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);
