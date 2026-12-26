# ADR-038 | Private storage candidate for a local rehearsal

## Status

Proposed for evaluation only. The primary and its follower keep their current
storage. This decision activates no service, job or connection.

## Context

The photo service needs private buckets, signed URLs, range reads, conditional
creation with `If-None-Match: *`, listing, deletion and distinct retention rules.
A replacement must preserve each object and allow the operator to return to an
empty original bucket without reviving a deletion.

| Server | Maintenance and license | Disposable fixture footprint | Decision |
|---|---|---|---|
| [MinIO](https://github.com/minio/minio) | Upstream server archived in April 2026, AGPL-3.0 | 512 MiB memory limit, 128 MiB temporary data volume, about 99 MB image | Original side of the round trip only |
| [Garage](https://github.com/deuxfleurs-org/garage/blob/main-v2/LICENSE) | Separate v2 line, AGPL-3.0, evaluated v2.5.0 | 256 MiB memory limit, 96 MiB temporary volume, about 28 MB image | Rejected by the operator's conditional creation check |
| [RustFS 1.1.0](https://github.com/rustfs/rustfs/releases/tag/1.1.0) | Released 18 December 2026, [Apache-2.0](https://github.com/rustfs/rustfs/blob/1.1.0/README.md) | 512 MiB memory limit, temporary directory for one data volume, about 286 MB image | Candidate for the next isolated drill |

The numbers describe test limits and image sizes. Actual peak memory, disk
growth under churn and the space required for simultaneous copies need a
representative load test before sizing either server. The eight synthetic
objects in the smoke test are far too small to establish capacity.

## Decision

Use the [Linux amd64 image](https://hub.docker.com/v2/repositories/rustfs/rustfs/tags/1.1.0)
pinned by platform digest in the [isolated profile](../../infra/compose.photo-rehearsal.yml).
The local operator probe verified the S3 operations above and the six temporary
prefixes' expiry metadata. A separate restart replaced the test credentials.
The [rehearsal](../operations/photo-rehearsal.md) specifies the negative cases.

The optional [MinIO Python SDK 7.2.20](https://pypi.org/project/minio/7.2.20/)
is Apache-2.0. It seeds synthetic objects and checks the operator's output with
an independent client. It stays outside the product, server and Android builds.
Use only a trusted local Docker daemon, fresh throwaway credentials, loopback
bindings and a separate volume. Both fixtures drop capabilities. The candidate
runs as the non-root user conducting the drill. No production buckets, real
photos, provider keys or application environment are needed. Recheck upstream
advisories and the image digest before a new rehearsal. A digest identifies
the artifact. Its suitability still requires review.

## Consequences

Storage encryption at rest was not attested by the S3 responses. Confirm key
custody and restore on encrypted storage before a switch. Deployment requires
an owner-approved plan for private transport, independent backup and recovery,
the operator command, minimum bucket permissions, load testing and an explicit
change window. The staging render, current backup and deploy paths stay unchanged.
