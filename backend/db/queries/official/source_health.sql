-- What the daily source check reads of the survey (B-BR-HEALTH-04, B-BR-HEALTH-08).

-- name: NewestNationalMean :one
-- The mean of a fuel over every station of the newest published week that has its
-- city averages.
SELECT r.survey_end, (sum(w.sum_milli_brl) / sum(w.station_count))::bigint AS mean_milli_brl
FROM official_revisions AS r
JOIN official_current_revisions AS c ON c.revision_id = r.id
JOIN official_city_weeks AS w ON w.revision_id = r.id
WHERE r.status = 'published' AND r.survey_end >= @since AND w.fuel_product = @fuel_product AND w.unit = @unit
GROUP BY r.id, r.survey_end
ORDER BY r.survey_end DESC
LIMIT 1;
