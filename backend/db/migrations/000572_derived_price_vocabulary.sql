-- The same for the prices that are copied or computed from others: the weekly
-- averages, the comparison of a station with its city, the map package, which
-- has its own name for ethanol, and the fuelings of a company, which repeat the
-- agreement or the tank they came from. An agreement does not tie the unit to
-- the fuel, so its redemptions keep the two lists of org_fuel_authorizations.
ALTER TABLE official_city_weeks
    ADD CONSTRAINT official_city_weeks_fuel_unit_check CHECK ((fuel_product, unit) IN (
        ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13'))) NOT VALID;
ALTER TABLE official_price_comparisons
    ADD CONSTRAINT official_price_comparisons_fuel_unit_check CHECK ((fuel_product, unit) IN (
        ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13'))) NOT VALID,
    ADD CONSTRAINT official_price_comparisons_municipality_code_check CHECK (municipality_code ~ '^[0-9]{7}$') NOT VALID;
ALTER TABLE map_assertion_prices
    ADD CONSTRAINT map_assertion_prices_fuel_unit_check CHECK ((product, unit) IN (
        ('ETHANOL_HYDRATED', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13'))) NOT VALID;
ALTER TABLE org_fuel_redemptions
    ADD CONSTRAINT org_fuel_redemptions_fuel_unit_check CHECK (unit IN ('L', 'M3', 'KG_13') AND fuel_product IN (
        'ETHANOL', 'GASOLINE_REGULAR', 'GASOLINE_ADDITIVED', 'DIESEL_S500', 'DIESEL_S10', 'CNG', 'LPG_P13')) NOT VALID;
ALTER TABLE org_internal_fuelings
    ADD CONSTRAINT org_internal_fuelings_fuel_unit_check CHECK ((product, unit) IN (
        ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('ELECTRIC_DC', 'KWH'), ('ELECTRIC_AC', 'KWH'))) NOT VALID;
