# Reload national station locations after checking municipalities

## Prepare one snapshot offline

Work outside Git with a private directory and `umask 077`. Freeze the
[ANP data and OSM references](../architecture/sources/national-stations.md)
under the [source limits](../architecture/sources/national-limits.md).
Retain the edition, UTC retrieval time, byte length and SHA-256 for each
input. Attribute ANP for official station facts and IBGE (CC BY 4.0) for
the [simplified municipality boundaries](https://servicodados.ibge.gov.br/api/v4/malhas/paises/BR?formato=application%2Fvnd.geo%2Bjson&intrarregiao=municipio&qualidade=minima).
Use the IBGE municipal GeoJSON with seven-digit `codarea` values. The
8 MiB input limit and geometry checks apply before matching.

Use the current prepared registry with resolved IBGE codes and the approved
OSM, CNEFE and RFB extracts. Keep API pages alone inside `api/`. Set `IN`
to that snapshot, `OUT` to a fresh private directory and `OBSERVED` to the
actual RFC3339 observation time. From `tools/station-prep` run

```sh
set -eu
umask 077
cargo build --release --locked --bin prepare_national_matches \
  --bin prepare_open_geocode --bin prepare_national_coverage
bin=target/release
"$bin/prepare_national_matches" --api "$IN/api" --osm "$IN/references.ndjson" \
  --registry "$IN/assertions.jsonl" --malha "$IN/municipalities.geojson" \
  --observed-at "$OBSERVED" --output "$OUT/a2"
"$bin/prepare_open_geocode" --registry "$IN/assertions.jsonl" \
  --decisions "$OUT/a2/decisions.ndjson" --osm "$IN/references.ndjson" \
  --cnefe "$IN/cnefe.ndjson" --rfb "$IN/rfb.ndjson" \
  --observed-at "$OBSERVED" --output "$OUT/b2"
"$bin/prepare_national_coverage" --registry "$IN/assertions.jsonl" \
  --a2 "$OUT/a2" --b2 "$OUT/b2" --output "$OUT/coverage" \
  --publish-anp-reported --publish-address-point
```

The last two flags reflect D1 and D2. Supply `--national-api` or
`--national-cnefe` only with proof of complete corresponding national
inputs. Rerun all three stages together. Coverage rejects old A2 output
without the IBGE digest and checks the decision and review hashes.
It also checks the B2 input digest against the new decisions.

## Identify previously published pins that may stay visible

Set `PREVIOUS` to the approved earlier coverage directory with its
`locations.ndjson` and `locations-manifest.json`. Keep manifests from the
trusted preparation run. Check their recorded digests before comparing.
From `tools/station-prep` run

```sh
python3 -B scripts/review_station_pin_changes.py \
  --previous "$PREVIOUS" --current "$OUT/coverage" --a2 "$OUT/a2" \
  --output "$OUT/private-pin-review.json"
```

The command checks both location streams and their counts, the new
decision digest, the registry binding and the presence of the IBGE digest.
It prints only a count. The new private file lists station keys, UF when
known, previous and replacement tiers and the A2 reason for each prior ANP
L1 or L3 location that is missing or has a lower replacement tier. The A2
reason describes the new decision. Check `a2/rejects.ndjson` for the rejected
ANP evidence when OSM independently qualifies. Keep the file outside Git
and the served directories. A repeated run needs an unused output path.

The two artifacts cannot prove the current database projection. Before
acting on any candidate check the station identity, its current revision,
provider, source reference and point against the approved prior batch.
Preserve manual corrections and independent providers. A changed registry,
a smaller snapshot or a disabled owner option can also explain an omission.
Escalate any mismatch for review. The comparison never clears a projection.

## Inspect before any write

1. Compare `a2/summary.json` and `coverage/coverage.json` with the previous
   generation by UF. Reconcile registry membership, duplicate keys, missing
   polygons and the counts for each tier. Check the IBGE digest against the
   snapshot. Investigate missing polygons and unexpected population changes.
2. Review `a2/rejects.ndjson` and `a2/decisions.ndjson` privately. Cross-check
   rejected points against the input by station key. An invalid ANP point
   cannot appear as a reviewed or ANP-reported location. Independently
   proven alternatives retain their own attribution. Check a sample near
   boundaries against better evidence before deployment.
3. Read `coverage/apply-plan.json`. Verify the backed-up database and
   previous generation, then rehearse on an isolated restored copy. With
   the test database supplied through the existing secret injection, run

   ```sh
   station-locate --locations "$OUT/coverage/locations.ndjson" \
     --manifest "$OUT/coverage/locations-manifest.json" \
     --dry-run --report "$OUT/locate-dry.json"
   ```

4. **Check old pins separately.** The location loader appends revisions.
   Omitting a pin leaves an existing projection in place, and a lower tier
   cannot replace a higher one. Compare previously published ANP pins with
   rejected station keys in the prepared batch. Require an independently
   reviewed correction or withdrawal of stale projections before switching
   generations. Stop if any old invalid point remains visible. Never remove
   the station from the registry to hide a point.
5. After owner approval, repeat the dry run on the intended target. Resolve
   every unexpected skip first. Use the verified files with the same command,
   removing `--dry-run` and writing a separate report. Follow the approved
   map-load plan for OSM assertions and [rebuild the static overlay](map-static-overlay.md).
   Verify the public city list still includes stations without a pin, the
   sample nearby results contain no rejected ANP point and the prices link
   to the right station. If validation fails, suspend the switch, use the
   verified recovery copy and previous map generation as appropriate, and
   repeat the checks before serving traffic.
