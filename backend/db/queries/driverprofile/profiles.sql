-- name: DriverStats :many
-- Eligibility follows the latest observation decision. Attribution tokens
-- are joined here only and cannot enter the public response.
-- display_name is the owner's confirmed public name; the login alias never leaves.
SELECT driver.alias, a.display_name AS public_name, count(DISTINCT o.id)::bigint AS contributions,
       EXISTS (SELECT 1 FROM community_driver_photos p
               WHERE p.account_id = a.id AND p.state = 'active') AS has_photo
FROM accounts a
JOIN community_driver_aliases driver ON driver.account_id = a.id
JOIN account_contributor_bindings b ON b.account_id = a.id
JOIN identity_contributors i ON i.id::text = b.contributor_id AND i.status = 'active' AND i.deleted_at IS NULL
LEFT JOIN community_observations o ON o.contributor_ref = i.attribution_token
    AND o.hidden_at IS NULL AND o.deleted_at IS NULL
    AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id = o.id
         ORDER BY d.sequence DESC LIMIT 1) = 'VALIDATED'
    AND (@uf::text = '' OR EXISTS (
        SELECT 1 FROM directory_stations s WHERE s.id = o.station_id AND s.state = @uf::text
        AND (@city::text = '' OR s.municipality_code = @city::text)))
WHERE a.status = 'active'
  AND (@public_alias::text = '' OR driver.alias = @public_alias::text)
GROUP BY a.id, driver.alias
HAVING @public_alias::text <> '' OR count(o.id) > 0
ORDER BY contributions DESC, driver.alias ASC
LIMIT @max_rows::int;

-- name: LockDriver :exec
SELECT pg_advisory_xact_lock(hashtextextended('driver-photo:' || @owner::text, 0));

-- name: DriverAlias :one
SELECT alias FROM community_driver_aliases WHERE account_id = @owner::uuid;

-- name: PublicDriverPhoto :one
SELECT p.id::text AS object_id, p.digest
FROM community_driver_photos p
JOIN accounts a ON a.id = p.account_id AND a.status = 'active'
JOIN community_driver_aliases driver ON driver.account_id = a.id
WHERE p.state = 'active' AND driver.alias = @alias::text
AND EXISTS (SELECT 1 FROM account_contributor_bindings b
            JOIN identity_contributors i ON i.id::text = b.contributor_id
            WHERE b.account_id = a.id AND i.status = 'active' AND i.deleted_at IS NULL);

-- name: RetireDriverPhotos :exec
UPDATE community_driver_photos SET account_id = NULL, digest = NULL,
    state = 'retired', cleanup_after = COALESCE(cleanup_after, now())
WHERE account_id = @owner::uuid AND (state = @kind::text OR @kind::text = 'all');

-- name: ReserveDriverPhoto :one
INSERT INTO community_driver_photos (id, account_id, state, digest, cleanup_after)
VALUES (gen_random_uuid(), @owner::uuid, 'pending', @digest, now() + interval '5 minutes')
RETURNING id::text AS object_id;

-- name: PublishDriverPhoto :execrows
UPDATE community_driver_photos SET state = 'active', cleanup_after = NULL
WHERE account_id = @owner::uuid AND id = @object_id::uuid AND state = 'pending'
  AND cleanup_after > now();

-- name: ClaimDriverPhotoCleanup :many
WITH claimed AS (
 SELECT id FROM community_driver_photos WHERE cleanup_after <= now()
 ORDER BY cleanup_after, id LIMIT 10 FOR UPDATE SKIP LOCKED
)
UPDATE community_driver_photos p SET state = 'retired', account_id = NULL, digest = NULL,
  cleanup_after = now() + interval '2 minutes'
FROM claimed WHERE p.id = claimed.id
RETURNING p.id::text AS object_id;

-- name: FinishDriverPhotoCleanup :exec
DELETE FROM community_driver_photos WHERE id = @object_id::uuid AND state = 'retired';

-- name: LockPublishedDriverPhoto :one
-- Serializes reports, removal and replacement of one exact photo.
SELECT account_id, digest FROM community_driver_photos
WHERE id = @object_id::uuid AND state = 'active'
FOR UPDATE;

-- name: DriverPhotoReport :one
SELECT id::text AS report_id, reason, created_at FROM community_driver_photo_reports
WHERE reporter_account_id = @reporter::uuid AND photo_id = @photo_id::uuid;

-- name: RecentDriverPhotoReports :one
SELECT count(*)::int AS reports, COALESCE(min(created_at), @since)::timestamptz AS oldest
FROM community_driver_photo_reports
WHERE reporter_account_id = @reporter::uuid AND created_at > @since;

-- name: InsertDriverPhotoReport :one
INSERT INTO community_driver_photo_reports
    (id, reporter_account_id, photo_id, reason, moderation_case_id, created_at)
VALUES (gen_random_uuid(), @reporter::uuid, @photo_id::uuid, @reason, @moderation_case_id::uuid, @created_at)
RETURNING id::text AS report_id;

-- name: RecordDriverPhotoRemoval :exec
INSERT INTO community_driver_photo_removals (account_id, digest)
VALUES (@owner::uuid, @digest) ON CONFLICT DO NOTHING;

-- name: DriverPhotoWasRemoved :one
SELECT EXISTS (SELECT 1 FROM community_driver_photo_removals
               WHERE account_id = @owner::uuid AND digest = @digest);

-- name: PublishedDriverPhotoAlias :one
-- Restricted operator read: where the reported photo is public now.
SELECT driver.alias FROM community_driver_photos p
JOIN community_driver_aliases driver ON driver.account_id = p.account_id
WHERE p.id = @object_id::uuid AND p.state = 'active';
