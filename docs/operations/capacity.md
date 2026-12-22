# Capacity and scaling

What one shared VPS (4 vCPUs, 16 GB, other projects beside it) serves, which
settings make it so, and what to change first when it is not enough. Figures
come from the production host with a copy of the production data, inside the
production limits: API 1 CPU / 1 GiB, database 1 CPU / 1 GiB.

## Measured

Requests per second that the origin answers, one route at a time, before any
edge cache:

| Read | Before | Now |
|---|---|---|
| Station list | 827 | 6 404 |
| Station search | 31 | 4 317 |
| Station detail | 3 329 | 9 554 |
| Station prices | 904 | 8 777 |
| Official prices | 1 115 | 8 657 |
| Community feed | 432 | 2 282 |
| Drivers' ranking | 366 | 929 |
| Stations nearby | 249 | 251 |

The slowest 5 % of station lists fell from 41 ms to 6 ms and of searches from
704 ms to 6 ms. Repeated reads come from the
[in-process cache](edge-cache.md#in-process-shared-cache). "Nearby" is never
cached, because it carries the reader's position: it is the first limit that a
growing community meets.

## Database settings

Kept in the data directory with `ALTER SYSTEM`, so they survive a restart and a
new pod. A database restored from a dump starts without them.

| Setting | Value | Why |
|---|---|---|
| `shared_buffers` | `256MB` | The hot tables fit; the pod limit is 1 GiB. Needs a restart |
| `random_page_cost` | `1.1` | The disk is an SSD; the default avoids useful indexes |
| `jit` | `off` | Requests are short; compiling a plan costs more than running it |

```sql
ALTER SYSTEM SET shared_buffers = '256MB';
ALTER SYSTEM SET random_page_cost = 1.1;
ALTER SYSTEM SET jit = off;
```

`ALTER SYSTEM RESET <name>` returns to the default.

## Technology choices

- **PostgreSQL 18, not 19.** With the same data and queries, 19 gave no gain and
  was slower in search and nearby. Going back from 19 to 18 needs a dump and a
  restore. Compare again when a feature is needed or 18 nears its end of
  support.
- **No Redis.** One API process shares its cache in memory with no network hop.
  A shared cache earns its place with the second API process.
- **No PgBouncer.** The API and the worker hold small fixed pools, far below the
  100 connections allowed. It earns its place with several API processes.

## When it is not enough, in this order

1. Turn on the edge cache rule for the routes in [edge cache](edge-cache.md):
   repeated public reads stop reaching the host.
2. Raise the API and database CPU limits; both stop at 1 CPU today.
3. Move the database, then the photo storage, to their own host.
4. Run a second API process. It needs the shared cache and rate limits outside
   the process first, and the photo storage outside the API pod.
