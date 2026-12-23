-- 000380: twenty-four months of weekly prices (B-BR-HIST-01 to 10).
-- Facts stay append-only. The averages and the places of a week belong to one
-- published revision and never change; the last table is a projection that every
-- publication can build again from the facts.

-- One row says that the averages of this revision are complete, from which bytes
-- of the source they were counted, and how many stations have a price: those
-- of the directory, or every seller when the directory lacks some of them.
CREATE TABLE official_city_week_sources (
    revision_id UUID PRIMARY KEY REFERENCES official_revisions (id) ON DELETE RESTRICT,
    source_checksum TEXT NOT NULL,
    unknown_city_rows INTEGER NOT NULL CHECK (unknown_city_rows >= 0),
    station_count INTEGER NOT NULL CHECK (station_count >= 0),
    computed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Averages count every station of the official sheet, also those that are not
-- in the directory, so a closed station does not change the past of its city.
CREATE TABLE official_city_weeks (
    revision_id UUID NOT NULL REFERENCES official_city_week_sources (revision_id) ON DELETE RESTRICT,
    municipality_code TEXT NOT NULL CHECK (municipality_code ~ '^[0-9]{7}$'),
    fuel_product TEXT NOT NULL,
    unit TEXT NOT NULL,
    station_count INTEGER NOT NULL CHECK (station_count > 0),
    observation_count INTEGER NOT NULL,
    sum_milli_brl BIGINT NOT NULL,
    min_milli_brl BIGINT NOT NULL CHECK (min_milli_brl > 0),
    max_milli_brl BIGINT NOT NULL,
    PRIMARY KEY (revision_id, municipality_code, fuel_product, unit),
    CHECK (observation_count >= station_count),
    CHECK (max_milli_brl >= min_milli_brl),
    CHECK (sum_milli_brl BETWEEN min_milli_brl * station_count AND max_milli_brl * station_count)
);

-- Who was in each city in that week: how many sellers the sheet has there, of any
-- fuel, and which of them are in the directory. The city of a station is read
-- from the current sheet of the week, so a corrected sheet leaves nothing behind.
CREATE TABLE official_city_week_stations (
    revision_id UUID NOT NULL REFERENCES official_city_week_sources (revision_id) ON DELETE RESTRICT,
    municipality_code TEXT NOT NULL CHECK (municipality_code ~ '^[0-9]{7}$'),
    seller_count INTEGER NOT NULL CHECK (seller_count > 0),
    station_ids UUID[] NOT NULL,
    PRIMARY KEY (revision_id, municipality_code)
);

-- What the price of a station usually is beside the average of its city, and
-- how that average moved. Read by primary key; no request computes an average.
CREATE TABLE official_price_comparisons (
    station_id UUID NOT NULL REFERENCES directory_stations (id) ON DELETE RESTRICT,
    fuel_product TEXT NOT NULL,
    unit TEXT NOT NULL,
    revision_id UUID NOT NULL REFERENCES official_revisions (id) ON DELETE RESTRICT,
    municipality_code TEXT NOT NULL,
    last_amount_milli_brl BIGINT NOT NULL,
    last_survey_start DATE NOT NULL,
    weeks_4 SMALLINT NOT NULL,
    weeks_12 SMALLINT NOT NULL,
    weeks_52 SMALLINT NOT NULL,
    deviation_4_milli_brl BIGINT,
    deviation_12_milli_brl BIGINT,
    deviation_52_milli_brl BIGINT,
    city_stations INTEGER,
    city_mean_milli_brl BIGINT,
    city_mean_4_milli_brl BIGINT,
    city_mean_12_milli_brl BIGINT,
    city_mean_52_milli_brl BIGINT,
    PRIMARY KEY (station_id, fuel_product, unit),
    CHECK (weeks_4 BETWEEN 0 AND 4 AND weeks_12 BETWEEN weeks_4 AND 12 AND weeks_52 BETWEEN weeks_12 AND 52),
    CHECK ((weeks_4 = 0) = (deviation_4_milli_brl IS NULL)),
    CHECK ((weeks_12 = 0) = (deviation_12_milli_brl IS NULL)),
    CHECK ((weeks_52 = 0) = (deviation_52_milli_brl IS NULL)),
    CHECK (city_mean_milli_brl IS NULL OR city_stations IS NOT NULL)
);
