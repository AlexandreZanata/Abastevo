-- Active defence (docs/security/active-defense.md, ADR-036): the mode, what
-- each process reports, incidents, orders of the owner and the spending on
-- diagnosis. No address and no account is stored, not even in part
-- (B-BR-DEF-12). Additive: earlier images ignore these tables.

CREATE TABLE defense_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    mode text NOT NULL DEFAULT 'off' CHECK (mode IN ('off', 'observe', 'suggest', 'act')),
    ai boolean NOT NULL DEFAULT false,
    -- Every change gets a new revision; a process confirms the one it follows.
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    changed_at timestamptz NOT NULL DEFAULT now(),
    changed_by text NOT NULL DEFAULT 'install' CHECK (changed_by IN ('install', 'backoffice', 'server')),
    noticed_revision bigint NOT NULL DEFAULT 1,
    -- The last summary of medium incidents, so cheap noise sends few notices.
    digest_at timestamptz NOT NULL DEFAULT '-infinity'
);
INSERT INTO defense_settings DEFAULT VALUES;

-- One row for each API process. A restart is a new process.
CREATE TABLE defense_instances (
    id uuid PRIMARY KEY,
    server text NOT NULL CHECK (server IN ('primary', 'follower')),
    started_at timestamptz NOT NULL,
    reported_at timestamptz NOT NULL DEFAULT now(),
    mode text NOT NULL CHECK (mode IN ('off', 'observe', 'suggest', 'act')),
    why text NOT NULL CHECK (why IN ('chosen', 'ceiling', 'stopped', 'broken', 'starting')),
    revision bigint NOT NULL,
    status jsonb NOT NULL CHECK (jsonb_typeof(status) = 'object' AND octet_length(status::text) <= 65536),
    -- The process ended on purpose. Another one of the server takes its place.
    left_at timestamptz,
    silence_noticed boolean NOT NULL DEFAULT false
);

-- What the worker can do, so the backoffice tells a missing alert route or
-- provider. No key and no address of a provider.
CREATE TABLE defense_keeper (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    reported_at timestamptz NOT NULL,
    state jsonb NOT NULL CHECK (jsonb_typeof(state) = 'object' AND octet_length(state::text) <= 8192)
);

CREATE TABLE defense_incidents (
    id uuid PRIMARY KEY,
    -- Not a foreign key: the incident outlives the row of its process.
    instance_id uuid NOT NULL,
    server text NOT NULL CHECK (server IN ('primary', 'follower')),
    rule text NOT NULL CHECK (rule IN ('flood', 'harvest', 'guessing', 'write_abuse', 'probing', 'flood_spread', 'overload',
        'guessing_spread', 'signup_burst', 'webhook_forgery', 'admin_attempt', 'failures')),
    severity smallint NOT NULL CHECK (severity BETWEEN 0 AND 3),
    opened_at timestamptz NOT NULL,
    last_at timestamptz NOT NULL,
    closed_at timestamptz,
    close_reason text NOT NULL DEFAULT '' CHECK (close_reason IN ('', 'quiet', 'off', 'restart')),
    reopened integer NOT NULL DEFAULT 0 CHECK (reopened >= 0),
    highest integer NOT NULL CHECK (highest >= 0),
    threshold integer NOT NULL CHECK (threshold > 0),
    minutes smallint NOT NULL CHECK (minutes BETWEEN 1 AND 60),
    clients integer NOT NULL CHECK (clients >= 0),
    limit_hit boolean NOT NULL DEFAULT false,
    regions jsonb NOT NULL CHECK (jsonb_typeof(regions) = 'object' AND octet_length(regions::text) <= 4096),
    suspects jsonb NOT NULL CHECK (jsonb_typeof(suspects) = 'array' AND octet_length(suspects::text) <= 32768),
    -- The highest severity already sent to the owner; -1 is none.
    noticed smallint NOT NULL DEFAULT -1 CHECK (noticed BETWEEN -1 AND 3),
    limit_noticed boolean NOT NULL DEFAULT false,
    notice_lease timestamptz,
    ai_state text NOT NULL DEFAULT 'none' CHECK (ai_state IN ('none', 'wanted', 'asking', 'answered', 'failed')),
    ai_severity smallint NOT NULL DEFAULT -1 CHECK (ai_severity BETWEEN -1 AND 3),
    ai_at timestamptz,
    ai_provider text NOT NULL DEFAULT '' CHECK (length(ai_provider) <= 32),
    ai_cause text NOT NULL DEFAULT '' CHECK (length(ai_cause) <= 40),
    ai_advice text NOT NULL DEFAULT '' CHECK (length(ai_advice) <= 40),
    ai_confidence smallint NOT NULL DEFAULT 0 CHECK (ai_confidence BETWEEN 0 AND 100),
    ai_failure text NOT NULL DEFAULT '' CHECK (length(ai_failure) <= 40),
    verdict text NOT NULL DEFAULT '' CHECK (verdict IN ('', 'real', 'false_alarm')),
    CHECK ((closed_at IS NULL) = (close_reason = ''))
);
CREATE INDEX defense_incidents_opened_idx ON defense_incidents (opened_at DESC, id DESC);
CREATE INDEX defense_incidents_open_idx ON defense_incidents (instance_id) WHERE closed_at IS NULL;

-- What the owner asked. An order is for the process that showed the clients
-- (none: every process, or the worker) and dies in minutes (B-BR-DEF-18).
CREATE TABLE defense_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('approve', 'release', 'release_all', 'test_notice', 'test_ai')),
    instance_id uuid,
    incident_id uuid,
    refs text[] NOT NULL DEFAULT '{}' CHECK (cardinality(refs) <= 50),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    -- Only for the tests, which the worker does.
    result text NOT NULL DEFAULT '' CHECK (length(result) <= 40),
    result_at timestamptz,
    -- What each process did, by its identifier.
    answers jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(answers) = 'object' AND octet_length(answers::text) <= 16384),
    CHECK (expires_at > created_at),
    CHECK ((kind = 'approve') = (incident_id IS NOT NULL)),
    CHECK (kind NOT IN ('approve', 'release') OR instance_id IS NOT NULL)
);

-- Millionths of a dollar, reserved before the call and never below what was
-- really spent (B-BR-DEF-14). Days are UTC.
CREATE TABLE defense_ai_spending (
    provider text NOT NULL CHECK (length(provider) BETWEEN 1 AND 32),
    day date NOT NULL,
    calls integer NOT NULL DEFAULT 0 CHECK (calls >= 0),
    cost_micro bigint NOT NULL DEFAULT 0 CHECK (cost_micro >= 0),
    -- It charged more than the worst case that was calculated.
    halted boolean NOT NULL DEFAULT false,
    PRIMARY KEY (provider, day)
);
