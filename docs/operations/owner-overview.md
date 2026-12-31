# Owner overview and VPS quick reference

The [daily counters](../product/usage-funnel.md) and [directory and grants](../product/admin-accounts.md)
use the existing restricted API. Treat every directory result and audit
entry as private. Do not record terminal output with user data.

## Read the panel

Sign in at [Admin](https://admin.abastevo.com.br/admin/login/) from an
allowed network with the owner key. Select **Indicadores** and choose the last
7, 30, 90 or 400 days. The report is `GET /v1/admin/owner-overview?days=1..400`. No
employee role opens it. The first screen, **Início**, is a different thing: it
shows the work waiting for the signed-in person.
The report only includes observations since each counter was installed.
Allow a minute for web counts. A request, checkout start, landing click,
edition response and paid term are different measures. A customer can
repeat any of the first four. Website counters are best-effort and may
include robots. Regional totals are approximate and pooled independently.
A network with no match appears as unknown. Do not interpret partial days
as declines or infer individual locations.

Review the survey end, public API server errors, pending and failed/dead
jobs, schema compatibility, pool usage and database connectivity. An
unavailable report must be checked via external readiness and cluster status.

- **Accounts** counts every account that was not deleted. A suspended one
  still counts.
- **Failed or dead jobs** counts the dead jobs of the `jobs_dead` alert and the
  jobs marked as failed. Reading a dead job does not take it out of the number:
  replay it, or acknowledge this death with `ops jobs ack-dead`
  ([dead-job review](monitoring.md#dead-job-review)). A job that dies again
  counts again.

The reports complement the [existing monitoring checks](monitoring.md).

## Commands

Install [the wrapper](../../infra/usage/abastevo) as root-owned mode 0750 at
`/usr/local/bin/abastevo` on the k3s host. Only existing cluster operators
may invoke it. Use the deployment's ordinary runtime role. Each administrative
command reads the private admin key from a hidden prompt or stdin. The API
requires the same session and mutation protections as the browser. For
pod-local commands include only IPv4 loopback in addition to existing
approved operator networks. Keep the proxy trust list unchanged.

```sh
abastevo help
abastevo overview 30
abastevo health
abastevo accounts --limit 20 --status active
abastevo account --account "$ACCOUNT_ID"
abastevo grant --account "$ACCOUNT_ID" --days 30 --reason "$REASON"
abastevo grants --tier PRO --state ACTIVE
abastevo revoke --grant "$GRANT_ID" --reason "$REASON"
abastevo audit
abastevo affiliates
abastevo pauta-health
abastevo pauta-queue
```

The direct overview query and health command need cluster authorization
only. The direct query shows the CLI's database pool. Use the authenticated
overview for the running API's pool. Obtain the intended account and review
its current entitlement before a change. Never infer an account from a
public name alone. Replace a current grant only when authorized, with its
exact ID. Check the audit before retrying a command that timed out.
Granting access does not cancel a paid subscription.

Use [Pauta reconciliation](pauta.md) to investigate paid invoices without a
matching term, renewals for closed accounts and historical link exceptions.
The affiliate list remains available when the program is off. The
[affiliate-set command](../product/admin-accounts.md) cannot turn the program on.

When a browser is denied but loopback works, check the configured HTTPS
origin and which address family the approved device actually uses. An IPv4
entry does not cover IPv6. Preserve all previously approved entries. A
single-host grant uses /32 or /128 only and requires owner authorization.
Check that the unauthenticated session endpoint still requires a key after
the rollout and that anonymous access outside the fence stays hidden.

## Google Play

Use [Google's private monthly exports](https://support.google.com/googleplay/android-developer/answer/6135870)
for the aggregate `com.abastevo` installations overview. Google posts daily
data within three to seven days. **Daily Device Installs** measures installs
on devices. These counts cannot establish unique users, first opens or paid
acquisitions.

Use the bucket from Play Console under Manage account, Play apps reports,
Statistics, Installs. Store only its name in `/etc/abastevo/play-report-bucket`,
mode 0600, outside the checkout. Confirm that the existing service identity
has account-level read access to app information and bulk reports
(`CAN_VIEW_NON_FINANCIAL_DATA_GLOBAL`). Google documents a
[permission propagation window of up to 48 hours](https://developers.google.com/android-publisher/api-ref/rest/v3/users).
For a Storage HTTP 403, verify the identity and reporting bucket, then retry
a known published month with `--check` after propagation. This report needs no
financial or administrator privileges. The fetcher
uses a read-only Storage token, a fixed object name, a 2 MiB limit and no
redirects.

```sh
abastevo play-sync "$YYYYMM"
abastevo play-import "$YYYYMM" < "$OVERVIEW_CSV"
```

For BUC-USAGE-03 use only the original, unsegmented overview CSV for the
named month. A known dimension column (such as country or device) or any
repeated date rejects the entire report, even when its first row has a
missing count. A single blank count stays unknown and a numeric zero is
recorded. Additional aggregate metrics are allowed. Repeat imports replace
corrected daily values without adding duplicates.
An absent or denied source leaves existing records alone. Verify the first
import before enabling the [timer](../../infra/usage/abastevo-play-report.timer)
and [service](../../infra/usage/abastevo-play-report.service) in
`/etc/systemd/system`. The service refreshes the current month on every run.
On UTC days 1 through 10 it also refreshes the previous month, even if the
current export is unavailable. Each month commits independently. The unit
reports failure if either request fails. Inspect
`systemctl status abastevo-play-report` and retry the affected month.
For a read-only test use `/ops overview play-sync --check --operator "$OPERATOR" --bucket "$BUCKET" --month "$YYYYMM"`
inside the API container. Check the operator and month, and keep credentials,
private URIs and source CSVs out of source control.

## Local regional estimates

Download the monthly [DB-IP Lite CSV](https://db-ip.com/db/download/ip-to-city-lite)
from its publisher and verify its published checksum. This source is
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Keep attribution
in the admin panel, CLI and privacy notice. The reducer retains only
Brazilian ranges and state codes, merging adjacent ranges of the same state.
No additional package or remote geolocation service is needed.

```sh
python3 infra/usage/regions.py "$CITY_LITE_GZIP" "$WORK/uf.gz"
kubectl -n abastevo-temp create configmap abastevo-regions --from-file=uf.gz="$WORK/uf.gz" --dry-run=client -o yaml | kubectl apply --server-side -f -
```

Use the optional read-only mount on the API in the reviewed deployment.
Reload by rolling out the API after updating this data. Verify readiness
and the dashboard. Missing or malformed data yields unknown, and never
prevents startup. For rollback stop the report timer, preserve the schema
and remove only the optional mount or switch back to the previous valid
regional file.
