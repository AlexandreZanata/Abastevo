-- What the daily source check reads of the station sources (B-BR-HEALTH-04). An
-- unchanged registry leaves no run, so the newest run is the newest change.

-- name: NewestRegistryLoad :one
SELECT finished_at FROM registry_source_runs
WHERE source = 'station-prep' AND state = 'complete' AND finished_at IS NOT NULL
    AND snapshot_identity LIKE 'station-prep:%:registry-13col'
ORDER BY finished_at DESC
LIMIT 1;

-- name: NewestTradeNames :one
-- The newest month of names and the first load that brought it. The rows of one load
-- carry one month, so one of them is enough.
SELECT names.month::text AS month, min(run.finished_at)::timestamptz AS loaded_at
FROM registry_source_runs AS run
JOIN LATERAL (
    SELECT substring(a.trade_name_provenance ->> 'edition' FROM '^opencnpj-([0-9]{4}-[0-9]{2})-') AS month
    FROM registry_run_assertions AS m
    JOIN registry_assertions AS a ON a.id = m.assertion_id
    WHERE m.run_id = run.id AND a.trade_name_provenance ->> 'source' = 'rfb'
    LIMIT 1
) AS names ON names.month IS NOT NULL
WHERE run.source = 'station-prep' AND run.state = 'complete' AND run.finished_at IS NOT NULL
    AND run.snapshot_identity LIKE 'station-prep:%:registry-13col'
GROUP BY names.month
ORDER BY names.month DESC
LIMIT 1;

-- name: NewestPositionLoad :one
-- The national load of positions. A position that a person reviewed is not a load.
SELECT obtained_at FROM directory_location_revisions
WHERE quality IN ('osm-mapped', 'anp-reported', 'address-point')
ORDER BY obtained_at DESC
LIMIT 1;
