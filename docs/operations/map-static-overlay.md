# Static map overlay hosting

The static map overlay is an immutable, release-addressed per-UF JSON view of
the active map generation, with the latest published official week's prices
embedded when available. It lets the CDN/web tier absorb map traffic while the
API only answers price taps.

## Release layout

```text
<map-root>/
  current -> <release>          atomic symlink, the only served path
  <release>/
    manifest.json                generation, price week, counts, file hashes
    AC.json, AL.json, ...        one file per UF; `??.json` for unknown state
```

`<release>` is `<sanitized-generation>-<content-sha256-prefix>`. Old releases
stay in place; the overlay is never rewritten in place.

## Builder

`backend/cmd/mapoverlay` reads the active `map_generations` row, its
`map_assertions`, the active CNPJ identifiers, and the latest
`official_current_revisions` week. It runs in a read-only transaction and never
writes to PostgreSQL. A [delisted station](../product/stations/catalog.md)
(B-BR-D13) has no pin and no assertion in a release; build a new release after
the status of a station changes, also when an operator
[puts it back](registry-runs.md#put-a-station-back).

```sh
# inside the staging cluster (DSN injected from the secret, never printed)
mapoverlay --output /srv/portal/map
```

On the staging VPS the host path is
`/opt/abastevo-temp/enterprise/portal/map` (uid/gid 65532, mode 700). The
builder writes `0644` JSON files and updates `current` atomically.

The manifest records:

- `generation` / `generation_id` / `source_revision` / `activated_at`;
- `price_week` (`survey_week_start`, `survey_week_end`) or `null`;
- per-file bytes, SHA-256, assertion count and priced assertion count;
- `content_sha256` over the release metadata and per-file hashes.

Each assertion carries source, kind, name, CNPJ, OSM identity, coordinates,
quality, display point, services, rights, capabilities and a `prices` array.
An absent price is explicit as an empty array; the overlay never claims live
status.

## Staging web tier

The same-origin web tier mounts the portal root at `/srv/portal`. Add this
handler before the portal `/dados/*` handler in the
`abastevo-temp-web-caddyfile` ConfigMap:

```caddyfile
	# Static map overlay releases are content-addressed and never change.
	handle_path /dados/mapa/* {
		root * /srv/portal/map
		header Cache-Control "public, max-age=31536000, immutable"
		file_server
	}
```

Then restart the web deployment:

```sh
kubectl -n abastevo-temp rollout restart deployment/abastevo-temp-web
kubectl -n abastevo-temp rollout status deployment/abastevo-temp-web
```

The handler strips `/dados/mapa`, so:

- `/dados/mapa/current/manifest.json`
- `/dados/mapa/<release>/PR.json`

resolve under `/srv/portal/map`. The edge keeps `X-Robots-Tag: noindex` and the
other security headers.

## Validation

```sh
curl -sSI https://teste.abastevo.com.br/dados/mapa/current/manifest.json
curl -sSI https://teste.abastevo.com.br/dados/mapa/current/PR.json
```

Expect `200`, `Content-Type: application/json`,
`Cache-Control: public, max-age=31536000, immutable` and
`X-Robots-Tag: noindex, nofollow`.

## Rollback

Old releases are retained. To roll back, atomically point `current` at the
previous release directory; the Caddy route does not need a restart:

```sh
ln -sfn <previous-release> /opt/abastevo-temp/enterprise/portal/map/.current.tmp
mv -T /opt/abastevo-temp/enterprise/portal/map/.current.tmp \
  /opt/abastevo-temp/enterprise/portal/map/current
```

Never edit a release directory in place. Rebuild with `mapoverlay` if the
generation or official week changes.

## Operational limits

- The builder is read-only against PostgreSQL; it does not import, publish or
  migrate.
- Run it as uid 65532; the map root and release files stay private on the host
  and readable by the Caddy process.
- Do not log the DSN. The staging apply uses a temporary pod with only
  `ANPFUEL_DATABASE_URL` from `abastevo-temp-secrets`.
- The current staging sample has 565 assertions, 19 UFs and 102 priced
  assertions for the 2026-10-18..2026-10-24 official week. This is pipeline
  coverage, not a national coverage claim.

## B-BR-MAP-STATIC-01 · Android station pins

Build and verify a new overlay before enabling `-PmapStaticOverlayEnabled=true`
in an Android build. The switch defaults to false and uses the existing
`mapDistBaseUrl` HTTPS web origin. Disable it to restore the traditional online
discovery flow. No new scheduled work or application API is required.

The builder adds a small line-delimited projection for each UF with directory
stations to the existing manifest. The `pin_format` value is
`abastevo.station-pins-v1`. A `PR.pins` file starts with a JSON header containing
format, generation, UF and UTC activation time, followed by one JSON object
per active directory pin. Keep only the canonical station UUID, public name,
IBGE municipality code, point and quality. Price, CNPJ and contributor data
are unnecessary. Unknown and centroid-only records do not grant routing.
The complete JSON and precompressed JSON remain available with their rights,
attribution and prices. The compact projection uses the same source tiers.
The map must credit ANP, IBGE and © OpenStreetMap contributors (ODbL).

In this mode, selecting a city opens its state's snapshot. Panning and name
search are local, with the existing 15 km and 100-item viewport bounds.
No position or query text is sent to the static host. A station selection
opens the existing UUID-based detail and price sheet. An outage must not
turn a viewport or search into a station API call. A cached snapshot retains
its activation date, which is not a price collection date. Select a city in
another UF to switch regions.

Require a short cache lifetime for the moving manifest (300 seconds in the
current web configuration) and immutable release files. Validate the release
path, file size, SHA-256, format, state, generation and count before replacing
the previous copy. TLS authenticates the web origin. A hash alone does not
authenticate a publisher. Limit a file to 16 MiB, 30,000 pins and 8 KiB per
line. Keep 64 MiB of station files including staging in app-private storage
outside backups. Evict least recently used other states first. Never promote
partial data after process death or a full disk. A successful new manifest
without the chosen UF retires that state's old pins.

### BUC-MAP-STATIC-01 · Acceptance

Use an isolated builder database and loopback host. Verify that selecting
another city in the same state, panning and searching send no new request
within the refresh interval. Stop the host and recreate the reader. Expect
the previous verified pins with a visible date. Test concurrent refresh,
oversize, corrupt bytes, wrong state, incomplete transfer, stale temporary
file, withdrawal, storage pressure and the disabled path. Keep hardware and
nationwide deployment approval separate from a synthetic rehearsal.
