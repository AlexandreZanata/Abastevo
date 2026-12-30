# Mercado historical audit

An offline checker for prepared Senatran editions. It rereads the official
controls that the importer does not use, compares two editions over their
common months and replays the Rust reader. It never downloads, promotes,
schedules or edits anything. The importer is described in
[market-rust.md](../../docs/product/market-rust.md) and
[market-health.md](../../docs/product/market-health.md).

## Acceptance rules

* **B-BR-MARKET-AUDIT-01, read only.** Editions, source files and
  geography are opened for reading. An output folder may not contain, or be
  inside, any input. The command has no online mode. A missing source stays
  missing and is reported as unverified.
* **B-BR-MARKET-AUDIT-02, identity before content.** An edition counts only
  when the archive matches the manifest digest, the embedded metadata equals
  the manifest, the calendar has 13 consecutive months and every source has
  one official address, one period and one digest.
* **B-BR-MARKET-AUDIT-03, second path.** Totals are confirmed from official
  figures that the reader ignores or does not publish: the municipal TOTAL
  column, the national cell above the municipal header, the five regional
  subtotals, the national row and shares of the percentage table, and the
  RENAVAM fuel table. The importer's parsing code is not called or copied.
  Its 34 reviewed spellings are not read either. A municipal label that is
  not an exact IBGE name must be the only possible match for its counts.
* **B-BR-MARKET-AUDIT-04, places and types.** Reconcile Brazil, 27 UFs and
  every municipality or equivalent by IBGE code, each of the 21 types and
  the 13 monthly totals. A registration without a municipality stays in its
  UF and in Brazil and is shown as a residual.
* **B-BR-MARKET-AUDIT-05, two denominators.** The plated fleet and RENAVAM
  are never added, substituted or used to correct each other. In each place
  the listed descriptions, the others and the unknown ones add up to the
  RENAVAM total, and that total equals the fuel table.
* **B-BR-MARKET-AUDIT-06, absence is not zero.** A month without an
  observation is null in the edition and has no variation. A zero needs an
  official zero. A smaller fleet alone is not an error.
* **B-BR-MARKET-AUDIT-07, revision is not movement.** The key is month, IBGE
  code and type. The same month with another count is a revision. Another
  month is a change in stock. The month that leaves the moving window is not
  a loss. No statement about sales, new registrations or revenue follows
  from a change in stock.
* **B-BR-MARKET-AUDIT-08, zero base.** A relative difference divides by the
  older count. When the older count is zero it is undefined, is never shown
  as infinite or 100% and is listed apart, by absolute size.
* **B-BR-MARKET-AUDIT-09, stable evidence.** The same inputs give the same
  report bytes. Times, host and measurements go to a separate file.
* **B-BR-MARKET-AUDIT-10, the last good report survives.** A report becomes
  visible only when complete. An interruption, a full disk, a second writer
  or a failed input leaves the previous one intact.
* **B-BR-MARKET-AUDIT-11, short diagnostics.** Messages carry a class, a
  period and a stage. They never carry source rows, private paths, response
  bodies or credentials.

## Use cases

* **BUC-MARKET-AUDIT-VERIFY.** Before an edition is reviewed, the operator
  checks it against the official files kept by the updater and receives a
  verdict with every divergence by month, code and type.
* **BUC-MARKET-AUDIT-COMPARE.** With the serving edition and a candidate, the
  operator sees which past months were corrected, which codes or spellings
  changed, which coverage was lost and what is only the passage of time.
* **BUC-MARKET-AUDIT-REPLAY.** After a change in the reader, the toolchain or
  the host, the operator repeats the offline preparation and learns whether
  the output is still the same, whether it still explains the edition and
  what it cost.
* **BUC-MARKET-AUDIT-MATRIX.** Before a new layout is accepted, the operator
  sees which variations the reader supports, which it must refuse and which
  need a person.
