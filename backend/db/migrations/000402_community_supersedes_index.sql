-- 000402: who corrected an observation (B-BR-PR28). Every price read asks it,
-- and through the contributor index it read all the rows of the author.
CREATE INDEX community_observations_supersedes_idx
    ON community_observations (supersedes_id) WHERE supersedes_id IS NOT NULL;
