-- Synthetic integration fixture only. Do not apply to a release database.
CREATE SCHEMA claim_lab;
REVOKE ALL ON SCHEMA claim_lab FROM PUBLIC;
CREATE TABLE claim_lab.registry (
    singleton boolean PRIMARY KEY CHECK (singleton),
    working_set jsonb NOT NULL
);
CREATE TABLE claim_lab.sources (
    kind text PRIMARY KEY,
    facts jsonb NOT NULL
);
CREATE TABLE claim_lab.sessions (
    ticket text PRIMARY KEY,
    subject jsonb NOT NULL
);
CREATE TABLE claim_lab.authorities (
    id text PRIMARY KEY,
    station text NOT NULL,
    state text NOT NULL
);
CREATE UNIQUE INDEX claim_lab_one_holder ON claim_lab.authorities(station)
    WHERE state IN ('ACTIVE','SUSPENDED');
CREATE TABLE claim_lab.audit (
    ordinal bigint PRIMARY KEY,
    entry jsonb NOT NULL
);
