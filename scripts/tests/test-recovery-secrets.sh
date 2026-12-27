#!/usr/bin/env bash
# No cluster or external keyring. Only synthetic values and a throwaway recipient.
set -euo pipefail
umask 077
work=$(mktemp -d)
export GNUPGHOME="$work/gpg"
mkdir "$GNUPGHOME"
trap 'gpgconf --kill gpg-agent || true; rm -rf -- "$work"' EXIT
gpg --batch --pinentry-mode loopback --passphrase '' --quick-generate-key "Recovery drill" rsa2048 encr 1d 2>/dev/null
fingerprint=$(gpg --batch --with-colons --list-keys 2>/dev/null | awk -F: '$1=="fpr" {print $10; exit}')
tool=(python3 infra/scripts/recovery-secrets.py)
printf '%s\n' 'probe test' > "$work/expected"
fixture='{"kind":"Secret","type":"Opaque","metadata":{"name":"probe","namespace":"abastevo-temp","managedFields":[],"annotations":{"unused":"ignore"}},"data":{"test":"cHJvYmU="}}'
seal() { "${tool[@]}" seal "$work/expected" "$fingerprint" "$work/copy"; }
refuse() { if "$@" >/dev/null 2>&1; then echo "unexpected success" >&2; exit 1; fi; }
refuse seal <<< '{}'
refuse seal <<< "${fixture/test/other}"
refuse seal <<< "${fixture/cHJvYmU=/}"
printf 'probe test second\n' > "$work/expected"
refuse seal <<< "$fixture"
printf 'probe test test\n' > "$work/expected"
refuse seal <<< "$fixture"
printf 'probe\n' > "$work/expected"
refuse seal <<< "$fixture"
printf 'probe test\n' > "$work/expected"
refuse seal <<< "${fixture/probe/other}"
refuse seal <<< "${fixture/Opaque/kubernetes.io\/service-account-token}"
refuse seal <<< "${fixture/abastevo-temp/wrong}"
refuse seal <<< "${fixture/cHJvYmU=/!}"
refuse seal <<< "{\"kind\":\"List\",\"items\":[$fixture,$fixture]}"
test ! -e "$work/copy"
seal <<< "$fixture"
test "$(stat -c %a "$work/copy")" = 600
refuse seal <<< "$fixture"
"${tool[@]}" verify "$work/expected" "$work/copy"
gpg --batch --decrypt "$work/copy" 2>/dev/null | python3 -c '
import json,sys
item=json.load(sys.stdin)["items"][0]
assert item["data"]=={"test":"cHJvYmU="}
assert set(item["metadata"])=={"name","namespace"}'
printf 'extra field\n' >> "$work/expected"
refuse "${tool[@]}" verify "$work/expected" "$work/copy"
printf 'probe test additional\n' > "$work/expected"
refuse "${tool[@]}" verify "$work/expected" "$work/copy"
printf 'probe test\n' > "$work/expected"
head -c 80 "$work/copy" > "$work/broken"
refuse "${tool[@]}" verify "$work/expected" "$work/broken"
# Explicit inventories can cover several required fields and several Secrets.
printf 'probe test
other test second
' > "$work/expected"
other='{"kind":"Secret","type":"Opaque","metadata":{"name":"other","namespace":"abastevo-temp"},"data":{"test":"cHJvYmU=","second":"cHJvYmU=","optional":""}}'
"${tool[@]}" seal "$work/expected" "$fingerprint" "$work/multi" <<< "{\"kind\":\"List\",\"items\":[$fixture,$other]}"
"${tool[@]}" verify "$work/expected" "$work/multi"
printf 'probe test
other test second optional
' > "$work/expected"
refuse "${tool[@]}" verify "$work/expected" "$work/multi"
echo 'Recovery copy checks passed'
