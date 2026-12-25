# Device location: city follow and station pre-selection

Drivers who work from city to city rarely change the selected city by hand.
The Android app uses foreground location to bring the city they are in and, when
they contribute a price photo, the station they are standing at. Manual
selection always stays available and wins. A driver who joined Abastevo Coins
also shows with the photo receipt that they were near the station
(B-BR-LOC-05).

## B-BR-LOC-01 Station pre-selection when contributing

- Opening the price-photo station picker without a station target (the
  context-free Contribute entry) asks for location permission when it is not
  granted. Denial keeps the manual flow and offers "Use my location" to ask
  again. A target passed by a station page is never replaced.
- With a fix, the app makes an anonymous `GET /v1/stations/nearby` read
  (15 km radius, 10 stations). For a photo, suggest one pinned station only
  if its distance plus reported horizontal uncertainty fits within 100 m,
  it is the sole plausible UUID, and the catalog municipality and UF agree.
  Another pin whose uncertainty interval reaches the radius counts as an
  alternative. At a border or with a conflicting manual choice, keep the
  manual city. List matching candidates for explicit selection. Choose
  another city to see its stations. Accent-insensitive names aid search but
  never merge branches or override UUIDs. No text is inferred from a photo
  to establish station identity.
- BUC-LOC-PHOTO: Before sending, review the station and address alongside
  the editable prices. Switching stations discards the unsubmitted photo
  and starts a new capture authorization. A photo cannot be reassigned to
  another UUID. Submission always needs the driver’s explicit action.
- The other stations of the city follow the suggestion, nearest first. Stations
  returned by the same read show their straight-line distance; the rest show
  none. Tapping one replaces the suggestion, and typing a name withdraws it.
  The picker does not suggest again until the driver taps "Use my location".
  A station the contributor already picked is never overridden.
- Pre-selection is a convenience only and never becomes the evidence of
  B-BR-LOC-05. The submission of prices still carries no
  location ([community-first capture](community/community-first.md)),
  proximity stays `UNKNOWN` and nothing gains trust from it.

## B-BR-LOC-02 City from the device

The device city is the municipality (IBGE code and UF) of the nearest station
within 15 km of the fix that names one, matched in the local IBGE catalog.

ANP reports a few stations with a position in another city: about 0.5% of the
stations sampled on 2026-12-24 were more than 80 km from their own city, among
them one of Ribeirão Preto beside Praça da Sé and one of Limeira in the centre
of Goiânia. The nearest station is therefore passed over, and the next one is
asked, when both hold in the page of 10 stations:

- no station at another position names the same municipality; and
- another municipality has stations at 3 or more positions within 3 km of the
  fix.

Stations on the same coordinates count as one position. A majority of the page
is not used: in the same sample it named the wrong city for 8% of ordinary
positions, near a border or in a small town, while this rule changed none of
them.

No third-party geocoder is called: Nominatim
([ADR-003](../decisions/003-nominatim-reverse-geocode.md)) stays limited to
the explicit "use my location" action in onboarding and the city picker.
That action uses the last position Android holds; when there is none it waits
for one new position, for at most eight seconds, before the manual list.

## B-BR-LOC-03 City follow

- The first time Explorar opens after the app starts, the app asks for
  location permission when it is not granted and onboarding has not just
  asked; Android may stop showing the dialog after repeated denials. Whenever Explorar comes into view, at most
  once every 15 minutes, a fix makes the device city the preferred city when
  it differs.
- A snackbar names the new city with Undo. Undo restores the previous city and
  stops following until the app process ends. Picking a municipality by hand in
  the city picker also stops following until the app process ends; the
  contribution picker leaves the preferred city alone and asks for a
  manual choice when a nearby pin conflicts with it.
- The contribution picker applies the same follow, so its station list and
  Explorar switch to the same city together.
- Selecting a city still needs imported ANP data (BR-006). Any failure (no
  fix, offline, city outside the catalog) keeps the current city silently.

## B-BR-LOC-04 Privacy

The fix is held in memory only for that lookup; the distances computed from it
stay in memory while the contribution picker is visible and are dropped when it
is left. It is never persisted, logged
or sent anywhere other than the nearby read, which keeps no query logs
(risk R02 in [security risks](../security/risks.md)), and the receipt request
of B-BR-LOC-05. There is no background location. Only the resulting city is
stored, exactly as a manual choice is.

## B-BR-LOC-05 Presence evidence for Abastevo Coins

Coins pay only visits near the station (B-BR-COIN-03). The request that
authorizes a price photo (`POST /v1/photo-captures`) may therefore carry the
existing location object, for the in-app camera and for the system camera.

- It happens only for a signed-in account that joined the program on this
  phone's last wallet read, with location permission already granted. When that
  read is missing or knows of no membership, as after a new sign-in or joining on
  another phone, opening the photo flow starts one in the background; the camera
  does not wait for it. The photo
  flow does not ask for the permission for this purpose. For everyone else the
  app reads no position here and the request stays byte for byte the same.
- The app sends one real position: of the last 5 seconds, else a new one within
  3 seconds, else the newest of the last minute. A simulated position, one with
  more than 100 m of uncertainty or one without its time stays on the phone.
- For that account the phone looks for its position while the camera of the app is
  on the screen, not before and not after, because a first position often takes
  longer than 3 seconds. It makes single requests, one for each provider and a new
  one 20 seconds after an answer; only the location foreground services subscribe to
  updates. The result stays in memory. When the receipt went without a
  position and one is there at the shutter, the app asks for a new receipt with it,
  for at most 3 seconds; if that fails, the photo keeps the first receipt.
- A position never costs the photo. Without one the request goes as before. A
  server that refuses the object (`community.capture-invalid` from an older
  version, `community.location-forged` when the clocks disagree) gets the same
  request once more without it. No other failure is sent twice.
- The server derives `NEAR`, `FAR` or `UNKNOWN` and keeps only that. The app
  keeps whether evidence went with the receipt, so that the next screen tells
  the truth; it never keeps or logs the position or the distance.
- Leaving the program, signing out or a server without the program stops it at
  once.

Code: `DeviceProximityRule` (domain), `FollowDeviceCityUseCase`
(application), `CaptureOcrViewModel` and `HomeViewModel` (app). Presence
evidence: `JoinedPresenceEvidence` (application), `PhotoCaptureHttpClient`
(data), `LocationPermissionHandler.getPresenceFix` and `keepLooking`, and
`CaptureOcrViewModel` (app).

### B-BR-LOC-01 · Live contribution picker

On the resumed contribution picker, suggest one station when its distance plus
reported uncertainty fits within 100 m, accuracy is at most 50 m, no second
pin could be inside that radius and municipality and state agree. Keep the
wider 250 m search for manual comparison. A new fix can replace or withdraw
only a suggestion. A typed search, manual choice, map target, open camera or
review freezes the choice. Returning to nearby mode is explicit. Do not store
the fix or use it as proof. Renew an expiring camera authorization before a
new shutter request, never after the photo. Keep retries bound to the same
owner, origin and station. A delayed result uses the original shutter time.
