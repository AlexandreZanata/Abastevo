-- 000372: notes on charging observations wait for a review (B-BR-EV-13).
-- Append-only.
--
-- A note is public only while the approved revision is the current one. The
-- column starts empty, so every existing note waits, and a correction written
-- by an older binary unpublishes the text instead of publishing it unread.
ALTER TABLE charging_observations ADD COLUMN note_approved_revision BIGINT
    CHECK (note_approved_revision > 0);
