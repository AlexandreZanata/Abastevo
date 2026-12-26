-- name: CountAndroidCrash :exec
INSERT INTO android_crash_counts(day, signature, report)
VALUES ((now() AT TIME ZONE 'UTC')::date, $1, $2)
ON CONFLICT (day, signature) DO UPDATE
SET occurrences = android_crash_counts.occurrences + 1;

-- name: TopAndroidCrashes :many
WITH totals AS (
    SELECT signature, MAX(day)::date AS latest, SUM(occurrences)::bigint AS total
    FROM android_crash_counts
    WHERE day >= (now() AT TIME ZONE 'UTC')::date - 89
    GROUP BY signature
    ORDER BY total DESC, signature
    LIMIT 100
)
SELECT totals.signature, totals.total, c.report
FROM totals JOIN android_crash_counts c ON c.signature = totals.signature AND c.day = totals.latest
ORDER BY totals.total DESC, totals.signature;

-- name: OldestOverdueCrash :one
SELECT ((day + 90)::timestamp AT TIME ZONE 'UTC')::timestamptz AS overdue
FROM android_crash_counts
WHERE day < (now() AT TIME ZONE 'UTC')::date - 89
ORDER BY day, signature LIMIT 1;

-- name: PurgeAndroidCrashes :execrows
DELETE FROM android_crash_counts
WHERE (day, signature) IN (
    SELECT day, signature FROM android_crash_counts
    WHERE day < (now() AT TIME ZONE 'UTC')::date - 89
    ORDER BY day, signature LIMIT $1 FOR UPDATE
);
