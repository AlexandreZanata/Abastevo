-- name: OwnReturns :many
-- B-BR-EMP-865. A past RETURN ceases to be actionable as soon as a newer
-- entry exists. In particular, a resubmission invalidates the old notice
-- even if the next decision returns the same record again.
WITH current_returns AS (
  SELECT f.org_id, f.id AS record_id, f.author_membership_id, f.author_employee_id,
         f.operation_id AS submit_id, h.operation_id, h.reason, h.recorded_at
  FROM org_fuelings f
  JOIN org_fueling_review_entries h ON (h.org_id,h.fueling_id)=(f.org_id,f.id)
  WHERE sqlc.arg(record_kind)::text='FUELING' AND f.org_id=sqlc.arg(org_id)::text::uuid
    AND f.author_membership_id=sqlc.arg(member)::text::uuid
    AND h.kind='RETURN' AND h.state='RETURNED'
    AND NOT EXISTS (SELECT 1 FROM org_fueling_review_entries later
        WHERE (later.org_id,later.fueling_id)=(h.org_id,h.fueling_id) AND later.sequence>h.sequence)
  UNION ALL
  SELECT e.org_id, e.id, e.author_membership_id, e.author_employee_id,
         e.operation_id, h.operation_id, h.reason, h.recorded_at
  FROM org_expenses e
  JOIN org_expense_review_entries h ON (h.org_id,h.expense_id)=(e.org_id,e.id)
  WHERE sqlc.arg(record_kind)::text='EXPENSE' AND e.org_id=sqlc.arg(org_id)::text::uuid
    AND e.author_membership_id=sqlc.arg(member)::text::uuid AND e.origin_kind='DIRECT'
    AND h.kind='RETURN' AND h.state='RETURNED'
    AND NOT EXISTS (SELECT 1 FROM org_expense_review_entries later
        WHERE (later.org_id,later.expense_id)=(h.org_id,h.expense_id) AND later.sequence>h.sequence)
  UNION ALL
  SELECT s.org_id, s.trip_id, s.actor_membership_id, s.actor_employee_id,
         s.operation_id, h.operation_id, h.reason, h.recorded_at
  FROM org_trip_review_entries s
  JOIN org_trip_review_entries h ON (h.org_id,h.trip_id)=(s.org_id,s.trip_id)
  WHERE sqlc.arg(record_kind)::text='TRIP' AND s.org_id=sqlc.arg(org_id)::text::uuid
    AND s.sequence=1 AND s.kind='SUBMIT' AND s.actor_membership_id=sqlc.arg(member)::text::uuid
    AND h.kind='RETURN' AND h.state='RETURNED'
    AND NOT EXISTS (SELECT 1 FROM org_trip_review_entries other
        WHERE (other.org_id,other.trip_id)=(h.org_id,h.trip_id)
          AND (other.sequence>h.sequence OR other.kind='AMEND'))
)
SELECT c.record_id::text AS record_id, c.reason, c.recorded_at
FROM current_returns c
JOIN org_memberships m ON (m.org_id,m.id)=(c.org_id,c.author_membership_id)
    AND m.state='ACTIVE' AND m.account_id=sqlc.arg(account_id)::text::uuid
JOIN org_employee_identities person ON (person.org_id,person.id)=(m.org_id,m.employee_id)
    AND person.state='ACTIVE' AND person.merged_into IS NULL
JOIN org_sync_operations o ON (o.org_id,o.operation_id)=(c.org_id,c.submit_id)
    AND o.membership_id=m.id AND o.owner_account_id=m.account_id
WHERE org_sync_review_employee_canonical(c.org_id,c.author_employee_id)=m.employee_id
    AND (sqlc.arg(after_id)::text='' OR c.record_id>NULLIF(sqlc.arg(after_id)::text,'')::uuid)
    AND (sqlc.arg(notice_id)::text='' OR EXISTS (
        SELECT 1 FROM org_notification_notices n
        JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
        WHERE n.org_id=m.org_id AND n.membership_id=m.id
          AND n.id=NULLIF(sqlc.arg(notice_id)::text,'')::uuid
          AND r.kind='appr.record.decided' AND r.source_event_name=r.kind
          AND r.params->>'outcome'='RETURNED' AND r.params->>'record'=sqlc.arg(record_kind)::text
          AND r.source_target_type=sqlc.arg(target_type)::text
          AND r.source_event_id=c.operation_id AND r.source_target_id=c.record_id
    ))
ORDER BY c.record_id LIMIT sqlc.arg(row_limit)::int;
