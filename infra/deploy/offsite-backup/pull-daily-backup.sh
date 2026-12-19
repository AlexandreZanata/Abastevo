#!/usr/bin/env bash
# Pull the newest verified daily backup of the staging VPS to this machine.
#
# Runs on an operator machine (abastevo-pull-backup.timer, user systemd). It
# copies the newest daily-<ts> directory that has SHA256SUMS over SSH, checks
# every hash locally before the copy counts, touches a marker on the VPS so
# the host check can page when off-host copies stop, then prunes old local
# copies with the VPS policy (7 daily, 4 Sundays, 35 days). A failure deletes
# nothing and leaves the marker untouched.
set -euo pipefail
umask 077

host="${ABASTEVO_BACKUP_HOST:-tupibg-vps}"
remote="${ABASTEVO_BACKUP_REMOTE:-/opt/abastevo-temp/backups/daily}"
local_dir="${ABASTEVO_BACKUP_LOCAL:?set ABASTEVO_BACKUP_LOCAL to the local copy directory}"
keep_daily="${ABASTEVO_BACKUP_KEEP_DAILY:-7}"
keep_weekly="${ABASTEVO_BACKUP_KEEP_WEEKLY:-4}"
name_re='^daily-[0-9]{8}T[0-9]{6}Z$'

[[ "$remote" =~ ^/[A-Za-z0-9._/-]+$ ]] || { echo "pull-daily-backup: unsafe remote path" >&2; exit 2; }
mkdir -p "$local_dir"
chmod 700 "$local_dir"

remote_run() {
    ssh -o BatchMode=yes -o ConnectTimeout=20 "$host" "$1"
}

newest="$(remote_run "cd $remote && for d in daily-*; do [ -f \"\$d/SHA256SUMS\" ] && printf '%s\n' \"\$d\"; done | sort | tail -n 1")"
if [[ ! "$newest" =~ $name_re ]]; then
    echo "pull-daily-backup: no verified daily copy on $host" >&2
    exit 1
fi

if [[ -d "$local_dir/$newest" ]]; then
    echo "pull-daily-backup: $newest already here"
else
    work="$local_dir/.partial-$newest"
    rm -rf -- "$work"
    mkdir "$work"
    remote_run "tar -C $remote -cf - $newest" | tar -C "$work" -xf -
    [[ -d "$work/$newest" ]] || { echo "pull-daily-backup: transfer produced no $newest" >&2; exit 1; }
    (cd "$work/$newest" && sha256sum --check --quiet SHA256SUMS)
    mv "$work/$newest" "$local_dir/$newest"
    rmdir "$work"
    echo "pull-daily-backup: copied and verified $newest"
fi

remote_run "touch $remote/.offsite-pulled"

now="$(date -u +%s)"
daily=0
weekly=0
while IFS= read -r name; do
    [[ "$name" =~ $name_re ]] || continue
    day="${name:6:8}"
    if (( (now - $(date -u -d "$day" +%s)) / 86400 <= 35 )); then
        if (( daily < keep_daily )); then daily=$((daily + 1)); continue; fi
        if [[ "$(date -u -d "$day" +%u)" == 7 ]] && (( weekly < keep_weekly )); then weekly=$((weekly + 1)); continue; fi
    fi
    rm -rf -- "${local_dir:?}/$name"
    echo "pull-daily-backup: pruned $name"
done < <(find "$local_dir" -mindepth 1 -maxdepth 1 -type d -name 'daily-*' -printf '%f\n' | sort -r)
