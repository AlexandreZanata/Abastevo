# Active defence

How Abastevo notices hostile use, holds it back within safe limits, tells the
owner and goes back to normal. Rule IDs: `B-BR-DEF-*`. Decision:
[036](../decisions/036-active-defense.md). Installing and switching:
[runbook](../operations/active-defense.md). What a person does during an
incident: [incident response](incident-response.md).

This repository is public. Thresholds, addresses and open weaknesses are never
written here; the owner keeps them in private. The code has no default
threshold: without the private policy the defence stays off.

## 1. Rules

- **DEF-01 Rules decide, AI explains.** Fixed rules in code detect and contain.
  AI only names a probable cause and suggests one next step from a fixed list.
  With no provider, no network to it or no budget left, detection, containment
  and notices work the same.
- **DEF-02 Off by default.** Two switches must agree: the variable
  `ANPFUEL_DEFENSE_MODE`, which is the highest mode allowed and has the same value
  on both servers, and the mode chosen in the backoffice. The lower one counts.
  Both start at `off`, and a mode that the code does not know is `off` too.
- **DEF-03 Modes.** `off`: nothing is counted. `observe`: counts, records and
  reports what it would do. `suggest`: also asks the owner and acts only after a
  yes. `act`: the rules that the private policy names contain by themselves; the
  others still ask.
- **DEF-04 Slow down, never cut off.** The only action gives one client a smaller
  allowance for some minutes. The answer is `429` with `Retry-After`. The
  allowance still opens a normal screen, because many people in Brazil share one
  mobile address. It is divided in a few equal shares by the program that asks,
  so a script does not use up what the app and the browsers behind the same
  address have. The program is a hash of what the request says about itself; it
  names the share, in memory, for as long as the measure. Nothing slows every
  reader at once.
- **DEF-05 Two groups can be slowed:** anonymous public reads, and attempts to
  prove an identity (login, recovery, codes, invitations). The renewal of a
  session and the challenge of a signed request are not in them. Every other
  route is only watched. A test walks the composed router and fails when a route
  has no group.
- **DEF-06 Never contained:** loopback and private addresses, the proxies of
  Cloudflare, the networks that the owner lists (own servers and verified search
  engines), health checks, payment and store webhooks, the backoffice, company
  and commercial API routes, and signed writes of the app.
- **DEF-07 Every action ends by itself.** It has an end, a longest duration, a
  limit of clients at one time and a limit of new clients in each hour of the
  clock. Turning the defence off ends every measure and starts that count again.
  Code holds the outer limits; the private policy can only be stricter. At a limit
  the defence takes no new client and calls the owner. When the table of clients
  is full, a small random sample decides who leaves: of the half that was silent
  for longer, the one furthest from every threshold. A flood that has just begun is
  still far from its threshold and stays because it keeps coming. A contained
  client is never dropped from memory to make room. A measure on reads says
  nothing about proofs of identity, and the other way round.
- **DEF-08 Every action has a way back:** one button or one command releases a
  client, in both groups, or everything. A released client is not contained again
  for some hours unless the owner approves it. That is kept in memory with the
  rest (DEF-12), so turning the defence off, or a restart, forgets it.
- **DEF-09 Crowds.** The one rule that may act alone fires only far above the
  traffic of a crowd. The backoffice shows how close the busiest client came to
  each rule, so the owner corrects a threshold before it hurts people.
- **DEF-10 The defence never takes the product down.** It adds no route for the
  public, opens no port, keeps bounded memory, and never waits for the database
  or the network inside a request. An error inside it lets the request pass;
  repeated errors turn it off until a restart.
- **DEF-11 Hostile text stays data.** Everything in a request may be written by
  an attacker. No path, header, user agent, name or message enters an incident,
  a notice or a question to the AI: only entries of closed lists and numbers.
- **DEF-12 Little leaves the memory of the API.** No address, not even a part of
  one, goes to the database, the backoffice, a notice or the AI. A client has a
  random name that means nothing outside its incident, and the state of Brazil
  that its address suggests. The AI receives counts, names of rules, times and
  states, and how many times a limit was passed; the limit itself is private.
  Only the local command shows an address. The memory forgets it some hours
  after the last incident with it ends, and at once when the mode goes to `off`.
- **DEF-13 The AI has no hands.** It has no tool. Its answer is one cause and one
  next step from fixed lists. Anything else is thrown away. An answer never
  starts, widens, prolongs, ends or delays an action, and never lowers, closes or
  silences an incident. Its next step is text, never a button.
- **DEF-14 Money has a ceiling.** Each provider has a daily and a monthly ceiling
  and a number of calls per day. The worst cost of a call is reserved in one
  database step before the call and stays spent when the answer does not come. A
  provider that charges more than the reservation is not asked again that day.
- **DEF-15 Everything is recorded** with the reason: incidents and actions in
  the database until 180 days after the incident ended, decisions of a person in
  the append-only audit of the backoffice.
- **DEF-16 No counter-attack.** No scan, no probe, no request to an address that
  attacked. No firewall change: the server is shared with other projects.
- **DEF-17 Only the owner** sees the defence area of the backoffice and changes
  it. No role can open it.
- **DEF-18 An order is exact and short-lived.** An approval names the clients that
  the owner saw, for one process, and is thrown away after some minutes. The
  backoffice shows what was asked and what each server confirmed. The stop
  command of a server wins over every choice made before it: only a newer one
  starts the defence again.
- **DEF-19 Silence is not calm.** A server that stopped reporting is shown as
  unknown, never as off or quiet. The area always says what it cannot see.

## 2. What is protected

1. Personal data: accounts, device keys, prices tied to a person, photos,
   station and company documents, help reports.
2. The trust in prices: official data, community confirmations, moderation.
3. Money: subscriptions, webhooks, company billing, coins.
4. Control: owner key, employee keys, servers, database, release signature,
   Android signing key, Cloudflare and domain.
5. Availability: price lookup first, contributions next, pages after that.
6. The other projects on the same server.

## 3. Parts

```
request → edge → API ─ shared cache ─ guard (count, contain) ─ limits ─ handler
                                        │        ▲
                                        │        └ mode and orders, every few seconds
                                        ▼
                      incidents and status ──→ primary database ←── backoffice
                                                    │
                                                    ▼
                              worker: notices (ntfy) · AI diagnosis · spending
```

- **API, on each server.** The only place that knows the address of a client,
  and only in memory. Each process has a random name; its incidents, its status
  and the orders for it carry that name. It reads the mode from the primary
  database and writes a summary there, through the small connection that already
  carries the usage counts. It starts at `off` until the first reading. Two
  minutes without a reading and it starts no new containment; the ones in force
  end by themselves.
- **Worker, on the primary.** Sends the notices, asks the AI, keeps the spending,
  and closes the incidents of a process that is gone. It has no public port. The
  keys of the providers are in a Secret that only its container receives.
- **Backoffice, area Defesa.** Mode asked and confirmed, state of both servers,
  incidents with diagnosis, measures in force, spending, and the decisions of the
  owner. Its network fence stays: from another network the area does not exist.
- **Command on the server.** `/ops defense …` talks to the API of the same
  container through a local socket. It stops the defence at once without the
  database, then tries to store `off` for everybody, and says which of the two it
  did. It is the only place that shows an address.

When the database is away, no incident reaches the worker. The private metrics of
the API still show mode, contained clients and open incidents, and the host check
notices the lost database on its own route.

## 4. Threats

*Already there* lists what holds each threat back before this module. *Offered* is
what the defence proposes in `suggest`, or does alone in `act` where the private
policy says so.

| Threat | Already there | Signal | Offered | A person | Way back |
|---|---|---|---|---|---|
| Flood from few clients | Edge cache, allowance per client, rooms | One client far above a crowd | Slow that client on reads | Edge rule if it goes on | Expires; release |
| Flood from many clients | CDN protection, edge cache, rooms | Total of reads, reads refused for lack of room | None: a smaller allowance for all hurts crowds and spares the attack | [Overload](../operations/overload.md), challenge at the edge | Remove the rule |
| Copying the whole price base | Pagination, allowances | One client reads too many different records or pages of a list | Slow that client on reads | Offer the commercial API, edge rule | Expires; release |
| Guessing keys, codes, invitations | Long random secrets, attempt limits in the database | Refused proofs per client and in total | Slow that client on proofs | End sessions, rotate | Expires; release |
| Mass sign-up, draining of e-mail codes | Quotas per network, proof of possession, global breaker | New accounts and codes in total | None | Pause sign-up, block contributors | Unblock |
| Refused writes and photos | Trust rules, moderation, photo checks | Refused writes per client | None | Moderation | Audited decision |
| False prices that are accepted | Trust rules, confirmations, moderation | None here: [price trust](../product/README.md) owns it | None | Moderation, invalidate | Audited decision |
| Forged payment or store webhooks | Signature, replay window, provider query | Refused webhooks | None | Check the provider, rotate the secret | New secret |
| Stolen session or owner key | Short sessions, network fence, audit | Refused entries inside the fence, notice of each change of mode | None | End sessions, new key | New key |
| Search for weak points | Strict input, no debug routes | Unknown routes of one client, server errors | None | Read the logs, fix | None needed |
| Compromised dependency or release | Pinned and signed releases, scans, review | Alerts of the repository, unexpected digest | None | Stop the release agent, go back one release | [Going back](../operations/rollback.md) |
| Compromised server | Least privilege, isolated containers, no public database | Host check, unknown process or login | None | Cut it off, promote the other, rebuild | [Two servers](../operations/two-servers.md) |
| Taken domain or CDN account | Second factor at the provider | Outside check, notice of the provider | None | Recover the account at the provider, check records and rules | Restore the saved [rules](../operations/edge-cache.md#cdn-rules) |
| Leaked secret | Secret scans, encrypted copy | Alert of a provider, unknown use | None | Rotate, list what it opened | New secret |
| Theft of data | Ownership checks, redacted answers, audit | Unusual exports, reads of the audit | None | Close the way, evidence, [communication](incident-response.md#5-communication) | Fix and test |
| Ransom or loss of a server | Follower, encrypted copies outside, restore drills | Host check, outside check | None | Never pay first; restore clean | [Recovery](../operations/recovery.md) |

Detection inside the API cannot see an attack that never reaches it. Pages and
images are the job of the CDN and of the outside check.

## 5. Detection

Each rule compares one count of a sliding window with the private policy.

| Rule | Counts | Base severity | Can contain |
|---|---|---|---|
| `flood` | Reads of one client that the shared cache did not answer | high | reads |
| `harvest` | Different public records and pages of lists that one client read with success | medium | reads |
| `guessing` | Refused proofs of identity of one client; one that expired (`410`) and the proof of a new device key do not count | medium | proofs |
| `write_abuse` | Refused writes of one client | medium | no |
| `probing` | Unknown routes of one client | low | no |
| `flood_spread` | Reads that the shared cache did not answer, all clients | high | no |
| `overload` | Reads refused for lack of room or time, all clients | high | no |
| `guessing_spread` | Refused proofs in total, from several clients | high | no |
| `signup_burst` | New accounts and requests for e-mail codes in total | medium | no |
| `webhook_forgery` | Refused calls to the webhooks | medium | no |
| `admin_attempt` | Refused entries to the backoffice from inside its fence; a right key that still needs its [code](../product/backoffice.md) does not count | high | no |
| `failures` | Server errors, all clients. Lack of room and a part that is switched off (`503`) are not errors | medium | no |

One rule has at most one open incident in each process. New clients join it, so an
attack with a thousand addresses is one incident and one notice, not a thousand.
It closes after a quiet time and opens again as the same incident when the attack
comes back within some hours.

**Severity.** `low`: recorded. `medium`: one summary of all of them a few times a
day. `high`: notice at once. `critical`: urgent notice. It rises one step when the
count is many times the threshold or when a limit of the defence is reached. It
never falls while the incident is open. Cheap noise cannot use up the notices of
`high` and `critical`.

## 6. AI diagnosis

- **Port.** One small interface with three formats: `decisions` (a model that can
  answer only with one of the given options), `openai` (chat completions) and
  `anthropic` (messages). Address, model, key, timeout, prices, ceilings and
  order come from configuration. The next provider is asked when one fails; no
  call is repeated.
- **When.** Once when an incident of `medium` or more opens, again when it gets
  more serious, and when the owner asks. The last calls of the day are kept for
  the owner.
- **Answer.** Cause: flood, scraping, credential guessing, sign-up abuse, content
  abuse, payment abuse, search for weak points, defect of the product, normal
  peak, unclear. Next step: watch, slow the clients, edge challenge, end sessions,
  rotate a secret, contact the provider, fix the product. The words shown to the
  owner are ours, never the model's. The area shows it as a guess, after the
  facts of the rule, without a percentage: nobody has measured how often it is
  right.
- **Provider.** OpenCode comes first, with a decision model: its documentation
  allows any program to call these, while its chat models are meant for coding
  agents. The owner accepts the terms of each provider before turning it on, and
  keeps a prepaid balance without automatic top-up: that is the ceiling no error
  of ours can pass.

## 7. Limits of this design

- It is no substitute for the CDN, for fixing a defect or for a person.
- People behind the address of an attacker may wait longer while it is slowed.

## 8. Proof

- Unit tests with a controlled clock for each rule, limit, expiry and release.
- A normal busy day, with crowds behind one address, must cause no action.
- Hostile text in every field of a request must not reach an incident, a notice
  or a question.
- Two processes, a restart, a lost database, a late order and a full table.
- A replay on `127.0.0.1` with the real router, and a table exercise of the
  procedure. No load, probe or attack is ever run against a real server.
