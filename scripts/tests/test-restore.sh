#!/usr/bin/env bash
# P08-T04 harness: isolated restore drill on the disposable dev database.
# Backs up the live dev content, restores into a fresh drill database,
# verifies counts/integrity, replays the deletion ledger with the real
# ops binary, and proves wrong artifacts are refused. Then runs the
# backup jobs of the servers, with a throwaway key pair, and restores
# what they wrote. Nothing provisioned; drill databases always drop at
# the end.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

PASS=0
FAIL=0
pass() { echo "PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "FAIL: $1" >&2; FAIL=$((FAIL + 1)); }

CAP_OUT=""
CAP_CODE=0
capture() {
    set +e
    CAP_OUT="$("$@")"
    CAP_CODE=$?
    set -e
}

OUTBOX="$(mktemp -d)"
WORK="$(mktemp -d)"
# shellcheck disable=SC2064
trap "gpgconf --homedir '$WORK/owner' --kill all 2>/dev/null || true; rm -rf '$OUTBOX' '$WORK'" EXIT

COMPOSE="${ANPFUEL_TEST_COMPOSE_FILE:-infra/compose.dev.yml}"
DRILL="anpfuel_drill_$(date -u +%Y%m%dT%H%M%SZ)"
PASSPHRASE="drill-passphrase-value"

drill_env() {
    env -i PATH="/usr/bin:/bin" HOME="$HOME" \
        ANPFUEL_VALIDATION_PROJECT="${ANPFUEL_VALIDATION_PROJECT:-}" \
        ANPFUEL_BACKUP_COMPOSE_FILE="$COMPOSE" \
        ANPFUEL_BACKUP_DB_USER=anpfuel \
        ANPFUEL_BACKUP_DB_NAME=anpfuel \
        ANPFUEL_BACKUP_DB_PASSWORD=anpfuel \
        ANPFUEL_BACKUP_OUTBOX="$OUTBOX" \
        ANPFUEL_BACKUP_PASSPHRASE="$PASSPHRASE" \
        ANPFUEL_BACKUP_ALLOW_DEV=1 \
        ANPFUEL_RESTORE_COMPOSE_FILE="$COMPOSE" \
        ANPFUEL_RESTORE_DB_USER=anpfuel \
        ANPFUEL_RESTORE_DB_NAME=anpfuel \
        ANPFUEL_RESTORE_DB_PASSWORD=anpfuel \
        ANPFUEL_RESTORE_KEEP=1 \
        "$@"
}

psql_dev() {
    docker compose -f "$COMPOSE" exec -T -e PGPASSWORD=anpfuel db \
        psql -h 127.0.0.1 -U anpfuel -d "$1" -tAX -c "$2" 2>/dev/null
}

# Drill fixture IDs are namespaced (9999999/tok-drill); scrub first so
# reruns after an aborted drill converge instead of colliding.
scrub_fixtures() {
    psql_dev anpfuel "DELETE FROM community_observations WHERE id = 'b9999999-0000-4000-8000-000000000001'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM trust_current WHERE contributor_ref = 'tok-drill'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM privacy_deletion_ledger WHERE contributor_id LIKE 'c999999%'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM identity_contributors WHERE id::text LIKE 'c999999%'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM directory_stations WHERE id = 'd9999999-0000-4000-8000-000000000001'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM identity_challenges WHERE id = 'e9999999-0000-4000-8000-000000000001'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM identity_rate_windows WHERE subject_digest = 'drill'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM account_email_codes WHERE id = 'e9999999-0000-4000-8000-000000000001'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM helpdesk_web_codes WHERE account_id = 'a9999999-0000-4000-8000-000000000001'" >/dev/null || true
    psql_dev anpfuel "DELETE FROM accounts WHERE id = 'a9999999-0000-4000-8000-000000000001'" >/dev/null || true
}

scrub_fixtures

# 1. Fixtures modeling post-stale-restore state: live rows behind an
# owner reference with a pending deletion ledger, plus one cleanly
# erased contributor that must survive untouched.
psql_dev anpfuel "INSERT INTO identity_contributors (id, status, attribution_token) VALUES ('c9999999-0000-4000-8000-000000000001', 'active', 'tok-drill')" >/dev/null
psql_dev anpfuel "INSERT INTO directory_stations (id, display_name) VALUES ('d9999999-0000-4000-8000-000000000001', 'Drill Station')" >/dev/null
psql_dev anpfuel "INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version) VALUES ('b9999999-0000-4000-8000-000000000001', 'tok-drill', 'drill-obs', 'd9999999-0000-4000-8000-000000000001', 'GASOLINE_REGULAR', 'L', 6000, 'STANDARD', 'STANDARD', 'community-v1')" >/dev/null
psql_dev anpfuel "INSERT INTO trust_current (contributor_ref, tier) VALUES ('tok-drill', 'ESTABLISHED')" >/dev/null
for scope in IDENTITY COMMUNITY EVIDENCE TRUST EXPORTS; do
    psql_dev anpfuel "INSERT INTO privacy_deletion_ledger (id, contributor_id, contributor_ref, scope, reason, policy_version) VALUES (gen_random_uuid(), 'c9999999-0000-4000-8000-000000000001', 'tok-drill', '$scope', 'drill', 'privacy-v1')" >/dev/null
done
psql_dev anpfuel "INSERT INTO identity_contributors (id, status) VALUES ('c9999998-0000-4000-8000-000000000001', 'deleted')" >/dev/null

# Short-lived rows, which no dump keeps.
psql_dev anpfuel "INSERT INTO identity_challenges (id, nonce_hash, fingerprint, purpose, expires_at) VALUES ('e9999999-0000-4000-8000-000000000001', 'drill', 'drill', 'SIGN', now() + interval '5 minutes')" >/dev/null
psql_dev anpfuel "INSERT INTO identity_rate_windows (subject_digest, operation, window_start, expires_at) VALUES ('drill', 'write', now(), now() + interval '1 hour')" >/dev/null
psql_dev anpfuel "INSERT INTO account_email_codes (id, address_hash, salt, hash, issued_at) VALUES ('e9999999-0000-4000-8000-000000000001', 'drill', 'drill', 'drill', now())" >/dev/null
psql_dev anpfuel "INSERT INTO accounts (id, alias, status) VALUES ('a9999999-0000-4000-8000-000000000001', 'drill', 'active')" >/dev/null
psql_dev anpfuel "INSERT INTO helpdesk_web_codes (code_sha256, account_id, created_at, expires_at) VALUES (repeat('9', 64), 'a9999999-0000-4000-8000-000000000001', now(), now() + interval '10 minutes')" >/dev/null
TRANSIENT="identity_challenges identity_rate_windows account_email_codes helpdesk_web_codes"

TABLES="community_observations community_confirmations community_disputes evidence_sessions evidence_objects trust_decisions trust_current privacy_requests privacy_deletion_ledger moderation_cases moderation_actions identity_contributors"
SOURCE_COUNTS=""
for t in $TABLES; do
    SOURCE_COUNTS="$SOURCE_COUNTS $t=$(psql_dev anpfuel "SELECT COUNT(*) FROM $t;")"
done

# 2. Backup the source.
MANIFEST="$(drill_env bash infra/scripts/backup.sh run)"
if [[ -f "$MANIFEST" ]]; then
    pass "drill backup created"
else
    fail "drill backup created"
fi
ARTIFACT="${MANIFEST%.sha256.json}.dump.enc"

# 3. Wrong artifact refuses before creating anything.
cp "$ARTIFACT" "$WORK/corrupt.dump.enc"
cp "$MANIFEST" "$WORK/corrupt.sha256.json"
printf 'X' | dd of="$WORK/corrupt.dump.enc" bs=1 seek=100 conv=notrunc status=none
capture drill_env bash infra/scripts/restore.sh restore --artifact "$WORK/corrupt.dump.enc" --target-db "$DRILL"
if [[ "$CAP_CODE" -ne 0 ]] \
    && [[ "$(psql_dev anpfuel "SELECT COUNT(*) FROM pg_database WHERE datname = '$DRILL';")" == "0" ]]; then
    pass "corrupt artifact refused without creating"
else
    fail "corrupt artifact refused without creating (code=$CAP_CODE)"
fi

# A dump that ends early passes the catalog check and fails in pg_restore.
openssl enc -d -aes-256-cbc -pbkdf2 -pass "pass:$PASSPHRASE" -in "$ARTIFACT" | head -c -5000 >"$WORK/short.dump"
openssl enc -aes-256-cbc -pbkdf2 -pass "pass:$PASSPHRASE" -in "$WORK/short.dump" -out "$WORK/short.dump.enc"
printf '{"dump_sha256":"%s","encrypted_sha256":"%s"}\n' "$(sha256sum "$WORK/short.dump" | cut -d' ' -f1)" \
    "$(sha256sum "$WORK/short.dump.enc" | cut -d' ' -f1)" >"$WORK/short.sha256.json"
capture drill_env bash infra/scripts/restore.sh restore --artifact "$WORK/short.dump.enc" --target-db "${DRILL}0"
LEFT="$(docker compose -f "$COMPOSE" exec -T db sh -c 'ls /tmp/*.dump 2>/dev/null; rm -f /tmp/*.dump' || true)"
if [[ "$CAP_CODE" -eq 1 && -z "$LEFT" ]] \
    && [[ "$(psql_dev anpfuel "SELECT COUNT(*) FROM pg_database WHERE datname = '${DRILL}0';")" == "1" ]]; then
    pass "a failed restore leaves no readable dump in the container"
else
    fail "a failed restore leaves no readable dump in the container (code=$CAP_CODE left=$LEFT)"
fi
drill_env bash infra/scripts/restore.sh drop --target-db "${DRILL}0" 2>/dev/null || true

# 4. Restore into the isolated drill database.
capture drill_env bash infra/scripts/restore.sh restore --artifact "$ARTIFACT" --target-db "$DRILL"
if [[ "$CAP_CODE" -eq 0 && "$CAP_OUT" == RESULT=restored-verified* ]] \
    && [[ "$CAP_OUT" == *"ORPHANS=0"* ]]; then
    pass "restore verified with integrity"
else
    fail "restore verified with integrity (code=$CAP_CODE out=$CAP_OUT)"
fi
MISMATCH=0
for t in $TABLES; do
    want=" $t=$(psql_dev anpfuel "SELECT COUNT(*) FROM $t;")"
    got=" $t=$(psql_dev "$DRILL" "SELECT COUNT(*) FROM $t;" 2>/dev/null || echo MISSING)"
    if [[ "$want" != "$got" ]]; then
        MISMATCH=1
    fi
done
if [[ "$MISMATCH" -eq 0 ]]; then
    pass "restored counts match source"
else
    fail "restored counts match source"
fi

# VAL-38: post-data must create a fresh incarnation. The receipt stays
# the one from the data section until the startup retention pass finishes.
check_tracking_generation() {
    local restored="$1" receipt current
    receipt="$(psql_dev anpfuel 'SELECT generation FROM public.tracking_restore_receipt WHERE singleton')" || return 1
    current="$(psql_dev "$restored" 'SELECT generation FROM public.tracking_restore_generation')" || return 1
    [[ -n "$receipt" && -n "$current" && "$current" != "$receipt" ]] || return 1
    [[ "$(psql_dev "$restored" 'SELECT generation FROM public.tracking_restore_receipt WHERE singleton')" == "$receipt" ]] || return 1
    [[ "$(psql_dev anpfuel 'SELECT generation FROM public.tracking_restore_generation')" != "$current" ]]
}
if check_tracking_generation "$DRILL"; then
    pass "restored tracking requires a new retention receipt"
else
    fail "restored tracking requires a new retention receipt"
fi

KEPT=""
for t in $TRANSIENT; do
    if [[ "$(psql_dev anpfuel "SELECT COUNT(*) > 0 FROM $t;")" != "t" ]] \
        || [[ "$(psql_dev "$DRILL" "SELECT COUNT(*) FROM $t;")" != "0" ]]; then
        KEPT="$KEPT $t"
    fi
done
if [[ -z "$KEPT" ]]; then
    pass "short-lived rows stay out of the backup, their tables are restored"
else
    fail "short-lived rows stay out of the backup, their tables are restored (wrong:$KEPT)"
fi

# 5. Replay the ledger on the restored snapshot with the real binary.
(
    cd backend
    GOTOOLCHAIN=go1.27.5 go build -o "$WORK/ops" ./cmd/ops
)
capture env -i PATH="/usr/bin:/bin" HOME="$HOME" \
        ANPFUEL_VALIDATION_PROJECT="${ANPFUEL_VALIDATION_PROJECT:-}" \
    ANPFUEL_DATABASE_URL="${ANPFUEL_TEST_DRILL_DSN_PREFIX:-postgres://anpfuel:anpfuel@127.0.0.1:5434}/$DRILL?sslmode=disable" \
    ANPFUEL_OPERATOR_ID=drill-op \
    "$WORK/ops" privacy replay --contributor c9999999-0000-4000-8000-000000000001
if [[ "$CAP_CODE" -ne 0 ]] \
    && [[ "$(psql_dev "$DRILL" "SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = 'c9999999-0000-4000-8000-000000000001' AND scope = 'EVIDENCE' AND replayed_at IS NULL;")" == "1" ]]; then
    pass "missing storage refuses evidence erasure acknowledgement"
else
    fail "missing storage refuses evidence erasure acknowledgement"
fi
# Replay must use the real private disposable S3 fixture. Never weaken the
# fail-closed production eraser to make a database-only drill look complete.
capture env -i PATH="/usr/bin:/bin" HOME="$HOME" \
    ANPFUEL_DATABASE_URL="${ANPFUEL_TEST_DRILL_DSN_PREFIX:-postgres://anpfuel:anpfuel@127.0.0.1:5434}/$DRILL?sslmode=disable" \
    ANPFUEL_R2_ENDPOINT="${ANPFUEL_TEST_STORAGE_ENDPOINT:?private test storage required}" \
    ANPFUEL_R2_BUCKET="${ANPFUEL_TEST_STORAGE_BUCKET:?private test bucket required}" \
    ANPFUEL_R2_REGION="${ANPFUEL_TEST_STORAGE_REGION:?private test region required}" \
    ANPFUEL_R2_ACCESS_KEY_ID="${ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID:?private test access key required}" \
    ANPFUEL_R2_SECRET_ACCESS_KEY="${ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY:?private test secret required}" \
    ANPFUEL_OPERATOR_ID=drill-op \
    "$WORK/ops" privacy replay --contributor c9999999-0000-4000-8000-000000000001
if [[ "$CAP_CODE" -eq 0 ]]; then
    pass "ledger replayed on restored snapshot"
else
    fail "ledger replayed on restored snapshot (code=$CAP_CODE out=$CAP_OUT)"
fi
if [[ "$(psql_dev "$DRILL" "SELECT COUNT(*) FROM community_observations WHERE contributor_ref = 'tok-drill';")" == "0" ]] \
    && [[ "$(psql_dev "$DRILL" "SELECT COUNT(*) FROM trust_current WHERE contributor_ref = 'tok-drill';")" == "0" ]] \
    && [[ "$(psql_dev "$DRILL" "SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = 'c9999999-0000-4000-8000-000000000001' AND replayed_at IS NULL;")" == "0" ]]; then
    pass "deleted data stays removed after replay"
else
    fail "deleted data stays removed after replay"
fi
# The cleanly erased contributor survived the whole drill untouched.
if [[ "$(psql_dev "$DRILL" "SELECT status FROM identity_contributors WHERE id = 'c9999998-0000-4000-8000-000000000001';")" == "deleted" ]]; then
    pass "erased state preserved through drill"
else
    fail "erased state preserved through drill"
fi

# 6. Drop the drill database (never anything else: pattern-guarded).
capture drill_env bash infra/scripts/restore.sh drop --target-db "$DRILL"
if [[ "$CAP_CODE" -eq 0 ]] \
    && [[ "$(psql_dev anpfuel "SELECT COUNT(*) FROM pg_database WHERE datname = '$DRILL';")" == "0" ]]; then
    pass "drill database dropped"
else
    fail "drill database dropped (code=$CAP_CODE)"
fi
capture drill_env bash infra/scripts/restore.sh drop --target-db anpfuel
if [[ "$CAP_CODE" -eq 2 ]]; then
    pass "non-drill drop refused"
else
    fail "non-drill drop refused (code=$CAP_CODE)"
fi

# 7. The encrypted copies of the servers: the real script of each job, in its
# image and with its restrictions, holds the public half of the key only.
mkdir -m 700 "$WORK/owner" && mkdir -p "$WORK/backup" "$WORK/key" "$WORK/media/bucket/driver-photos"
owner_gpg() {
    gpg --batch --quiet --homedir "$WORK/owner" --pinentry-mode loopback --passphrase "$PASSPHRASE" "$@"
}
owner_gpg --quick-gen-key backup-drill default default never 2>/dev/null
owner_gpg --armor --export >"$WORK/key/backup-public.asc"
head -c 200000 /dev/urandom >"$WORK/media/bucket/driver-photos/photo.jpg"
run_job() {
    docker run --rm --network "container:$(docker compose -f "$COMPOSE" ps -q db)" --user "$(id -u):$(id -g)" \
        --read-only --tmpfs /tmp:mode=1777,size=64m --cap-drop ALL --security-opt no-new-privileges \
        -v "$WORK/backup:/backup" -v "$WORK/media:/media:ro" -v "$WORK/key:/backup-key:ro" \
        -e ANPFUEL_DATABASE_URL=postgres://anpfuel:anpfuel@127.0.0.1:5432/anpfuel \
        -e BACKUP_DIR=/backup -e MEDIA_DIR=/media -e BACKUP_KEY=/backup-key/backup-public.asc -e KEEP_DAILY=7 -e KEEP_WEEKLY=4 \
        --entrypoint bash "$JOB_IMAGE" -c "$1" >/dev/null
}
JOB_IMAGE="$(sed -n 's/^ *"image": "\(.*\)",$/\1/p' infra/k8s/staging/daily-backup-cronjob.yaml)"
DAILY_SCRIPT="$(python3 -c "import json; print(json.load(open('infra/k8s/staging/daily-backup-cronjob.yaml'))['spec']['jobTemplate']['spec']['template']['spec']['containers'][0]['command'][2])")"
# shellcheck disable=SC2016
RELEASE_SCRIPT="$(bash -c '. infra/deploy/agent/runtime/k8s.sh; runtime_kubectl() { cat >&3; }; runtime_wait_job() { :; }
    runtime_backup ns job image secret /backup pre-drill sha 60 3>&1' | sed -n '/^            - |$/,/^          volumeMounts:$/{//!s/^ \{14\}//p}')"
if run_job "$DAILY_SCRIPT" && run_job "$RELEASE_SCRIPT" \
    && [[ "$(sha256sum "$WORK/backup/pre-drill.dump.gpg" | cut -d' ' -f1)" == "$(cat "$WORK/backup/pre-drill.dump.gpg.sha256")" ]] \
    && (cd "$WORK"/backup/daily-* && sha256sum --check --quiet SHA256SUMS); then
    pass "both jobs write verified encrypted copies"
else
    fail "both jobs write verified encrypted copies"
fi
if [[ -z "$(find "$WORK/backup" -type f ! -name '*.gpg' ! -name '*.sha256' ! -name SHA256SUMS)" ]] \
    && ! grep -rqa PGDMP "$WORK/backup"; then
    pass "no readable copy on the disk"
else
    fail "no readable copy on the disk"
fi
owner_gpg --decrypt "$WORK"/backup/daily-*/media.tar.gpg | tar -C "$WORK" --one-top-level=restored -xf -
if cmp -s "$WORK/media/bucket/driver-photos/photo.jpg" "$WORK/restored/bucket/driver-photos/photo.jpg"; then
    pass "media archive decrypts to the stored files"
else
    fail "media archive decrypts to the stored files"
fi
n=0
for copy in "$WORK"/backup/daily-*/db.dump.gpg "$WORK/backup/pre-drill.dump.gpg"; do
    n=$((n + 1))
    WRONG=""
    psql_dev postgres "CREATE DATABASE \"$DRILL$n\"" >/dev/null
    owner_gpg --decrypt "$copy" >"$WORK/db.dump"
    docker compose -f "$COMPOSE" exec -T -e PGPASSWORD=anpfuel db \
        pg_restore -h 127.0.0.1 -U anpfuel -d "$DRILL$n" --no-owner --exit-on-error <"$WORK/db.dump" || WRONG=" pg_restore"
    check_tracking_generation "$DRILL$n" || WRONG="$WRONG tracking_generation"
    for t in $TABLES; do
        [[ "$(psql_dev anpfuel "SELECT COUNT(*) FROM $t;")" == "$(psql_dev "$DRILL$n" "SELECT COUNT(*) FROM $t;")" ]] || WRONG="$WRONG $t"
    done
    for t in $TRANSIENT; do
        [[ "$(psql_dev "$DRILL$n" "SELECT COUNT(*) FROM $t;")" == "0" ]] || WRONG="$WRONG $t"
    done
    drill_env bash infra/scripts/restore.sh drop --target-db "$DRILL$n" 2>/dev/null
    if [[ -z "$WRONG" ]]; then
        pass "$(basename "$copy" .gpg) restores after the owner decrypts it"
    else
        fail "$(basename "$copy" .gpg) restores after the owner decrypts it (wrong:$WRONG)"
    fi
done

# 8. Scrub drill fixtures from the disposable source.
scrub_fixtures

bash scripts/tests/test-restore-helpdesk.sh
echo "restore-drill: $PASS passed, $FAIL failed"
[[ "$FAIL" -eq 0 ]]
