# Health of the modules

Each module of the product declares a contract in
[`internal/platform/modulehealth`](../../backend/internal/platform/modulehealth):
the routes and jobs that belong to it, the facts that must hold in the database
and what must keep happening. The API counts answers by module and the worker
looks at everything every five minutes. A module that stops keeping its contract
becomes an incident: the backoffice shows it and the operator gets one alert.

It watches from outside of the request. Nobody waits for it, and a fault of the
watch never changes an answer of the product.

## Rules

- **B-BR-MODULE-01 — One owner.** A route, a job kind and a check belong to one
  module. The longest path of a contract that fits a route template owns it.
- **B-BR-MODULE-02 — Watched from the first request.** A route or job that no
  contract names belongs to a module with the name of its first segment, or of
  its kind, with the same limits. A new product needs no change here to be
  watched; its contract adds what only that product knows.
- **B-BR-MODULE-03 — Broken, degraded or bad luck.** The window is the present
  five minutes and the two before. *Broken*: three failures or more and nothing
  else, or five or more that are a fifth of the answers. *Degraded*: three or more
  that are a fiftieth of the answers, or five or more answers that took a second
  and are a quarter of them. One or two failures say nothing. A failure is a `5xx`;
  a refusal that carries `Retry-After` protects the service and is counted apart. An
  answer whose client left is not counted.
- **B-BR-MODULE-04 — One incident, told once.** Answers open an incident at once,
  jobs and checks after two bad looks in a row. While it is open it can only get
  worse. It closes after three clean looks. A look that failed neither opens nor
  closes anything.
- **B-BR-MODULE-05 — The watch is not a load.** A check is one read-only
  statement with three seconds, asked between every five minutes and once a day.
  `EachCompany` checks batch company lookups inside one read-only transaction with
  the three-second per-statement timeout and a ten-second total budget. A round
  of looks ends after half a minute and the rest waits for the next minute.
- **B-BR-MODULE-06 — No person in it.** Counts, codes, names of the code and times
  only. A detail is never the text of an error, of a row or of a request.
- **B-BR-MODULE-07 — The watch is watched.** The alert `modules_unwatched` fires
  when nobody has looked for twenty minutes.
- **B-BR-MODULE-08 — After a release.** `ops modules check` looks at every
  contract once, writes nothing and ends with an error when a module is broken. It
  is a reason to [go back one release](rollback.md).
- **B-BR-MODULE-09 — A question that cannot be asked is not health.** Every
  question runs in the tests on the migrated database with the login of the
  worker. The rows of a company are hidden outside of it, so a question about
  them is asked inside each company and the answers are added. Disabled optional
  job kinds (such as `org-document-safety` when no document bucket is configured)
  do not raise a `late` warning, while still reporting dead and failing jobs.
- **B-BR-MODULE-10 — A blind check is told.** A check that did not answer is asked
  again after five minutes. One or two failures say nothing: a release, a lock or a
  busy database ends by itself. After three in a row the warning `modules_blind`
  names the check until it answers again. From then on it is asked at its own
  interval, or once an hour when that is longer: a daily question that always runs
  out of time must not run every five minutes. The incident of the module does not
  change meanwhile (04).

The limits of 03, 04 and 10 are proved in
[`ModuleHealth.lean`](../../contracts/lean/Abastevo/Rules/ModuleHealth.lean)
([rule contracts](../architecture/rule-contracts.md)).

## Declaring a module

One entry in a `contracts_*.go` file. The label and the sentence of a check are
read by a person, so they are in Portuguese and say what is wrong, not the name of
a table.

```go
{
	Module: "forum", Label: "Fórum",
	Paths: []string{"/v1/forum", "/v1/admin/forum"},
	Jobs:  []string{"forum-bulletin"},
	Checks: []Check{{
		Name: "agenda-late", Rule: "B-BR-FOR-20", Level: Broken, Every: 5 * time.Minute,
		Says:  "Um post agendado passou da hora e não foi publicado.",
		Count: "SELECT count(*) FROM forum_post_schedules WHERE state = 'SCHEDULED' AND publish_at < now() - interval '10 minutes'",
	}},
	Probes: []Probe{{Path: "/v1/forum/posts"}},
}
```

- `Count` counts the rows that break a rule; it is zero on a healthy product. `Last`
  is the last time that something happened, with its `Limit`; it answers nothing
  while the module is switched off.
- `EachCompany: true` for a `Count` about tables that belong to a company (`org_*`
  with row security). Without it the answer is always zero.
- Ask what the database does not already refuse: a constraint needs no check.
- Count only what the product promises, after the longest time that its job takes. A
  new fact about companies goes into `TestCompanyFactsOnHealthyAndBrokenCompanies`:
  it answers zero on two healthy companies and counts the rows of the broken one.
- The question uses an index. `ops modules check` prints the time of each one.
- The login of the worker must be able to read the tables: generate the
  [runtime grants](../backend/testing.md) again in the same change.

## Commands

```sh
ops modules check                      # every contract, now; error when one is broken
ops modules check --module forum
ops modules list                       # what each module declares
ops modules probe --base https://…     # the safe public addresses, before and after a release
```

Alerts: [monitoring](monitoring.md). Page: *Saúde dos módulos* in the
[backoffice](../product/backoffice.md), for the owner.
