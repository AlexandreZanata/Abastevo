-- Read-only views of station representation requests (B-BR-BO-30). A storage
-- key leaves only through StationDocument, for the server's own read.

-- name: OpenStationClaims :many
SELECT p.id, p.station_id, s.display_name, s.state::text AS uf, p.role, p.state, p.operator_cnpj, p.created_at, p.updated_at,
    d.usable AS documents, d.next_expiry::timestamptz AS documents_until,
    EXISTS (SELECT 1 FROM profile_claims o WHERE o.station_id = p.station_id AND o.id <> p.id
              AND o.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review')) AS competing
FROM profile_claims p
JOIN directory_stations s ON s.id = p.station_id
CROSS JOIN LATERAL (SELECT count(*)::int AS usable, min(f.expires_at) AS next_expiry FROM claim_proofs f
    WHERE f.claim_id = p.id AND f.status IN ('received', 'verified') AND f.expires_at > now()) d
WHERE p.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review')
  AND (NOT @only_ready::boolean OR d.usable > 0)
  AND (p.created_at, p.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY p.created_at, p.id
LIMIT @page_limit;

-- name: ClosedStationClaims :many
SELECT p.id, p.station_id, s.display_name, s.state::text AS uf, p.role, p.state, p.operator_cnpj, p.created_at, p.updated_at
FROM profile_claims p
JOIN directory_stations s ON s.id = p.station_id
WHERE p.state IN ('approved', 'denied', 'cancelled', 'expired')
  AND (p.updated_at, p.id) < (@before_at::timestamptz, @before_id::uuid)
ORDER BY p.updated_at DESC, p.id DESC
LIMIT @page_limit;

-- name: CountReadyStationClaims :one
SELECT count(*)::int FROM profile_claims p
WHERE p.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review')
  AND EXISTS (SELECT 1 FROM claim_proofs f WHERE f.claim_id = p.id AND f.status IN ('received', 'verified') AND f.expires_at > now());

-- name: StationClaim :one
SELECT p.id, p.account_id, p.station_id, s.display_name, s.state::text AS uf, s.address, p.role, p.scopes, p.state, p.operator_cnpj,
    p.created_at, p.updated_at, a.status AS account_status, a.created_at AS account_since, COALESCE(d.alias, '')::text AS account_alias
FROM profile_claims p
JOIN directory_stations s ON s.id = p.station_id
JOIN accounts a ON a.id = p.account_id
LEFT JOIN community_driver_aliases d ON d.account_id = p.account_id
WHERE p.id = @id;

-- A decided request keeps its documents closed until the sweep erases them (BR-CLAIM-012).
-- name: StationClaimDocuments :many
SELECT f.id, f.evidence_kind, f.bytes_size, f.created_at, f.expires_at,
    (CASE WHEN f.status = 'rejected' THEN 'REJECTED'
          WHEN f.status NOT IN ('received', 'verified') OR f.expires_at <= now() THEN 'EXPIRED'
          WHEN p.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review') THEN 'AVAILABLE' ELSE 'CLOSED' END)::text AS state
FROM claim_proofs f JOIN profile_claims p ON p.id = f.claim_id
WHERE f.claim_id = @claim_id ORDER BY f.created_at, f.id LIMIT 50;

-- name: StationClaimDecisions :many
SELECT c.decision, c.reason, c.reviewer, c.decided_at, COALESCE(m.name, '')::text AS member_name
FROM claim_decisions c
LEFT JOIN backoffice_members m ON c.reviewer = 'member:' || m.id::text
WHERE c.claim_id = @claim_id ORDER BY c.decided_at, c.id LIMIT 50;

-- name: CompetingStationClaims :many
SELECT p.id, p.role, p.state, p.created_at FROM profile_claims p
WHERE p.station_id = @station_id AND p.id <> @id
  AND p.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review')
ORDER BY p.created_at, p.id LIMIT 20;

-- Only a request under review opens its documents (BR-CLAIM-012).
-- name: StationDocument :one
SELECT f.object_key, f.sha256, f.bytes_size FROM claim_proofs f
JOIN profile_claims p ON p.id = f.claim_id
WHERE f.id = @id AND f.claim_id = @claim_id AND f.status IN ('received', 'verified') AND f.expires_at > now()
  AND p.state IN ('draft', 'awaiting_proof', 'checking', 'needs_information', 'in_review');

-- name: RegisteredCNPJ :one
SELECT i.normalized_value FROM directory_identifiers i
WHERE i.station_id = @station_id AND i.kind = 'CNPJ' AND i.valid_to IS NULL
ORDER BY i.valid_from DESC, i.id LIMIT 1;

-- The share lock orders a decision after or before the account's deletion.
-- name: LockAccountStatus :one
SELECT status FROM accounts WHERE id = @id FOR SHARE;

-- name: MemberAccount :one
SELECT COALESCE(account_id::text, '')::text FROM backoffice_members WHERE id = @id;

-- name: Representations :many
SELECT g.id, g.station_id, s.display_name, s.state::text AS uf, g.operator_cnpj, g.role, g.status, g.claim_id,
    g.valid_from, g.valid_to, g.status_reason, g.status_changed_at, COALESCE(d.alias, '')::text AS account_alias
FROM representation_grants g
JOIN directory_stations s ON s.id = g.station_id
LEFT JOIN community_driver_aliases d ON d.account_id = g.account_id
WHERE (sqlc.narg('station_id')::uuid IS NULL OR g.station_id = sqlc.narg('station_id')::uuid)
  AND (sqlc.narg('status')::text IS NULL OR g.status = sqlc.narg('status')::text)
  AND g.id > @after_id::uuid
ORDER BY g.id
LIMIT @page_limit;
