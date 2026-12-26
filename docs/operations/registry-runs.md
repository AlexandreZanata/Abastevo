# Registry runs operator runbook

Scope: national registry staging/reconciliation jobs. Staging is
operator-triggered until live source access is verified; the daily
reconcile schedule is disabled for the same reason. Publication is
append-only with no pointer to roll back.

## Schedule

- `registry-reconcile-daily` (`registry-reconcile` v1, every 24 h):
  **disabled** — reason `P25 pending: no live source access yet`.
  Enable only after T02-style live source reconfirmation plus a
  successful operator-triggered staging of the same snapshot shape.
- Daily CSV reconciliation stays the target cadence (B-BR-D12);
  targeted API lookups run on demand for reported/changed CNPJs.

## Operator procedures

- **Stage a snapshot** (operator step, local secrets only): fetch the
  approved CSV/API origin per `docs/product/stations/registry-sources.md`,
  then stage with the bounded `registry.StageCSV`/`Discover` entry
  points (100 MB / 500k rows / page-100 caps). Never hand-edit
  `registry_assertions`; never `TRUNCATE`.
- **Reconcile**: enqueue `registry-reconcile` v1
  `{source, snapshot}` (dedupe key `registry-reconcile:<source>:
  <snapshot>` converges duplicates) or run the worker with the
  schedule enabled. Only `complete` runs publish; anything else is
  refused by `ReconcileRun`.
- **Pause**: keep the schedule disabled (default) or redeploy with the
  entry disabled; in-flight runs finish their batch and report —
  nothing half-publishes. Resume by re-enqueueing the snapshot (replay
  is idempotent).
- **Retry**: failed jobs retry with backoff to the cap via the
  platform dispatcher, then park as dead; replay dead or re-enqueue
  the same snapshot after fixing the cause. Stale leases expire and
  are fenced by token (a dead worker never double-publishes: the
  assertion key converges).
- **Quarantine**: inspect `registry_source_runs` (`quarantined` +
  `error_code` + counts); fix the source/layout and stage a new
  snapshot. Last-good catalog stays served throughout (D05).
- **Last success / freshness**: `LastCompleteRegistryRun(source)`
  (snapshot, finished_at, counts). Alert when age exceeds 24 h past
  the daily target or the 48 h escalation threshold (B-BR-D12
  objective, measured from sufficient evidence, not inauguration).
- **Rollback**: no publication pointer exists by design. Revocation
  sticks via status until an operator [puts the station
  back](#put-a-station-back); wrong projections are corrected by new
  audited revisions, never deletes. Disable the source flow to stop further
  publication.

## Put a station back

For a station that was suspended or revoked by mistake (B-BR-D14 in the
[catalog rules](../product/stations/catalog.md)). Run it on the server where
`abastevo-replica status` answers `"role" : "primary"`; the other one has a
[read-only copy](two-servers.md) and refuses the command. Never change
`directory_stations.status` by hand: the refresh of the registry reads the
audit record.

1. See what the command would do. It writes nothing:

   ```sh
   kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- \
     /ops directory reactivate --station <uuid> --operator <id> --reason "<why>"
   ```

   `--cnpj <cnpj>` works in place of `--station`. It refuses a CNPJ that
   more than one station has had, or that its station no longer has.
   A station that has no CNPJ now is refused by its id too: the registry
   could never take it off the lists again.
2. Read the answer: the station, its status, the newest word of the
   registry with its source and date, and an earlier time that it was put
   back.
3. Run the command that the answer prints in the same way, with your reason;
   it ends with `--apply`. When the registry still refuses the station, the
   answer has a warning and the command also needs `--against-registry` with
   that word. A registry that changed its word meanwhile stops it: start
   again.
4. Build a new release of the
   [static map](map-static-overlay.md#builder). Search, map data,
   rankings, averages and the partner API follow within minutes, and the
   public site at its next export.

A refused command changes nothing and ends with an error; so does a
repeated one, because the station is active already. When the connection ends
before the database confirms the change, the error says so: step 1 then shows
whether it was written. The audit page of the backoffice shows the decision as
"Posto recolocado nas listas".

**When the registry still refuses the station**, the next edition or act that
says so again delists it, and the command has to be repeated. The lasting
correction is the one that the ANP makes in its registry.

## Failure table

| symptom | cause | action |
|---|---|---|
| run `failed/oversize`, `row_cap` | snapshot exceeds caps | split scope or recalibrate `[CALIBRATE]` budgets with measured data |
| run `quarantined/missing_columns`, `unknown_columns` | layout drift | freeze new header mapping in policy; new snapshot |
| run `failed/truncated`, `transport`, `provider_error` | source/outage | retry after cause fixed; last good preserved |
| run `quarantined/page_quota`, `request_quota` | traversal quota hit | raise quota deliberately or accept partial explicitly (never complete) |
| a station that was put back is delisted again | a newer edition or act refuses it | the registry has the last word (B-BR-D14); see [Put a station back](#put-a-station-back) |
| job dead after retries | persistent failure | inspect `last_error`, fix, replay dead |
| complete runs age > 48 h | missed source/operator | escalate with cause/status (B-BR-D12), do not redefine eligibility |
