-- name: HasTenureEndToTell :one
-- B-BR-EMP-684. The current period of an asset still in the company whose
-- expected end was reached in the company's time zone and was not told yet.
SELECT EXISTS(SELECT 1 FROM org_asset_tenures t
 JOIN organizations o ON o.org_id=t.org_id
 JOIN org_assets a ON (a.org_id,a.id)=(t.org_id,t.asset_id) AND a.state IN('DRAFT','ACTIVE','INACTIVE')
 WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.expected_end<=(sqlc.arg(at)::timestamptz AT TIME ZONE o.time_zone)::date
  AND NOT EXISTS(SELECT 1 FROM org_asset_tenures n WHERE (n.org_id,n.asset_id,n.sequence)=(t.org_id,t.asset_id,t.sequence+1))
  AND NOT EXISTS(SELECT 1 FROM org_asset_tenure_alerts told WHERE (told.org_id,told.tenure_id)=(t.org_id,t.id)))::boolean AS due;

-- name: MarkTenureEndsTold :execrows
-- The oldest end first and a bounded number in one run. The caller holds the
-- company, as every writer of a tenure does, so two runs never mark twice.
INSERT INTO org_asset_tenure_alerts(org_id,tenure_id)
SELECT t.org_id,t.id FROM org_asset_tenures t
JOIN organizations o ON o.org_id=t.org_id
JOIN org_assets a ON (a.org_id,a.id)=(t.org_id,t.asset_id) AND a.state IN('DRAFT','ACTIVE','INACTIVE')
WHERE t.org_id=sqlc.arg(org_id)::text::uuid AND t.expected_end<=(sqlc.arg(at)::timestamptz AT TIME ZONE o.time_zone)::date
 AND NOT EXISTS(SELECT 1 FROM org_asset_tenures n WHERE (n.org_id,n.asset_id,n.sequence)=(t.org_id,t.asset_id,t.sequence+1))
 AND NOT EXISTS(SELECT 1 FROM org_asset_tenure_alerts told WHERE (told.org_id,told.tenure_id)=(t.org_id,t.id))
ORDER BY t.expected_end,t.id LIMIT sqlc.arg(row_limit)::int;
