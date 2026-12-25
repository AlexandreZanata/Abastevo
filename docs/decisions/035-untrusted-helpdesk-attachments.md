# ADR-035: Helpdesk attachments are untrusted bytes

## Status

Proposed with the helpdesk module ([rules](../product/helpdesk.md)).

## Context

People must be able to send screenshots and screen recordings. Every byte is
chosen by the sender. The service runs on one VPS with a distroless runtime
and private object storage.

## Decision

1. Accept two containers only: JPEG and MP4. Size, hash and part count are
   declared first and verified against the received bytes.
2. Upload through the API with a short capability bound to one reservation,
   one part number and one expiry. The server derives the number and exact
   length of the parts from the declared size. No storage credential reaches a
   client.
3. Keep parts under `helpdesk-q/`, which no read path serves and which expires
   after one day. Keep processed files under `helpdesk/`, with a random key per
   file and no expiry rule; the module deletes them. Never reuse the evidence
   prefixes or content-addressed keys.
4. A job rewrites each picture by decoding and encoding it again, after the
   existing structure and pixel limits. Only the encoder output is stored, and
   it stays within the size bound of a picture. The same decoded pixels give the
   small copy (320 px, 64 KiB), stored beside it under `helpdesk/`, so hostile
   bytes are decoded once.
5. A job checks each recording against an explicit list of boxes and codecs and
   refuses other layouts. It accepts one media box, blanks every box, field and
   child that playing does not need, and zeroes the media bytes that no kept
   sample uses, so that dropped tracks and appended data do not survive. It
   never decodes the media.
6. Serve processed files from API routes on the same origin, streaming from
   storage only the requested range, with a deadline that grows with its size.
7. Bound what one sender holds: unfinished reservations lapse and are capped
   per account, and transfers have places per account and client address apart
   from price photos.
8. Treat report files as disposable: they are left out of the media backup.
9. Ship the module switched off (`ANPFUEL_HELPDESK_ENABLED`), because manifests
   and server scripts are applied by hand after a release.

## Rejected

- Signature antivirus: about 1 GiB of resident memory, and it does not stop a
  crafted media file.
- Server transcoding: adds a large native parser to the runtime and CPU load
  on the only node.
- Arbitrary files or log uploads: no way to make them safe to open.

## Consequence

A recording reaches support with its original media stream. Without decoding,
the server cannot tell what the coded samples and the codec configuration hold:
a file may still carry chosen bytes inside them, including a second format that
tolerates leading data. It is only ever served as `video/mp4` or `image/jpeg`
with `nosniff` and a sandbox policy. A flaw in the viewer's media decoder
remains the residual risk, contained by that decoder's sandbox.

Many accounts together can still fill the budget or the transfer places for as
long as they keep renewing; accounts are free. Text keeps working then, the
operator is warned at 80 % and the switch turns the module off.
