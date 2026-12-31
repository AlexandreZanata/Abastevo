-- Three tables had no primary key, so nothing named one row of theirs: a
-- correction by hand, or logical replication of an update or a removal, needs
-- one. No column that they have can be it. A link is made again after it is
-- revoked, two edits may share an instant, and a checklist target names either a
-- category or a vehicle. The number comes by default, so no statement of this or
-- of the previous release changes. The tables were empty on 2026-12-30.
ALTER TABLE contributor_github_links ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY;
ALTER TABLE contributor_profile_edits ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY;
ALTER TABLE org_checklist_template_targets
    ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid(),
    ADD PRIMARY KEY (org_id, id);
