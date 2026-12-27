-- 000481: retention purges every expired challenge, consumed or not, but the
-- index held only the unconsumed ones: each batch of 500 read and sorted the
-- whole table. The next migration drops that index.
-- Signed requests wait while this one is built, because each creates and
-- consumes a challenge.
CREATE INDEX identity_challenges_expires_idx ON identity_challenges (expires_at);
