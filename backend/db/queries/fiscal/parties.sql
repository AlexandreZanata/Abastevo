-- name: FiscalPartyLatest :one
SELECT revision,state,recorded_at FROM org_fiscal_parties
WHERE org_id=sqlc.arg(org_id)::text::uuid AND party_id=sqlc.arg(party_id)::text::uuid
ORDER BY revision DESC LIMIT 1;

-- name: FiscalPartyDetails :one
SELECT role,name,document,ie_indicator,state_registration,street,street_number,complement,district,postal_code,municipality_code,
 COALESCE(supplier_id::text,'')::text AS supplier_id
FROM org_fiscal_party_details
WHERE org_id=sqlc.arg(org_id)::text::uuid AND party_id=sqlc.arg(party_id)::text::uuid AND revision=sqlc.arg(revision);

-- name: FiscalPartyRevision :exec
INSERT INTO org_fiscal_parties(org_id,operation_id,actor_membership_id,party_id,revision,state)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(party_id)::text::uuid,sqlc.arg(revision),sqlc.arg(state));

-- name: FiscalPartyRecord :exec
INSERT INTO org_fiscal_party_details(org_id,party_id,revision,role,name,document,ie_indicator,state_registration,
 street,street_number,complement,district,postal_code,municipality_code,supplier_id)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(party_id)::text::uuid,sqlc.arg(revision),sqlc.arg(role),sqlc.arg(name),
 sqlc.arg(document),sqlc.arg(ie_indicator),sqlc.arg(state_registration),sqlc.arg(street),sqlc.arg(street_number),
 sqlc.arg(complement),sqlc.arg(district),sqlc.arg(postal_code),sqlc.arg(municipality_code),NULLIF(sqlc.arg(supplier_id)::text,'')::uuid);

-- name: FiscalPartyErase :execrows
-- The row policy refuses this until the ERASED revision exists.
DELETE FROM org_fiscal_party_details
WHERE org_id=sqlc.arg(org_id)::text::uuid AND party_id=sqlc.arg(party_id)::text::uuid;

-- name: FiscalPartyDocumentTaken :one
-- The caller holds the organization write lock, so two saves cannot both miss
-- the other. Only current revisions count.
SELECT EXISTS(SELECT 1 FROM org_fiscal_party_details d
 WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.document=sqlc.arg(document)::text AND d.document<>''
  AND d.party_id<>sqlc.arg(party_id)::text::uuid
  AND NOT EXISTS(SELECT 1 FROM org_fiscal_parties n WHERE n.org_id=d.org_id AND n.party_id=d.party_id AND n.revision>d.revision))::boolean AS taken;

-- name: FiscalPartySupplier :one
-- A linked supplier is active and its document, when both have one, matches.
SELECT (s.document='' OR sqlc.arg(document)::text='' OR s.document=sqlc.arg(document)::text)::boolean AS matches
FROM org_suppliers s
WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND s.id=sqlc.arg(supplier_id)::text::uuid AND s.archived_at IS NULL
FOR SHARE;

-- name: FiscalPartyPosition :one
-- A cursor names one revision. An erased party has no position any more.
SELECT EXISTS(SELECT 1 FROM org_fiscal_party_details
 WHERE org_id=sqlc.arg(org_id)::text::uuid AND party_id=sqlc.arg(party_id)::text::uuid AND revision=sqlc.arg(revision))::boolean AS found;

-- name: FiscalParties :many
SELECT d.party_id::text AS party_id,d.revision,d.role,d.name,d.document,d.municipality_code
FROM org_fiscal_party_details d
WHERE d.org_id=sqlc.arg(org_id)::text::uuid
 AND NOT EXISTS(SELECT 1 FROM org_fiscal_parties n WHERE n.org_id=d.org_id AND n.party_id=d.party_id AND n.revision>d.revision)
 AND (sqlc.arg(role)::text='' OR d.role='BOTH' OR d.role=sqlc.arg(role)::text)
 AND (sqlc.arg(document)::text='' OR d.document=sqlc.arg(document)::text)
 AND (sqlc.arg(name)::text='' OR position(lower(sqlc.arg(name)::text) IN lower(d.name))>0)
 AND (sqlc.arg(after_party)::text='' OR (lower(d.name),d.party_id)>(SELECT lower(a.name),a.party_id
  FROM org_fiscal_party_details a WHERE a.org_id=d.org_id AND a.party_id=NULLIF(sqlc.arg(after_party)::text,'')::uuid
   AND a.revision=sqlc.arg(after_revision)::bigint))
ORDER BY lower(d.name),d.party_id LIMIT 51;

-- name: FiscalPartyDraft :one
-- An open draft with its current choice, zero without one. A numbered job
-- audits its draft as the target, see FiscalDraftCurrent.
SELECT d.model,
 EXISTS(SELECT 1 FROM org_audit_events a WHERE a.org_id=d.org_id AND a.target_id=d.operation_id
  AND a.target_type IN ('fiscal.nfe','fiscal.dps'))::boolean AS reserved,
 COALESCE(c.choice,0)::bigint AS choice,COALESCE(c.party_id::text,'')::text AS party_id,COALESCE(c.party_revision,0)::bigint AS party_revision
FROM org_fiscal_drafts d
LEFT JOIN LATERAL (SELECT x.choice,x.party_id,x.party_revision FROM org_fiscal_draft_parties x
 WHERE x.org_id=d.org_id AND x.draft_id=d.operation_id ORDER BY x.choice DESC LIMIT 1) c ON true
WHERE d.org_id=sqlc.arg(org_id)::text::uuid AND d.operation_id=sqlc.arg(draft_id)::text::uuid
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_drafts n WHERE n.org_id=d.org_id AND n.replaces_id=d.operation_id)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_order_lines l JOIN org_fiscal_entries c
  ON c.org_id=l.org_id AND c.corrects_id=l.sale_id AND c.kind='CUSTOMER_RETURN'
  WHERE l.org_id=d.org_id AND l.order_id=d.sale_id)
 AND NOT EXISTS (SELECT 1 FROM org_fiscal_entries r WHERE r.org_id=d.org_id AND (r.original_id=d.sale_id OR r.corrects_id=d.sale_id AND r.kind='CUSTOMER_RETURN'));

-- name: FiscalPartyChoose :exec
INSERT INTO org_fiscal_draft_parties(org_id,operation_id,actor_membership_id,draft_id,choice,party_id,party_revision)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid,
 sqlc.arg(draft_id)::text::uuid,sqlc.arg(choice),NULLIF(sqlc.arg(party_id)::text,'')::uuid,NULLIF(sqlc.arg(party_revision)::bigint,0));
