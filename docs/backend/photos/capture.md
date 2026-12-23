# Photo capture authorization contract

Current initial-policy amendment: [ADR-021](../../decisions/021-community-first-contribution.md) / PRM15–PRM21 supersedes mandatory 150m/GPS contribution admission and proximity-based price confidence. Identity, media, privacy and source-integrity checks remain. Historical location evidence and optional nearby geometry retain their original scope; future mandatory proximity is PRM22 DEFERRED.

## B-BR-PC01 / PC06 and BUC-PC02

Signed `POST /v1/photo-captures` requires a fresh proof nonce, an eligible
identity and account, quota, a client capture id as the idempotency key and
an active canonical station. Community v2 accepts a missing location and
checks an optional fix for forgery. Coordinates never enter receipts.
For an account that joined [Abastevo Coins](../../product/community/coins.md)
the server derives a presence band from that fix and keeps only the band
(`NEAR`, `FAR`, `NO_PIN` or `UNKNOWN`, B-BR-COIN-03). The answer never shows it.
Without a band the receipt is issued all the same, and the band never changes
admission, validation or trust. It goes with the receipt after 24 hours; a coin
visit keeps its own copy for the time of B-BR-COIN-20.

The ordinary camera window lasts two minutes. An Android system camera
cannot refresh admission at the shutter, so the app may send
`system_camera: true` with a fresh signed community request before handoff.
That receipt lasts ten minutes for capture. The flag carries no claim
about trust, position or camera provenance. Legacy and development
receipts retain the two-minute ceiling. The server rejects a development
preview requesting the longer window.

Each receipt binds the contributor, key and station. The photo must be
taken at or after issuance and strictly before the camera deadline.
Submission must occur strictly before 24 hours from issuance. Replaying
the same request cannot extend either deadline and changing the body
conflicts. Upload binds exactly one evidence session. Several reviewed
fuel rows may reference that same session. Cropping or retrying preserves
the capture time. Changes to owner, key, station or session fail closed.

Apply migration `000307` before serving extended requests. Existing rows
and ordinary requests keep their deadlines. For compatibility, Android
can submit the ordinary body once with a new proof for the same owner
and key after an explicit HTTP 400 `community.capture-invalid` from a
server that rejects the unknown field before idempotency reservation.
It must respect the returned two-minute limit. Transport failures,
conflicts, permission errors and quota failures never trigger this retry.
An earlier v2 server can consume valid pending receipts using their
stored deadlines after rollback.

Controlled Android tests may inject test-only eligibility through a debug/instrumentation source set. It never grants server proximity, ships in release, bypasses signed backend checks or publishes historical corpus prices. Device test results distinguish this controlled path from genuine physical station acceptance.

Risk: critical location/auth/privacy/SQL. Immediate tests: missing/denied/mock/stale/coarse/negative/nonfinite fixes, 149.9/150/150.1m, absent/unreviewed station, clock skew, auth/owner/key/station isolation, idempotency/conflict/expiry, concurrent receipt use, real PostGIS and migration/recovery. No completion claim until these pass.
