# Operations

## Current deployment

- **Hosts:** a primary and a follower ([two servers](two-servers.md)). Visitors
  enter by both. The first one is a VPS shared with unrelated services (that must
  never be touched, including their share of the host's anonymous GitHub API quota;
  see the [deploy agent](../../infra/deploy/agent/README.md#github-api-quota)).
  Abastevo runs isolated in k3s, namespace `abastevo-temp`, with NodePorts
  bound to `127.0.0.1` only. The VPS has 4 vCPUs, 16 GB of RAM and a 200 GB
  disk (it had 8 vCPUs and 32 GB until December 2026). Its root ext4 has no
  online `discard`; the weekly `fstrim.timer` trims it
  ([why](../../infra/deploy/registry/README.md#installation-and-resources)).
  A [host check](../../infra/deploy/agent/README.md#host-check) pushes host,
  timer, sync and backup problems to the operator every 10 minutes; daily
  verified, encrypted backups stay on the host ([backup](backup.md#staging-host-k3s)).
- **Edge:** Cloudflare ([adopted configuration](cloudflare.md)) → host Caddy, which imports one
  Abastevo site file and serves `abastevo.com.br` (landing, portal, forum),
  `www.` (redirect), `api.` (`/v1`, `/health`) and `admin.` (the admin panel
  under `/admin/` plus its same-origin `/v1`). `/v1/admin/*` answers only on
  `admin.`; the other hosts return `404` for it. Sources:
  [`infra/caddy/host`](edge-cache.md#host-edge) and
  `infra/caddy/staging-web.Caddyfile`.
- **Data:** PostgreSQL + PostGIS StatefulSet and a private S3-compatible
  storage deployment, both inside the namespace.
- **Releases:** merge to `main` → CI → `release-staging` publishes a signed
  manifest `ghcr.io/alexandrezanata/abastevo-release:staging` (image digests,
  landing bundle, schema range) only when every main workflow passed. A
  merge that lands while the previous commit is still in CI cancels that
  commit's runs: the release gate stays closed for it without failing, and
  the newer commit carries its changes. The
  `abastevo-deploy-agent` timer on the VPS (every 4 minutes) verifies the
  signature, checks the schema gate, takes a verified backup, runs the migrate
  Job, rolls out images, switches the landing and smoke-tests, writing a receipt.
  Code: [`infra/deploy/agent`](../../infra/deploy/agent/), manifests:
  [`infra/k8s/staging`](../../infra/k8s/staging/).
- **Not managed by the agent:** a merge changes only the repository copy of the
  host Caddy files, the manifests in `infra/k8s/staging` (the web Caddy ConfigMap
  included), the agent and its systemd units, and the registry-sync tool
  releases. An operator installs each of them by hand.
- **Android:** `android-release` builds, signs and publishes GitHub
  prereleases from `main`.

## Runbooks

- [Chat connector activation, verification and rollback](chat-activation.md)

| Topic | Runbook |
|-------|---------|
| Backups | [backup.md](backup.md) |
| Photo storage: move it to an external service and back (off) | [photo-storage.md](photo-storage.md) |
| Restore and recovery | [recovery.md](recovery.md) |
| Going back one release, and until when | [rollback.md](rollback.md) |
| Monitoring, host check and outside check | [monitoring.md](monitoring.md) |
| Health of the modules: contracts, incidents, look after a release | [module-health.md](module-health.md), its proofs in [rule contracts](../architecture/rule-contracts.md) |
| Cloudflare: DNS, cache rules, TLS settings as adopted | [cloudflare.md](cloudflare.md) |
| Edge cache | [edge-cache.md](edge-cache.md) |
| Capacity, database settings and scaling order | [capacity.md](capacity.md) |
| Many people at once: signs, steps and what never to do | [overload.md](overload.md) |
| Active defence: install, switch, stop, AI provider | [active-defense.md](active-defense.md) |
| Attack, leak or intrusion: what a person does | [incident response](../security/incident-response.md) |
| Second server, change of the primary, loss of a server | [two-servers.md](two-servers.md) |
| Operator access | [operator-access.md](operator-access.md) |
| Optional second factor of the backoffice: key, enrolment, reset, rollback | [backoffice-second-factor.md](backoffice-second-factor.md) |
| ANP weekly survey source drift | [anp-source-drift.md](anp-source-drift.md) |
| Daily health of every data source | [source-health.md](source-health.md) |
| Daily station registry sync | [registry-daily-sync.md](registry-daily-sync.md), [registry-runs.md](registry-runs.md), [dou-editions.md](dou-editions.md) |
| Moderation | [moderation-feedback.md](moderation-feedback.md), [moderation-profiles.md](moderation-profiles.md) |
| Static map overlay | [map-static-overlay.md](map-static-overlay.md) |
| Enterprise portal releases and disk retention | [portal-releases.md](portal-releases.md) |
| Payments (sales off) | [payments.md](payments.md), [payment-providers-guide.md](payment-providers-guide.md), [premium-billing.md](premium-billing.md) |
| Revendas sales and free pilot approvals | [revendas-pilot.md](revendas-pilot.md) |
| Abastevo Empresas activation | [enterprise-activation.md](enterprise-activation.md) |
| Company-approved support access | [enterprise-support.md](enterprise-support.md) |
| Account sign-in | [account-sign-in.md](account-sign-in.md) |
| Monthly press bulletin | [press-bulletin.md](press-bulletin.md) |
| New ANP week push (FCM) | [push-delivery.md](push-delivery.md) |

## Rules

- Never run destructive tests against the staging database; use a disposable
  PostGIS locally.
- Check the shared host's other service before and after any Caddy reload.
- Secrets live only on the host and in GitHub secrets; never in the repository,
  logs or receipts.
