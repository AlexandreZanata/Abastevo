# ADR-032: A second server as a live follower of the first

The owner added a second server on 2026-12-22, to share the load and to take
over when the plan of the first one ends in February 2027, without losing data.
One server keeps the primary database and every write. The other holds a live
copy, answers the public reads, and becomes the primary by a planned change or
when the first one dies. Operation: [two servers](../operations/two-servers.md).

- **PostgreSQL streaming replication**, part of the database we already run
  ([ADR-005](005-modular-monolith-and-postgresql.md)). Two primaries would need
  conflict rules for every table; measured load is far from needing them.
- **Asynchronous.** Waiting for the second server on each write would make every
  write depend on both servers and the network between them. A server that dies
  without warning can take its last moments with it.
- **Promotion by a person.** Two servers cannot tell a dead neighbour from a
  broken link. An automatic choice needs a third witness.
- **One API program.** It finds out by itself whether its database is a copy.
  Only anonymous reads on one tested list leave the primary's server, so a person
  always sees their own change.
- **TLS over TCP between the servers**, because the provider dropped the UDP of
  WireGuard after a large copy.
- **No Redis, no shared file system, no second cluster member.** Each would be
  one more thing that both servers need to answer a reader.
