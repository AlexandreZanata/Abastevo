# Going back one release

The [deploy agent](../../infra/deploy/agent/README.md) goes back alone when a
release fails while it is installed. This page is for a release that was accepted
and turned out wrong. A fix on `main` comes first; go back when the damage cannot
wait for it.

Migrations stay in both cases. The release before serves on the newer schema: the
API and worker accept every schema from `schema_min_supported` on.

## Look after each release

On the primary, as root, once the agent accepted the release and again fifteen
minutes later: the answers of a module are those of the last ten to fifteen minutes,
so at first they are still those of the release before. Both commands only read.

```sh
kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops modules check
kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops modules probe --base http://127.0.0.1:8080
```

`go run ./cmd/ops modules probe --base https://api.abastevo.com.br` in `backend/`, on
any computer, asks the same addresses through Cloudflare, without a database.

- **A `BROKEN` contract that was healthy before is a reason to go back**, and so is a
  `WRONG` address. *Saúde dos módulos* in the backoffice shows since when, and with
  which release, a module is broken. One that was broken before is no reason.
- `UNKNOWN` is a question that could not be asked. It does not end `check` with an
  error, but it is not healthy: `code=sql_42501` is a missing runtime grant.

The contracts: [health of the modules](module-health.md).

## Until when

| Going back to | Possible until | Why it ends |
|---|---|---|
| A release whose last migration is before `000470` | **2027-01-10 00:00 UTC**, the date in `accountRetentionSince` ([`account_retention.go`](../../backend/cmd/worker/account_retention.go)) | The worker then starts to remove [expired sessions](../security/retention.md#history-of-erased-identities). For a removed session the present API answers `account.session-expired`, and the apps sign in again with the account key that they saved. The API of an earlier release answers `account.code-unknown`, and the apps erase that key. An account without a Google or Apple login or a recovery address would be lost with it |

After that moment only a fix goes forward, also when it takes back the rest of the
release: it keeps the answer of `Refresh` and `ValidateAccess` in
[`accounts.go`](../../backend/internal/modules/account/application/accounts.go).

A release with these rules that is installed on or after that date has no safe way
back at all: its worker removes the sessions in the first daily cleaning, also when
the agent returns to the older images by itself. Move the date before publishing it.

## By hand

Do it on the primary, then on the follower ([two servers](two-servers.md)), as root.
No command prints a secret.

1. Hold the agent, so no release arrives in the middle:

   ```sh
   NS=abastevo-temp DEPLOY=abastevo-temp-api DBPOD=abastevo-temp-db-0
   exec 9>/var/lib/abastevo-deploy/apply.lock
   flock -n 9 || { echo "deploy agent busy: wait and retry"; exit 1; }
   ```

2. Read the release before from the receipt of the last installation. The images
   are named by digest and are still on the server or in the registry:

   ```sh
   RECEIPTS="$(sed -n 's/^ABASTEVO_RECEIPT_DIR=//p' /etc/abastevo-deploy/agent.env)"
   LANDING="$(sed -n 's/^ABASTEVO_LANDING_ROOT=//p' /etc/abastevo-deploy/agent.env)"
   RECEIPT="$(find "$RECEIPTS" -maxdepth 1 -name 'deploy-*.json' | sort | tail -n 1)"
   jq '{installed: .target.sha, before: .current}' "$RECEIPT"
   OLD="$(jq -r .current.sha "$RECEIPT")"
   API="$(jq -r .current.images.api "$RECEIPT")" WORKER="$(jq -r .current.images.worker "$RECEIPT")"
   test -d "$LANDING/releases/$OLD" && echo "landing of $OLD is here"
   ```

3. On the primary, only if the complete `infra/db/runtime-role.sql` was applied
   after the installation, or if the release to go back to was installed more than
   30 days ago and is not one of the last ten: the login may lack a privilege that
   only that release uses. Give it back with the list of that release, which only
   grants. Its complete script refuses the newer schema. `CHECKOUT`, `OWNER_USER` and `DB_NAME` are those
   of the [activation runbook](enterprise-activation.md#1-pre-flight-read-only):

   ```sh
   git -C "$CHECKOUT" show "$OLD:backend/db/roles/runtime-grants.sql" \
     | kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" \
         -v ON_ERROR_STOP=1 -v runtime_role=abastevo_runtime --single-transaction -f -
   ```

4. Change only the images. `rollout undo` would also take back the variables that
   were set by hand since:

   ```sh
   kubectl -n "$NS" set image "deploy/$DEPLOY" "api=$API" "worker=$WORKER"
   kubectl -n "$NS" rollout status "deploy/$DEPLOY" --timeout=300s
   ```

   If `ANPFUEL_TRAINING_TERMS_DIGEST` holds the digest of the second version of the
   training terms, remove the variable from both containers first: an API and a
   worker that only know the first version stop with that value, and start without it.

5. Change the landing, look at the site and let the agent go:

   ```sh
   ln -sfn "releases/$OLD" "$LANDING/.current.back" && mv -Tf "$LANDING/.current.back" "$LANDING/current"
   curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8081/health/ready   # 200
   exec 9>&-
   ```

The agent goes on naming the release that left in `current.json`, sees no change and
touches nothing until `main` has a newer one, which it installs as always. That one
brings the fault back unless it holds the fix, so merge nothing else before.

Then:

- Work of the newer release that the older worker does not know ends dead:
  [what to acknowledge](monitoring.md#dead-job-review).
- A release before `000490` asks for no
  [second factor](backoffice-second-factor.md): the key alone opens the panel.
- The Android and iPhone apps do not go back with the server. An app that asks an
  older server for the vehicle list of a company asks again without the tanks and
  keeps working. What the older server does not have stays closed until the newer
  one returns: the driver's own reservations, maintenance requests and advances
  answer 404, and the older server refuses a price photo sent with the
  [evaluation choice](../security/media-location-policy.md).

## Through `main`

A revert is a new release. It must keep every file of `backend/db/migrations` and
have the grants generated again for that schema (the command is in the header of
[`runtime-role.sql`](../../infra/db/runtime-role.sql)): the migration Job of a release
made for an older schema refuses the newer database, and the agent then refuses the
release. Mind the [date](#until-when).
