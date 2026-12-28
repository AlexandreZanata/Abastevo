# Chat connector deployment

## Deployment contracts

- **B-BR-CHAT-OPS-01.** The signed API image carries the portal and a
  separate executable built at the same revision. Starting the API alone
  never serves the portal. The connector runs once on the primary, on a
  private address, without broad API credentials, filesystem writes or a
  service account token. Do not promote a second grant store on a failure.
- **B-BR-CHAT-OPS-02.** Only the connector endpoints of the dedicated www
  origin may reach it. Neither ordinary apex pages nor arbitrary www URLs
  serve portal content. The legacy redirect remains for other www pages.
  Neither proxy caches, redirects to the landing page on errors, retries a
  write, forwards cookies or logs connector requests. Only the web tier
  may connect. Pod readiness is internal.
- **BUC-CHAT-OPS-01.** The operator selects the signed revision from the
  primary receipt, registers exact clients, validates the private service and
  only then enables the external origin. Verify each provider separately.
  Disabling the edge and stopping the single process invalidates grants.
- **B-BR-CHAT-OPS-03.** After rollout, the API and connector must match the
  agent's verified release. Both hosts must agree on the revision and OAuth
  profile. Only the writable primary may have a live connector pod. The
  verifier may inspect Secret references and must never request Secret
  contents or disclose client data.
- **BUC-CHAT-OPS-02.** After both roles have settled, the operator checks
  each host against the intended revision, role and authentication methods.
  A missing check, unexpected response or transition during the check
  requires investigation. Verification never changes or restarts a workload.

## Operator checklist

Use the [connection contract](../product/chat-connect.md) and the
[privacy inventory](../security/privacy-notice.md). The machine accepting a
connection is distinct from the company portal and never requests a provider
API key. Enable one provider at a time. Do not announce a provider as available
on the basis of an SDK test.

1. Match both agents' signed main plan, deployed receipt, API digest and
   `current.json`. Check the database role on each with
   `SELECT pg_is_in_recovery(), current_setting('transaction_read_only')`.
   Only the writable primary may run a connector. Hold the configured deploy
   lock on each host during changes. Keep capacity for an extra API pod.
2. On the primary run [chat-role.sql](../../infra/db/chat-role.sql) as the
   migration owner. Grant that group to a dedicated ordinary INHERIT login
   limited to four concurrent connections. Keep per-login and query timeouts
   bounded. Verify it has no other memberships, elevated attributes or object
   ownership. Store its DSN and the exact allowed clients only in Secret
   `abastevo-chat-private` on the two private clusters using the settings in
   the connection contract. Use the same contents so promotion can compare
   settings. Never provide the API or database owner's credentials.
3. Ensure network policies are enforced and only the intended database and
   cluster DNS peers are reachable. A cluster already enforcing the database
   ingress allowlist also needs the connector entry in
   [db-networkpolicy.yaml](../../infra/k8s/staging/db-networkpolicy.yaml).
   Check other database clients before enabling that policy on a new cluster.
4. Use the signed revision for the executable and the web assets. On each
   server set `ROLE` from the verified database status, either `primary` or
   `standby`. Replace the digest this way after each release. A redeploy or
   restart requires another consent.

   ```sh
   set -eo pipefail
   python3 infra/deploy/chat/render.py --sha "$REVISION" --role "$ROLE" |
     kubectl apply --dry-run=server -f -
   python3 infra/deploy/chat/render.py --sha "$REVISION" --role "$ROLE" |
     kubectl apply -f -
   kubectl -n abastevo-temp rollout status deploy/abastevo-temp-chat --timeout=180s
   ```

   The renderer checks the current SHA, image repository and digest and refuses
   a hold or an incomplete release. It does not replace signature verification.
   Require exactly one ready connector on the primary and zero on the standby.
   The primary probe uses Host `www.abastevo.com.br`. Test discovery from
   the web tier before changing the host edge.
5. Install the web ConfigMap and roll out the web tier on both servers. Check
   the apex, the company login, the admin panel and the developer portal.
   Check the error log request filter in both proxies **before** sending any
   authorization URL. Validate and reload the [host edge](edge-cache.md) on
   each server, updating the installed peer templates and current peer file
   together. The follower uses the existing encrypted link to the web tier
   of the primary. Never copy the sample global file over unrelated sites.
6. Check the HTTPS issuer, protected resource and portal on both origins and
   through the CDN. Refuse any cached response, redirect on a connector route,
   public readiness endpoint, injected script or redirect to another origin.
   For the hosted trial use the exact callback shown by the provider, PKCE
   S256 and explicit consent. Confirm a price lookup, refusal of an ungranted
   action, pending budget review in the portal, revocation and rejection of
   the old grant. Keep a separate result per provider. Do not infer that an
   application was enrolled from discovery or its name in a registry.

## Manual post-deploy verification

After the separate connector rollout, run [verify.py](../../infra/deploy/chat/verify.py)
on **each** host. Use the 40-character merge SHA from the signed release and
the expected role from the operator checklist. Choose the profile from the
approved registration plan before checking discovery. All four profiles
include public clients. The order follows [Registry.Methods](../../backend/internal/modules/chat/domain/registry.go).

| Profile | Required methods for both token exchange and revocation, in order |
| --- | --- |
| `public` | `none` |
| `post` | `none`, `client_secret_post` |
| `basic` | `none`, `client_secret_basic` |
| `both` | `none`, `client_secret_basic`, `client_secret_post` |

For the current production profile use `post` on both hosts. Run the matching
command on each host from the release checkout, with `REVISION` set to the
same approved SHA. The host needs Python 3, k3s, curl, the origin certificate
and the local agent receipts.

```sh
# Writable primary
python3 -B infra/deploy/chat/verify.py "$REVISION" primary post
# Standby
python3 -B infra/deploy/chat/verify.py "$REVISION" standby post
```

The single-file verifier can also read its source from standard input with
`python3 -B - "$REVISION" "$ROLE" post < infra/deploy/chat/verify.py`.
It checks the agent's plan and deployment receipts, the PostgreSQL role,
the image references, readiness, live pod counts and the declared network
policy. The API needs one ready pod on each host. The connector needs one
on the primary and zero on the standby. The standby HTTPS check reaches
the primary through the existing peer route.

Origin checks use loopback HTTPS with the expected host, certificate and
exact paths, without query parameters or redirects. The only POST is an
anonymous MCP initialization. It must return 401 with the protected
resource challenge. No tool runs or user sign-ins are required.

Require exit status 0 and a single JSON record with `result` equal to `OK`
on each host. A failure reports only the failing stage. Investigate the
release or configuration before repeating. Do not restart the connector
to clear a verification failure. Matching discovery methods cannot prove
individual client registration or parity of private settings. Keep the
separate operator checks for those, signature verification, the CDN and
end-to-end provider consent.

Run `python3 -B infra/deploy/chat/test_verify.py` locally for the synthetic
verification suite. It replaces all host, database and HTTPS calls.

## Failure, promotion and rollback

Disable the public connector paths first if a privacy or origin check fails.
Return an uncached 503 for connector paths while recovering. Stop the old
connector and verify zero pods **before** a planned change of primary. A write
hold on the host also blocks the connector's POSTs. Fence an unreachable
former primary before promotion. Check the peer templates, database, image,
secret parity and writable state again, and render both roles as above.
Availability is deliberately sacrificed until the new instance is ready.
Grants and pending decisions are process-local, expire in at most ten minutes
and do not fail over. Never recover them by replaying a request.

To roll back, first close the connector and set the connector Deployment to
zero on both hosts. Disable its dedicated login if retiring the trial. Restore
the previous web configuration and matching host peer files under the lock,
check the original host redirects, then remove the unused connector resources.
Do not modify the API entrypoint or reverse unrelated data migrations.
