-- Two more tables that wait for a share of their rows (000367). During a burst
-- the planner still sees a quiet queue and may read and sort all waiting jobs
-- for each claim. Five runs each, 86,000 finished jobs beside them: with 1,500
-- waiting a claim read about 780 blocks, and 120 to 263 when the statistics were
-- taken again every 500 jobs; with 3,000 waiting 1,600 to 4,600, and 156 to 313.
-- A tenth of the queue is more than 8,000 changes, so such a burst was over
-- before the statistics came. The vacuum number keeps up with it; it made the
-- table no smaller in the same runs.
-- fillfactor stays: every change of a job changes an indexed column, so no
-- update could stay in its page (0 of 679,726 in production).
ALTER TABLE job_queue SET (
    autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 1000,
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 2000);
-- A fifth of the registry rows is 169,000. On 2026-12-30 it held 126,607 dead
-- ones whose space no edition could use again.
ALTER TABLE registry_assertions SET (
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 20000);
