# Backend

Go modular monolith behind the Abastevo Android app, the static landing/portal,
the admin panel (`admin-web/`) and the company web app (`business-web/`). It
owns the public `/v1` API, background jobs, the schema and the operator CLI;
not the Android code, the web builds or the Rust preparers
(`tools/station-prep/`), which it only invokes as trusted binaries. Stack: Go
`go1.27.5` (`go.mod` toolchain), net/http + chi, pgx, sqlc, slog, PostgreSQL 18
+ PostGIS 3.6, private S3-compatible storage.

## Layout

| Path | Contents |
|------|----------|
| `cmd/api` | Public HTTP process (`/v1`, `/health/live`, `/health/ready`). Never runs DDL. |
| `cmd/worker` | Background-job process over the PostgreSQL queue (dispatchers, schedules, source imports). |
| `cmd/migrate` | One-shot migrator: applies the embedded chain with a lock/checksum ledger. |
| `cmd/ops` | Restricted operator CLI (shipped as `/ops` in the api image); every command is audited. |
| `cmd/station-*` | Offline official-data tools: `station-sync` (daily registry refresh), `station-load`, `station-prices`, `station-locate`, `station-review`, `station-discover`. |
| `cmd/map*`, `cmd/portal*`, `cmd/charging-catalog` | Map overlay/distribution signing and verification, static portal generation/verification/promotion, EV catalog review. |
| `cmd/e2e`, `internal/e2e` | Product journeys with simulated providers, run by `cmd/api` tests or against a stack that you start ([testing](../docs/backend/testing.md#product-journeys)). |
| `internal/modules/<module>/` | One bounded context each: `domain/` (pure rules), `application/` (use cases and ports), `adapters/` (sqlc/pgx stores, `http/` handlers, jobs). |
| `internal/platform/` | Shared infrastructure: `config`, `database`, `migrate`, `httpserver`/`httpapi`, `jobs`, `telemetry`, `health`, `apicontract` (OpenAPI and golden-vector tests), `runtimegrants`, and the enterprise plane (`orgapi`, `orgquota`, `orgtest`, `enterprisesuite`). |
| `db/migrations/` | Embedded, append-only SQL chain plus `schema_min_supported` (release compatibility floor). |
| `db/queries/<owner>/` | sqlc query files and the committed generated package for one owning module (`sqlc.yaml`). |
| `db/seeds/` | Idempotent dev/staging data; never part of the migration chain. |
| `db/templates/organization_private.sql` | Template for new private organization tables (forced RLS, root FKs, grants). |
| `testdata/` | Load seed, e2e rehearsal and forum source fixtures (synthetic only). |
| `tools/staging-*` | Narrow staging fixtures/repairs; never run against production. |

Module groups (names under `internal/modules/`):

- Public and community: `directory` (canonical stations), `official` (ANP
  revisions), `quality`, `charging`, `mapdata`, `mapdist`, `exploration`,
  `community`, `trust`, `review`, `forum`, `feedback`, `moderation`, `safety`,
  `metrics`, `alerts`.
- Accounts and personal data: `identity` (proof-of-possession profile),
  `account`, `contributor`, `evidence` (private photo uploads), `privacy`,
  `cloudsync`, `driver`, `ledger`, `payments`, `subscription`, `entitlement`.
- Operators: `admin`, `staff`.
- Abastevo Empresas (private organizations): `organization`, `membership`,
  `orgaccess`, `companysession`, `orgcapability`, `orgaudit`, `orgevent`,
  `orgsync`, `orgtime`, `orgvalue`, `orgmedia`, `orgnotify`, `orgexport`,
  `orgamend`, `fleet`, `fueling`, `expense`, `budget`, `trip`, `tracking`,
  `maintenance`, `document`, `stationprofile`, `enterpriseexport`; `kernel` is
  the shared value kernel.

## Run locally

```sh
docker compose -f infra/compose.dev.yml up -d db   # PostGIS on 127.0.0.1:5434 (repo root)
cd backend
go run ./cmd/migrate
go run ./cmd/api      # :8080; development defaults to the loopback compose DB
go run ./cmd/worker
```

`backend/.env.example` documents the local keys. For the Android map-probe
build talking to a local API (`./gradlew :app:assembleMapProbe
-PmapApiLocalProof=true`, `adb reverse tcp:18080 tcp:18080`), development
alone accepts a loopback `host:port` canonical host:

```sh
ANPFUEL_ENV=development ANPFUEL_HTTP_ADDR=127.0.0.1:18080 \
ANPFUEL_CANONICAL_HOST=127.0.0.1:18080 ANPFUEL_FORUM_ENABLED=true go run ./cmd/api
```

For offline Android UI instrumentation, compile both debug APKs with
`-PapiLocalTlsProof=true` and run them in an isolated emulator. This selects
`https://127.0.0.1:18443` for the shared API origin, including clients which
require HTTPS at startup. No listener is needed to exercise local screens.
It takes precedence over the HTTP map probe in debug only. Certificate checks
are unchanged. Default builds and release builds retain the configured origin.

Images: `docker build -f infra/docker/Dockerfile --target <api|worker|migrate|station-load> .`
from the repository root (static binaries on distroless, user 65532; the worker
image also carries the Rust preparers).

## Test

| Scope | Command |
|-------|---------|
| Unit | `cd backend && go test ./...` |
| Fast gate, no DB | `bash scripts/check-backend-fast.sh` (gofmt, build, vet, unit, staticcheck, `sqlc vet`/`sqlc diff`, OpenAPI lint, secret scans) then `cd backend && govulncheck ./...` |
| Change-aware gate | `make quick-verify` (the required `Quick verification` check) |
| Contracts | `cd backend && go test -count=1 ./internal/platform/apicontract` |
| Integration | see below; real PostGIS, race detector |
| Full local matrix | `make test-local-backend` (`scripts/tests/test-local-backend.sh`) |
| Local TLS edge | `ANPFUEL_LOCAL_API_URL=http://<loopback-or-private-ip>:<port> make test-local-edge` |

Integration tests against a disposable PostGIS (from the repository root):

```sh
cargo +1.99.0 build --locked --manifest-path tools/station-prep/Cargo.toml \
  --bin prepare_registry --bin prepare_quality --bin prepare_sanctions \
  --bin prepare_fine_history --bin prepare_enforcement --target-dir /tmp/abastevo-rust
R=/tmp/abastevo-rust/debug
chmod 755 $R/prepare_registry $R/prepare_quality $R/prepare_sanctions $R/prepare_fine_history $R/prepare_enforcement
export ANPFUEL_TEST_PREPARER_PATH=$R/prepare_registry
export ANPFUEL_TEST_QUALITY_PREPARER_PATH=$R/prepare_quality
export ANPFUEL_TEST_SANCTIONS_PREPARER_PATH=$R/prepare_sanctions
export ANPFUEL_TEST_FINE_HISTORY_PREPARER_PATH=$R/prepare_fine_history
export ANPFUEL_TEST_ENFORCEMENT_PREPARER_PATH=$R/prepare_enforcement
docker compose -f infra/compose.dev.yml up -d db
cd backend
export ANPFUEL_TEST_DATABASE_URL='postgres://anpfuel:anpfuel@127.0.0.1:5434/anpfuel?sslmode=disable'
ANPFUEL_DATABASE_URL="$ANPFUEL_TEST_DATABASE_URL" go run ./cmd/migrate
go test -race -count=1 -tags=integration ./internal/modules/<module>/...   # or ./... (long)
```

- `ANPFUEL_TEST_DATABASE_URL` must be a disposable PostGIS reached through a
  literal `127.0.0.1` DSN; many suites refuse any other host. Suites create and
  drop their own databases and roles, so the login needs CREATEDB/CREATEROLE.
  Never point it at staging or any persistent database.
- Integration fails, never skips, when PostGIS, a preparer or storage is
  missing. Real-storage suites (`orgmedia`, evidence) also need
  `ANPFUEL_TEST_STORAGE_{ENDPOINT,BUCKET,REGION,ACCESS_KEY_ID,SECRET_ACCESS_KEY}`;
  `infra/compose.validation.yml` (unique project, `storage-init`) provides them.
- The preparer binaries must not be group/world-writable (the trusted bridge
  refuses them), hence the `chmod`.
- `migratetest.Apply` gives a test its own migrated database by copying a
  template that is built once per chain of migrations; it runs the real
  migrator whenever the target is not an empty local database.
- `TestAlertFanOutUnderSeededLoad` (`./cmd/worker`) checks the plans and reads of
  the alert job on 2,000 rules. `ANPFUEL_ALERT_LOAD_RULES=50000` with `-v
  -timeout 25m` measures it: time per statement, `EXPLAIN` and Go heap.
- CI (`.github/workflows/backend.yml`) splits integration into eight parallel
  legs: `organization/adapters` in 3 shards, `platform/apicontract` and
  `cmd/api` in one each and the other packages in 3, balanced by the seconds in
  `scripts/backend-integration-weights.json`. Reproduce a leg with
  `python3 scripts/backend-integration-shard.py --package ./internal/modules/organization/adapters --shard 0 --shards 3`
  or `--rest --shard 0 --shards 3`. When the legs drift apart, download the
  `integration-times-*` artifacts of a run into a directory and pass it to
  `--record`. The matrix and `SHARDED` must agree
  (`python3 scripts/tests/test-backend-integration-shard.py`).
- `.github/workflows/panels.yml` runs the browser tests of a pull request: every
  section of the company panel with synthetic data
  (`scripts/panel-browser-tests.py`), and against the real API the walk of the
  panel, the backoffice, the approved support access and the Fiscal tests
  (`scripts/panel-browser-tests.py fiscal`). The test tools are pinned by hash in
  `business-web/tests/requirements.txt`.
- `.github/workflows/sites.yml` does the same for the public site and the
  developer portal: `scripts/panel-browser-tests.py sites` after their builds,
  with the tools of `landing/tests/requirements.txt`.
- Unit tests, static checks and the vulnerability scan run once per commit, in
  `quick.yml`; `make quick-verify PART=go` is that runner.
- A push to main does not repeat a gate whose pull request passed on exactly
  the same files (`scripts/ci-verified-tree.py`). `ci-cache.yml` fills the
  build caches from main; it compiles and never stores a test result.
- `TestProductJourneys` in `cmd/api` uses every product from start to end; see
  [testing](../docs/backend/testing.md#product-journeys).
- Two suites in `cmd/api` start the real process and guard the API as a whole:
  `TestEveryContractOperationAnswersAsDocumented` calls every operation of the
  contract without credentials, and `TestPublicReadsReturnTheExpectedValues`
  compares the public reads of a known directory with reviewed answers
  (`ANPFUEL_EXPECTED_READS_WRITE=1` rewrites them; review the difference).
- Before a release, `python3 scripts/api-parity.py --reference URL --candidate URL`
  compares every anonymous read of the live version with the new one, each on
  its own copy of the same backup. Any difference fails.
- Use `-count=1` after editing OpenAPI files or vectors: the Go test cache does
  not track them. `go test -run '^$'` only compiles and is never test evidence.
- `ANPFUEL_TEST_RUNTIME_GRANTS=script` reruns the orgtest suites and the API
  process tests as a role provisioned by `infra/db/runtime-role.sql`.

### Help reports: contract and load tests

Both are in `cmd/api`, drive the real process and need Docker for MinIO and
`ANPFUEL_TEST_DATABASE_URL` as above.

`TestHelpdeskHTTPContract` runs every helpdesk operation of
`contracts/openapi/v1.yaml` and validates each answer (status, body, headers)
against that file. A new operation or documented status fails it until it is
exercised or listed with its reason in `helpdeskUnprovoked`. It uses fresh
identities, so it repeats on one database:

```bash
go test -race -count=2 -tags=integration -run '^TestHelpdeskHTTPContract$' ./cmd/api/
```

`TestHelpdeskLoad` is skipped unless `ANPFUEL_HELPDESK_LOAD=1`, so CI compiles it
and does not run it. It seeds years of reports, then lists, reads, replies and
uploads at rising concurrency. It fails on any answer other than success or a
documented 429/503 with `Retry-After`, on an action that does not succeed on
retry or is kept twice, on a whole read of a large helpdesk table, and on an API
process above 1 GiB. Latencies are reported, not asserted. Run it without
`-race`, against a database limited like production:

```bash
docker run -d --rm --name helpdesk-load-db --cpus 1 --memory 1g -p 127.0.0.1:5435:5432 \
  -e POSTGRES_USER=anpfuel -e POSTGRES_PASSWORD=anpfuel -e POSTGRES_DB=anpfuel \
  postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677 \
  -c shared_buffers=256MB
ANPFUEL_HELPDESK_LOAD=1 \
ANPFUEL_TEST_DATABASE_URL='postgres://anpfuel:anpfuel@127.0.0.1:5435/anpfuel?sslmode=disable' \
  go test -count=1 -tags=integration -run '^TestHelpdeskLoad$' -v -timeout 20m ./cmd/api/
docker stop helpdesk-load-db
```

`ANPFUEL_HELPDESK_LOAD_` plus `LEVELS` (`10,50,100,200`), `ACCOUNTS` (5000),
`REPORTS` (40000), `ROUNDS` (actions per unit of concurrency, 10), `MINIMUM`
(actions per level, 600) or `ACTORS` (twice the largest level) changes its size.

Tool pins (match CI): sqlc `v1.31.1`, staticcheck `v0.8.1` and govulncheck
`v1.8.0` installed and run under `GOTOOLCHAIN=go1.27.1` (staticcheck cannot
read newer export data yet), vacuum `v0.30.6`, Rust `1.99.0`. Format with the
go.mod toolchain's gofmt, not an older system one:
`"$(cd backend && go env GOROOT)/bin/gofmt" -l backend/ contracts/`
(prefix `PATH` with that directory before `make quick-verify`).

## Configuration

Environment variables only (names below; values live in host secrets, never in
Git). `internal/platform/config` validates everything at startup and refuses
unsafe combinations; staging and production require an explicit DSN.

- Core: `ANPFUEL_ENV` (`development` default, `staging`, `production`),
  `ANPFUEL_LOG_LEVEL`, `ANPFUEL_HTTP_ADDR`, `ANPFUEL_DATABASE_URL`,
  `ANPFUEL_MAX_BODY_BYTES`, `ANPFUEL_CURSOR_SECRET` (shared across replicas),
  `ANPFUEL_CANONICAL_HOST`, `ANPFUEL_TRUSTED_PROXIES`,
  `ANPFUEL_PUBLIC_WEB_ORIGINS`, `ANPFUEL_METRICS_ADDR` (loopback-only private
  listener; empty disables), `ANPFUEL_MAIL_MODE`,
  `ANPFUEL_GLOBAL_QUOTA_{CHALLENGE,REGISTER,WRITE}`.
- Beside a [standby](../docs/backend/api.md#on-a-standby-database):
  `ANPFUEL_USAGE_DATABASE_URL` (absent: `ANPFUEL_DATABASE_URL`) names the
  database that receives the usage counts, since a standby cannot store them.
  Name both servers, the own one first, with
  `target_session_attrs=read-write`: the counts then go to whichever is the
  primary, also after a promotion.
- Shutdown: `ANPFUEL_SHUTDOWN_DRAIN_DELAY` (default 10s, 0–30s: readiness turns
  503 while traffic still flows) and `ANPFUEL_SHUTDOWN_TIMEOUT` (default 10s).
  Keep delay + timeout + 5s below the pod's `terminationGracePeriodSeconds`.
- Private storage: `ANPFUEL_R2_{ENDPOINT,BUCKET,REGION,ACCESS_KEY_ID,SECRET_ACCESS_KEY}`
  (all or nothing; unset disables upload issuance; HTTPS when enterprise is on),
  `ANPFUEL_R2_INTERNAL_ENDPOINT` (optional: `http://<service>[:port]` in the same
  namespace, or https; API and worker connect there while URLs stay signed for
  the public endpoint; of `cmd/ops` only `storage copy` does too),
  `ANPFUEL_STORAGE_{ENDPOINT,BUCKET,REGION,ACCESS_KEY_ID,SECRET_ACCESS_KEY}`
  (off while unset; an external S3-compatible service such as AWS S3. All five
  or a startup error. They replace the whole `ANPFUEL_R2_*` block, internal
  endpoint included; same values for API and worker, on both servers; check, copy
  and way back: [photo storage](../docs/operations/photo-storage.md)),
  `ANPFUEL_DEV_STORAGE_SERVICE`, `ANPFUEL_DEV_PHOTO_PREVIEW_UNTIL`,
  `ANPFUEL_EVIDENCE_MAX_PENDING_PHOTOS` (stored photos waiting for deletion;
  default 0 = intake closed, 1–2000 = 2000, at most 3840; same value on every
  replica; [intake limits](../docs/security/retention.md#photo-intake-limits)),
  `ANPFUEL_TRAINING_TERMS_DIGEST` (optional release assertion for the exact
  bundled consent disclosure; the digest of the replaced text is read as the
  current one, any other value stops the start; update explicit values after
  the release that changes the terms).
- Admin API (`/v1/admin/*` mounts only with key hash and origin and, outside
  development, with the allowed networks):
  `ANPFUEL_ADMIN_KEY_SHA256`, `ANPFUEL_ADMIN_KEY_SHA256_NEXT` (rotation),
  `ANPFUEL_ADMIN_ORIGIN`, `ANPFUEL_ADMIN_ALLOWED_CIDRS`. Optional second
  factor, off while unset: `ANPFUEL_ADMIN_TOTP_KEY`
  ([runbook](../docs/operations/backoffice-second-factor.md)).
- Feature switches: `ANPFUEL_STATION_CLAIMS_ENABLED` (requests to represent a
  station, needs R2), `ANPFUEL_FORUM_ENABLED`, `ANPFUEL_DRIVER_ENABLED`,
  `ANPFUEL_ANP_DISCOVERY_ENABLED`, `ANPFUEL_ALERT_EVALUATION_ENABLED` (worker,
  default false),
  `ANPFUEL_COINS_ENABLED` (default off; same value for API and worker, on both servers;
  [Abastevo Coins](../docs/product/community/coins.md)),
  `ANPFUEL_FISCAL_ENABLED` (off unless `ANPFUEL_ENV=development` is written
  out; API only; [Fiscal switch](../docs/enterprise/fiscal/operations.md#switch)),
  `ANPFUEL_FISCAL_ARCHIVE_RETENTION_MONTHS` (absent until counsel approves a term;
  [B-BR-FIS-252](../docs/enterprise/fiscal/archive.md#rules)),
  `ANPFUEL_HELPDESK_ENABLED` (default off; API only, needs R2;
  [release steps](../docs/operations/backup.md#before-turning-help-reports-on)),
  `ANPFUEL_PHOTO_STRONG_COMPRESSION` (default off; same value for API and
  worker, on both servers; new photos are stored smaller, with a visible loss:
  [B-BR-M08](../docs/security/media-location-policy.md)),
  `ANPFUEL_DEFENSE_{MODE,POLICY,EXEMPT}` (mode default off, for API and worker;
  policy and exemptions for the API) and, for the worker only,
  `ANPFUEL_DEFENSE_AI_{PROVIDERS,KEY,KEY_2}` and `ANPFUEL_MONITORING_WEBHOOK`
  ([active defence](../docs/operations/active-defense.md)),
  `ANPFUEL_PRICE_RANKING_{ENABLED,CACHE_ENTRIES,CACHE_TTL_SECONDS}`,
  `ANPFUEL_NEARBY_INDEX_ENABLED` (default true; false sends nearby searches to
  the database),
  `ANPFUEL_CHARGING_{READS,IMPORTS}_ENABLED`,
  `ANPFUEL_QUALITY_{READS,COMPANY_READS,REPORTS,IMPORTS,DISCOVERY,REVALIDATION,SANCTIONS_DISCOVERY,ENFORCEMENT_IMPORTS,ENFORCEMENT_DISCOVERY}_ENABLED`.
  Source imports and schedules are independent and default off; a schedule
  only enqueues work.
- Enterprise: `ANPFUEL_ENTERPRISE_ENABLED` (default false),
  `ANPFUEL_ENTERPRISE_DEVICE_LIMIT` (1–5, default 3),
  `ANPFUEL_ENTERPRISE_METER_PLAUSIBILITY` (rollback switch),
  `ANPFUEL_ENTERPRISE_SCHEDULED_WORK_ENABLED` (API and worker, default false),
  `ANPFUEL_ENTERPRISE_EXPORT_{ENABLED,ROOT,WINDOW_WEEKS,PRICE_HISTORY}`,
  `ANPFUEL_ENTERPRISE_PORTAL_{ROOT,SITE_URL,LANDING_URL,SEARCH_JS,INDEXABLE,OFFICIAL_ONLY,REFRESH_ENABLED}`.
- Accounts: `ANPFUEL_APPLE_NATIVE_AUDIENCE` (iOS bundle ID; unset keeps native
  Sign in with Apple answering 503, never `anpfuel-backend`);
  `ANPFUEL_APPLE_{TEAM_ID,KEY_ID,PRIVATE_KEY_FILE,GRANT_KEY_FILE}` (all or
  none, absolute file paths, read by API and worker at start) enable Apple
  token revocation on account deletion.
  `ANPFUEL_ACCOUNT_EXPORT_ENABLED` (default false; API only) mounts the
  [account data export](../docs/security/free-account-access.md#server-account-data-export-b-br-exp-0110--buc-a04).
- Push (worker): `ANPFUEL_FCM_SERVICE_ACCOUNT_FILE` or
  `ANPFUEL_FCM_SERVICE_ACCOUNT_BASE64` (one of them; the FCM sender's
  service account JSON key with a `project_id`). Unset keeps the 15-minute
  new ANP week notice schedule off ([push delivery](../docs/operations/push-delivery.md)).
- Payments: `ANPFUEL_PAYMENTS_{CATALOG_VERSION,RETURN_ORIGIN}`, `ANPFUEL_STRIPE_*`,
  `ANPFUEL_ASAAS_*` (modes, keys, webhook secrets, per-method sale switches).
- Maps and misc: `ANPFUEL_MAP_DIST_DIR`, `ANPFUEL_MAP_DIST_PUBLIC_KEYS`,
  `ANPFUEL_GITHUB_REPO`, `ANPFUEL_GITHUB_TOKEN`; `ops` reads
  `ANPFUEL_OPERATOR_ID`, `ANPFUEL_MONITORING_WEBHOOK`, `ANPFUEL_BACKUP_MANIFEST`.

## Rules an agent must not break

- `domain/` packages are pure: no I/O, SQL, HTTP or provider calls. Cross-module
  access goes through explicit ports; no module imports another module's
  `db/queries` package, and each `sqlc.yaml` stanza lists only its owner's
  migrations.
- SQL lives in `db/queries` and is parametrized through sqlc. After editing,
  run `sqlc vet && sqlc generate` from `backend/` and commit the output; the
  fast gate fails on drift. Never build SQL from strings (generated identifiers
  must be quoted with `pgx.Identifier`).
- Migrations are append-only: never edit, rename or delete an applied file; add
  the next number. No destructive down migrations; rollback is a forward
  redeploy and the previous image must keep working (expand, then contract).
  Raising `schema_min_supported` is a contract change the deploy agent never
  applies automatically.
- After any migration or SQL change, regenerate and review the runtime grant
  inventory: `ANPFUEL_RUNTIME_GRANTS_WRITE=1 go test -tags=integration -count=1
  -run TestRuntimeScriptMatchesHead ./internal/platform/runtimegrants` (without
  the variable the test fails on a stale `infra/db/runtime-role.sql`). Never
  hand-edit that script or grant TRUNCATE, DDL, ownership or SECURITY DEFINER. A
  new table gives the API nothing until the inventory names it (B-BR-EMP-671).
- API and worker connect as an ordinary login (NOSUPERUSER, NOBYPASSRLS, owns
  no table). Organization tables use forced RLS; never weaken it to make a
  query work.
- Public reads may be anonymous. Signed writes and private owner reads require
  proof of possession bound to `ANPFUEL_CANONICAL_HOST`; proxy hosts are
  untrusted. Staging/production canonical hosts are bare public hostnames.
- Official sources (ANP, registry, quality, sanctions) and community data stay
  distinct: official endpoints refuse community data, never substitute it.
  Payment never affects trust or free participation.
- The organization boundary applies only to Abastevo Empresas data. Its routes
  mount only with `ANPFUEL_ENTERPRISE_ENABLED`; per-organization capabilities
  default to deny and change only through `ops enterprise capability set`.
  Every organization write route declares a `WriteAdmission` (registration
  fails otherwise), re-checks current membership, permission and fresh proof,
  and carries an operation ID plus expected revision; replays return the
  original acknowledgement and receipts are never deleted.
- Lock order: accounts in UUID order, then organization roots in UUID order.
  `WithOrgTx` runs READ COMMITTED. No external call (storage, provider, HTTP)
  inside a database transaction or while holding these locks.
- Job handlers tolerate redelivery and concurrent workers: the effect commits
  with its receipt in one transaction; the dispatcher owns acknowledgement.
- Times are stored as UTC instants with server receipt time; reporting
  day/zone snapshots are captured at write and never recomputed. Resolve zones
  with `kernel.LoadTimeZone`.
- Logs and errors carry no secrets, tokens, PII, precise contributor GPS or
  raw provider/SQL errors. DTOs redact `fmt`/slog/JSON output; never pass raw
  URLs to request logging. Fixtures are synthetic.
- New endpoints go into `contracts/openapi/v1.yaml` with vectors before the
  handler; a published contract is never reinterpreted.
- New dependencies need a recorded need, license check and security review.

## Operations

- `ops` subcommands: `directory`, `quality`, `subscription`, `feedback`,
  `moderation`, `privacy erase|replay`, `monitoring eval`, `evidence-url`,
  `admin keygen` (offline; prints a key and its SHA-256 once),
  `meter rebuild-projection --org <uuid>`, `enterprise capability show|set`.
  Run `go run ./cmd/ops help` for flags; in staging run it inside the `api`
  container (`/ops`) with that container's runtime DSN.
- Offline station tools use `ANPFUEL_DATABASE_URL`, run no migrations and
  replay an exact source snapshot idempotently.
- Staging runs on VPS 72.60.147.2 at https://abastevo.com.br, in k3s namespace
  `abastevo-temp`, deployed only by the signed pull agent
  ([agent](../infra/deploy/agent/README.md)). Its database is not a test
  database.

## Further reading

[Architecture](../docs/architecture/backend.md) ·
[API](../docs/backend/api.md) ·
[Domain model](../docs/backend/domain-model.md) ·
[Data model](../docs/backend/data-model.md) ·
[Testing](../docs/backend/testing.md) ·
[Toolchain](../docs/backend/toolchain.md) ·
[Operations](../docs/operations/) ·
[Security and privacy](../docs/security/security-privacy.md) ·
[Enterprise](../docs/enterprise/README.md) ·
[Agent guide](../AGENTS.md)
