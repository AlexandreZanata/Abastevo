-- BR-MAINT-003, 007, 008, 009 and 013. What the server knew when it computed the
-- state of an open occurrence, and the alerts that are standing for it. A NULL
-- evaluated_day is a state that an earlier server stored from the values of a
-- request; the next recomputation replaces it.
ALTER TABLE org_maintenance_occurrences
 ADD COLUMN evaluated_day DATE,
 ADD COLUMN reading_day DATE,
 ADD COLUMN previous_state TEXT,
 ADD COLUMN recalculated_at TIMESTAMPTZ,
 ADD COLUMN overdue_at TIMESTAMPTZ,
 ADD COLUMN overdue_alerted_at TIMESTAMPTZ,
 ADD COLUMN reading_alerted_at TIMESTAMPTZ;
ALTER TABLE org_maintenance_occurrences
 ADD CONSTRAINT org_maint_occ_previous_state CHECK(previous_state IN('UPCOMING','DUE','OVERDUE')) NOT VALID;
