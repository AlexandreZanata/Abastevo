# Feedback moderation runbook

Scope: station/fuel ratings, comments, replies and votes, user reports,
public driver photos and charging observations. Reports, triage, visibility moves, abuse limits plus
account-footprint export/erasure (P14-T05B). Device evidence stays deferred to release.

## Report → triage → action

1. Any active account reports: `POST
   /v1/feedback/comments/{id}/report` with a live session and a
   reason (1–200 chars). Duplicate reports converge on the open
   COMMENT case instead of flooding the queue; the comment flags
   once. Report volume is quota bounded (429 + `Retry-After`).
2. Triage in the moderation queue (OPEN, P2 default for COMMENT).
   `ops moderation queue --operator <id>` prints the open cases of every
   kind as JSON, highest priority and oldest first. Read the next page
   with `--after <next_after>`.
   Cases carry identifiers and the reason only — never reporter
   identity, media, GPS or URLs.
3. Decide with `ops moderation act --case <id> --action
   REVIEW|INVALIDATE|RESOLVE|DISMISS --reason <text> --operator
   <id>` (audited; BLOCK stays contributor-only and refuses
   COMMENT targets).
4. Move visibility to match the decision:
   `ops feedback hide --comment <id> --case <id>` (INVALIDATE)
   or `ops feedback show --comment <id> --case <id>` (RESOLVE).
   The command refuses unless the case is OPEN/IN_REVIEW and
   targets the comment as COMMENT. Author tombstones win over
   later un-hides (deletion is terminal for display): a deleted or
   unknown comment is refused as not found and nothing changes.

## User reports and blocks (B-BR-SAFE-01…09)

1. Signed accounts report the *author* of a public forum topic, comment,
   reply or station comment: `POST /v1/community/user-reports`. The first
   report about an account opens one `COMMUNITY_ACCOUNT` case (target = the
   reported account UUID, P2); later reports join it. The case detail is
   fixed text naming the content reference (`community user report via
   <KIND> <uuid>`); the reporter's optional detail stays in
   `community_user_reports` and is never copied to the case.
2. Review the referenced content and the account's other public content,
   then close the case with `ops moderation act --case <id> --action
   REVIEW|RESOLVE|DISMISS --reason <text> --operator <id>`. INVALIDATE and
   BLOCK refuse `COMMUNITY_ACCOUNT`: hide content through that content's own
   case (forum: FORUM_POST/FORUM_COMMENT; station: COMMENT and
   `ops feedback hide`).
3. Blocks (`/v1/community/blocks…`) are private per-account preferences.
   They never open cases, never hide content for other readers and are not
   a moderation signal.

## Driver photo reports (B-BR-DRIVER-PHOTO-02…04)

Production runs `ops` inside the API container:
`kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops …`.

1. Find the case: `ops moderation queue --operator <id>`. A `DRIVER_PHOTO`
   row carries the first reason and, while the photo is still published, the
   `public_alias` that shows it. Without an alias the owner already replaced
   or removed the photo: close the case with `--action RESOLVE`.
2. Look at the photo at
   `https://abastevo.com.br/v1/community/drivers/<public_alias>/photo`. Do not
   copy it into tickets, chats or Git.
3. Decide:
   - Remove it: `ops moderation act --case <id> --action INVALIDATE --reason
     <text> --operator <id>`. The photo leaves the profile and the rankings in
     the same transaction and the same account cannot publish that image
     again. The account, alias and contributions stay. A refusal saying that
     the photo is no longer published changed nothing: use RESOLVE.
   - Keep it: the same command with `--action DISMISS`.
4. Confirm with `GET …/photo`, which answers 404 after a removal. Responses
   use `no-store`, so no edge or app keeps a copy to purge. The private object
   is deleted by the next cleanup passes.

Write the reason about the content only, never about who reported or who owns
the photo. BLOCK refuses this target: nothing here suspends the account.

## Charging observations (B-BR-EV-13)

A `CHARGING_OBSERVATION` case opens for two reasons: `NOTE_REVIEW` (P3) when a
person writes or changes a note, and a report (P2: `INACCURATE`, `SPAM`,
`PRIVATE_DATA`, `OTHER`). One observation has at most one open case, so the work
is one decision per written or changed note. An observation without a note opens
none. The price and the other fields are public without a review.

| Action | Panel button | Result |
|---|---|---|
| `DISMISS` | Publicar o texto | The note becomes public |
| `RESOLVE` | Manter o relato sem o texto | The price stays, the note does not appear |
| `INVALIDATE` | Retirar o relato | The whole observation leaves public reads; its author still sees it |

Refuse a note with a telephone, name, address, plate or link. Read the text in
the panel: `ops moderation queue` shows identifiers only. When the author
changes or withdraws the note first, that case closes by itself and the decision
answers `moderation.closed`: open the new case. `moderation.target-state` means
that the observation left with its account: close the case with `RESOLVE`. Public
answers are cached for 60 seconds.

## Visibility semantics

- `visible`: default, reads normally.
- `flagged`: under review, reads normally.
- `hidden`: vanishes from public reads and views, with its replies
  and vote tally; stays for audit and for the author's own history
  queries. It takes no vote, report, reply or edit: those answer 404
  like a deleted comment, so the moderated text is preserved. The
  author can still delete it, or contest the decision with a report
  of it. A restored comment works again.
- Author `deleted_at` tombstone: invisible everywhere, takes
  precedence over any visibility move.
- Suspended/deleted accounts cannot write (403/410 at every
  write path); past ratings and comments stay counted and
  readable until moderated or erased.

## Retention of closed cases

A closed case stays 12 months after the decision that closed it, also when it
was opened long before. The daily `moderation-closed` purge then removes it with
its audit rows. Open and triaged cases have no limit. The rule and its fallback
are in [retention](../security/retention.md#per-category-behavior).

## Abuse limits

- Report quota per reporter: 200 comment reports an hour, the write
  allowance of the shared limiter, counted apart from the other writes
  of the account; 429 answers carry `Retry-After`, and denials never
  reveal whether the target exists beyond the 404 shape.
- Reports never grant moderation power: filing against another
  author's comment changes nothing but the case queue.
- Reporter account deletion cannot cascade: cases store no
  reporter identity, so the queue and the flag survive.
- Appeal route: a new reviewed case or fact (moderation
  NextStatus never reopens closed cases); reporters and authors
  re-report or contact support instead of editing history. The report
  of its author is the only way to open a new case for a hidden
  comment; `ops feedback show` then restores it on that case.

## Account-footprint export and erasure

Policy (frozen): suspension/deletion blocks new writes at the gate;
past rows stay counted/readable until this explicit erasure runs.
Erasure tombstones (history stays for audit, aggregates ignore it),
removes the text of every comment of the account, also of the ones
that the author deleted before, and rebuilds every touched rating key
and vote tally from live rows. A comment without text stays as a
deleted mark. The rule covers erasures from migration 000475 on; an
earlier one is not run again.
Votes by the erased account vanish; votes by others on the erased
comments stay; replies by others on erased comments stay readable.

- Export: `ops feedback export --account <id> --operator <id>`
  prints the deterministic `feedback-export-v1` JSON (only that
  account's ratings/comments/votes, sorted; empty sections are `[]`).
- Erase: `ops feedback erase --account <id> --reason <text>
  --operator <id>` prints
  `feedback-erase account=<id> ratings=N comments=N votes=N keys=N
  tallies=N`. Re-running converges zero; after a restore, re-running
  re-tombstones resurrected rows (restore replay uses the same
  command, no separate ledger).
- The content-only operation leaves technical offline receipts in place.
  A delayed retry must not recreate a removed comment on an active account.
  The separate account erasure worker drains receipts in bounded batches,
  separately from contributor replay. After a restore, confirm that account
  erasure has run for deleted accounts before reopening writes. Neither
  feedback nor account exports include technical receipts.
- No public HTTP export/erase path: owner archives and erasures run
  through the restricted operator tool with the reviewed reason.

## Verification

- `cd backend && go test -tags=integration ./internal/modules/feedback/...`
  (flag-on-report, hidden-leak, reporter-deletion plus export/erase
  and G14-exit suites).
- `cd backend && go test -tags=integration ./internal/modules/driverprofile/... ./cmd/ops -run 'Photo|Removal|Report|Deletion|Decisions'`
  (reports, removal, re-upload refusal, erasure and the operator commands).
- `ops feedback hide --comment <id> --case <id>` receipt prints
  `feedback <id> visibility=hidden case=<id>`.
- `ops feedback export --account <id>` prints `feedback-export-v1`
  with only that account's rows.
- `ops feedback erase --account <id> --reason <text>` receipt prints
  `feedback-erase account=<id> ratings=…`.
