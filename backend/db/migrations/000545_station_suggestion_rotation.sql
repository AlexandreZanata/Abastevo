-- 000545: when the hourly check last looked at a pending suggestion. It took the
-- twenty-five oldest each time, so twenty-five that the registry cannot answer
-- held every newer one. The previous release writes no value here and goes on as
-- before.
ALTER TABLE station_suggestions ADD COLUMN checked_at TIMESTAMPTZ;
