-- 000540: health of the modules of the product (B-BR-MODULE-01 to 08).
-- module_samples counts what each module answered in five minutes and is kept for
-- eight days. module_signals is the memory of each signal between two looks and
-- the proof that somebody looks. module_incidents is the history, kept for 400
-- days. All of them hold names of the code, codes, times and counts: no person, no
-- address, no text that came from outside. The previous release does not read them.
CREATE TABLE module_samples (
    bucket TIMESTAMPTZ NOT NULL,
    module TEXT NOT NULL,
    answered BIGINT NOT NULL,
    failed BIGINT NOT NULL,
    refused BIGINT NOT NULL,
    slow BIGINT NOT NULL,
    PRIMARY KEY (bucket, module),
    CONSTRAINT module_samples_module_check CHECK (module ~ '^[a-z][a-z0-9-]{1,39}$'),
    CONSTRAINT module_samples_counts_check CHECK (
        answered >= 0 AND refused >= 0 AND failed BETWEEN 0 AND answered AND slow BETWEEN 0 AND answered)
);

CREATE TABLE module_signals (
    module TEXT NOT NULL,
    signal TEXT NOT NULL,
    open BOOLEAN NOT NULL,
    level TEXT NOT NULL,
    bad INTEGER NOT NULL,
    clean INTEGER NOT NULL,
    -- The last look, also when it failed, and what it saw.
    looked_at TIMESTAMPTZ NOT NULL,
    look TEXT NOT NULL,
    detail TEXT NOT NULL,
    PRIMARY KEY (module, signal),
    CONSTRAINT module_signals_names_check CHECK (
        module ~ '^[a-z][a-z0-9-]{1,39}$' AND signal ~ '^[a-z][a-z0-9-]{1,39}$'),
    CONSTRAINT module_signals_level_check CHECK (
        level IN ('HEALTHY', 'DEGRADED', 'BROKEN') AND look IN ('HEALTHY', 'DEGRADED', 'BROKEN', 'UNKNOWN')),
    CONSTRAINT module_signals_open_check CHECK (open = (level <> 'HEALTHY')),
    CONSTRAINT module_signals_streaks_check CHECK (bad BETWEEN 0 AND 1000 AND clean BETWEEN 0 AND 1000),
    CONSTRAINT module_signals_detail_check CHECK (detail ~ '^[0-9A-Za-z .,:;%=_/-]{0,200}$')
);

CREATE TABLE module_incidents (
    id UUID PRIMARY KEY,
    module TEXT NOT NULL,
    signal TEXT NOT NULL,
    -- The worst level of the incident.
    level TEXT NOT NULL,
    detail TEXT NOT NULL,
    -- The release that was running when it began.
    revision TEXT NOT NULL,
    opened_at TIMESTAMPTZ NOT NULL,
    closed_at TIMESTAMPTZ,
    CONSTRAINT module_incidents_names_check CHECK (
        module ~ '^[a-z][a-z0-9-]{1,39}$' AND signal ~ '^[a-z][a-z0-9-]{1,39}$'),
    CONSTRAINT module_incidents_level_check CHECK (level IN ('DEGRADED', 'BROKEN')),
    CONSTRAINT module_incidents_detail_check CHECK (detail ~ '^[0-9A-Za-z .,:;%=_/-]{0,200}$'),
    CONSTRAINT module_incidents_revision_check CHECK (revision ~ '^[0-9A-Za-z._-]{0,64}$'),
    CONSTRAINT module_incidents_time_check CHECK (closed_at IS NULL OR closed_at >= opened_at)
);
CREATE UNIQUE INDEX module_incidents_open_unique ON module_incidents (module, signal) WHERE closed_at IS NULL;
CREATE INDEX module_incidents_recent_idx ON module_incidents (opened_at DESC);
