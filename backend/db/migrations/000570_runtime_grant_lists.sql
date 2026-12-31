-- What each installed release asks for the application login. The migration job
-- takes a privilege away only when no release that may still serve asks for it
-- (B-BR-EMP-671). Only the migration owner reads and writes this table.
CREATE TABLE runtime_grant_lists (
    digest TEXT PRIMARY KEY CHECK (digest ~ '^[0-9a-f]{64}$'),
    schema_version TEXT NOT NULL CHECK (schema_version ~ '^[0-9]{6}$'),
    privileges TEXT[] NOT NULL CHECK (cardinality(privileges) > 0),
    installed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
