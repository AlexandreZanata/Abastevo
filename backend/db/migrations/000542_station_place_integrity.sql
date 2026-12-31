-- The position that a station shows is a copy of one of its location revisions,
-- but nothing in the schema kept the two together. The same for the form of the
-- state and of the IBGE city code, which other tables already require
-- (official_city_weeks). Every stored row obeys all three on 2026-12-30.
ALTER TABLE directory_stations
    ADD CONSTRAINT directory_stations_current_revision_fkey
        FOREIGN KEY (current_revision_id) REFERENCES directory_location_revisions (id) ON DELETE RESTRICT,
    ADD CONSTRAINT directory_stations_state_check CHECK (state ~ '^[A-Z]{2}$'),
    ADD CONSTRAINT directory_stations_municipality_code_check CHECK (municipality_code ~ '^[0-9]{7}$');
