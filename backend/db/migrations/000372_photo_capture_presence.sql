-- 000372: presence band of a photo receipt (B-BR-COIN-03,
-- docs/product/community/coins.md). Only the receipt of an account that
-- joined Abastevo Coins gets a band. Coordinates, distance and accuracy never
-- persist. NULL means that no band was derived. The receipt, and the band with
-- it, still leaves after 24 hours. Additive: no row is rewritten.
ALTER TABLE community_photo_captures ADD COLUMN presence_band TEXT
    CONSTRAINT community_photo_captures_presence_check
    CHECK (presence_band IN ('NEAR', 'FAR', 'UNKNOWN', 'NO_PIN'));
