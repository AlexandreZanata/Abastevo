# ADR-036: Rules contain, AI explains, the owner decides

## Status

Accepted on 2026-12-25 by request of the owner. Ships off.

## Context

The product runs on two small servers with one owner. Limits per client, rooms
for reads, quotas and monitoring exist, but each works alone: nobody sees a
pattern, says what it probably is or asks for a decision. Logs hold no address
on purpose, so only the API process can tell one client from another.

## Decision

1. A module `defense` inside the API counts per client in memory, opens incidents
   by fixed rules and can only slow down one client on anonymous reads and proofs
   of identity ([rules](../security/active-defense.md#1-rules)).
2. State that people need (mode, incidents, decisions, spending) is in
   PostgreSQL, on the primary, for both servers. Addresses are not, not even in
   part.
3. The worker on the primary sends notices and asks a replaceable AI provider for
   a diagnosis from fixed lists.
4. The owner sees and commands it in the backoffice. A local command stops it
   without the database.
5. Mode is the lower of a server variable and the choice in the backoffice.
6. Thresholds are private configuration. Without them the module stays off.

## Rejected

- **AI that acts, or writes text for the owner.** An attacker writes part of what
  it reads.
- **A token that changes Cloudflare from the server.** Whoever takes the server
  would take the protection of the domain. Edge steps stay with the owner, with
  ready texts.
- **Blocking at the host firewall, fail2ban, CrowdSec.** The host is shared with
  other projects, traffic comes through the CDN, and one mobile address is many
  people.
- **A smaller allowance for every reader while rooms are full.** Rooms recover in
  seconds. Slowing everybody hurts crowds behind one address and spares an attack
  with few requests from each of many.
- **More room for addresses with many proven devices.** Keys are cheap to
  register, and the follower never sees a signed request. A higher threshold does
  the same without the hole.
- **An hourly review by the AI.** Hundreds of guesses a month for one owner to
  learn to ignore.
- **Redis or a SIEM.** No need at this size, and one more service to protect.
- **Putting addresses in logs or in the database.** A new store of personal data
  for a small gain.

## Consequence

A flood that stops at the CDN is not seen here. The module shares the small
connection of the usage counts, so it adds none to the primary.
