-- No per-device records. A signature covers the complete normalized payload.
CREATE TABLE android_crash_counts (
    day date NOT NULL,
    signature text NOT NULL CHECK (signature ~ '^[0-9a-f]{64}$'),
    report jsonb NOT NULL CHECK (jsonb_typeof(report) = 'object'),
    occurrences bigint NOT NULL DEFAULT 1 CHECK (occurrences > 0),
    PRIMARY KEY (day, signature)
);
