# Third-party licenses and notices

The [Abastevo project license](LICENSE) applies to material the project owner
can license. It does not replace the following notices or the terms of data
sources, dependencies, fonts and other third-party material.

- Original project/origin MIT notice: [LICENSES/MIT-original.txt](LICENSES/MIT-original.txt).
  The notice is retained exactly as shipped before this license transition;
  historical revisions keep their accompanying license.
- CoMaps native SDK core: [Apache-2.0 license](maps/engine/vendor/LICENSE) and
  [upstream copyright/notice](maps/engine/vendor/NOTICE). The exact admitted
  third-party inventory and full retained terms are indexed in
  [the native engine notices](release/notices/comaps/THIRD_PARTY_NOTICES.md).
  Bundled MIT, BSD, Artistic, Zlib, Boost and other notices remain unchanged.
- Fuel icons, legacy Material Design Icons and source data:
  [third-party attribution](docs/assets/attribution.md).
- OpenStreetMap map data and other geocoding/map providers retain their required
  on-screen attribution and source terms; see [data sources](docs/architecture/data-sources.md).
- Road-cost data: toll points and the road graph are derived from
  OpenStreetMap (ODbL 1.0); energy tariffs come from ANEEL (ODbL 1.0); toll
  plazas and roadside bases from ANTT (CC BY); help and free-flow channels from
  Sem Parar open data (CC BY 4.0). Sources, licences and the open files are in
  [the source register](docs/architecture/sources/road-costs.md).
- OpenCNPJ is a separate offline backend preparation tool, not part of the APK.
  Its selected MIT notice and pinned binary/source provenance are preserved by
  [the registry installation](infra/deploy/registry/README.md).
- CameraX (`androidx.camera` 1.4.2) is Apache-2.0; its `camera-core` native
  image library bundles libyuv under BSD-3-Clause. Review:
  [live board framing](docs/android/ocr-live-framing.md).
- Google Play Billing Library (`com.android.billingclient:billing` 9.1.0) is
  governed by the [Android Software Development Kit License](https://developer.android.com/studio/terms.html);
  its bundled `third_party_licenses.txt` covers its own dependencies. Review:
  [Premium area](docs/android/premium-area.md#dependency-review-google-play-billing-library).
- Google Play In-App Review (`com.google.android.play:review` 2.0.2 and its
  `core-common`) is governed by the [Play Core Software Development Kit Terms of Service](https://developer.android.com/guide/playcore/license);
  its bundled `third_party_licenses.txt` covers its own dependencies. Review:
  [Google Play rating card](docs/android/play-rating.md#dependency-review-play-in-app-review).
- Google Play In-App Updates (`com.google.android.play:app-update` 2.1.0 and its
  `core-common`) is governed by the same Play Core Software Development Kit
  Terms of Service. Review:
  [Update notice](docs/android/update-notice.md#dependency-review-play-in-app-updates).
- Firebase Cloud Messaging (`com.google.firebase:firebase-messaging` 25.0.1
  and its Firebase dependencies) uses Apache 2.0; its `play-services-*`
  dependencies use the Android Software Development Kit License. Review:
  [New ANP week push](docs/android/anp-week-push.md#dependency-review-firebase-cloud-messaging).
- Play and debug builds only: Google Mobile Ads SDK (`com.google.android.gms:play-services-ads` 25.6.0
  and its `play-services-ads-*`, `-appset`, `-measurement-*` and
  `com.google.android.play:hsdp` dependencies) and the User Messaging Platform
  SDK (`com.google.android.ump:user-messaging-platform` 4.0.0) are governed by
  the [Android Software Development Kit License](https://developer.android.com/studio/terms.html);
  their bundled `third_party_licenses.txt` cover their own dependencies. Their
  AndroidX Browser, WebKit and Privacy Sandbox ads libraries, Guava,
  `failureaccess` and `j2objc-annotations` use Apache 2.0; `checker-qual` uses
  MIT. Review: [rewarded ads](docs/android/rewarded-ads.md#dependency-review-google-mobile-ads-and-ump-sdks).
- AndroidX Credential Manager and its Play services bridge use Apache 2.0.
  The Google ID SDK uses the Android Software Development Kit License.
  Review: [Android sign-in](docs/android/sign-in.md#dependency-review).
- Kotlin, Android Jetpack, Room, OkHttp and other dependencies retain their own
  license files and notices. The Abastevo visible credit does not replace them.

ANP, IBGE, RFB and community data are not relicensed as Abastevo source code.
Their source, privacy, attribution and redistribution rules remain separate.
