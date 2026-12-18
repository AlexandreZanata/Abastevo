-- 000321: new ANP week notices (B-BR-NOTIF-07). One row per survey week the
-- worker recorded or announced; nothing about devices, accounts or places.
-- Append-only.
CREATE TABLE anp_week_notices (
    survey_end DATE PRIMARY KEY,
    survey_start DATE NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('baseline', 'skipped', 'pending', 'sending', 'sent')),
    claimed_at TIMESTAMPTZ,
    sent_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL,
    CHECK (survey_start <= survey_end),
    CHECK ((state = 'sending') = (claimed_at IS NOT NULL)),
    CHECK ((state = 'sent') = (sent_at IS NOT NULL))
);
