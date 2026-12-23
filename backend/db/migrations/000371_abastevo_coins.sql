-- 000371: Abastevo Coins (B-BR-COIN-01..20, docs/product/community/coins.md).
-- An account that joined earns whole-number coins for photographed price
-- visits and exchanges them for Premium days. Four tables: the membership
-- with its balance, the installations that already belong to an account, one
-- row per visit and the append-only ledger. Nothing here holds a coordinate,
-- a distance or a raw installation identifier, and no price, trust or ranking
-- rule reads these tables. Every writer locks the account row first and the
-- visit second. Account deletion erases all of it in the deleting
-- transaction. Additive and append-only.
CREATE TABLE coin_accounts (
    account_id UUID PRIMARY KEY REFERENCES accounts (id),
    joined_at TIMESTAMPTZ NOT NULL,
    left_at TIMESTAMPTZ,
    terms_version TEXT NOT NULL CONSTRAINT coin_accounts_terms_check
        CHECK (terms_version ~ '^[a-z0-9][a-z0-9.-]{0,63}$'),
    terms_accepted_at TIMESTAMPTZ NOT NULL,
    show_guardian BOOLEAN NOT NULL DEFAULT false,
    balance INTEGER NOT NULL DEFAULT 0 CONSTRAINT coin_accounts_balance_check CHECK (balance >= 0),
    suspended_at TIMESTAMPTZ,
    suspended_until TIMESTAMPTZ,
    suspension_reason TEXT CONSTRAINT coin_accounts_suspension_reason_check
        CHECK (suspension_reason IN ('fraud', 'team')),
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT coin_accounts_left_check CHECK (left_at IS NULL OR left_at >= joined_at),
    -- The public title needs a joined account (B-BR-COIN-24).
    CONSTRAINT coin_accounts_guardian_check CHECK (NOT (show_guardian AND left_at IS NOT NULL)),
    CONSTRAINT coin_accounts_suspension_check CHECK (
        (suspended_at IS NULL) = (suspension_reason IS NULL)
        AND (suspended_until IS NULL OR suspended_until > suspended_at)
        AND (suspended_at IS NOT NULL OR suspended_until IS NULL))
);
-- One digest belongs to its first account for good, also after that account
-- leaves or moves to another phone (B-BR-COIN-02).
CREATE TABLE coin_installations (
    installation_digest TEXT PRIMARY KEY CONSTRAINT coin_installations_digest_check
        CHECK (installation_digest ~ '^[0-9a-f]{64}$'),
    account_id UUID NOT NULL REFERENCES coin_accounts (account_id),
    first_seen_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX coin_installations_account_idx ON coin_installations (account_id);
-- OPEN waits ten minutes for the other fuels of the board, PENDING holds
-- coins that are not in the balance yet, CREDITED and CLOSED are final.
CREATE TABLE coin_visits (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES coin_accounts (account_id),
    capture_id UUID CONSTRAINT coin_visits_capture_unique UNIQUE,
    station_id UUID REFERENCES directory_stations (id),
    received_at TIMESTAMPTZ NOT NULL,
    coin_day DATE NOT NULL,
    coin_week DATE NOT NULL,
    presence TEXT NOT NULL CONSTRAINT coin_visits_presence_check
        CHECK (presence IN ('NEAR', 'FAR', 'UNKNOWN', 'NO_PIN')),
    external_camera BOOLEAN NOT NULL,
    state TEXT NOT NULL CONSTRAINT coin_visits_state_check
        CHECK (state IN ('OPEN', 'PENDING', 'CREDITED', 'CLOSED')),
    coins INTEGER NOT NULL DEFAULT 0 CONSTRAINT coin_visits_coins_check CHECK (coins BETWEEN 0 AND 20),
    reason TEXT CONSTRAINT coin_visits_reason_check CHECK (reason ~ '^[a-z][a-z-]{2,39}$'),
    flags TEXT[] NOT NULL DEFAULT '{}' CONSTRAINT coin_visits_flags_check CHECK (
        flags <@ ARRAY['no-station-pin', 'external-camera', 'similar-photo', 'unusual-price', 'new-member', 'sample']),
    -- EXPIRED: the review ended without a decision of a person.
    review_state TEXT NOT NULL DEFAULT 'NONE' CONSTRAINT coin_visits_review_state_check
        CHECK (review_state IN ('NONE', 'WAITING', 'APPROVED', 'REJECTED', 'FRAUD', 'EXPIRED')),
    review_deadline TIMESTAMPTZ NOT NULL,
    decided_by TEXT CONSTRAINT coin_visits_decided_by_check CHECK (length(decided_by) BETWEEN 1 AND 200),
    decided_at TIMESTAMPTZ,
    settle_after TIMESTAMPTZ NOT NULL,
    settled_at TIMESTAMPTZ,
    release_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    CONSTRAINT coin_visits_owner_unique UNIQUE (id, account_id),
    CONSTRAINT coin_visits_week_check CHECK (coin_week = coin_day - (extract(isodow FROM coin_day)::int - 1)),
    CONSTRAINT coin_visits_release_check CHECK (release_at > received_at),
    -- Only a final visit may forget where it was made (B-BR-COIN-20).
    CONSTRAINT coin_visits_forgotten_check CHECK (
        (station_id IS NULL) = (capture_id IS NULL)
        AND (station_id IS NOT NULL OR state IN ('CREDITED', 'CLOSED'))),
    CONSTRAINT coin_visits_amount_check CHECK ((coins > 0) = (state IN ('PENDING', 'CREDITED'))),
    CONSTRAINT coin_visits_closed_reason_check CHECK ((reason IS NOT NULL) = (state = 'CLOSED')),
    CONSTRAINT coin_visits_settled_check CHECK ((settled_at IS NULL) = (state = 'OPEN')),
    CONSTRAINT coin_visits_closed_check CHECK ((closed_at IS NOT NULL) = (state IN ('CREDITED', 'CLOSED'))),
    CONSTRAINT coin_visits_confirmed_check CHECK (confirmed_at IS NULL OR state = 'CREDITED'),
    CONSTRAINT coin_visits_review_check CHECK (
        (review_state NOT IN ('WAITING', 'APPROVED', 'EXPIRED') OR cardinality(flags) > 0)
        AND (review_state <> 'WAITING' OR state = 'PENDING')
        AND (review_state NOT IN ('REJECTED', 'FRAUD') OR state = 'CLOSED')),
    CONSTRAINT coin_visits_decided_check CHECK (
        (decided_at IS NOT NULL) = (review_state IN ('APPROVED', 'REJECTED', 'FRAUD'))
        AND (decided_at IS NULL) = (decided_by IS NULL))
);
CREATE INDEX coin_visits_open_idx ON coin_visits (settle_after, id) WHERE state = 'OPEN';
CREATE INDEX coin_visits_pending_idx ON coin_visits (release_at, id) WHERE state = 'PENDING';
CREATE INDEX coin_visits_review_idx ON coin_visits (review_deadline, id) WHERE review_state = 'WAITING';
CREATE INDEX coin_visits_account_idx ON coin_visits (account_id, received_at DESC, id DESC);
CREATE INDEX coin_visits_week_idx ON coin_visits (account_id, coin_week);
CREATE INDEX coin_visits_station_idx ON coin_visits (station_id, received_at) WHERE station_id IS NOT NULL;
CREATE INDEX coin_visits_forget_idx ON coin_visits (received_at, id) WHERE capture_id IS NOT NULL;
-- One immutable entry per change of a balance (B-BR-COIN-14). The sequence
-- counts the entries of one account under its row lock.
CREATE TABLE coin_ledger (
    account_id UUID NOT NULL REFERENCES coin_accounts (account_id),
    sequence BIGINT NOT NULL CONSTRAINT coin_ledger_sequence_check CHECK (sequence >= 1),
    kind TEXT NOT NULL CONSTRAINT coin_ledger_kind_check CHECK (kind IN ('EARN', 'REDEEM', 'REVERSAL')),
    coins INTEGER NOT NULL,
    balance_after INTEGER NOT NULL CONSTRAINT coin_ledger_balance_check CHECK (balance_after >= 0),
    visit_id UUID,
    operation_id UUID,
    offer TEXT CONSTRAINT coin_ledger_offer_check CHECK (offer ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    premium_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT coin_ledger_pk PRIMARY KEY (account_id, sequence),
    CONSTRAINT coin_ledger_visit_fk FOREIGN KEY (visit_id, account_id) REFERENCES coin_visits (id, account_id),
    CONSTRAINT coin_ledger_shape_check CHECK (
        (kind = 'EARN' AND coins BETWEEN 1 AND 20 AND visit_id IS NOT NULL
            AND operation_id IS NULL AND offer IS NULL AND premium_until IS NULL)
        OR (kind = 'REDEEM' AND coins < 0 AND visit_id IS NULL
            AND operation_id IS NOT NULL AND offer IS NOT NULL AND premium_until IS NOT NULL)
        OR (kind = 'REVERSAL' AND coins < 0 AND balance_after = 0 AND visit_id IS NOT NULL
            AND operation_id IS NULL AND offer IS NULL AND premium_until IS NULL))
);
CREATE UNIQUE INDEX coin_ledger_visit_credit_unique ON coin_ledger (visit_id) WHERE kind = 'EARN';
CREATE UNIQUE INDEX coin_ledger_operation_unique ON coin_ledger (account_id, operation_id)
    WHERE operation_id IS NOT NULL;
CREATE INDEX coin_ledger_visit_idx ON coin_ledger (visit_id, account_id) WHERE visit_id IS NOT NULL;
-- The ledger never changes. Its rows leave only with a deleted account.
CREATE FUNCTION coin_ledger_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND TG_LEVEL = 'ROW' THEN
        IF EXISTS (SELECT 1 FROM public.accounts a WHERE a.id = OLD.account_id AND a.status = 'deleted') THEN
            RETURN OLD;
        END IF;
    END IF;
    RAISE EXCEPTION USING ERRCODE = '55000', MESSAGE = 'coin ledger is append-only';
END $$;
CREATE TRIGGER coin_ledger_no_delete BEFORE DELETE ON coin_ledger
FOR EACH ROW EXECUTE FUNCTION coin_ledger_append_only();
CREATE TRIGGER coin_ledger_no_update BEFORE UPDATE OR TRUNCATE ON coin_ledger
FOR EACH STATEMENT EXECUTE FUNCTION coin_ledger_append_only();
-- Deletion erases the program data in the deleting transaction itself. It runs
-- as the owner of the tables: the release that still serves deletes accounts
-- before its login has any privilege on them, and that login needs none to
-- delete the ledger.
CREATE FUNCTION coin_erase_deleted_owner() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM public.coin_ledger WHERE account_id = NEW.id;
    DELETE FROM public.coin_visits WHERE account_id = NEW.id;
    DELETE FROM public.coin_installations WHERE account_id = NEW.id;
    DELETE FROM public.coin_accounts WHERE account_id = NEW.id;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION coin_erase_deleted_owner() FROM PUBLIC;
CREATE TRIGGER coin_accounts_erasure AFTER UPDATE OF status ON accounts
FOR EACH ROW WHEN (NEW.status = 'deleted' AND OLD.status IS DISTINCT FROM NEW.status)
EXECUTE FUNCTION coin_erase_deleted_owner();
