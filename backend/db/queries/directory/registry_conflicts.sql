-- name: CountPreparedCityConflicts :one
-- B-BR-SYNC05: stations of the run with another city here that no completed
-- source ever published, so somebody corrected it by hand. The condition is the
-- opposite of the one of SetInitialRegistryLocality; keep both together. Only a
-- linked one passed through the publication.
SELECT count(*) AS stations, count(*) FILTER (WHERE a.station_id = s.id) AS linked
FROM registry_run_assertions m
JOIN registry_assertions a ON a.id = m.assertion_id
JOIN directory_identifiers i ON i.kind = 'CNPJ' AND i.valid_to IS NULL AND i.normalized_value = a.source_key
JOIN directory_stations s ON s.id = i.station_id
WHERE m.run_id = @run_id AND a.source = 'station-prep' AND a.municipality_code IS NOT NULL
  AND a.state IS NOT NULL AND a.latitude IS NULL AND a.longitude IS NULL AND m.supersedes_checksum = ''
  AND s.locality_survey_start IS NULL
  AND NOT ((s.municipality_code IS NULL OR s.municipality_code = a.municipality_code)
    AND (s.state IS NULL OR s.state = a.state))
  AND NOT EXISTS (SELECT 1 FROM registry_assertions p WHERE p.station_id = s.id
    AND p.municipality_code = s.municipality_code AND p.state = s.state
    AND p.source IN ('registry-csv', 'registry-api', 'station-prep')
    AND EXISTS (SELECT 1 FROM registry_source_runs r WHERE r.state = 'complete' AND r.source = p.source
      AND (r.id = p.run_id OR EXISTS (SELECT 1 FROM registry_run_assertions pm WHERE pm.assertion_id = p.id AND pm.run_id = r.id))
      AND (p.source <> 'station-prep' OR (p.latitude IS NULL AND p.longitude IS NULL AND jsonb_typeof(p.address) = 'object'
        AND p.address ? 'municipio_ibge' AND p.address ? 'uf' AND r.prepared_manifest_sha256 <> ''
        AND r.snapshot_identity LIKE 'station-prep:%:registry-13col'))));
