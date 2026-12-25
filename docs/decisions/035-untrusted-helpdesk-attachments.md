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
   existing structure and pixel limits. Only the encoder output is stored.
5. A job checks each recording against an explicit list of boxes and codecs,
   refuses other layouts and turns every unneeded box into empty space. It
   never decodes the media.
6. Serve processed files from API routes on the same origin, with range
   requests and their own deadline.
7. Treat report files as disposable: they are left out of the media backup.

## Rejected

- Signature antivirus: about 1 GiB of resident memory, and it does not stop a
  crafted media file.
- Server transcoding: adds a large native parser to the runtime and CPU load
  on the only node.
- Arbitrary files or log uploads: no way to make them safe to open.

## Consequence

A recording reaches support with its original media stream. A flaw in the
viewer's media decoder remains the residual risk, contained by that decoder's
sandbox.
