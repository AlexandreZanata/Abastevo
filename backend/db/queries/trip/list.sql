-- EMP-TRIP-006: every stored trip and one trip's read (B-BR-EMP-703..706,
-- EDR-419).

-- name: TripList :many
-- The trips within the member's reach over the stored trip (B-BR-EMP-700),
-- latest start first, after one trip (keyset over org_trips_start). The page is
-- chosen from the trips alone and only its rows are joined, so the read stops
-- when the page is full. The reporting-day filter also bounds the start
-- instant, wider than any zone or day cut, so an old period does not read the
-- newer trips; both sides are timestamptz because row security only lets a
-- leakproof comparison reach the index. The search is the fleet's (B-BR-EMP-702) over the vehicle, and
-- over the responsible person's name.
SELECT t.id::text AS id,t.asset_id::text AS asset_id,concat_ws(' · ',a.name,NULLIF(a.fleet_number,''),NULLIF(a.plate,''))::text AS asset_label,
 r.id::text AS responsible_membership_id,COALESCE(p.display_name,'')::text AS responsible_name,
 t.occurred_at,t.occurred_submicro,t.reporting_day::text AS reporting_day,t.state,
 COALESCE(f.occurred_at,x.occurred_at,c.closed_at)::timestamptz AS ended_at,COALESCE(f.occurred_submicro,x.occurred_submicro,0)::smallint AS ended_submicro,
 (CASE WHEN f.trip_id IS NOT NULL THEN 'FINISH' WHEN c.trip_id IS NOT NULL THEN 'CLOSURE' WHEN x.trip_id IS NOT NULL THEN 'CANCELLATION' ELSE '' END)::text AS end_kind,
 COALESCE((SELECT e.state FROM org_trip_review_entries e WHERE e.org_id=t.org_id AND e.trip_id=t.id ORDER BY e.sequence DESC LIMIT 1),'DRAFT')::text AS review_state
FROM(SELECT q.org_id,q.id,q.asset_id,q.occurred_at,q.occurred_submicro,q.reporting_day,q.state FROM org_trips q
 WHERE q.org_id=CAST(sqlc.arg(org_id)::text AS uuid)
  AND(sqlc.arg(reach_all)::boolean OR q.unit_id=ANY(sqlc.arg(reach_units)::text[]::uuid[]) OR q.cost_centre_id=ANY(sqlc.arg(reach_cost_centres)::text[]::uuid[])
   OR q.asset_id=ANY(sqlc.arg(reach_assets)::text[]::uuid[]) OR EXISTS(SELECT 1 FROM org_team_links l WHERE l.org_id=q.org_id AND l.team_id=ANY(sqlc.arg(reach_teams)::text[]::uuid[]) AND l.employee_id IN(q.author_employee_id,q.driver_employee_id)
    AND l.started_at<=q.received_at AND(l.ended_at IS NULL OR l.ended_at>q.received_at)))
  AND(sqlc.arg(operational)::text='' OR q.state=sqlc.arg(operational)::text)
  AND(sqlc.arg(review)::text='' OR COALESCE((SELECT e.state FROM org_trip_review_entries e WHERE e.org_id=q.org_id AND e.trip_id=q.id ORDER BY e.sequence DESC LIMIT 1),'DRAFT')=sqlc.arg(review)::text)
  AND(sqlc.arg(from_day)::text='' OR q.reporting_day>=CAST(NULLIF(sqlc.arg(from_day)::text,'') AS date) AND q.occurred_at>=CAST(CAST(NULLIF(sqlc.arg(from_day)::text,'') AS date) AS timestamptz)-interval '3 days')
  AND(sqlc.arg(to_day)::text='' OR q.reporting_day<=CAST(NULLIF(sqlc.arg(to_day)::text,'') AS date) AND q.occurred_at<CAST(CAST(NULLIF(sqlc.arg(to_day)::text,'') AS date) AS timestamptz)+interval '4 days')
  AND(sqlc.arg(search)::text='' OR q.asset_id=ANY(ARRAY(SELECT s.id FROM org_assets s WHERE s.org_id=CAST(sqlc.arg(org_id)::text AS uuid)
    AND(strpos(translate(lower(s.name),'áàâãäéèêëíìîïóòôõöúùûüçñ','aaaaaeeeeiiiiooooouuuucn'),sqlc.arg(search)::text)>0
     OR sqlc.arg(search_key)::text<>'' AND(strpos(s.fleet_key,sqlc.arg(search_key)::text)>0 OR strpos(s.plate_key,sqlc.arg(search_key)::text)>0))))
   OR org_trip_responsible_member(q.org_id,q.id)=ANY(ARRAY(SELECT m.id FROM org_memberships m JOIN org_employee_profiles n ON(n.org_id,n.employee_id)=(m.org_id,m.employee_id)
    WHERE m.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND strpos(translate(lower(n.display_name),'áàâãäéèêëíìîïóòôõöúùûüçñ','aaaaaeeeeiiiiooooouuuucn'),sqlc.arg(search)::text)>0)))
  AND(sqlc.arg(after_id)::text='' OR(q.occurred_at,q.occurred_submicro,q.id)<(SELECT k.occurred_at,k.occurred_submicro,k.id FROM org_trips k
   WHERE k.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND k.id=CAST(NULLIF(sqlc.arg(after_id)::text,'') AS uuid)))
 ORDER BY q.occurred_at DESC,q.occurred_submicro DESC,q.id DESC
 LIMIT sqlc.arg(row_limit)::integer) t
JOIN org_assets a ON(a.org_id,a.id)=(t.org_id,t.asset_id)
JOIN org_memberships r ON r.org_id=t.org_id AND r.id=org_trip_responsible_member(t.org_id,t.id)
LEFT JOIN org_employee_profiles p ON(p.org_id,p.employee_id)=(r.org_id,r.employee_id)
LEFT JOIN org_trip_finishes f ON(f.org_id,f.trip_id)=(t.org_id,t.id)
LEFT JOIN org_trip_closures c ON(c.org_id,c.trip_id)=(t.org_id,t.id)
LEFT JOIN org_trip_transitions x ON(x.org_id,x.trip_id,x.command)=(t.org_id,t.id,'CANCEL')
ORDER BY t.occurred_at DESC,t.occurred_submicro DESC,t.id DESC;

-- name: TripHeldRecords :many
-- The records of these trips that arrived and still wait for a decision
-- (B-BR-EMP-407). Held facts have no index by trip: the read is bounded by the
-- organization's own held facts.
SELECT h.trip_id::text AS trip_id,count(*)::bigint AS held FROM(
  SELECT f.review_item_id,f.trip_id FROM org_trip_held_finishes f WHERE f.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND f.trip_id=ANY(sqlc.arg(trip_ids)::text[]::uuid[])
  UNION ALL SELECT e.review_item_id,e.trip_id FROM org_trip_held_events e WHERE e.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND e.trip_id=ANY(sqlc.arg(trip_ids)::text[]::uuid[])
  UNION ALL SELECT s.review_item_id,s.trip_id FROM org_trip_held_submissions s WHERE s.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND s.trip_id=ANY(sqlc.arg(trip_ids)::text[]::uuid[])
  UNION ALL SELECT p.review_item_id,p.trip_id FROM org_trip_held_transitions p WHERE p.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND p.trip_id=ANY(sqlc.arg(trip_ids)::text[]::uuid[])) h
WHERE NOT EXISTS(SELECT 1 FROM org_sync_review_resolutions z WHERE z.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND z.review_item_id=h.review_item_id)
GROUP BY h.trip_id;

-- name: TripAssetLabel :one
SELECT concat_ws(' · ',a.name,NULLIF(a.fleet_number,''),NULLIF(a.plate,''))::text AS asset_label
FROM org_assets a WHERE a.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND a.id=CAST(sqlc.arg(id)::text AS uuid);

-- name: TripPeopleNames :many
-- The names of the people who had the trip; empty when the profile has none.
SELECT m.id::text AS membership_id,COALESCE(p.display_name,'')::text AS display_name
FROM org_memberships m LEFT JOIN org_employee_profiles p ON(p.org_id,p.employee_id)=(m.org_id,m.employee_id)
WHERE m.org_id=CAST(sqlc.arg(org_id)::text AS uuid) AND m.id=ANY(sqlc.arg(membership_ids)::text[]::uuid[]);
