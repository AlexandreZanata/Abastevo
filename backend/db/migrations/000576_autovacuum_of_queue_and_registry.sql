-- Two more tables that wait for a share of their rows (000367). The planner
-- still sees a quiet queue when some thousand jobs arrive at once, and keeps a
-- plan that reads and sorts all of them for each claim: with 2,000 jobs waiting,
-- 2,002 blocks a claim before ANALYZE and 34 after it. A tenth of the queue is
-- more than 8,000 changes, so a burst was often over before the statistics came.
-- fillfactor stays: every change of a job changes an indexed column, so no
-- update could stay in its page (0 of 679,726 in production).
ALTER TABLE job_queue SET (
    autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 1000,
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 2000);
-- A fifth of the registry rows is 169,000. On 2026-12-30 it held 126,607 dead
-- ones whose space no edition could use again.
ALTER TABLE registry_assertions SET (
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 20000);
