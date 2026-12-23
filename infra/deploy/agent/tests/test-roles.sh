#!/usr/bin/env bash
# Sourced by test-agent.sh: the two roles of a server, with its fixtures.
# shellcheck disable=SC2154

# What the sync copies from the other server: its current.json.
make_primary_state() {
    local dir="$1" sha="${2:-$FIXTURE_SHA}"
    jq --arg sha "$sha" '{schema: "abastevo-deploy-current-v1", sha: $sha, images, landing_sha256, migrations_max,
        schema_min_supported, applied_at: "2026-12-22T00:00:00Z"}' \
        "$dir/artifact/release-manifest.json" > "$dir/primary-current.json"
}

run_follower() {
    local dir="$1"
    ABASTEVO_ROLE=follower ABASTEVO_PRIMARY_STATE="$dir/primary-current.json" \
        KUBECTL_SCHEMA_SERVER="${KUBECTL_SCHEMA_SERVER:-t|3}" run_agent_apply "$@"
}

new_follower() {
    CASE="$(new_case "$1")"
    make_current_old "$CASE"
    prepare_landing "$CASE" 1
    make_primary_state "$CASE"
}

assert_nothing_decided() {
    local name="$1" dir="$2"
    assert_eq "$name keeps the release" "$(jq -r .sha "$dir/state/current.json")" "$FIXTURE_OLD_SHA"
    assert_absent "$name leaves no rejection" "$dir/state/checked.json"
    assert_absent "$name leaves no journal" "$dir/state/inflight.json"
    assert_eq "$name changes no image" "$(sed -n '/set image/p' "$dir/kubectl.log" 2>/dev/null | wc -l)" "0"
    assert_no_job_role "$name makes no backup" "$dir" backup
    assert_no_job_role "$name runs no migration" "$dir" migrate
}

echo "== role: a server alone is the primary and asks for the moving tag =="
new_follower role-default
expect_success "the default role deploys" run_agent_apply "$CASE"
assert_eq "the default role asks for the moving tag" "$(sort -u "$CASE/oras-refs")" \
    "ghcr.io/alexandrezanata/abastevo-release:staging"
new_follower role-unknown
ABASTEVO_ROLE=standby expect_failure "an unknown role is refused" run_agent_apply "$CASE"
assert_absent "an unknown role asks for no release" "$CASE/oras-refs"

echo "== role: a follower installs what the primary runs =="
new_follower follower-deploys
expect_success "the follower deploys" run_follower "$CASE"
assert_eq "the follower asks for the primary's release" "$(sort -u "$CASE/oras-refs")" \
    "ghcr.io/alexandrezanata/abastevo-release:sha-$FIXTURE_SHA"
assert_eq "the follower records the release" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_SHA"
assert_eq "the follower sets the images" "$(grep -c 'set image' "$CASE/kubectl.log")" "1"
assert_eq "the follower switches the landing" "$(readlink "$CASE/landing/current")" "releases/$FIXTURE_SHA"
assert_file "the follower reads its schema" "$(job_yaml_for_role "$CASE" schema)"
assert_no_job_role "the follower makes no backup" "$CASE" backup
assert_no_job_role "the follower runs no migration" "$CASE" migrate
assert_absent "the follower closes its journal" "$CASE/state/inflight.json"
rm "$CASE/kubectl.log"
expect_success "the follower rests on the same release" run_follower "$CASE"
assert_absent "an unchanged follower makes no cluster call" "$CASE/kubectl.log"

echo "== role: a late standby delays the release, never rejects it =="
new_follower follower-waits
KUBECTL_SCHEMA_DB=000131 expect_success "the follower waits for the migrations" run_follower "$CASE"
assert_nothing_decided "a wait for migrations" "$CASE"
assert_eq "the wait is named" "$(grep -c 'waiting for the standby: schema 000131, the release needs 000132' "$CASE/stderr.log" || true)" "1"
for age in 300 ""; do
    KUBECTL_SCHEMA_SERVER="t|$age" expect_success "the follower waits for fresh data (${age:-no} seconds)" run_follower "$CASE"
    assert_nothing_decided "a wait for data of ${age:-no} seconds" "$CASE"
done
KUBECTL_FAIL_ROLE=schema expect_success "the follower waits for a database that is away" run_follower "$CASE"
assert_nothing_decided "a wait for the database" "$CASE"
# Two clocks: the last transaction can look some seconds younger than now.
KUBECTL_SCHEMA_SERVER="t|-2" expect_success "the follower deploys after the wait" run_follower "$CASE"
assert_eq "the wait ends with the release" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_SHA"
new_follower follower-resumes
KUBECTL_KILL_POINT=rollout expect_failure "the follower is interrupted" run_follower "$CASE"
make_primary_state "$CASE" 2222222222222222222222222222222222222222
rm "$CASE/oras-refs"
KUBECTL_SCHEMA_DB=000131 expect_success "an interrupted follower waits too" run_follower "$CASE"
assert_file "a wait keeps the journal of the interrupted run" "$CASE/state/inflight.json"
expect_success "the interrupted follower resumes" run_follower "$CASE"
assert_eq "the journal decides the release" "$(sort -u "$CASE/oras-refs")" \
    "ghcr.io/alexandrezanata/abastevo-release:sha-$FIXTURE_SHA"
assert_absent "the resumed follower closes its journal" "$CASE/state/inflight.json"

echo "== role: the role must match the database =="
new_follower follower-promoted
KUBECTL_SCHEMA_SERVER="f|" expect_failure "a follower with a primary database is refused" run_follower "$CASE"
assert_nothing_decided "a promoted follower" "$CASE"
expect_success "the same release installs after the role changed" run_agent_apply "$CASE"
assert_file "the new primary makes the backup" "$(job_yaml_for_role "$CASE" backup)"
assert_file "the new primary runs the migration" "$(job_yaml_for_role "$CASE" migrate)"
new_follower primary-demoted
KUBECTL_SCHEMA_SERVER="t|3" expect_failure "a primary with a standby database is refused" run_agent_apply "$CASE"
assert_nothing_decided "a demoted primary" "$CASE"
assert_eq "the refusal names the role" "$(grep -c 'ERROR: ABASTEVO_ROLE is primary, but the database is a standby' "$CASE/stderr.log" || true)" "1"
expect_success "the same release installs on the new follower" run_follower "$CASE"
new_follower role-unread
KUBECTL_SCHEMA_SERVER="no answer" expect_failure "a server that hides its role is refused" run_agent_apply "$CASE"
assert_no_job_role "an unknown database runs no migration" "$CASE" migrate

new_follower primary-database-away
KUBECTL_FAIL_ROLE=schema expect_failure "a primary without its database fails" run_agent_apply "$CASE"
assert_file "a primary without its database rejects the release" "$CASE/state/checked.json"

echo "== role: a follower without a readable primary state does nothing =="
for state in missing empty truncated foreign; do
    new_follower "follower-state-$state"
    case "$state" in
        missing) rm "$CASE/primary-current.json" ;;
        empty) : > "$CASE/primary-current.json" ;;
        truncated) printf '{"schema":"abastevo-deploy-current-v1","sha":"111' > "$CASE/primary-current.json" ;;
        foreign) printf '{"schema":"abastevo-deploy-current-v1","sha":"staging"}\n' > "$CASE/primary-current.json" ;;
    esac
    expect_failure "$state primary state refused" run_follower "$CASE"
    assert_absent "$state primary state asks for no release" "$CASE/oras-refs"
    assert_nothing_decided "$state primary state" "$CASE"
done
new_follower follower-unset
ABASTEVO_ROLE=follower expect_failure "a follower needs the path of the primary state" run_agent_apply "$CASE"

echo "== role: operator commands of a follower =="
new_follower follower-recheck
KUBECTL_ROLLOUT_FAIL=1 expect_failure "a release fails on the follower" run_follower "$CASE"
assert_file "a failed release is rejected here too" "$CASE/state/checked.json"
rm "$CASE/state/undo-requested" "$CASE/undo-requested" 2>/dev/null || true
expect_failure "a follower rechecks only the primary's release" run_follower "$CASE" plan --recheck "$FIXTURE_OLD_SHA"
expect_success "a follower rechecks the primary's release" run_follower "$CASE" plan --recheck "$FIXTURE_SHA"
assert_eq "the recheck installs it" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_SHA"
new_follower follower-baseline
rm "$CASE/primary-current.json" "$CASE/state/current.json"
ABASTEVO_ROLE=follower ABASTEVO_PRIMARY_STATE="$CASE/primary-current.json" KUBECTL_SCHEMA_SERVER="t|3" \
    expect_success "a follower takes a baseline before the first sync" run_agent_baseline "$CASE"
assert_eq "the baseline reads the version of a standby" "$(jq -r .migrations_max "$CASE/state/current.json")" "000139"

echo "== role: the smoke asks its own server =="
new_follower smoke-local
ABASTEVO_SMOKE_BASE_URL=http://127.0.0.1:8081 expect_success "the smoke accepts the address of its own server" run_follower "$CASE"
assert_eq "no smoke request leaves the server" "$(grep -vc '^http://127.0.0.1:8081/' "$CASE/smoke-urls" || true)" "0"

echo "== role: a follower keeps no copy of the generated pages =="
new_follower smoke-no-portal
SMOKE_MODE=no-portal expect_success "the follower deploys without the generated pages" run_follower "$CASE"
assert_eq "the follower without the pages records the release" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_SHA"
assert_eq "the follower still asks its API for data" "$(grep -c '/v1/stations?limit=1' "$CASE/smoke-urls")" "2"
new_follower smoke-primary-portal
SMOKE_MODE=no-portal expect_failure "a primary must have the generated pages" run_agent_apply "$CASE"
new_follower smoke-follower-api
SMOKE_MODE=fail expect_failure "a follower with a silent API is undone" run_follower "$CASE"
assert_eq "the refused follower keeps its release" "$(jq -r .sha "$CASE/state/current.json")" "$FIXTURE_OLD_SHA"
