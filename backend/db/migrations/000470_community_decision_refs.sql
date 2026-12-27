-- 000470: a community decision keeps the moderation case that caused it and the
-- job that ran it, so both can be found from the history. Empty means none, and
-- the decisions stored before this column stay empty.
ALTER TABLE community_observation_decisions
    ADD COLUMN case_ref TEXT NOT NULL DEFAULT '',
    ADD COLUMN command_ref TEXT NOT NULL DEFAULT '';
