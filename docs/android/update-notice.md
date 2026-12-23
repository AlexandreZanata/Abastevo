# Update notice

Rule: [B-BR-UPDATE-01](../product/notifications.md#b-br-update-01-new-version-notice).
Code: `UpdateNoticeRule` (domain), `UpdateNoticeStore` and
`AppReleaseHttpClient` (data), `update/AppUpdates.kt`, `HomeUpdateNotice` and
`UpdateNoticeDialog` (app).

| Build | New version from | "Atualizar" opens |
| --- | --- | --- |
| Play (`-PandroidDistribution=play`) | Play In-App Updates | Play's immediate update screen; the store page when Play refuses it |
| GitHub APK | `api.github.com/repos/AlexandreZanata/Abastevo/releases` (version code in the release text) | The release page |
| Debug | Never asks | – |

## Publish highlights

The rows come from `https://abastevo.com.br/app-novidades.json`, built from
`landing/content/app-highlights.json`. Add an entry when a version brings
something a driver notices:

```json
{
  "since": 91,
  "icon": "toll",
  "text": { "pt-BR": "Pedágio e frete no planejador", "en": "Tolls and freight in the planner" }
}
```

- `since` is the first Android version code that has it. Only people below that
  code see the row.
- `icon` is one of `fuel`, `toll`, `weather`, `map`, `charging`, `community`,
  `savings`, `other`.
- `text` needs all eight app languages, up to 80 characters each. The build
  refuses anything else.
- A highlight reaches only installs that already have this notice.

## Check it

Play answers only for an install that came from Play. Use
[internal app sharing](https://developer.android.com/guide/playcore/in-app-updates/test):
install a lower version code from a sharing link, open the link of a higher
one without installing it, then open the app.

## Dependency review: Play In-App Updates

- **Need:** Play knows whether this device can receive the version (staged
  rollout, device support, country). A version number read elsewhere would
  announce updates the store does not offer yet.
- **Artifact:** `com.google.android.play:app-update:2.1.0`, pinned in
  `gradle/libs.versions.toml` and used only by `:app`. `app-update-ktx` is not
  used.
- **Transitives (POM):** `play-services-basement` 18.1.0,
  `play-services-tasks` 18.0.2 and `core-common` 2.0.3 are floors the app
  already meets.
- **License:** [Play Core Software Development Kit Terms of Service](https://developer.android.com/guide/playcore/license),
  proprietary Google terms. Listed in `THIRD_PARTY_NOTICES.md`.
- **Security and privacy:** published by Google and fetched over HTTPS. The app
  sends no account, price or location to the library. The GitHub build contacts
  GitHub, which sees the device's IP address like any download page. Both reads
  stop after 10 seconds and 256 KiB.
