-- B-BR-FIS-037. Keep one organization-local row per paid term. A zero
-- start means no instrumented admission has committed on this term yet.
-- Use the same forced RLS policies and runtime grants as the paid count.
ALTER TABLE org_fiscal_usage
 ADD COLUMN observed_from bigint NOT NULL DEFAULT 0,
 ADD COLUMN replays bigint NOT NULL DEFAULT 0,
 ADD COLUMN refusals bigint NOT NULL DEFAULT 0,
 ADD COLUMN quota_exceeded bigint NOT NULL DEFAULT 0,
 ADD COLUMN rate_limited bigint NOT NULL DEFAULT 0,
 ADD CONSTRAINT org_fiscal_usage_activity CHECK (
  replays BETWEEN 0 AND 9007199254740991 AND refusals BETWEEN 0 AND 9007199254740991
  AND quota_exceeded BETWEEN 0 AND refusals
  AND rate_limited BETWEEN 0 AND refusals - quota_exceeded
  AND ((observed_from=0 AND replays=0 AND refusals=0)
       OR (observed_from>=term_start AND observed_from<term_end))
 );
