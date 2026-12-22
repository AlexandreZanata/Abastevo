-- name: SupplierStationExists :one
SELECT EXISTS(SELECT 1 FROM directory_stations WHERE id=sqlc.arg(station_id)::text::uuid);

-- name: CreateSupplier :exec
INSERT INTO org_suppliers(org_id,id,kinds,name,legal_name,document_kind,document,municipality,state,contact,station_id,created_by)
VALUES(sqlc.arg(org_id)::text::uuid,sqlc.arg(id)::text::uuid,sqlc.arg(kinds)::text[],sqlc.arg(name)::text,sqlc.arg(legal_name)::text,
 sqlc.arg(document_kind)::text,sqlc.arg(document)::text,sqlc.arg(municipality)::text,sqlc.arg(state)::text,sqlc.arg(contact)::text,
 NULLIF(sqlc.arg(station_id)::text,'')::uuid,sqlc.arg(member)::text::uuid);

-- name: SupplierRevision :one
SELECT revision,(archived_at IS NOT NULL)::boolean AS archived FROM org_suppliers
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid FOR UPDATE;

-- name: UpdateSupplier :execrows
UPDATE org_suppliers SET revision=revision+1,kinds=sqlc.arg(kinds)::text[],name=sqlc.arg(name)::text,legal_name=sqlc.arg(legal_name)::text,
 document_kind=CASE WHEN sqlc.arg(keep_document)::boolean THEN document_kind ELSE sqlc.arg(document_kind)::text END,
 document=CASE WHEN sqlc.arg(keep_document)::boolean THEN document ELSE sqlc.arg(document)::text END,municipality=sqlc.arg(municipality)::text,state=sqlc.arg(state)::text,
 contact=sqlc.arg(contact)::text,station_id=NULLIF(sqlc.arg(station_id)::text,'')::uuid
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid AND revision=sqlc.arg(expected)::bigint AND archived_at IS NULL;

-- name: ArchiveSupplier :execrows
UPDATE org_suppliers SET revision=revision+1,archived_at=clock_timestamp()
WHERE org_id=sqlc.arg(org_id)::text::uuid AND id=sqlc.arg(id)::text::uuid AND revision=sqlc.arg(expected)::bigint AND archived_at IS NULL;

-- name: ListSuppliers :many
SELECT s.id::text AS id,s.revision,s.kinds,s.name,s.legal_name,s.document_kind,s.document,s.municipality,s.state,s.contact,
 COALESCE(s.station_id::text,'')::text AS station_id,COALESCE(d.display_name,'')::text AS station_name,s.updated_at,s.archived_at
FROM org_suppliers s LEFT JOIN directory_stations d ON d.id=s.station_id
WHERE s.org_id=sqlc.arg(org_id)::text::uuid AND (s.archived_at IS NOT NULL)=sqlc.arg(archived)::boolean
 AND (sqlc.arg(kind)::text='' OR sqlc.arg(kind)::text=ANY(s.kinds))
 AND (sqlc.arg(text)::text='' OR strpos(lower(s.name),lower(sqlc.arg(text)::text))>0 OR strpos(lower(s.legal_name),lower(sqlc.arg(text)::text))>0
  OR sqlc.arg(document)::text<>'' AND s.document=sqlc.arg(document)::text)
 AND (sqlc.arg(after_id)::text='' OR (lower(s.name),s.id)>(SELECT lower(a.name),a.id FROM org_suppliers a WHERE a.org_id=s.org_id AND a.id=NULLIF(sqlc.arg(after_id)::text,'')::uuid))
ORDER BY lower(s.name),s.id LIMIT sqlc.arg(row_limit)::integer;

-- name: ListSupplierNames :many
SELECT s.id::text AS id,s.kinds,s.name,(s.archived_at IS NOT NULL)::boolean AS archived
FROM org_suppliers s WHERE s.org_id=sqlc.arg(org_id)::text::uuid
 AND (sqlc.arg(after_id)::text='' OR (lower(s.name),s.id)>(SELECT lower(a.name),a.id FROM org_suppliers a WHERE a.org_id=s.org_id AND a.id=NULLIF(sqlc.arg(after_id)::text,'')::uuid))
ORDER BY lower(s.name),s.id LIMIT sqlc.arg(row_limit)::integer;
