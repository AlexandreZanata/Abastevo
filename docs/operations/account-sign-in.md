# Account sign-in setup

## Google Auth Platform

1. Configure Branding, Audience and Data Access for Abastevo in Google Cloud
   project `abastevo-play-deploy`:
   - App display name: `Abastevo`
   - Authorized domain: `abastevo.com.br`
   - Privacy policy URL: `https://abastevo.com.br/privacidade/`
   - Support contact and external consent audience; add test users until the
     consent screen is published and brand verification is complete.
2. Create a Web application OAuth client for the backend audience. Set its
   client ID as `ANPFUEL_GOOGLE_NATIVE_AUDIENCE` on the API and as the GitHub
   Actions repository variable `ANPFUEL_GOOGLE_SERVER_CLIENT_ID`. The Android
   Play deploy and staging release workflows pass it as
   `-PgoogleServerClientId` for Credential Manager's server client ID. A local
   build can use the same Gradle property or `ANPFUEL_GOOGLE_SERVER_CLIENT_ID`
   environment variable.
3. Create Android OAuth clients per package name and signing certificate SHA-1:
   - Play Store package `com.abastevo` — current Play App Signing SHA-1:
     `1E:CA:E9:2D:21:6A:14:2F:8D:7B:CE:1A:DB:1A:71:7C:80:6B:AD:B4`
   - Play Store package `com.abastevo` — previous Play App Signing SHA-1:
     `18:D0:3B:2C:B5:ED:B4:9B:68:90:20:84:E0:D8:15:E1:2B:97:12:8A`
   - Play upload certificate SHA-1 (for internal/local Play-signed tests) and
     GitHub staging package `com.anpfuel.app` (plus `.debug` variants such as
     `com.abastevo.debug` / `com.anpfuel.app.debug` using the debug signing
     certificate SHA-1 from `./gradlew :app:signingReport`).
   Put the generated Android OAuth client IDs in the API's comma-separated
   `ANPFUEL_GOOGLE_AUTHORIZED_PARTIES` for the authorized-party check.

| Variable | Where configured | Value |
|---|---|---|
| `ANPFUEL_GOOGLE_SERVER_CLIENT_ID` | GitHub Actions repository variable (`vars.ANPFUEL_GOOGLE_SERVER_CLIENT_ID`) / local Gradle build | Web application OAuth client ID from `abastevo-play-deploy` |
| `ANPFUEL_GOOGLE_NATIVE_AUDIENCE` | API environment secret (`abastevo-temp-secrets`) | Same Web application OAuth client ID |
| `ANPFUEL_GOOGLE_AUTHORIZED_PARTIES` | API environment secret (`abastevo-temp-secrets`) | Comma-separated Android OAuth client IDs (`com.abastevo` Play signing/upload and any staging/debug clients) |

Keep generated client IDs, client secrets and tokens out of Git and logs. Verify
the installing channel's signing certificate when an emulator, locally signed
APK or Play build behaves differently.

[Credential Manager setup](https://developer.android.com/identity/sign-in/credential-manager-siwg-implementation) ·
[Signing fingerprints](https://developers.google.com/android/guides/client-auth)

## SMTP delivery

Choose a transactional SMTP service, verify the sender domain and configure
SPF, DKIM and DMARC according to the provider's DNS instructions. Confirm
alignment for the configured From domain. Set a documented delivery quota
and choose an hourly Abastevo budget within it. Keep delivery records and
provider permissions limited to the verification purpose.

| API variable | Value |
|---|---|
| `ANPFUEL_MAIL_MODE` | `smtp` for actual delivery. `off` disables delivery. `memory` keeps the codes in the process for local tests, and the API refuses to start with it outside `ANPFUEL_ENV=development`. |
| `ANPFUEL_SMTP_HOST` | Provider TLS endpoint host name. |
| `ANPFUEL_SMTP_PORT` | `465` for implicit TLS or `587` for STARTTLS, unless the provider assigns another port. |
| `ANPFUEL_SMTP_TLS` | `implicit` or `starttls`. |
| `ANPFUEL_SMTP_USERNAME` | SMTP principal from the provider. |
| `ANPFUEL_SMTP_PASSWORD_FILE` | Absolute path of the password file as seen by the API. |
| `ANPFUEL_SMTP_FROM` | One authorized mailbox, such as `codes@example.invalid` in configuration examples. |
| `ANPFUEL_SMTP_FROM_NAME` | Optional display name of up to 80 characters, with no controls. The envelope sender stays the authorized mailbox. |
| `ANPFUEL_MAIL_MAX_CODES_PER_HOUR` | Default `200`, range `20`–`2000`. |
| `ANPFUEL_ACCOUNT_MAX_CREATIONS_PER_HOUR` | Default `1000`, range `100`–`10000`: accounts created with an email or a username in the whole country. |

An email sign-up spends one mailed code and one creation, so with the default
mail budget the mail closes first, at 200 an hour. Before a campaign, raise it
within the hourly and daily quota of the provider. The warning
`account.budget_refused` says which budget is exhausted.

Each client (one IPv4 address or one IPv6 /64) may request 10 codes, make 5
account-creating requests and try 20 key recoveries per clock hour before
the national budgets are consulted
([per-client admission](../security/free-account-access.md#per-client-admission)).
The client is the address the edge forwards only when the API's immediate
peer is listed in `ANPFUEL_TRUSTED_PROXIES` (on staging exactly
`10.42.0.1/32`, see the [staging notes](../../infra/k8s/staging/README.md)).
With the variable unset behind a proxy, every visitor shares the proxy's
allowance and sign-up stops after five creations per hour for everyone.
Confirm it after any edge or network change: two sign-ups from different
networks must not share a 429 `account.client-rate-limited`.

On the VPS, use the existing deployment secret mechanism for the API
environment and publish the SMTP password through a read-only secret volume.
Set the file path in the environment and give the API process read access to
that file. Use a volume reference for the mounted credential, with the
provider value kept outside the repository. Update the operator-managed
deployment configuration so a later rollout preserves the mount. Stage the
mount and its permissions before enabling SMTP. When API and worker share
the environment secret, either scope SMTP to the API or mount the
credential in both containers so both can validate their configuration.
In the release window,
verify migration 000302 and the generated runtime role grants. If rolling
back to the previous API image after enabling SMTP, restore
`ANPFUEL_MAIL_MODE=off` first. That image recognizes `off` and `memory`.
Leave the additive schema in place for binary rollback.

## Device smoke checks

- In a real Android build with the configured Google client, sign up using a
  dedicated authorized test mailbox. Confirm the message arrives, the code
  verifies it and the key is available through the protected backup card.
- Sign in on a second device with that key. Recover the account by email on
  the first device. Confirm the new key works, the old key is refused and
  previous sessions end on both Android and Abastevo Empresas web.
- Sign in with Google on a real phone and confirm the public name. Sign out
  and sign in again with the same Google account. Verify it reopens the
  same Abastevo account. Also exercise the email-in-use refusal and the
  fresh sign-in requirement when linking Google to an existing account.
- Confirm the public forum and comment reads show the chosen name and the
  recovery hint appears only on the signed-in profile. Use intentional
  test accounts and remove them when finished.

## Company web sign-in with Google

B-BR-EMP-GOOGLE-01. Accept an optional Google identity proof for the
`company_web` purpose only with the enterprise service enabled and a
dedicated Web client ID. Match issuer and subject, never an email address.
Bind the identity token to a fresh browser nonce, consume it once and
exchange its non-renewable family for the usual host cookie and in-memory
CSRF proof. The Android and company audiences must not be interchangeable.
No third-party script may share the page with the account key or the panel.
BUC-EMP-GOOGLE-01. Check a disabled client, cancellation, expired and replayed
proof, wrong presenter, account isolation, membership checks and sign-out.

Use a separate Google Web client and register the HTTPS origin of the
company site. Keep `ANPFUEL_GOOGLE_COMPANY_AUDIENCE` unset by default.
To opt in after approval, configure the public client ID on the enterprise
API, then pass the same value in the environment of
`npm --prefix business-web run build` before packaging the site. A normal
release without the build variable omits the Google button and callback
document. Never supply a client secret to this static build. Run
`npm --prefix business-web run check` and check the CSP of both documents.
Only `/empresas/google/` may request Google's Identity Services.
The panel and the key form continue to work without Google. Check a real
approved account with an active company link, sign-out, then a revoked link
before rollout. To withdraw the option, rebuild without the variable first
and remove the API setting. No schema or account conversion is required.

For the isolated browser test, run
`python3 business-web/tests/google_browser.py` with Playwright and Chromium
installed (or set `CHROMIUM_BIN`). Both pages are served on loopback,
the identity provider is synthetic and external requests are refused.
