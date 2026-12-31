-- A community price names one of eight fuels in the unit of that fuel
-- (B-BR-002). Only the code kept that so far. NOT VALID reads no stored row, so
-- the lock ends at once; 000574 reads them while the table stays in use.
ALTER TABLE community_observations
    ADD CONSTRAINT community_observations_fuel_unit_check CHECK ((fuel_product, unit) IN (
        ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13'))) NOT VALID;
ALTER TABLE community_current_prices
    ADD CONSTRAINT community_current_prices_fuel_unit_check CHECK ((fuel_product, unit) IN (
        ('ETHANOL', 'L'), ('GASOLINE_REGULAR', 'L'), ('GASOLINE_ADDITIVED', 'L'), ('GASOLINE_PREMIUM_GRADE', 'L'),
        ('DIESEL_S500', 'L'), ('DIESEL_S10', 'L'), ('CNG', 'M3'), ('LPG_P13', 'KG_13'))) NOT VALID;
