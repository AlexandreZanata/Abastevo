-- B-BR-HELP-11. Offline recovery ONLY, between pg_restore data and post-data.
-- The operator must have verified that the target uses an empty, dedicated
-- store. See docs/operations/recovery.md. No automatic promotion calls this.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL search_path = pg_catalog;
SET LOCAL abastevo.empty_private_helpdesk = :'empty_private_helpdesk';

DO $recovery$
BEGIN
    IF current_database() !~ '^anpfuel_drill_[0-9]{8}T[0-9]{6}Z$'
       OR current_setting('abastevo.empty_private_helpdesk') <> 'confirmed'
       OR pg_is_in_recovery() THEN
        RAISE EXCEPTION 'expected an isolated restore with confirmed empty attachment storage';
    END IF;

    LOCK TABLE public.helpdesk_files IN ACCESS EXCLUSIVE MODE NOWAIT;
    -- A completed schema would enqueue deletes for the old object keys.
    -- Reject even disabled triggers. Never change the trigger configuration.
    IF EXISTS (SELECT FROM pg_trigger WHERE tgrelid = 'public.helpdesk_files'::regclass)
       OR EXISTS (SELECT FROM pg_index WHERE indrelid = 'public.helpdesk_files'::regclass)
       OR EXISTS (SELECT FROM pg_rewrite WHERE ev_class = 'public.helpdesk_files'::regclass)
       OR EXISTS (SELECT FROM pg_stat_activity
                  WHERE datname = current_database() AND pid <> pg_backend_pid()
                    AND backend_type = 'client backend') THEN
        RAISE EXCEPTION 'restore requires exclusive access before post-data';
    END IF;

    -- Keep the message relationship and declaration for history and quotas.
    -- Existing reservation retry logic replaces an expired upload under the
    -- original token and rechecks every limit. No old part can be reused.
    UPDATE public.helpdesk_files
    SET state = CASE WHEN state = 'READY' THEN 'REMOVED'
                     WHEN state = 'UPLOADED' THEN 'RESERVED'
                     ELSE state END,
        held_until = CASE WHEN state IN ('RESERVED', 'UPLOADED')
                          THEN least(held_until, CURRENT_TIMESTAMP)
                          ELSE held_until END,
        received_mask = 0,
        final_key = NULL, final_bytes = 0,
        thumbnail_key = NULL, thumbnail_bytes = 0
    WHERE state IN ('READY', 'UPLOADED')
       OR (state = 'RESERVED' AND held_until > CURRENT_TIMESTAMP)
       OR received_mask <> 0;
END
$recovery$;
COMMIT;
