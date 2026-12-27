# Local photo storage rehearsal

This [candidate](../decisions/038-photo-storage-candidate.md) runs only under
the separate `photo-rehearsal` Compose profile. The script creates a unique
project and an empty temporary directory. It accepts no endpoint or credentials.
Run it as a non-root user with a trusted local Docker daemon, Compose v2,
Python 3.10+ and the optional MinIO Python SDK 7.2.20 in a test environment.

## Prerequisites

The existing operator executable must include `storage check` and `storage copy`
from [PR #371](https://github.com/AlexandreZanata/Abastevo/pull/371).
A checkout without those commands cannot run this probe. Build the binary
from reviewed code in a separate directory. Do not switch the active working
tree or copy the operator code into the application.

From the repository root, set `OPERATOR_TREE` to the verified checkout and
`TMPDIR` to a private local scratch directory with space for a second copy.

```sh
set -eu
umask 077
: "${OPERATOR_TREE:?path to the reviewed operator checkout}"
: "${TMPDIR:?private test scratch directory}"
test "$(id -u)" != 0
scratch=$(mktemp -d "$TMPDIR/photo-ops.XXXXXXXX")
(cd "$OPERATOR_TREE/backend" && go build -mod=readonly -o "$scratch/ops" ./cmd/ops)
docker pull rustfs/rustfs@sha256:731e5da6197ab36a70be97a3fc094e9b56958c2f6ec2c1386189c5817f28b249
docker pull bitnamilegacy/minio@sha256:451fe6858cb770cc9d0e77ba811ce287420f781c7c1b806a386f6896471a349c
python3 infra/scripts/rehearse-photo-storage.py --ops "$scratch/ops"
```

The [manifest](../../infra/compose.photo-rehearsal.yml) cannot pull images.
The [script](../../infra/scripts/rehearse-photo-storage.py) supplies temporary
settings to Compose and removes its own project and media on exit. Keep shell
tracing off. Do not print rendered environment variables. The images stay in
the Docker cache. A hard host failure may require cleaning up the matching
`photo-test-*` project manually after checking ownership.

## Acceptance

1. Start the candidate alone. Write an object, set the six one-day rules,
   stop the process, then restart on the same volume with a different test
   key. The new key must see the same object, the old one must be refused.
2. Check signed requests, partial reads, conditional writes, anonymous denial,
   listing, retention metadata and deletion. A failure stops the rehearsal.
   Resolve every `look` finding separately before using real data.
3. Seed one synthetic object for each product prefix. A dry run must report
   eight missing with the destination still empty. Copy, compare every byte
   count and SHA-256, then repeat and require eight equal with zero copied.
4. A deliberately changed object of the same length must block acceptance
   without being overwritten. Fix only the synthetic fixture.
5. Back up the synthetic driver objects through S3 in memory. Withdraw one
   after the snapshot. A damaged copy must fail before any write. With a good
   copy, restore only the current synthetic allowlist into the empty original
   bucket and verify its exact contents. No help report, temporary evidence
   or withdrawn object may appear. Clear this disposable recovery fixture.
6. Copy back to an empty original bucket, compare again, then delete one object on the candidate.
   The reverse dry run must flag the stale object as extra. Reconcile and repeat.
7. Both disposable buckets must end empty. `PASS` proves this round trip only.
   The test reads expiration metadata without waiting for a full lifecycle run.

## Before any separately authorized move

- Keep the candidate disconnected from staging. Use a distinct encrypted
  volume, a single writer, private TLS and an application key scoped to one
  unversioned bucket. Prepare bucket rules with a separate administrative
  identity. Never give the application a root key from this local exercise.
- Confirm external custody of the backup keys, inventory and deletion records.
  The [current backup](backup.md) and follower understand the existing storage
  layout. Never point their tar or replication jobs at RustFS data directories.
  Use an object-level backup through S3, independent of `.minio.sys` and other
  implementation metadata. Include only eligible `driver-photos/` objects,
  exclude both helpdesk prefixes and the temporary prefixes. Encrypt the
  off-host archive, retain it within the 35-day ceiling, verify digests and
  reconcile every restored object against current records and deletions.
  Rehearse that restore with the database before changing storage. An object
  copy alone is not a backup or an approval to switch.
- Freeze writers on both sides. Verify `ops storage check`, then
  `ops storage copy --dry-run`, `ops storage copy` and a second dry run. Stop
  on missing, extra or different objects. Change configuration only during
  the approved window and verify application reads, writes and deletion.
- For rollback, freeze writes again and use the candidate as the authoritative
  source. Reconcile the original target in isolation with an empty bucket.
  Verify `ops storage copy --reverse` and `ops storage copy --reverse --dry-run`
  before changing either application back. Never revive an old directory
  snapshot. Retire unused keys and stale copies only after verified recovery
  and the owner's explicit retention review.
