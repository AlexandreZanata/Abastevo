-- Signed community requests using the external camera cannot renew at shutter time.
-- Preserve every existing receipt, the legacy two-minute cap and the separate 24-hour check.
ALTER TABLE community_photo_captures
    DROP CONSTRAINT community_photo_captures_check,
    ADD CONSTRAINT community_photo_captures_camera_deadline CHECK (
        camera_expires_at > issued_at AND (
            camera_expires_at <= issued_at + interval '2 minutes'
            OR (policy_version = 'photo-capture-community-v2'
                AND camera_expires_at = issued_at + interval '10 minutes')
        )
    );
