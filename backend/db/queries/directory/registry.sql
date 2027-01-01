-- Owned by directory (registry staging, P25-T02). Staging only: publishers
-- read complete runs in P25-T04; failed/quarantined runs stay invisible.

-- name: CreateRegistryRun :one
INSERT INTO registry_source_runs (id, source, snapshot_identity, checksum, parser_version)
VALUES (@id, @source, @snapshot_identity, @checksum, @parser_version)
ON CONFLICT (source, snapshot_identity) DO NOTHING
RETURNING id, source, snapshot_identity, checksum, parser_version, state,
    accepted, duplicates, rejected, error_code, started_at, finished_at;

-- name: GetRegistryRun :one
SELECT id, source, snapshot_identity, checksum, parser_version, state,
    accepted, duplicates, rejected, error_code, started_at, finished_at
FROM registry_source_runs
WHERE source = @source AND snapshot_identity = @snapshot_identity;

-- name: FinishRegistryRun :execrows
UPDATE registry_source_runs
SET state = @state, accepted = @accepted, duplicates = @duplicates,
    rejected = @rejected, error_code = @error_code, finished_at = now()
WHERE id = @id AND state = 'running';

-- name: StageRegistryAssertion :one
INSERT INTO registry_assertions (
    id, run_id, source, source_key, checksum, display_name, address,
    legal_name, trade_name, address_source, source_display_name, trade_name_provenance, address_provenance,
    municipality_code, state, auth_state, operation, eligibility,
    location_quality, source_reference, effective_date,
    latitude, longitude, crs
) VALUES (
    @id, @run_id, @source, @source_key, @checksum, @display_name,
    @address, @legal_name, @trade_name, @address_source, @source_display_name, @trade_name_provenance, @address_provenance,
    @municipality_code, @state, @auth_state, @operation,
    @eligibility, @location_quality, @source_reference, @effective_date,
    @latitude, @longitude, @crs
)
ON CONFLICT (source, source_key, checksum) DO NOTHING
RETURNING id;

-- name: RepeatRegistryAssertion :exec
-- An edition that says word for word what an earlier one said leaves no second
-- assertion. The membership keeps that this edition says it too (B-BR-D14). A
-- published row without a word on the authorisation has nothing to say again.
INSERT INTO registry_run_assertions (run_id, assertion_id)
SELECT @run_id::uuid, a.id FROM registry_assertions a
WHERE a.source = @source AND a.source_key = @source_key AND a.checksum = @checksum
  AND a.run_id <> @run_id::uuid AND (a.auth_state <> 'unknown' OR a.station_id IS NULL)
ON CONFLICT (run_id, assertion_id) DO NOTHING;

-- name: CountRegistryAssertions :one
SELECT count(*) FROM registry_assertions WHERE run_id = @run_id;

-- name: CountCompleteRegistryRuns :one
SELECT count(*) FROM registry_source_runs WHERE source = @source AND state = 'complete';

-- name: GetRegistryRunByID :one
SELECT id, source, snapshot_identity, checksum, parser_version, state,
    accepted, duplicates, rejected, error_code, started_at, finished_at
FROM registry_source_runs
WHERE id = @id;

-- name: ListRegistryAssertions :many
SELECT id, run_id, source, source_key, checksum, display_name, address,
    legal_name, trade_name, address_source, source_display_name, trade_name_provenance, address_provenance,
    municipality_code, state, auth_state, operation, eligibility,
    location_quality, source_reference, latitude, longitude, crs,
    station_id
FROM registry_assertions
WHERE registry_assertions.run_id = @run_id OR EXISTS (SELECT 1 FROM registry_run_assertions AS m
    WHERE m.run_id = @run_id AND m.assertion_id = registry_assertions.id)
ORDER BY source_key, checksum;

-- name: SetAssertionStation :execrows
UPDATE registry_assertions
SET station_id = @station_id
WHERE id = @id AND station_id IS NULL;

-- name: UpdateStationStatus :execrows
UPDATE directory_stations AS s
SET status = @status
WHERE s.id = @id AND s.status <> @status
  -- Revocation sticks: a sourced suspended/revoked status is never cleared back
  -- to active by a later snapshot; an operator does it (ReactivateStation).
  AND NOT (s.status IN ('suspended', 'revoked') AND @status = 'active')
  -- What the registry had already said by then is settled (B-BR-D14).
  AND NOT EXISTS (
    SELECT 1 FROM admin_audit_events AS e
    JOIN registry_source_runs AS r ON r.id = @run_id
    WHERE e.action = 'admin.station.reactivate' AND e.target_type = 'station' AND e.target_id = s.id::text
      AND (e.after->>'registry_read_until')::timestamptz >= r.finished_at);

-- name: LastCompleteRegistryRun :one
SELECT id, source, snapshot_identity, checksum, parser_version, state,
    accepted, duplicates, rejected, error_code, started_at, finished_at
FROM registry_source_runs
WHERE source = @source AND state = 'complete'
ORDER BY finished_at DESC NULLS LAST, started_at DESC
LIMIT 1;

-- name: SetAssertionSuperseded :execrows
UPDATE registry_assertions
SET superseded_by = @superseded_by
WHERE id = @id AND superseded_by IS NULL;

-- name: FindOfficialAssertion :one
SELECT a.source, a.source_key, COALESCE(a.source_display_name,a.display_name)::text AS display_name, a.municipality_code, a.state,
    a.auth_state, a.eligibility, r.finished_at AS run_finished_at
FROM registry_assertions AS a
JOIN registry_source_runs AS r ON r.id = a.run_id
WHERE a.source_key = @source_key
  AND a.source IN ('registry-csv', 'registry-api')
  AND r.state = 'complete'
ORDER BY r.finished_at DESC NULLS LAST, r.started_at DESC
LIMIT 1;

-- Owned by directory (location review, RST-06). The CRS transform stays
-- inside PostGIS/PROJ: Go plumbs coordinates, never math. Unknown CRS
-- names fail at the Go gate before reaching SQL.

-- name: GetReviewEvidence :one
SELECT a.id, a.run_id, a.source, a.source_key, a.checksum, a.display_name,
    a.legal_name, a.trade_name, a.address_source, a.source_display_name, a.trade_name_provenance, a.address_provenance,
    a.address, a.municipality_code, a.state, a.auth_state, a.operation,
    a.eligibility, a.location_quality, a.source_reference, a.latitude,
    a.longitude, a.crs, a.station_id, a.effective_date, r.state AS run_state
FROM registry_assertions AS a
JOIN registry_source_runs AS r ON r.id = a.run_id
WHERE a.id = @id;

-- name: TransformPoint :one
SELECT ST_Y(ST_Transform(ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), @srid::int), 4326))::float8 AS latitude,
    ST_X(ST_Transform(ST_SetSRID(ST_MakePoint(@lon::float8, @lat::float8), @srid::int), 4326))::float8 AS longitude;

-- Owned by directory (station suggestions, P27-T01). Private intake:
-- one row per owner idempotency key; owner-only reads; decisions land
-- in T02 (approved/rejected), cancellation stays owner-side.

-- name: LockAccountWrites :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: CreateSuggestion :one
INSERT INTO station_suggestions (id, account_id, client_submission_id, proposal, evidence_ref)
VALUES (@id, @account_id, @client_submission_id, @proposal, @evidence_ref)
ON CONFLICT (account_id, client_submission_id) DO NOTHING
RETURNING id, account_id, client_submission_id, proposal, evidence_ref,
    state, created_at, decided_at, checked_at;

-- name: GetSuggestion :one
SELECT id, account_id, client_submission_id, proposal, evidence_ref,
    state, created_at, decided_at, checked_at
FROM station_suggestions
WHERE id = @id;

-- name: GetSuggestionByKey :one
SELECT id, account_id, client_submission_id, proposal, evidence_ref,
    state, created_at, decided_at, checked_at
FROM station_suggestions
WHERE account_id = @account_id AND client_submission_id = @client_submission_id;

-- name: ListOwnedSuggestions :many
SELECT id, account_id, client_submission_id, proposal, evidence_ref,
    state, created_at, decided_at, checked_at
FROM station_suggestions AS mine
WHERE mine.account_id = @account_id
  AND (mine.created_at, mine.id) < (
      CASE WHEN sqlc.narg(after_id)::uuid IS NULL THEN 'infinity'::timestamptz
           ELSE (SELECT a.created_at FROM station_suggestions AS a
                 WHERE a.account_id = @account_id AND a.id = sqlc.narg(after_id)::uuid) END,
      sqlc.narg(after_id)::uuid)
ORDER BY mine.created_at DESC, mine.id DESC
LIMIT @page_limit::int;

-- name: CountRecentSuggestions :one
SELECT count(*) FROM station_suggestions
WHERE account_id = @account_id AND created_at > now() - make_interval(days => 1);

-- name: CancelSuggestion :execrows
UPDATE station_suggestions
SET state = 'cancelled'
WHERE id = @id AND account_id = @account_id AND state = 'pending';

-- Owned by directory (suggestion review, P27-T02). Audited decisions:
-- only pending suggestions transition; concurrent reviewers converge
-- on the SQL guard instead of overwriting.

-- A pending suggestion takes one decision: its state, the decision and, when
-- it is given, the suggested point are written together or not at all.
-- name: DecideSuggestion :execrows
WITH decided AS (
    UPDATE station_suggestions AS s
    SET state = @decision::text, decided_at = now()
    WHERE s.id = @suggestion_id AND s.state = 'pending'
    RETURNING s.id AS suggestion_id
), pinned AS (
    INSERT INTO directory_location_revisions (id, station_id, point, quality, provider, source_reference)
    SELECT sqlc.narg('pin_id')::uuid, @station_id::uuid, ST_GeogFromText(NULLIF(@point_wkt::text, '')), 'unknown', 'suggestion', 'suggestion:' || d.suggestion_id
    FROM decided AS d WHERE sqlc.narg('pin_id')::uuid IS NOT NULL
)
INSERT INTO suggestion_decisions (id, suggestion_id, decision, reason, reviewer, station_id)
SELECT @id::uuid, d.suggestion_id, @decision::text, @reason::text, @reviewer::text, @station_id::uuid FROM decided AS d;

-- The next batch of the hourly check: what it never saw, then what waits longest
-- since the last look, so that a suggestion without an answer holds no other.
-- name: TakePendingSuggestions :many
WITH next AS (
    SELECT p.id FROM station_suggestions p
    WHERE p.state = 'pending' AND COALESCE(p.proposal->>'kind', '') = ''
    ORDER BY p.checked_at NULLS FIRST, p.created_at, p.id
    LIMIT @page_limit::int FOR UPDATE SKIP LOCKED
)
UPDATE station_suggestions s SET checked_at = clock_timestamp()
FROM next WHERE s.id = next.id
RETURNING s.id, s.account_id, s.client_submission_id, s.proposal, s.evidence_ref,
    s.state, s.created_at, s.decided_at, s.checked_at;

-- The deletion of the account closes what it suggested, takes its name off and
-- empties what review did not approve. The rows stay: decisions reference them.
-- name: EraseAccountSuggestions :execrows
UPDATE station_suggestions
SET state = CASE WHEN state = 'pending' THEN 'cancelled' ELSE state END,
    proposal = CASE WHEN state = 'approved' THEN proposal - 'EvidenceRef' ELSE '{}'::jsonb END,
    evidence_ref = '', account_id = id, client_submission_id = id::text
WHERE id IN (
    SELECT own.id FROM station_suggestions own WHERE own.account_id = @account_id
    ORDER BY own.id LIMIT @batch_size
);

-- name: BindPreparedManifest :one
UPDATE registry_source_runs SET prepared_manifest_sha256 = @manifest_sha256
WHERE id = @id AND checksum = @checksum
  AND (prepared_manifest_sha256 = '' OR prepared_manifest_sha256 = @manifest_sha256)
RETURNING id;

-- name: ResumePreparedRun :execrows
UPDATE registry_source_runs SET state = 'running', accepted = 0, duplicates = 0,
    rejected = 0, error_code = '', finished_at = NULL
WHERE id = @id AND source = 'station-prep' AND state IN ('failed', 'running');

-- name: AttachPreparedAssertion :one
INSERT INTO registry_run_assertions (run_id, assertion_id, supersedes_checksum)
SELECT @run_id, a.id, @supersedes_checksum FROM registry_assertions a
WHERE a.source = 'station-prep' AND a.source_key = @source_key AND a.checksum = @checksum
ON CONFLICT (run_id, assertion_id) DO NOTHING
RETURNING assertion_id;

-- name: GetPreparedMembership :one
SELECT m.assertion_id FROM registry_run_assertions m
JOIN registry_assertions a ON a.id=m.assertion_id
WHERE m.run_id = @run_id AND a.source='station-prep' AND a.source_key = @source_key
 AND a.checksum = @checksum AND m.supersedes_checksum = @supersedes_checksum;

-- name: PreparedDanglingSupersedes :one
SELECT count(*) FROM registry_run_assertions m
JOIN registry_assertions older ON older.id = m.assertion_id
WHERE m.run_id = @run_id AND m.supersedes_checksum <> '' AND NOT EXISTS (
 SELECT 1 FROM registry_run_assertions newer_membership
 JOIN registry_assertions newer ON newer.id = newer_membership.assertion_id
 WHERE newer_membership.run_id = m.run_id AND newer.source_key = older.source_key
   AND newer.checksum = m.supersedes_checksum
   AND newer.id <> older.id
);

-- name: LinkPreparedSupersedes :execrows
-- The published edition says which line of a station is the current one, so the
-- link of an earlier edition gives way. Every edition keeps its own in the
-- membership, and that one decides what is published.
UPDATE registry_assertions older SET superseded_by = newer.id
FROM registry_run_assertions m, registry_assertions newer, registry_run_assertions n
WHERE m.run_id = @run_id AND m.assertion_id = older.id
  AND m.supersedes_checksum <> '' AND newer.checksum = m.supersedes_checksum
  AND newer.source_key = older.source_key AND n.run_id = m.run_id AND n.assertion_id = newer.id
  AND older.superseded_by IS DISTINCT FROM newer.id AND older.id <> newer.id;

-- name: RestorePreparedAssertions :execrows
-- A line that no other one of this edition replaces is a current one again.
UPDATE registry_assertions a SET superseded_by = NULL
FROM registry_run_assertions m
WHERE m.run_id = @run_id AND m.assertion_id = a.id
  AND m.supersedes_checksum = '' AND a.superseded_by IS NOT NULL;

-- name: GetPreparedRunBinding :one
SELECT prepared_manifest_sha256 FROM registry_source_runs
WHERE id = @id AND source = 'station-prep' AND state = 'complete';

-- name: ListPreparedRegistryPage :many
SELECT a.id, a.source_key, a.display_name, a.address, a.municipality_code, a.state
FROM registry_assertions a JOIN registry_run_assertions m ON m.assertion_id = a.id
WHERE m.run_id = @run_id AND a.id > @after_id
  AND a.municipality_code IS NOT NULL AND a.state IS NOT NULL
  AND a.source = 'station-prep' AND a.latitude IS NULL AND a.longitude IS NULL
 AND m.supersedes_checksum = '' AND (a.station_id IS NULL OR EXISTS (
 SELECT 1 FROM directory_stations s JOIN registry_source_runs r ON r.id= @run_id
 WHERE s.id=a.station_id AND (s.municipality_code IS DISTINCT FROM a.municipality_code OR s.state IS DISTINCT FROM a.state
 OR s.facts_source_clock IS NULL OR s.facts_source_clock<r.finished_at
 OR (s.facts_source_clock=r.finished_at AND s.facts_source_checksum<a.checksum))))
ORDER BY a.id LIMIT 100;

-- name: SetInitialRegistryLocality :one
-- B-BR-SYNC05: source-backed locality fills a missing value, confirms an equal
-- one, or replaces a canonical locality that is itself previously published
-- source evidence (an official correction) or came from the weekly survey. A
-- curated or otherwise unproven locality matches no completed source assertion
-- and still refuses (no row). An equal value is confirmed without a write: each
-- edition asks for every station.
WITH confirmed AS (
    SELECT s.id FROM directory_stations s
    WHERE s.id = @id AND s.municipality_code = @municipality_code AND s.state = @state
      AND s.locality_survey_start IS NULL
), changed AS (
UPDATE directory_stations s
SET municipality_code = @municipality_code,
    state = @state,
    locality_survey_start = NULL
WHERE s.id = @id
  AND NOT EXISTS (SELECT 1 FROM confirmed)
  AND (
    ((s.municipality_code IS NULL OR s.municipality_code = @municipality_code)
      AND (s.state IS NULL OR s.state = @state))
    OR s.locality_survey_start IS NOT NULL
    OR EXISTS(SELECT 1 FROM registry_assertions a WHERE a.station_id=s.id
      AND a.municipality_code=s.municipality_code AND a.state=s.state
      AND a.source IN ('registry-csv','registry-api','station-prep')
      AND EXISTS(SELECT 1 FROM registry_source_runs r WHERE r.state='complete' AND r.source=a.source
        AND (r.id=a.run_id OR EXISTS(SELECT 1 FROM registry_run_assertions m WHERE m.assertion_id=a.id AND m.run_id=r.id))
        AND (a.source<>'station-prep' OR (a.latitude IS NULL AND a.longitude IS NULL AND jsonb_typeof(a.address)='object' AND a.address ? 'municipio_ibge' AND a.address ? 'uf' AND r.prepared_manifest_sha256 <> '' AND r.snapshot_identity LIKE 'station-prep:%:registry-13col'))))
  )
RETURNING s.id
)
SELECT id FROM confirmed UNION ALL SELECT id FROM changed;

-- name: CountPreparedPublicationRows :one
SELECT count(*) FROM registry_assertions a JOIN registry_run_assertions m ON m.assertion_id=a.id
WHERE m.run_id = @run_id AND a.source='station-prep' AND a.municipality_code IS NOT NULL
  AND a.state IS NOT NULL AND a.latitude IS NULL AND a.longitude IS NULL AND m.supersedes_checksum = '';

-- name: CountUnpublishedPreparedRows :one
SELECT count(*) FROM registry_assertions a JOIN registry_run_assertions m ON m.assertion_id=a.id
WHERE m.run_id = @run_id AND a.source='station-prep' AND a.municipality_code IS NOT NULL
  AND a.state IS NOT NULL AND a.latitude IS NULL AND a.longitude IS NULL
 AND m.supersedes_checksum = '' AND (a.station_id IS NULL OR EXISTS (
 SELECT 1 FROM directory_stations s JOIN registry_source_runs r ON r.id= @run_id
 WHERE s.id=a.station_id AND (s.municipality_code IS DISTINCT FROM a.municipality_code OR s.state IS DISTINCT FROM a.state
 OR s.facts_source_clock IS NULL OR s.facts_source_clock<r.finished_at
 OR (s.facts_source_clock=r.finished_at AND s.facts_source_checksum<a.checksum))))
;

-- name: CountPreparedCuratedFacts :one
SELECT count(*) FROM registry_assertions a JOIN registry_run_assertions m ON m.assertion_id=a.id
JOIN directory_stations s ON s.id=a.station_id
WHERE m.run_id= @run_id AND a.source='station-prep' AND a.municipality_code IS NOT NULL
 AND a.state IS NOT NULL AND a.latitude IS NULL AND a.longitude IS NULL AND m.supersedes_checksum = ''
 AND (s.display_name IS DISTINCT FROM a.display_name OR s.address IS DISTINCT FROM a.address);

-- Resolve references only for the bounded search page; do not walk the catalog.
-- Keep the same active identifier and complete official-source predicates as
-- StationCNPJ/FindOfficialAssertion. No prepared/community trust is promoted.
-- name: SearchPageReferences :many
SELECT p.station_id::uuid AS station_id, COALESCE(i.normalized_value, '')::text AS cnpj,
    COALESCE(a.source, '')::text AS official_source,
    COALESCE(a.display_name, '')::text AS official_display_name,
    a.municipality_code AS official_municipality, a.state AS official_state,
    a.run_finished_at AS official_finished_at
FROM unnest(@station_ids::uuid[]) AS p(station_id)
LEFT JOIN LATERAL (
    SELECT normalized_value FROM directory_identifiers
    WHERE station_id = p.station_id AND kind = 'CNPJ' AND valid_to IS NULL
    LIMIT 1
) AS i ON TRUE
LEFT JOIN LATERAL (
    SELECT a.source, COALESCE(a.source_display_name,a.display_name)::text AS display_name, a.municipality_code, a.state,
        r.finished_at AS run_finished_at
    FROM registry_assertions AS a
    JOIN registry_source_runs AS r ON r.id = a.run_id
    WHERE a.source_key = i.normalized_value
        AND a.source IN ('registry-csv', 'registry-api')
        AND r.state = 'complete'
    ORDER BY r.finished_at DESC NULLS LAST, r.started_at DESC
    LIMIT 1
) AS a ON TRUE;

-- The official source of every CNPJ at once, for the nearby index: the same row
-- that SearchPageReferences finds for one.
-- name: OfficialAnchors :many
SELECT DISTINCT ON (a.source_key) a.source_key, a.source,
    COALESCE(a.source_display_name,a.display_name)::text AS display_name, a.municipality_code, a.state,
    r.finished_at AS run_finished_at
FROM registry_assertions AS a
JOIN registry_source_runs AS r ON r.id = a.run_id
WHERE a.source IN ('registry-csv', 'registry-api')
    AND r.state = 'complete'
ORDER BY a.source_key, r.finished_at DESC NULLS LAST, r.started_at DESC;

-- Community station corrections (MC-B2/B3, B-BR-COR-01..08). Owner-only
-- reads and an audited append-only decision trail; official facts are never
-- updated in place here.

-- name: CreateCorrection :one
INSERT INTO station_corrections (
    id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id
)
VALUES (
    @id, @station_id, @account_id, @field, @proposed_value, @note, @evidence_ref,
    @proximity_bucket, @client_submission_id
)
ON CONFLICT (account_id, client_submission_id) DO NOTHING
RETURNING id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id, status, reason_codes,
    created_at, updated_at, decided_at;

-- name: GetCorrection :one
SELECT id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id, status, reason_codes,
    created_at, updated_at, decided_at
FROM station_corrections
WHERE id = @id;

-- name: GetCorrectionByKey :one
SELECT id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id, status, reason_codes,
    created_at, updated_at, decided_at
FROM station_corrections
WHERE account_id = @account_id AND client_submission_id = @client_submission_id;

-- name: ListOwnedCorrections :many
SELECT id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id, status, reason_codes,
    created_at, updated_at, decided_at
FROM station_corrections AS mine
WHERE mine.account_id = @account_id
  AND (mine.created_at, mine.id) < (
      CASE WHEN sqlc.narg(after_id)::uuid IS NULL THEN 'infinity'::timestamptz
           ELSE (SELECT a.created_at FROM station_corrections AS a
                 WHERE a.account_id = @account_id AND a.id = sqlc.narg(after_id)::uuid) END,
      sqlc.narg(after_id)::uuid)
ORDER BY mine.created_at DESC, mine.id DESC
LIMIT @page_limit::int;

-- name: CountRecentCorrections :one
SELECT count(*) FROM station_corrections
WHERE account_id = @account_id AND created_at > now() - make_interval(days => 1);

-- name: CountOpenCorrections :one
SELECT count(*) FROM station_corrections
WHERE account_id = @account_id AND station_id = @station_id
  AND field = @field AND status IN ('pending', 'auto_verified');

-- The decision of a cancellation names nobody: the row may outlive the account.
-- name: CancelCorrection :execrows
WITH cancelled AS (
    UPDATE station_corrections c
    SET status = 'cancelled', updated_at = now(), decided_at = now()
    WHERE c.id = @id AND c.account_id = @account_id AND c.status = 'pending'
    RETURNING c.id
)
INSERT INTO station_correction_decisions (id, correction_id, decision, reason, decider_kind)
SELECT gen_random_uuid(), cancelled.id, 'cancelled', 'cancelled by the person who sent it', 'owner' FROM cancelled;

-- name: ListPendingCorrections :many
SELECT id, station_id, account_id, field, proposed_value, note, evidence_ref,
    proximity_bucket, client_submission_id, status, reason_codes,
    created_at, updated_at, decided_at
FROM station_corrections
WHERE status = 'pending'
ORDER BY created_at
LIMIT @page_limit::int;

-- name: DecideCorrection :execrows
UPDATE station_corrections
SET status = @status, reason_codes = @reason_codes, updated_at = now(),
    decided_at = now()
WHERE id = @id AND status = 'pending';

-- name: LockCorrectionTarget :exec
-- Decisions about one station and field wait for each other, so two accepted
-- corrections never supersede each other's rows in opposite order (COR-06).
SELECT pg_advisory_xact_lock(hashtextextended('station-correction-target:' || station_id::text || ':' || field, 0))
FROM station_corrections WHERE id = @id;

-- name: SupersedeOlderCorrections :many
-- The open corrections sent before the accepted one, for its station and field.
UPDATE station_corrections older
SET status = 'superseded', reason_codes = ARRAY['superseded'], updated_at = now(), decided_at = now()
FROM station_corrections accepted
WHERE accepted.id = @id AND accepted.status = 'accepted'
  AND older.station_id = accepted.station_id AND older.field = accepted.field
  AND older.status IN ('pending', 'auto_verified')
  AND (older.created_at, older.id) < (accepted.created_at, accepted.id)
RETURNING older.id;

-- name: CreateCorrectionDecision :one
INSERT INTO station_correction_decisions (
    id, correction_id, decision, reason, decider_kind, decider_id, evidence
)
VALUES (
    @id, @correction_id, @decision, @reason, @decider_kind, @decider_id, @evidence
)
RETURNING id, correction_id, decision, reason, decider_kind, decider_id,
    evidence, decided_at;

-- As EraseAccountSuggestions. An accepted value stays: station facts and the
-- charging links read it.
-- name: EraseAccountCorrections :execrows
WITH own AS (
    SELECT c.id, c.status IN ('pending', 'auto_verified') AS open FROM station_corrections c WHERE c.account_id = @account_id
    ORDER BY c.id LIMIT @batch_size FOR UPDATE
), audited AS (
    INSERT INTO station_correction_decisions (id, correction_id, decision, reason, decider_kind)
    SELECT gen_random_uuid(), own.id, 'cancelled', 'the account was deleted', 'owner' FROM own WHERE own.open
)
UPDATE station_corrections
SET status = CASE WHEN status IN ('pending', 'auto_verified') THEN 'cancelled' ELSE status END,
    decided_at = COALESCE(decided_at, now()), updated_at = now(),
    proposed_value = CASE WHEN status = 'accepted' THEN proposed_value ELSE '{}'::jsonb END,
    note = '', evidence_ref = '', proximity_bucket = '',
    account_id = id, client_submission_id = id::text
WHERE id IN (SELECT own.id FROM own);
