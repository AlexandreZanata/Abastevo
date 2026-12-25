-- The review of a survey week (B-BR-SOURCE-07 to 14).

-- name: SheetRuns :many
-- Every import of one file content for one survey week, newest first.
SELECT run.source_url, run.parser_version, run.status, run.error_summary
FROM official_import_runs AS run
JOIN official_revisions AS r ON r.import_run_id = run.id
WHERE run.source_checksum = @source_checksum
    AND r.survey_start = @survey_start AND r.survey_end = @survey_end
ORDER BY run.started_at DESC, run.id DESC;
