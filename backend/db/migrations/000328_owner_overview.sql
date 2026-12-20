-- Closed aggregate vocabulary. No visitor identifiers, account relationships
-- or granular region records. Keep the legacy four counters intact.
ALTER TABLE usage_daily_counts DROP CONSTRAINT usage_daily_counts_step_check;
ALTER TABLE usage_daily_counts ADD CONSTRAINT usage_daily_counts_step_check CHECK (
    step IN ('price_reads','premium_status_checks','premium_catalog_reads','purchase_verifications',
             'errors_5xx','checkouts','editions')
    OR step ~ '^(visit|play_click):(home|pauta|prices|guide|other)$'
    OR step ~ '^(requests|accounts|visits):(unknown|AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)$'
);
CREATE TABLE usage_play_installs (
    day date PRIMARY KEY CHECK (isfinite(day)),
    installs bigint NOT NULL CHECK (installs BETWEEN 0 AND 2147483647),
    imported_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    operator_id text NOT NULL CHECK (length(operator_id) BETWEEN 1 AND 100)
);
REVOKE ALL ON usage_play_installs FROM PUBLIC;
CREATE INDEX accounts_created_id_idx ON accounts (created_at DESC,id DESC);
