# Backoffice: team, roles and reviews

The admin panel (`admin-web/`) serves the owner and the owner's employees. The
owner keeps the single administrative key of
[admin tiers](admin-tiers.md) §2; each employee has a personal key and only the
permissions of the roles the owner gave. Rule IDs: `B-BR-BO-*`; use cases:
`BUC-BO-*`. Public staff badges (admin tiers §5) are a different thing: they
credit an app account and open nothing here.

## 1. Permissions

The catalog is code (`admin/domain/permission.go`). A role is a named set of
these permissions that the owner creates and edits.

| Permission | Opens |
|---|---|
| `accounts.read` | [Account directory](admin-accounts.md), search and detail |
| `accounts.benefits` | Granting and revoking tiers |
| `accounts.badges` | Public staff badges |
| `accounts.names` | Resetting the public name of an app account (BO-45) |
| `contributors.read`, `contributors.manage` | Contributor queue; decisions, links and hiding |
| `forum.read`, `forum.publish`, `forum.comments` | Editorial list and [agenda](forum/contract.md) (B-BR-FOR-20); writing, scheduling and publishing; pending comments |
| `moderation.read`, `moderation.decide`, `moderation.block` | Reports and reported content; decisions; blocking a contributor |
| `helpdesk.read`, `helpdesk.reply` | [Help reports](helpdesk.md): queue, report and attachments; answering, resolving and closing |
| `claims.read`, `claims.documents`, `claims.decide`, `claims.authority` | Station requests; opening the PDFs; deciding; suspending or ending a representation |
| `companies.read`, `companies.manage`, `companies.support` | Company list and pilots waiting; approval, suspension and reactivation; support requests |
| `coins.review`, `coins.manage` | [Coin](community/coins.md) totals, review queue, photos and decisions; program state and suspension of one account |
| `usage.read` | Usage funnel |
| `sources.read` | [State of the data sources](../operations/source-health.md), for administrators; `audit.read` does not open it |
| `audit.read` | Audit |

Team management and ending every session belong to the owner and are not
permissions, so nobody can raise their own access or someone else's. The
[owner indicators](../operations/owner-overview.md) (site, store, regions,
subscriptions and service health), the
[health of the modules](../operations/module-health.md) and the
[Pauta affiliates](pauta-affiliates.md) (commissions) are also the owner's
only.

## 2. Rules

- **BO-01** Every `/v1/admin/*` route names one permission, `any` (own session)
  or `owner` in one table. A route missing from the table refuses every
  employee. A test walks the composed router and fails on a missing route.
- **BO-02** Permissions are read from the database on every request, together
  with the session. Removing a role, suspending or removing a person takes
  effect on the next request; no token carries a permission.
- **BO-03** A mutation checks the person, the permission and the session again
  inside its own transaction, holding the person's row, so a removal that
  commits first always wins.
- **BO-04** A refused permission answers `403 admin.forbidden`, changes nothing
  and says nothing about the target.
- **BO-05** The owner invites a person by name. The answer shows a single-use
  invitation (`abv_invite_` + 43 base64url characters, 32 random bytes) once.
  It expires after 72 hours; a new invitation cancels the earlier one. A retry
  of the same command answers without the value. A person whose end date has
  passed cannot be invited again (`409 team.state`): the owner changes the date
  first, because nobody could use that invitation.
- **BO-06** The person exchanges the invitation for a personal key
  (`abv_staff_` + 43 characters) shown once to them only. The owner never sees
  it, so an audited action belongs to that person. The server stores SHA-256 of
  both values; the entropy makes a slow hash unnecessary. The login page empties
  the key and the invitation at every sign-in and sign-out, and sends one
  acceptance at a time, because the second would say that the invitation was used.
- **BO-07** Login, limits, cookie, CSRF, idle and absolute times, network fence
  and refusals are those of ADM-03 to ADM-09, with the same answer for an
  unknown, suspended, expired or removed person.
- **BO-110** When the server ends a session, the login page says "Sua sessão
  terminou. Entre de novo para continuar." The panel remembers the page that was
  open, in memory only and only if it is a page of the panel, and opens it after
  the sign-in if the person may. An address typed or reloaded is asked for in
  the same way. After 25 minutes without an answer of the session, five before
  the idle limit, the panel says when the session ends, by the idle or by the
  absolute limit, and offers `Continuar`; after that time, as when the computer
  slept, it says that the session ended. It never keeps a session alive by
  itself. A key that was accepted while the panel did not open says so.
- **BO-111** `Sair` empties the pages at once and remembers nothing. If the server
  does not confirm the end, the login page says that the session may still be open
  in this browser and offers `Tentar sair de novo`, which repeats the same
  operation. What proves the old session is kept in memory for that only, and
  leaves with a confirmation, a new sign-in or the page.
- **BO-112** A form of the panel sends one command at a time: a second click sends
  nothing, and the page says `Enviando…` and then what was done. A command whose
  answer was lost keeps its operation, so sending the same content again recovers
  the first result (B-BR-ADM-14) and does not act twice. The server knows an
  operation only within its session: after a new sign-in the person looks at the
  record first. Changed content, or the same content after another command, is a
  new operation. In Fórum, Contas, Contribuidores and the companies that wait for
  their approval, the buttons rest meanwhile, also those of a row that is drawn
  then. In Fórum, Contas, Chamados and the same companies, a failure that arrives
  when its record is no longer on screen says which one it was. A decision that
  empties a queue also updates its number in the menu.
- **BO-113** Leaving a page, or the panel, empties its records, totals and pages
  (B-BR-PORTAL-06), and an answer that arrives later writes nothing, nor does it
  hold the page back when the person returns to it. In Fórum,
  Agenda, Chamados and Contribuidores what was typed, and the open forum post,
  wait in memory for the same person, so an ended session loses no text there.
  Elsewhere the typed text belongs to the open record and leaves with it. The
  search and the filter of a list wait too, except in Contas. The option that
  skips the GitHub check of a link does not wait: it is off after a link and when
  its page is left. `Sair`, or another person at the sign-in, empties all that
  waits, and a command on its way is then not repeated, waited for or spoken of.
  A form whose record is no longer open says so.
- **BO-116** An answer that does not come within 30 seconds, more than any limit
  of the server, is given up: the page says so and its buttons work again. A
  command adds that trying again never does it twice (BO-112). The panel tells
  three failures apart: no connection, a refusal of the server, and a defect of
  the panel itself, which it never calls a network failure. Every code of the
  administrative routes has a text without internal words, and a test compares
  both. A code that is not known yet is shown with the sentence that asks to
  report it.
  A plain `404` is the network fence (ADM-08) or an area that is switched off. At
  the sign-in the page says that the network may have changed and that waiting
  does not help; elsewhere it names both reasons.
- **BO-117** Who may only read gets no form that the server would refuse. The text
  of a forum post is shown as text, a contributor request without its decision,
  and the panel does not ask for what the person may not read.
- **BO-08** Suspending, removing or re-inviting a person ends their sessions in
  the same transaction. A person can have an end date; past it they cannot
  return from a suspension (`409 team.state`) until the owner changes the date.
  A suspended person comes back in one of two ways: a return keeps the personal
  key, and a new invitation cancels it for good, for a key that somebody else
  may have. Removal is final and keeps the name for the audit.
  `Encerrar todas as sessões` in Equipe signs out everybody, the owner included,
  with a reason. It changes no key, and the page says that a leaked key is
  replaced first.
- **BO-09** Role names are unique; a role has 1 to 32 permissions of the
  catalog. Editing uses the revision that was read; a stale one is `409`. A role
  in use can be archived, and then opens nothing.
- **BO-10** Every mutation and every opened document writes the append-only
  audit in the same transaction, with the person who acted. The audit page shows
  the start of the keyed hash of the address (`endereço`), so two addresses can be
  told apart without being shown. A row without a session is `Sem sessão` when it
  came from an address and `Servidor` when it was done on the server. The action
  is chosen by its name; an action that has none yet is found by its code.
  The name of who acted shows only what that person, or the owner, did (ADM-10),
  until `Todas as pessoas` is pressed. The rows of the earlier filter leave when a
  new one is asked for, so without an answer none stays under another name.
- **BO-11** At most 200 people who are not removed and 50 active roles.
- **BO-52** The panel offers ready roles that most teams need. The first is
  "Revisor de fotos", with `coins.review` only. A ready role is created at its
  first use, by its own button or together with the person who gets it, and is
  then a role like any other: the owner may edit or archive it. "Mudar cargos"
  changes only the roles of a person who already works here, without a new
  invitation. The change takes effect on the next request (BO-02), and the open
  panel of that person shows or hides the areas on the next click. The audit
  keeps the roles before and after.

### Moderation

- **BO-20** The queue lists open cases, highest priority and oldest first, by
  type. The detail adds the reported content that is already public or was
  public, its state and the earlier decisions. The state of a forum item is what
  a reader gets: removed and rejected first, then hidden, then draft, waiting
  for review or published. It never shows who reported. A
  quality report is itself the case, so its private text is shown, and so is
  the note of a charging observation that waits for its review. A forum case
  says how many people reported the item and shows the five newest texts they
  wrote, each with its reason and without the account. They are read live from
  the reports, so an erased account takes its text with it. A text can still
  identify its author by its own words.
- **BO-21** Decisions are the operator actions of
  [the runbook](../operations/moderation-feedback.md) and run the same code:
  audit, visibility and jobs commit together. `BLOCK` needs `moderation.block`.
- **BO-22** Hiding a station comment (`INVALIDATE` on `COMMENT`) also changes
  its visibility in that transaction.
- **BO-23** A closed case never reopens; a concurrent second decision is `409`.

### Station requests

- **BO-30** The queue lists open requests to represent a station, oldest first,
  with station, registered CNPJ, role, state, number of documents and the hour
  the last one expires. Two open requests for one station are marked as
  competing.
- **BO-31** Documents need `claims.documents`. Each opening is audited before
  the first byte is sent. The answer is `application/pdf`, `no-store`,
  sandboxed and never a storage address. An expired document answers `404`, also
  when it ends while the storage is read. A document opens only while its
  request is under review: after the decision it shows as `CLOSED` and answers
  `404` until it is erased (BR-CLAIM-012). A repeated idempotency key shows no
  document: one key opens one document once. The screen gives only a PDF to the
  browser's viewer and tells the reviewer not to follow links or fill in fields:
  the sender wrote the document.
- **BO-32** The bytes are checked against the stored SHA-256 before they are
  shown; a difference is `503`.
- **BO-33** Approval states what was checked (identity, authority and CNPJ),
  needs a document that is still available, an active account and the same
  registered CNPJ as when the request was made. The registered CNPJ is the
  active one of the official station registry. It creates one narrow grant,
  records the company as the station's operator and shows the public badge.
  The decision sends back the `snapshot` of the request that the reviewer
  read. When another document arrived, one left, a company changed or the
  request took another step, it is refused with `409` `station-claim.changed`
  and the reviewer reads again (BR-CLAIM-015).
- **BO-34** Denial and requests for more information need a reason that the
  person who asked will read. Internal notes stay in the audit.
- **BO-35** Nobody decides a request of the app account linked to them.
- **BO-36** A representation can be suspended, reactivated or ended with a
  reason, which stays in the back office. A suspension also needs a text for
  the person, with why and how to contest, which their request shows while it
  lasts (BR-CLAIM-020). It takes effect on the next check of the station surface. Ended is
  final. A new
  request never lifts a suspension: the suspended representation is
  reactivated or ended first.
- **BO-37** Receiving requests from the public stays behind
  `ANPFUEL_STATION_CLAIMS_ENABLED` (default off), because it starts the
  collection of personal documents. It needs private storage, a device
  signature over the whole body and a session of the same account. An account
  has one open request for each station: a second one answers `409`
  `claim.duplicate-open`, and repeating the first one with its key returns it
  (BR-CLAIM-007). Editing the
  profile, official replies, prices and agreements stay closed either way.
- **BO-38** Deleting an account ends its open requests and representations and
  makes its documents due at once. The private storage sweep runs every
  minute, deletes the bytes first and then marks the record, so a failed
  deletion is tried again and no copy outlives its 24 hours by more than one
  pass. One account
  keeps at most 6 documents. When storage gives no clear answer, the record
  stays so that the sweep still deletes the bytes; the bucket rule for
  `claims/` is the second barrier.

### Companies

The page **Empresas** (`/admin/pilots/`) has the pilots that wait for approval
and the list of every company, with suspension and reactivation. It exists only
with `ANPFUEL_ENTERPRISE_ENABLED`. The rules are B-BR-EMP-648 (approval),
B-BR-EMP-69 and 70 (what a suspension stops) and B-BR-EMP-686 to 689 (the list)
of the [enterprise contract](../enterprise/contract.md); the story is
BUC-EMP-369. `GET /v1/admin/organizations?state=&name=&cursor=&limit=` needs
`companies.read`; the commands need `companies.manage`. A suspension sends no
message: the company sees the notice in its own panel, so tell the owner.

Approving, suspending and reactivating a company, asking for support access and
changing a Pauta affiliate need a sign-in of at most 15 minutes ago. An older
session that is still live gets `403 admin.sign-in-required`, changes nothing and
stays signed in, so the text already typed is not lost. A session that ended gets
`401`, as everywhere.

### Coin visits

The rules are B-BR-COIN-10 to -13 of [Abastevo Coins](community/coins.md). The
routes under `/v1/admin/coins` work with the program on or off, because visits
already made still need a decision. The page is **Moedas** (`/admin/coins/`).

- **BO-40** The queue has only visits that can still be approved, the first
  photo to expire first. The detail shows the prices sent, the flags and what
  the team decided before about the driver, under the public alias: how many
  visits it approved, refused and marked as fraud. The account ID needs
  `coins.manage`.
- **BO-41** A photo opens like a station document (BO-31, BO-32): audited before
  the first byte, checked against the stored SHA-256, `no-store`, sandboxed,
  one key for one photo. It opens while the visit is pending and the photo has
  not expired; after that it is `404`. `photo_until` is when the evidence cleanup
  may delete the photo, 22 hours after its upload began. Without the stored photo
  a visit cannot be approved, only rejected or marked as fraud.
- **BO-42** Nobody decides a visit, or changes the suspension, of the app
  account linked to them. Fraud states the days of the suspension, or 0 for no
  end. A lifted suspension stays in the answer with `active: false` and the time
  it ended, because it still covers the visits made during it.
- **BO-43** The page opens with `coins.review` or `coins.manage`, and each part
  needs its own: queue, detail and totals the first, the account view the second.
  Whether the program is on is shown as information; nothing in the panel changes
  it.
- **BO-44** The panel draws the photo inside the visit, without an address to
  copy or open again. It leaves the page with the visit, with the page and at
  `photo_until`. The panel offers the approval only after the photo was opened
  there, because the review is that comparison (B-BR-COIN-10). An approval without
  a written reason is audited as "Preços conferidos com a foto"; the other
  decisions need one. Every decision asks for a confirmation that says its effect.
- **BO-50** The page says how many visits wait, for how long the oldest one has
  waited and when the first photo expires. Photos with less than six hours left
  are counted apart, there and on the first screen. A visit that closes with zero
  coins when nobody decides (B-BR-COIN-11) carries that warning in the queue; the
  server answers it from the rule of the release itself. The page asks again
  only when a person asks, so an empty chair does not keep a session alive.
- **BO-51** Six hours before the first waiting photo expires, the operator
  route sends `coin_reviews_due` with the number of photos, and again four hours
  later ([monitoring](../operations/monitoring.md#alert-catalog)). It names
  no visit, station or person.

### Public names

- **BO-45** A person with `accounts.names` can reset the public name of an app
  account that is not deleted, with a reason. The stored name is removed and
  every public line that carried it shows the account alias: station comments
  read it live, and the forum topics of that account signed with exactly that
  name (ignoring case and repeated spaces) are signed again in the same
  transaction: with the alias when it is a generated one, and with no signature
  when it is a username the person chose, which topics never showed.
- **BO-46** A reset is not a sanction. It sends no notice, blocks nothing and
  does not end a session: the person may choose a name again, under the usual
  [name rules](../security/free-account-access.md).
- **BO-47** The removed name is personal data: the audit, the stored command
  result and the answer never repeat it. The audit keeps who acted, the account,
  the reason and that a name existed. A reason with the words of the name, in
  any case and spacing, answers `400 account.reason-repeats-name` and changes
  nothing. A name written in another way still passes: do not quote it.
- **BO-48** The reset, its forum lines and the audit commit together. A repeated
  command returns the first answer; an account without a name, or a deleted one,
  answers `409 account.no-public-name` and records nothing.
- **BO-49** The command does not reach text the person typed elsewhere: a topic
  signed with another name is moderated in the forum, and contributor and driver
  profiles keep their own controls.

`POST /v1/admin/accounts/{id}/public-name/reset` takes `{"reason": "..."}` and
answers `{"account_id": "...", "alias": "..."}`.

### Forum page

- **BO-114** `Publicar` publishes the text that the server has. While the form has
  another one, it stops and asks to save or undo it. `Rejeitar`, `Ocultar` and
  `Exibir` still run, because hiding is urgent, and leave the text as it is.
  Opening another post, or the same one again, or creating a draft asks before it
  discards a text. An answer never replaces a post that was opened later, nor what
  was typed after it was asked for.

### Help reports

The rules of a report are [Help reports](helpdesk.md) (B-BR-HELP). The page is
**Chamados** (`/admin/helpdesk/`).

- **BO-53** The queue lists the reports of one state, by default those waiting
  for support, the longest wait first, under the public name of the account and
  its number (`#128`). Conversa also shows the start of the last message, after
  `Suporte:` when support wrote it. Each row says since when the report is in
  its state (`waiting_since`): another message of the person changes the last
  message, not the wait. The queue never shows an e-mail, a key or an
  account ID (B-BR-HELP-07). The first screen and the menu count the reports
  waiting for support.
- **BO-54** `helpdesk.read` opens the queue, one report with its messages and
  diagnostics, and its attachments. `helpdesk.reply` adds answering, resolving
  and closing. The panel offers only the actions the server lists for that
  report and person. An answer can also mark the report resolved. Closing is
  final and asks for a confirmation. Neither resolving nor closing starts while
  an answer is written and not sent, or still on its way. When a command is
  refused because the report changed, the written answer and reason stay while
  an answer is still possible. A command that fails after its report left the
  screen says which report it was.
- **BO-115** An answer that is being written, with its reason and its choice to
  resolve, waits in memory when the report leaves the screen, and is back on its
  form, with `Seu texto não enviado foi mantido.`, when the report opens again.
  A text on its way is not one of these, unless its sending fails. `Sair` and
  another person empty them (BO-113).
- **BO-55** Answers, resolutions, closings and opened attachments are audited
  as `admin.helpdesk.reply`, `.resolve`, `.close` and `.file`. The panel states
  a fixed reason for an answer and for an opened attachment; for a resolution or
  a closing the reason is optional and a fixed one is used when it is blank.
  Neither the audit nor the stored command result carries the message text.
- **BO-56** An attachment opens only when the person asks. The server audits the
  opening before it gives the address, which works for 5 minutes and only for
  who asked (B-BR-HELP-04). The panel points an image or a video at it, keeps no
  copy, fetches nothing of a recording before play and drops the address when
  the report or the page is left. The panel shows no thumbnail: a file is a
  tile until it is opened.
- **BO-57** The page has two views of the same data, chosen by the switch
  `Conversa | Protocolo`. **Conversa**, the default, puts the queue beside the
  chat: the person's messages are black bubbles, support's are white with an
  outline and the label `Suporte`. **Protocolo** shows the queue as a table and
  one report with its number, a step bar (`Em análise`, `Respondido`,
  `Resolvido`; the last reads `Encerrado` when closed), the status in words and
  the messages as a timeline. Choosing a view changes presentation only:
  nothing is requested, and written text and opened files stay. The address
  keeps the choice (`?view=protocolo`); nothing is stored in the browser. The
  page does not read again by itself.

### Second factor (optional one-time code)

A person of the backoffice, the owner included, may protect their login with a
code from an authenticator application. Nobody is made to enrol. The code is
asked only of someone who confirmed an enrolment, and only while the server has
its sealing key.

- **BO-60** The feature exists only with `ANPFUEL_ADMIN_TOTP_KEY` (32 random
  bytes in base64). Without it there is no enrolment and login is exactly as in
  B-BR-BO-07, also for a person who enrolled before. A malformed key stops the
  server at start.
- **BO-61** The code is RFC 6238: SHA-1, 6 digits, 30 seconds, one step of
  clock difference each way. A time step is accepted once: the same code, or an
  older one, is refused afterwards, the confirmation code included.
- **BO-62** The secret is 20 random bytes, stored sealed with AES-256-GCM and
  bound to the person, so a row copied to another person opens nothing. It is
  shown only in the answer that starts the enrolment.
- **BO-63** An enrolment is pending until a valid code confirms it; a pending
  one is never asked at login and a new start replaces it. A confirmed one is
  replaced only after it is disabled or reset. A person acts only on their own.
  Starting asks for the person's own key again, so a session alone cannot bind
  an authenticator. A wrong one is `403 admin.key-refused`, counts against the
  login limits and starts nothing.
- **BO-64** Starting gives 10 recovery codes of 80 random bits with the secret,
  shown once, stored as SHA-256 and each usable once in place of the
  authenticator code after the confirmation. They come before activation so
  that a lost answer to the confirmation locks nobody out. A new start replaces
  them. Confirming also ends every other session of the same person in the same
  transaction, so a session opened with the key alone does not outlive it.
- **BO-65** At most 5 refused codes per person in any 15 minutes, from any
  address, since the last accepted one. Then every code, a right one included, is refused until the oldest
  of them leaves the window, except an unused recovery code, which cannot be
  guessed. Starting again does not clear the count; an accepted code does,
  because only the person has one, so the count is of the codes refused since
  the last accepted one. Disabling has its own count
  of 5, so a session alone cannot lock the person out of login. A missing code
  is not a refused one and counts nothing, and neither is a right code whose
  time step was already used: it is refused and counts nothing. Refused codes
  count against the person, not against the login limit of the address.
- **BO-66** Disabling asks for an authenticator or recovery code. It deletes
  the secret and the recovery codes.
- **BO-67** Start, confirmation, refused code, recovery code used, disabling
  and reset write the append-only audit in the same transaction, never with the
  secret or a code. A right key sent without a code at login, and a used code
  sent again, are audited once per person and address in 15 minutes.
- **BO-68** An operator with server access can reset one person, with a reason.
  The reset ends every session of that person in the same transaction.
  On the server that only follows the primary database it changes nothing and
  says to run it on the primary.
  Removing a person deletes their second factor.

At login the code is judged only after a right key: without a code the answer
is `403 admin.code-required`, with a refused one `403 admin.code-refused`, and
no session is opened. The person's own state and changes are under
`/v1/admin/second-factor`; steps in
[the runbook](../operations/backoffice-second-factor.md).

### Defence

The area **Defesa** (`/admin/defense/`) shows and controls the
[active defence](../security/active-defense.md). What the defence itself may do
is in `B-BR-DEF-*`; these are the rules of the screen.

- **BO-80** Only the owner opens it and reads or writes `/v1/admin/defense*`. No
  role can receive it.
- **BO-81** The first line answers "is somebody watching?" with one of: `Vigiando`,
  `Desligada`, `Desligada, sem confirmação`, `Desligando`,
  `Esperando a confirmação`, `Parada`, `Parada em um servidor`, `Sem notícias`. Its
  words come from the mode in force on each server, never from the one chosen. A
  server that stopped reporting is never shown as calm, and is named also when the
  defence is off. While it may still hold somebody, the page does not say that
  nobody is slowed.
- **BO-82** What was asked and what each server confirmed are two different things.
  After an order the page reads again for one minute and shows the real answer of
  each server, a refusal included; without one it says that nobody confirmed. It
  never reads on a standing timer. A new reading keeps what the owner marked.
- **BO-83** `Parar tudo` is on every tab. It asks one question, needs no reason
  typed, and ends every measure on both servers. It never waits for another
  order, nor for a reading of the page; any other order that could not go out says
  so.
- **BO-84** A mode above what the servers allow is shown, disabled, with the reason.
  The words of `Agir` name the rules that the policy of the servers lets act
  alone.
- **BO-85** An incident shows the counts first. The answer of the AI comes after
  them, is called a guess, has no percentage and uses only our words.
- **BO-86** An approval lists the connections that the owner saw and slows only the
  marked ones. One that shows up later, or that was released, is not marked by
  itself. The screen says
  that many people can share one connection.
- **BO-87** A connection has a random name. The screen never shows an address, an
  account or a text of a request, and says what it cannot see.
- **BO-88** The owner may judge an incident as `Ataque de verdade` or `Alarme falso`.
  That measures the defence and changes no measure.
- **BO-89** Every order writes the audit with its reason. The AI area shows what was
  spent against each ceiling. The switch of the AI never changes the mode, and the
  mode never changes the switch of the AI.

### Work that waits

- **BO-100** A forum topic waits for review while it is `PENDING_REVIEW` and
  visible: a new one, or one that its author edited (B-BR-FOR-09). The first
  screen and the menu count it for a person with `forum.publish`, who may publish
  or reject it. News and drafts of the team are not in this count.
- **BO-101** The first screen counts the [data sources](../operations/source-health.md)
  that need somebody (B-BR-HEALTH-10), for a person with `sources.read`. Nothing
  is decided about them in the panel: the page only reads.

### Health of the modules

**Saúde dos módulos** (`/admin/modules/`) shows the owner which parts of the
product keep their [contract](../operations/module-health.md). It changes nothing.

- **BO-118** The page says first whether everything works. Each open problem
  follows, the worst first: the sentence of what failed, what it means, since
  when, and the release that ran then. Then come all modules with their answers
  of the last day and the sentence, the rule and the last look of each check, and
  at the end the last 50 incidents. A level is a word: `Funciona`, `Com falhas` or
  `Parado`. When nobody has looked for 20 minutes the page says that first and
  never that everything works; a look without an answer is counted apart. The
  first screen shows the owner how many modules have a problem, and `—` when it
  cannot know.

## 3. Use cases

| ID | Actor | Flow | Key failures |
|---|---|---|---|
| BUC-BO-01 | Owner | Creates a role, invites a person, gives roles | duplicate name 409, unknown permission 400 |
| BUC-BO-02 | Employee | Exchanges the invitation, keeps the key, logs in | used or expired invitation 401, limits 429 |
| BUC-BO-03 | Owner | Suspends, returns, invites again or removes a person | their next request is 401; a return or an invitation past the end date 409 |
| BUC-BO-04 | Moderator | Opens a case, reads the content, decides | missing permission 403, closed case 409 |
| BUC-BO-05 | Reviewer | Opens a station request, reads the documents, decides | document without permission 403, stale CNPJ 409 |
| BUC-BO-06 | Owner | Suspends or ends a representation | already ended 409 |
| BUC-BO-07 | Anyone in the team | Sees the pending work they may handle, on the first screen and beside the area in the menu | counts of other areas are absent; an area that could not be counted comes with `unavailable: true` and does not hide the others; 503 only when none could be counted |
| BUC-BO-08 | Reviewer | Opens a coin visit, compares the photo with the prices, decides | expired photo 404, own visit 403, already closed 409 |
| BUC-BO-09 | Manager | Finds an account by its ID or from a visit, reads its balance and visits, suspends it or lifts the suspension | never joined 404, own account 403 |
| BUC-BO-10 | Moderator | Opens an account, resets an offensive public name with a reason | missing permission 403, no name or deleted 409, unknown 404 |
| BUC-BO-11 | Owner | Gives the ready role of photo reviewer to a new or an existing person, and takes it away | access already ended, stale revision 409 |
| BUC-BO-12 | Support | Opens a waiting report, reads it, opens an attachment, answers and resolves or closes | missing permission 403, closed report 409, attachment removed 404 |
| BUC-BO-13 | Anyone in the team | Starts an enrolment with their key, keeps the recovery codes, adds the secret to the authenticator, confirms with a code | wrong code refused, too many 429 |
| BUC-BO-14 | Anyone in the team | Disables their own second factor with a code | wrong code refused |
| BUC-BO-15 | Operator | Resets the second factor of a person who lost the authenticator and the recovery codes | nobody enrolled: nothing changes |
| BUC-BO-16 | Owner | Sees an alert of the defence, reads the incident, slows or releases a connection, changes the mode or stops everything | screen older than the last change 409, incident over 409, mode above the ceiling 400 |
