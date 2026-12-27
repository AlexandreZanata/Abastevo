-- 000482: 000481 answers what this partial index was read for, and no query asks
-- for unconsumed challenges by expiry. Without consumed_at in an index,
-- consuming a challenge no longer writes to every index of the table.
-- Alone in its file: it stops every read of the challenges until it is
-- committed, and a blocked try must not undo the index built before it.
DROP INDEX identity_challenges_expiry_idx;
