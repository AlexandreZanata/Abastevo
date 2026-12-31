# ADR-039 | Retain PostgreSQL 18 + PostGIS 3.6; defer PostgreSQL 19 + PostGIS 3.7 migration

## Status

Accepted (evaluated 2026-12-30). Production, staging, development and CI remain
pinned to `postgis/postgis:18-3.6@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677`.
This record activates no upgrade, image change or data migration.

## Context

On 2026-12-30, we ran a controlled sequential A/B evaluation comparing the
pinned baseline against the latest stable PostgreSQL 19 + PostGIS 3.7 image
against schema `000540` (391 migrations) under identical container limits
(`--cpus=4 --memory=4g --shm-size=1g --tmpfs 2g`):

| Item | Baseline (`PG 18`) | Candidate (`PG 19`) |
|---|---|---|
| Image digest | `postgis/postgis@sha256:60f6ad1d21ea86a67d47780b9a0d1e1d200500f62b19293fa834d0dea80b8677` | `postgis/postgis:19-3.7@sha256:be7283bbe397ca1462e9706e9d667be18792332f9e14bac07f7562f7731a5201` |
| Versions | PostgreSQL `18.6`, PostGIS `3.6.4`, GEOS `3.14.1`, PROJ `9.8.1`, `btree_gist` `1.8` | PostgreSQL `19.0`, PostGIS `3.7.0`, GEOS `3.15.1`, PROJ `9.9.0`, `btree_gist` `1.9` |
| Compressed image size | `239.4 MB` | `252.7 MB` (+5.6%) |
| Post-benchmark memory | `1.63 GiB / 4 GiB` | `1.68 GiB / 4 GiB` |
| Notable default GUCs | `jit=on`, `default_toast_compression=pglz`, `log_lock_waits=off`, `io_workers=3` | `jit=off`, `default_toast_compression=lz4`, `log_lock_waits=on`, `io_min_workers=2` / `io_max_workers=8` |

### Measured results

| Benchmark / Check | PostgreSQL 18.6 + PostGIS 3.6.4 | PostgreSQL 19.0 + PostGIS 3.7.0 | Difference |
|---|---|---|---|
| 391 cold migrations (3 fresh DBs) | `1332 / 1362 / 1349 ms` (median `1349 ms`) | `1350 / 1322 / 1323 ms` (median `1323 ms`) | Tie (`-1.9%`) |
| `modulehealth` (`136` checks, slowest) | `4.60 ms` (`forum/agenda-late`) | `4.87 ms` (`forum/agenda-late`) | Tie |
| FK bulk load (`3 × 50,000` rows, `official_station_prices`) | `595.4 / 629.5 / 641.9 ms` (median `629.5 ms`) | `429.8 / 450.4 / 464.7 ms` (median `450.4 ms`) | **1.40× faster** (`-28.5%`) |
| Anti-join `NOT IN` (`5k` stations × `150k` prices) | `8.28 ms` (`hashed SubPlan`) | `8.37 ms` (`Hash Right Anti Join`) | Tie (improved plan) |
| Anti-join `NOT EXISTS` (`5k` stations × `150k` prices) | `7.94 ms` | `5.99 ms` | **`-24.5%`** |
| Bloat reclamation (`90k` live / `60k` dead, `50 MB → 27 MB`) | `VACUUM FULL`: `218.3 ms` (exclusive lock) | `REPACK (CONCURRENTLY)`: `219.4 ms` (online, no DML lock) | Major ops win |
| `REPACK (CONCURRENTLY)` on `directory_stations` (GiST) | Unavailable | `57.3 ms` (PASS) | Supports GiST |
| `BenchmarkCityReads100k` (`total` / `city_dense p95` / `nearby_dense p95`) | `10.35 s` / `6.88 ms` / `1.00 ms` | `10.20 s` / `7.58 ms` / `0.86 ms` | Tie |
| `BenchmarkSpatialDiscovery` | `8.76 s` (`p50–p95` `0.29–1.70 ms`) | `8.74 s` (`p50–p95` `0.28–1.76 ms`) | Tie |
| `BenchmarkSpatialEligibility` | `8.72 s` (`gate p95` `0.101 ms`) | `8.33 s` (`gate p95` `0.206 ms`) | Tie |
| `BenchmarkHelpfulness` — reads (`tally-read`, 8 workers) | `35,874 op/s` (`p95 0.22 ms`) | `35,514 op/s` (`p95 0.18 ms`) | Tie |
| `BenchmarkHelpfulness` — writes (`cast-fresh-voter`) | `1,690 op/s` (`p95 7.14 ms`) | `2,145 op/s` (`p95 4.83 ms`) | **`+26.9%` op/s** (`p95 -32.3%`) |
| `BenchmarkHelpfulness` — updates (`flip-same-voter`) | `1,933 op/s` (`p95 4.90 ms`) | `2,254 op/s` (`p95 4.23 ms`) | **`+16.6%` op/s** (`p95 -13.7%`) |
| Logical upgrade `pg_dump -Fc` → `pg_restore` (`5k` stations + `90k` prices) | Dump `524 ms` (`6.4 MB`) | Restore `1,907 ms`, `rc=0`, `ST_DWithin=169` | Clean |

### Compatibility findings

- `runtimegrants`, `modulehealth`, `cmd/ops` (`TestModulesCheckReadsOnly`,
  `TestScheduledEvaluationOnTheReadOnlyRole`) and `cmd/api` (`23/23` live
  probes + end-to-end monitoring test) all passed on PostgreSQL 19.0 + PostGIS 3.7.0.
- The only test failure was the explicit upper-bound guard in
  `backend/internal/modules/directory/adapters/read/read_metrics_test.go`
  (`version >= 190000`); `pg_stat_checkpointer.num_done` continued to work directly.
- The schema uses only `postgis`, `btree_gist` and `pg_trgm` (no
  `postgis_tiger_geocoder` or `address_standardizer`, which were split out of
  PostGIS 3.7 core) and has no `inet`/`cidr` GiST indexes.

## Decision

Keep **PostgreSQL 18 + PostGIS 3.6** (supported until November 2030) for
production, staging, development and CI. Defer the full migration to PostgreSQL
19 + PostGIS 3.7 until all of the following criteria are met:

1. **PostgreSQL 19.1 or 19.2+** is released (past the initial `19.0` GA of
   2026-11-19).
2. **PostGIS 3.7.1+** is published in `postgis/postgis` (including the
   geography bounding-box fix near poles and ±180° meridians).
3. A planned maintenance window executes the major-version data migration
   (`pg_dump`/`pg_restore` or `pg_upgrade` into a fresh `PGDATA`), updates the
   20 digest-pinned image references across Compose, Kubernetes staging, deploy
   agent, CI and scripts (`scripts/check-security.sh`,
   `scripts/tests/test-infra-config.sh`), and relaxes the version guard in
   `backend/internal/modules/directory/adapters/read/read_metrics_test.go`.

## Consequences

- Normal and spatial reads show no urgent gain from upgrading early, while
  avoiding `.0` major-release risk across both PostgreSQL 19.0 and PostGIS 3.7.0.
- The default GUC improvements observed in PostgreSQL 19.0 (`jit=off`,
  `default_toast_compression=lz4`, `log_lock_waits=on`) can be adopted
  independently on PostgreSQL 18 if needed, without a major-version upgrade.
- When migrating later, expect measurable gains on FK-heavy bulk imports,
  concurrent hot-row writes and online table compaction via
  `REPACK (CONCURRENTLY)` (including GiST-indexed tables such as
  `directory_stations`).
