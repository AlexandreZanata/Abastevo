#!/usr/bin/env bash
# Deterministic failure-behavior harness for the staging deploy planner.
# shellcheck disable=SC2030,SC2031
# Stubs oras, cosign, curl and deployment tools; no network and no mutation.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../../../.." && pwd)"
AGENT="$ROOT/infra/deploy/agent/abastevo-deploy-agent"
TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMP_ROOT"' EXIT

STUB_BIN="$TMP_ROOT/bin"
mkdir -p "$STUB_BIN"

cat > "$STUB_BIN/oras" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
[[ "${ORAS_FAIL:-0}" == "0" ]] || exit 1
[[ -n "${ORAS_FIXTURE_DIR:-}" ]] || exit 1
printf '%s\n' "${@: -1}" >> "$ORAS_FIXTURE_DIR/oras-refs"
case "${1:-}" in
    manifest)
        case "${2:-}" in
            fetch)
                if [[ "${3:-}" == "--descriptor" ]]; then
                    cat "$ORAS_FIXTURE_DIR/descriptor.json"
                else
                    cat "$ORAS_FIXTURE_DIR/oci-manifest.json"
                fi
                ;;
            *) exit 1 ;;
        esac
        ;;
    pull)
        [[ "${2:-}" == "--output" ]] || exit 1
        out="${3:?}"
        mkdir -p "$out"
        cp "$ORAS_FIXTURE_DIR"/artifact/* "$out"/
        ;;
    *) exit 1 ;;
esac
STUB

cat > "$STUB_BIN/cosign" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
bundle=""
identity=""
issuer=""
while (( $# )); do
    case "$1" in
        --bundle) bundle="${2:-}"; shift 2 ;;
        --certificate-identity) identity="${2:-}"; shift 2 ;;
        --certificate-oidc-issuer) issuer="${2:-}"; shift 2 ;;
        *) shift ;;
    esac
done
[[ -n "$bundle" && -f "$bundle" ]] || exit 1
[[ "$identity" == "https://github.com/AlexandreZanata/Abastevo/.github/workflows/release-staging.yml@refs/heads/main" ]] || exit 1
[[ "$issuer" == "https://token.actions.githubusercontent.com" ]] || exit 1
case "${COSIGN_MODE:-ok}" in
    ok) exit 0 ;;
    tampered|unsigned|foreign) printf 'simulated signature refusal\n' >&2; exit 1 ;;
    *) exit 1 ;;
esac
STUB

cat > "$STUB_BIN/curl" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
out=""
url=""
want_code=0
while (( $# )); do
    case "$1" in
        -o) out="${2:-}"; shift 2 ;;
        -w) want_code=1; shift 2 ;;
        --connect-timeout|--max-time|-H) shift 2 ;;
        -*) shift ;;
        *) url="$1"; shift ;;
    esac
done
[[ -n "$out" ]] || exit 1
if [[ "$url" == *"/compare/"* ]]; then
    mode="${CURL_MODE:-behind}"
    if [[ "$url" != *"/compare/main..."* ]]; then mode="${CURL_FLOOR_MODE:-ahead}"; fi
    case "$mode" in
        behind) printf '{"status":"behind"}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '200' ;;
        identical) printf '{"status":"identical"}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '200' ;;
        ahead) printf '{"status":"ahead"}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '200' ;;
        diverged) printf '{"status":"diverged"}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '200' ;;
        notfound) printf '{}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '404' ;;
        ratelimit) printf '{}\n' > "$out"; [[ "$want_code" == "1" ]] && printf '403' ;;
        fail) exit 22 ;;
        *) exit 1 ;;
    esac
    exit 0
fi
# The public site as the smoke sees it. The 36 MB portal manifest is closed at
# the public edge, and an address without its own query could be a cached copy.
if [[ -n "${ORAS_FIXTURE_DIR:-}" ]]; then printf '%s\n' "$url" >> "$ORAS_FIXTURE_DIR/smoke-urls"; fi
[[ "$url" == *"smoke="* ]] || exit 22
path="${url%%\?*}"
release="$(printf '0%.0s' {1..64})"
[[ "$path" != */portal-manifest.json ]] || exit 22
mode="${SMOKE_MODE:-ok}"
case "$mode" in
    fail) exit 22 ;;
    after-landing)
        [[ "$(readlink "$ORAS_FIXTURE_DIR/landing/current" || true)" != "releases/1111111111111111111111111111111111111111" ]] || exit 22
        ;;
    ok|no-search|stale-search|no-portal) ;;
    *) exit 1 ;;
esac
if [[ "$mode" == "no-portal" && ( "$path" == */consultar/ || "$path" == */dados/* ) ]]; then exit 22; fi
case "$path" in
    */consultar/)
        if [[ "$mode" == "no-search" ]]; then printf '<form class="finder-form">\n' > "$out"
        else printf '<form data-shard-base="/dados/busca/" data-release="%s">\n<section data-release="%s">\n' "$release" "$release" > "$out"; fi
        ;;
    */dados/busca/"$release"/indice.json)
        if [[ "$mode" == "stale-search" ]]; then printf '{"release":"other"}\n' > "$out"
        else printf '{"release":"%s"}\n' "$release" > "$out"; fi
        ;;
    */dados/busca/*) exit 22 ;;
    *) printf 'ok\n' > "$out" ;;
esac
STUB

for command in docker helm systemctl; do
    cat > "$STUB_BIN/$command" <<'STUB'
#!/usr/bin/env bash
: > "${MUTATION_MARKER:?}"
exit 1
STUB
done

cat > "$STUB_BIN/kubectl" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
printf '%q ' "$@" >> "${KUBECTL_LOG:?}"
printf '\n' >> "$KUBECTL_LOG"
args=("$@")
cmd=()
i=0
while (( i < ${#args[@]} )); do
    if [[ "${args[$i]}" == "-n" ]]; then i=$((i + 2)); continue; fi
    cmd+=("${args[$i]}")
    i=$((i + 1))
done
if [[ -n "${KUBECTL_KILL_POINT:-}" && ! -e "$ORAS_FIXTURE_DIR/killed" ]]; then
    if [[ ( "$KUBECTL_KILL_POINT" == "migrate" && "${cmd[0]:-}" == "logs" && "${cmd[-1]}" == *migrate-* ) ||
          ( "$KUBECTL_KILL_POINT" == "rollout" && "${cmd[0]:-}" == "rollout" && "${cmd[1]:-}" == "status" ) ]]; then
        touch "$ORAS_FIXTURE_DIR/killed"
        kill -KILL "$KILL_AGENT_PID"
    fi
fi
case "${cmd[0]:-}" in
    get)
        case "${cmd[1]:-}" in
            deployment)
                jq -n --arg schema "${KUBECTL_SCHEMA_ANNOTATION:-000132}" \
                    --argjson maxSurge "${KUBECTL_MAX_SURGE:-0}" \
                    --argjson maxUnavailable "${KUBECTL_MAX_UNAVAILABLE:-1}" \
                    '{metadata:{annotations:{"abastevo.com/schema-version":$schema,"deployment.kubernetes.io/revision":"7"}},spec:{selector:{matchLabels:{app:"abastevo-temp-api"}},strategy:{rollingUpdate:{maxSurge:$maxSurge,maxUnavailable:$maxUnavailable}},template:{spec:{containers:[{name:"api",image:"local-api",imagePullPolicy:"Never",resources:{requests:{cpu:"100m",memory:"256Mi"},limits:{cpu:"1",memory:"1Gi"}}},{name:"worker",image:"local-worker",imagePullPolicy:"Never",resources:{requests:{cpu:"100m",memory:"256Mi"},limits:{cpu:"500m",memory:"512Mi"}}}]}}}}'
                ;;
            resourcequota)
                used="${KUBECTL_QUOTA_USED:-3500m}"
                # A cron job holds the quota for the first reads only.
                if [[ "${KUBECTL_QUOTA_BUSY_READS:-0}" != "0" ]]; then
                    printf 'read\n' >> "$KUBECTL_JOBS_DIR/.quota-reads"
                    (( $(wc -l < "$KUBECTL_JOBS_DIR/.quota-reads") > KUBECTL_QUOTA_BUSY_READS )) || used="5000m"
                fi
                jq -n --arg hard "${KUBECTL_QUOTA_HARD:-6}" --arg used "$used" \
                    '{status:{hard:{"limits.cpu":$hard,"limits.memory":"8Gi","requests.cpu":"2","requests.memory":"4Gi"},used:{"limits.cpu":$used,"limits.memory":"3840Mi","requests.cpu":"400m","requests.memory":"1088Mi"}}}'
                ;;
            pods)
                # The replaced pod drains for the first reads only.
                printf 'read\n' >> "$KUBECTL_JOBS_DIR/.pod-reads"
                if (( $(wc -l < "$KUBECTL_JOBS_DIR/.pod-reads") > ${KUBECTL_DRAIN_READS:-0} )); then
                    printf '{"items":[{"metadata":{"name":"new"}}]}\n'
                else
                    printf '{"items":[{"metadata":{"name":"new"}},{"metadata":{"name":"old","deletionTimestamp":"2026-12-22T17:12:00Z"}}]}\n'
                fi
                ;;
            job)
                role="$(cat "${KUBECTL_JOBS_DIR:?}/${cmd[2]}.role" 2>/dev/null || true)"
                if [[ "${KUBECTL_STUCK_ROLE:-}" == "$role" ]]; then printf '{"status":{"active":1}}\n'
                elif [[ "${KUBECTL_FAIL_ROLE:-}" == "$role" ]]; then
                    printf '{"status":{"conditions":[{"type":"FailureTarget","status":"True"},{"type":"Failed","status":"True"}]}}\n'
                else printf '{"status":{"conditions":[{"type":"SuccessCriteriaMet","status":"True"},{"type":"Complete","status":"True"}]}}\n'; fi
                ;;
            *) exit 1 ;;
        esac
        ;;
    apply)
        tmp="${KUBECTL_JOBS_DIR:?}/.in.$$"
        cat > "$tmp"
        name="$(sed -n 's/^  name: //p' "$tmp" | head -n1)"
        role="$(grep -o 'abastevo.com/role: [a-z-]*' "$tmp" | head -n1 | awk '{print $2}')"
        [[ -n "$name" && -n "$role" ]] || { rm -f "$tmp"; exit 1; }
        mv "$tmp" "$KUBECTL_JOBS_DIR/$name.yaml"
        printf '%s\n' "$role" > "$KUBECTL_JOBS_DIR/$name.role"
        if [[ "${KUBECTL_APPLY_FAIL:-0}" != "0" ]]; then
            printf 'dial postgres://owner:fixture-password@db:5432/x\nError from server (Forbidden): exceeded quota: abastevo-temp-quota\n' >&2
            exit 1
        fi
        if [[ "$role" == "backup" ]]; then
            backup_dir="$(sed -n 's/^ *path: //p' "$KUBECTL_JOBS_DIR/$name.yaml" | tail -n1)"
            backup_name="$(sed -n 's/.*out="\/backup\/\([^"]*\.dump\.gpg\)".*/\1/p' "$KUBECTL_JOBS_DIR/$name.yaml" | head -n1)"
            if [[ -n "$backup_dir" && -n "$backup_name" ]]; then
                mkdir -p "$backup_dir"
                printf 'fake dump %s\n' "$backup_name" > "$backup_dir/$backup_name"
                if [[ "${KUBECTL_BACKUP_BAD_HASH:-0}" == "1" ]]; then
                    printf '%064d\n' 0 > "$backup_dir/$backup_name.sha256"
                else
                    sha256sum "$backup_dir/$backup_name" | cut -d' ' -f1 > "$backup_dir/$backup_name.sha256"
                fi
            fi
        fi
        ;;
    logs)
        job="${cmd[-1]#job/}"
        role="$(cat "${KUBECTL_JOBS_DIR:?}/$job.role" 2>/dev/null || true)"
        case "$role" in
            # The version, then whether the server is a standby and the age of its data.
            schema) printf '%s\n' "${KUBECTL_SCHEMA_DB:-000132}" "${KUBECTL_SCHEMA_SERVER:-f|}" ;;
            migrate)
                if [[ "${KUBECTL_FAIL_ROLE:-}" == migrate ]]; then printf 'anpfuel migrate: 000133: relation "x" already exists\n'
                else printf '%s\n' "${KUBECTL_MIGRATE_LOG:-anpfuel migrate: applied [000133]}"; fi ;;
            backup) : ;;
            *) exit 1 ;;
        esac
        ;;
    set)
        [[ "${KUBECTL_SET_IMAGE_FAIL:-0}" == "0" ]] || exit 1
        ;;
    patch)
        [[ "${KUBECTL_PATCH_FAIL:-0}" == "0" ]] || exit 1
        ;;
    rollout)
        case "${cmd[1]:-}" in
            status)
                if [[ -e "$ORAS_FIXTURE_DIR/undo-requested" ]]; then
                    [[ "${KUBECTL_UNDO_STATUS_FAIL:-0}" == "0" ]] || exit 1
                else
                    [[ "${KUBECTL_ROLLOUT_FAIL:-0}" == "0" ]] || exit 1
                fi
                ;;
            undo) touch "$ORAS_FIXTURE_DIR/undo-requested"; [[ "${KUBECTL_UNDO_FAIL:-0}" == "0" ]] || exit 1 ;;
            *) exit 1 ;;
        esac
        ;;
    *) exit 1 ;;
esac
STUB

cat > "$STUB_BIN/mv" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
if [[ "${LANDING_ROLLBACK_FAIL:-0}" == "1" && "$*" == *'.current.rollback.'* ]]; then exit 1; fi
if [[ -n "${KILL_CURRENT_COMMIT:-}" && "${@: -1}" == "$ORAS_FIXTURE_DIR/state/current.json" && ! -e "$ORAS_FIXTURE_DIR/killed" ]]; then
    touch "$ORAS_FIXTURE_DIR/killed"
    if [[ "$KILL_CURRENT_COMMIT" == "after" ]]; then command -p mv "$@"; fi
    kill -KILL "$KILL_AGENT_PID"
    exit 0
fi
command -p mv "$@"
STUB

chmod +x "$STUB_BIN"/*

PASS=0
FAIL=0
FIXTURE_SHA="1111111111111111111111111111111111111111"

pass() {
    echo "PASS: $1"
    PASS=$((PASS + 1))
}

failed() {
    echo "FAIL: $1" >&2
    FAIL=$((FAIL + 1))
}

write_oci() {
    local dir="$1"
    local manifest_sha bundle_sha landing_sha
    manifest_sha="sha256:$(sha256sum "$dir/artifact/release-manifest.json" | cut -d' ' -f1)"
    bundle_sha="sha256:$(sha256sum "$dir/artifact/release-manifest.sigstore.json" | cut -d' ' -f1)"
    landing_sha="sha256:$(sha256sum "$dir/artifact/landing-dist.tar.gz" | cut -d' ' -f1)"
    jq -n --arg md "$manifest_sha" --arg bd "$bundle_sha" --arg ld "$landing_sha" '{
        schemaVersion: 2,
        mediaType: "application/vnd.oci.image.manifest.v1+json",
        artifactType: "application/vnd.abastevo.release.v1+json",
        config: {
            mediaType: "application/vnd.oci.empty.v1+json",
            digest: "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a",
            size: 2
        },
        layers: [
            {mediaType: "application/vnd.abastevo.release.manifest.v1+json", digest: $md, size: 1},
            {mediaType: "application/vnd.dev.sigstore.bundle.v0.3+json", digest: $bd, size: 1},
            {mediaType: "application/vnd.abastevo.landing.tar+gzip", digest: $ld, size: 1}
        ]
    }' > "$dir/oci-manifest.json"
    jq -n --arg digest "sha256:$(printf '0%.0s' {1..64})" '{
        mediaType: "application/vnd.oci.image.manifest.v1+json",
        digest: $digest,
        size: 1
    }' > "$dir/descriptor.json"
}

make_fixture() {
    local dir="$1"
    mkdir -p "$dir/artifact" "$dir/state" "$dir/landing" "$dir/backup" "$dir/receipts"
    mkdir -p "$dir/landing-src"
    printf '<html>landing</html>\n' > "$dir/landing-src/index.html"
    tar -czf "$dir/artifact/landing-dist.tar.gz" -C "$dir/landing-src" .
    local landing
    landing="$(sha256sum "$dir/artifact/landing-dist.tar.gz" | cut -d' ' -f1)"
    jq -n \
        --arg sha "$FIXTURE_SHA" \
        --arg api "ghcr.io/alexandrezanata/abastevo-api@sha256:$(printf '2%.0s' {1..64})" \
        --arg worker "ghcr.io/alexandrezanata/abastevo-worker@sha256:$(printf '3%.0s' {1..64})" \
        --arg migrate "ghcr.io/alexandrezanata/abastevo-migrate@sha256:$(printf '4%.0s' {1..64})" \
        --arg landing "$landing" \
        '{
            schema: "abastevo-release-manifest-v1",
            sha: $sha,
            created_at: "2026-10-27T00:00:00Z",
            images: {api: $api, worker: $worker, migrate: $migrate},
            landing_sha256: $landing,
            migrations_max: "000132",
            schema_min_supported: "000132",
            workflow_run_url: "https://github.com/AlexandreZanata/Abastevo/actions/runs/123"
        }' > "$dir/artifact/release-manifest.json"
    printf '{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}\n' \
        > "$dir/artifact/release-manifest.sigstore.json"
    write_oci "$dir"
}

new_case() {
    local name="$1"
    local dir="$TMP_ROOT/$name"
    mkdir -p "$dir"
    make_fixture "$dir"
    printf '%s\n' "$dir"
}

make_current() {
    local dir="$1"
    jq '{
        schema: "abastevo-deploy-current-v1",
        sha: .sha,
        images: .images,
        landing_sha256: .landing_sha256,
        migrations_max: .migrations_max,
        applied_at: "2026-10-27T00:00:00Z"
    }' "$dir/artifact/release-manifest.json" > "$dir/state/current.json"
}

# A dump with its checksum, named as the backup Job names it; prints the name.
# Every fixture file is new, so only the name tells the age.
old_dump() {
    local dir="$1" kind="$2" when="$3" end="${4:-dump.gpg}" name
    name="$kind-$(date -u -d "$when" +%Y%m%dT%H%M%SZ).$end"
    printf 'old backup\n' > "$dir/backup/$name"
    printf '%064d\n' 0 > "$dir/backup/$name.sha256"
    printf '%s\n' "$name"
}

# Exactly these files are left, and no checksum without its dump.
assert_dumps() {
    local name="$1" dir="$2" alone
    shift 2
    assert_eq "$name" "$(find "$dir/backup" -mindepth 1 ! -name '*.sha256' -printf '%f\n' | LC_ALL=C sort | paste -sd' ')" \
        "$(printf '%s\n' "$@" | LC_ALL=C sort | paste -sd' ')"
    alone="$(find "$dir/backup" -name '*.sha256' | while IFS= read -r sum; do [[ -e "${sum%.sha256}" ]] || printf '%s\n' "$sum"; done)"
    assert_eq "$name: no checksum alone" "$alone" ""
}

run_agent() {
    local dir="$1"
    (
        export PATH="$STUB_BIN:$PATH"
        export ORAS_FIXTURE_DIR="$dir"
        export ORAS_FAIL="${ORAS_FAIL:-0}"
        export COSIGN_MODE="${COSIGN_MODE:-ok}"
        export CURL_MODE="${CURL_MODE:-behind}"
        export MUTATION_MARKER="$dir/mutation"
        export ABASTEVO_NAMESPACE="${ABASTEVO_NAMESPACE_OVERRIDE-test-ns}"
        export ABASTEVO_API_DEPLOYMENT="api"
        export ABASTEVO_WORKER_DEPLOYMENT="worker"
        export ABASTEVO_MIGRATE_JOB="migrate"
        export ABASTEVO_LANDING_ROOT="$dir/landing"
        export ABASTEVO_BACKUP_DIR="$dir/backup"
        export ABASTEVO_RECEIPT_DIR="$dir/receipts"
        export ABASTEVO_STATE_DIR="$dir/state"
        export ABASTEVO_GITHUB_REPOSITORY="AlexandreZanata/Abastevo"
        export ABASTEVO_GITHUB_API="https://api.github.invalid"
        export ABASTEVO_MANIFEST_REPOSITORY="ghcr.io/alexandrezanata/abastevo-release"
        export ABASTEVO_MANIFEST_TAG="staging"
        bash -c 'export KILL_AGENT_PID=$$; exec "$@"' _ "$AGENT" "${@:2}"
    ) >"$dir/stdout.log" 2>"$dir/stderr.log"
}

FIXTURE_OLD_SHA="9999999999999999999999999999999999999999"

make_current_old() {
    local dir="$1"
    jq --arg old "$FIXTURE_OLD_SHA" '{
        schema: "abastevo-deploy-current-v1",
        sha: $old,
        images: .images,
        landing_sha256: .landing_sha256,
        migrations_max: .migrations_max,
        schema_min_supported: .schema_min_supported,
        applied_at: "2026-10-27T00:00:00Z"
    }' "$dir/artifact/release-manifest.json" > "$dir/state/current.json"
}

prepare_landing() {
    local dir="$1" count="${2:-0}" i name
    mkdir -p "$dir/landing/releases/$FIXTURE_OLD_SHA"
    printf 'old landing\n' > "$dir/landing/releases/$FIXTURE_OLD_SHA/index.html"
    ln -sfn "releases/$FIXTURE_OLD_SHA" "$dir/landing/current"
    for ((i = 1; i <= count; i++)); do
        name="$(printf '%040d' "$i")"
        mkdir -p "$dir/landing/releases/$name"
        printf 'old landing\n' > "$dir/landing/releases/$name/index.html"
        touch -d "2026-10-0$((i % 9 + 1))" "$dir/landing/releases/$name"
    done
}

run_agent_apply() {
    local dir="$1" status=0
    (
        export PATH="$STUB_BIN:$PATH"
        export ORAS_FIXTURE_DIR="$dir"
        export ORAS_FAIL="${ORAS_FAIL:-0}"
        export COSIGN_MODE="${COSIGN_MODE:-ok}"
        export CURL_MODE="${CURL_MODE:-behind}"
        export SMOKE_MODE="${SMOKE_MODE:-ok}"
        export MUTATION_MARKER="$dir/mutation"
        export ABASTEVO_NAMESPACE="test-ns"
        export ABASTEVO_API_DEPLOYMENT="abastevo-temp-api"
        export ABASTEVO_WORKER_DEPLOYMENT="abastevo-temp-api"
        export ABASTEVO_MIGRATE_JOB="migrate"
        export ABASTEVO_LANDING_ROOT="$dir/landing"
        export ABASTEVO_BACKUP_DIR="$dir/backup"
        export ABASTEVO_RECEIPT_DIR="$dir/receipts"
        export ABASTEVO_STATE_DIR="$dir/state"
        export ABASTEVO_GITHUB_REPOSITORY="AlexandreZanata/Abastevo"
        export ABASTEVO_GITHUB_API="https://api.github.invalid"
        export ABASTEVO_MANIFEST_REPOSITORY="ghcr.io/alexandrezanata/abastevo-release"
        export ABASTEVO_MANIFEST_TAG="staging"
        export ABASTEVO_APPLY=1
        export ABASTEVO_LIBDIR="$ROOT/infra/deploy/agent"
        export ABASTEVO_KUBECTL="$STUB_BIN/kubectl"
        export KUBECONFIG="$dir/kubeconfig"
        export ABASTEVO_SMOKE_BASE_URL="${ABASTEVO_SMOKE_BASE_URL:-https://staging.invalid}"
        export ABASTEVO_SMOKE_TIMEOUT=5
        export ABASTEVO_DB_IMAGE="postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677"
        export ABASTEVO_DB_SECRET="abastevo-temp-secrets"
        export ABASTEVO_ALLOW_SURGE="${ABASTEVO_ALLOW_SURGE:-0}"
        export ABASTEVO_SURGE_CPU_MILLI="${ABASTEVO_SURGE_CPU_MILLI:-2000}"
        export ABASTEVO_SURGE_WAIT="${ABASTEVO_SURGE_WAIT:-0}"
        export ABASTEVO_SURGE_INTERVAL=1
        export ABASTEVO_SURGE_RESOURCE_QUOTA="abastevo-temp-quota"
        export ABASTEVO_ROLLOUT_TIMEOUT=30
        export ABASTEVO_JOB_TIMEOUT="${ABASTEVO_JOB_TIMEOUT:-30}"
        export ABASTEVO_BACKUP_KEEP="${ABASTEVO_BACKUP_KEEP:-7}"
        export ABASTEVO_LANDING_KEEP=5
        export ABASTEVO_LOCK_FILE="$dir/state/apply.lock"
        export KUBECTL_LOG="$dir/kubectl.log"
        export KUBECTL_JOBS_DIR="$dir/jobs"
        export KUBECTL_SCHEMA_ANNOTATION="${KUBECTL_SCHEMA_ANNOTATION:-000132}"
        export KUBECTL_SCHEMA_DB="${KUBECTL_SCHEMA_DB:-000132}"
        export KUBECTL_QUOTA_HARD="${KUBECTL_QUOTA_HARD:-6}"
        export KUBECTL_QUOTA_USED="${KUBECTL_QUOTA_USED:-3500m}"
        export KUBECTL_FAIL_ROLE="${KUBECTL_FAIL_ROLE:-}"
        export KUBECTL_ROLLOUT_FAIL="${KUBECTL_ROLLOUT_FAIL:-0}"
        export KUBECTL_SET_IMAGE_FAIL="${KUBECTL_SET_IMAGE_FAIL:-0}"
        export KUBECTL_PATCH_FAIL="${KUBECTL_PATCH_FAIL:-0}"
        export KUBECTL_APPLY_FAIL="${KUBECTL_APPLY_FAIL:-0}"
        export KUBECTL_BACKUP_BAD_HASH="${KUBECTL_BACKUP_BAD_HASH:-0}"
        mkdir -p "$KUBECTL_JOBS_DIR" "$dir/state"
        bash -c 'export KILL_AGENT_PID=$$; exec "$@"' _ "$AGENT" "${@:2}"
    ) >"$dir/stdout.log" 2>"$dir/stderr.log" || status=$?
    # The stand-in that killed the agent outlives it for a moment and still holds
    # the lock it inherited. A run started before it ends would only defer.
    if (( status == 137 )); then
        flock -w 30 "$dir/state/apply.lock" true || failed "the lock of the killed agent stays held"
    fi
    return "$status"
}

run_agent_baseline() {
    local dir="$1"
    (
        export PATH="$STUB_BIN:$PATH"
        export ORAS_FIXTURE_DIR="$dir"
        export ORAS_FAIL="${ORAS_FAIL:-0}"
        export COSIGN_MODE="${COSIGN_MODE:-ok}"
        export CURL_MODE="${CURL_MODE:-behind}"
        export MUTATION_MARKER="$dir/mutation"
        export ABASTEVO_NAMESPACE="test-ns"
        export ABASTEVO_API_DEPLOYMENT="abastevo-temp-api"
        export ABASTEVO_WORKER_DEPLOYMENT="abastevo-temp-api"
        export ABASTEVO_MIGRATE_JOB="migrate"
        export ABASTEVO_LANDING_ROOT="$dir/landing"
        export ABASTEVO_BACKUP_DIR="$dir/backup"
        export ABASTEVO_RECEIPT_DIR="$dir/receipts"
        export ABASTEVO_STATE_DIR="$dir/state"
        export ABASTEVO_GITHUB_REPOSITORY="AlexandreZanata/Abastevo"
        export ABASTEVO_GITHUB_API="https://api.github.invalid"
        export ABASTEVO_MANIFEST_REPOSITORY="ghcr.io/alexandrezanata/abastevo-release"
        export ABASTEVO_APPLY=0
        export ABASTEVO_LIBDIR="$ROOT/infra/deploy/agent"
        export ABASTEVO_KUBECTL="$STUB_BIN/kubectl"
        export KUBECONFIG="$dir/kubeconfig"
        export ABASTEVO_SMOKE_BASE_URL="https://staging.invalid"
        export ABASTEVO_SMOKE_TIMEOUT=5
        export SMOKE_MODE="${SMOKE_MODE:-ok}"
        export ABASTEVO_DB_IMAGE="postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677"
        export ABASTEVO_DB_SECRET="abastevo-temp-secrets"
        export ABASTEVO_JOB_TIMEOUT="${ABASTEVO_JOB_TIMEOUT:-30}"
        export ABASTEVO_LOCK_FILE="$dir/state/apply.lock"
        export KUBECTL_LOG="$dir/kubectl.log"
        export KUBECTL_JOBS_DIR="$dir/jobs"
        export KUBECTL_SCHEMA_ANNOTATION="${KUBECTL_SCHEMA_ANNOTATION:-000120}"
        export KUBECTL_SCHEMA_DB="${KUBECTL_SCHEMA_DB:-000139}"
        export KUBECTL_FAIL_ROLE="${KUBECTL_FAIL_ROLE:-}"
        mkdir -p "$KUBECTL_JOBS_DIR" "$dir/state"
        # shellcheck disable=SC2086
        "$AGENT" baseline --sha "$FIXTURE_SHA" ${BASELINE_EXTRA_ARGS:-}
    ) >"$dir/stdout.log" 2>"$dir/stderr.log"
}

latest_receipt() {
    local dir="$1"
    find "$dir/receipts" -maxdepth 1 -name 'plan-*.json' -type f | sort | tail -n 1
}

expect_success() {
    local name="$1"
    shift
    if "$@"; then
        pass "$name"
    else
        failed "$name (expected success)"
    fi
}

expect_failure() {
    local name="$1"
    shift
    if "$@"; then
        failed "$name (expected failure, got success)"
    else
        pass "$name"
    fi
}

assert_eq() {
    local name="$1" actual="$2" expected="$3"
    if [[ "$actual" == "$expected" ]]; then
        pass "$name"
    else
        failed "$name (got '$actual', expected '$expected')"
    fi
}

assert_absent() {
    local name="$1" path="$2"
    if [[ ! -e "$path" ]]; then
        pass "$name"
    else
        failed "$name (unexpected path exists)"
    fi
}

assert_file() {
    local name="$1" path="$2"
    if [[ -f "$path" ]]; then
        pass "$name"
    else
        failed "$name (missing file)"
    fi
}

assert_no_job_role() {
    local name="$1" dir="$2" role="$3"
    if compgen -G "$dir/jobs/*.yaml" >/dev/null \
        && grep -l "abastevo.com/role: $role" "$dir"/jobs/*.yaml >/dev/null 2>&1; then
        failed "$name (unexpected $role job)"
    else
        pass "$name"
    fi
}

job_yaml_for_role() {
    local dir="$1" role="$2"
    grep -l "abastevo.com/role: $role" "$dir"/jobs/*.yaml 2>/dev/null | head -n1
}

assert_no_receipt() {
    local name="$1" dir="$2"
    if [[ -z "$(latest_receipt "$dir")" ]]; then
        pass "$name"
    else
        failed "$name (unexpected receipt)"
    fi
}

echo "== new release writes a plan-only receipt without mutating state =="
CASE="$(new_case new-release)"
expect_success "new release accepted" run_agent "$CASE"
RECEIPT="$(latest_receipt "$CASE")"
if [[ -n "$RECEIPT" ]]; then
    pass "new release receipt exists"
    assert_eq "new release action" "$(jq -r '.action' "$RECEIPT")" "plan-only"
    assert_eq "new release change flag" "$(jq -r '.changes.release' "$RECEIPT")" "true"
    assert_eq "new release target sha" "$(jq -r '.target.sha' "$RECEIPT")" "$FIXTURE_SHA"
    assert_eq "new release current is null" "$(jq -r '.current' "$RECEIPT")" "null"
    assert_eq "new release signature verified" "$(jq -r '.manifest.signature' "$RECEIPT")" "verified"
    assert_eq "new release schema floor" "$(jq -r '.target.schema_min_supported' "$RECEIPT")" "000132"
    assert_eq "new release ancestry verified" "$(jq -r '.manifest.sha_reachable_from_main' "$RECEIPT")" "true"
    assert_eq "receipt mode" "$(stat -c '%a' "$RECEIPT")" "600"
else
    failed "new release receipt exists"
fi
assert_absent "new release does not create current.json" "$CASE/state/current.json"
assert_absent "new release does not call deployment tools" "$CASE/mutation"

echo "== old plan receipts leave, outcomes stay =="
CASE="$(new_case plan-prune)"
for name in plan-old deploy-old failure-old baseline-old; do
    printf '{}\n' > "$CASE/receipts/$name.json"
    touch -d "15 days ago" "$CASE/receipts/$name.json"
done
printf '{}\n' > "$CASE/receipts/plan-recent.json"
touch -d "13 days ago" "$CASE/receipts/plan-recent.json"
expect_success "plan with old receipts" run_agent "$CASE"
assert_eq "receipts after pruning" \
    "$(find "$CASE/receipts" -type f -printf '%f\n' | sed -E 's/^plan-[0-9].*/plan-new/' | sort | tr '\n' ' ')" \
    "baseline-old.json deploy-old.json failure-old.json plan-new plan-recent.json "
CASE="$(new_case plan-prune-refused)"
mkdir "$CASE/no-find"
printf '#!/bin/sh\nexit 1\n' > "$CASE/no-find/find"
chmod +x "$CASE/no-find/find"
PATH="$CASE/no-find:$PATH" expect_success "a failed pruning does not stop a run" run_agent "$CASE"

echo "== unchanged release writes a no-change receipt =="
CASE="$(new_case no-change)"
make_current "$CASE"
expect_success "no-change release accepted" run_agent "$CASE"
RECEIPT="$(latest_receipt "$CASE")"
if [[ -n "$RECEIPT" ]]; then
    pass "no-change receipt exists"
    assert_eq "no-change action" "$(jq -r '.action' "$RECEIPT")" "no-change"
    assert_eq "no-change release flag" "$(jq -r '.changes.release' "$RECEIPT")" "false"
    assert_eq "no-change landing flag" "$(jq -r '.changes.landing' "$RECEIPT")" "false"
    assert_eq "no-change migrations flag" "$(jq -r '.changes.migrations' "$RECEIPT")" "false"
else
    failed "no-change receipt exists"
fi
assert_absent "no-change does not call deployment tools" "$CASE/mutation"

echo "== refusals =="
CASE="$(new_case tampered)"; COSIGN_MODE=tampered expect_failure "tampered signature refused" run_agent "$CASE"
assert_no_receipt "tampered signature writes no receipt" "$CASE"

CASE="$(new_case unsigned)"; rm "$CASE/artifact/release-manifest.sigstore.json"
expect_failure "unsigned manifest refused" run_agent "$CASE"

CASE="$(new_case foreign)"; COSIGN_MODE=foreign expect_failure "foreign identity refused" run_agent "$CASE"

CASE="$(new_case ahead)"; CURL_MODE=ahead expect_failure "commit ahead of main refused" run_agent "$CASE"
CASE="$(new_case diverged)"; CURL_MODE=diverged expect_failure "diverged commit refused" run_agent "$CASE"
CASE="$(new_case notfound)"; CURL_MODE=notfound expect_failure "GitHub 404 refused" run_agent "$CASE"
CASE="$(new_case ratelimit)"; CURL_MODE=ratelimit expect_failure "GitHub 403 refused" run_agent "$CASE"
CASE="$(new_case curlfail)"; CURL_MODE=fail expect_failure "GitHub network failure refused" run_agent "$CASE"
CASE="$(new_case orasfail)"; ORAS_FAIL=1 expect_failure "registry failure refused" run_agent "$CASE"

CASE="$(new_case invalid-schema)"
jq '.schema = "wrong"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
expect_failure "invalid manifest schema refused" run_agent "$CASE"

CASE="$(new_case invalid-schema-floor)"
jq '.schema_min_supported = "132"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
expect_failure "invalid schema floor refused" run_agent "$CASE"

CASE="$(new_case schema-floor-above-chain)"
jq '.schema_min_supported = "000133"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
expect_failure "schema floor above migration chain refused" run_agent "$CASE"

CASE="$(new_case digest-mismatch)"
printf '\n' >> "$CASE/artifact/release-manifest.json"
expect_failure "manifest digest mismatch refused" run_agent "$CASE"

CASE="$(new_case missing-bundle-layer)"
jq '.layers = [.layers[] | select(.mediaType != "application/vnd.dev.sigstore.bundle.v0.3+json")]' \
    "$CASE/oci-manifest.json" > "$CASE/oci.tmp"
mv "$CASE/oci.tmp" "$CASE/oci-manifest.json"
expect_failure "missing signature layer refused" run_agent "$CASE"

CASE="$(new_case bad-current)"
make_current "$CASE"
printf '{"schema":"bad"}\n' > "$CASE/state/current.json"
expect_failure "invalid current state refused" run_agent "$CASE"

CASE="$(new_case missing-config)"
ABASTEVO_NAMESPACE_OVERRIDE="" expect_failure "missing configuration refused" run_agent "$CASE"


echo "== baseline: success =="
CASE="$(new_case baseline-success)"
prepare_landing "$CASE" 1
expect_success "baseline success" run_agent_baseline "$CASE"
CURRENT="$CASE/state/current.json"
assert_file "baseline current exists" "$CURRENT"
if [[ -f "$CURRENT" ]]; then
    assert_eq "baseline current sha" "$(jq -r '.sha' "$CURRENT")" "$FIXTURE_SHA"
    assert_eq "baseline flag" "$(jq -r '.baseline' "$CURRENT")" "true"
    assert_eq "baseline floor from manifest" "$(jq -r '.schema_min_supported' "$CURRENT")" "000132"
    assert_eq "baseline hand-deployed images do not match the release" "$(jq -r '.release_match' "$CURRENT")" "false"
    assert_eq "baseline migrations" "$(jq -r '.migrations_max' "$CURRENT")" "000139"
    assert_eq "baseline api image" "$(jq -r '.images.api' "$CURRENT")" "local-api"
    assert_eq "baseline worker image" "$(jq -r '.images.worker' "$CURRENT")" "local-worker"
    assert_eq "baseline migrate image" "$(jq -r '.images.migrate' "$CURRENT")" "$(jq -r '.images.migrate' "$CASE/artifact/release-manifest.json")"
    assert_eq "baseline current mode" "$(stat -c '%a' "$CURRENT")" "600"
fi
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'baseline-*.json' ! -name 'baseline-failure-*' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    pass "baseline receipt exists"
    assert_eq "baseline receipt result" "$(jq -r '.result' "$RECEIPT")" "baseline"
    assert_eq "baseline receipt stage" "$(jq -r '.stage' "$RECEIPT")" "done"
    assert_eq "baseline receipt database max" "$(jq -r '.database_max' "$RECEIPT")" "000139"
    assert_eq "baseline receipt floor" "$(jq -r '.schema_min_supported' "$RECEIPT")" "000132"
    assert_eq "baseline receipt floor source" "$(jq -r '.schema_min_source' "$RECEIPT")" "release-manifest"
    assert_eq "baseline receipt release match" "$(jq -r '.release_match' "$RECEIPT")" "false"
    assert_eq "baseline receipt annotation informative" "$(jq -r '.schema_version_annotation' "$RECEIPT")" "000120"
    assert_eq "baseline receipt checksum" "$(jq -r '.checksum' "$RECEIPT")" "running-readiness"
    assert_eq "baseline receipt checksum source" "$(jq -r '.checksum_source' "$RECEIPT")" "health-ready"
    assert_eq "baseline receipt landing source" "$(jq -r '.landing_sha256_source' "$RECEIPT")" "tree"
    assert_eq "baseline receipt landing digest" "$(jq -r '.landing_sha256' "$RECEIPT")" "$(jq -r '.landing_sha256' "$CURRENT")"
    assert_eq "baseline receipt mode" "$(stat -c '%a' "$RECEIPT")" "600"
else
    failed "baseline receipt exists"
fi
SCHEMA_YAML="$(job_yaml_for_role "$CASE" schema)"
assert_file "baseline schema job exists" "$SCHEMA_YAML"
if [[ -n "$SCHEMA_YAML" ]]; then
    assert_eq "baseline schema ttl" "$(grep -c 'ttlSecondsAfterFinished: 86400' "$SCHEMA_YAML")" "1"
    assert_eq "baseline schema backoff" "$(grep -c 'backoffLimit: 0' "$SCHEMA_YAML")" "1"
fi
assert_eq "baseline does not set images" "$(grep -c 'set image' "$CASE/kubectl.log" || true)" "0"
assert_eq "baseline does not rollout" "$(grep -c 'rollout' "$CASE/kubectl.log" || true)" "0"
assert_eq "baseline landing unchanged" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_OLD_SHA"
assert_absent "baseline does not call other tools" "$CASE/mutation"

echo "== baseline: known checksum divergence is refused =="
CASE="$(new_case baseline-checksum)"
prepare_landing "$CASE" 1
SMOKE_MODE=fail expect_failure "baseline checksum divergence refused" run_agent_baseline "$CASE"
assert_absent "baseline checksum no current.json" "$CASE/state/current.json"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'baseline-failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "baseline checksum failure result" "$(jq -r '.result' "$RECEIPT")" "failed"
    assert_eq "baseline checksum failure stage" "$(jq -r '.stage' "$RECEIPT")" "checksum"
fi

# A release built before CD-03 carries no schema_min_supported.
drop_manifest_floor() {
    local dir="$1"
    jq 'del(.schema_min_supported)' "$dir/artifact/release-manifest.json" > "$dir/manifest.tmp"
    mv "$dir/manifest.tmp" "$dir/artifact/release-manifest.json"
    write_oci "$dir"
}

echo "== baseline: pre-floor release needs an explicit floor =="
CASE="$(new_case baseline-no-floor)"
prepare_landing "$CASE" 1
drop_manifest_floor "$CASE"
expect_failure "baseline without any floor refused" run_agent_baseline "$CASE"
assert_absent "baseline no-floor no current.json" "$CASE/state/current.json"
CASE="$(new_case baseline-operator-floor)"
prepare_landing "$CASE" 1
drop_manifest_floor "$CASE"
BASELINE_EXTRA_ARGS="--floor 000132" \
    expect_success "baseline operator floor" run_agent_baseline "$CASE"
assert_eq "baseline operator floor value" "$(jq -r '.schema_min_supported' "$CASE/state/current.json" 2>/dev/null)" "000132"
CASE="$(new_case baseline-floor-above-db)"
prepare_landing "$CASE" 1
drop_manifest_floor "$CASE"
BASELINE_EXTRA_ARGS="--floor 000140" \
    expect_failure "baseline floor above database refused" run_agent_baseline "$CASE"
assert_absent "baseline floor-above no current.json" "$CASE/state/current.json"

echo "== baseline: SHA outside main is refused =="
CASE="$(new_case baseline-ahead)"
prepare_landing "$CASE" 1
CURL_MODE=ahead expect_failure "baseline non-main sha refused" run_agent_baseline "$CASE"
assert_absent "baseline non-main no current.json" "$CASE/state/current.json"

echo "== apply: successful rollout =="
CASE="$(new_case apply-success)"
make_current_old "$CASE"
prepare_landing "$CASE" 5
# Dumps of before the encryption leave in the same order as encrypted ones.
OLD_DUMPS=()
for old in 8.dump 7.dump.gpg 6.dump.gpg 5.dump 4.dump 3.dump.gpg 2.dump 1.dump.gpg; do
    OLD_DUMPS+=("$(old_dump "$CASE" "pre-${FIXTURE_OLD_SHA:0:12}" "${old%%.*} days ago" "${old#*.}")")
done
ABASTEVO_ALLOW_SURGE=1 expect_success "apply success" run_agent_apply "$CASE"
CURRENT="$CASE/state/current.json"
assert_eq "apply current sha" "$(jq -r '.sha' "$CURRENT")" "$FIXTURE_SHA"
assert_eq "apply current floor" "$(jq -r '.schema_min_supported' "$CURRENT")" "000132"
assert_eq "apply current mode" "$(stat -c '%a' "$CURRENT")" "600"
DEPLOY_RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'deploy-*.json' -type f | sort | tail -n 1)"
if [[ -n "$DEPLOY_RECEIPT" ]]; then
    pass "apply success receipt exists"
    assert_eq "apply receipt result" "$(jq -r '.result' "$DEPLOY_RECEIPT")" "deployed"
    assert_eq "apply receipt surge" "$(jq -r '.surge' "$DEPLOY_RECEIPT")" "true"
    assert_eq "apply receipt maxSurge" "$(jq -r '.strategy.maxSurge' "$DEPLOY_RECEIPT")" "1"
    assert_eq "apply receipt gap" "$(jq -r '.strategy.gap' "$DEPLOY_RECEIPT")" "false"
    assert_eq "apply receipt headroom" "$(jq -r '.quota_headroom_milli' "$DEPLOY_RECEIPT")" "2500"
else
    failed "apply success receipt exists"
fi
assert_eq "apply landing target" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_SHA"
assert_eq "smoke never asks for the portal manifest" "$(grep -c 'portal-manifest' "$CASE/smoke-urls" || true)" "0"
assert_eq "smoke addresses are never repeated" "$(sort "$CASE/smoke-urls" | uniq -d | wc -l)" "0"
assert_file "apply landing index" "$CASE/landing/releases/$FIXTURE_SHA/index.html"
assert_file "apply previous landing kept" "$CASE/landing/releases/$FIXTURE_OLD_SHA/index.html"
assert_eq "apply landing count" "$(find "$CASE/landing/releases" -mindepth 1 -maxdepth 1 -type d | wc -l)" "5"
assert_eq "apply one shared set image" "$(grep -c 'set image deployment/abastevo-temp-api' "$CASE/kubectl.log")" "1"
assert_eq "apply api digest in set image" "$(grep 'set image' "$CASE/kubectl.log" | grep -c 'abastevo-api@sha256:')" "1"
assert_eq "apply worker digest in set image" "$(grep 'set image' "$CASE/kubectl.log" | grep -c 'abastevo-worker@sha256:')" "1"
assert_eq "apply surge patch" "$(grep -c 'maxSurge' "$CASE/kubectl.log")" "1"
assert_eq "apply writes schema-floor annotation" "$(grep -c 'schema-floor' "$CASE/kubectl.log")" "1"
for role in schema backup migrate; do
    job_yaml="$(job_yaml_for_role "$CASE" "$role")"
    assert_file "apply $role job yaml" "$job_yaml"
    if [[ -n "$job_yaml" ]]; then
        assert_eq "apply $role ttl" "$(grep -c 'ttlSecondsAfterFinished: 86400' "$job_yaml")" "1"
        assert_eq "apply $role backoff" "$(grep -c 'backoffLimit: 0' "$job_yaml")" "1"
    fi
done
MIGRATE_YAML="$(job_yaml_for_role "$CASE" migrate)"
BACKUP_YAML="$(job_yaml_for_role "$CASE" backup)"
if [[ -n "$MIGRATE_YAML" ]]; then
    assert_eq "apply migrate digest" "$(grep -c 'ghcr.io/alexandrezanata/abastevo-migrate@sha256:' "$MIGRATE_YAML")" "1"
fi
if [[ -n "$BACKUP_YAML" ]]; then
    assert_eq "apply backup hostPath" "$(grep -c 'hostPath:' "$BACKUP_YAML")" "1"
fi
assert_eq "apply keeps an encrypted dump" "$(find "$CASE/backup" -name "pre-${FIXTURE_SHA:0:12}-*.dump.gpg" | wc -l)" "1"
assert_dumps "apply backup retention" "$CASE" "${OLD_DUMPS[@]:2}" \
    "$(find "$CASE/backup" -name "pre-${FIXTURE_SHA:0:12}-*.dump.gpg" -printf '%f\n')"
assert_absent "apply does not call other tools" "$CASE/mutation"

echo "== apply: contract floor refusal =="
CASE="$(new_case apply-contract)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
jq '.schema_min_supported = "000133" | .migrations_max = "000133"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
expect_failure "apply contract floor refused" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    pass "contract failure receipt exists"
    assert_eq "contract failure stage" "$(jq -r '.stage' "$RECEIPT")" "schema"
    assert_eq "contract failure result" "$(jq -r '.result' "$RECEIPT")" "failed"
else
    failed "contract failure receipt exists"
fi
assert_eq "contract current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_no_job_role "contract no backup job" "$CASE" backup
assert_no_job_role "contract no migrate job" "$CASE" migrate
if [[ -f "$CASE/kubectl.log" ]]; then
    assert_eq "contract no rollout undo" "$(grep -c 'rollout undo' "$CASE/kubectl.log" || true)" "0"
else
    pass "contract no rollout undo"
fi
assert_eq "contract landing unchanged" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_OLD_SHA"

echo "== apply: schema versions with 8/9 digits compare in base 10 =="
# Six-digit versions keep leading zeros; bash arithmetic reads them as octal
# and refuses 000139, which stopped the first real staging apply.
CASE="$(new_case apply-decimal)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
jq '.migrations_max = "000143"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
KUBECTL_SCHEMA_DB=000139 expect_success "apply decimal schema window" run_agent_apply "$CASE"
assert_eq "apply decimal current sha" "$(jq -r '.sha' "$CASE/state/current.json")" "$FIXTURE_SHA"
CASE="$(new_case apply-decimal-floor)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
jq '.schema_min_supported = "000139" | .migrations_max = "000143"' "$CASE/artifact/release-manifest.json" > "$CASE/manifest.tmp"
mv "$CASE/manifest.tmp" "$CASE/artifact/release-manifest.json"
write_oci "$CASE"
KUBECTL_SCHEMA_DB=000139 expect_failure "apply decimal contract floor refused" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
assert_eq "decimal floor failure stage" "$(jq -r '.stage' "$RECEIPT")" "schema"
assert_eq "decimal floor reason" "$(jq -r '.reason // .message // .error' "$RECEIPT")" "contract schema floor refused"

echo "== apply: no current.json is refused with baseline required =="
CASE="$(new_case apply-bootstrap)"
prepare_landing "$CASE" 1
expect_failure "apply without current.json refused" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "bootstrap failure stage" "$(jq -r '.stage' "$RECEIPT")" "schema"
    assert_eq "bootstrap failure message" "$(jq -r '.message' "$RECEIPT")" "baseline required"
fi
assert_absent "bootstrap no current.json" "$CASE/state/current.json"
assert_no_job_role "bootstrap no backup job" "$CASE" backup
assert_no_job_role "bootstrap no migrate job" "$CASE" migrate

echo "== apply: backup failure stops before migration =="
CASE="$(new_case apply-backup-fail)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
KUBECTL_FAIL_ROLE=backup expect_failure "apply backup job failure" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "backup failure stage" "$(jq -r '.stage' "$RECEIPT")" "backup"
    assert_eq "backup failure no undo" "$(jq -r '.rollout_undone' "$RECEIPT")" "false"
fi
assert_eq "backup failure current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_no_job_role "backup failure no migrate job" "$CASE" migrate
assert_eq "backup failure no rollout" "$(grep -c 'set image' "$CASE/kubectl.log" || true)" "0"

echo "== apply: backup checksum mismatch stops before migration =="
CASE="$(new_case apply-backup-hash)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
KUBECTL_BACKUP_BAD_HASH=1 expect_failure "apply backup checksum mismatch" run_agent_apply "$CASE"
assert_no_job_role "backup hash no migrate job" "$CASE" migrate
assert_eq "backup hash current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"

echo "== apply: migration failure does not start the rollout =="
CASE="$(new_case apply-migrate-fail)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
KUBECTL_FAIL_ROLE=migrate expect_failure "apply migration job failure" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "migrate failure stage" "$(jq -r '.stage' "$RECEIPT")" "migrate"
    assert_eq "migrate failure no undo" "$(jq -r '.rollout_undone' "$RECEIPT")" "false"
fi
assert_eq "migrate failure current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_eq "migrate failure no set image" "$(grep -c 'set image' "$CASE/kubectl.log" || true)" "0"
assert_eq "migrate failure tells its reason" "$(grep -c 'relation "x" already exists' "$CASE/stderr.log" || true)" "1"

echo "== apply: a migration never outlives its rejected release =="
CASE="$(new_case apply-migrate-stuck)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_JOB_TIMEOUT=3 KUBECTL_STUCK_ROLE=migrate expect_failure "a migration past its limit is refused" run_agent_apply "$CASE"
assert_eq "stuck migration is named" "$(grep -c 'job migrate-.* did not finish in 3s' "$CASE/stderr.log" || true)" "1"
CASE="$(new_case apply-migrate-deadline)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_JOB_TIMEOUT=300 expect_success "apply with the live job limit" run_agent_apply "$CASE"
for role in schema backup migrate; do
    assert_eq "$role job ends before the agent gives up" \
        "$(grep -c '^  activeDeadlineSeconds: 285$' "$(job_yaml_for_role "$CASE" "$role")" || true)" "1"
done

echo "== apply: a refused cluster call tells its reason, never a password =="
CASE="$(new_case apply-refused-call)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
KUBECTL_APPLY_FAIL=1 expect_failure "refused cluster call" run_agent_apply "$CASE"
assert_eq "refusal reason reaches the journal" "$(grep -c 'exceeded quota: abastevo-temp-quota' "$CASE/stderr.log" || true)" "1"
assert_eq "no password reaches the journal" "$(grep -c 'fixture-password' "$CASE/stderr.log" || true)" "0"

echo "== apply: broken rollout is undone =="
CASE="$(new_case apply-rollout-fail)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
KUBECTL_ROLLOUT_FAIL=1 expect_failure "apply broken rollout undone" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "rollout failure stage" "$(jq -r '.stage' "$RECEIPT")" "rollout"
    assert_eq "rollout failure undone" "$(jq -r '.rollout_undone' "$RECEIPT")" "true"
fi
assert_eq "rollout failure undo command" "$(grep -c 'rollout undo deployment/abastevo-temp-api' "$CASE/kubectl.log" || true)" "1"
assert_eq "rollout failure current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_eq "rollout failure landing unchanged" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_OLD_SHA"
assert_absent "rollout failure no new landing" "$CASE/landing/releases/$FIXTURE_SHA"

echo "== apply: hashed assets of earlier releases stay reachable =="
CASE="$(new_case apply-retained-assets)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
OLD_ASSETS="$CASE/landing/releases/$FIXTURE_OLD_SHA/assets"
RETAINED="$CASE/landing/retained-assets/assets"
mkdir -p "$OLD_ASSETS/brand" "$OLD_ASSETS/art" "$OLD_ASSETS/fonts" "$RETAINED"
for name in styles.0a1b2c3d.css main.1a2b3c4d.js art/scene-640w.2a1b3c4d.webp art/mark.2a1b3c4d.svg \
    fonts/text.3a1b2c4d.woff2 fonts/OFL.txt brand/logo.svg logo.svg notes.0a1b2c3d.html; do
    printf 'old %s\n' "$name" > "$OLD_ASSETS/$name"
done
# tar gives files their build time, so an asset still in use can look old.
touch -d "2026-01-01" "$OLD_ASSETS/styles.0a1b2c3d.css"
printf 'expired\n' > "$RETAINED/styles.ffffffff.css"
printf 'recent\n' > "$RETAINED/styles.eeeeeeee.css"
printf 'old main.1a2b3c4d.js\n' > "$RETAINED/main.1a2b3c4d.js"
touch -d "40 days ago" "$RETAINED/styles.ffffffff.css" "$RETAINED/main.1a2b3c4d.js"
touch -d "20 days ago" "$RETAINED/styles.eeeeeeee.css"
# The unit runs with this umask; the web tier reads the files as another user.
OLD_UMASK="$(umask)"; umask 0077
expect_success "apply retains assets" run_agent_apply "$CASE"
umask "$OLD_UMASK"
assert_eq "retained assets" "$(find "$RETAINED" -type f -printf '%P\n' | sort | tr '\n' ' ')" \
    "art/mark.2a1b3c4d.svg art/scene-640w.2a1b3c4d.webp fonts/text.3a1b2c4d.woff2 main.1a2b3c4d.js styles.0a1b2c3d.css styles.eeeeeeee.css "
assert_eq "retained asset content" "$(cat "$RETAINED/styles.0a1b2c3d.css" 2>/dev/null)" "old styles.0a1b2c3d.css"
assert_eq "retained asset is readable by the web tier" "$(stat -c '%a' "$RETAINED/styles.0a1b2c3d.css" 2>/dev/null)" "644"
assert_eq "retained folder is readable by the web tier" "$(stat -c '%a' "$RETAINED/art" "$RETAINED/art/mark.2a1b3c4d.svg" 2>/dev/null | tr '\n' ' ')" "755 644 "
CASE="$(new_case apply-retained-before-switch)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
mkdir -p "$CASE/landing/releases/$FIXTURE_OLD_SHA/assets"
printf 'old\n' > "$CASE/landing/releases/$FIXTURE_OLD_SHA/assets/styles.0a1b2c3d.css"
SMOKE_MODE=after-landing expect_failure "a refused landing still retained its assets" run_agent_apply "$CASE"
assert_file "assets are retained before the switch" "$CASE/landing/retained-assets/assets/styles.0a1b2c3d.css"

echo "== apply: smoke failure keeps the previous landing and undoes images =="
CASE="$(new_case apply-smoke-fail)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
SMOKE_MODE=fail expect_failure "apply smoke failure undone" run_agent_apply "$CASE"
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "smoke failure stage" "$(jq -r '.stage' "$RECEIPT")" "smoke"
    assert_eq "smoke failure undone" "$(jq -r '.rollout_undone' "$RECEIPT")" "true"
    assert_eq "smoke failure landing not switched" "$(jq -r '.landing_switched' "$RECEIPT")" "false"
fi
assert_eq "smoke failure undo command" "$(grep -c 'rollout undo deployment/abastevo-temp-api' "$CASE/kubectl.log" || true)" "1"
assert_eq "smoke failure current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_eq "smoke failure landing unchanged" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_OLD_SHA"
assert_absent "smoke failure no new landing" "$CASE/landing/releases/$FIXTURE_SHA"

echo "== apply: the smoke follows the page to its search index =="
for mode in no-search stale-search; do
    CASE="$(new_case "apply-smoke-$mode")"
    make_current_old "$CASE"
    prepare_landing "$CASE" 1
    SMOKE_MODE="$mode" expect_failure "apply smoke refuses $mode" run_agent_apply "$CASE"
    assert_eq "$mode landing unchanged" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_OLD_SHA"
done

echo "== apply: concurrent lock defers =="
CASE="$(new_case apply-lock)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
CURRENT_BEFORE="$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)"
# This shell holds the lock until the agent has answered, however slow it is.
exec 8>"$CASE/state/apply.lock"
flock -n 8
expect_success "apply concurrent lock deferred" run_agent_apply "$CASE"
exec 8>&-
RECEIPT="$(find "$CASE/receipts" -maxdepth 1 -name 'failure-*.json' -type f | sort | tail -n 1)"
if [[ -n "$RECEIPT" ]]; then
    assert_eq "lock failure stage" "$(jq -r '.stage' "$RECEIPT")" "lock"
fi
assert_eq "lock current unchanged" "$(sha256sum "$CASE/state/current.json" | cut -d' ' -f1)" "$CURRENT_BEFORE"
assert_absent "lock did not call kubectl" "$CASE/kubectl.log"

echo "== apply: surge requires quota headroom =="
CASE="$(new_case apply-no-headroom)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_ALLOW_SURGE=1 KUBECTL_QUOTA_USED=6000m expect_failure "surge no-headroom refuses" run_agent_apply "$CASE"
assert_eq "no-headroom current unchanged" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_OLD_SHA"
assert_eq "no-headroom no image update" "$(grep -c 'set image' "$CASE/kubectl.log" || true)" "0"
assert_no_job_role "no-headroom no migration" "$CASE" migrate

echo "== apply: the smoke check waits for the replaced pod to leave =="
CASE="$(new_case apply-drain)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_ALLOW_SURGE=1 KUBECTL_DRAIN_READS=2 expect_success "draining pod delays the smoke" run_agent_apply "$CASE"
assert_eq "drain read until the old pod left" "$(grep -c ' get pods -l app=abastevo-temp-api' "$CASE/kubectl.log")" "3"
CASE="$(new_case apply-drain-stuck)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_ALLOW_SURGE=1 ABASTEVO_DRAIN_TIMEOUT=2 KUBECTL_DRAIN_READS=99 expect_failure "a pod that never leaves is not smoked" run_agent_apply "$CASE"
assert_eq "stuck drain undoes the images" "$(grep -c 'rollout undo deployment/abastevo-temp-api' "$CASE/kubectl.log")" "1"
CASE="$(new_case apply-no-surge-drain)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
KUBECTL_DRAIN_READS=99 expect_success "the gap strategy has no pod to wait for" run_agent_apply "$CASE"

echo "== apply: a cron job that holds quota delays the release, never rejects it =="
CASE="$(new_case apply-busy-quota)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_ALLOW_SURGE=1 ABASTEVO_SURGE_WAIT=20 KUBECTL_QUOTA_BUSY_READS=2 \
    expect_success "busy quota waits and deploys" run_agent_apply "$CASE"
assert_eq "busy quota records candidate" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_SHA"
assert_absent "busy quota leaves no rejection" "$CASE/state/checked.json"
assert_eq "busy quota logs one wait" "$(cat "$CASE/stdout.log" "$CASE/stderr.log" | grep -c 'waiting for surge quota')" "1"
CASE="$(new_case apply-small-quota)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
ABASTEVO_ALLOW_SURGE=1 ABASTEVO_SURGE_WAIT=60 KUBECTL_QUOTA_HARD=2 KUBECTL_QUOTA_USED=1500m \
    expect_failure "a quota that never fits refuses at once" run_agent_apply "$CASE"
assert_eq "small quota does not wait" "$(cat "$CASE/stdout.log" "$CASE/stderr.log" | grep -c 'waiting for surge quota' || true)" "0"

. "$ROOT/infra/deploy/agent/tests/test-safety.sh"
. "$ROOT/infra/deploy/agent/tests/test-roles.sh"
. "$ROOT/infra/deploy/agent/tests/test-dumps.sh"

echo "== summary: $PASS passed, $FAIL failed =="
[[ "$FAIL" -eq 0 ]]
