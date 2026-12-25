# Anonymous proof-of-possession signature profile

frozen for implementation. Algorithm `ecdsa-p256-sha512`. Changes require a new profile version and fresh vectors; never accept both shapes during a migration without an explicit compatibility window.

## Scope and non-goals

This profile freezes byte-level construction so independent verifiers agree.
It is inspired by RFC 9421 but is NOT a full RFC implementation claim: the
covered set below is fixed, negotiation and`Accept-Signature` discovery are
absent, and RFC 9421's own test suite is reviewed separately before G09
(ADR-007). Vectors here pin OUR profile; cross-library interop replays them.

## Keys and identifiers

- P-256 keys as JWK: `{"kty":"EC","crv":"P-256","x":"…","y":"…"}`
  (base64url, 32 bytes each). Private `d` appears only in test vectors.
- A new key uses the canonical spelling of its coordinates: 43 characters,
  without padding or line breaks, and with the unused last bits at zero. A
  registration or rotation with another spelling is refused with 400
  `identity.bad-body`, so one key has one fingerprint. A stored key keeps its
  spelling and fingerprint, and its signed requests stay valid.
- Key fingerprint (`keyid` value `fp:<hex>`): SHA-256 over the RFC 7638
  canonical thumbprint `{"crv":"P-256","kty":"EC","x":"…","y":"…"}` with
  members in that exact order and no whitespace.
- Signatures transmit base64url of raw `R || S` (64 bytes). DER is never
  accepted on the wire; a DER blob fails closed.

## Covered components (exact set, fixed order)

`"@method"`, `"@authority"`, `"@path"`, `"@query"`, then, only when a body
is present, `"content-type"` and `"content-digest"`, then `"created"`,
`"expires"`, `"keyid"`, `"nonce"`. Any other set — missing, extra, or
reordered lines, including duplicate auth fields — fails closed.

## Signature base

ASCII lines joined by single `\n`, no trailing newline:

```text
"@method": POST
"@authority": api.example.invalid
"@path": /v1/contributors
"@query":
"created": 1735689600
"expires": 1735689900
"keyid": "fp:<hex>"
"nonce": "<challenge-id>.<client-nonce>"
```

- `@method` upper-case token; `@authority` the configured canonical host
  (test vectors use `api.example.invalid`, never a real host).
- `@query` is the raw query string without `?`, empty when absent.
- `content-type` is the exact header value, and a request that signs its body
  carries one: a second value is refused before a challenge is spent.
  `content-digest` is `sha-512=:base64:` over the exact transmitted bytes.
- `created`/`expires` are Unix seconds; `expires - created` is at most
  300 and `expires` must be in the future at verification. `created` may be
  up to 300 seconds ahead of the server, because a phone signs with its own
  clock.
- `Idempotency-Key` is not covered, and the installed apps sign without it. A
  repeated request still needs a new challenge and a new signature.
- `nonce` binds the server challenge: `<challenge-id>.<client-nonce>`.

The base is hashed with SHA-512 and verified with ECDSA P-256 over the
digest. An expired proof has no tolerance. The server challenge in the nonce
bounds every proof: it lives 5 minutes by the server clock and is accepted once,
so a clock that runs ahead does not extend the use of a proof.

## Proxy behavior

Proxies must not rewrite method, authority, path or query before
verification. `X-Forwarded-*` headers are ignored: the authority is the
configured canonical value, never derived from the connection. Deployments
behind trusted proxies terminate TLS there and forward the untouched
origin-form target. Any deviation fails closed.

## Test keys

Vectors use fixed-entropy generated keys for byte stability. They are
synthetic, carry no identity, and must never leave `contracts/testdata/`.
Production signs with `crypto/rand`; test-only determinism never ships.

## Registration kept by the client

A client registers a key once for each server origin and keeps the contributor id
with the key's fingerprint, outside app backups. Every process start reuses that
record, because the server accepts only a few registrations an hour. The record
is a hint, never proof. When the server refuses it (401 on a signed request, or
`account.key-proof-denied` on the binding), the client registers the key again
and signs the refused request once more. The record stays until the server
accepts the new registration: when that fails, the caller gets the first refusal.
An outage or a 429 keeps the record, and so does a 401 after the server accepted
the key in the same process. A new key, another account or another origin has its
own record. Android: `DeviceRegistrationStore` and `PhotoProofTransport`; iOS:
`SignedRequestTransport`.

## HTTP registration and rotation binding

The identity endpoints use JSON objects of at most 64 KiB. Unknown or duplicate
fields (including case aliases), trailing JSON/text and private JWK members are
rejected. Only public `EC`/`P-256` JWK coordinates are accepted.

These allowances per clock hour bound the three routes:

| Allowance | Challenges | Registrations and rotations |
|-----------|----------------|-----------------------------|
| One key fingerprint | 60 | 10 |
| One client: an IPv4 address or an IPv6 /64 | 1,200 | 100 new keys |
| One IPv6 /48 | no limit | 400 new keys |

The client allowance is larger because a mobile carrier or an office puts many
people behind one address. A fingerprint that is already registered does not spend
it: installed apps register again whenever they start, and that creates nothing.
The key allowance always counts. Addresses are stored only as an HMAC digest that
changes every day. Forwarding headers count only from a trusted proxy. A refusal
is 429 `identity.quota-exceeded` with `Retry-After`.

Registration signs the eight bodyless profile lines for the actual POST path,
query and configured authority. Its challenge/nonce binds the independently
verified public key. The envelope containing the signature cannot sign itself.
Rotation signs ten lines, including `application/json` and the digest of this
canonical intent (UTF-8, no whitespace, field order exactly as shown):

```json
{"new_jwk":{"kty":"EC","crv":"P-256","x":"<x>","y":"<y>"},"old_challenge_id":"<old-id>","new_challenge_id":"<new-id>"}
```

Both old and new proofs cover that same intent, each with its own keyid/nonce.
The server reconstructs those bytes. Substituting the new key, either challenge,
path, authority or query invalidates the proof. Challenge metadata and verification
time come from the server. Failure consumes neither challenge; successful rotation
consumes both and revokes the old key atomically. Only an active contributor
rotates; for any other the refusal is the one of a revoked key and consumes
nothing. A deletion waits for an open rotation and then revokes the new key too.
This implements B-BR-004/005 without password recovery or a tenant model.

A 401 judges the proof. When the server cannot check it, for example because the
database does not answer, the evidence, community, privacy and Premium routes and
the key check of the account binding answer 503 instead, so a phone keeps its key.
