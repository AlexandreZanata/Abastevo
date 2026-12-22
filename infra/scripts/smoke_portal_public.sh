#!/usr/bin/env bash
# ESP-18 post-publication public smoke (read-only). It requires an approved
# public HTTPS origin and the exact expected portal content hash. It is never
# run automatically and performs no mutation, DNS/CDN change or publication.
#
# --mode full|official-only selects the required page set (defaults differ per
# mode; --pages overrides). --topology dedicated|shared is required: a
# dedicated static host must serve no API/health paths, while a shared host
# must preserve the existing API health endpoint. There is no generic mode.
#
# --manifest is the portal-manifest.json of the published release, copied from
# the server. It lists every file (tens of megabytes), so the shared host does
# not publish it. The first page must be the one this manifest lists: the hash
# alone would only describe the operator's own copy.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"
PREFLIGHT="$ROOT/infra/scripts/load/publication_preflight.py"

log() { echo "public-smoke: $*" >&2; }
refuse() { echo "REFUSED: $*" >&2; exit 2; }
fail() { echo "FAIL: $*" >&2; exit 1; }

if [[ "${1:-}" == "--self-test" ]]; then
    python3 "$PREFLIGHT" --check-origin https://portal.abastevo.com.br >/dev/null || fail "public origin rejected"
    for origin in http://portal.abastevo.com.br https://localhost https://portal.example https://10.0.0.1; do
        if python3 "$PREFLIGHT" --check-origin "$origin" >/dev/null 2>&1; then
            fail "unsafe origin accepted: $origin"
        fi
    done
    if bash "$0" --mode bogus --topology shared --origin https://portal.abastevo.com.br --expected-sha sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >/dev/null 2>&1; then
        fail "unknown mode accepted"
    fi
    if bash "$0" --mode full --topology bogus --origin https://portal.abastevo.com.br --expected-sha sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >/dev/null 2>&1; then
        fail "unknown topology accepted"
    fi
    if bash "$0" --mode full --origin https://portal.abastevo.com.br --expected-sha sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >/dev/null 2>&1; then
        fail "missing topology accepted"
    fi
    if ! (bash "$0" --mode full --topology shared --origin https://portal.abastevo.com.br --expected-sha sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 2>&1 || true) | grep -q 'needs --manifest'; then
        fail "shared topology without a release manifest accepted"
    fi
    echo "public smoke self-test ok"
    exit 0
fi

ORIGIN=""; EXPECTED=""; PAGES=""; MODE="full"; TOPOLOGY=""; OUT=""; MANIFEST=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        --origin) ORIGIN="${2:-}"; shift 2 ;;
        --expected-sha) EXPECTED="${2:-}"; shift 2 ;;
        --pages) PAGES="${2:-}"; shift 2 ;;
        --mode) MODE="${2:-}"; shift 2 ;;
        --topology) TOPOLOGY="${2:-}"; shift 2 ;;
        --out) OUT="${2:-}"; shift 2 ;;
        --manifest) MANIFEST="${2:-}"; shift 2 ;;
        *) refuse "unknown flag $1" ;;
    esac
done
[[ -n "$ORIGIN" && -n "$EXPECTED" ]] || refuse "--origin and --expected-sha are required"
[[ "$MODE" == "full" || "$MODE" == "official-only" ]] || refuse "--mode must be full or official-only"
[[ "$TOPOLOGY" == "dedicated" || "$TOPOLOGY" == "shared" ]] || refuse "--topology must be dedicated or shared"
[[ "$TOPOLOGY" == "dedicated" || -n "$MANIFEST" ]] || refuse "the shared topology needs --manifest"
[[ -z "$MANIFEST" || -f "$MANIFEST" ]] || refuse "release manifest not found"
if [[ -z "$PAGES" ]]; then
    if [[ "$MODE" == "official-only" ]]; then
        PAGES="/fiscalizacao/,/metodologia/"
    else
        PAGES="/consultar/,/fiscalizacao/,/metodologia/,/dados/"
    fi
fi
python3 "$PREFLIGHT" --check-origin "$ORIGIN" >/dev/null || refuse "origin is not an approved public HTTPS origin"
[[ "$EXPECTED" =~ ^sha256:[0-9a-f]{64}$ ]] || refuse "expected hash must be sha256:<64 hex>"
command -v curl >/dev/null || refuse "curl required"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
if [[ -n "$OUT" ]]; then
    mkdir -p "$(dirname "$OUT")"
fi
log "smoke target $ORIGIN expected=$EXPECTED mode=$MODE topology=$TOPOLOGY"

if [[ -n "$MANIFEST" ]]; then
    cp "$MANIFEST" "$TMP/portal-manifest.json"
else
    curl -fsS --max-time 15 "$ORIGIN/portal-manifest.json" -o "$TMP/portal-manifest.json" || fail "portal manifest unavailable"
fi
CONTENT="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("content_sha256",""))' "$TMP/portal-manifest.json")"
[[ "$CONTENT" == "$EXPECTED" ]] || fail "portal manifest content hash $CONTENT != $EXPECTED"
OFFICIAL_ONLY="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("official_only",False))' "$TMP/portal-manifest.json")"
if [[ "$MODE" == "official-only" && "$OFFICIAL_ONLY" != "True" ]]; then
    fail "official-only smoke against a full portal manifest"
fi
if [[ "$MODE" == "full" && "$OFFICIAL_ONLY" == "True" ]]; then
    fail "full smoke against an official-only portal manifest"
fi

IFS=',' read -r -a page_list <<<"$PAGES"
[[ "${#page_list[@]}" -gt 0 ]] || fail "no pages configured"
FIRST_PAGE="$(echo "${page_list[0]}" | xargs)"
[[ -n "$FIRST_PAGE" ]] || fail "empty first page"
curl -fsS --max-time 15 -D "$TMP/first.headers" -o "$TMP/first.html" -H 'Accept-Encoding: gzip' "$ORIGIN$FIRST_PAGE" || fail "first page unavailable"
grep -qi '^strict-transport-security:' "$TMP/first.headers" || fail "HSTS missing"
grep -qi '^x-content-type-options: nosniff' "$TMP/first.headers" || fail "nosniff missing"
grep -qi '^cache-control: public, max-age=0, must-revalidate' "$TMP/first.headers" || fail "document revalidation missing"
grep -qi '^content-encoding: gzip' "$TMP/first.headers" || fail "HTML gzip missing"
curl -fsS --max-time 15 -o "$TMP/first.body" "$ORIGIN$FIRST_PAGE?smoke=$(date +%s)" || fail "first page unavailable"
python3 "$PREFLIGHT" --check-page "$TMP/portal-manifest.json" "$FIRST_PAGE" "$TMP/first.body" \
    || fail "$FIRST_PAGE is not the page of the expected release"
if grep -qi '^x-robots-tag:.*noindex' "$TMP/first.headers"; then
    fail "public page still sends X-Robots-Tag noindex"
fi

curl -fsS --max-time 15 "$ORIGIN/robots.txt" -o "$TMP/robots.txt" || fail "robots.txt unavailable"
grep -q 'Allow: /' "$TMP/robots.txt" || fail "robots.txt does not allow indexing"
grep -q "Sitemap: $ORIGIN/sitemap.xml" "$TMP/robots.txt" || fail "robots.txt sitemap mismatch"
curl -fsS --max-time 15 "$ORIGIN/sitemap.xml" -o "$TMP/sitemap.xml" || fail "sitemap unavailable"
python3 "$PREFLIGHT" --check-sitemap-origin "$ORIGIN" "$TMP/sitemap.xml" >/dev/null || fail "sitemap origin mismatch"

for page in "${page_list[@]}"; do
    page="$(echo "$page" | xargs)"
    [[ -n "$page" ]] || continue
    code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN$page")"
    [[ "$code" == "200" ]] || fail "page $page returned $code"
done
[[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/nao-existe/")" == "404" ]] || fail "custom 404 missing"
if [[ "$MODE" == "official-only" ]]; then
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/consultar/")" == "404" ]] || fail "price route served in official-only slice"
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/precos/")" == "404" ]] || fail "price route served in official-only slice"
fi
if [[ "$TOPOLOGY" == "dedicated" ]]; then
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/v1/health/live")" == "404" ]] || fail "API path served on dedicated static host"
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/health/live")" == "404" ]] || fail "health path served on dedicated static host"
else
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/health/live")" == "200" ]] || fail "shared host lost the existing API health endpoint"
    [[ "$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$ORIGIN/portal-manifest.json")" == "404" ]] || fail "portal manifest is public"
fi

cat > "$TMP/summary.txt" <<SUMMARY
public smoke PASS
origin=$ORIGIN
content=$EXPECTED
mode=$MODE
topology=$TOPOLOGY
pages=${PAGES}
indexable=true
SUMMARY
cat "$TMP/summary.txt"
if [[ -n "$OUT" ]]; then
    cp "$TMP/summary.txt" "$OUT"
fi
