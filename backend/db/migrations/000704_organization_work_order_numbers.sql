-- BR-MAINT-018. The number of a work order follows the last one of its own
-- organization. The numbers that exist stay. Nothing deletes an order, so the
-- largest number is the last one and no number comes back.
CREATE UNIQUE INDEX org_work_orders_number ON org_work_orders(org_id,number);
-- BR-MAINT-016: the open order of a report is found by its origin.
CREATE INDEX org_work_orders_origin ON org_work_orders(org_id,origin_id) WHERE origin_id IS NOT NULL;

CREATE FUNCTION org_work_order_number() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 -- Two orders of one organization take their numbers one after the other.
 PERFORM pg_advisory_xact_lock(hashtextextended('org_work_orders.number:'||NEW.org_id::text,0));
 SELECT COALESCE(max(number),0)+1 INTO NEW.number FROM public.org_work_orders WHERE org_id=NEW.org_id;
 RETURN NEW;
END $$;
CREATE TRIGGER org_work_orders_number BEFORE INSERT ON org_work_orders FOR EACH ROW EXECUTE FUNCTION org_work_order_number();
