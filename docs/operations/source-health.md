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
| B-BR-HEALTH-04 | The age is counted from the data, as `counted_from` says for each source, and never from the last download. Data that was never loaded is late with its own reason. |
| B-BR-HEALTH-05 | A source that is switched off is `OFF` only when people see nothing of it. While old data stays on the page it is judged by its age, with the reason `import-off`. A source that is off is not asked. |
| B-BR-HEALTH-06 | A source gets at most one request a day, to its known address, by a named client: ten seconds, 64 KB (1 MB for the page of ANP and the weather alerts), and redirects only inside the same host. An address that sends elsewhere is `CHANGED` and nothing is asked there. While one of the two known addresses of the survey is gone, the other is asked the next day. |
| B-BR-HEALTH-07 | The check runs once a day, after 11:00 UTC, only where the database accepts writes. A source that is away is a result. Only a fault on this side fails the job, after the other sources were checked. A second try on the same day asks nobody again. Rows leave after 400 days. |
| B-BR-HEALTH-08 | The freight table is late when the mean price of diesel S10 of the newest survey week is more than 5% away from the price in its act: the law asks for a new table then. |

A source that a program outside of the worker loads can leave its last word in
`source_reports`: `held` with the code of the reason, or `ok`. A program that wrote
there once and is silent for two days makes the source late with `not-checked`.
