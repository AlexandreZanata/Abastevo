-- 000475: the erasure of an account also removes the text of its comments and
-- keeps the row as a deleted mark, so a deleted comment may be empty
-- (B-BR-F07). A live comment still needs text. The previous binary writes
-- nothing that the new rule refuses.
ALTER TABLE feedback_comments DROP CONSTRAINT feedback_comments_text_check;
ALTER TABLE feedback_comments ADD CONSTRAINT feedback_comments_text_check
    CHECK (text <> '' OR deleted_at IS NOT NULL);
-- Comments whose text an erasure still has to remove.
CREATE INDEX feedback_comments_erasure_idx ON feedback_comments (account_id) WHERE text <> '';
