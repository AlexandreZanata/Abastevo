# Many people at once

What to do when far more people arrive than usual, whether they are real or
sent by somebody. Figures and limits: [capacity](capacity.md). On an ordinary
day in December 2026 the API used less than 1% of one processor on each server
and refused nobody.

## What happens without anybody

| Layer | Under too much load |
|---|---|
| Cloudflare | Answers repeated public pages and reads itself for one to five minutes ([rules](cloudflare.md#cache-rules)); sends the rest to one of the two servers |
| Host Caddy of the primary | Sends one of four anonymous reads to the follower; a server that does not answer its health check gets none |
| API, one address | Over its [allowance](edge-cache.md#in-process-shared-cache) it gets `429` with `Retry-After`; nobody else notices |
| API, everybody | Repeated reads come from memory. A full [room](edge-cache.md#rooms-for-anonymous-reads) answers `503` at once instead of letting work pile up; signed requests keep their own connections |
| Database | At most 20 connections from the API of each server, so it slows down but does not fall |
| Worker | Half a processor at most, whatever waits in its queue |
| After the wave | Normal answers within seconds, without a restart |

## Notices

The [host check](../../infra/deploy/agent/README.md#host-check) tells the
operator within ten minutes: `readers_refused` (a room is full, or addresses are
over their allowance), `api_errors`, `memory_low`, `io_pressure`,
`public_site_down`, `peer_down`.

Then look for one minute, on each server:

```sh
uptime; cat /proc/pressure/cpu
k3s kubectl -n abastevo-temp top pods --containers
k3s kubectl -n abastevo-temp logs deploy/abastevo-temp-api -c api --since=2m |
  jq -r 'select(.route and (.route | startswith("/health") | not)) | "\(.status) \(.route)"' | sort | uniq -c | sort -rn | head -20
```

- **People:** many routes in the usual mix, station screens first.
- **A flood:** one route, many `403`, `404` or `429`, or no route at all.

## Steps, in this order

Stop at the first one that is enough. The CDN steps need the account owner.

| | Step | Effect | Undo |
|---|---|---|---|
| 1 | [Check](cloudflare.md#check-it) that the CDN cache answers `HIT`. A rule switched off or "Development Mode" sends every reader to the servers | The largest gain, for people and floods | n/a |
| 2 | One server does not keep up or is failing: delete its three [DNS records](cloudflare.md#dns). For the primary only after the change of step 6 | Visitors enter by the other one within seconds | Add the records again |
| 3 | Stop batch work on the primary: `k3s kubectl -n abastevo-temp patch cronjob abastevo-registry-sync -p '{"spec":{"suspend":true}}'` | Frees the disk and one processor while a sync runs | The same with `false`; the next run catches up |
| 4 | Flood only: one CDN rate rule on `/v1/` for each address, or a block of the networks that send it | The flood ends before the servers | Delete the rule |
| 5 | Flood only, straight to a server's address: turn on `abastevo_origin` in the [host edge](edge-cache.md#host-edge) | Requests that skip the CDN are cut | Put the `#` back, reload |
| 6 | One server cannot keep up or is failing | [Change or replace the primary](two-servers.md) | The same command with the names exchanged |

Do not:

- **Turn on "Under Attack Mode" or a browser challenge for the whole domain.**
  The apps call `/v1/` on the same domain and cannot solve a challenge: every
  installed app would stop. A challenge may cover the site only, with a rule
  that leaves out `/v1/`, `/health` and `/.well-known/`.
- **Raise the rooms, the pools or the replicas of the API.** The processor of
  the host is the first limit, so more work at once makes everybody slower.
- **Restart the API or the database.** Both come back with an empty memory in
  the worst moment.
- **Let the CDN keep answers for longer than they allow.** A moderated price
  would stay visible.

## Growing later

1. **While there are two servers** both receive visitors: 2 500 requests a second
   of the whole mix together, [measured](capacity.md#both-servers-with-visitors-of-their-own)
   without the CDN cache. The faster one, with the longer contract, should become
   the primary: [planned change](two-servers.md#planned-change-of-the-primary).
   The older one stays the follower until its contract ends.
2. **One server left**, the faster one, still answers about 6 000 public reads a second; the
   measured peak of the live service was under 4 requests a second. What it lacks
   is a second copy of the data, so add a small follower before the older server
   ends, not for speed but to survive the loss of a disk.
3. **More readers than two servers carry:** another
   [follower](two-servers.md#add-a-follower). Reads grow with each one. It needs
   its own ports in the link, its own replication slot (8 GB of disk on the
   primary) and its own three [DNS records](cloudflare.md#dns), which is how it
   gets visitors; `peers/primary.caddy` can stay as it is. Three servers were not
   rehearsed: rehearse on copies first.
4. **More writes than one server carries:** a larger primary. Never a second
   place that accepts writes.
