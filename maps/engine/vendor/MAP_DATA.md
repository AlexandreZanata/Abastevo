# Abastevo map data

© OpenStreetMap contributors. The OSM-derived map databases are available
under the [Open Database License 1.0](../upstream/licenses/ODbL-1.0.txt).
Read the [OSM attribution and reuse terms](https://www.openstreetmap.org/copyright)
and [ODbL online](https://opendatacommons.org/licenses/odbl/1-0/).
Preserve attribution and the applicable license and offer the derived
database or complete changes when sharing derivatives. Other inputs retain
the terms listed in their source records. The [engine source](SOURCE_OFFER.md)
and its Apache license cover separate material.

## Data in this Git revision

The [SDK archive](sdk-release.aar) contains the first three files below.
Its [asset inventory](../upstream/resource-admission.json) records the
source decisions, lengths and SHA-256 digests. The Android app also bundles
the [Brazil region lookup](../../../data/src/main/assets/map_regions_brazil.txt).
You can obtain all four data files from this repository without installing
the app. Use a permalink to the same commit when citing a release.

| Path in the base APK | Bytes | SHA-256 |
| --- | ---: | --- |
| `assets/countries.txt` | 363790 | `feacd23b1ea2320b05ac37045bcd9c11f86a41f343bd783cc91ac0c6d2702689` |
| `assets/countries_meta.txt` | 12133 | `fe19df7cb36890e69b38f3f1f9502a5de6ec3ad98921244defed81975afea23d` |
| `assets/packed_polygons.bin` | 5196276 | `fab76fc9d0759c75f837c014bbfdc4214cf8fb1a1780a70217bc39184f55c611` |
| `assets/map_regions_brazil.txt` | 93696 | `75dfafbbbd6e9c24c962dd799bb2d791e70acc6cf4a4b8c6c18ba410ec62a0ff` |

The [CoMaps source tree](https://github.com/comaps/comaps/tree/4587b8ad4d12c9f59982709fdaf03cc925948827/data)
supplies the reference data. The [region generator](../../../scripts/maps/generate-map-regions.py)
simplifies the Brazil border polygons into 23 leaf regions using a 0.01 degree
tolerance. The lookup selects a region for download. Street maps arrive
separately as MWM files.

From a checkout, extract and hash the files in a fresh directory.

```sh
set -eu
out=$(mktemp -d)
unzip -q maps/engine/vendor/sdk-release.aar 'assets/countries*.txt' \
  assets/packed_polygons.bin assets/abastevo-map-licenses/notices.zip -d "$out"
cp data/src/main/assets/map_regions_brazil.txt "$out/assets/"
sha256sum "$out"/assets/*.txt "$out"/assets/packed_polygons.bin
unzip -p "$out/assets/abastevo-map-licenses/notices.zip" ODbL-1.0.txt
```

For an APK you already have, use the same paths with `unzip -p`, including
`assets/map_regions_brazil.txt`. The [archive digest](SOURCE_OFFER.md) identifies
the SDK input. An app built from another revision can contain different data.

## Regional street maps

Use the [offline reader](../../../scripts/maps/map_data.py) with Python 3.10+
and the same installed `cryptography` package as the
[map proof tool](../../../scripts/maps/native-proof-server.py).
It reads local files only. List the manifest addresses for the 23 regions.

```sh
python3 scripts/maps/map_data.py --regions
```

The [Android defaults](../../../gradle.properties) use `https://abastevo.com.br`.
For example, the requested address for Paraná East is
`https://abastevo.com.br/dados/mapa-dist/regions/brazil-parana-east/manifest`.
Save the public response as `manifest` and keep the original bytes. Inspect it
using the matching region slug and the trusted settings for that release.

```sh
python3 scripts/maps/map_data.py --region brazil-parana-east manifest
```

For builds with overrides, pass `--properties PATH` pointing to a trusted
file containing only the corresponding `mapDistBaseUrl` and `mapDistKeys`
values. Never take these values from the envelope. No private key is needed.

The report includes the signed generation, engine and generator revisions,
sources, license, attribution, overview and dependencies. For each package
use the reported URL to obtain the exact bytes and check the length and
SHA-256 before using them. URLs follow
`/dados/mapa-dist/{generation}/{package_id}`. Save the file at the signed
`path` under a local directory, including any numeric subdirectory. A package
ID can differ from the native filename. Keep every package in the generation.

The [regional generator](../../../scripts/maps/generate-regional-map.sh)
uses a local OSM extract and records input and output hashes. The
[manifest builder](../../../backend/cmd/mapmanifest/main.go) records
dependencies and source terms in the [v1 manifest](../../../contracts/map/native-map-manifest-v1.schema.json).
To check a local set of package files with the project's
[map verifier](../../../backend/cmd/mapverify/main.go), supply a local
`mapverify` executable and the root containing the signed paths.

```sh
set -eu
dir=$(mktemp -d)
python3 scripts/maps/map_data.py --region brazil-parana-east --manifest-only manifest > "$dir/verified.json"
mapverify --manifest "$dir/verified.json" --root ./packages
```

### Verification boundary (B-BR-MAP-DATA-01)

Derive URLs from the trusted build origin only. Verify the pinned Ed25519
signature on the exact manifest bytes, the envelope digest, the expected
region, package identities, declared rights and dependency references before
printing package addresses. Reject unsafe paths and ambiguous identifiers.
The reader never fetches data. A signed manifest can change over time.
Retain its original envelope, package hashes and the release reference.
An address alone cannot establish server availability or past-generation
retention. Public distribution still requires the
[release review](../../../docs/operations/map-release-review.md), including
evidence of free public access to the complete derived data and human review.

### Offline example (BUC-MAP-DATA-01)

The [Go-signed fixture](../../../contracts/testdata/map/dist-kotlin-v1/README.md)
contains synthetic bytes with its own public key and license. This example
prints loopback URLs without contacting a server or changing app settings.

```sh
set -eu
sample=contracts/testdata/map/dist-kotlin-v1
dir=$(mktemp -d)
printf 'mapDistBaseUrl=http://127.0.0.1:18766\nmapDistKeys=test-key:%s\n' \
  "$(cat "$sample/test-key.pub")" > "$dir/example.properties"
python3 scripts/maps/map_data.py --properties "$dir/example.properties" \
  --region test-rect "$sample/distribution.json"
python3 -B -m unittest discover -s scripts/maps -p test_map_data.py
```

The report must list the 4,096-byte region and the 2,048-byte world
dependency. The tests check both local payloads, reject damaged envelopes
and cross-check the four bundled files against the hashes above.
