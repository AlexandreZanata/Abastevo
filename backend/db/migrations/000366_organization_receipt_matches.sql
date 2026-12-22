-- B-BR-EMP-843. The other costs of the same company that carry the same
-- receipt: the same document, or another stored document with the same bytes.
-- A rejected, cancelled or voided cost no longer counts and is left out.
-- A signal for the reviewer. It blocks nothing and proves nothing about the
-- receipt. Only a STORED document has a digest that the server verified.
CREATE INDEX org_documents_content ON org_documents(org_id,original_sha256) WHERE storage_state='STORED';

CREATE FUNCTION org_receipt_matches(selected_org uuid,selected_kind text,selected_target uuid)
 RETURNS TABLE(kind text,cost_id uuid,reporting_day date,state text,paid_centavos bigint,same_document boolean)
 LANGUAGE sql STABLE SET search_path=pg_catalog AS $$
 WITH own AS (
  SELECT d.id,d.original_sha256,d.storage_state
  FROM public.org_document_links l JOIN public.org_documents d ON (d.org_id,d.id)=(l.org_id,l.document_id)
  WHERE (l.org_id,l.target_kind,l.target_id)=(selected_org,selected_kind,selected_target)
 ), alike AS (
  SELECT own.id,true AS same_document FROM own
  UNION ALL
  SELECT d.id,false FROM own JOIN public.org_documents d ON (d.org_id,d.original_sha256,d.storage_state)=(selected_org,own.original_sha256,'STORED')
  WHERE own.storage_state='STORED' AND d.id<>own.id
 ), others AS (
  SELECT l.target_kind,l.target_id,bool_or(alike.same_document) AS same_document
  FROM alike JOIN public.org_document_links l ON (l.org_id,l.document_id)=(selected_org,alike.id)
  WHERE l.target_kind IN ('FUELING','EXPENSE') AND (l.target_kind,l.target_id)<>(selected_kind,selected_target)
  GROUP BY l.target_kind,l.target_id
 )
 SELECT 'FUELING',f.id,e.reporting_day,b.state,b.paid,o.same_document
 FROM others o JOIN public.org_fuelings f ON (f.org_id,f.id)=(selected_org,o.target_id)
 JOIN LATERAL (
  SELECT r.state,COALESCE(r.corrected_paid_centavos,f.paid_centavos) AS paid FROM public.org_fueling_review_entries r
  WHERE (r.org_id,r.fueling_id)=(f.org_id,f.id) ORDER BY r.sequence DESC LIMIT 1
 ) b ON true
 LEFT JOIN public.org_expenses e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
 WHERE o.target_kind='FUELING' AND b.state NOT IN ('REJECTED','CANCELLED','VOIDED')
 UNION ALL
 SELECT 'EXPENSE',e.id,e.reporting_day,COALESCE(h.state,e.review_state),COALESCE(h.paid_centavos,e.paid_centavos),o.same_document
 FROM others o JOIN public.org_expenses e ON (e.org_id,e.id)=(selected_org,o.target_id)
 LEFT JOIN LATERAL (
  SELECT r.state,r.paid_centavos FROM public.org_expense_review_entries r
  WHERE (r.org_id,r.expense_id)=(e.org_id,e.id) ORDER BY r.sequence DESC LIMIT 1
 ) h ON true
 WHERE o.target_kind='EXPENSE' AND e.origin_kind='DIRECT'
  AND COALESCE(h.state,e.review_state) NOT IN ('REJECTED','CANCELLED','VOIDED')
$$;
REVOKE ALL ON FUNCTION org_receipt_matches(uuid,text,uuid) FROM PUBLIC;
