#!/usr/bin/env bash
# Build a private, matched pair of static sites and a loopback-only API.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# -gt 1 || ( $# -eq 1 && $1 != --build-only ) ]]; then
    echo "usage: bash scripts/preview-market.sh [--build-only]" >&2
    exit 2
fi
python3 tools/market-prep/release.py verify
if [[ ! -x landing/node_modules/.bin/tsc ]]; then
    (cd landing && npm ci)
fi
mkdir -p build
review="$(mktemp -d "$PWD/build/market-preview.XXXXXXXX")"
echo "Private review directory: $review"
(cd landing && npm run build -- --without-market --out-dir "$review/base")
(cd backend && go run ./cmd/portalgen --anp-preview \
    --search-js "$review/base/portal-search.js" \
    --out "$review/first" --price-routes "$review/prices.json")
(cd landing && MARKET_PRICE_ROUTES="$review/prices.json" npm run build -- --out-dir "$review/site" &&
    npm run check -- --dist-dir "$review/site")
(cd backend && go run ./cmd/portalgen --anp-preview \
    --search-js "$review/site/portal-search.js" \
    --market-routes "$review/site/mercado/routes.json" \
    --out "$review/portal" --price-routes "$review/final.json")
cmp "$review/prices.json" "$review/final.json"
(cd backend && go run ./cmd/portalcheck --artifact "$review/portal" --site-url http://localhost &&
    go build -o "$review/preview" ./cmd/marketpreview)
cd "$review"
echo "Start this edition again with"
printf 'cd %q && ./preview --landing site --portal portal\n' "$review"
if [[ $# -eq 0 ]]; then
    exec ./preview --landing site --portal portal
fi
