-- BR-MAINT-021. A quote of a work order stays as it was given. The rows of one
-- revision are one decision of the manager and one of them was selected; the
-- selected row of the last revision is the quote under approval.
CREATE TABLE org_work_order_quotes(
 org_id UUID NOT NULL,
 work_order_id UUID NOT NULL,
 order_revision BIGINT NOT NULL CHECK(order_revision>0),
 position SMALLINT NOT NULL CHECK(position BETWEEN 1 AND 6),
 selected BOOLEAN NOT NULL,
 supplier_id UUID,
 total_cents BIGINT NOT NULL CHECK(total_cents>=0),
 valid_until DATE,
 -- The parts and services of a compared proposal. NULL is a lump total.
 offer JSONB CHECK(jsonb_typeof(offer)='object'),
 -- NULL: the quote was on the order before this table and its author is unknown.
 recorded_by UUID,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(org_id,work_order_id,order_revision,position),
 FOREIGN KEY(org_id,work_order_id) REFERENCES org_work_orders(org_id,id),
 FOREIGN KEY(org_id,recorded_by) REFERENCES org_memberships(org_id,id)
);
CREATE UNIQUE INDEX org_work_order_quotes_one_selected ON org_work_order_quotes(org_id,work_order_id,order_revision) WHERE selected;
CREATE TRIGGER org_work_order_quotes_scope BEFORE INSERT ON org_work_order_quotes FOR EACH ROW EXECUTE FUNCTION org_f6_scope_guard();
CREATE TRIGGER org_work_order_quotes_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON org_work_order_quotes
 FOR EACH STATEMENT EXECUTE FUNCTION org_f6_keep_history();

ALTER TABLE org_work_order_quotes ENABLE ROW LEVEL SECURITY;
ALTER TABLE org_work_order_quotes FORCE ROW LEVEL SECURITY;
CREATE POLICY org_work_order_quotes_scope ON org_work_order_quotes
 USING (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid)
 WITH CHECK (org_id=NULLIF(current_setting('anpfuel.org_id',true),'')::uuid);
REVOKE ALL ON org_work_order_quotes FROM PUBLIC;
