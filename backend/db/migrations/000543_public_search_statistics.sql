-- The public search orders by id, so the planner chooses between walking the
-- stations in that order and the trigram index by how many names it expects to
-- match. With the default sample of 100 values the answer changed with each
-- ANALYZE: a rare name was sometimes looked for in the whole table (20 to 285 ms
-- instead of about 1 ms). 300 values gave the right plan in every one of 200
-- draws on a copy of the production data, for 0.2 ms more of planning; 1000 cost
-- 2 ms and found nothing more. Neither statement stops reads or writes.
ALTER TABLE directory_stations ALTER COLUMN public_search_name SET STATISTICS 300;
ANALYZE directory_stations (public_search_name);
