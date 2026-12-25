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

## B-BR-HELP-04 Isolation

- Unprocessed bytes are never served to anyone, support included.
- Processed files are served by the API on its own origin, never by storage,
  with a fixed content type, `nosniff`, `no-store` and no user-supplied name.
  The person gets a link for one file that expires in 5 minutes. The admin
  suite uses its signed-in route, which requires a permission and is audited.
- The server does not decode video. It never fetches an address found in a
  message.

## B-BR-HELP-05 Capacity

- Attachments travel in parts of 1 MiB, so a weak connection resumes instead
  of restarting.
- Per account: 20 file reservations per hour, 100 MiB per day and 150 MiB
  stored at any moment.
- All reports together store at most the configured budget (default 5 GiB),
  counted when the file is reserved. Over it, new files are refused and text
  still works. The operator is warned at 80 %.
- Processing runs outside the request, on its own lane, one file at a time.
- Report uploads use their own slots, so they never delay price photos.

## B-BR-HELP-06 States

| State | Meaning | Next |
|---|---|---|
| `WAITING_SUPPORT` | new, or the person replied | support reply, resolve, close |
| `WAITING_USER` | support replied | person reply, resolve, close |
| `RESOLVED` | support marked it solved | a reply reopens it; closes after 7 days |
| `CLOSED` | final | read only |

`WAITING_USER` without a reply for 30 days closes. The person and support can
close at any time.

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
  if it is still open.
- Report text is deleted 12 months after it closes.
- Account deletion removes reports, messages and files. The account export
  includes reports and messages.
- Unfinished uploads are deleted after 24 hours.

## Release conditions

- The Play Console declaration for the `mediaProjection` foreground service is
  accepted before a build with in-app recording reaches `main`.
- Privacy policy, terms and Data safety describe report files before release.
