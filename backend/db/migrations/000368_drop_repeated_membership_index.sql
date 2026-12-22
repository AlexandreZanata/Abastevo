-- registry_membership_assertion_idx (assertion_id, run_id) starts with the only
-- column of this index and answers the same lookups. Every membership of a
-- registry run was written into both.
DROP INDEX registry_run_assertions_assertion_idx;
