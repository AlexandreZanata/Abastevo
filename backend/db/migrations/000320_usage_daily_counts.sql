-- 000320: daily usage counts from requests the API already answers
-- (B-BR-USAGE-01…03). One number per Brasília day and funnel step; no
-- identifier of any kind. Rows older than 400 days are deleted by the API.
-- Append-only.
CREATE TABLE usage_daily_counts (
    day DATE NOT NULL,
    step TEXT NOT NULL CHECK (step IN (
        'price_reads', 'premium_status_checks', 'premium_catalog_reads', 'purchase_verifications')),
    count BIGINT NOT NULL CHECK (count >= 0),
    PRIMARY KEY (day, step)
);
