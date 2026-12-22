-- B-BR-PAF-01..06. No seeded partner, default commission or activation.
CREATE TABLE pauta_affiliates (
    code TEXT PRIMARY KEY CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{2,22}[A-Z0-9]$'),
    partner_id UUID NOT NULL UNIQUE REFERENCES accounts (id),
    bps INTEGER NOT NULL CHECK (bps BETWEEN 1 AND 10000),
    active BOOLEAN NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    UNIQUE (code, partner_id)
);

CREATE TABLE pauta_affiliate_attributions (
    checkout_id UUID PRIMARY KEY REFERENCES pauta_checkouts (id),
    buyer_id UUID NOT NULL REFERENCES accounts (id),
    live BOOLEAN NOT NULL,
    code TEXT NOT NULL,
    partner_id UUID NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('code','cookie')),
    bps INTEGER NOT NULL CHECK (bps BETWEEN 1 AND 10000),
    captured_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (partner_id <> buyer_id),
    FOREIGN KEY (code, partner_id) REFERENCES pauta_affiliates (code, partner_id),
    UNIQUE (checkout_id, bps)
);
CREATE INDEX pauta_affiliate_captures ON pauta_affiliate_attributions (code, live);

-- Financial records are append-only. Multiple cumulative refund revisions
-- never add together. The largest observed refund wins.
CREATE TABLE pauta_affiliate_credits (
    invoice_digest BYTEA PRIMARY KEY CHECK (octet_length(invoice_digest) = 32),
    checkout_id UUID NOT NULL,
    bps INTEGER NOT NULL CHECK (bps BETWEEN 1 AND 10000),
    gross BIGINT NOT NULL CHECK (gross BETWEEN 1 AND 99999999),
    commission BIGINT NOT NULL CHECK (commission = gross * bps / 10000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (checkout_id, bps) REFERENCES pauta_affiliate_attributions (checkout_id, bps),
    UNIQUE (invoice_digest, gross, bps)
);
CREATE INDEX pauta_affiliate_credits_by_checkout ON pauta_affiliate_credits (checkout_id);

CREATE TABLE pauta_affiliate_reversals (
    invoice_digest BYTEA NOT NULL,
    gross BIGINT NOT NULL,
    bps INTEGER NOT NULL,
    refunded BIGINT NOT NULL CHECK (refunded BETWEEN 1 AND gross),
    remaining BIGINT NOT NULL CHECK (remaining = (gross - refunded) * bps / 10000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (invoice_digest, refunded),
    FOREIGN KEY (invoice_digest, gross, bps) REFERENCES pauta_affiliate_credits (invoice_digest, gross, bps)
);
