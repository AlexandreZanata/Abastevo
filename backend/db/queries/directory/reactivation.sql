-- Owned by directory: a station that an operator puts back in the lists
-- (B-BR-D14). The decision lives in the audit trail of the admin module, which
-- writes it; Directory reads it back here and in UpdateStationStatus.

-- name: ReadOnlyTransaction :one
SELECT (current_setting('transaction_read_only') = 'on')::boolean;

-- name: StationsThatHadIdentifier :many
SELECT station_id, bool_or(valid_to IS NULL)::boolean AS active
FROM directory_identifiers
WHERE kind = @kind AND normalized_value = @value
GROUP BY station_id;

-- name: LockStationStatus :one
-- Whoever changes the status takes the row first and decides in the next
-- statement, which sees what the one before it committed.
SELECT s.display_name, s.municipality_code, s.state, s.status, COALESCE((
    SELECT i.normalized_value FROM directory_identifiers i
    WHERE i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL
    ORDER BY i.valid_from DESC LIMIT 1), '')::text AS cnpj
FROM directory_stations s
WHERE s.id = @id
FOR NO KEY UPDATE OF s;

-- name: NewestRegistryWord :one
-- The word on the authorisation in the newest complete run that has one. In one
-- run the word that refuses comes before the one that authorises.
SELECT a.auth_state, a.source, a.effective_date, r.finished_at
FROM directory_identifiers i
JOIN registry_assertions a ON a.source_key = i.normalized_value
    AND a.source IN ('registry-csv', 'registry-api', 'dou-acts', 'review')
    AND a.auth_state IN ('authorized', 'suspended', 'revoked')
JOIN LATERAL (
    SELECT run.finished_at FROM registry_source_runs run
    WHERE run.state = 'complete' AND run.finished_at IS NOT NULL AND (run.id = a.run_id OR EXISTS (
        SELECT 1 FROM registry_run_assertions m WHERE m.assertion_id = a.id AND m.run_id = run.id))
    ORDER BY run.finished_at DESC LIMIT 1
) r ON TRUE
WHERE i.station_id = @station_id AND i.kind = 'CNPJ' AND i.valid_to IS NULL
ORDER BY r.finished_at DESC, (a.auth_state = 'authorized'), a.id
LIMIT 1;

-- name: LastStationReactivation :one
SELECT at, reason FROM admin_audit_events
WHERE action = 'admin.station.reactivate' AND target_type = 'station' AND target_id = @station_id::text
ORDER BY at DESC
LIMIT 1;

-- name: ReactivateStation :execrows
UPDATE directory_stations SET status = 'active'
WHERE id = @id AND status IN ('suspended', 'revoked');
