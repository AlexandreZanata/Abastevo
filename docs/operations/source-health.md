# Source health

Once a day the worker says how each data source is: one word, one reason and the
day since when. It only looks. It never imports, never queues an import and never
changes what people see; the reviews of the files are in
[ANP ingestion](../backend/anp-ingestion.md).

The list of sources, with the limit of each one and why it has that value, is
[`sources-v1.json`](../../contracts/testdata/anp-source/sources-v1.json). The code
reads that list, so a change of a limit is a change of that file and of its copy in
`backend/internal/platform/sourcehealth`.

## Rules

| Rule | Text |
|------|------|
| B-BR-HEALTH-01 | Every source of the list has one row for each UTC day in `source_checks`: state, reason, first day with both, newest good edition. Codes, days and counts only. |
| B-BR-HEALTH-02 | The first state that fits is given: `HELD` (a file waits for a decision), `CHANGED` (the source answers something else), `UNREACHABLE` (three checks in a row without an answer), `LATE` (the data is old, or a newer edition is not here), `HEALTHY`. |
| B-BR-HEALTH-03 | A source is late on the day after its limit, not on it. The days from 24 December to 1 January do not count for the weekly survey and the station registry. |
| B-BR-HEALTH-04 | The age is counted from the data, as `counted_from` says for each source, and never from the last download. A fuel sample dated after its file was published here is a typing error and does not count. Data that was never loaded is late with its own reason. |
| B-BR-HEALTH-05 | A source that is switched off is `OFF` only when people see nothing of it. While old data stays on the page it is judged by its age, with the reason `import-off`. A source that is off is not asked. |
| B-BR-HEALTH-06 | A source gets at most one request a day, to its known address, by a named client: ten seconds, 64 KB (1 MB for the page of ANP and the weather alerts), and redirects only inside the same host. An address that sends elsewhere is `CHANGED` and nothing is asked there. While one of the two known addresses of the survey is gone, the other is asked the next day. |
| B-BR-HEALTH-07 | The check runs once a day, after 11:00 UTC, only where the database accepts writes. A source that is away is a result. Only a fault on this side fails the job, after the other sources were checked. A second try on the same day asks nobody again, and data that arrived between the two ends `newer-edition`. Rows leave after 400 days. |
| B-BR-HEALTH-08 | The freight table is late when the mean price of diesel S10 of the newest survey week is more than 5% away from the price in its act: the law asks for a new table then. |
| B-BR-HEALTH-09 | An alert speaks when the list of sources with a problem changes, and again after 30 days. A held survey is told every 24 hours until somebody decides, because its prices stop meanwhile; after twelve weeks it is no longer a current price and leaves the state and the list of `ops sources`. What somebody switched off (`OFF`, `import-off`) and the first two days without an answer are never told. The alerts have a switch of their own. |
| B-BR-HEALTH-10 | The administration panel shows the same states to the owner and to whom the owner gave `sources.read`. No other permission opens the list, `audit.read` included, and the page only reads. It says which source was not checked with the others, and that the check stopped when none was made for 30 hours. The first screen counts the sources that need a person: what the alerts of B-BR-HEALTH-09 tell, a held survey included. |

A source that a program outside of the worker loads can leave its last word in
`source_reports`: `held` with the code of the reason, or `ok`, with a note or none. A
program that wrote there once and is silent for two days makes the source late with
`not-checked`. The [daily refresh of the station registry](registry-daily-sync.md)
writes there on every day that ends with a published, unchanged or held edition.

## Look at it

```sh
ops sources
```

It prints every source with its state, since when, the day of its newest data and the
reason in words, and then the held weeks of the survey. It only reads, so it also
works on the second server. The page **Fontes de dados** of the administration panel
has the same states in Portuguese, without the details of a held file.

The count on the first screen is as old as the last daily check. While
`ANPFUEL_SOURCE_HEALTH_ENABLED` is off, or the check stopped, it keeps the last
answer, and it is zero when no check was ever made. The page gives the hour of the
last check.

| Reason | What to do |
|--------|------------|
| a code of a held file | [Codes](anp-source-drift.md#codes); `ops sources` prints the command to accept the week when that is allowed |
| `unreadable-csv`, `missing-column`, `ambiguous-column`, `empty`, `quarantine-share`, `row-drop`, `stations-changed`, `column-emptied` of the station registry | The last good edition stays, and no command accepts this one. Look at the file in the `refused-` folder of the [refresh](../../infra/deploy/registry/README.md#monitoring-recovery-and-evidence). The next good edition enters by itself; a new form or limit needs a release |
| `city-conflicts` | Many stations were corrected by hand to another city than the one of ANP. Decide for each one, and the next run takes the same edition up again |
| `kept-cities` | A note: a few stations keep the city corrected here by hand, and their name and address wait too |
| `cities-missing`, `stored-list` | The stations are published with the last good list of cities. Open the address of IBGE in a browser: a new form needs a release, and a source that was away comes back by itself |
| `names-emptied` | Stations keep the trade names of the last good edition, and new stations have none. Look at the newest month of the Federal Revenue: a field with another name needs a release of the program that reads it |
| `no-week-links`, `unknown-address`, `moved-away`, `other-form` | Open the address of the source in a browser. If it changed for good, the address or the marker in `sources-v1.json` and the program that loads the source need a release |
| `address-gone`, `not-answering` | Open it in a browser. A source that answers there blocks this server or was away for some days: wait. Otherwise look for its new address |
| `older-than-limit` | A source with an import: look at the page of the source, then at the log of its job. A hand-made table: make it again ([road costs](../architecture/sources/road-costs.md)) |
| `newer-edition` | The survey: the import of the night did not bring the listed week, so read `ops sources` and the `anp-discovery` job. Charging stations: load the new edition by hand |
| `diesel-moved` | Look for the new act of ANTT and make the freight table again |
| `not-checked` | The program that loads the source did not run. Look at its timer |
| `never-loaded` | Load it once, or switch its import off |
| `import-off` | Switch the import on, or stop showing the old data |
| `unreadable-alerts` | INMET changed its form: `inmet.Parse` needs a release |

Tolls, freight, energy flag, vehicles, lubricants, map, charging stations and station
positions are renewed by hand (`hand_made`). No other person has them, so the owner is
the one to act.

## Is an import on?

Automatic imports of quality data, fines and enforcement actions require
`ANPFUEL_QUALITY_IMPORTS_ENABLED` and the discovery schedule for that source.
For enforcement, the worker also needs both
`ANPFUEL_QUALITY_ENFORCEMENT_IMPORTS_ENABLED` and
`ANPFUEL_QUALITY_ENFORCEMENT_DISCOVERY_ENABLED`. If any of the three is off,
the daily check skips the enforcement page and applies B-BR-HEALTH-05.

This read-only query shows when each scheduled search was last queued.
It cannot tell whether the worker can run it or published a new edition.

```sh
kubectl -n abastevo-temp exec -i abastevo-temp-db-0 -- \
  env PGOPTIONS='-c default_transaction_read_only=on' \
  sh -c 'psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
SELECT k.kind, max(j.created_at) AS last_run,
       count(*) FILTER (WHERE j.status = 'queued') AS waiting
FROM (VALUES ('quality-discovery'), ('quality-sanctions-discovery'), ('quality-enforcement-discovery')) AS k (kind)
LEFT JOIN job_queue AS j ON j.kind = k.kind AND j.dedupe_key LIKE 'schedule:%'
GROUP BY k.kind ORDER BY k.kind;
SQL
```

If `waiting` keeps growing, check the import switches and the worker logs.
For a disabled import, the daily check reports `switched-off` in `ops sources`
when no data is served and `import-off` while a previous edition is still visible.

## Turn it on

Both switches are off by default. Do it on both servers, so that a change of the
primary keeps them ([two servers](two-servers.md)).

1. Release as usual: migration and runtime grants, then the images.
2. Queue the first check by hand on the main server, and read it a minute later:

   ```sql
   INSERT INTO job_queue (id, kind, payload, dedupe_key, max_attempts)
   VALUES (gen_random_uuid(), 'source-health', '{"version":1}', 'source-health-by-hand:' || now()::text, 1);
   ```

   ```sh
   ops sources
   ```

3. Turn the daily check on. It runs at 11:00 UTC, after the imports of the night:

   ```sh
   kubectl -n abastevo-temp set env deployment/abastevo-temp-api -c worker \
     ANPFUEL_SOURCE_HEALTH_ENABLED=true
   ```

4. For the first week `ops sources` is the only output. Compare each state with the
   source itself, and correct in a release every limit that is wrong. A week with a
   holiday and the days around New Year must bring no `LATE` survey or registry.
5. Then turn the alerts on: apply the
   [role script](monitoring.md#scheduled-evaluator-staging) again, pin the evaluator to
   the image of the release and set its switch. Record the switch in
   `infra/k8s/staging/monitoring-cronjob.yaml` too, or the next `apply` removes it:

   ```sh
   kubectl -n abastevo-temp set env cronjob/abastevo-monitoring -c monitoring \
     ANPFUEL_SOURCE_ALERTS_ENABLED=true
   ```

To turn everything off, turn the alerts off first: without the daily check
`source_health_stale` fires after 30 hours. Alerts that were open close by themselves.

After a rollback the older worker does not know the kind `source-health`: turn the
check off and [acknowledge](monitoring.md#dead-job-review) the job that ended dead.
