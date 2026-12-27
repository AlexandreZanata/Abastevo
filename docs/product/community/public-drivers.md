# Public driver profiles and rankings

B-BR-DRIVER-PROFILE-01. Count distinct community price observations whose
latest decision is VALIDATED. Hidden and deleted observations, suspended or
deleted accounts and blocked or erased contributor identities are ineligible.
A retry of a submission or a second decision does not add another contribution.
An account groups its currently bound active contributors by a separate
random public alias, which stays the route key. Never reuse a login alias.
When the account has a confirmed public name, the one its owner chose for the
community (owner decision 2026-12-17), every ranking and profile shows that
name instead of the alias; otherwise the alias is shown. Payments and votes
never enter the calculation.

BUC-DRIVER-PROFILE. Browse the top contributors in Brazil, a state or a
municipality. The filter uses the station state and seven-digit IBGE code,
never the driver's location. Break ties by public alias. Open a profile
for the national total. Profiles contain just the alias, the optional public
name, count and a flag for the optional public photo. No account ID, token,
contact, login alias, individual price trail or station list appears in these
results.

B-BR-DRIVER-PHOTO-01. A signed account owner explicitly publishes, replaces
or removes their own photo. Accept only bounded upright baseline JPEGs up
to 512 KiB and 1024 pixels per side. Remove metadata without another lossy
compression pass, unless strong compression is on
([B-BR-M08](../../security/media-location-policy.md)): then the stored and served
copy is the compressed one. Serve the stored bytes through the API from private
storage.
Recheck ownership in both reservation and publication transactions. Removal,
replacement or account deletion revokes access immediately. A bounded cleanup
pass retries abandoned uploads and retired originals until storage confirms
absence. Do not publish images automatically from an identity provider.

B-BR-DRIVER-PHOTO-02. A signed account reports the photo a public profile
shows now. Reasons: `SEXUAL`, `VIOLENCE`, `HATE`, `HARASSMENT`,
`IMPERSONATION`, `ILLEGAL`, `SPAM`, `OTHER`. There is no free text. The
server resolves the alias to the exact published photo. A missing photo
refuses like an unknown alias (404) and the owner's own photo refuses with
`driver-profile.own-photo`. One report per reporter and photo: a repeat
returns the first receipt (`replayed`). New reports are bounded to 10 per
account per rolling 24 hours (429 with `Retry-After`). The report opens or
joins the single open moderation case for that photo (`DRIVER_PHOTO`, target =
the private photo id, operator-only). Neither the case nor any response
names the reporter or the reported account. A report alone never hides the
photo, suspends an account or changes the ranking.

B-BR-DRIVER-PHOTO-03. An operator decides the case through the audited
moderation actions. `INVALIDATE` removes the photo in the same transaction as
the audit record: public reads stop at once and the private object follows the
normal cleanup. It acts only on the reported photo. If the owner already
replaced or removed it, the action refuses without changing the newer photo
and the operator closes the case with `RESOLVE`. `DISMISS` keeps the photo.
The account stays active and keeps its alias, contributions and ranking.
The same account cannot publish the removed image again: the server compares
the SHA-256 of the sanitized bytes and of their compressed copy, whatever the
compression switch says now, and answers
`driver-profile.photo-removed` (409). A different image is accepted. An edited
copy has another digest, so a new report is needed for it.

B-BR-DRIVER-PHOTO-04. Reports live as long as their case: closed cases and
their reports go 12 months after the closing. Account deletion erases the reports the
account filed and the digests of photos removed from it. Reports about its
photos stay with the case, which holds only the photo id.

B-BR-DRIVER-PHOTO-05. The owner reaches the same My public profile page from
Community › Contributor ranking, from Profile and from Manage account. The two
new entries appear only for a signed account. Before the preview, the owner
frames a square of the selected image: drag it, zoom from 1× to 4× and turn it
a quarter at a time. Zoom stops before the square holds fewer than 128 source
pixels per side. Only the pixels inside the square are encoded; the rest of the
selection never leaves the device. The preview shows that exact square, and
B-BR-DRIVER-PHOTO-01 still governs publication.

When Perfil reopens, keep only the current owner's latest photo. Replacing
or removing it invalidates a decode in progress. A failed request for a
previous owner must never delay a new owner's photo or Premium check or
clear a badge the server already verified for that new owner.

B-BR-DRIVER-PHOTO-06. A published photo stays available until its owner
replaces or removes it, moderation removes it or the account is deleted. No
storage lifecycle expires `driver-photos/` objects; only the cleanup pass of
B-BR-DRIVER-PHOTO-01 deletes them. On the owned host the API always relays
signed requests for the private bucket through its own HTTPS origin, to the
storage beside it (loopback) or to the owned storage Service. The relay
recomputes each signature with the configured key and refuses (403) every
request that is not a valid, unexpired query-signed PUT, GET, HEAD or DELETE of
one object: header signatures, `X-Amz-*` headers and extra query parameters
never reach storage, and only the content type, length, `If-None-Match` and
`Range` are passed on. API and worker must hold the same storage key. With
`ANPFUEL_R2_INTERNAL_ENDPOINT` set, API and worker connect to the storage
Service directly and leave the public path to operator tools. The one-day
expiry of that bucket applies only to the evidence (`q/`, `f/`), organization
(`org/`) and training (`training/`) namespaces.

BUC-DRIVER-PHOTO-REPORT. From another driver's public profile with a photo, a
signed account chooses Report photo, picks a reason and sees that the report
was received. A signed-out reader is sent to sign in, and the report never
runs by itself afterwards. Profiles offer no block action.

## HTTP API

The [OpenAPI contract](../../../contracts/openapi/v1.yaml) defines the
routes under `/v1/community/drivers`. Responses use `no-store`. The monthly
ranking (`/monthly`) and the own place (`/standing`) follow B-BR-COIN-23 and
B-BR-COIN-25 of [Abastevo Coins](coins.md).

| Method and suffix | Result |
| --- | --- |
| GET `/ranking` | An `items` list with at least one validated price per listed driver. Default limit 20, maximum 50. |
| GET `/{public_alias}` | National profile, including a zero count for a bound account without valid prices. |
| GET `/{public_alias}/photo` | Sanitized JPEG or 404 when absent or no longer public. |
| POST `/{public_alias}/photo/report` | Signed report of the current photo with one `reason`. Returns `receipt` with `report_id`, `reason`, `created_at` and `replayed`. |
| POST `/me` | Signed owner's public profile. |
| POST `/me/photo` | Publish only with `publish=true` and standard Base64 in `jpeg_base64`. |
| POST `/me/photo/remove` | Revoke the active image and cancel pending replacements. |

For state rankings send `state=MT`. Add `municipality_code=5103403` for
Cuiabá. Omit both for Brazil. Missing or inconsistent state and city pairs
return 400. A driver object contains `public_alias`, `public_name` (the
confirmed public name or `null`), `contributions` and `has_photo`. The same
alias and name appear in all scopes. A regional ranking therefore reveals that
a named driver takes part in that region. Never infer a home address
or current position. Anyone can view and copy a published photo. The API
validates image structure and strips metadata. It does not review the
depicted content before publication; reports do that afterwards.

Each POST signs the original JSON body with the account-bound contributor
key and includes the standard session envelope (`family_id`, `access_token`).
The owner comes from the validated session. A superseded upload and an image
moderation removed from this account return 409 with different codes. A failed storage transfer returns 503 and preserves the previous
published photo. Re-read the profile after an uncertain write result.

Migration 000308 gives existing bound accounts a separate random pseudonym
and assigns one to newly bound accounts. Migration 000309 creates the
private object ledger. Deletion forgets the pseudonym and retires the
objects. Objects under `driver-photos/` use private S3 credentials.
The worker claims up to ten cleanup tickets every minute, retries failed
deletions after two minutes and confirms absence before removing a ticket.
Interrupted uploads become eligible after five minutes. Roll back binaries
without rewriting either migration. Keep a compatible cleanup worker until
pending and retired objects are drained.

Migration 000319 adds the `DRIVER_PHOTO` case target, the report receipts and
the removed-image digests. Grant the runtime role again after it, as after
every release with new tables.

## Android profile and photo controls

Open Community and choose Contributor ranking below the forum entry. A signed
account also opens My public profile directly from Profile › Public profile
photo and from Manage account › Public profile photo; back from that page
returns to where it was opened. The
selected city supplies the state and IBGE code. Without a city, the list
starts at Brazil and local filters open the city selector. Each of the
three lists shows up to twenty drivers by public name, or by alias when an
account has none. Opening an entry loads its
national total separately. My public profile uses the existing signed
session. Returning from a profile refreshes the selected ranking.

The system image picker grants access to one selection. Android reads up
to 16 MiB in memory, corrects orientation, flattens transparency over white
and scales the longest side to at most 512 pixels without upscaling.
An opaque sRGB bitmap discards source metadata. The encoder tries JPEG
quality 90, 94, 98 and 100 in order, accepting the first result within
512 KiB whose decoded pixels reach mean RGB SSIM of at least 0.90 over
8×8 blocks against the rendered reference. This measures compression
fidelity at avatar size. Resizing discards detail from larger originals,
and a JPEG may exceed the size of a very small source file.

After the pick, the Crop photo page shows the image under a square frame with
a circle guide for the avatar. One finger drags, two fingers or the zoom
slider zoom, and Rotate turns the image a quarter. Reset returns to the whole
centred square. Use crop encodes only the framed square. The source bitmap is
held in memory only while the crop or preview page is open.

The app shows the full optimized square including corners outside the circular
avatar crop. Only an explicit Publish photo action sends its bytes. Back
from the preview returns to the crop; back from the crop and Cancel discard
the selection. The same signed account, key and session
family must remain available to publish or remove a photo. An ambiguous
write failure refreshes the profile on retry instead of repeating a write.
No raw URI permission or preview is persisted.

Another driver's profile with a photo shows Report photo. The action opens a
page with the eight reasons and sends only after the user picks one. The
result stays on that page: received, already reported, photo no longer
available, daily limit, sign in or retry. A removed image answers with its own
message instead of the generic failure when the owner tries to publish it.
