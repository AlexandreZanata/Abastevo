-- Synthetic ANP directory and surveys of the end-to-end journeys. The names,
-- the prices and the positions describe nobody; the CNPJ is the usual test
-- number. Every expected value in the journeys can be worked out by hand from
-- this file. $today is the date in Brasília.
--
-- Cuiabá: six stations 0.01 degree apart, regular gasoline from 5.790 to 6.290
-- in steps of 0.100, ethanol at four of them. Sorriso: one station at 6.590.
-- São Paulo: one station without position and without price.
INSERT INTO directory_stations (id, display_name, legal_name, address, municipality_code, state, current_point, current_quality, created_at)
SELECT format('a0000000-0000-4000-8000-00000000000%s', n)::uuid, 'Posto Ensaio ' || n,
       CASE WHEN n = 1 THEN 'Ensaio Combustiveis Ltda' END,
       CASE WHEN n = 1 THEN '{"street":"Avenida Modelo","number":"100","municipio":"CUIABA","uf":"MT"}'::jsonb ELSE '{}'::jsonb END,
       CASE WHEN n <= 6 THEN '5103403' WHEN n = 7 THEN '5107925' ELSE '3550308' END,
       CASE WHEN n <= 7 THEN 'MT' ELSE 'SP' END,
       CASE WHEN n <= 6 THEN ST_SetSRID(ST_MakePoint(-56.10, -15.60 + (n - 1) * 0.01), 4326)::geography
            WHEN n = 7 THEN ST_SetSRID(ST_MakePoint(-55.71, -12.54), 4326)::geography END,
       CASE WHEN n <= 7 THEN 'reviewed' END,
       $today::date - 1 + n * interval '1 second'
FROM generate_series(1, 8) n;

INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES
 ('a1000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000001', 'CNPJ', '11222333000181');

-- Surveys that ended 1500, 400, 100, 16 and 9 days ago. The plans of the
-- commercial API read 4 weeks, 6 months, 24 months and everything.
CREATE TEMP TABLE e2e_surveys ON COMMIT DROP AS
SELECT n, $today::date - age - 6 AS starts, $today::date - age AS ends
FROM unnest(ARRAY[1500, 400, 100, 16, 9]) WITH ORDINALITY AS s(age, n);

INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
SELECT format('b0000000-0000-4000-8000-00000000000%s', n)::uuid, format('https://source.test.invalid/survey-%s.xlsx', n), repeat(n::text, 64), 'e2e', 'completed'
FROM e2e_surveys;
INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status)
SELECT format('c0000000-0000-4000-8000-00000000000%s', n)::uuid, format('b0000000-0000-4000-8000-00000000000%s', n)::uuid, starts, ends, ends + interval '2 days', 'published'
FROM e2e_surveys;
INSERT INTO official_current_revisions (survey_start, survey_end, revision_id)
SELECT starts, ends, format('c0000000-0000-4000-8000-00000000000%s', n)::uuid FROM e2e_surveys;

-- Station 1 over time: 4.090, 5.190, 5.490, 5.690 and, in the current survey, 5.790.
INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
SELECT format('d0000000-0000-4000-8000-00000000000%s', n)::uuid, format('c0000000-0000-4000-8000-00000000000%s', n)::uuid,
       'a0000000-0000-4000-8000-000000000001', 'GASOLINE_REGULAR', 'L', (ARRAY[4090, 5190, 5490, 5690, 5790])[n],
       (ARRAY['4,09', '5,19', '5,49', '5,69', '5,79'])[n], ends - 2, 1
FROM e2e_surveys;
INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
SELECT format('d1000000-0000-4000-8000-00000000000%s', station)::uuid, 'c0000000-0000-4000-8000-000000000005', format('a0000000-0000-4000-8000-00000000000%s', station)::uuid,
       'GASOLINE_REGULAR', 'L', CASE WHEN station = 7 THEN 6590 ELSE 5690 + station * 100 END, 'e2e', ends - 2, station
FROM e2e_surveys, generate_series(2, 7) station WHERE n = 5;
INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
SELECT format('d2000000-0000-4000-8000-00000000000%s', station)::uuid, 'c0000000-0000-4000-8000-000000000005', format('a0000000-0000-4000-8000-00000000000%s', station)::uuid,
       'ETHANOL', 'L', 3990 + station * 10, 'e2e', ends - 2, 20 + station
FROM e2e_surveys, generate_series(1, 4) station WHERE n = 5;

-- The city of station 1 in the two newest surveys: six stations at 5.990 and at
-- 6.040 on average. Station 1 was 0.300 and 0.250 below.
INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
SELECT format('c0000000-0000-4000-8000-00000000000%s', n)::uuid, repeat(n::text, 64), 0, CASE n WHEN 5 THEN 7 ELSE 1 END
FROM e2e_surveys WHERE n IN (4, 5);
INSERT INTO official_city_weeks (revision_id, municipality_code, fuel_product, unit, station_count, observation_count, sum_milli_brl, min_milli_brl, max_milli_brl) VALUES
 ('c0000000-0000-4000-8000-000000000004', '5103403', 'GASOLINE_REGULAR', 'L', 6, 6, 35940, 5690, 6290),
 ('c0000000-0000-4000-8000-000000000005', '5103403', 'GASOLINE_REGULAR', 'L', 6, 6, 36240, 5790, 6290);
INSERT INTO official_city_week_stations (revision_id, municipality_code, seller_count, station_ids)
SELECT format('c0000000-0000-4000-8000-00000000000%s', n)::uuid, '5103403', 6, '{a0000000-0000-4000-8000-000000000001}'
FROM e2e_surveys WHERE n IN (4, 5);
