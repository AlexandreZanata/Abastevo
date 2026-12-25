-- What the daily source check reads of the quality sources (B-BR-HEALTH-04).

-- name: NewestSampleDay :one
SELECT observed_on FROM quality_assays WHERE revision_id = @revision_id ORDER BY observed_on DESC LIMIT 1;
