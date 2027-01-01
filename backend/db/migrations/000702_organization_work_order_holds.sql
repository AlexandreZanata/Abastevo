-- BR-MAINT-026, 032, 033 and 034. The order keeps its last hold, which the
-- previous server reads and writes. A hold that ended moves here when the next
-- one of the same order starts, so the time out of service is never lost.
CREATE TABLE org_work_order_past_holds(
 org_id UUID NOT NULL,
 work_order_id UUID NOT NULL,
 position INTEGER NOT NULL CHECK(position>0),
 -- The asset of the order, copied with the hold; the order proves it.
 asset_id UUID NOT NULL,
 started_at TIMESTAMPTZ NOT NULL CHECK(isfinite(started_at)),
 ended_at TIMESTAMPTZ NOT NULL CHECK(isfinite(ended_at)),
 reading_missing TEXT CHECK(length(btrim(reading_missing)) BETWEEN 1 AND 200),
 PRIMARY KEY(org_id,work_order_id,position),
 FOREIGN KEY(org_id,work_order_id) REFERENCES org_work_orders(org_id,id),
 CHECK(ended_at>=started_at)
);
CREATE INDEX org_work_order_past_holds_asset ON org_work_order_past_holds(org_id,asset_id,ended_at);
CREATE TRIGGER org_work_order_past_holds_scope BEFORE INSERT ON org_work_order_past_holds FOR EACH ROW EXECUTE FUNCTION org_f6_scope_guard();
CREATE TRIGGER org_work_order_past_holds_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_work_order_past_holds
 FOR EACH STATEMENT EXECUTE FUNCTION org_f6_keep_history();

ALTER TABLE org_work_order_past_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_work_order_past_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY org_work_order_past_holds_scope ON org_work_order_past_holds
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_work_order_past_holds FROM PUBLIC;

-- The reason of a meter that nobody could read at the completion or at the
-- return. NULL: there is a reading, no meter, or the order is older than this.
ALTER TABLE org_work_orders
 ADD COLUMN completion_reading_missing TEXT,
 ADD COLUMN hold_reading_missing TEXT,
 ADD CONSTRAINT org_work_orders_reading_missing CHECK(
  (completion_reading_missing IS NULL OR length(btrim(completion_reading_missing)) BETWEEN 1 AND 200)
  AND (hold_reading_missing IS NULL OR length(btrim(hold_reading_missing)) BETWEEN 1 AND 200)) NOT VALID;
