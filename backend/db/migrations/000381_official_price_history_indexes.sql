-- 000381: the indexes of the price history, in their own transaction. With the
-- tables or the DROP of 000382 beside them, a weekly import that is running and
-- this file would wait for each other, and the release would stop.

-- The history of one station is read from here, newest first, without visiting
-- each week.
CREATE INDEX official_station_prices_station_idx
    ON official_station_prices (station_id, collected_on DESC);

-- The surveyed stations of a place in one week.
CREATE INDEX official_station_prices_revision_station_idx
    ON official_station_prices (revision_id, station_id);
