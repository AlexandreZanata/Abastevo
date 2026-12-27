#!/usr/bin/env bash
# One server of a pair of Abastevo servers: its live copy of the database and
# its part in a planned change of the primary. Runs as root on that server.
#
#   replica.sh open            primary: let the other server copy the database
#   replica.sh close           primary: the other server left for good
#   replica.sh copy            standby: take the first copy into the empty volume
#   replica.sh status          both: role, position and delay, as JSON
#   replica.sh identity        read the database identity and live replication slots
#   replica.sh follow          a primary that was stopped cleanly becomes standby
#   replica.sh promote         standby: become the primary
#   replica.sh media           copy the private photos from the other server
#   replica.sh hold|unhold     stop and allow writes at the edge of this server
#   replica.sh edge ROLE       alone, primary or follower: where the edge sends requests
#   replica.sh schedules on|off   the CronJobs and timers of the primary
#   replica.sh role ROLE       primary or follower: what the release agent does here
#   replica.sh settings        names and digests of the Secrets, ConfigMaps and switches
#   replica.sh takeover        standby: the other server is dead, do everything here
#   replica.sh last-position   end of the history of a database that was stopped
#
# Settings: /etc/abastevo-replica.env (replica.env.example explains them).
# docs/operations/two-servers.md says when each one is used.
set -euo pipefail
# shellcheck source=replica.env.example
. "${ABASTEVO_REPLICA_ENV:-/etc/abastevo-replica.env}"
key_file="${REPLICA_KEY:-/etc/abastevo-replica.key}"
hold=/run/abastevo/hold-writes

k() { k3s kubectl -n "$NAMESPACE" "$@"; }
die() { echo "replica: $*" >&2; exit 1; }
sql() {
  # shellcheck disable=SC2016 # the variables belong to the database container
  k exec -i "$DB" -- sh -c 'exec psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At'
}
# Both names go into SQL as a replication slot, which allows only these characters.
for name in "${SERVER-}" "${PEER_SERVER-}"; do
  [[ "$name" =~ ^[a-z0-9_]{0,63}$ ]] || die "SERVER and PEER_SERVER take only a-z, 0-9 and _"
done
# The password goes into SQL and into a connection string. What cannot work in
# both is refused; every other character stays allowed. The commands that send it
# call this first, because a failure inside "$(...)" would not stop them.
password() {
  local key; key=$(cat "$key_file") || die "$key_file cannot be read"
  [ -n "$key" ] || die "$key_file is empty"
  [[ "$key" != *[\'\\[:space:]]* ]] || die "$key_file has a quote, a backslash, a space or a line break"
  printf '%s\n' "$key"
}
in_recovery() { echo 'select pg_is_in_recovery()' | sql; }
scaled() { k get "$1" -o jsonpath='{.spec.replicas}'; }
# A slot of an earlier turn can be far behind or lost: only one in use is kept.
new_slot() {
  sql >/dev/null <<SQL
select pg_drop_replication_slot(slot_name) from pg_replication_slots where slot_name = '$PEER_SERVER' and not active;
select pg_create_physical_replication_slot('$PEER_SERVER', true)
  where not exists (select from pg_replication_slots where slot_name = '$PEER_SERVER');
SQL
}
conninfo() {
  echo "host=$PEER_DB_HOST port=$PEER_DB_PORT user=abastevo_replica password=$(password) application_name=$SERVER connect_timeout=5"
}

open() {
  password >/dev/null
  [ "$(in_recovery)" = f ] || die "this database is a standby"
  # The slot keeps what the other server has not copied yet, up to 8 GB: a long
  # absence costs a new first copy, never the disk of the primary.
  sql >/dev/null <<SQL
do \$\$ begin
  if not exists (select from pg_roles where rolname = 'abastevo_replica') then create role abastevo_replica; end if;
end \$\$;
set log_statement = 'none'; set log_min_duration_statement = -1; set log_min_error_statement = panic;
alter role abastevo_replica login replication connection limit 4 password '$(password)';
alter system set max_slot_wal_keep_size = '8GB';
SQL
  # shellcheck disable=SC2016 # the variables belong to the database container
  k exec "$DB" -- sh -c 'f=$PGDATA/pg_hba.conf; grep -q "^host replication abastevo_replica " "$f" || echo "host replication abastevo_replica 10.42.0.0/16 scram-sha-256" >> "$f"'
  echo 'select pg_reload_conf()' | sql >/dev/null
  [ "$(echo 'select count(*) from pg_hba_file_rules where error is not null' | sql)" = 0 ] || die "pg_hba.conf has an error"
  new_slot
  echo "replica: $PEER_SERVER may copy this database"
}

close() {
  # The other server left for good: nothing here may wait for it any longer.
  [ "$(in_recovery)" = f ] || die "this database is a standby"
  [ "$(echo "select count(*) from pg_stat_replication where usename = 'abastevo_replica'" | sql)" = 0 ] || die "$PEER_SERVER still copies this database; stop its database first"
  sql >/dev/null <<SQL
select pg_drop_replication_slot(slot_name) from pg_replication_slots where slot_name = '$PEER_SERVER';
alter role abastevo_replica nologin password null;
SQL
  echo "replica: this server is alone; open lets another one copy again"
}

copy() {
  password >/dev/null
  [ "$(scaled "$DB")" = 0 ] || die "scale $DB to 0 first"
  [ -d "$DATA_DIR" ] || die "$DATA_DIR does not exist"
  [ -z "$(ls -A "$DATA_DIR")" ] || die "$DATA_DIR is not empty"
  local image; image=$(k get "$DB" -o jsonpath='{.spec.template.spec.containers[0].image}')
  k create secret generic abastevo-replica --from-literal=conninfo="$(conninfo)" --dry-run=client -o yaml | k apply -f - >/dev/null
  k delete job abastevo-replica-copy --ignore-not-found >/dev/null
  chown 999:999 "$DATA_DIR"
  k apply -f - >/dev/null <<YAML
apiVersion: batch/v1
kind: Job
metadata: {name: abastevo-replica-copy}
spec:
  backoffLimit: 0
  activeDeadlineSeconds: 3600
  template:
    metadata: {labels: {app: abastevo-replica-copy}}
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      securityContext: {runAsUser: 999, runAsGroup: 999, seccompProfile: {type: RuntimeDefault}}
      containers:
      - name: copy
        image: $image
        env: [{name: CONNINFO, valueFrom: {secretKeyRef: {name: abastevo-replica, key: conninfo}}}]
        command: [sh, -ec, 'pg_basebackup -d "\$CONNINFO" -D /data -X stream -S $SERVER -c fast -R --max-rate=40M']
        volumeMounts: [{name: data, mountPath: /data}]
        securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
        resources: {requests: {cpu: 50m, memory: 128Mi}, limits: {cpu: "1", memory: 512Mi}}
      volumes: [{name: data, hostPath: {path: $DATA_DIR, type: Directory}}]
YAML
  k wait --for=condition=complete --timeout=3600s job/abastevo-replica-copy >/dev/null || { k logs job/abastevo-replica-copy --tail=5 >&2; die "the copy failed"; }
  k delete job abastevo-replica-copy >/dev/null
  k scale "$DB" --replicas=1 >/dev/null
  k rollout status "$DB" --timeout=120s >/dev/null
  [ "$(in_recovery)" = t ] || die "the copy does not run as a standby"
  echo "replica: the live copy runs"
}

status() {
  sql <<'SQL'
select case when pg_is_in_recovery() then json_build_object(
    'role', 'standby',
    'streaming', exists (select from pg_stat_wal_receiver where status = 'streaming'),
    'replayed', pg_last_wal_replay_lsn(),
    'behind_bytes', pg_wal_lsn_diff(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn()),
    'replay_age_seconds', round(extract(epoch from now() - pg_last_xact_replay_timestamp())))
  else json_build_object(
    'role', 'primary',
    'position', pg_current_wal_lsn(),
    'copies', (select coalesce(json_agg(json_build_object('name', application_name, 'state', state,
        'behind_bytes', pg_wal_lsn_diff(pg_current_wal_lsn(), replay_lsn), 'delay', replay_lag)), '[]')
      from pg_stat_replication where usename = 'abastevo_replica' and state <> 'backup'),
    'slots', (select coalesce(json_agg(json_build_object('name', slot_name, 'active', active, 'state', wal_status)), '[]')
      from pg_replication_slots)) end;
SQL
}

# Keep the 64-bit identifier as text. The sender must own the live physical
# slot named by the receiver, as configured in copy and follow.
identity() {
  sql <<'SQL' | jq -ce --arg server "$SERVER" --arg peer "$PEER_SERVER" '. + {server: $server, peer: $peer}'
select json_build_object(
  'system_id', system_identifier::text,
  'receiver', (select slot_name from pg_stat_wal_receiver where status = 'streaming'),
  'senders', (select coalesce(json_agg(r.application_name), '[]')
    from pg_stat_replication r
    join pg_replication_slots s on s.active_pid = r.pid and s.slot_name = r.application_name
    where s.active and s.slot_type = 'physical' and r.state = 'streaming'
      and r.usename = 'abastevo_replica'))
from pg_control_system();
SQL
}

follow() {
  password >/dev/null
  [ "$(scaled "$DB")" = 0 ] || die "scale $DB to 0 first"
  [ -s "$DATA_DIR/PG_VERSION" ] || die "no database in $DATA_DIR"
  [ ! -e "$DATA_DIR/postmaster.pid" ] || die "the database was not stopped cleanly; take a new copy instead"
  local conf="$DATA_DIR/postgresql.auto.conf" new
  new=$(mktemp "$conf.XXXXXX")
  { grep -vE '^primary_(conninfo|slot_name)' "$conf"; echo "primary_conninfo = '$(conninfo)'"; echo "primary_slot_name = '$SERVER'"; } > "$new"
  chown --reference="$conf" "$new"; chmod --reference="$conf" "$new"; mv "$new" "$conf"
  install -o 999 -g 999 -m 600 /dev/null "$DATA_DIR/standby.signal"
  k scale "$DB" --replicas=1 >/dev/null
  k rollout status "$DB" --timeout=120s >/dev/null
  for _ in $(seq 60); do
    [ "$(echo "select count(*) from pg_stat_wal_receiver where status = 'streaming'" | sql)" = 1 ] && {
      # The slot of the other server belongs to its time as a standby; here it would only keep old files.
      echo "select pg_drop_replication_slot(slot_name) from pg_replication_slots where slot_name = '$PEER_SERVER' and not active" | sql >/dev/null
      echo "replica: this server follows the other one"; return
    }
    sleep 1
  done
  die "the standby does not receive; read its log and take a new copy if the histories differ"
}

promote() {
  [ "$(in_recovery)" = t ] || die "this database is not a standby"
  [ "$(echo 'select pg_promote(true, 60)' | sql)" = t ] || die "the promotion did not finish"
  [ "$(in_recovery)" = f ] || die "still a standby"
  new_slot
  echo "replica: this server is the primary"
}

media() {
  # One writer only: the storage of the other server must be stopped for the last copy.
  # Help report attachments stay behind, and leave here if an older copy brought any (sync.sh).
  rsync -a --delete --numeric-ids --stats --filter='hide /*/helpdesk/' --filter='hide /*/helpdesk-q/' -e "ssh -i $SYNC_KEY -o BatchMode=yes -o ConnectTimeout=5" "$PEER:$MEDIA/" "$FILES_ROOT/$MEDIA/" | grep -E 'files transferred'
}

edge() {
  [ -f "$PEERS_DIR/$1.caddy" ] || die "no such role: $1"
  local live=${EDGE_PEERS:-/etc/caddy/abastevo/peers.caddy} config=${EDGE_CONFIG:-/etc/caddy/Caddyfile} old
  old=$(mktemp); cp -p "$live" "$old"
  cat "$PEERS_DIR/$1.caddy" > "$live"
  if ! { caddy validate --config "$config" --adapter caddyfile && systemctl reload "${EDGE_UNIT:-caddy}"; } >/dev/null 2>&1; then
    cat "$old" > "$live"; rm -f "$old"; systemctl reload "${EDGE_UNIT:-caddy}"; die "the edge refused the role $1; the former one is back"
  fi
  rm -f "$old"; echo "replica: the edge of this server is $1"
}

role() {
  [ -n "$AGENT_TIMER" ] || return 0
  systemctl stop "$AGENT_TIMER"
  sed -i '/^ABASTEVO_ROLE=/d' "$AGENT_ENV"; echo "ABASTEVO_ROLE=$1" >> "$AGENT_ENV"
  systemctl start "$AGENT_TIMER"
}

# Writes of the last moments may be missing: the copy runs a few milliseconds
# behind. So this is never automatic, and it refuses while the other server
# still answers: two primaries would each keep a part of the new writes.
takeover() {
  local answer
  answer=$(curl -s -m 5 -o /dev/null -w '%{http_code}' "$PEER_URL/health/live" || true)
  [ "$answer" != 200 ] || die "the other server still answers; use switchover.sh"
  echo 'select 1' | PGCONNECT_TIMEOUT=5 k exec -i "$DB" -- psql -qAt "$(conninfo) dbname=postgres" 2>/dev/null | grep -q 1 && die "the database of the other server still answers"
  promote
  k scale "$STORAGE" --replicas=1 >/dev/null; k rollout status "$STORAGE" --timeout=90s >/dev/null
  edge alone
  role primary
  schedules on
  echo "replica: this server does everything now. Point the DNS records here, and never start the database of the other server again: take a new copy there (replica.sh copy)."
}

# One line for each object, to compare two servers, and one for each ANPFUEL_
# variable that the Deployment itself gives to the API and to the worker: a
# release changes only the images, so a switch such as ANPFUEL_COINS_ENABLED is
# set by hand on each server. The digest hides the values; do not publish it, a
# short value could be guessed from it.
settings() {
  { k get secret,configmap -o json | jq -r '.items[]
      | select(.metadata.name | IN("abastevo-replica", "kube-root-ca.crt") | not)
      | [.kind + "/" + .metadata.name, ([.data, .binaryData] | tojson | @base64)] | @tsv'
    k get "$API" -o json | jq -r '.metadata.name as $deployment | .spec.template.spec.containers[]
      | .name as $container | .env[]? | select(.name | startswith("ANPFUEL_"))
      | ["Deployment/\($deployment)/\($container)/\(.name)", ([.value, .valueFrom] | tojson | @base64)] | @tsv'
  } | while IFS=$'\t' read -r name data; do printf '%s %s\n' "$name" "$(printf %s "$data" | sha256sum | cut -d' ' -f1)"; done | LC_ALL=C sort
}

schedules() {
  local suspend=true; [ "$1" = on ] && suspend=false
  for job in $CRONJOBS; do k patch cronjob "$job" -p "{\"spec\":{\"suspend\":$suspend}}" >/dev/null; done
  for timer in $PRIMARY_TIMERS; do
    systemctl cat "$timer" >/dev/null 2>&1 || continue
    if [ "$1" = on ]; then systemctl enable -q --now "$timer"; else systemctl disable -q --now "$timer"; fi
  done
  echo "replica: schedules $1"
}

# Read with the tools of the database image: the database itself is stopped.
last-position() {
  local image; image=$(k get "$DB" -o jsonpath='{.spec.template.spec.containers[0].image}')
  # containerd keeps an image under its name with the tag or with the digest.
  image=$(k3s ctr -n k8s.io images ls -q | awk -v digest="${image##*@}" 'index($0, digest) { name = $0 } END { print name }')
  [ -n "$image" ] || die "the database image is not on this host"
  k3s ctr -n k8s.io run --rm --mount "type=bind,src=$DATA_DIR,dst=/data,options=rbind:ro" --user 999:999 \
    "$image" "abastevo-last-position-$$" sh -c 'pg_controldata -D /data' |
    awk -F': +' '/^Database cluster state/ { state = $2 } /^Latest checkpoint location/ { at = $2 }
      END { if (state != "shut down") { print "the database state is: " state > "/dev/stderr"; exit 1 } print at }'
}

case "${1:-}" in
  last-position|settings|open|close|copy|status|identity|follow|promote|takeover|media) "$1" ;;
  hold) mkdir -p "$(dirname "$hold")"; touch "$hold"; echo "replica: writes are held" ;;
  unhold) rm -f "$hold"; echo "replica: writes are allowed" ;;
  edge|schedules|role) [ $# = 2 ] || die "$1 needs a value"; "$1" "$2" ;;
  *) sed -n '2,25p' "$0" >&2; exit 2 ;;
esac
