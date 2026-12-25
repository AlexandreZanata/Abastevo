-- 000481: retention purges every expired challenge, consumed or not, but the
-- index held only the unconsumed ones: each batch of 500 read and sorted the
-- whole table. No query asks for unconsumed challenges by expiry.
-- Without consumed_at in an index, consuming a challenge no longer writes to
-- every index of the table. New challenges wait while the index is built.
CREATE INDEX identity_challenges_expires_idx ON identity_challenges (expires_at);
DROP INDEX identity_challenges_expiry_idx;
