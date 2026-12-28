#!/usr/bin/env bash
# B-BR-HELP-11. The real helpdesk migration and a custom-format PostgreSQL
# dump in a temporary database. No persisted tables, host sockets or network.
set -euo pipefail
cd "$(dirname "$0")/../.."
if [[ ${1:-} != inside ]]; then
    image=$(awk '/image: postgis\/postgis:/{print $2;exit}' infra/compose.dev.yml)
    [[ "$image" =~ ^postgis/postgis:.*@sha256:[0-9a-f]{64}$ ]]
    tar -cf - scripts/tests/test-restore-helpdesk.sh backend/db/migrations/000450_helpdesk.sql infra/db/restore-helpdesk.sql |
        docker run --rm -i --network none --user 999:999 --read-only --cap-drop ALL \
          --security-opt no-new-privileges --tmpfs /tmp:size=384m,mode=1777 \
          --entrypoint bash "$image" -ec 'cd /tmp && tar xf - && bash scripts/tests/test-restore-helpdesk.sh inside'
    exit
fi

[[ "$PWD" == /tmp && "$(ls /sys/class/net)" == lo && "$(id -u)" == 999 ]]
export PGHOST=/tmp PGUSER=postgres PGDATABASE=postgres
initdb -D /tmp/pg --no-locale -E UTF8 --auth=trust -U postgres >/dev/null
pg_ctl -D /tmp/pg -l /tmp/log -o "-F -k /tmp -c listen_addresses='' -c shared_buffers=16MB" -w start >/dev/null
trap 'pg_ctl -D /tmp/pg -m immediate -w stop >/dev/null' EXIT

sql() { psql -XqAt -v ON_ERROR_STOP=1 "$@"; }
target=anpfuel_drill_20261001T000000Z
fix=infra/db/restore-helpdesk.sql
apply_restore() { sql -d "$target" -v empty_private_helpdesk=confirmed -f "$fix"; }
expect_refusal() {
    if "$@" >/dev/null 2>&1; then
        echo "unexpected success" >&2
        exit 1
    fi
}
sql <<'SQL'
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE accounts (id uuid PRIMARY KEY, status text);
CREATE TABLE account_session_families (account_id uuid, revoked_at timestamptz);
\i backend/db/migrations/000450_helpdesk.sql
INSERT INTO accounts VALUES (gen_random_uuid(),'active');
INSERT INTO helpdesk_reports(id,account_id,client_token,request_sha256,category,subject,status,created_at,status_changed_at,last_message_at)
SELECT gen_random_uuid(),id,gen_random_uuid(),decode(repeat('00',32),'hex'),'OTHER','test','WAITING_SUPPORT',now(),now(),now() FROM accounts;
INSERT INTO helpdesk_messages(id,report_id,account_id,author,client_token,request_sha256,body,created_at)
SELECT gen_random_uuid(),id,account_id,'OWNER',gen_random_uuid(),request_sha256,'preserved',now() FROM helpdesk_reports;
INSERT INTO helpdesk_files(id,account_id,report_id,message_id,client_token,kind,declared_bytes,declared_sha256,
    state,received_mask,final_key,final_bytes,thumbnail_key,thumbnail_bytes,created_at,held_until)
SELECT gen_random_uuid(),m.account_id,CASE WHEN n=1 THEN m.report_id END,CASE WHEN n=1 THEN m.id END,
    gen_random_uuid(),'PICTURE',120,repeat('a',64),s,1,CASE WHEN n<=2 THEN 'picture-'||n END,
    CASE WHEN n<=2 THEN 100 ELSE 0 END,CASE WHEN n=1 THEN 'small' END,CASE WHEN n=1 THEN 20 ELSE 0 END,now(),now()+interval '2 hours'
FROM helpdesk_messages m CROSS JOIN unnest(ARRAY['READY','READY','UPLOADED','RESERVED','REMOVED','REFUSED']) WITH ORDINALITY AS u(s,n);
INSERT INTO helpdesk_purge(object_key) VALUES ('already-queued');
SQL
pg_dump -Fc -f /tmp/copy postgres
createdb -T template0 "$target"
restore_section() { pg_restore --no-owner --exit-on-error -d "$target" --section="$1" /tmp/copy; }
restore_section pre-data
restore_section data
before=$(sql -d "$target" -c 'SELECT md5(string_agg(f::text, $$|$$ ORDER BY id)) FROM helpdesk_files f')
expect_refusal sql -d "$target" -f "$fix"
expect_refusal sql -d "$target" -v empty_private_helpdesk=no -f "$fix"
sql -c "ALTER DATABASE \"$target\" RENAME TO other_restore"
expect_refusal sql -d other_restore -v empty_private_helpdesk=confirmed -f "$fix"
sql -c "ALTER DATABASE other_restore RENAME TO \"$target\""
# Fail a mid-update check, then verify complete rollback below.
sql -d "$target" -c "ALTER TABLE helpdesk_files ADD CONSTRAINT simulate_failure CHECK (received_mask<>0) NOT VALID"
expect_refusal apply_restore
sql -d "$target" -c "ALTER TABLE helpdesk_files DROP CONSTRAINT simulate_failure"

# A concurrent reader must stop the procedure without changing a single row.
sql -d "$target" <<'SQL' >/dev/null &
BEGIN;
LOCK TABLE helpdesk_files IN ACCESS SHARE MODE;
\! touch /tmp/locked
SELECT pg_sleep(3);
ROLLBACK;
SQL
reader=$!
for _ in {1..100}; do [[ -e /tmp/locked ]] && break; sleep 0.02; done
[[ -e /tmp/locked ]]
expect_refusal apply_restore
wait "$reader"
[[ "$(sql -d "$target" -c 'SELECT md5(string_agg(f::text, $$|$$ ORDER BY id)) FROM helpdesk_files f')" == "$before" ]]
apply_restore
apply_restore
restore_section post-data
expect_refusal apply_restore
check() { [[ "$(sql -d "$target" -c "$1")" == "$2" ]] || { echo "failed: $1" >&2; exit 1; }; }
check "SELECT count(*) FROM helpdesk_files WHERE state IN ('READY','UPLOADED') OR received_mask<>0 OR final_key IS NOT NULL OR thumbnail_key IS NOT NULL OR final_bytes+thumbnail_bytes<>0" 0
check "SELECT count(*) FROM helpdesk_files WHERE state='RESERVED' AND held_until<=now()" 2
check "SELECT count(*) FROM helpdesk_files WHERE state='REMOVED'" 3
check "SELECT count(*) FROM helpdesk_files WHERE state='REFUSED'" 1
check "SELECT count(*),sum(declared_bytes),count(DISTINCT client_token) FROM helpdesk_files" '6|720|6'
check "SELECT body,state FROM helpdesk_messages m JOIN helpdesk_files f ON m.id=f.message_id" 'preserved|REMOVED'
check "SELECT string_agg(object_key,',') FROM helpdesk_purge" already-queued
check "SELECT count(*) FROM pg_trigger WHERE tgname='helpdesk_files_purge' AND tgenabled='O'" 1
check "SELECT has_function_privilege('public','helpdesk_queue_purge()','EXECUTE')" f
[[ "$(sql -d postgres -c "SELECT count(*) FROM helpdesk_files WHERE state='READY'")" == 2 ]]
echo 'helpdesk restore: history, quotas, fresh parts, guards, ACLs and purge queue OK'
