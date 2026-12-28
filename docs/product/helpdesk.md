# Helpdesk: problem reports with screenshots and screen recordings

A signed account reports a problem, attaches pictures or a short screen
recording, and talks to support. Support answers from the admin suite. The
person reads and replies in the Android app or on a computer.

The module is `helpdesk`. It is unrelated to the organization support tool
(`orgsupport`). User-facing name in Portuguese: "Ajuda e chamados".
Attachment safety is decided in
[ADR-035](../decisions/035-untrusted-helpdesk-attachments.md).

## B-BR-HELP-01 Who can open a report

- Only a signed account. Accounts are free.
- The app shows the entry in Perfil only after the server answered the list for
  that account, so nobody is led to a form while the reports are off. It appears
  by itself when the operator turns them on, without a new app version.
- At most 3 reports not yet resolved, 10 new reports in 30 days and 30
  messages in one hour per account. The limit of 3 applies to opening a new
  report: a reply that reopens a resolved report is accepted even above it.
- Client tokens are unique per account and operation (report, message, file
  reservation). A repeated send returns the first result; the same token with
  another body is refused.
- Every read and write is filtered by the owning account. Another account's
  report, message or file answers as not found.

## B-BR-HELP-02 Text

- Category: `APP_ERROR`, `MAP`, `PRICES`, `ACCOUNT`, `PAYMENT`, `OTHER`.
- Subject 4 to 120 characters, message 1 to 4000.
- Plain text only. Control characters (except line breaks) and bidirectional
  override characters are removed. No surface renders it as markup.
- Diagnostics are app version, operating system version and device model. The
  person sees them before sending. No location, log or identifier is attached.

## B-BR-HELP-03 Attachments

- Two kinds and nothing else:
  - picture: JPEG, at most 3 MiB, 12 megapixels and 8192 px per side. Clients
    convert other formats before sending.
  - recording: MP4 with H.264 or HEVC video and optional AAC audio, at most
    20 MiB and 90 seconds (one extra second is accepted, for encoder rounding).
- At most 5 per message, 20 per report, and 200 messages per report.
- The client never names a file. The server creates every identifier and key.
- A file is reserved for one account. A message may use it only when the
  account and report match, processing succeeded and nothing used it before.
- A file is usable only after the server processed it. A refused file is
  deleted and shown as refused, with the message kept.
- A stored picture is rewritten and at most 3 MiB: one that grows is encoded
  with less quality, and refused if it still does not fit.
- With strong compression on, the rewritten picture is stored smaller
  ([B-BR-M08](../security/media-location-policy.md)). Its size in pixels and
  bytes is then the one of the stored picture.
- A stored recording keeps the tracks that play and blanks the rest; every time
  it declares stays within the duration bound.
- A processing job that used every attempt runs again when the owner sends the
  same file once more.
- A ready picture also has a small JPEG copy, at most 320 px on its longest side
  and 64 KiB, made from the decoded pixels of the rewrite. A picture whose copy
  cannot be made or stored is ready without one. A recording has none.

## B-BR-HELP-04 Isolation

- Unprocessed bytes are never served to anyone, support included.
- Processed files are served by the API on its own origin, never by storage,
  with a fixed content type, `nosniff`, `no-store` and no user-supplied name.
  The person gets a link for one file that expires in 5 minutes. The admin
  suite uses its signed-in route, which requires a permission and is audited.
- The server does not decode video. It never fetches an address found in a
  message.
- The small copy of a picture is offered to the owner only, never to the admin
  suite. Its address is bound to the file and to the copy, so it opens nothing
  else, and it is served with the headers, lifetime and limits of the file.

## B-BR-HELP-05 Capacity

- Attachments travel in parts of 1 MiB, so a weak connection resumes instead
  of restarting. Once a part is authorized and has a transfer slot, size
  its private buffer from the reservation. Reject a short or long part before
  it takes a storage slot. Still distinguish a size above 1 MiB (413) from a
  mismatch within the limit (400), even with no Content-Length.
- Per account: 20 file reservations per hour, 100 MiB per day, 150 MiB stored
  at any moment, and 40 MiB of reservations still waiting for bytes.
- All reports together store at most the configured budget (default 5 GiB),
  counted when the file is reserved. Over it, new files are refused and text
  still works. The operator is warned at 80 %.
- In these limits a picture counts 3 MiB until it is processed. A stored
  picture also counts its small copy.
- A reservation holds room for 30 minutes, and for 2 hours after each part.
  Then it counts in no limit of stored bytes, its parts leave storage and
  sending the same token again is a new reservation under every limit.
- Processing runs outside the request, on its own lane, one file at a time.
- Report transfers use their own slots, so they never delay price photos: 32
  parts may be arriving, 4 go to storage at a time and 64 files are read. One
  account holds at most 2 arriving parts and 6 downloads, one client address 8
  and 12; over it the answer is 503 with `Retry-After`. One address also has 10
  transfers a second, 200 at once (429).
- A client waits about 90 seconds on a busy part before it gives up, with longer
  pauses each time, never shorter than `Retry-After`. On Android and on the
  computer, a delay longer than the remaining 90-second budget stops the
  automatic retries for that part. Sending again resumes the reservation.
- A download streams from storage only the range it asks for, and has one
  minute plus a second for each 64 KiB to finish.

## B-BR-HELP-06 States

| State | Meaning | Next |
|---|---|---|
| `WAITING_SUPPORT` | new, or the person replied | support reply, resolve, close |
| `WAITING_USER` | support replied | person reply, resolve, close |
| `RESOLVED` | support marked it solved | a reply reopens it; closes after 7 days |
| `CLOSED` | final | read only |

`WAITING_USER` without a reply for 30 days closes. The person and support can
close at any time.

Each report summary, the owner's and the support queue's, says who wrote the
last message and shows its start as one line of at most 120 characters.

## B-BR-HELP-07 Answers

- A support reply creates an account notification (B-BR-NOTIF-01) that opens
  the report.
- Support sees the account's public name, never the e-mail or a key.

## B-BR-HELP-08 Computer access

- The account key sign-in works as in the other web areas.
- Any account can instead create a code in the app, from its normal session.
  The code has at least 40 bits, is stored hashed, works once for 10 minutes
  and opens a helpdesk session of 1 hour.
- A helpdesk session is its own credential, accepted only by helpdesk routes.
  It can never reach other account data and cannot create another code.
- The computer page is `https://abastevo.com.br/chamados/`, not indexed and
  not linked from the site header. It shows whose reports were opened and says
  to type only a code created on your own phone. A report opened there carries
  no diagnostics.
- Suspension, deletion and signing out everywhere end codes and sessions.

## B-BR-HELP-09 Screen recording

- Before recording, the app says what will be captured: everything on screen,
  notifications included. The system then asks for its own permission.
- A visible notification stays while recording, with a stop button. Recording
  stops at 90 seconds or 20 MiB.
- The recording permission and service stay out of the released manifest until
  the Play declaration is accepted. Until then the person records with the
  system recorder and picks the file.
- Nothing is sent until the person watches or discards it and taps send.
- The person can instead pick pictures or a recording with the system photo
  picker, which needs no storage permission.

## B-BR-HELP-10 Retention and privacy

- Files are deleted 30 days after the report closes, and after 180 days even
  if it is still open. The small copy of a picture goes with its file, whatever
  removes it.
- Report text is deleted 12 months after it closes.
- Account deletion removes reports, messages and files. The account export
  includes reports and messages.
- Unfinished uploads are deleted after 24 hours.

## Release conditions

- A client offers a new report only after the server has answered the list. While
  the reports are off or unreachable it says so and offers to try again, so
  nobody writes a report the server will refuse.
- The help reports are off until the operator switches them on, after the steps
  in [backup](../operations/backup.md#before-turning-help-reports-on), and are
  accepted by a smoke test with a recording over 5 MB.
- The Play Console declaration for the `mediaProjection` foreground service is
  accepted before a build with in-app recording reaches `main`.
- Privacy policy, terms and Data safety describe report files before release.

## B-BR-HELP-11 Recovery without attachment storage

The daily copy keeps the conversation and excludes attachment bytes. Only
when rebuilding into a fresh, isolated database and a verified empty, dedicated
attachment store, retire missing ready files and expire outstanding uploads
before restoring triggers. Keep the original message links, upload history
and rate limits. Clear part receipts and release the storage reservation.
Never enqueue a storage deletion for this adjustment.

**BUC-HELP-11.** After this recovery the owner and support can read the original
messages. Missing attachments cannot be served or attached to another message.
The owner can start an interrupted upload again from part zero under the usual
limits. A live promotion or a restore with surviving objects uses a different
procedure. See [recovery](../operations/recovery.md).
