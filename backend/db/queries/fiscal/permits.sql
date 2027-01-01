-- name: FiscalPrimaryPermit :one
-- B-BR-FIS-042. The permit table limits reads to a direct login on the
-- admitted database. Repeat the scope at each intent via restrictive RLS.
SELECT EXISTS (
 SELECT FROM public.fiscal_journal_permits
 WHERE family=sqlc.arg(family)::text AND access_mode='PRIMARY'
   AND login_name=current_user AND current_user=session_user
   AND expires_at>clock_timestamp()
)::boolean AS permitted;
