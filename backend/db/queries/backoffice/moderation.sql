-- Read-only views of the backoffice. Nothing here writes, and no row carries
-- who reported, an address, a location or a storage key (B-BR-BO-20).

-- name: ListCases :many
SELECT id, target_type, target_id, status, priority, reason, detail, opened_at,
    (CASE priority WHEN 'P1' THEN 0 WHEN 'P2' THEN 1 ELSE 2 END)::int AS rank
FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW')
  AND (sqlc.narg('target_type')::text IS NULL OR target_type = sqlc.narg('target_type')::text)
  AND (CASE priority WHEN 'P1' THEN 0 WHEN 'P2' THEN 1 ELSE 2 END, opened_at, id)
      > (@after_rank::int, @after_at::timestamptz, @after_id::uuid)
ORDER BY (CASE priority WHEN 'P1' THEN 0 WHEN 'P2' THEN 1 ELSE 2 END), opened_at, id
LIMIT @page_limit;

-- name: CountOpenCases :many
SELECT target_type, count(*)::int AS open FROM moderation_cases
WHERE status IN ('OPEN', 'IN_REVIEW') GROUP BY target_type ORDER BY target_type;

-- name: CaseHistory :many
SELECT a.action, a.reason, a.occurred_at, a.actor_id, COALESCE(m.name, '')::text AS member_name
FROM moderation_actions a
LEFT JOIN backoffice_members m ON a.actor_id = 'member:' || m.id::text
WHERE a.case_id = @case_id
ORDER BY a.occurred_at, a.id;

-- One branch runs: the others stop at their constant target type.
-- name: ReportedContent :one
WITH forum_told AS (
    -- What people wrote about a forum item, never who wrote it.
    SELECT jsonb_build_object('reports', (SELECT count(*) FROM forum_reports r
                WHERE r.target_type = @target_type::text AND r.target_id = sqlc.narg('target_uuid')::uuid),
        'report_details', (SELECT COALESCE(jsonb_agg(jsonb_build_object('reason', d.reason, 'detail', d.detail) ORDER BY d.created_at DESC, d.id), '[]')
            FROM (SELECT r.id, r.reason, r.detail, r.created_at FROM forum_reports r
                  WHERE r.target_type = @target_type AND r.target_id = sqlc.narg('target_uuid')::uuid AND btrim(r.detail) <> ''
                  ORDER BY r.created_at DESC, r.id LIMIT 5) d)) AS facts
)
SELECT (CASE WHEN o.deleted_at IS NOT NULL THEN 'DELETED' WHEN o.hidden_at IS NOT NULL THEN 'HIDDEN'
             ELSE COALESCE((SELECT d.to_state FROM community_observation_decisions d
                            WHERE d.observation_id = o.id ORDER BY d.sequence DESC LIMIT 1), 'RECEIVED') END)::text AS state,
    ''::text AS author, ''::text AS title, ''::text AS body, o.received_at::timestamptz AS created_at, o.station_id,
    jsonb_build_object('fuel', o.fuel_product, 'price_milli_brl', o.amount_milli_brl, 'unit', o.unit, 'condition', o.condition_kind) AS facts
FROM community_observations o
WHERE @target_type::text IN ('OBSERVATION', 'CONTRIBUTION') AND o.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT upper(d.status), '', d.reason, d.detail, d.received_at, o.station_id,
    jsonb_build_object('fuel', o.fuel_product, 'price_milli_brl', o.amount_milli_brl, 'unit', o.unit)
FROM community_disputes d JOIN community_observations o ON o.id = d.target_observation_id
WHERE @target_type = 'DISPUTE' AND d.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT COALESCE((SELECT t.tier FROM trust_decisions t WHERE t.contributor_ref = c.ref ORDER BY t.occurred_at DESC, t.id DESC LIMIT 1), 'NONE'),
    '', '', '', c.first_at, NULL::uuid,
    jsonb_build_object('contributions', c.total, 'last_at', c.last_at, 'hidden', c.hidden)
FROM (SELECT o.contributor_ref AS ref, count(*) AS total, min(o.received_at) AS first_at, max(o.received_at) AS last_at,
          count(*) FILTER (WHERE o.hidden_at IS NOT NULL) AS hidden
      FROM community_observations o WHERE o.contributor_ref = @target_ref::text GROUP BY o.contributor_ref) c
WHERE @target_type = 'CONTRIBUTOR'
UNION ALL
SELECT CASE WHEN e.final_deleted_at IS NULL THEN 'STORED' ELSE 'DELETED' END, '', '', '', e.created_at, o.station_id,
    jsonb_build_object('width', e.width, 'height', e.height, 'fuel', o.fuel_product, 'price_milli_brl', o.amount_milli_brl)
FROM evidence_objects e LEFT JOIN community_observations o ON o.id = e.bound_observation_id
WHERE @target_type = 'EVIDENCE' AND e.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT CASE WHEN f.deleted_at IS NULL THEN upper(f.visibility) ELSE 'DELETED' END, '', '',
    CASE WHEN f.deleted_at IS NULL THEN left(f.text, 4000) ELSE '' END, f.created_at, f.station_id,
    jsonb_build_object('fuel', f.product, 'edited', f.revision > 1)
FROM feedback_comments f
WHERE @target_type = 'COMMENT' AND f.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT upper(p.state), '', '', '', p.created_at, p.station_id, jsonb_build_object('role', p.role)
FROM profile_claims p
WHERE @target_type = 'STATION_CLAIM' AND p.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT upper(r.status), '', r.kind, left(r.body, 4000), r.created_at, r.station_id,
    jsonb_build_object('fuel', r.fuel, 'occurred_on', r.occurred_on, 'symptom', r.symptom)
FROM quality_reports r
WHERE @target_type = 'QUALITY_REPORT' AND r.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT CASE WHEN f.publication_state IN ('REMOVED', 'REJECTED') OR f.visibility = 'VISIBLE' THEN f.publication_state ELSE f.visibility END,
    COALESCE(f.public_alias, ''), f.title, left(f.body_text, 4000), f.local_created_at, f.station_id,
    jsonb_build_object('post_id', f.id, 'kind', f.kind, 'category', f.category) || (SELECT t.facts FROM forum_told t)
FROM forum_posts f
WHERE @target_type = 'FORUM_POST' AND f.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT CASE WHEN c.publication_state IN ('REMOVED', 'REJECTED') OR c.visibility = 'VISIBLE' THEN c.publication_state ELSE c.visibility END,
    c.public_alias, '', left(c.body_text, 4000), c.created_at, NULL, jsonb_build_object('post_id', c.post_id) || (SELECT t.facts FROM forum_told t)
FROM forum_comments c
WHERE @target_type = 'FORUM_COMMENT' AND c.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT upper(a.status), COALESCE(d.alias, ''), '', '', a.created_at, NULL,
    jsonb_build_object('reports', (SELECT count(*) FROM community_user_reports u WHERE u.reported_account_id = a.id))
FROM accounts a LEFT JOIN community_driver_aliases d ON d.account_id = a.id
WHERE @target_type = 'COMMUNITY_ACCOUNT' AND a.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT upper(p.state), COALESCE(d.alias, ''), '', '', NULL, NULL,
    jsonb_build_object('photo_alias', CASE WHEN p.state = 'active' THEN d.alias END)
FROM community_driver_photos p LEFT JOIN community_driver_aliases d ON d.account_id = p.account_id
WHERE @target_type = 'DRIVER_PHOTO' AND p.id = sqlc.narg('target_uuid')::uuid
UNION ALL
SELECT CASE WHEN o.deleted THEN 'DELETED' WHEN o.hidden_at IS NOT NULL THEN 'HIDDEN'
        WHEN btrim(o.note) <> '' AND o.note_approved_revision IS DISTINCT FROM o.revision THEN 'PENDING' ELSE 'PUBLIC' END,
    '', COALESCE(p.name, ''), CASE WHEN o.deleted THEN '' ELSE o.note END, NULL, NULL,
    jsonb_build_object('connector', o.connector_code, 'price_milli_brl', o.price_milli_brl_per_kwh, 'unit', 'kWh', 'condition', o.condition,
        'occurred_on', o.observed_day, 'reports', (SELECT count(*) FROM charging_observation_reports r WHERE r.observation_id = o.id))
FROM charging_observations o LEFT JOIN charging_places p ON p.id = o.place_id
WHERE @target_type = 'CHARGING_OBSERVATION' AND o.id = sqlc.narg('target_uuid')::uuid
LIMIT 1;

-- name: StationLabel :one
SELECT s.id, s.display_name, s.state::text AS uf FROM directory_stations s WHERE s.id = @id;
