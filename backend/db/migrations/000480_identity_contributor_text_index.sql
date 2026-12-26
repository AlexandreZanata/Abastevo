-- 000480: account bindings keep the contributor as text, so a join from an
-- account to its contributors compares id::text, which the primary key cannot
-- answer. A driver photo, the driver's statistics and the own ranking position
-- each read every contributor.
-- Plain CREATE INDEX: registrations wait while it runs, reads do not. The table
-- holds one short row per registered install.
CREATE INDEX identity_contributors_id_text_idx
    ON identity_contributors ((id::text));
-- Only an ANALYZE after the index exists tells the planner that the text is
-- unique, and the refresh that follows the migrations looks at columns alone.
ANALYZE identity_contributors;
