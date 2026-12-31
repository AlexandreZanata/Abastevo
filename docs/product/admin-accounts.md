# Account directory and time-limited Premium

## Rules and use cases

- B-BR-ADM-13 / BUC-ADM-13. The owner can browse every account, including suspended accounts and deleted tombstones. An employee with `accounts.read` must search for one: a request without `q` answers 400, whatever the other filters. The directory is sorted by creation time and UUID descending. Page size is 1–100 (default 20). Signed continuation cursors are scoped to the search and filters. Optional search requires at least three characters and matches a UUID, alias prefix, display-name prefix or the hash of an exact email. No raw addresses, credentials, location or provider identifiers are returned. Status and access filters combine with the search.
- B-BR-ADM-14 / BUC-ADM-14. The owner, or an employee with `accounts.benefits`, can grant Premium for 1–1,825 full 24-hour periods starting at the server clock and revoke by grant UUID with a reason. Only active accounts qualify for a new grant. Days apply to PRO only, are exclusive with end_at and cannot be null. Existing explicit end times and open grants remain supported. A replacement may specify the expected active PRO grant ID to detect stale decisions. Audit, revocation and creation share a transaction. A fresh retry with the same mutation key in the same session recovers the original result. Entitlements expire on read. A grant leaves paid subscriptions, Pauta, renewals, trust and account status unchanged.
- B-BR-ADM-15 / BUC-ADM-15. An operator can inspect accounts, grants, audit, usage, overview and the affiliate ledger from the API container using the same authenticated HTTP surface as the browser. The CLI reads a key from a pipe, opens a short-lived in-memory session, performs one operation and requests logout. It uses the normal network fence, CSRF and idempotency checks. No private key or session is written to disk or passed in a command argument. A personal key opens only what the person's [roles](backoffice.md) allow. `overview`, `affiliates` and `affiliate-set` need the owner key and answer HTTP 403 to any other.

## HTTP contract

GET `/v1/admin/accounts` accepts `q` (required for an employee, optional for the owner), `status` (active, suspended, deleted), `access` (granted, paid, none), `limit` and `cursor`. The response contains `items` and `next_cursor` (empty at the end). Account rows carry `account_id`, `alias`, optional `display_name`, `status`, `created_at`, `granted` and `paid`. Granted indicates an effective administrative tier with Premium capabilities, including CONTRIBUTOR and ENTERPRISE. Paid follows the store purchase proof on account detail. A user may have both. None excludes both. The directory is a live view and results can change during pagination.

GET `/v1/admin/accounts/{id}` includes current paid proof and grant history. POST `/v1/admin/accounts/{id}/grants` accepts `{"tier":"PRO","days":30,"reason":"Support case 1234"}`. To replace a current grant include `"replace":true` and `"replace_id":"<current-grant-uuid>"`. A replacement starts now and may shorten the previous period. Check its end time before proceeding. POST `/v1/admin/grants/{id}/revoke` accepts a reason. Use an operational reference of 10–500 characters without personal data. Audit targets the grant UUID.

## VPS operator CLI

Use a trusted administrative shell with tracing disabled, a private terminal and the running API container. The following Bash example assumes an existing Compose project whose service is named `api`. The private key comes from the operator's password manager at the hidden prompt. Supply it to the API process over standard input. Keep terminal output private and out of CI logs, tickets and command transcripts.

```bash
set +x
abastevo_admin() {
    local admin_key
    read -r -s -p 'Admin key: ' admin_key || return 1
    printf '\n' >&2
    printf '%s\n' "$admin_key" | docker compose exec -T api /ops admin "$@"
}
abastevo_admin accounts --limit 20
abastevo_admin accounts --q "${ALIAS:?set ALIAS}" --status active --access none
abastevo_admin account --account "${ACCOUNT_ID:?set ACCOUNT_ID}"
abastevo_admin grants --tier PRO --state ACTIVE
abastevo_admin grant --account "${ACCOUNT_ID:?set ACCOUNT_ID}" --days 30 --reason 'Support case 1234'
abastevo_admin grant --account "${ACCOUNT_ID:?set ACCOUNT_ID}" --days 60 --replace "${CURRENT_GRANT_ID:?set CURRENT_GRANT_ID}" --reason 'Case 1234 extension'
abastevo_admin audit --action admin.grant.create --target-id "${GRANT_ID:?set GRANT_ID}"
abastevo_admin revoke --grant "${GRANT_ID:?set GRANT_ID}" --reason 'Case 1234 correction'
abastevo_admin overview --days 30
abastevo_admin usage --days 7
abastevo_admin affiliates --live=false
unset -f abastevo_admin
```

Replace the placeholders before running. Run `/ops admin help` without a key for flags. Search by alias or UUID in the CLI. Exact email lookup remains available in the protected web interface to keep addresses out of shell history. For accounts, grants and audit repeat the same filters with `--cursor` set to `next_cursor`. For affiliates pass `next` to `--after` and keep the same live/test selection. The `affiliates` command only reads summaries.

By default the client connects to the API on 127.0.0.1 at the configured HTTP port inside its network namespace. With `--via-origin` the client uses only the configured HTTPS admin origin with normal certificate validation. Both routes respect the server's IP restrictions. The CLI sends no forwarded-address headers and follows no redirects. If a route is denied use an approved administrative network. Never widen the fence as a troubleshooting shortcut.

Each invocation uses a new session and mutation key. After any timeout, transport failure or uncertain result, inspect account detail and grant audit before trying again. Repeat creation conflicts with an active PRO grant. Replacements compare the current grant ID under the account lock. A stale replacement or a repeated revocation fails without changing the new grant. Login and logout are audited. Reads use the authenticated session and preserve the existing access controls. Grant creation, replacement and revocation record the reason and grant IDs in the append-only ledger. A session whose sign-out was not confirmed ends by itself after 30 minutes without use. To end it now, open **Equipe** in the panel with the owner key, choose **Encerrar todas as sessões** and give a reason: everybody, you included, has to sign in again. This only signs people out. If a key leaked, [replace it first](../security/incident-response.md#3-steps-for-each-case), or whoever has it signs in again.

## Affiliate administration

B-BR-ADM-16 / BUC-ADM-16. The owner can create, change or suspend a partner through the same authenticated and audited API as the admin panel. The affiliate program remains disabled. The CLI cannot enable it. While the server flag is off, the mutation returns HTTP 404 and leaves partners unchanged.

Use `abastevo affiliates` to inspect codes and revisions. Once the program is authorized and enabled on the server, the wrapper accepts the following form.

```bash
abastevo affiliate-set --account "${PARTNER_ID:?set PARTNER_ID}" --code "${CODE:?set CODE}" \
    --bps "${RATE:?set RATE}" --status "${STATUS:?set STATUS}" \
    --revision "${EXPECTED_REVISION:?set EXPECTED_REVISION}" --reason "${REFERENCE:?set REFERENCE}"
```

The container command is `/ops admin affiliate-set` with the same flags. Use the partner account UUID and the code, which is normalized to uppercase. Every flag is required. Supply the commission in basis points from 1 through 10,000 (750 means 7.5%). Set the partner status to `active` or `suspended`. Use revision 0 only for creation. For updates and suspensions use the current revision and the original owner. Pass the existing rate when only the status changes. A stale revision or owner mismatch returns HTTP 409. After an uncertain result, recheck the listing and `admin.pauta.affiliate` audit events for the account before retrying. The live/test filter applies only to the summary figures. Partner configuration is shared.
