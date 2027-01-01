# Forum Abastevo product contract

Owner: maintainer. Scope: the Android and iOS clients and the existing Go backend.

The execution plan owns task order;
the [architecture](../../backend/forum/architecture.md) owns proposed
persistence and wire contracts. Existing product/privacy rules prevail outside
this explicitly bounded addition. No deployment or source activation is implied.

## Product decision and delivery boundaries

Forum is a reading and discussion destination reached from Community. Community
continues to show its city, contribution action and existing price activity.
Forum is not a price contribution, rating, source of station confidence or paid
benefit. Reading and all social participation remain free.

The useful first release is **editorial reading**: entry card, chronological
feed, categories, article detail, original source link, attribution and bounded
offline editorial cache. It can contain original Abastevo editorial text and
individually approved licensed links. It does not require a news crawler.

The complete planned baseline adds, in order: approved-source news collection;
comments and one-level replies with owner controls and moderation; user topics
and bounded search; deterministic data bulletins. Reactions, follows,
notifications, personalized ranking, attachments and public deep links are
deferred extensions. Their absence is not a reason to delay editorial reading.

## Business rules

- **B-BR-FOR-01 — Separation.** The price contribution card always comes
  first on Comunidade, immediately after the city selector; “Fórum Abastevo”
  follows it as a visually distinct secondary card (owner decision,
  2026-11-10; it previously preceded the contribution card). Preserve existing
  bottom-bar destinations, price filters, station routes and contribution
  behavior.
- **B-BR-FOR-02 — Provenance.** A post has exactly one kind: `EDITORIAL`, `NEWS`,
  `TOPIC` or `BULLETIN`. Source identity, source publication time, Forum first
  publication time and update time are distinct. An external news item without
  a trustworthy publication time remains in review. Never substitute crawl time.
- **B-BR-FOR-03 — Rights.** Publication requires a recorded rights decision for
  title, excerpt and any image separately. Feed availability is not permission.
  No copied full article, automatic paraphrasing, hotlinked image or image upload
  in this baseline. An original editorial introduction must not be represented
  as a verbatim publisher summary. Unknown rights keep the candidate unpublished.
  A `NEWS` item needs the title permission of its source, and the introduction
  permission when it has one, to be scheduled, published or changed after it is
  public; without the introduction it may still go out. The words of an
  `EDITORIAL` or `BULLETIN` are ours, so there only the decision about the
  source counts. A post has no image field: the image decision is kept for the
  day it has one.
- **B-BR-FOR-04 — Reading.** Anonymous clients receive only currently published,
  visible post projections and visible comments. Draft, pending, rejected,
  hidden, removed and foreign-owner private records are indistinguishable from
  missing resources. Public output never includes account UUIDs, addresses,
  session credentials, key fingerprints, reporter identity or precise GPS.
- **B-BR-FOR-05 — Authorship.** Every social write and private owner read requires
  a valid account session, existing signed-request proof and live binding of the
  signing contributor key to that account. Derive author server-side. Suspended,
  deleted, expired, revoked and unbound identities refuse. A public staff badge,
  Premium status or payment grants no editing or moderator permission.
- **B-BR-FOR-06 — Text.** Plain UTF-8 text only; reject malformed encoding/NUL
  and blank values after trimming. Proposed limits: title 1–120 Unicode scalar
  values; topic/editorial body 1–4,000; editorial/news introduction 1–400;
  comment/reply 1–280. Introduction is optional when rights permit no excerpt;
  the scalar bound applies when present. An `EDITORIAL` draft may still have no
  body; it is not scheduled or published like that, and an edit does not empty
  one that is public. A post scheduled before this rule keeps its date. Preserve
  meaningful line breaks. Do not interpret HTML, Markdown, scripts, mentions,
  remote embeds or automatic link previews. The body of a post is laid out only
  by its own lines, in both apps and on the web (B-BR-FOR-19): a short line alone
  without final punctuation looks like a subheading, and lines that all start
  with `- ` look like a list. Every other sign stays in the text as written.
- **B-BR-FOR-07 — Categories and regions.** One code-owned primary category per
  post: `FUELS`, `ELECTRIC`, `TRAFFIC_RULES`, `VEHICLES_TECH`, `ROADS_MOBILITY`,
  `DRIVER_ECONOMY`, `ABASTEVO_DATA`. Localize labels in the client. Optional UF,
  IBGE municipality code, Directory station UUID and existing fuel wire enum
  describe subject matter, not the author's whereabouts. Validate municipality
  against UF and station against Directory; no GPS collection is needed.
- **B-BR-FOR-08 — Moderation.** Editorial/news start as `DRAFT`; submissions by
  users start as `PENDING_REVIEW`. Only an authorized operator publishes them.
  Review outcome never follows automatically from report count. A report opens
  or joins an existing case, leaving a legitimate post visible until a reviewed
  decision. Hide/restore is audited; removal and account erasure cannot be undone
  by restore. Report text is not copied into public responses or logs.
  The review queue of comments shows the title of the post and, for a reply,
  the text it answers, empty when that comment was removed. The answer of a
  review has neither, and neither names an account.
- **B-BR-FOR-09 — Owner controls.** Owners can edit/remove their live topics and
  comments. Expected revision is mandatory for edits. An edited published topic
  or comment returns to review and is temporarily absent from public reads;
  previous text is not served as a fallback. Flat top-level comments plus one
  reply level only; no reply to a reply or cross-post parent. A hidden parent
  suppresses its reply subtree from public reads.
- **B-BR-FOR-10 — Replay and concurrency.** A client generates an operation UUID
  before each intent; retries keep that UUID and logical body, refresh session
  and create a fresh proof nonce. At most one create per account/operation UUID
  survives even across devices/keys and after the normal replay window. A
  different logical body conflicts. Edit/remove/report outcomes and database
  quota admission are atomic with their writes; unknown network outcomes do not
  cause a new intent automatically.
  On Android the topic form keeps the operation ID for an unchanged retry
  and gives changed optional fields the same treatment as title and body.
  Only the displayed owner and revision may confirm a removal. A signed-in
  draft, confirmation or receipt is scoped to its account and remains in
  memory only. A guest draft survives the first sign-in without submission.
  Use the existing UF and seven-digit IBGE rules before sending the draft,
  show the field error and keep the entered text available for correction.
- **B-BR-FOR-11 — Bounded admission.** Initial proposed server policies: topics
  3/hour, 10/day and 20 live/account; comments/replies 20/hour, 100/day and 100
  live/account across Forum; reports 10/day/account, one per account/target.
  Enforce both time windows, durable live budgets and body caps transactionally,
  including concurrent different keys. Return 429 and `Retry-After`; do not
  weaken existing account/global flood protections. These are Forum-only policy
  defaults to freeze in FOR-01, not claims about current runtime constants.
- **B-BR-FOR-12 — External links.** Only HTTPS source links, without userinfo,
  fragments or unsafe schemes, are actionable. News links must match the
  approved source's exact host and allowed path scope: the address of the source
  in the register gives both. User text links remain non-clickable in this
  baseline. Opening a source is explicit in the system browser, with the hostname
  visible; never use an in-app HTML renderer.
- **B-BR-FOR-13 — Retention.** Owner removal immediately excludes content from
  reads and clears body/excerpt/alias-bearing revision data; keep only bounded
  non-content tombstone and audit metadata. Account erasure immediately blocks
  writes and hides authored Forum rows, then scrubs references/text in restartable
  batches through existing account recovery. Privacy export includes owned
  Forum records. Restore replay must reapply erasure before public traffic.
  Backups, legal holds and abuse evidence follow the reviewed existing policy;
  no arbitrary new legal retention period is asserted by this plan. The stored
  result of a backoffice command on a comment or a topic keeps only its ID,
  revision, state and visibility, and a repeated command reads the rest live.
  The audit of a topic has neither its title nor its author, because nothing
  can clear the audit later.
- **B-BR-FOR-14 — Offline and freshness.** Only bounded public editorial/news/
  bulletin text is cached; never owner drafts, session credentials or report
  details. Show cache age and offline status. Expire local text after 24h;
  revalidate on return/network recovery. A live 404/hidden/deleted response
  invalidates the cached copy immediately. Social content and writes require
  network; pending writes are not a new background outbox in this baseline.
- **B-BR-FOR-15 — Bulletin truth.** Deterministic templates use accepted immutable
  source revisions and exact integer/decimal quantities. Display dataset IDs,
  periods, geography, fuel, units, sample counts, coverage, methodology version
  and correction status. Official and community facts never become one average.
  No zero denominator, missing-source substitute, estimated electric opening or
  extrapolation to unobserved drivers/stations. Statistical bullets do not
  change authoritative Official/Directory/Charging records.
- **B-BR-FOR-16 — Operability.** Independent default-off read, write, collection
  and auto-publication switches. Disabling a source stops collection and queues
  review of its visible records. Source outage never deletes unrelated posts or
  blocks prices/maps/health. No LLM, paid API, service, Redis, search cluster,
  websocket or constant polling is required.
- **B-BR-FOR-17 — Reactions.** A signed active account (B-BR-FOR-05) may set
  one reaction per published, visible post or comment: `LIKE`, `DISLIKE` or
  `NONE` (clear). Setting is idempotent: repeating the same value changes
  nothing, switching moves the vote, and counts can never go below zero or
  count one account twice. Public reads expose only aggregate like/dislike
  counts; who reacted is never public, and an account reads its own reactions
  through a private owner read. Removed, hidden, pending or rejected targets
  refuse reactions like missing resources. Account erasure deletes the
  account's reactions and their effect on counts. Reactions never change
  moderation outcome, ranking of official prices, trust or payment state.
- **B-BR-FOR-18 — Live conversation and load order.** A conversation loads in
  this order: post, first page of top-level replies, each reply's best answer
  preview, then further replies and answers only on demand, all keyset
  paginated. Reply order is selectable: `relevant` (default in the app: likes minus
  dislikes, newest breaks ties), `recent` and `liked`; the
  API keeps oldest-first as default for older clients. An open conversation
  may follow a server-sent event stream on the existing API (no websocket,
  Redis or new service; B-BR-FOR-16) that announces only already published,
  visible changes: new replies, edits and removals that leave public reads,
  and reaction counts. Events carry public projections only. A slow or
  reconnecting client receives a resync signal and reloads instead of an
  unbounded backlog. New replies are offered behind a "new replies" control
  instead of moving the list under the reader. The stream follows the read
  switch and never replaces the paginated reads.
- **B-BR-FOR-19 — Web projection (SEO-12).** While the read switch is on, the
  enterprise export reads published, visible `EDITORIAL` posts of an approved,
  publication-enabled Abastevo editorial source through a forum-owned export
  port (public projection fields only, never author or account data) and the
  static portal renders them under `/forum/`
  ([B-BR-SEO-08](../../enterprise/portal-routes.md#search-engine-contract-seo-01seo-08-seo-12)).
  The web body follows the Android formatting rules and stays plain escaped
  text. Hidden, removed and rejected posts leave the next export and release.
  News, bulletins, topics and comments are not projected until SEO-13.
  On the static site, give each exported editorial row a locally hosted,
  reviewed illustration. An editorial assignment takes precedence over the
  category image. Apply the same rule after scheduled or manual publication.
  The generator only sees the existing visible export. Never publish a
  schedule, fetch an article image URL or infer permission for third-party
  photos. Include responsive sizes and localized alt text. A standalone
  export without the landing assets retains its text links.
  A change of the feed revision asks for the export check within one minute,
  when no export or portal build is already waiting or running. Hiding a public
  post always changes that revision, from the editor or from a moderation case. Edits made
  during a build join the next one. The scheduled check every six hours stays
  as the recovery path.
- **B-BR-FOR-20 — Scheduled publication.** An administrator who may publish can
  give an unpublished and visible `EDITORIAL`, `NEWS` or `BULLETIN` post a future date, at
  most one year ahead, and a format: `NEWS`, `REPORT` or `ARTICLE`. The format
  only organizes the agenda and never leaves the panel. A `TOPIC` belongs to a
  person and waits for review, not for a date. At most 200 posts wait.
  - Scheduling approves one revision. A later edit or visibility change stops
    the publication until somebody schedules the new text.
  - At its date the worker publishes with the checks of the manual action:
    revision, state and source rights. The normal delay is up to one minute.
    After an outage the late posts go out in date order; none is skipped.
  - A post goes out once, also with two workers or after a restart.
  - A refused publication stays in the agenda with its reason, and never holds
    the other posts. A temporary failure tries again every minute.
  - Cancelling removes the date and keeps the draft. Publishing or rejecting by
    hand ends the schedule.
  - The public feed, the web and the app show nothing about a waiting post.
  - The start screen of the backoffice counts the posts that need a person: a
    refused publication, a text that changed after its approval, or a date late
    by more than five minutes.
  - The same count reaches the operator's phone while it is above zero, so a
    missed date is known without opening the backoffice
    ([`forum_agenda_problems`](../../operations/monitoring.md#alert-catalog)).
    The notice carries the number only: no title, text, person or post
    reference. It repeats when the number changes, or once a day.
  - Scheduling and cancelling are audited. The publication itself is recorded
    as `SYSTEM` with the reference of the action that approved it.

- **User safety.** Reporting a topic in the app, reporting a user and
  blocking a user follow the
  [community safety contract](../community/safety.md)
  (B-BR-SAFE-01…09); a block hides content for the blocker only and never
  changes moderation outcome (B-BR-FOR-08).

## Native iOS forum

The Community entry opens the published feed with opaque server cursors. Like Android, it filters on the server by category, publication type, state, a seven-digit IBGE municipality inside that state, the forum fuel code and a station UUID. Text search covers the posts already loaded on the device, and the screen labels that scope. The detail view keeps the server-ranked top-level comments and loads replies by parent and depth.

Author edits and removals of comments and topics use the private owner read and the matching revision. A topic edit changes the category, title, text, region and fuel and keeps the public alias and station link. An edited comment or topic returns to review. After a comment edit the thread reloads, and the comment reappears when the server publishes it. Reactions use the account session and bound device proof and keep one `LIKE`, `DISLIKE` or `NONE` per target. The server supplies the public tally and the private owner choice. Retrying the same write reuses its operation identifier. The shared [community safety controls](../community/safety.md) govern reports and blocks.

## Use cases and observable acceptance

1. **BUC-FOR-01 Discover/read.** Visitor taps the card, sees real published
   content or an honest empty state, reads a post, opens its original source,
   then returns to the previous Community city/filter/scroll state. Forum works
   without selecting a city. Price contribution remains independently usable.
   A new category, filter or refresh replaces the in-flight page and cursor.
   A previous request ending later cannot change the current list, error
   or pagination controls. Repeated cursors end pagination.
2. **BUC-FOR-02 Editorial publication.** Existing privileged administrator creates
   a draft with source/rights metadata, reviews a preview and explicitly
   publishes a matching revision. Missing rights or stale revision refuses.
3. **BUC-FOR-03 Collect/review news.** Periodic worker fetches an allowlisted
   authorized source, validates bounded metadata and converges on one candidate
   across retries. Unknown category/date/rights or suspicious change enters
   review, not the public feed. Operator can reject, publish or correct it.
4. **BUC-FOR-04 Discuss.** Active signed account submits one comment/reply;
   receipt shows “Awaiting review”. Moderator-approved content becomes readable.
   Visitor attempting to write enters the existing free sign-in journey;
   returning preserves a memory-only draft and never auto-submits it.
5. **BUC-FOR-05 Correct/remove.** Author loads a separate private owner projection,
   edits with current revision or removes. Foreign user gets 404; simultaneous
   edits yield one winner and a conflict. Pending/removed text does not leak.
6. **BUC-FOR-06 Report/moderate.** Signed account reports `SPAM`, `HARASSMENT`,
   `OFF_TOPIC`, `MISINFORMATION`, `RIGHTS` or `OTHER`, optionally up to 200 scalars
   of private detail. Duplicate reports converge. Existing admin tools show
   case/target, reason, actor and audit; hide/reject/restore are explicit actions.
7. **BUC-FOR-07 Open topic.** Signed account submits title/body/category and
   optional coarse region. A safe pending receipt replaces optimistic public
   insertion. Owner can review their submission using the private projection.
8. **BUC-FOR-08 Publish bulletin.** Completed accepted datasets trigger one
   reviewed template output per deterministic key. Same input is a no-op;
   corrected input creates a linked correction. Missing coverage produces no
   bulletin and an operational reason, never fabricated text.
9. **BUC-FOR-09 Exercise rights.** Existing export/deletion flow includes Forum.
   Partial cleanup/restart/restore cannot resurrect content or acknowledge
   completion before Forum cleanup has succeeded.
10. **BUC-FOR-10 React.** Signed account likes or dislikes a post or reply,
    sees the count change at once and can undo or switch. Visitor attempting
    to react enters the free sign-in journey. Counts converge across devices.
11. **BUC-FOR-11 Follow a conversation.** Reader opens a post and sees replies
    ranked as relevant, can switch to recent or most liked, expands answers on
    demand and, while the post stays open, sees counts update and a "new
    replies" control when moderated replies are published.
12. **BUC-FOR-12 Schedule a publication.** Administrator opens the agenda, writes
    a post, picks its format, day and time in Brasília time, and sees it under
    that day. They can edit, move, publish now or cancel it. At the date it
    becomes public without anybody present, then reaches the web forum. A late
    or refused post is marked in the agenda with what to do.

## Launch decisions

Editorial reading can ship after FOR-09 with content ownership and operational
review proven. News collection can remain disabled indefinitely without
pretending it is delivered. Social phases require real operator coverage,
published terms/community policy, abuse handling and privacy tests before their
write switch can be enabled. All moderation is pre-publication initially; its
cost is operator time and delayed discussion, to be measured before any change.

No source is approved by this document. No device, capacity, runtime or legal
acceptance is inferred from a plan. Optional features require their own scoped
contract and tests; they are not silently included in “implement Forum”.
