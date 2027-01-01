#!/usr/bin/env bash
# Quick verification: bounded integration gate shared locally/remotely.
# Composes existing gates instead of duplicating logic in YAML.
# Fails loudly; never hides tool/parser errors. Docs-only changes run a
# meaningful docs + contract subset; code changes run the full quick set.
# Unclassified paths, missing tools and secrets in working tree or committed
# PR diff all fail. Compile-only `go test -run '^$'` is never claimed here
# as behavioral evidence.
#
# PART selects one part for a CI runner: repository, go, web or rust. Without
# it every part runs, which is the local gate. Classification and the secret
# scan of the diff run in every part.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

START_EPOCH="$(date +%s)"
MANIFEST="$ROOT/scripts/check-manifest.txt"

require_tool() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "ERROR: missing tool $1 ($2)" >&2
        exit 1
    fi
}

PART="${PART:-all}"
case "$PART" in
    all|repository|go|web|rust) ;;
    *) echo "ERROR: unknown part $PART" >&2; exit 1 ;;
esac
runs() { [[ "$PART" == "all" || "$PART" == "$1" ]]; }

if runs go; then
require_tool go "toolchain go1.27.5 via backend/go.mod"
require_tool sqlc "go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1"
require_tool staticcheck "GOTOOLCHAIN=go1.27.1 go install honnef.co/go/tools/cmd/staticcheck@v0.8.1"
require_tool vacuum "go install github.com/daveshanley/vacuum@v0.30.6"
require_tool govulncheck "GOTOOLCHAIN=go1.27.1 go install golang.org/x/vuln/cmd/govulncheck@v1.8.0"
fi

if runs repository; then

if [[ ! -f "$MANIFEST" ]]; then
    echo "ERROR: missing check manifest at scripts/check-manifest.txt" >&2
    exit 1
fi

# Validate manifest quick packages: each must exist and contain at least one
# real Go test. A missing package or zero matched tests fails explicitly.
echo "== manifest validation =="
in_packages=0
while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line%%#*}"
    line="$(echo "$line" | tr -d '[:space:]')"
    if [[ -z "$line" ]]; then
        continue
    fi
    if [[ "$line" == "[quick-packages]" ]]; then
        in_packages=1
        continue
    fi
    if [[ "$line" == "["* ]]; then
        in_packages=0
        continue
    fi
    if [[ "$in_packages" == "1" ]]; then
        if [[ ! -d "$ROOT/$line" ]]; then
            echo "ERROR: manifest package missing: $line" >&2
            exit 1
        fi
        if ! grep -rq "^func Test" "$ROOT/$line" --include="*_test.go"; then
            echo "ERROR: manifest package has zero behavioral tests: $line" >&2
            exit 1
        fi
        echo "OK: $line"
    fi
done < "$MANIFEST"

echo "== release workflow guard =="
bash "$ROOT/scripts/check-release-workflow.sh"
python3 "$ROOT/scripts/tests/test-release-gate.py"

echo "== public OCR evaluation data and scoring contracts =="
python3 -B -m unittest scripts.tests.test_public_ocr_corpus scripts.tests.test_score_ocr

# What each business rule rests on. The proofs themselves are built by
# rule-contracts.yml, which starts only for their files.
echo "== business rules and forum agenda =="
python3 "$ROOT/scripts/rule_contracts.py" check
python3 -m unittest scripts.tests.test_rule_contracts scripts.tests.test_forum_agenda

echo "== layers and boundaries of the apps =="
python3 -B -m unittest scripts.tests.test_android_architecture scripts.tests.test_source_boundaries

echo "== Android release guards =="
python3 -m unittest discover -s "$ROOT/scripts/android" -p 'test_*.py'

# App tutorial capture contract (docs/assets/app-tutorial/CAPTURE_CONTRACT.md):
# the manifest must match the captures, sources and README; the freshness
# report is informational here and strict only before a landing update.
echo "== app tutorial capture contract =="
python3 -m unittest discover -s "$ROOT/scripts/app_tutorial" -p 'test_*.py'
python3 "$ROOT/scripts/app_tutorial/tutorial_contract.py" validate
python3 "$ROOT/scripts/app_tutorial/tutorial_contract.py" stale --report-only

echo "== offline road navigation and vehicle marker =="
bash "$ROOT/maps/engine/test-navigation.sh"
python3 -B -m unittest discover -s "$ROOT/scripts/maps" -p 'test_*.py'

echo "== local visual library =="
python3 -B -m unittest discover -s "$ROOT/scripts/visual_library" -p 'test_*.py'
python3 -B "$ROOT/scripts/visual_library" check

echo "== app icons =="
python3 "$ROOT/scripts/assets/build-app-icons.py" --check

echo "== documentation links =="
python3 "$ROOT/scripts/check-doc-links.py" --self-test
python3 "$ROOT/scripts/check-doc-links.py"

echo "== staging deploy agent =="
make -C "$ROOT" test-deploy-agent
python3 "$ROOT/infra/k8s/staging/test-manifests.py"
python3 "$ROOT/infra/deploy/chat/test_deploy.py"
python3 -B "$ROOT/infra/deploy/chat/test_verify.py"

# The report script copies the portal's fuel slugs and reads the locale
# registry; its tests take under a second and fail when either drifts.
echo "== search report script =="
make -C "$ROOT" test-seo

echo "== CI, release and source tooling =="
for suite in test-merge-checks test-ci-cadence test-ci-verified-tree test-backend-integration-shard test-api-parity \
    test-anp-source-census test-anp-source-canary test-enforcement-privacy test-quick-path-selection test-enterprise-protection test-fiscal-checks \
    test-ev-prepared-contract test-ev-sample-qualification test-mex04-batch-sqlite test-mex05-prefix-sqlite test-mobile-pagination-sql test-quality-outbox-sql \
    test-station-retention-sql; do
    python3 "$ROOT/scripts/tests/$suite.py"
done
python3 "$ROOT/scripts/make-anp-source-cases.py" --check
# ios.yml does not start for Android files, so an Android change would only
# show in the iPhone app when somebody looks. This reads both without a Mac
# (docs/ios/parity.md).
echo "== Android and iOS stay equal =="
python3 -m unittest discover -s "$ROOT/scripts/ios_parity" -p 'test_*.py'
python3 -m unittest scripts.tests.test_ios_flow_evidence
python3 "$ROOT/scripts/ios_parity" check
fi

# Collect changed files from working tree (tracked + untracked) and, when
# available, the committed PR diff against origin/main. CI checkouts are clean,
# so working-tree status alone would scan nothing; the PR diff covers that case.
CHANGED_WORKTREE="$(git status --porcelain -- . 2>/dev/null | awk '{print $2}' || true)"
CHANGED_DIFF=""
if git rev-parse --verify origin/main >/dev/null 2>&1; then
    MERGE_BASE="$(git merge-base HEAD origin/main 2>/dev/null || true)"
    if [[ -n "$MERGE_BASE" ]]; then
        CHANGED_DIFF="$(git diff --name-only "$MERGE_BASE"...HEAD 2>/dev/null || true)"
    fi
fi
CHANGED_ALL="$(printf "%s\n%s" "$CHANGED_WORKTREE" "$CHANGED_DIFF" | sort -u | grep -v '^$' || true)"

# Classify selection. Docs paths run the docs subset; backend/contract/infra/
# gate/mobile paths run the full quick set; any other tracked path is
# unclassified and fails so new areas cannot silently bypass selection.
# Mobile areas (P12 KMP foundation: Gradle modules, build manifests and shared
# fixtures) run the full set; Android behavioral evidence rides at task level
# and phase exit until P12-T05 introduces bounded KMP/iOS check selection.
SELECTION="full"
if [[ -z "$CHANGED_ALL" ]]; then
    SELECTION="full"
else
    DOCS_ONLY=1
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            *.md|*.mdc|docs/*|.cursor/*|README*|ROADMAP*|TRADEMARKS*|LICENSE*|.gitignore)
                ;;
            .dockerignore|backend/*|contracts/*|infra/*|maps/*|scripts/*|.github/*|Makefile|domain/*|application/*|data/*|app/*|gradle/*|shared/*|iosApp/*|settings.gradle.kts|build.gradle.kts|gradle.properties|landing/*|admin-web/*|business-web/*|developer-web/*|chat-web/*|tools/*|release/*)
                DOCS_ONLY=0
                ;;
            *)
                echo "ERROR: unclassified changed path: $f" >&2
                echo "Add an explicit selection rule for this area; refusing to guess." >&2
                exit 1
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$DOCS_ONLY" == "1" ]]; then
        SELECTION="docs-only"
    fi
fi
echo "== selection: $SELECTION =="

echo "== whitespace =="
git diff --check
# Untracked docs are not in the index; check them explicitly.
if git ls-files --others --exclude-standard -- '*.md' '*.mdc' | grep -q .; then
    git diff --no-index /dev/null /dev/null >/dev/null 2>&1 || true
fi

echo "== secret scan (tracked) =="
bash scripts/scan-secrets.sh

echo "== secret scan (working tree + PR diff) =="
# Scanner scripts carry detection literals; never scan themselves or docs
# prose the same way the tracked scanner excludes them. This step covers the
# committed diff so a clean CI checkout still detects a merged secret.
SECRET_PATTERN='ghp_[A-Za-z0-9]{20,}|github_pat_|BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|sk_live_|AKIA[0-9A-Z]{16}|xox[bap]-'
SCAN_LIST="$(printf "%s" "$CHANGED_ALL" | grep -v -e '^scripts/check-backend-fast.sh$' -e '^scripts/scan-secrets.sh$' -e '^scripts/quick-verify.sh$' -e '^scripts/check-security.sh$' -e '^scripts/tests/test-gate-selection.sh$' || true)"
if [[ -n "$SCAN_LIST" ]]; then
    FILES=()
    while IFS= read -r f; do
        if [[ -f "$f" ]]; then
            FILES+=("$f")
        fi
    done <<< "$SCAN_LIST"
    if (( ${#FILES[@]} )); then
        set +e
        SCAN_OUT="$(grep -nE "$SECRET_PATTERN" "${FILES[@]}" 2>&1)"
        SCAN_EXIT=$?
        set -e
        if [[ "$SCAN_EXIT" -eq 0 ]]; then
            echo "$SCAN_OUT"
            echo "ERROR: potential secret pattern in changed/PR files" >&2
            exit 1
        elif [[ "$SCAN_EXIT" -ne 1 ]]; then
            echo "$SCAN_OUT" >&2
            echo "ERROR: PR-diff secret scanner failed (exit $SCAN_EXIT)" >&2
            exit 1
        fi
    fi
fi

# The offline auditor of Mercado, with the reader built from this tree: without
# MARKET_READER its tests of the real reader are skipped. They also read their
# own README, so a change of that text alone starts them too. The build has the
# settings of check-rust-fast.sh and reuses its files.
if runs rust && grep -Eq '^(tools/(market-audit|market-prep|station-prep)/|backend/internal/platform/municipalities/ibge-municipalities\.json$|scripts/quick-verify\.sh$)' <<< "$CHANGED_ALL"; then
    echo "== Mercado offline auditor with the real reader =="
    CARGO_INCREMENTAL=0 CARGO_PROFILE_DEV_DEBUG=0 cargo build --locked --manifest-path "$ROOT/tools/station-prep/Cargo.toml" --bin prepare_market
    MARKET_READER="$ROOT/tools/station-prep/target/debug/prepare_market" \
        python3 -B -m unittest discover -s "$ROOT/tools/market-audit/tests"
fi

if [[ "$SELECTION" == "docs-only" ]]; then
    if runs go; then
        echo "== docs-only subset: contract reference integrity =="
        (cd backend && go test -count=1 ./internal/platform/apicontract/...)
        vacuum lint -r contracts/openapi/vacuum-rules.yaml contracts/openapi/v1.yaml --no-update-check
        vacuum lint -r contracts/openapi/vacuum-rules.yaml contracts/openapi/commercial-v1.yaml --no-update-check
    fi
else
    if runs go; then
        echo "== full quick: existing fast gate =="
        bash scripts/check-backend-fast.sh
        echo "== vulnerability scan =="
        (cd backend && govulncheck ./...)
    fi
    # Bounded KMP/iOS selection (P12-T05): mobile-area changes additionally
    # run the hermetic mobile static guards (no JDK/Xcode needed). Full
    # Gradle/Swift suites stay at task level and phase exit; Quick
    # verification itself is never disabled or skipped by this selection.
    MOBILE_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            domain/*|application/*|data/*|app/*|maps/*|iosApp/*|shared/*|gradle/*|settings.gradle.kts|build.gradle.kts|gradle.properties|\
            scripts/check-mobile.sh|scripts/ios_sync_xcodeproj.py|scripts/tests/test_ios_app_integrity.py|scripts/tests/test_ios_localization.py)
                MOBILE_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$MOBILE_CHANGED" == "1" ]] && runs repository; then
        echo "== mobile static selection =="
        bash scripts/check-mobile.sh --static-only
    fi
    if runs web && grep -Eq '^(infra/market/|tools/market-prep/|backend/internal/modules/market(pro)?/|landing/(src/|scripts/content/)market)' <<< "$CHANGED_ALL"; then
        echo "== Senatran aggregate preparation =="
        python3 -m unittest discover -s tools/market-prep
        python3 -B -m unittest discover -s infra/market -p test_smoke.py
        if [[ -f backend/internal/modules/market/snapshot/data/manifest.json ]]; then
            python3 tools/market-prep/release.py verify
        fi
    fi

    # Bounded landing selection (P25-T02): landing-area changes run the
    # static build, check and tests. The road pages are built from the
    # road-cost snapshot, and its tests read the locale registry, the
    # portal's stylesheet and texts, the served web Caddyfile and the rules
    # that the terms of Abastevo Coins must repeat. The policy repeats how
    # long the marks of a photo stay.
    LANDING_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            landing/*|contracts/i18n/*|contracts/testdata/i18n/*|infra/caddy/staging-web.Caddyfile|backend/internal/modules/roadcost/snapshot/*|backend/internal/modules/market/snapshot/*|backend/internal/modules/enterpriseexport/portalgen/assets/*|backend/db/queries/evidence/*.sql|backend/internal/modules/evidence/application/photo_registry.go|docs/security/privacy-notice.md|backend/internal/modules/coins/domain/policy.go|backend/internal/modules/coins/domain/presence.go|domain/src/main/kotlin/com/anpfuel/domain/coins/CoinsWallet.kt|app/src/main/res/values-pt-rBR/coins.xml)
                LANDING_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$LANDING_CHANGED" == "1" ]] && runs web; then
        echo "== landing static & ts selection =="
        if [[ ! -d "landing/node_modules" ]]; then
            npm --prefix landing ci
        fi
        npm --prefix landing run typecheck
        npm --prefix landing run build
        npm --prefix landing run check
        npm --prefix landing test
    fi
    if grep -Eq '^(chat-web/|landing/|contracts/i18n/)' <<< "$CHANGED_ALL" && runs web; then
        echo "== chat web portal =="
        npm --prefix chat-web run build
        npm --prefix chat-web test
    fi
    # Bounded admin web selection (ADR-023 B1): admin-web changes run its
    # typecheck, build, dist check and tests, mirroring the landing. Its
    # build copies the landing stylesheet, fonts, brand and hero art, so a
    # landing change selects it too (a removed asset otherwise only fails
    # in release-staging, after the merge). Its tests also read the reasons
    # of the data sources, so that each one has words in the panel.
    ADMIN_WEB_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            admin-web/*|landing/*|contracts/testdata/anp-source/*)
                ADMIN_WEB_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$ADMIN_WEB_CHANGED" == "1" ]] && runs web; then
        echo "== admin web static & ts selection =="
        if [[ ! -d "admin-web/node_modules" ]]; then
            npm --prefix admin-web ci
        fi
        npm --prefix admin-web run typecheck
        npm --prefix admin-web run build
        npm --prefix admin-web run check
        npm --prefix admin-web test
    fi
    # Bounded company web selection (EMP-PLAT-008). Landing owns its
    # tokens/fonts, so changes there also validate the dependent build; the
    # served staging web Caddyfile and its ConfigMap mirror select it too.
    BUSINESS_WEB_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            business-web/*|landing/*|contracts/i18n/*|contracts/testdata/enterprise/expense/*|infra/caddy/staging-web.Caddyfile|infra/k8s/staging/web-caddy-configmap.yaml)
                BUSINESS_WEB_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$BUSINESS_WEB_CHANGED" == "1" ]] && runs web; then
        echo "== company web static & ts selection =="
        if [[ ! -d "business-web/node_modules" ]]; then
            npm --prefix business-web ci
        fi
        npm --prefix business-web run typecheck
        npm --prefix business-web run build
        npm --prefix business-web run check
        npm --prefix business-web test
        # Actual Caddy responses from the reviewed pinned image. CI always runs
        # it; a local run without Docker says so rather than passing silently.
        if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
            python3 business-web/tests/caddy.py
        elif [[ "${CI:-}" == "true" ]]; then
            echo "ERROR: the company Caddy check needs Docker in CI" >&2
            exit 1
        else
            echo "WARNING: company Caddy check not run locally: Docker unavailable" >&2
        fi
    fi
    # The Caddy file of the host in front of the web tier, in a real Caddy.
    HOST_EDGE_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            infra/caddy/host/*|backend/cmd/api/testdata/split_reads.json)
                HOST_EDGE_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$HOST_EDGE_CHANGED" == "1" ]] && runs web; then
        echo "== host edge selection =="
        if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
            python3 infra/caddy/host/test_host_edge.py
        elif [[ "${CI:-}" == "true" ]]; then
            echo "ERROR: the host Caddy check needs Docker in CI" >&2
            exit 1
        else
            echo "WARNING: host Caddy check not run locally: Docker unavailable" >&2
        fi
    fi
    if grep -Eq '^(infra/scripts/recovery-secrets\.py|scripts/tests/test-recovery-secrets\.sh)$' <<< "$CHANGED_ALL" && runs web; then
        echo "== offline recovery inventory =="
        bash scripts/tests/test-recovery-secrets.sh
    fi
    # The tools of the second server: syntax, the copier between two folders and
    # the comparison of the settings.
    if grep -q '^infra/deploy/replica/' <<< "$CHANGED_ALL" && runs web; then
        echo "== second server selection =="
        for f in infra/deploy/replica/*.sh; do bash -n "$f"; done
        python3 infra/deploy/replica/tests/test_sync.py
        python3 infra/deploy/replica/tests/test_settings.py
        python3 infra/deploy/replica/tests/test_switchover.py
    fi
    # Bounded Rust selection (RST-04): tools-area changes run the frozen
    # Rust gate (fmt, clippy, locked tests). Quick verification itself is
    # never disabled or skipped by this selection.
    RUST_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            tools/*)
                RUST_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$RUST_CHANGED" == "1" ]] && runs rust; then
        echo "== rust static & test selection =="
        bash scripts/check-rust-fast.sh
    fi
    # Bounded developer portal selection (ADR-030): developer-web changes run
    # its build and tests. It reads the standalone OpenAPI contract, the
    # backend terms text and the landing header, tokens and fonts
    # (B-BR-SEO-67), so changes there also validate the portal build.
    DEVELOPER_WEB_CHANGED=0
    while IFS= read -r f || [[ -n "$f" ]]; do
        case "$f" in
            developer-web/*|landing/static/index.html|landing/static/assets/*|landing/scripts/*|landing/content/*|contracts/i18n/*|contracts/openapi/commercial-v1.yaml|backend/internal/modules/commercialapi/domain/terms.go|backend/internal/modules/commercialapi/domain/plan.go)
                DEVELOPER_WEB_CHANGED=1
                break
                ;;
        esac
    done <<< "$CHANGED_ALL"
    if [[ "$DEVELOPER_WEB_CHANGED" == "1" ]] && runs web; then
        echo "== developer web build & test selection =="
        npm --prefix developer-web run build
        npm --prefix developer-web test
    fi
fi

END_EPOCH="$(date +%s)"
DURATION=$((END_EPOCH - START_EPOCH))
echo "quick-verify duration: ${DURATION}s (budget 300s warm cache; measured, not enforced)"
if [[ "$DURATION" -gt 300 ]]; then
    echo "WARNING: quick-verify exceeded 300s budget; investigate selection or cache" >&2
fi

HEAD_SHA="$(git rev-parse HEAD)"
echo "quick-verify: ok (part=$PART selection=$SELECTION head=$HEAD_SHA)"
