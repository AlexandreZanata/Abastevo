-- B-BR-FIS-026. Existing reservations have no verifiable provider link.
-- Keep them readable. An old binary must not create unbound reservations.
ALTER TABLE fiscal_checkouts
 ADD COLUMN link_digest text NOT NULL DEFAULT '',
 ADD COLUMN link_url_digest text NOT NULL DEFAULT '',
 ADD CONSTRAINT fiscal_pair_format CHECK (
   (link_digest='' AND link_url_digest='') OR
   (link_digest ~ '^[0-9a-f]{64}$' AND link_url_digest ~ '^[0-9a-f]{64}$')
 );
ALTER TABLE fiscal_checkouts
 ALTER COLUMN link_digest DROP DEFAULT,
 ALTER COLUMN link_url_digest DROP DEFAULT,
 ADD CONSTRAINT fiscal_require_link CHECK (link_digest<>'') NOT VALID;
CREATE UNIQUE INDEX fiscal_unique_link ON fiscal_checkouts(link_digest) WHERE link_digest<>'';
CREATE UNIQUE INDEX fiscal_unique_url ON fiscal_checkouts(link_url_digest) WHERE link_url_digest<>'';

-- This inbox also holds non-checkout events with no payment link.
ALTER TABLE fiscal_stripe_events ADD COLUMN link_digest text NOT NULL DEFAULT ''
 CHECK (link_digest='' OR (event_type='checkout.session.completed' AND link_digest ~ '^[0-9a-f]{64}$'));
CREATE INDEX fiscal_signed_link ON fiscal_stripe_events(link_digest) WHERE link_digest<>'';
