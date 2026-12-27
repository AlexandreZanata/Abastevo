# Retrying station feedback

The [Android queue](feedback-offline.md) and this server contract ship together.

**B-BR-F-OFFLINE-01.** Pending approval of the draft offline terms, the
server defaults to disabled. Keep `ANPFUEL_FEEDBACK_OFFLINE_ENABLED` off.
The client first checks `GET /v1/feedback/capabilities`. Only a fresh
`idempotent_writes: true` permits delivery. An offline command requires
both a random canonical UUID in `Idempotency-Key` and `offline: true` in
the body. Older servers reject the unfamiliar body field. Legacy online
requests keep their existing contract. Never put keys or credentials in a
URL. Votes and reports require the positive `expected_revision` seen by
the user.

**BUC-F-OFFLINE-01.** After a lost acknowledgement a driver signs in again
and retries the same comment. The active account receives the same comment
ID with its current public view. The service refuses hidden and deleted
comments. It also refuses votes or reports against a different revision.
Retrying an old vote never reverts a newer choice. Retrying a report never
opens a second case or spends a second quota unit.

A receipt stores digests of the key and the command, the owning account for
erasure, and, only for comment creation, the server-issued comment ID. The
command digest incorporates the original random request key. The table
contains no comment text, reason, vote choice, raw key, session or reporter
to target mapping. Keep a receipt until account erasure so a delayed retry
cannot become a new command. One transaction includes the receipt, active
account and session proof, revision and visibility checks, write, applicable
quota, vote tally and moderation case. Reuse with another command or account
returns a bounded conflict.

To roll back, disable the switch before reverting the binary. Keep the
additive table and receipts for a later restart. Never apply an earlier
grants script against a newer schema. The migration recovery test injects
a failed statement, retries the upgrade and checks existing data.
