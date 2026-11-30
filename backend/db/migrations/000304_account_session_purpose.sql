-- 000304: account session family purpose (B-BR-A04).
-- 'standard' families are the rotating app sessions. A 'company_web'
-- family is the single-use proof the company web app exchanges for its
-- company cookie: it never refreshes and counts toward the per-account
-- session budget only while its access token is unexpired. The company
-- session exchange ends that access window. Existing rows stay standard.
ALTER TABLE account_session_families
    ADD COLUMN purpose TEXT NOT NULL DEFAULT 'standard'
        CONSTRAINT account_session_families_purpose_check
        CHECK (purpose IN ('standard', 'company_web'));
