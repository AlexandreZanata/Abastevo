# Owner overview and VPS quick reference

The [daily counters](../product/usage-funnel.md) and [directory and grants](../product/admin-accounts.md)
use the existing restricted API. Treat every directory result and audit
entry as private. Do not record terminal output with user data.

## Read the panel

Sign in at [Admin](https://admin.abastevo.com.br/admin/login/) from an
allowed network. Select **Visão geral** and set a window of 1–400 days.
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
abastevo pauta-queue
```

The direct overview query and health command need cluster authorization
only. The direct query shows the CLI's database pool. Use the authenticated
overview for the running API's pool. Obtain the intended account and review
its current entitlement before a change. Never infer an account from a
public name alone. Replace a current grant only when authorized, with its
exact ID. Check the audit before retrying a command that timed out.
Granting access does not cancel a paid subscription.

## Google Play

Use [Google's private monthly exports](https://support.google.com/googleplay/android-developer/answer/6135870)
for the aggregate `com.abastevo` installations overview. This report
can arrive days late. **Daily Device Installs** includes devices and is
not a count of unique people, first opens or paid acquisitions.
Use the bucket from Play Console under Manage account, Download statistics,
Installs. Store only its name in `/etc/abastevo/play-report-bucket`, mode
0600, outside the checkout. The existing Play service account must have
access to the app's reports. The fetcher uses a read-only Storage token,
fixed object name, bounded CSV size and no redirects. Do not broaden
Play permissions as a workaround for a refused request.

```sh
abastevo play-sync "$YYYYMM"
abastevo play-import "$YYYYMM" < "$OVERVIEW_CSV"
```

Use only the original, unsegmented overview CSV for the named month.
Repeat imports replace corrected daily values without adding duplicates.
An absent or denied source leaves existing records alone. Verify the first
import before enabling the [timer](../../infra/usage/abastevo-play-report.timer)
and [service](../../infra/usage/abastevo-play-report.service) in
`/etc/systemd/system`. A report missing in the first days of a month
may require another run. Inspect `systemctl status abastevo-play-report`.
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
