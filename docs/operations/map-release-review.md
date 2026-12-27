# CoMaps and Google Play release review

Run this review before merging an Android change. The [Play workflow](../../.github/workflows/android-play-deploy.yml)
can upload to production when the checks on `main` pass. A successful job for
an earlier commit covers that commit only.

## Verify the SDK without signing or publishing

Run from the repository root for SDK `dd882eb3e9c715dc`.

```sh
(
  set -eu
  dir=$(mktemp -d)
  python3 scripts/maps/provision-comaps-aar.py \
    --aar maps/engine/vendor/sdk-release.aar --output "$dir/sdk"
  python3 -m unittest discover -s scripts/maps -p 'test_*.py'
  python3 -m unittest discover -s scripts/android -p 'test_*.py'
  printf 'Extracted SDK for inspection in %s\n' "$dir/sdk"
)
```

1. Open the [source offer](../../maps/engine/vendor/SOURCE_OFFER.md) at the exact
   public commit without signing in. Check the upstream revision, recursive
   pins, build recipe, notices and all six patches. Apply the patches in
   [builder order](../../scripts/maps/build-comaps-aar.sh) on a disposable
   upstream checkout. Compare the AAR, JAR and both native libraries with the
   [SBOM](../../maps/engine/vendor/sbom.cdx.json).
2. Inspect `assets/abastevo-map-licenses/notices.zip` in the SDK. Its
   `SOURCE_OFFER.md` covers map data. Check the [map data offer](../../maps/engine/vendor/MAP_DATA.md)
   and attribution separately from SDK source access. Verify anonymous
   availability for the actual generations and their dependencies. Reconcile
   the [maintainer decision](../architecture/sources/register.md#comaps-engine-decision)
   with the SDK hash, patches and ABIs. Reopen it if any of them changed.
   `scripts/maps/test_engine_decision.py` compares the SHA-256 in the newest
   decision with the vendored AAR in the quick verification. Only the
   owner's recorded answer may change that hash.
3. For the exact Play candidate, retain the AAB digest, application ID,
   version, signing verification and results for APKs derived from that AAB.
   Check the native libraries, notices, languages and 16 KB alignment in the
   installed splits. A GitHub APK uses a different package and signing path.
4. Have the owner confirm the current [store declarations](../store/play-readiness.md),
   including enabled data collection, location services and ads. Keep private
   account evidence outside the repository. Follow the [release procedure](../android/release.md)
   only after approval.
