-- The app account of the person behind a session: empty for the owner and for
-- a person without one (B-BR-CTB-15).
-- name: SessionLinkedAccount :one
SELECT COALESCE(m.account_id::text, '')::text AS account_id
FROM admin_sessions s LEFT JOIN backoffice_members m ON m.id = s.member_id
WHERE s.id = @session_id;
