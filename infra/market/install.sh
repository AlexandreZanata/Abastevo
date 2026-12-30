#!/usr/bin/env bash
# Run from an authenticated, privately extracted package on the primary VPS.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 022
usage() {
  echo 'usage: install.sh --primary [--enable | --root ABSOLUTE_TEST_PREFIX]' >&2
  exit 2
}
primary=no
enable=no
prefix=
while (( $# )); do
  case $1 in
    --primary) primary=yes ;;
    --enable) enable=yes ;;
    --root) prefix=$(realpath -e "${2:?missing test prefix}"); shift; [[ $prefix = /* && $prefix != / ]] || usage ;;
    *) usage ;;
  esac
  shift
done
[[ $primary == yes ]] || usage
if [[ -n $prefix ]]; then
  [[ $enable == no ]] || usage
else
  [[ $EUID == 0 ]] || usage
fi
cd "$(dirname "$0")"
sha256sum --strict --check --status SHA256SUMS
[[ -z $(find . ! -type f ! -type d -print -quit) ]]
python3 -EsB tools/market-prep/release.py --dest data verify
python3 -EsB tools/market-prep/update.py --help >/dev/null
# Probe the executable on this host without processing any row.
if diagnostic=$(bin/prepare_market 2>&1); then exit 1; fi
python3 -I -c 'import json,sys; sys.exit(json.load(sys.stdin) != {"error":"invalid_input","month":"","kind":"inputs"})' <<< "$diagnostic"
systemd-analyze verify ./abastevo-market-refresh.{service,timer}
root=$prefix/opt/abastevo-market
units=$prefix/etc/systemd/system
install -d -m755 "$root/releases" "$units"
exec 9>"$root/install.lock"
flock -n 9
revision=$(sha256sum SHA256SUMS | cut -d' ' -f1)
target=$root/releases/$revision
work=$(mktemp -d "$root/.install.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
if [[ ! -d $target ]]; then
  install -d -m755 "$work/release"
  while read -r _ file; do
    mode=644
    case $file in
      ./install.sh|./bin/prepare_market) mode=755 ;;
    esac
    [[ $file == ./* && $file != *..* ]]
    install -Dm"$mode" "$file" "$work/release/$file"
  done < SHA256SUMS
  install -m644 SHA256SUMS "$work/release/"
  (cd "$work/release" && sha256sum --strict --check --status SHA256SUMS)
  mv -T "$work/release" "$target"
fi
cmp SHA256SUMS "$target/SHA256SUMS"
(cd "$target" && sha256sum --strict --check --status SHA256SUMS)
for unit in abastevo-market-refresh.{service,timer}; do
  install -m644 "$target/$unit" "$units/.$unit.new"
  mv -Tf "$units/.$unit.new" "$units/$unit"
done
ln -s "releases/$revision" "$work/current"
mv -Tf "$work/current" "$root/current"
if [[ -z $prefix ]]; then
  systemctl daemon-reload
  if [[ $enable == yes ]]; then
    systemctl enable --now abastevo-market-refresh.timer
  fi
fi
printf 'market_package=%s\n' "$revision"
