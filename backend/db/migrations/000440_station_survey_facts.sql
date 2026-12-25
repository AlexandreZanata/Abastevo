-- 000440: which survey week the name and the city of a station came from
-- (B-BR-STATION-SURVEY-05). Empty means another source: a newer survey corrects
-- only what a survey wrote, and the registry may replace it. No station is
-- changed here, because the database never had the names; the sheets bring them
-- when they are read again.
ALTER TABLE directory_stations
    ADD COLUMN name_survey_start DATE,
    ADD COLUMN locality_survey_start DATE;
