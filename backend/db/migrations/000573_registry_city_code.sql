-- directory_stations refuses a city code that is not seven digits (000542), but
-- the registry row that it is copied from kept any text. The discovery of the
-- ANP API brings no code, and that row stays without one.
ALTER TABLE registry_assertions
    ADD CONSTRAINT registry_assertions_municipality_code_check CHECK (municipality_code ~ '^[0-9]{7}$') NOT VALID;
