-- name: EndedWatermark :one
-- The one-time filter prevents both count subplans from running on open
-- sessions, including when a device sends one fix every three seconds.
SELECT (SELECT count(*) FROM org_tracking_segments g
        WHERE g.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND g.session_id=CAST(@session::text AS uuid))::bigint AS segments,
       (SELECT count(*) FROM org_tracking_transitions x
        WHERE x.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND x.session_id=CAST(@session::text AS uuid))::bigint AS transitions
WHERE EXISTS (SELECT 1 FROM org_tracking_transitions t
    WHERE t.org_id=CAST(sqlc.arg('org_id')::text AS uuid) AND t.session_id=CAST(@session::text AS uuid) AND t.state='ENDED');
