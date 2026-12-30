-- Preserve the original field declaration, including the one-based number the driver saw.
-- Equipment may have changed offline. This is evidence for review, never a fraud finding.
ALTER TABLE org_fuelings
 ADD COLUMN tank_number integer NOT NULL DEFAULT 0 CHECK(tank_number BETWEEN 0 AND 256),
 ADD COLUMN tank_reason text NOT NULL DEFAULT '' CHECK(tank_reason='' OR (tank_number>0 AND char_length(tank_reason)<=280 AND btrim(tank_reason)<>''));

CREATE FUNCTION org_keep_tank_declaration() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF (OLD.tank_number,OLD.tank_reason) IS DISTINCT FROM (NEW.tank_number,NEW.tank_reason)
 THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='immutable fueling tank declaration';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER keep_fueling_tank_declaration BEFORE UPDATE OF tank_number,tank_reason ON org_fuelings
 FOR EACH ROW EXECUTE FUNCTION org_keep_tank_declaration();
