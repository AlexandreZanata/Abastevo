# Staging k3s manifests

Reviewed desired state of the staging namespace `abastevo-temp` on the k3s
cluster of VPS 72.60.147.2 (https://abastevo.com.br). Nothing in this directory
applies them: operators apply reviewed changes by hand, and the deploy agent
only patches images and switches the landing release
([agent](../../deploy/agent/README.md)).

## Files

| File | Object |
|------|--------|
| `api-deployment.yaml` | Deployment `abastevo-temp-api`: `api` and `worker` containers, rolled out together. |
| `storage-deployment.yaml`, `storage-service.yaml`, `storage-configmap.yaml`, `storage-networkpolicy.yaml` | Singleton private S3 storage `abastevo-temp-storage` (`Recreate`, ClusterIP only, start script). Only the API pod and the copy Job below may connect. |
| `jobs/storage-copy-job.yaml` | Job `abastevo-storage-copy`, created by hand to check an external storage or copy the files to it. As it is, it only compares. Not part of the desired state, so it is outside of `*.yaml`. |
| `web-deployment.yaml`, `web-caddy-configmap.yaml` | Web Caddy serving the landing, portal, `/admin/` and `/empresas/`; the ConfigMap mirrors `infra/caddy/staging-web.Caddyfile`. |
| `db-statefulset.yaml` | StatefulSet `abastevo-temp-db` on the pre-existing PVC `abastevo-temp-postgres-data` (not templated). |
| `db-networkpolicy.yaml` | NetworkPolicy `abastevo-temp-db`: port 5432 answers only the API pod, the three CronJobs, guarded manual registry runs (`app=abastevo-rst-hardening`) and the Jobs of the deploy agent, found by the labels they already have. Any other manual pod that reads the database, such as the map overlay builder, needs one of these labels. **Not applied:** measured on 2026-12-22, a cluster with any rule refuses the first 0.4 to 1.5 s of a new pod, and 20 of 20 pods that connected once failed. First make the Jobs wait for the database. |
| `services.yaml`, `resourcequota.yaml`, `limitrange.yaml` | Services, ResourceQuota `abastevo-temp-quota` and LimitRange `abastevo-temp-limits`. |
| not templated | ConfigMap `abastevo-regions` (map regions, 1 MB), built by the command in [owner overview](../../../docs/operations/owner-overview.md). |
| `registry-sync-cronjob.yaml` | CronJob `abastevo-registry-sync` (daily official registry refresh). |
| `daily-backup-cronjob.yaml` | CronJob `abastevo-daily-backup`: verified, encrypted daily database + private media copy with retention ([backup](../../../docs/operations/backup.md#staging-host-k3s)). |
| `monitoring-cronjob.yaml` | CronJob `abastevo-monitoring`: `ops monitoring eval` every 5 minutes on the read-only monitoring login ([monitoring](../../../docs/operations/monitoring.md#scheduled-evaluator-staging)). |
| `rbac/deploy-agent-rbac.yaml` | Namespace-scoped ServiceAccount/Role/RoleBinding of the deploy agent. |
| `render.py`, `normalize-diff.py`, `test-manifests.py` | Placeholder renderer, semantic diff normalizer, structural tests. |

## Render and compare

Host-specific values (images, host paths, cluster IPs, NodePorts, portal and
landing roots, site URLs, mail host, Play push subscription and account) are
`${NAME}` placeholders filled from an operator-owned env file outside Git (mode
600); `render.py` replaces only those, leaving pod shell variables alone.

Every `*_IMAGE` must carry a sha256 digest. `API_IMAGE` and `WORKER_IMAGE` come
from the running release and never from the env file, where an old digest would
roll production back: `STAGING_RELEASE_STATE` names a copy of the agent's
`current.json`, or a release manifest on a new host. Only the storage image,
built on the host and never pushed, has no digest; the renderer says so.

```sh
make check-infra    # includes python3 infra/k8s/staging/test-manifests.py
STAGING_RENDER_ENV=/path/outside/git/staging-render.env \
STAGING_RELEASE_STATE=/path/outside/git/current.json \
  python3 infra/k8s/staging/render.py infra/k8s/staging/*.yaml > /tmp/staging-rendered.yaml
# on the staging host, with normalize-diff.py copied to a temporary path:
KUBECTL_EXTERNAL_DIFF=<tmp>/normalize-diff.py kubectl diff -n abastevo-temp -f - < staging-rendered.yaml
```

The normalizer drops only server-managed metadata (timestamps, UIDs, resource
versions, managed fields, status, revision and restart annotations). An empty
diff means live state equals this directory; check it before assuming a
manifest change is live. The release annotations that the agent writes are not in
the files, so they appear as live only.

## Operator-managed settings

- Secrets come only through `secretRef`/`configMapRef` of `abastevo-temp-secrets`;
  no value is committed. `api-deployment.yaml` declares that API and worker
  read `ANPFUEL_DATABASE_URL` from the secret key `ANPFUEL_RUNTIME_DATABASE_URL`
  (the ordinary role provisioned by `infra/db/runtime-role.sql`) and set
  `ANPFUEL_ENTERPRISE_ENABLED=true`; the secret's own `ANPFUEL_DATABASE_URL`
  stays the owner DSN used by the agent's backup/migration Jobs and the
  registry CronJob. Enterprise routes must never run on the owner DSN.
- `api-deployment.yaml` also needs the Secrets `abastevo-play-billing` (store
  keys and service account), `abastevo-play-testers-20261214` (optional) and
  `abastevo-recovery-smtp` (mail login and sender).
- The backup Jobs read the public key of the ConfigMap `abastevo-backup-key`,
  [installed by hand](../../../docs/operations/backup.md#install-the-key).
- Every pod runs with the `RuntimeDefault` system call filter. The agent's Jobs
  read one Secret value, drop every capability (the backup keeps
  `DAC_OVERRIDE`, its directory belongs to another user) and end before the agent
  stops waiting.
- API and worker blank the database owner and storage root variables that
  `envFrom` would otherwise load, drop every capability and mount no service
  account token. The secret's own `ANPFUEL_DATABASE_URL` is overridden the same
  way.
- `ANPFUEL_PUBLIC_CACHE_MB` and `ANPFUEL_PUBLIC_READS_PER_SECOND` turn on the
  in-process shared cache and the per-client bound of costly public reads
  ([edge cache](../../../docs/operations/edge-cache.md)); `0` switches either
  one off. The bound needs `ANPFUEL_TRUSTED_PROXIES`.
- `ANPFUEL_GITHUB_REPO` names the public repository of the contributor lists.
  Without it the admin page and `GET /v1/contributors/stats` answer 503. No
  token is needed: one question an hour, or one every 5 minutes while GitHub
  computes its statistics or fails (every minute while no list is stored).
- Admin API: patch `ANPFUEL_ADMIN_KEY_SHA256` and
  `ANPFUEL_ADMIN_ORIGIN=https://admin.abastevo.com.br` into the Secret (key
  from `go run ./cmd/ops admin keygen`; rotate via
  `ANPFUEL_ADMIN_KEY_SHA256_NEXT`) and restart the API. The panel is
  `https://admin.abastevo.com.br/admin/login/`; the apex `/admin/` redirects
  there and the edge answers `/v1/admin/*` only on that host. The
  `ANPFUEL_ADMIN_ALLOWED_CIDRS` fence holds the operator's own network (kept
  out of Git); when that address changes, patch it and restart the API. Without
  it the panel answers `404` and the API logs `admin.networks-missing` at start;
  the public routes keep running. `0.0.0.0/0,::/0` opens it to every network.
  The optional second factor has its own key and
  [steps](../../../docs/operations/backoffice-second-factor.md).
- Client IPs: Caddy reaches the API through the loopback NodePort, which k3s
  source-NATs to the CNI gateway, so the API sees every request from that one
  address (default `10.42.0.1`). Set `ANPFUEL_TRUSTED_PROXIES` to exactly that
  address (`10.42.0.1/32`) so per-IP quotas (identity and the enterprise
  unknown-invitation-code limit) and the admin fence use the client IP Caddy
  forwards; unset, every client shares one bucket. Never trust a wider range:
  the API would accept forwarded headers from in-cluster callers.
- Seeds (`backend/db/seeds/*.sql`) are idempotent dev/staging data, applied by
  hand with `psql -v ON_ERROR_STOP=1` inside the db pod after the migrations
  they depend on.
- The registry CronJob needs the verified offline OpenCNPJ source directory
  (`REGISTRY_RFB_SOURCE_PATH`, mounted read-only) before it is enabled; see
  [registry refresh](../../deploy/registry/README.md).
- The monitoring CronJob reads only the Secret `abastevo-monitoring`
  (`ANPFUEL_DATABASE_URL` of the read-only login from
  `infra/db/monitoring-role.sql`, `ANPFUEL_MONITORING_WEBHOOK`) and keeps its
  ledger in the host directory `MONITORING_STATE_PATH`. The deploy agent does
  not patch its image: `MONITORING_IMAGE` stays pinned to a released API image
  digest until an operator re-pins it.
- The optional Secret `abastevo-object-storage` moves the private files to an
  external service ([bucket](../../object-storage/README.md)); without it they are in
  the own storage. It has the five `ANPFUEL_STORAGE_*` keys, equal on both servers.
  Creating it before the files are copied hides them, so everything that comes
  before uses another Secret, `abastevo-object-storage-candidate`.
- Private storage is a single writer: stop the old writer before starting a
  new one; never run two at once. Revisions of `abastevo-temp-api` up to 91
  (before 2026-12-22) carry their own storage container on the same directory:
  scale `abastevo-temp-storage` to 0 before going back to one of them.

## Rules

- No secret value, private host or operator path in these files.
- Keep `terminationGracePeriodSeconds` above shutdown drain delay + timeout +
  5 s (see `backend/README.md`).
- Do not change the namespace, quota, database or Services as a side effect of
  an image change.

See [operations runbooks](../../../docs/operations/) and
[registry daily sync](../../../docs/operations/registry-daily-sync.md).
