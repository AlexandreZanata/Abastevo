-- 000330: finds finished scheduled runs for bounded retention without
-- scanning the queue. Business jobs keep their rows: their dedupe key is what
-- makes the work exactly-once.
CREATE INDEX job_queue_finished_schedule_idx ON job_queue (created_at)
    WHERE status = 'done' AND starts_with(dedupe_key, 'schedule:');
