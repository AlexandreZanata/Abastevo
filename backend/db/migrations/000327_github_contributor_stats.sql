-- 000327: persist GitHub repository contributor commit statistics alongside
-- the existing snapshot logins so both the app and admin API can display
-- contribution counts and percentages without hitting GitHub on every read.
-- Additive columns only; existing rows default safely to empty array / empty source.
ALTER TABLE github_contributor_snapshots
    ADD COLUMN stats JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN stats_source TEXT NOT NULL DEFAULT '';
