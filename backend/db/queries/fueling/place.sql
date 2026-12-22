-- name: FuelingPlace :one
-- What the driver typed and the supplier the company linked last.
SELECT COALESCE(f.place_name,'')::text AS typed_name,COALESCE(l.revision,0)::bigint AS revision,
 COALESCE(l.supplier_id::text,'')::text AS supplier_id,COALESCE(s.name,'')::text AS supplier_name
FROM org_fuelings f
LEFT JOIN LATERAL(SELECT p.revision,p.supplier_id FROM org_fueling_place_links p WHERE (p.org_id,p.fueling_id)=(f.org_id,f.id) ORDER BY p.revision DESC LIMIT 1) l ON true
LEFT JOIN org_suppliers s ON (s.org_id,s.id)=(f.org_id,l.supplier_id)
WHERE f.org_id=sqlc.arg(org_id)::text::uuid AND f.id=sqlc.arg(fueling_id)::text::uuid;

-- name: LinkFuelingPlace :exec
INSERT INTO org_fueling_place_links(org_id,fueling_id,revision,supplier_id,operation_id,linked_by)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,sqlc.arg(revision)::bigint,NULLIF(sqlc.arg(supplier_id)::text,'')::uuid,
 sqlc.arg(operation_id)::text::uuid,sqlc.arg(member)::text::uuid);

-- name: ReadFuelingPlaceLink :one
SELECT revision,COALESCE(supplier_id::text,'')::text AS supplier_id FROM org_fueling_place_links
WHERE (org_id,fueling_id,operation_id)=(sqlc.arg(org_id)::text::uuid,sqlc.arg(fueling_id)::text::uuid,sqlc.arg(operation_id)::text::uuid);
