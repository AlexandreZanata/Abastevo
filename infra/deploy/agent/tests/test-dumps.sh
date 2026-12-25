#!/usr/bin/env bash
# Sourced by test-agent.sh: which database dumps stay in the agent's directory.
# shellcheck disable=SC2154

SHA_A="${FIXTURE_OLD_SHA:0:12}"
SHA_B="abcdef012345"

echo "== dumps: 35 days, also while no release comes =="
CASE="$(new_case dumps-age)"
make_current "$CASE"
KEPT=(
    "$(old_dump "$CASE" "pre-$SHA_A" '10 days ago')"
    "$(old_dump "$CASE" "pre-$SHA_B" '839 hours ago')"
    "$(old_dump "$CASE" "pre-$SHA_A" '30 days ago' dump)"
    "$(old_dump "$CASE" activation '20 days ago')"
    "$(old_dump "$CASE" activation '34 days ago' dump)"
)
old_dump "$CASE" "pre-$SHA_B" '841 hours ago' >/dev/null
old_dump "$CASE" "pre-$SHA_A" '50 days ago' dump >/dev/null
old_dump "$CASE" activation '36 days ago' >/dev/null
old_dump "$CASE" activation '60 days ago' dump >/dev/null
# Names that neither the agent nor the activation runbook writes.
OTHERS=(pre-manual.dump.gpg activation-first.dump notes.txt "pre-$SHA_A-20260101T000000Z.dump.gpg.bak"
    "pre-$SHA_A-20260101.dump.gpg" "pre-${SHA_A}ff-20260101T000000Z.dump.gpg" "old-pre-$SHA_A-20260101T000000Z.dump"
    daily-20260101T000000Z)
for other in "${OTHERS[@]}"; do printf 'kept by hand\n' > "$CASE/backup/$other"; done
mkdir "$CASE/backup/pre-$SHA_B-20260101T000000Z.dump"
OTHERS+=("pre-$SHA_B-20260101T000000Z.dump")
find "$CASE/backup" -mindepth 1 -exec touch -d '300 days ago' {} +
expect_success "a plan without permission to apply" run_agent "$CASE"
assert_eq "a plan alone removes no dump" "$(find "$CASE/backup" -name '*.sha256' | wc -l)" "9"
expect_success "a run without a new release" run_agent_apply "$CASE"
assert_dumps "dumps of over 35 days left" "$CASE" "${KEPT[@]}" "${OTHERS[@]}"
assert_absent "a run without a new release makes no cluster call" "$CASE/kubectl.log"

echo "== dumps: the newest whole one stays after a quiet month =="
CASE="$(new_case dumps-quiet)"
make_current "$CASE"
NEWEST="$(old_dump "$CASE" "pre-$SHA_A" '40 days ago')"
old_dump "$CASE" "pre-$SHA_A" '41 days ago' >/dev/null
old_dump "$CASE" activation '42 days ago' >/dev/null
# A Job that ended in the middle left a dump without its checksum.
rm "$CASE/backup/$(old_dump "$CASE" "pre-$SHA_B" '39 days ago').sha256"
expect_success "a run after a quiet month" run_agent_apply "$CASE"
assert_dumps "the newest whole dump stays" "$CASE" "$NEWEST"
expect_success "the next run" run_agent_apply "$CASE"
assert_dumps "the next run keeps it too" "$CASE" "$NEWEST"

CASE="$(new_case dumps-quiet-activation)"
make_current "$CASE"
NEWEST="$(old_dump "$CASE" activation '40 days ago')"
RELEASE="$(old_dump "$CASE" "pre-$SHA_A" '45 days ago')"
old_dump "$CASE" activation '46 days ago' >/dev/null
old_dump "$CASE" "pre-$SHA_B" '47 days ago' >/dev/null
expect_success "a quiet month after an activation" run_agent_apply "$CASE"
assert_dumps "the newest dump and the newest of a release stay" "$CASE" "$NEWEST" "$RELEASE"

echo "== dumps: a refused release does not stop the 35 days =="
CASE="$(new_case dumps-rejected)"
make_current_old "$CASE"
prepare_landing "$CASE" 1
KUBECTL_FAIL_ROLE=migrate expect_failure "a release is refused after its dump" run_agent_apply "$CASE"
NEWEST="$(find "$CASE/backup" -name 'pre-*.dump.gpg' -printf '%f\n')"
old_dump "$CASE" "pre-$SHA_A" '36 days ago' >/dev/null
expect_success "the refused release is skipped" run_agent_apply "$CASE"
assert_dumps "the old dump left meanwhile" "$CASE" "$NEWEST"

echo "== dumps: the count is of releases only =="
CASE="$(new_case dumps-count)"
make_current "$CASE"
KEPT=()
for days in 1 2 3 4 5 6 7; do KEPT+=("$(old_dump "$CASE" "pre-$SHA_A" "$days days ago")"); done
old_dump "$CASE" "pre-$SHA_A" '8 days ago' >/dev/null
for days in 1 9 10; do KEPT+=("$(old_dump "$CASE" activation "$days days ago")"); done
expect_success "a run with one dump too many" run_agent_apply "$CASE"
assert_dumps "activation dumps take no place of a release" "$CASE" "${KEPT[@]}"
KEPT+=("$(old_dump "$CASE" "pre-$SHA_A" '8 days ago')")
ABASTEVO_BACKUP_KEEP=many expect_success "a limit that is no number" run_agent_apply "$CASE"
assert_dumps "a limit that is no number removes nothing" "$CASE" "${KEPT[@]}"
