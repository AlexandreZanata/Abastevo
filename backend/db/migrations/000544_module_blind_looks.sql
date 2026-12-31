-- 000544: how many looks in a row failed (B-BR-MODULE-10). One look that ran out
-- of time during a release is no news; three in a row say that nobody knows
-- whether the rule still holds. The previous release writes no value here and its
-- rows keep zero, so it tells nothing by it.
ALTER TABLE module_signals
    ADD COLUMN blind INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT module_signals_blind_check CHECK (blind BETWEEN 0 AND 1000);
