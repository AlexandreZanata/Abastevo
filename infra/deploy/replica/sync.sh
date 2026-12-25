#!/usr/bin/env bash
# Copies the files of the primary server to this one. Runs on the follower as
# root every two minutes (abastevo-sync.timer); on the primary it does nothing.
#
#   sync.sh          release state and private photos; the rest once a day
#   sync.sh --all    everything now, with the portal (before a planned change of the primary)
#
# A pointer is switched only after everything it names is here. The portal has
# about 180,000 files and reading them loads the disk of the primary, so a timer
# run only asks which release is current. A copy that is no longer current leaves
# this server, because the primary may have withdrawn it. Without a copy the
# worker of a new primary builds the portal again from the database.
# COPY_PORTAL=yes copies every new release.
# Settings: /etc/abastevo-replica.env.
set -euo pipefail
# shellcheck source=replica.env.example
. "${ABASTEVO_REPLICA_ENV:-/etc/abastevo-replica.env}"
umask 022
mode=${1:-}; [ -z "$mode" ] || [ "$mode" = --all ] || { echo "usage: sync.sh [--all]" >&2; exit 64; }
exec 9>"${SYNC_LOCK:-/run/abastevo-sync.lock}"; flock -n 9 || { echo "sync: another copy runs"; [ -z "$mode" ]; exit; }
grep -qx 'ABASTEVO_ROLE=follower' "$AGENT_ENV" || { echo "sync: this server is not the follower"; exit 0; }
mkdir -p "$SYNC_STATE" "$FILES_ROOT"
tmp=$(mktemp -d "$FILES_ROOT/.sync.XXXXXX"); sha=""; ok=false

finish() {
  rm -rf "$tmp"
  local state; state=$(mktemp "$SYNC_STATE/.state.XXXXXX")
  jq -n --arg at "$(date -u +%FT%TZ)" --argjson ok "$ok" --arg sha "$sha" '{finished_at: $at, ok: $ok, primary_sha: $sha}' > "$state"
  chmod 644 "$state"; mv "$state" "$SYNC_STATE/state.json"
}
trap finish EXIT

remote=(-o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=10 -o ServerAliveCountMax=3)
pull() { # FROM TO [rsync options]: both below the files root
  local from=$1 to=$2; shift 2
  ionice -c3 rsync -a --numeric-ids --bwlimit=30M "$@" -e "ssh -i $SYNC_KEY ${remote[*]}" "$PEER:$from" "$FILES_ROOT/$to"
}
pointer() { # the target of a link of the primary
  rm -f "$tmp/link"; mkdir -p "$tmp/link.d"
  rsync -a -e "ssh -i $SYNC_KEY ${remote[*]}" "$PEER:$1" "$tmp/link.d/" && readlink "$tmp/link.d/$(basename "$1")"
}
switch() { # LINK TARGET, in one step
  ln -s "$2" "$1.new.$$"; chown -h --reference="$(dirname "$1")" "$1.new.$$"; mv -T "$1.new.$$" "$1"
}

release_state() {
  ssh -i "$RELEASE_KEY" "${remote[@]}" "$PEER" > "$tmp/current.json" </dev/null
  sha=$(jq -er '.sha | select(test("^[0-9a-f]{40}$"))' "$tmp/current.json")
  chmod 644 "$tmp/current.json"; cp -p "$tmp/current.json" "$SYNC_STATE/.primary-current.json"
  mv "$SYNC_STATE/.primary-current.json" "$SYNC_STATE/primary-current.json"
}

# Attachments of help reports are short-lived and never copied (B-BR-HELP-10).
# "hide" leaves them out of the copy without protecting them from --delete, so
# copies that an older script left here go away.
photos() {
  mkdir -p "$FILES_ROOT/$MEDIA"
  pull "$MEDIA/" "$MEDIA/" --delete --filter='hide /*/helpdesk/' --filter='hide /*/helpdesk-q/'
}

portal() {
  local root=enterprise/portal here="$FILES_ROOT/enterprise/portal" target retained name
  target=$(pointer $root/current)
  [[ $target =~ ^releases/[0-9a-f]{64}$ ]] || { echo "sync: unexpected portal pointer" >&2; return 1; }
  [ "$(readlink "$here/current" 2>/dev/null || true)" != "$target" ] || return 0
  if [ "$mode" != --all ] && [ "${COPY_PORTAL:-no}" != yes ]; then
    # Its state leaves with it: the web server reads a state without a release as a
    # withdrawal and would answer 404 after a takeover, not "come back later" (503).
    if [ -L "$here/current" ] || [ -e "$here/state.json" ]; then
      rm -f "$here/current" "$here/retained" "$here/state.json" "$here/portal-refresh-state.json"
      rm -rf "$here/releases" "$here/retained-generations"
      echo "sync: the portal copy was no longer current and left"
    fi
    return 0
  fi
  # Portal pages name hashed files of the landing: that release must be here first.
  [ "$(jq -r .sha "${DEPLOYED_STATE:-/var/lib/abastevo-deploy/current.json}" 2>/dev/null || true)" = "$sha" ] || { echo "sync: the portal waits for release $sha"; [ "$mode" != --all ]; return; }
  local owner=${PORTAL_OWNER:-65532}
  install -d -o "$owner" -g "$owner" -m 755 "$FILES_ROOT/enterprise"; install -d -o "$owner" -g "$owner" -m 700 "$here" "$here/releases" "$here/retained-generations"
  name=${target#releases/}
  if [ ! -d "$here/releases/$name" ]; then
    pull "$root/$target/" "$root/releases/.sync-$name/"
    # The primary may have withdrawn it meanwhile: only a pointer that still names it is followed.
    [ "$(pointer $root/current)" = "$target" ] || { rm -rf "$here/releases/.sync-$name"; echo "sync: the portal changed during the copy; run again"; [ "$mode" != --all ]; return; }
    mv "$here/releases/.sync-$name" "$here/releases/$name"
  fi
  retained=$(pointer $root/retained || true)
  if [[ $retained =~ ^retained-generations/[A-Za-z0-9-]+$ ]]; then
    pull "$root/$retained/" "$root/$retained/"
    switch "$here/retained" "$retained"
  fi
  switch "$here/current" "$target"
  pull "$root/state.json" "$root/state.json"; pull "$root/portal-refresh-state.json" "$root/portal-refresh-state.json"
  # A release that the primary no longer serves was replaced or withdrawn: it leaves this server too.
  for old in "$here"/releases/* "$here"/releases/.sync-*; do
    [ -d "$old" ] && [ "$old" != "$here/$target" ] && rm -rf "$old"
  done
  for old in "$here"/retained-generations/*; do
    [ -d "$old" ] && [ "$old" != "$here/$retained" ] && rm -rf "$old"
  done
  echo "sync: portal release ${name:0:12} is here"
}

# The release before the current one: pages in caches still name its data. It is
# copied only before a change of the primary, so that a later withdrawal on the
# primary cannot be missed here.
previous_portal() {
  local name; name=$(jq -r '.previous // "" | sub("^sha256:"; "")' "$FILES_ROOT/enterprise/portal/state.json")
  [[ $name =~ ^[0-9a-f]{64}$ ]] || return 0
  pull "enterprise/portal/releases/$name/" "enterprise/portal/releases/$name/" --delete
}

daily() {
  local mark="$SYNC_STATE/daily"
  [ "$mode" = --all ] || [ -z "$(find "$mark" -mmin -1380 2>/dev/null)" ] || return 0
  local part
  # What a pointer names comes before the folder that holds the pointer.
  for part in map-dist/ enterprise/portal/map/ enterprise/portal/map-dist/ enterprise/export/ registry-sync/ opencnpj/ backups/daily/; do
    mkdir -p "$FILES_ROOT/$part"
    pull "$part" "$part" -H --exclude=/regions --exclude=/current
    pull "$part" "$part" -H --delete
  done
  # This server's own agent expires these; the copy only adds the ones of before its time.
  mkdir -p "$FILES_ROOT/web/landing/retained-assets"; pull web/landing/retained-assets/ web/landing/retained-assets/
  if [ "$mode" = --all ]; then previous_portal; fi
  touch "$mark"; echo "sync: daily files are here"
}

release_state
photos
portal
daily
ok=true
