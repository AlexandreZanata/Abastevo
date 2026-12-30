#!/usr/bin/env bash
# Exercise installation in a temporary prefix, without root, network or systemd mutations.
set -euo pipefail
cd "$(dirname "$0")/../.."
bin=${1:?provide the release prepare_market binary}
sandbox=$(mktemp -d)
trap 'rm -rf -- "$sandbox"' EXIT
artifact=$sandbox/market.tar.gz
prefix=$sandbox/root
mkdir -p "$prefix" "$sandbox/extract"
infra/market/package.sh --binary "$bin" --output "$artifact"
tar -xzf "$artifact" -C "$sandbox/extract"
cd "$sandbox/extract"
[[ $(find . -type f | wc -l) -eq 18 ]]
[[ -z $(find . -type l -print) ]]
sha256sum --strict --check --status SHA256SUMS
systemd-analyze verify ./abastevo-market-refresh.{timer,service}
if ./install.sh --root "$prefix"; then exit 1; fi
if ./install.sh --primary --root "$prefix" --enable; then exit 1; fi
[[ ! -e $prefix/opt ]]
./install.sh --primary --root "$prefix"
release=$prefix/opt/abastevo-market/current
dir=$(readlink -f "$release")
[[ -d $dir && -x $release/bin/prepare_market ]]
cmp "$release/bin/prepare_market" bin/prepare_market
cmp "$prefix/etc/systemd/system/abastevo-market-refresh.service" abastevo-market-refresh.service
cmp "$prefix/etc/systemd/system/abastevo-market-refresh.timer" abastevo-market-refresh.timer
mkdir -p "$prefix/var/lib/abastevo-market/cache"
touch "$prefix/var/lib/abastevo-market/cache/untouched"
./install.sh --primary --root "$prefix"
[[ $dir == "$(readlink -f "$release")" && -e $prefix/var/lib/abastevo-market/cache/untouched ]]
[[ $(find "$prefix/opt/abastevo-market/releases" -mindepth 1 -maxdepth 1 -type d | wc -l) -eq 1 ]]
echo bad >> tools/market-prep/update.py
if ./install.sh --primary --root "$prefix"; then exit 1; fi
[[ $dir == "$(readlink -f "$release")" ]]
(cd "$release" && sha256sum --strict --check --status SHA256SUMS)
echo 'Mercado installation checks passed'
