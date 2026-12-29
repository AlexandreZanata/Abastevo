# Fiscal operations: switch, limits, health and recovery

Who runs the servers starts here. None of these controls opens issuance or
billing; those keep the gates of [issuance](../modules/fiscal-issuance.md) and
[Stripe operations](stripe-operations.md).

## Switch

**B-BR-FIS-190 / BUC-FIS-190.** Fiscal has a switch of its own, separate from
Empresas. It is closed unless somebody opens it, or the process runs in an
environment explicitly named `development`.

| `ANPFUEL_FISCAL_ENABLED` | Result |
| --- | --- |
| absent | Open only with `ANPFUEL_ENV=development` written out and Empresas on. An unnamed environment, staging and production stay closed. |
| `false` | Closed everywhere, development included. |
| `true` | Open where Empresas is on. The process refuses to start without Empresas. |
| anything else | The process refuses to start. |

Closed means:

- The panel routes under `/v1/orgs/{org_id}/fiscal/` and the signed routes
  under `/v1/fiscal/organizations/` do not exist and answer 404.
- The company context omits `features`. The panel then hides Fiscal, leaves it
  out of the search and requests nothing from it. `features` is a display
  hint: every route still checks role, capability and proof.
- The webhook exists only when isolated test billing is configured. It keeps
  recording delayed signed events, because closing a screen must not lose the
  record of a payment.
- Company closure still checks an open Fiscal subscription.

The public page is a build choice, not a server one. `npm run build` leaves out
`/fiscal/`, its files, its links and its sitemap entry. Add `-- --fiscal`, or
set `ABASTEVO_FISCAL=1`, to publish them. The release workflow passes neither.

Close it: set `false` for the API on both servers, restart, then confirm that
`POST /v1/fiscal/organizations/{org_id}/overview/read` answers 404 and that the
context answer has no `features`. Data stays as it is and needs no migration.

## Append-only history

**B-BR-FIS-191 / BUC-FIS-191.** Fiscal history is corrected by a new row, never
by changing or removing an old one. The database enforces it for every login
except the owner of the schema, from the moment
[migration 640](../../../backend/db/migrations/000640_fiscal_append_only.sql)
ends. It does not wait for an operator to apply the runtime role again.

The [runtime role](../../../infra/db/runtime-role.sql) gives the serving login
`SELECT, INSERT, UPDATE, DELETE` on each table that a later migration creates,
and the grants of a release only add. Migration 640 therefore:

1. revokes `UPDATE`, `DELETE` and `TRUNCATE`, on tables and columns, from every
   login and from `PUBLIC`, and fails if any remains;
2. replaces the single policy for all commands by one for `SELECT` and one for
   `INSERT`, so that a mistaken grant later still changes zero rows;
3. forces row security on `fiscal_stripe_events`. That provider inbox names no
   company, so the policies limit the command and not the rows.

| Relations | Allowed to the serving login |
| --- | --- |
| `org_fiscal_entries`, `org_fiscal_drafts`, `org_fiscal_cash`, `org_fiscal_schedules`, `org_fiscal_products`, `org_fiscal_clients`, `org_fiscal_client_revocations`, `org_fiscal_requests`, `fiscal_checkouts`, `fiscal_stripe_events` | Read and append |
| `org_fiscal_dps_*`, `org_fiscal_nfe_*` | Nothing. The [restricted operator](restore-fence.md) reads and appends. |
| `org_fiscal_usage` | Read, append and update. It holds counters, not history. |
| `org_fiscal_attempts` | Read, append, lock and prune expired reservations. |
| `fiscal_journal_permits` | Nothing. Administrator only. |

A migration that creates a Fiscal table must place it in one of these rows. The
test `TestFiscalHistoryRefusesChangesUnderDefaultPrivileges` fails until it
does. A later migration that rewrites history, for example a backfill, runs as
the owner and must say so in its own rule.

**Erasure exception.** No product flow erases these tables today, neither
[account erasure](../../security/retention.md) nor company closure. They hold
membership identifiers, digests, amounts and public keys, not names. Only the
schema owner can delete, in a reviewed migration or an operator transaction with
a recorded reason, after the legal retention of the record was confirmed. The
retention period of Fiscal records is an open decision for the owner and an
accountant. Do not grant `DELETE` to the serving login to implement it.

## Confirming an uncertain write

**B-BR-FIS-193** is in the [client contract](clients.md#confirm-an-operation).
[Migration 641](../../../backend/db/migrations/000641_fiscal_operation_status.sql)
adds the action to the receipt vocabulary by extending the current constraint.
A later migration that replaces `org_fiscal_requests_action_check` must keep
`operations/read`. After a restore, use this read to learn which writes the
backup lost.

## Bounded journal reads

**B-BR-FIS-192 / BUC-FIS-192.** A read that walks the journal of a company has
a limited number of places and a limited time. One company, or Fiscal as a
whole, cannot take the database connections that every other product shares.

| Limit | Value | Reason |
| --- | --- | --- |
| Journal reads at once, one company | 2 | A person and an integration can read together. |
| Journal reads at once, one API process | 6 of 18 request connections | Public reads and other companies keep the rest. |
| Wait of a company session | 2 s, before opening a connection | A short queue costs less than a refusal. |
| Wait of a signed request | 500 ms, at most 4 waiting | Its proof is only verified inside the transaction, so it waits with a connection. |
| Time of one statement | 4 s instead of 15 s | A slow statement gives the place back. |

Limited reads: `overview/read`, `report/read`, `stock/history`, `cash/read`,
`cash/movements`, `cash/history`, `cash/agenda` and `cash/compare`, by the panel
or signed. Writes, `stock/read`, `cash/terms`, drafts and the operation status
take no place. A write of the same company still waits for its reads in
progress, because both lock the company record.

A refused read answers `429 RATE_LIMITED` with `Retry-After: 2`. For a signed
request nothing ran: no charge, no counted refusal, and the same signed request
may be sent again while its timestamp is current. A statement over its time
answers `503 UNAVAILABLE`, spends the proof and counts one refusal, without a
charge.

The limits are per API process, so two servers allow twice as many. They are
constants in [the store](../../../backend/internal/modules/fiscalissuance/adapters/reads.go).
Change them only with a new measurement. `TestFiscalReadSaturation` keeps two
reads stuck and checks the third, an exact lookup and the recovery.
No sustained load test through the proxy was run yet, so 2, 6 and 4 s are
starting values and not measured capacity.

## Continuous checks

**B-BR-FIS-194 / BUC-FIS-194.** A Fiscal check that stops running is a failure.
The suites skip a check when its verifier or official package is absent, so a
green result alone proves little. [The gate](../../../scripts/fiscal-checks.py)
asks for `go`, `xmllint` and Java 21 first, runs `make test-fiscal`, and
compares every skipped test with a declared list. One more, or one less, fails.
It also compiles the code behind the `integration` and `fiscalrestore` tags.

| Where | Command | Leaves out |
| --- | --- | --- |
| Pull request, [fiscal.yml](../../../.github/workflows/fiscal.yml) | `python3 scripts/fiscal-checks.py` | The 8 schema tests and the workbook comparison, which need official packages, and the 3 service contract tests |
| Reviewed machine, before a release | `python3 scripts/fiscal-checks.py --packages` with `NFE_XSD_ZIP`, `NFSE_XSD_ZIP` and `NFSE_ANNEX_DIR` | The 3 service contract tests, which need `MT_NFE_WSDL_DIR` and `NFSE_SWAGGER_JSON` |

The independent signature verification in Java runs in both. The official
packages stay outside the workflow. Their licence to redistribute was not
confirmed, and nobody verified that the government sites answer a runner outside
Brazil. Do not add a download that is allowed to fail. The addresses and the
digests that were observed are in the
[goods](nfe-validation.md#official-snapshot) and
[service](nfse-integration.md) contracts.

The integration tests with PostGIS run in `backend.yml`. The restore drills
need two database clusters and run by hand. The workflow is not one of the
required checks of the protected branch. Making it required is a decision of
the owner of the repository.
