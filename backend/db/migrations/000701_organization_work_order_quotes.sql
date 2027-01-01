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

-- A rolled-back server saves the selection command after updating the order,
-- without writing the history. Preserve that revision even if the terms match
-- a previous quote. The current server has already stored all its offers.
CREATE FUNCTION org_keep_legacy_quote() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 INSERT INTO public.org_work_order_quotes(org_id,work_order_id,order_revision,position,selected,supplier_id,total_cents,valid_until)
 SELECT w.org_id,w.id,w.revision,1,true,w.supplier_id,w.selected_quote_cents,w.quote_valid_until
 FROM public.org_work_orders w
 WHERE (w.org_id,w.id)=(NEW.org_id,NEW.entity_id) AND w.state='QUOTED'
  AND w.revision::text=NEW.result_json->>'revision' AND w.selected_quote_cents IS NOT NULL
  AND NOT EXISTS(SELECT 1 FROM public.org_work_order_quotes q
   WHERE (q.org_id,q.work_order_id,q.order_revision)=(w.org_id,w.id,w.revision));
 RETURN NEW;
END $$;
CREATE TRIGGER org_keep_legacy_quote AFTER INSERT ON org_f6_commands FOR EACH ROW
 WHEN (NEW.scope_kind='maint.wo.save' AND NEW.result_json ? 'selector_membership_id' AND NOT NEW.result_json ? 'hold_open')
 EXECUTE FUNCTION org_keep_legacy_quote();
