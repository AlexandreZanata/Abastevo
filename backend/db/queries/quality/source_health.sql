-- What the daily source check reads of the quality sources (B-BR-HEALTH-04).

-- name: NewestSampleDay :one
-- No sample was taken after its file was published here: such a day is a typing error.
SELECT observed_on FROM quality_assays
WHERE revision_id = @revision_id AND observed_on <= @published_on
ORDER BY observed_on DESC
LIMIT 1;
