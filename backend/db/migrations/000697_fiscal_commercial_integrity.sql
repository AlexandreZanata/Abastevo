-- B-BR-FIS-278..279. Fail the transaction if the declared document
-- differs from the ledger, its draft or any payment at commit.
CREATE FUNCTION org_fiscal_check_order() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
 h public.org_fiscal_orders%ROWTYPE;
BEGIN
 SELECT * INTO STRICT h FROM public.org_fiscal_orders WHERE org_id=NEW.org_id AND order_id=NEW.order_id;
 IF NOT EXISTS (
  SELECT 1 FROM public.org_fiscal_drafts d
  WHERE d.org_id=h.org_id AND d.operation_id=h.draft_id AND d.sale_id=h.order_id AND d.model=h.model
 ) OR NOT EXISTS (
  SELECT 1 FROM public.org_fiscal_order_lines l
  JOIN public.org_fiscal_entries e ON e.org_id=l.org_id AND e.operation_id=l.sale_id
  WHERE l.org_id=h.org_id AND l.order_id=h.order_id
  HAVING count(*)=h.line_count AND max(l.line_no)=h.line_count AND sum(e.revenue)=h.total_centavos
   AND sum(l.discount_centavos)=h.discount_centavos AND sum(l.freight_centavos)=h.freight_centavos
   AND bool_and(e.establishment_id=h.establishment_id AND e.kind='SALE'
      AND e.revenue=l.gross_centavos-l.discount_centavos+l.freight_centavos AND e.revenue>0)
 ) OR NOT EXISTS (
  SELECT 1 FROM public.org_fiscal_order_payments p
  JOIN public.org_fiscal_cash c ON c.org_id=p.org_id AND c.operation_id=p.cash_id
  WHERE p.org_id=h.org_id AND p.order_id=h.order_id
  HAVING count(*)=h.payment_count AND max(p.payment_no)=h.payment_count AND sum(p.amount_centavos)=h.total_centavos
   AND bool_and(c.entry_id=h.order_id AND c.kind='SETTLE' AND c.direction='IN' AND c.source_revision=p.payment_no
    AND c.amount_centavos=p.amount_centavos AND c.method=CASE WHEN p.method IN ('CREDIT_CARD','DEBIT_CARD') THEN 'CARD' ELSE p.method END)
 ) THEN
  RAISE EXCEPTION USING ERRCODE='23514', MESSAGE='inconsistent fiscal order';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER org_fiscal_orders_integrity AFTER INSERT ON org_fiscal_orders
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_fiscal_check_order();
CREATE CONSTRAINT TRIGGER org_fiscal_order_lines_integrity AFTER INSERT ON org_fiscal_order_lines
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_fiscal_check_order();
CREATE CONSTRAINT TRIGGER org_fiscal_order_payments_integrity AFTER INSERT ON org_fiscal_order_payments
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION org_fiscal_check_order();
