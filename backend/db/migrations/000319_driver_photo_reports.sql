-- 000319: report and moderate public driver photos
-- (B-BR-DRIVER-PHOTO-02…04, Google Play UGC policy). Append-only.

-- 1. A report opens one case on the exact photo, never on the account.
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_target_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_target_check CHECK (target_type IN (
    'OBSERVATION',
    'DISPUTE',
    'CONTRIBUTOR',
    'EVIDENCE',
    'COMMENT',
    'CONTRIBUTION',
    'STATION_CLAIM',
    'QUALITY_REPORT',
    'FORUM_POST',
    'FORUM_COMMENT',
    'COMMUNITY_ACCOUNT',
    'DRIVER_PHOTO'
));

-- 2. One receipt per reporter and photo. Photo rows disappear after their
-- cleanup, so photo_id carries no foreign key. The receipt leaves with its
-- case when closed cases reach their retention limit.
CREATE TABLE community_driver_photo_reports (
    id UUID PRIMARY KEY,
    reporter_account_id UUID NOT NULL REFERENCES accounts (id),
    photo_id UUID NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN (
        'SEXUAL', 'VIOLENCE', 'HATE', 'HARASSMENT', 'IMPERSONATION', 'ILLEGAL', 'SPAM', 'OTHER')),
    moderation_case_id UUID NOT NULL REFERENCES moderation_cases (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT community_driver_photo_reports_once UNIQUE (reporter_account_id, photo_id)
);
CREATE INDEX community_driver_photo_reports_quota
    ON community_driver_photo_reports (reporter_account_id, created_at);
CREATE INDEX community_driver_photo_reports_case
    ON community_driver_photo_reports (moderation_case_id);

-- 3. Digests of images moderation removed from an account. The same account
-- cannot publish them again. No image bytes or object keys are kept.
CREATE TABLE community_driver_photo_removals (
    account_id UUID NOT NULL REFERENCES accounts (id),
    digest BYTEA NOT NULL CHECK (octet_length(digest) = 32),
    removed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, digest)
);

-- 4. Account deletion also forgets both. Retiring the photos comes first: it
-- waits for a removal in flight, whose digest the later DELETE then sees.
CREATE OR REPLACE FUNCTION retire_deleted_driver_photos() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE community_driver_photos SET account_id = NULL, digest = NULL,
        state = 'retired', cleanup_after = COALESCE(cleanup_after, now())
    WHERE account_id = NEW.id;
    DELETE FROM community_driver_photo_removals WHERE account_id = NEW.id;
    DELETE FROM community_driver_photo_reports WHERE reporter_account_id = NEW.id;
    RETURN NEW;
END $$;
