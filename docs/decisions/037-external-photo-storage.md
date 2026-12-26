# ADR-037: One private storage, ours or an external S3-compatible one

## Status

Accepted on 2026-12-26 by request of the owner. Ships off: the files stay in the
own storage until the owner switches.

## Context

Private files are in an S3-compatible program on the primary, copied to the second
server and to every backup. That is right while they are few. Driver photos grow
with the number of drivers, and each byte exists about a dozen times on the same
disk. [ADR-010](010-private-object-evidence.md) left the place of the files open.

## Decision

1. The files are in **one** place. `ANPFUEL_STORAGE_*` replaces the whole
   `ANPFUEL_R2_*` block, its internal address included. There is no mixture, no
   double write and no fallback from one to the other.
2. Any service with the S3 interface and path-style addresses can be that place.
   Requests are signed by our own code; no SDK is added.
3. The API is the only door ([B-BR-M07](../security/media-location-policy.md)). This
   replaces the direct upload of ADR-010, which no client uses.
   Clients receive no address of the service, so changing it needs no app update. The
   audited `ops evidence-url` of an operator stays the one exception.
4. The switch is an operation with writes stopped: check, copy, compare every file,
   change the Secret. `ops storage check` and `ops storage copy` do the parts that
   a person could get wrong, and the copy goes both ways.
5. Preparing never switches: the check and the copy read another Secret than the API.
6. The service must delete for good. A bucket that keeps older versions is refused.

## Rejected

- **Writing to both during a transition.** Two places where a deletion can fail, for
  a stop of minutes that the apps already bear.
- **Reading from the old place what the new one lacks.** A photo that its owner
  deleted would come back.
- **Links straight to the service.** A link outlives the deadline and the permission
  that the API checks on each request.
- **Copying with the tool of a provider.** It would need both keys on one more
  machine and proves less than reading each file back.

## Consequence

- One bucket for both servers: a change of the primary no longer depends on the copy
  of the photos.
- The backups no longer have the driver photos ([backup](../operations/backup.md#photos-in-an-external-storage)).
- A company outside receives personal data. The public privacy notice names it and
  its country before the switch.
- A release older than this record ignores the new variables and uses the own storage
  without a word: go back with the storage first, then with the code.
