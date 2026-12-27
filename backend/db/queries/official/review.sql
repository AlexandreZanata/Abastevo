-- The review of a survey week (B-BR-SOURCE-07 to 14).

-- name: SheetRuns :many
-- Every import of one file content for one survey week, newest first.
SELECT run.source_url, run.parser_version, run.status, run.error_summary
FROM official_import_runs AS run
JOIN official_revisions AS r ON r.import_run_id = run.id
WHERE run.source_checksum = @source_checksum
    AND r.survey_start = @survey_start AND r.survey_end = @survey_end
ORDER BY run.started_at DESC, run.id DESC;

-- name: CompareRevisionFuels :many
-- Each fuel of a week beside an older one. A station counts with its newest price,
-- and the ratio only with the stations of both weeks (B-BR-SOURCE-10). One pass
-- without a join: the new rows are not in the statistics of the table yet.
WITH stations AS (
    SELECT fuel_product, station_id,
        count(*) FILTER (WHERE revision_id = @revision_id) AS rows_now,
        count(*) FILTER (WHERE revision_id = @base_id) AS rows_before,
        (array_agg(amount_milli_brl ORDER BY collected_on DESC, source_row)
            FILTER (WHERE revision_id = @revision_id))[1]::float8 AS price,
        (array_agg(amount_milli_brl ORDER BY collected_on DESC, source_row)
            FILTER (WHERE revision_id = @base_id))[1]::float8 AS price_before
    FROM official_station_prices
    WHERE revision_id IN (@revision_id, @base_id)
    GROUP BY fuel_product, station_id
)
SELECT fuel_product,
    sum(rows_now)::bigint AS rows_now,
    sum(rows_before)::bigint AS rows_before,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY price), 0)::float8 AS median,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY price_before), 0)::float8 AS median_before,
    count(price / price_before) AS pairs,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY price / price_before), 0)::float8 AS pair_ratio
FROM stations
GROUP BY fuel_product
ORDER BY fuel_product;

-- name: RevisionCityRows :many
SELECT municipality_code, sum(observation_count)::bigint AS observations
FROM official_city_weeks
WHERE revision_id = @revision_id
GROUP BY municipality_code;

-- name: SheetAcceptances :many
-- What somebody accepted of one file content for one survey week, newest first.
SELECT id, reasons, note, operator_id, accepted_at
FROM source_acceptances
WHERE source = @source AND source_checksum = @source_checksum AND edition = @edition
ORDER BY accepted_at DESC, id DESC;

-- name: AcceptSheet :execrows
INSERT INTO source_acceptances (id, source, source_checksum, edition, reasons, note, operator_id)
VALUES (@id, @source, @source_checksum, @edition, @reasons, @note, @operator_id)
ON CONFLICT (source, source_checksum, edition, reasons) DO NOTHING;

-- name: LastSheetOfEachWeek :many
-- The newest finished reading of each survey week since a day. The week is held
-- when that reading was refused.
SELECT DISTINCT ON (r.survey_start, r.survey_end)
    r.survey_start, r.survey_end, r.supersedes_revision_id, run.source_url, run.source_checksum,
    run.parser_version, run.status, run.row_counts, run.error_summary, run.finished_at
FROM official_import_runs AS run
JOIN official_revisions AS r ON r.import_run_id = run.id
WHERE r.survey_start >= @since AND run.status <> 'running' AND starts_with(run.parser_version, @reader::text)
ORDER BY r.survey_start, r.survey_end, run.started_at DESC, run.id DESC;
