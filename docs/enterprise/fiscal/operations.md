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

An open Fiscal also requires an explicit `ANPFUEL_CURSOR_SECRET` of
at least 32 bytes, even in development. Preserve the same value across
instances and restarts for [reference matching](settlements.md#reference-privacy).
Synthetic databases must use their own test secrets.

Closed means:

- The panel routes under `/v1/orgs/{org_id}/fiscal/` and the signed routes
  under `/v1/fiscal/organizations/` do not exist and answer 404.
- The company context omits `features` and leaves Fiscal out of the role guide.
  The panel then hides Fiscal, leaves it out of the search and requests nothing
  from it. `features` is a display hint: every route still checks role,
  capability and proof.
- The webhook exists only when isolated test billing is configured, with the
  switch open or closed. It keeps recording delayed signed events, because
  closing a screen must not lose the record of a payment.
- Company closure still checks an open Fiscal subscription.

The public page is a build choice, not a server one. `npm run build` leaves out
`/fiscal/`, its files, its links and its sitemap entry. The company guide leaves
out its Fiscal lesson. Set `ABASTEVO_FISCAL=1` for both builds to publish them.
The release workflow does not set it.

Close it: set `false` for the API on both servers and restart. Then send each
server an empty `POST /v1/orgs/{org_id}/fiscal/overview/read` without signing
in. Any well-formed UUID serves as `org_id`. A closed server answers 404
`NOT_FOUND`, an open one 400 `MALFORMED`. Do not check a signed route instead:
those also need test billing, which only development accepts, so elsewhere they
answer 404 in both states. Data stays as it is and needs no migration.

Before a real company uses Fiscal, the owner and an accountant decide how long
its records are kept
([retention schedule](../privacy-security.md#101-retention-schedule-defaults-every-period-needs-legal-validation)).
Until then use fictitious data only.

## Append-only history

**B-BR-FIS-191 / BUC-FIS-191.** Fiscal history is corrected by a new row, never
by changing or removing an old one. The database enforces it for every login
except the owner of the schema, from the moment
[migration 640](../../../backend/db/migrations/000640_fiscal_append_only.sql)
ends. It does not wait for an operator to apply the runtime role again.

The [runtime role](../../../infra/db/runtime-role.sql) gives the serving login
`SELECT, INSERT, UPDATE, DELETE` on each table that a later migration creates,
and the grants of a release only add. Migration 640 therefore:

1. takes from every login and from `PUBLIC`, on tables and columns, what the
   table below does not allow: `UPDATE`, `DELETE` and `TRUNCATE` on the history,
   every right on the seven journal tables, `DELETE` and `TRUNCATE` on
   `org_fiscal_usage`. It fails if any of them remains;
2. replaces the single policy for all commands by one for `SELECT` and one for
   `INSERT`, so that a mistaken `UPDATE` or `DELETE` grant later still changes
   zero rows of the history. Policies do not stop `TRUNCATE`: never grant it;
3. forces row security on `fiscal_stripe_events`. That provider inbox names no
   company, so the policies limit the command and not the rows.

| Relations | Allowed to the serving login |
| --- | --- |
| `org_fiscal_entries`, `org_fiscal_drafts`, `org_fiscal_cash`, `org_fiscal_schedules`, `org_fiscal_products`, `org_fiscal_clients`, `org_fiscal_client_revocations`, `org_fiscal_default_establishments`, `org_fiscal_requests`, `fiscal_checkouts`, `fiscal_checkout_resolutions`, `fiscal_stripe_events` | Read and append |
| `org_fiscal_dps_*`, `org_fiscal_nfe_*`, `org_fiscal_event_*` | Nothing. The [restricted operator](restore-fence.md) reads and appends, with grants that the administrator gives after the migrations. |
| `org_fiscal_usage` | Read, append and update. It holds counters, not history. No query removes a term. |
| `org_fiscal_documents`, `org_fiscal_document_states` | Read only. A reservation of the restricted operator appends the first. The trigger of each journal step writes the second, in the same transaction. |
| `org_fiscal_archive` | Read. The restricted operator [registers a stored document](archive.md#rules). |
| `org_fiscal_archive_holds` | Read and append |
| `org_fiscal_orders`, `org_fiscal_order_lines`, `org_fiscal_order_payments` | Read and append [commercial documents](commercial.md) |
| `org_fiscal_attempts` | Read, append, lock and prune expired reservations. |
| `org_fiscal_parties`, `org_fiscal_draft_parties` | Read and append |
| `org_fiscal_party_details` | Read and append. It holds the values of a person, so it also allows `DELETE`, and its row policy limits that to a party with an `ERASED` revision. |
| `fiscal_journal_permits` | Nothing. Administrator only. |

A migration that creates a Fiscal table must place it in one of these rows. The
test `TestFiscalHistoryRefusesChangesUnderDefaultPrivileges` fails until it
does. A later migration that rewrites history, for example a backfill, runs as
the owner and must say so in its own rule.

**Erasure exception.** One product flow erases:
[the erasure of a party](parties.md#erasure) deletes the values of a person from
`org_fiscal_party_details` and leaves a revision that says so. Nothing erases the
other tables today, neither
[account erasure](../../security/retention.md) nor company closure. They hold
membership identifiers, digests, amounts, public keys and
[product descriptions](products.md), which must not contain personal data.
`org_fiscal_clients` also keeps the identifier of the account that granted the
key, after that account is erased too. The journals hold encrypted documents,
which can name people; they stay empty while issuance is closed. Only the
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

The panel and signed clients share slots for `overview/read`, `report/read`,
`stock/history`, `cash/read`, `cash/movements`, `cash/history` and `cash/agenda`.
The panel also uses slots for `cash/compare`, `parties/list`, `journal/read`,
`accountant/income` and `accountant/ageing`. Writes, `stock/read`, `cash/terms`, drafts and the operation status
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
Keep the current limits while public reads meet the budget below. A
deployment needs its own measurements before changing any limit.

## Sustained proxy test

**B-BR-FIS-285 / BUC-FIS-285.** Rehearse a saturated company only on
disposable local PostGIS. The opt-in test uses synthetic keys and ledger
entries. Start a local API and a TLS reverse proxy on loopback, without
external forwarding. Public station search, detail and nearby use the same
runtime pool as the signed journal. Compare a public baseline with a mixed
window. Schedule both streams at constant rates from the start of their
windows. Include scheduling delays and track drops separately. Do not
hide refusals, failures or slow requests by waiting for one to finish
before scheduling the next.

Start with at least 20,000 accounts and their payments. Record the query
plan outside the measurement window. Exercise a fresh signature on every
request and prove the limit with actual journal slot refusals. Confirm
the meter counts successful requests only. Measure elapsed p50, p95 and
p99 by route, errors, pool waits and refusal cost, including statements
per refusal. Report no identifiers, private bodies or connection strings.

Use the [public read budget](../../../infra/scripts/load/run.sh) of
300 ms at p95 and the historical public guard of 1 s at p99 and strictly
less than 1% unexpected 5xx responses. Require valid successful public
responses. A missed rate or no saturation invalidates the exercise.
Numbers describe only this computer, its proxy and the synthetic test
data. They give no production capacity or release certification.

Run `GOMAXPROCS=3 bash scripts/fiscal-sustained.sh` from the repository
root with `ANPFUEL_TEST_DATABASE_URL` set privately to a disposable
loopback test database, as for the integration suite. The opt-in
`fiscalload` tag keeps the timed exercise out of ordinary integration
runs. The TLS proxy forwards only to a local test server. It preserves
the signed host. This targets the handler, database and journal limits.
It excludes edge controls and the deployed proxy configuration.

### Local reference run

On 2026-12-30 this computer used 2,000 synthetic stations, 20,000
accounts with one payment each and one shared pool of 18 connections.
The account query plan visited all 20,000 accounts, wrote 457 temporary
blocks and took 430 ms before the trial. The public stream sent 15 reads
per second for 10 seconds alone, then for 60 seconds alongside 10 fresh
signed reads per second. Times in milliseconds include scheduling delay.

| Stream | Count | p50 | p95 | p99 | Unexpected errors | Database queries per request |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Public alone | 150 | 3.2 | 14.9 | 48.0 | 0 | 1.67 |
| Public under load | 900 | 5.7 | 36.5 | 132.1 | 0 | 1.67 |
| Search under load | 300 | 6.3 | 48.0 | 132.1 | 0 | 2 |
| Detail under load | 300 | 3.9 | 27.2 | 65.3 | 0 | 1 |
| Nearby under load | 300 | 6.2 | 40.5 | 114.1 | 0 | 2 |
| Signed, accepted | 164 | 937.6 | 1633.2 | 1897.8 | 0 | 37 |
| Signed, refused with 429 | 436 | 529.5 | 657.2 | 932.0 | 0 | 29 |

The pool recorded zero waits in the baseline and 11 waits totalling
523.4 ms in the mixed window. Neither window dropped an arrival or
cancelled a pool acquisition. All 164 receipts counted once. The 436
refusals left no unpaired proof or charge. Refusals still paid for the
authorization queries. Public reads stayed inside budget, so the run
does not justify another persisted projection.

## Health

**B-BR-FIS-195 / BUC-FIS-195.** One read tells whether a Fiscal journal or test
billing waits for a person. `public.fiscal_health()`, from
[migration 662](../../../backend/db/migrations/000662_fiscal_event_health.sql),
answers eleven rows with a signal, how many cases and the age of the oldest one
in seconds. It returns no company, document, customer or provider identifier.

| Signal | One case is | What to do |
| --- | --- | --- |
| `nfe_review`, `dps_review` | A job whose three checks found no answer. It never moves alone. | Do not send again and do not use another number. Follow the [goods](nfe-recovery.md) or [service](dps-recovery.md) recovery with the same identity. |
| `event_review` | A cancellation, letter or substitution whose three lookups found no registration, or a late or unlinked one. | Do not send it again. Consult the invoice in the state portal with a fiscal reviewer, then follow the [event journal](event-journal.md#use-cases). |
| `nfe_stuck`, `dps_stuck`, `event_stuck` | A job not finished whose last step is older than 15 minutes, or that has no step. The longest planned wait is 8 minutes. | The private operator workflow stopped. Its original operator repeats the original command for the same operation; the journal decides the next step. The [operator process](#operator-process) handles model 55 and DPS in development only. |
| `billing_unmatched` | A subscription paid more than one hour ago that belongs to no reservation. | Somebody paid and has no plan. Find the event in the test account, compare its link with the [pool](stripe-operations.md), and decide on a refund there. |
| `billing_unsettled` | A completed checkout that after one hour still lacks the paid invoice, its payment or the subscription. | Send the missing events again from the provider's panel. Do not insert a row by hand. |
| `billing_overdue` | A paid term that ended more than 6 hours ago without a renewal or a cancellation. | Look at the renewal invoice. A failed payment and a lost webhook look the same here. |
| `billing_rejected` | A signed event of this product refused in the last 24 hours. | Compare the offer, the amount and the mode with the configuration. |
| `billing_abandoned` | A reservation older than one hour that nobody completed. It keeps its single-use link. | Information only, never an alert. Many of them empty the pool. |

The signals call a person. They decide no access: only the settlement rules do,
and they also check amounts, periods, refunds and disputes. An event that never
arrived for a checkout that was never recorded is invisible here; compare the
reports of the provider for that.

Read it by hand as the owner of the schema:

```sql
SELECT signal, cases, oldest_seconds FROM public.fiscal_health();
```

Nobody else may call it, including the serving login. To let the
[scheduled evaluator](../../operations/monitoring.md#scheduled-evaluator-staging)
tell about it:

1. apply [the monitoring role](../../../infra/db/monitoring-role.sql) again after
   migration 642. Migration 662 keeps that grant. It grants this one function and no Fiscal table;
2. set `ANPFUEL_FISCAL_ALERTS_ENABLED=true` in the evaluator, not in the API;
3. run it once and expect `monitoring ok` or `fiscal_attention` with the open
   signals. `eval_failed` with `rule=fiscal_attention` means that a grant is
   missing, the owner of the function lacks `BYPASSRLS`, or the evaluator is of a
   release whose signals differ from the migration.

Every table behind it forces row security. An owner that cannot bypass it would
see no company, so the function refuses to answer instead of answering zero.

## Operator process

**B-BR-FIS-240 / BUC-FIS-240 — A separate command.** Only
[`fiscal-operator`](../../../backend/cmd/fiscal-operator/main.go) moves a
private journal by itself, and only for a synthetic company of a development
database. It does nothing unless all three switches below have the exact value.
Its database, its authority and its exchange must be literal loopback
addresses; no setting names another host. It is not in the server image. No
command of that image contains an exchange, a signing credential or the
composition that gives them to a journal worker, and a worker without them
refuses to sign or submit. `TestServingBinariesCannotSubmit` reads the image
recipe and the build graph of each of its commands.

**B-BR-FIS-241 / BUC-FIS-241 — Bounded polling.** One process serves one
company. Every 5 seconds it reads at most 20 open attempts of each journal,
after a cursor, so one attempt that keeps failing cannot hide the others. It
takes one step per ready attempt, for at most 30 seconds, while it holds a
lease of that attempt. The lease is a session lock of PostgreSQL and ends with
the connection. The journal revision still decides between two processes. The
log has counts and the name of the journal, never a company, person, document,
number, setting or error text.

**B-BR-FIS-242 / BUC-FIS-242 — Whose rights.** The process has no rights of
its own. Each step proves again, under the lock of the company, that the person
who reserved the document still has the account, the membership, the direct
permission and, to sign or submit, the active company and its capabilities. A
delegation is not enough. The process never reserves, abandons or reopens.

**B-BR-FIS-243 / BUC-FIS-243 — Lookup only.** A document that was already sent
has an answer somewhere. A suspended or archived company, and one without a
valid test term, may finish that lookup and nothing else: no reservation,
signature, submission, abandonment or reopening. The person still needs the
membership and the permission, and the login still needs the permit. A closed
company has no path here.

### Activation

Nothing in the product reserves a synthetic document today: only the
integration tests call `Reserve`. Until a screen or a command does, the process
finds an empty list in any other database.

1. Create the synthetic credential in an empty directory. The issuer is the
   invented identifier of the development company. The script calls OpenSSL and
   nothing else; the certificate lasts 30 days and its revocation list 7.

   ```sh
   backend/cmd/fiscal-operator/synthetic-credential.sh "$KEY_DIR" ZZTEST00000101
   ```

   The two `*-vault.key` files open the sealed journal. A new directory cannot
   read what the old one sealed.
2. Create an ordinary login, then prepare it as the owner of the schema:

   ```sh
   createuser --login --pwprompt fiscal_operator
   psql -X -v operator_login=fiscal_operator -v runtime_role=anpfuel_runtime \
     -v permit_hours=8 -v synthetic=confirmed -f infra/db/fiscal-operator-synthetic.sql
   ```

   [The script](../../../infra/db/fiscal-operator-synthetic.sql) grants the
   rights of the application, read and append on the journals, and a
   [primary permit](restore-fence.md) for at most 24 hours. It refuses a
   database with a recovery permit, because that is a restored copy.
3. Build the command and start the synthetic authority. `-outcome` is `authorized`, `rejected`,
   `late` (the reply is lost and the first lookup finds the document) or `lost`
   (nobody ever answers).

   ```sh
   (cd backend && go build -o "$BIN_DIR/fiscal-operator" ./cmd/fiscal-operator)
   "$BIN_DIR/fiscal-operator" authority -outcome authorized -listen 127.0.0.1:18080
   ```

4. Start the process in another terminal, with the settings of the table. Use
   `run -once` to visit every open attempt one time.

   ```sh
   "$BIN_DIR/fiscal-operator" run
   ```

| Setting | Value |
| --- | --- |
| `ANPFUEL_ENV` | `development` |
| `ANPFUEL_FISCAL_ENABLED` | `true` |
| `FISCAL_OPERATOR_MODE` | `synthetic-loopback` |
| `FISCAL_OPERATOR_DATABASE_URL` | The login of step 2, at `127.0.0.1` or `[::1]`. A name or a socket is refused. |
| `FISCAL_OPERATOR_ORG_ID` | The one company of this process |
| `FISCAL_OPERATOR_KEY_DIR` | The directory of step 1, readable by its owner only |
| `FISCAL_OPERATOR_EXCHANGE` | The address that step 3 printed |
| `FISCAL_OPERATOR_BILLING` | `test` requires a valid term of the signed test evidence; `disabled` is the open beta. There is no default, so a forgotten setting cannot ignore a term that ended. |

The command answers 3 when a switch is off, 2 for wrong arguments and 1 when it
refuses a setting or, with `-once`, when a step failed.

### Documents of the term

With `FISCAL_OPERATOR_BILLING=test` the term also limits the documents
([B-BR-FIS-244 and 245](../modules/fiscal-issuance.md#13-subscription-recovery-renewal-and-quota-rules)).
Only a reservation takes a place, so the process never does. The count follows
the redacted state that [migration 680](../../../backend/db/migrations/000680_fiscal_documents.sql)
copies from each journal step. It has no backfill: an attempt recorded before
it appears at its next step, and no journal outside a test has one. Nobody edits
the count. If it looks wrong, compare it with the journal as the owner of the
schema; zero rows is the right answer:

```sql
WITH journal AS (
 SELECT DISTINCT ON (org_id,operation_id) org_id,operation_id,stage FROM (
  SELECT org_id,operation_id,revision,stage FROM org_fiscal_nfe_steps
  UNION ALL SELECT org_id,operation_id,revision,stage FROM org_fiscal_dps_steps) s
 ORDER BY org_id,operation_id,revision DESC
), copy AS (
 SELECT DISTINCT ON (org_id,operation_id) org_id,operation_id,state FROM org_fiscal_document_states
 ORDER BY org_id,operation_id,revision DESC
)
SELECT operation_id,stage,state FROM journal FULL JOIN copy USING(org_id,operation_id)
WHERE state IS DISTINCT FROM CASE WHEN stage IN ('RESERVED','SIGNING','SIGNED') THEN 'PREPARING'
 WHEN stage IN ('SENDING','CHECKING','UNCERTAIN') THEN 'SENT' ELSE stage END;
```

The panel shows the same copy as counts, under
[B-BR-FIS-246](../modules/fiscal-issuance.md#13-subscription-recovery-renewal-and-quota-rules):
the state of each kind, the start of the longest wait and the use of the term.
It names no document. To find the attempt behind a count, the owner of the
schema uses the query above without its last condition.

### Stop and incident

| Count | Meaning | What to do |
| --- | --- | --- |
| `waiting` | The next lookup is not due yet. | Nothing. |
| `busy` | Another process has the lease or won the revision. | Nothing, unless it stays: look for a second process. |
| `refused` | The person lost a right, the company is suspended or the term ended. | Expected for a document that was not sent. Restore the right. Otherwise the attempt stays open until a person [abandons](journal-outcomes.md) it. |
| `failed` | No permit, no database, another key directory or a journal that does not add up. | Check the permit first, then the key directory. Do not edit the journal. |

1. **Stop.** Send `SIGTERM` or `Ctrl+C` once. The step in progress ends first,
   within 30 seconds, and the log says `fiscal process stopped`. A process that
   was killed loses nothing: an attempt whose submission was committed is only
   looked up afterwards, never sent again.
2. **Take the rights away** when the process cannot be reached, as the owner of
   the schema. The next step of every process then fails:

   ```sql
   DELETE FROM public.fiscal_journal_permits WHERE access_mode='PRIMARY';
   ```

3. **Read [the health](#health).** `nfe_stuck` and `dps_stuck` rise 15 minutes
   after the last step of an open attempt. Each stuck attempt counts in one
   signal only.
4. **Start again** with a new permit, by step 2 of the activation, and the same
   key directory.

### Review

Three lookups without an answer end in `REVIEW`. The process then leaves the
attempt alone and `nfe_review` or `dps_review` rises. A person decides, by the
[rules of the journal](journal-outcomes.md): read the reasons, then reopen for
one more lookup, at most three times. Never send again and never use another
number for the same sale. No command or screen reopens or abandons yet:
`Reopen` and `Abandon` are operations of the journal that an approved tool must
call.

### Another journal

The process knows a journal only by the interface
[`ProcessJournal`](../../../backend/internal/modules/fiscalissuance/application/process.go):
a name, a list of open attempts and one step.

- **Model 65** shares the NF-e journal and the company document allowance.
  The model 55 worker filters by model before pagination. Model 65 needs
  its own route, policy and named worker before it can enter the process.
- **Events** recheck the issuing establishment against the original draft.
  They need a list query like
  [`FiscalDueNFe`](../../../backend/db/queries/fiscal/process.sql), a `Recover`
  that cannot submit, and a permit family.
- A new step table needs the trigger `org_fiscal_document_state`, with its kind.
  The tables of the NF-e already have it, for both models. Its `Reserve` calls
  `reserveDocument`, like the two journals of today.
- Each new journal enters the composition of
  [the process](../../../backend/internal/modules/fiscalissuance/adapters/process/process.go)
  and `fiscal_health()`.

## After a restore

**B-BR-FIS-196 / BUC-FIS-196.** A restored copy is an older truth. It accepts
an integration key that its company already revoked, and it does not know the
last writes, payments and refunds. Fiscal therefore opens after the rest of the
platform, and only when each step below has a result. The general steps are in
the [recovery runbook](../../operations/recovery.md). Issuance stays closed
under the [restore fence](restore-fence.md), whatever happens here.

1. **Keep it closed.** Set `ANPFUEL_FISCAL_ENABLED=false` on every API that can
   reach the copy, and confirm the 404 of [the switch](#switch). Keep the sales
   switch of the [test billing](stripe-operations.md#receiver-configuration)
   off too. The old side must not answer: a write accepted there is lost.
2. **Write down the instant of the snapshot.** It is the start of the dump, not
   its end nor the date of the file. Everything after it is in question.
3. **End every integration grant.** The copy cannot say which grants were
   revoked later, so end all of them. As the owner of the schema, with a UUID
   that identifies you in the audit:

   ```sh
   psql -X -v operator_id="$OPERATOR_ID" -v fiscal_closed=confirmed -f infra/db/fiscal-revoke-clients.sql
   ```

   It prints how many it ended; a second run prints 0. The history stays. Tell
   each company to grant a new key in the panel after step 6. If a trusted
   later list of revocations exists outside the copy, it can replace this step
   only when it is complete.
4. **Bring the billing up to date.** In the test account of the provider, list
   every event type of the [receiver](stripe-operations.md#acceptance-and-shutdown)
   since the snapshot, `checkout.session.expired` included, and send them again to
   the webhook, which records them while Fiscal is closed. Without an expiry, an
   abandoned reservation stays in review and blocks a new checkout and the
   closure of the company. Never insert a row by
   hand. A payment link used after the snapshot looks free in the copy, so
   compare the [pool](stripe-operations.md#migration-recovery-and-capacity)
   before opening sales. A lost refund or dispute leaves paid access open.
5. **Read [the health](#health).** `billing_unmatched`, `billing_unsettled` and
   `billing_rejected` must be zero or explained. `nfe_*` and `dps_*` cases stay
   for the fence; never send again from here.
6. **Open and find the lost writes.** Set the switch to `true`, let the
   companies grant new keys, and ask each integration to confirm the operations
   it sent since shortly before the snapshot with
   [`operations/read`](clients.md#confirm-an-operation). `NOT_RECORDED` means
   that the backup lost the write: send it again **with the same operation
   identifier**. `RECORDED` needs nothing. For what a person typed, the company
   compares the last entries on the panel with its own papers.
7. **Repeat the erasures.** As soon as step 6 opens the panel, have each
   company erase again the [customers and suppliers](parties.md#erasure) it
   erased after the snapshot. The copy holds those people again and has no
   record of the erasure. If the old side can still be read, an administrator
   that bypasses row security finds the identifiers there:

   ```sql
   SELECT org_id, party_id, recorded_at FROM org_fiscal_parties WHERE state='ERASED' ORDER BY recorded_at;
   ```

   Without it, ask each company. No ledger of erasures is kept outside the
   database yet; it is [required before real data](parties.md#erasure).
8. **Record** the instant of the snapshot, the last write known of the old side,
   how long each step took and what each company had to repeat.

Used request proofs that the copy lacks do not reopen a door: a signed request
is valid for one minute around its timestamp, and step 3 ended its key.

## Restore drill

**B-BR-FIS-197 / BUC-FIS-197.** Before anybody trusts a backup of Fiscal, a
second server rebuilds from it without any help from the first.
[The drill](../../../scripts/fiscal-restore-drill.py) does it with synthetic data:

```sh
python3 scripts/fiscal-restore-drill.py
```

It needs Docker with the image `postgis/postgis:18-3.6` already present, Go and
GnuPG. It downloads nothing, uses the loopback only and removes everything at
the end, also after a failure.

1. A first PostGIS server fills the signed ledger, one goods journal and one
   service journal through the product. It is dumped with the exclusions of
   [backup.sh](../../../infra/scripts/backup.sh) while it runs, encrypted to a
   public key, and works on: one more write and one revoked grant.
2. The server and its disk are destroyed. The new one starts afterwards.
3. The copy must match its checksums, hold no clear data, refuse to open
   without the private half and refuse a damaged byte. The keys of the document
   journals come from a separate encrypted file, never from the copy.
4. Every row of every table equals the source, the transient tables and the
   journal permits are empty, and each sealed document opens with the recovered
   key and with no other. The new login reads the ledger and no journal.
5. The stale copy accepts the revoked key and lacks the last write. This is the
   reason for [the steps after a restore](#after-a-restore).
6. Those steps run: every grant ends, a new key confirms the old write, repeats
   the lost one under its original identifier, and [the health](#health) is clean.

The drill prints the seconds of each step and the lost window. These times show
that the steps work, not how long a real recovery takes. Both servers are
containers on one computer, the copy crosses no network, the database is almost
empty, and no person has to be called. The lost window is the choice of the
drill. With one copy a day the real one is up to a day. The new key is recorded
by the owner of the database, because the drill has no session of a company.

Still open before hosted use: the same run on another
physical host with the real size, keys held by the owner, and the reconciliation
with the provider. The [lost submission](nfe-recovery.md#storage-and-restore-drill)
has its own drill.

## Continuous checks

**B-BR-FIS-194 / BUC-FIS-194.** A Fiscal check that stops running is a failure.
The suites skip a check when its verifier or official package is absent, so a
green result alone proves little. [The gate](../../../scripts/fiscal-checks.py)
asks for `go`, `xmllint` and Java 21 first, runs `make test-fiscal`, and
compares every skipped test with a declared list. One more, or one less, fails.
It also compiles the code behind the `integration` and `fiscalrestore` tags.

| Where | Command | Leaves out |
| --- | --- | --- |
| Pull request, [fiscal.yml](../../../.github/workflows/fiscal.yml) | `python3 scripts/fiscal-checks.py` | The 12 schema tests and the workbook comparison, which need official packages, and the 3 service contract tests |
| Reviewed machine, before a release | `python3 scripts/fiscal-checks.py --packages` with `NFE_XSD_ZIP`, `NFSE_XSD_ZIP` and `NFSE_ANNEX_DIR` | The 3 service contract tests, which need `MT_NFE_WSDL_DIR` and `NFSE_SWAGGER_JSON` |

The independent signature verification in Java runs in both. The official
packages stay outside the workflow. Their licence to redistribute was not
confirmed, and nobody verified that the government sites answer a runner outside
Brazil. Do not add a download that is allowed to fail. The addresses and the
digests that were observed are in the
[goods](nfe-validation.md#official-snapshot) and
[service](nfse-integration.md) contracts.

The integration tests with PostGIS run in `backend.yml`, and the browser tests
with the real API in the `fiscal` leg of `panels.yml`. The restore drills
need two database clusters and run by hand ([restore drill](#restore-drill)). The workflow is not one of the
required checks of the protected branch. Making it required is a decision of
the owner of the repository.
