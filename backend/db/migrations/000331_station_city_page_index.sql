-- 000331: a city page reads its stations in id order. The planner sorted every
-- station of the city for each page (1,538 in Sao Paulo); this index serves
-- the 21 rows directly.
CREATE INDEX directory_stations_city_page_idx ON directory_stations (municipality_code, id);
