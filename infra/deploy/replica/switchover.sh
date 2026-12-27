#!/usr/bin/env bash
# Planned change of the primary server, without losing a write.
#
#   switchover.sh OLD NEW [--check]
#
# OLD and NEW are SSH names of the present primary and of its standby; run it on
# the operator's computer. --check only proves that the change could start.
# Reads go on during the change; writes wait at the edge and get 503 with a
# Retry-After. Until the promotion, any failure puts everything back. After it
# the script never goes back by itself: OLD could miss new writes.
# docs/operations/two-servers.md explains every step and what to do afterwards.
set -euo pipefail
[[ $# == 2 || ( $# == 3 && ${3:-} == --check ) ]] || { sed -n '2,13p' "$0" >&2; exit 2; }
OLD=$1 NEW=$2
[[ -n $OLD && -n $NEW && $OLD != "$NEW" && $OLD != -* && $NEW != -* ]] || {
  echo "Provide two distinct server names." >&2
  exit 2
}
REPLICA=${REPLICA:-/usr/local/sbin/abastevo-replica}
# Another settings file of both servers, for a rehearsal on test copies.
SETTINGS=${SETTINGS:-/etc/abastevo-replica.env}
# It goes into the commands of both servers.
[[ "$SETTINGS" =~ ^/[A-Za-z0-9._/-]+$ ]] || { echo "SETTINGS must be a plain absolute path" >&2; exit 2; }
promoted=false changed=false held_at=0
say() { printf '%s %s\n' "$(date -u +%T)" "$*"; }
on() { local host=$1; shift; ssh -o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=4 "$host" "set -euo pipefail; . $SETTINGS; k() { k3s kubectl -n \"\$NAMESPACE\" \"\$@\"; }; $*"; }
replica() { local host=$1; shift; ssh -o BatchMode=yes -o ConnectTimeout=5 "$host" "ABASTEVO_REPLICA_ENV=$SETTINGS $REPLICA $*"; }
field() { jq -r "$1"; }
fail() { say "STOP: $*"; exit 1; }

back() {
  local code=$?
  trap - EXIT
  [ $code = 0 ] && exit 0
  if $promoted; then
    say "the new primary is $NEW; nothing goes back by itself. Finish by hand with docs/operations/two-servers.md"
  elif $changed; then
    say "putting everything back on $OLD"
    # shellcheck disable=SC2016
    on "$NEW" 'k scale "$STORAGE" --replicas=0 >/dev/null' || say "CHECK THE STORAGE OF $NEW"
    # shellcheck disable=SC2016 # evaluated on the server
    on "$OLD" 'k scale "$DB" --replicas=1; k rollout status "$DB" --timeout=120s; k scale "$STORAGE" "$API" --replicas=1; k rollout status "$API" --timeout=180s' >/dev/null || say "CHECK $OLD BY HAND"
    for host in "$OLD" "$NEW"; do replica "$host" unhold || say "CHECK THE HOLD ON $host"; done
    replica "$OLD" schedules on || true
    for host in "$OLD" "$NEW"; do
      # shellcheck disable=SC2016
      on "$host" '[ -z "$AGENT_TIMER" ] || systemctl start "$AGENT_TIMER"' || true
    done
    say "back on $OLD, writes were held for $(( $(date +%s) - held_at )) s"
  fi
  exit "$code"
}
trap back EXIT

say "check both servers"
old=$(replica "$OLD" status)
new=$(replica "$NEW" status)
[ "$(field .role <<<"$old")" = primary ] || fail "$OLD is not the primary"
[ "$(field '.role + " " + (.streaming|tostring)' <<<"$new")" = "standby true" ] || fail "$NEW is not a live standby: $new"
[ "$(field '[.copies[].behind_bytes] | max // 1e12 | . < 1048576' <<<"$old")" = true ] || fail "the standby is late: $old"
old_identity=$(replica "$OLD" identity)
new_identity=$(replica "$NEW" identity)
jq -en --argjson old "$old_identity" --argjson new "$new_identity" '
  ($old.system_id | test("^[0-9]+$")) and $old.system_id == $new.system_id and
  ($old.server | test("^[a-z0-9_]+$")) and ($new.server | test("^[a-z0-9_]+$")) and
  $old.server != $new.server and $old.peer == $new.server and $new.peer == $old.server and
  $old.receiver == null and $new.receiver == $new.server and
  ($old.senders | type == "array" and index($new.server) != null)
' >/dev/null || fail "the databases are not a matching primary and streaming standby"
# shellcheck disable=SC2016 # evaluated on the server
image='k get "$API" -o json | jq -c "[.spec.template.spec.containers[].image]"'
old_image=$(on "$OLD" "$image")
new_image=$(on "$NEW" "$image")
[[ -n $old_image && $old_image != '[]' && $old_image == "$new_image" ]] || fail "cannot confirm matching releases"
old_settings=$(replica "$OLD" settings)
new_settings=$(replica "$NEW" settings)
[[ -n $old_settings && -n $new_settings ]] || fail "no settings to compare"
different=$(LC_ALL=C comm -3 <(printf '%s\n' "$old_settings") <(printf '%s\n' "$new_settings") | awk '{ print $1 }' | sort -u | tr '\n' ' ')
[ -z "$different" ] || fail "not equal on both servers: $different"
# shellcheck disable=SC2016
on "$NEW" 'curl -fsS -m 5 "$LOCAL_URL/health/ready"' >/dev/null || fail "the API of $NEW is not ready"
# shellcheck disable=SC2016
jobs=$(on "$OLD" 'k get jobs -o json | jq -r "[.items[]|select((.status.active//0)>0)|.metadata.name]|join(\" \")"')
[ -z "$jobs" ] || fail "jobs are running on $OLD: $jobs"
# last-position intentionally exits 1 when the primary is still running.
position_status=0
position_check=$(replica "$OLD" last-position 2>&1) || position_status=$?
[[ $position_status == 1 && $position_check == *"the database state is: in production" ]] || fail "the end position of $OLD cannot be read"
say "ready: $old"
[ "${3:-}" = --check ] && exit 0
replica "$NEW" media

changed=true held_at=$(date +%s)
say "1 stop schedules and release agents"
for host in "$OLD" "$NEW"; do
  # shellcheck disable=SC2016
  on "$host" '[ -z "$AGENT_TIMER" ] || { systemctl stop "$AGENT_TIMER"; ! systemctl is-active -q "${AGENT_TIMER%.timer}.service" || { echo "a release is being installed" >&2; exit 1; }; }'
done
replica "$OLD" schedules off
say "2 hold writes at both edges"
held_at=$(date +%s); replica "$OLD" hold; replica "$NEW" hold
say "3 stop the API, the worker and the storage of $OLD"
# shellcheck disable=SC2016
on "$OLD" 'k scale "$API" "$STORAGE" --replicas=0 >/dev/null; for w in "$API" "$STORAGE"; do k wait --for=delete pod -l "app=${w#*/}" --timeout=90s >/dev/null; done'
say "4 last copy of the photos"
replica "$NEW" media
# shellcheck disable=SC2016 # it starts during the next steps; nothing writes yet
on "$NEW" 'k scale "$STORAGE" --replicas=1 >/dev/null'
say "5 stop the database of $OLD; it sends its last write before it ends"
position=$(replica "$OLD" status | field .position)
# shellcheck disable=SC2016
on "$OLD" 'k scale "$DB" --replicas=0 >/dev/null; k wait --for=delete pod -l "app=${DB#*/}" --timeout=90s >/dev/null; [ ! -e "$DATA_DIR/postmaster.pid" ]' || fail "the database of $OLD did not stop cleanly"
last=$(replica "$OLD" last-position)
for _ in $(seq 60); do
  replayed=$(replica "$NEW" status | field .replayed)
  [ "$(python3 -c 'import sys; f=lambda p: (lambda a, b: (int(a, 16) << 32) + int(b, 16))(*p.split("/")); print(f(sys.argv[1]) >= max(f(sys.argv[2]), f(sys.argv[3])))' "$replayed" "$last" "$position")" = True ] && break
  replayed=; sleep 0.5
done
[ -n "$replayed" ] || fail "$NEW did not receive the last write ($last)"
say "$NEW has everything: $replayed, last write of $OLD $last"
say "6 promote $NEW"
promoted=true; replica "$NEW" promote
# shellcheck disable=SC2016
on "$NEW" 'k rollout status "$STORAGE" --timeout=90s >/dev/null'
say "7 both edges send writes to $NEW"
replica "$NEW" edge primary; replica "$OLD" edge follower
# shellcheck disable=SC2016
on "$NEW" 'for i in $(seq 40); do c=$(curl -s -m 5 -o /dev/null -w "%{http_code}" -X POST -H "Content-Type: application/json" -d "{}" "$LOCAL_URL/v1/identity/challenges" || true); case "$c" in 2*|400|422) exit 0;; esac; sleep 0.5; done; echo "a write answers $c" >&2; exit 1'
say "8 allow writes"
replica "$OLD" unhold; replica "$NEW" unhold
say "writes were held for $(( $(date +%s) - held_at )) s"
say "9 $OLD follows $NEW"
replica "$OLD" follow
# shellcheck disable=SC2016
on "$OLD" 'k scale "$API" --replicas=1 >/dev/null; k rollout status "$API" --timeout=180s >/dev/null'
say "10 the schedules and the role of the release agents"
replica "$NEW" schedules on
replica "$NEW" role primary; replica "$OLD" role follower
say "done: $(replica "$NEW" status)"
say "next: point the DNS records to $NEW (docs/operations/two-servers.md)"
