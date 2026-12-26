-- 000501: daily state of every data source (B-BR-HEALTH-01 to 09).
-- source_checks keeps one row for each source and day, written by the source-health
-- job and deleted after 400 days. source_reports keeps the last word of the programs
-- that load a source outside of the worker and leave nothing here when they refuse a
-- file or find nothing new; until one of them writes, its source is judged by the
-- age of its data. Both hold codes, days and counts: no row of a source, no CNPJ, no
-- personal data. The previous release does not read them.
CREATE TABLE source_checks (
    source TEXT NOT NULL,
    -- The UTC day of the check.
    checked_on DATE NOT NULL,
    state TEXT NOT NULL,
    -- Empty for a healthy source without a note.
    reason TEXT NOT NULL,
    -- The first day with this state and reason.
    since DATE NOT NULL,
    -- The newest good edition, and the day from which its age is counted.
    edition TEXT NOT NULL,
    edition_on DATE,
    detail TEXT NOT NULL,
    -- The last answer of the source that said something, and why the request of this
    -- day got none.
    answer TEXT NOT NULL,
    failure TEXT NOT NULL,
    failed_days INTEGER NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (source, checked_on),
    CONSTRAINT source_checks_source_check CHECK (source ~ '^[a-z][a-z0-9-]{2,39}$'),
    CONSTRAINT source_checks_state_check CHECK (state IN ('HEALTHY', 'LATE', 'CHANGED', 'HELD', 'UNREACHABLE', 'OFF')),
    CONSTRAINT source_checks_codes_check CHECK (
        reason ~ '^[a-z0-9-]{0,40}$' AND answer ~ '^[a-z0-9-]{0,40}$' AND failure ~ '^[a-z0-9-]{0,40}$'),
    CONSTRAINT source_checks_reason_check CHECK (state = 'HEALTHY' OR reason <> ''),
    CONSTRAINT source_checks_since_check CHECK (since <= checked_on),
    CONSTRAINT source_checks_edition_check CHECK (edition ~ '^[0-9A-Za-z .:/_-]{0,60}$'),
    CONSTRAINT source_checks_detail_check CHECK (length(detail) <= 300 AND detail ~ '^[0-9A-Za-z .,:;%+()/_-]*$'),
    CONSTRAINT source_checks_failed_check CHECK (failed_days >= 0 AND (failed_days = 0) = (failure = ''))
);
CREATE INDEX source_checks_day_idx ON source_checks (checked_on);

CREATE TABLE source_reports (
    source TEXT PRIMARY KEY,
    outcome TEXT NOT NULL,
    -- Why the newest edition is held. A good edition may carry a note.
    reason TEXT NOT NULL,
    edition TEXT NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT source_reports_source_check CHECK (source ~ '^[a-z][a-z0-9-]{2,39}$'),
    CONSTRAINT source_reports_outcome_check CHECK (outcome IN ('ok', 'held')),
    CONSTRAINT source_reports_reason_check CHECK (reason ~ '^[a-z0-9-]{0,40}$' AND (outcome = 'ok' OR reason <> '')),
    CONSTRAINT source_reports_edition_check CHECK (edition ~ '^[0-9A-Za-z .:/_-]{0,60}$')
);
