# ADR-039 | Stay on PostgreSQL 18; compare with 19 again from 19.2

## Status

Accepted (2026-12-30). It changes no image and no data.

## Context

PostgreSQL 19.0 was released on 2026-11-19. Two studies on 2026-12-30 compared it
with the version that we run. The first used the migrated schema and synthetic
rows. The second used a copy of the production data, and both versions gave the
same answers. The numbers of the second and how to compare again are in
[capacity](../operations/capacity.md#technology-choices): the weekly import gets
cheaper, the nearby search a little dearer, and no reader would notice. A job of the
queue took 6.5 % more instructions. The database is idle most of the day, so none of
it makes a server smaller.

Only a part of the tests ran on 19.0, in the first study with PostGIS 3.7.0: the
runtime grants, the module watch, two tests of `ops` that read the database, and
the probes of the API. They passed. In the package of the station reads one test
refused it on purpose: `read_metrics_test.go` accepts version 18 only. The tests of
the companies, the payments and the other modules did not run on 19.

## Decision

Production, staging, development and CI stay on PostgreSQL 18, which has support
until November 2030. A new minor version of 18 is taken as usual and needs no record.

Compare again when one of these is true:

- 19 had some corrections: 19.2 or later, with a PostGIS 3.7 that also had one
  (3.7.1 or later);
- the product needs something that only 19 has;
- the support of 18 comes to its end.

## Before a change to 19

- The complete suites pass on the new version, not only the part named above.
- The extensions that no table uses (`fuzzystrmatch`, `postgis_topology` and
  `postgis_tiger_geocoder`, which the image creates) leave the database first. With
  them, a backup made on 19 does not restore cleanly.
- The change is a rehearsed `pg_upgrade --copy` with writes stopped, so that the old
  data directory stays whole. A follower on 18 cannot follow a primary on 19: it is
  copied again.
- The images are pinned by digest in Compose, Kubernetes, CI and the deploy agent;
  `scripts/check-security.sh` and `scripts/tests/test-infra-config.sh` name them.

## Consequences

- After writes are open on 19, going back to 18 needs a dump and a restore.
- No default of 19 is copied to 18 without a measurement of its own.
