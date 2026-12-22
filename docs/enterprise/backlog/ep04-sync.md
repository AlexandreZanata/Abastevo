# EP04 — Offline synchronization

Task IDs, titles, phase, cut, type, effort, priority and dependencies
follow the existing [generated index](INDEX.md). Task descriptions
were reconstructed from the [offline synchronization specification](../offline-sync.md), [privacy and security](../privacy-security.md) and [validation scenarios](../testing.md).

Local F1 requires M0 closure and protected integration of the current
ADR-019 construction batch. See the
sequencing decision.

The enterprise queue preserves the approved account, server origin and organization partition. C1 attachment validation uses synthetic receipts. The F4 late-intake and device-cleanup tasks retain their separate gates.

### EMP-OFFL-007 — Clock skew produced by the server and carried to the member
- **Meta:** module OFFL · phase F1 · cut C1 · priority P0 · type API · size M · state TODO
- **Objective:** Flag an operation whose device clock differed from the server clock beyond the organization's limit.
- **Rules and use cases:** BR-OFFL-008, BR-TIME-002, BR-TIME-006, VAL-23 (f)
- **Depends on:** EMP-OFFL-002, EMP-PLAT-015
- **Read first:** [offline synchronization specification](../offline-sync.md) §§4 and 10.1–10.2, [time rules](../business-rules.md#5-time--br-time)
- **Scope:** in: a clock sample in the delivery request, `CLOCK_SKEW` in the receipt and every reader that accepts it · out: changing authority or rewriting occurrence time
- **Areas:** existing: `AssessClockSkew` and the stored `clock_skew_limit_seconds`, which no route uses; the app parses, keeps and shows `CLOCK_SKEW` · proposed: the wire field, the producer and the removal of the "no warnings" checks in the intake of expenses, fuelings, incidents, checklist runs, tracking and late operations
- **Steps:** Sign with the time of the challenge in both apps. Version the delivery request with the device's send time. Assess it once per request against the limit of the organization. Store the flag with the receipt and let each intake accept it.
- **Deliverable:** A skew flag that a member and a reviewer can see, on an operation that was decided as usual.
- **Acceptance:** A clock 12 minutes ahead with a limit of 5 flags every operation of the batch and keeps the declared times. Requests of older apps, without the sample, are never flagged and never refused.
- **Negative cases:** Skew without a flag, a flag that changes a result, a sample treated as authority and a resend that changes the stored receipt.
- **Validation:** V-DOM, V-SYNC · migration: none beyond the stored receipt · rollback: stop producing the flag and keep stored receipts readable
- **Risks and assumptions:** The device half is proved: separate occurrence and receipt times, offsets, missing or malformed zones, future declarations and unchanged declarations. Without a server producer the flag cannot appear. The signed request itself carries the clock of the device: the server refuses a proof created more than 300 seconds ahead, and the 120-second life of a proof refuses a clock that is more than 2 minutes behind. With the default limit of 5 minutes no delivery with a wrong clock arrives, so the apps must first sign with the time of the server challenge and send the device clock as the sample.
- **Done when:** VAL-23 (f) passes against the real server.
