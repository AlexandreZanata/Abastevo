#!/usr/bin/env bash
# Build a reproducible, minimal Linux bundle. Never include the checkout or cache.
set -euo pipefail
umask 077
export LC_ALL=C
repo=$(cd "$(dirname "$0")/../.." && pwd)
current=$repo/backend/internal/modules/market/snapshot/data
binary=
output=
usage() {
  echo 'usage: package.sh --binary PATH --output BUNDLE.tar.gz [--current DATA_DIR]' >&2
  exit 2
}
while (( $# )); do
  [[ $# -ge 2 ]] || usage
  case $1 in
    --binary) binary=$2 ;;
    --output) output=$2 ;;
    --current) current=$2 ;;
    *) usage ;;
  esac
  shift 2
done
[[ -x $binary && -f $binary && -n $output && ! -e $output && ! -L $output ]] || usage
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
tree=$stage/package
for file in LICENSE LICENSES/MIT-original.txt \
  tools/market-prep/{update,sources,fleet,models,geography,release}.py \
  tools/market-prep/reference.json \
  backend/internal/platform/municipalities/ibge-municipalities.json; do
  install -Dm644 "$repo/$file" "$tree/$file"
done
for file in README.md abastevo-market-refresh.{service,timer}; do
  install -Dm644 "$repo/infra/market/$file" "$tree/$file"
done
install -Dm755 "$repo/infra/market/install.sh" "$tree/install.sh"
install -Dm755 "$binary" "$tree/bin/prepare_market"
install -Dm644 "$current/manifest.json" "$tree/data/manifest.json"
sha=$(python3 -I -c 'import json, sys; print(json.load(open(sys.argv[1]))["sha256"])' "$tree/data/manifest.json")
[[ $sha =~ ^[a-f0-9]{64}$ ]]
install -Dm644 "$current/$sha.json.gz" "$tree/data/$sha.json.gz"
(
  cd "$tree"
  python3 -EsB tools/market-prep/release.py --dest data verify
  python3 -EsB tools/market-prep/update.py --help >/dev/null
  find . -type f -print0 | sort -z | xargs -0 sha256sum > "$stage/checksums"
  install -m644 "$stage/checksums" SHA256SUMS
  tar --sort=name --owner=0 --group=0 --numeric-owner --mtime=@0 \
    --mode='u+rwX,go+rX,go-w' -cf - . | gzip -n > "$stage/market.tar.gz"
)
install -m600 "$stage/market.tar.gz" "$output"
sha256sum "$output"
