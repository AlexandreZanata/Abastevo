# Android release build

The main-only `android-release` workflow publishes signed Android **staging
prereleases** in this repository after the exact current main SHA passes the
`quick`, `CI` and `backend` push workflows. This is independent from backend/site
autodeploy. It does not certify production, Play Store or iOS.

A merge that lands while the previous commit is still in CI cancels that
commit's runs. A cancelled run skips the release gate instead of failing it:
the superseded commit gets no release, and the newer one is released when its
own three workflows pass. A run that failed still fails the gate.

## One delivery per commit

The three push workflows can finish together, and each one starts
`android-release` and `android-play-deploy`. Runs of one workflow wait for each
other, so the gate of a later run sees the earlier result:

- After an automatic run delivered the commit, the next automatic run ends at
  the gate with the notice "This commit was already delivered".
- A failed, cancelled or gate-only run delivered nothing, so the next run
  delivers.
- A manual run always passes this check, and never counts as the automatic
  delivery: an upload to `internal` must not keep a commit out of production.

`release-staging` applies the same rule by looking for the commit's published
release manifest.

## Versions and retries

`release/android/channel.json` fixes the baseline at main `972df4f4`, version
3.1.0/code 4. Each subsequent first-parent main delivery increments the patch and
version code once: the first is 3.1.1/code 5. Construction commits inside one merge
count as one delivery. Do not edit this epoch after publication. A future major
or minor baseline change must explicitly preserve increasing version codes.

Versions are derived by `scripts/android/release_flow.py`; Gradle receives both
`androidReleaseVersionName` and `androidReleaseVersionCode`. Local debug builds
retain 3.1.0-debug/code 4. Manual retries use **Actions → android-release → Run
workflow**, on main with its full current SHA; the same three gates still apply.
Same-head retries download and reverify an existing complete publication instead
of rebuilding/replacing assets. A conflicting tag or asset fails closed. Failed
uploads remain draft; no clobber, force-tag or direct-main push is used. GitHub's
tag lookup resolves published releases only, so publication also searches the
release list: the draft it just created, or one an interrupted run left, is
completed rather than duplicated, and more than one release claiming the tag
fails closed.

## Signing identity

The first signing identity was generated with the maintainer's authorization.
Its public certificate and SHA-256 pin live in `release/android/`; preserve them
for Android updates. The private PKCS12 key and passwords are encrypted GitHub
environment secrets in **android-staging-release**, with a custom main-only
branch policy:

- `ANDROID_RELEASE_KEYSTORE_BASE64`
- `ANDROID_RELEASE_KEYSTORE_PASSWORD`
- `ANDROID_RELEASE_KEY_ALIAS`
- `ANDROID_RELEASE_KEY_PASSWORD`

Keep an encrypted offline backup of the initial private key and credentials.
They cannot be recovered from GitHub secrets. Do not create a new identity for a
retry. Temporary runner key files are mode 600 and removed on success or failure;
keys/passwords never enter logs, artifacts, source or release attachments.
The existing `ANPFUEL_KEYSTORE_*`/`ANPFUEL_KEY_*` local environment interface is
retained, with PKCS12 store type. Never use the Android debug key for releases.

## Local signed build

With `signing.properties` (or the signing environment variables) in place,
`bash scripts/validate-release-build.sh` builds the signed release APK and AAB
and verifies the signature; use it for the owner-signed Play upload.

## Official owner distribution

The original copyright holder's official APK has no forced creator-credit strip.
Third-party users/derivatives must follow the persistent visible-credit steps and
HTML/Android examples in [the licensing guide](../product/licensing.md). License/copyright and
third-party notices remain bundled as legal records.

## Verification and published files

The workflow builds `:app:assembleRelease :app:verifyReleaseApkSize` with JDK 17,
Android 36 platform tools, R8/resource shrinking and the pinned native CoMaps engine.
`scripts/android/artifact.py` requires the package `com.anpfuel.app`, exact derived
version, non-debuggable manifest, pinned signing certificate, native map engine
for each advertised ABI and the existing **80-MiB** APK ceiling. It verifies the
in-APK project/original/third-party license bundle and rejects private key files.

Each `android-vX.Y.Z` prerelease attaches the APK, `release.json`, `SHA256SUMS`,
public certificate, current Abastevo license, preserved original MIT notice and
CoMaps/third-party notices. The manifest identifies the exact source commit,
staging origin, version, certificate, ABI set and every payload hash/size.
Publication reads back GitHub asset digests before exposing a draft. Existing
published assets are immutable to this workflow. AAB generation and iOS are not
part of this channel.

### APK size

`verifyReleaseApkSize` measures the unsigned APK; the signature adds about 33 KB.
Android keeps `resources.arsc` and the native libraries without compression, so a
text costs its full length in every language. Two rules in `app/build.gradle.kts`
keep waste out:

- `resourceConfigurations` lists the eight languages of the app. The map engine
  and the AndroidX and Google libraries translate their own texts into about 90
  others, 5 MB that no screen shows. `zh-rTW` stays only because Android puts a
  phone's Traditional Chinese first when the APK has a resource in it; without
  one, a phone with Traditional Chinese and then English would open in English.
- `noCompress` protects the files that the map engine reads in place from the APK.
  Its JSON files are taken by name from the engine itself, so the JSON of the app
  is compressed. A shipped JSON file must not have the name of an engine file.

To see where the bytes are, compare `unzip -v` of two release APKs, and
`aapt2 dump resources` of both for the texts.

Run release-rule tests without signing secrets:

```sh
python3 -m unittest discover -s scripts/android -p 'test_*.py'
```

The old Gate 15/v2.0.0 publication instructions are historical; they do not govern
this channel. Current acceptance
records actual local/remote evidence and any outstanding delivery obligations.

## Google Play autodeploy (`com.abastevo`)

The separate main-only `android-play-deploy` workflow (`.github/workflows/android-play-deploy.yml`)
publishes signed Android App Bundles (`.aab`) for the live Google Play listing
`com.abastevo` without altering the GitHub staging APK channel (`com.anpfuel.app`).

- **Distribution switch:** pass `-PandroidDistribution=play` (or `ANPFUEL_ANDROID_DISTRIBUTION=play`)
  to build with `applicationId = "com.abastevo"` while preserving Kotlin/Java `namespace` and modules.
- **Versioning:** `release/android/play-channel.json` shares the `main` epoch and monotonic
  `versionCode` progression with `release/android/channel.json`.
- **Environment:** `android-play-release` (main-only branch policy), requiring secrets:
  - `PLAY_UPLOAD_KEYSTORE_BASE64`
  - `PLAY_UPLOAD_KEYSTORE_PASSWORD`
  - `PLAY_UPLOAD_KEY_ALIAS`
  - `PLAY_UPLOAD_KEY_PASSWORD`
  - `PLAY_SERVICE_ACCOUNT_JSON`
- **Verification & upload:** `scripts/android/play_bundle.py` verifies `jarsigner` signature,
  `com.abastevo` manifest identity, native map engine ABIs, bundled licenses, the language
  contract below, and hygiene before
  uploading `app-release.aab` + `mapping.txt` to Google Play (`production` on `main`, or selectable
  track via `scripts/publish-play-release.sh --publish --track <track>`).

## B-BR-LOCALE-01: every in-app language reaches the phone

Settings › Language switches the app among its eight languages without
changing the system language. Google Play installs an App Bundle as
per-language splits by default, so a phone in English received only the
English strings and every other flag fell back to English (found on Play
3.1.60). The app therefore keeps all languages in the base APK
(`android { bundle { language { enableSplit = false } } }` in
`app/build.gradle.kts`). The build also names the languages to keep
([APK size](#apk-size)); a new flag in Settings needs its qualifier there, and
`locale_contract.py` fails without it.

Three checks keep the contract:

- quick-verify runs `scripts/android/test_locale_contract.py`. It fails when
  the Gradle rule disappears or a flag in `SupportedLocale.kt` has no
  `values-*/strings.xml`.
- `play_bundle.py` reads the signed AAB's `BundleConfig.pb` and refuses the
  upload when Play would split languages.
- The instrumented `AppLanguageContractTest` resolves each flag's own
  strings through `AppLocaleApplier`.

To check a bundle by hand, build APKs for an English device with bundletool
(`build-apks --device-spec` with `"supportedLocales":["en-US"]`). Language
resources must stay in `base-master.apk`, with no `base-en.apk` split.
