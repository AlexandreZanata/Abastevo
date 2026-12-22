-- EMP-BACK-004 (B-BR-EMP-686..689). The administration panel walks the platform
-- index newest first, whole or in one state. These two indexes keep each page
-- to the rows it shows. No column, function, policy or privilege changes: the
-- name and the numbers of a company still need that company's own scope.
CREATE INDEX org_platform_by_date_idx ON org_platform_index(requested_at DESC,org_id DESC)
 WHERE state<>'UNINITIALIZED';
CREATE INDEX org_platform_by_state_idx ON org_platform_index(state,requested_at DESC,org_id DESC)
 WHERE state<>'UNINITIALIZED';
