# Public driver profiles and rankings

B-BR-DRIVER-PROFILE-01. Count distinct community price observations whose
latest decision is VALIDATED. Hidden and deleted observations, suspended or
deleted accounts and blocked or erased contributor identities are ineligible.
A retry of a submission or a second decision does not add another contribution.
An account groups its currently bound active contributors by a separate
random public alias. Never reuse a login alias or a user-selected name.
Payments and votes never enter the calculation.

BUC-DRIVER-PROFILE. Browse the top contributors in Brazil, a state or a
municipality. The filter uses the station state and seven-digit IBGE code,
never the driver's location. Break ties by public alias. Open a profile
for the national total. Profiles contain just the alias, count and a flag
for the optional public photo. No account ID, token, contact, display name,
individual price trail or station list appears in these results.

B-BR-DRIVER-PHOTO-01. A signed account owner explicitly publishes, replaces
or removes their own photo. Accept only bounded upright baseline JPEGs up
to 512 KiB and 1024 pixels per side. Remove metadata without another lossy
compression pass. Serve sanitized bytes through the API from private storage.
Recheck ownership in both reservation and publication transactions. Removal,
replacement or account deletion revokes access immediately. A bounded cleanup
pass retries abandoned uploads and retired originals until storage confirms
absence. Do not publish images automatically from an identity provider.

## HTTP API

The [OpenAPI contract](../../../contracts/openapi/v1.yaml) defines all six
routes under `/v1/community/drivers`. Responses use `no-store`.

| Method and suffix | Result |
| --- | --- |
| GET `/ranking` | An `items` list with at least one validated price per listed driver. Default limit 20, maximum 50. |
| GET `/{public_alias}` | National profile, including a zero count for a bound account without valid prices. |
| GET `/{public_alias}/photo` | Sanitized JPEG or 404 when absent or no longer public. |
| POST `/me` | Signed owner's public profile. |
| POST `/me/photo` | Publish only with `publish=true` and standard Base64 in `jpeg_base64`. |
| POST `/me/photo/remove` | Revoke the active image and cancel pending replacements. |

For state rankings send `state=MT`. Add `municipality_code=5103403` for
Cuiabá. Omit both for Brazil. Missing or inconsistent state and city pairs
return 400. A driver object contains `public_alias`, `contributions` and
`has_photo`. The same alias appears in all scopes. A regional ranking
therefore reveals participation in that region. Never infer a home address
or current position. Anyone can view and copy a published photo. The API
validates image structure and strips metadata. It does not review the
depicted content or offer a photo-specific reporting queue.

Each POST signs the original JSON body with the account-bound contributor
key and includes the standard session envelope (`family_id`, `access_token`).
The owner comes from the validated session. A superseded upload returns
409. A failed storage transfer returns 503 and preserves the previous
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

## Android profile and photo controls

Open Community and choose Contributor ranking below the forum entry. The
selected city supplies the state and IBGE code. Without a city, the list
starts at Brazil and local filters open the city selector. Each of the
three lists shows up to twenty public aliases. Opening an entry loads its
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

The app shows the full optimized photo including edges outside the circular
avatar crop. Only an explicit Publish photo action sends its bytes. Back
and Cancel discard the preview. The same signed account, key and session
family must remain available to publish or remove a photo. An ambiguous
write failure refreshes the profile on retry instead of repeating a write.
No raw URI permission or preview is persisted.
