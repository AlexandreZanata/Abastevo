-- 000390: the agenda of the forum (B-BR-FOR-20). One row says when a post goes
-- out and which revision was approved for that. Cancelling deletes the row; the
-- post stays a draft and the audit keeps the action.
CREATE TABLE forum_post_schedules (
    post_id UUID PRIMARY KEY REFERENCES forum_posts (id) ON DELETE CASCADE,
    publish_at TIMESTAMPTZ NOT NULL,
    approved_revision INTEGER NOT NULL CHECK (approved_revision >= 1),
    format TEXT NOT NULL CHECK (format IN ('NEWS', 'REPORT', 'ARTICLE')),
    state TEXT NOT NULL DEFAULT 'SCHEDULED' CHECK (state IN ('SCHEDULED', 'PUBLISHED', 'FAILED')),
    failure_code TEXT CHECK (failure_code <> ''),
    admin_audit_ref TEXT NOT NULL CHECK (admin_audit_ref <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CHECK ((state = 'FAILED') = (failure_code IS NOT NULL))
);

-- The worker asks for due posts every minute. Only waiting rows are here.
CREATE INDEX forum_post_schedules_due_idx ON forum_post_schedules (publish_at, post_id)
    WHERE state = 'SCHEDULED';
