# Android tech stack

This document lists the technology choices of the Android app. Implementation follows this stack and [AGENTS.md](../../AGENTS.md).

---

## Stack summary

| Concern | Technology |
|---------|------------|
| **Language** | Kotlin 2.0+ |
| **UI** | Jetpack Compose + Material Design 3 |
| **Architecture** | Clean Architecture — `:domain` / `:application` / `:data` / `:app` |
| **Database** | Room + SQLite + FTS5 |
| **Background sync** | WorkManager + OkHttp |
| **HTML discovery** | OkHttp + Jsoup |
| **XLSX parsing** | Streaming XLSX parser (custom primary; Apache POI for validation/tests only) |
| **Store billing** | Google Play Billing Library (Java artifact, `:data` only) |
| **Push** | Firebase Cloud Messaging only, manual init, Play build only, `:app` only (ADR-029) |
| **DI** | Hilt |
| **Async** | Kotlin Coroutines + Flow |
| **Navigation** | Navigation Compose |
| **i18n** | Android string resources (`values/` = `en`, `values-pt-rBR/`) |
| **Unit tests** | JUnit 5 + MockK + Turbine |
| **Instrumented tests** | JUnit 4 + Compose UI Test (AndroidX) |

---

## Platform targets

| Setting | Value | Rationale |
|---------|-------|-----------|
| `minSdk` | 26 (Android 8.0) | Room FTS5, WorkManager, modern TLS |
| `targetSdk` | 36 | Google Play requirement for new apps and updates since 2026-08-31 ([readiness](../store/play-readiness.md)) |
| `compileSdk` | 36 | Required to target API 36 (AGP 8.7.3 warns; upgrade tracked in the readiness doc) |
| JVM target | 17 | Kotlin 2.x default |

---

## Gradle modules

```
anp-fuel-prices/          (root)
├── app/                  → :app        (Interfaces / UI)
├── domain/               → :domain     (Domain)
├── application/          → :application (Application)
├── data/                 → :data       (Infrastructure)
├── docs/
└── data/samples/         (local ANP reference files)
```

### Dependency graph (strict)

```
:app  ──────────►  :application
  │                      │
  └──────────►  :data     │
       (DI only)          ▼
                    :domain  ◄── :data
```

| Module | May depend on | Must NOT depend on |
|--------|---------------|-------------------|
| `:domain` | Kotlin stdlib only | Android SDK, Room, OkHttp, Hilt, Compose |
| `:application` | `:domain` | `:data`, `:app`, Android framework |
| `:data` | `:domain`, Android SDK | `:app`, Compose |
| `:app` | `:application`, `:data`, Compose, Hilt | Direct `:domain` imports in UI (use use cases) |

---

## Libraries by module

### `:domain` (pure Kotlin JVM)

```kotlin
// build.gradle.kts — no Android plugin
dependencies {
    // No external runtime dependencies in v1
    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testImplementation("io.mockk:mockk:1.13.13")
}
```

### `:application` (pure Kotlin JVM)

```kotlin
dependencies {
    implementation(project(":domain"))
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.9.0")

    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testImplementation("io.mockk:mockk:1.13.13")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.9.0")
    testImplementation("app.cash.turbine:turbine:1.2.0")
}
```

### `:data` (Android library)

```kotlin
dependencies {
    implementation(project(":domain"))

    // Room + SQLite FTS5
    implementation("androidx.room:room-runtime:2.6.1")
    implementation("androidx.room:room-ktx:2.6.1")
    ksp("androidx.room:room-compiler:2.6.1")

    // Network
    implementation("com.squareup.okhttp3:okhttp:4.12.0")

    // HTML scraping (ANP page discovery)
    implementation("org.jsoup:jsoup:1.18.3")

    // Background sync
    implementation("androidx.work:work-runtime-ktx:2.10.0")

    // Coroutines
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")

    // DI (Hilt worker support)
    implementation("com.google.dagger:hilt-android:2.53.1")
    ksp("com.google.dagger:hilt-compiler:2.53.1")
    implementation("androidx.hilt:hilt-work:1.2.0")
    ksp("androidx.hilt:hilt-compiler:1.2.0")

    // XLSX — test/validation only (POI is too heavy for production import)
    testImplementation("org.apache.poi:poi-ooxml:5.3.0")

    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testImplementation("io.mockk:mockk:1.13.13")
    androidTestImplementation("androidx.room:room-testing:2.6.1")
}
```

### `:app` (Android application)

```kotlin
dependencies {
    implementation(project(":application"))
    implementation(project(":data"))

    // Compose BOM (pin versions via BOM)
    val composeBom = platform("androidx.compose:compose-bom:2024.12.01")
    implementation(composeBom)
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation("androidx.navigation:navigation-compose:2.8.5")

    // Hilt
    implementation("com.google.dagger:hilt-android:2.53.1")
    ksp("com.google.dagger:hilt-compiler:2.53.1")
    implementation("androidx.hilt:hilt-navigation-compose:1.2.0")

    // Coroutines
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")

    debugImplementation("androidx.compose.ui:ui-tooling")
    debugImplementation("androidx.compose.ui:ui-test-manifest")

    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testImplementation("io.mockk:mockk:1.13.13")
    testImplementation("app.cash.turbine:turbine:1.2.0")
    androidTestImplementation(composeBom)
    androidTestImplementation("androidx.compose.ui:ui-test-junit4")
}
```

> **Note:** Version numbers are baseline targets at project initialization. Update via Dependabot or explicit ADR when bumping.

---

## Technology decisions

### UI — Jetpack Compose + Material 3

- Declarative UI following the [design system](../android/design-system.md)
- `MaterialTheme` with fixed "Energia" palettes: a monochrome foundation (ink on white, white on true black) with one accent color and an amber notice accent; header and bottom bar are flat on the screen color (dynamic color is opt-in, off in the app). Manrope and Source Sans 3 typography, 8/12/16/24dp shapes and shared buttons/chips: see [DESIGN_SYSTEM](../android/design-system.md)
- Light + dark theme from day one
- UiState / UiEvent pattern in ViewModels — no business logic in Composables

### Database — Room + SQLite + FTS5

- **Room** for type-safe DAOs and migrations
- **FTS5** virtual table for UC-004 municipality search (`municipality_fts`)
- **WAL journal mode** enabled for concurrent read during import
- Batch inserts: 1 000 rows per transaction
- Indexes defined in [architecture.md](android.md#database-schema)

### Sync — WorkManager + OkHttp

- `SyncWorker` (Hilt-injected) implements UC-001
- Constraints: `NetworkType.UNMETERED` when `autoSyncOnWifi` (BR-014)
- Periodic sync: weekly (ANP publishes weekly)
- OkHttp: download XLSX with progress and connection timeouts
- **B-BR-NET-01 / BUC-NET-01.** On the first action after idle, retire pooled
  API connections after 30 seconds of inactivity, ahead of a one-minute server
  cutoff. If the peer still closes a connection before response headers arrive,
  the factory may repeat an unsigned GET or HEAD once on EOF or a broken socket.
  This transport allowance applies even to clients with zero status retries.
  It never adds to an existing read retry budget or resumes a partial body.
  Signed reads, capability downloads, the live forum stream, writes, purchases
  and uploads have no such allowance. A lost reply is an unknown outcome.
  The caller owns any recovery with a fresh proof and a stable operation ID.
- `RetryInterceptor` waits before retrying, with exponential backoff, jitter
  and the server's `Retry-After` (more than 5 s ends the attempts). The ANP
  site gets three more attempts. `OkHttpClientFactory.createForApiReads`
  permits one more after 502, 503, 504 or a lost connection, and none after
  429 or 500. Cancellation and an offline DNS lookup stop the call immediately.
- A refused refresh (429, 5xx, no network) keeps data on the home, station list, city
  feed and station pages: station and price reads fall back to the last stored answer,
  the station page marks what it keeps as old and offers "try again". Station, official
  prices and community price are marked each by its own read, because the rate limit
  covers the city feed alone. An expired community price is dropped
- Jsoup: parse ANP listing page for `arquivos-lpc/` URLs

### Parser — Streaming XLSX (custom)

| Approach | Use |
|----------|-----|
| **Custom streaming parser** | Production import in `:data:parser` — reads XLSX as ZIP + SAX-style XML, row-by-row, low memory |
| **Apache POI** | Test fixture validation only — compare custom parser output against POI on `data/samples/` |

Rationale: weekly station file ~2 MB / ~20K rows; POI loads entire workbook into heap — risky on low-end devices.

Parser location: `data/src/main/kotlin/.../parser/StreamingXlsxPriceTableParser.kt`

### DI — Hilt

| Module | Provides |
|--------|----------|
| `DatabaseModule` | Room database, DAOs |
| `NetworkModule` | OkHttp client |
| `RepositoryModule` | Binds repository interfaces → implementations |
| `UseCaseModule` | Use case bindings (if interfaces used) |
| `WorkerModule` | WorkManager worker factory |

- ViewModels: `@HiltViewModel`
- Workers: `@HiltWorker`
- Domain and Application layers have **zero** Hilt annotations

### Tests — JUnit 5 + MockK + Turbine

| Layer | Test type | Tools |
|-------|-----------|-------|
| `:domain` | Unit | JUnit 5, GIVEN/WHEN/THEN, no mocks needed for VOs |
| `:application` | Unit | JUnit 5, MockK (repository ports), Turbine (Flow use cases) |
| `:data` | Unit + integration | MockK, in-memory Room (`room-testing`) |
| `:app` | UI | Compose UI Test, Hilt test rules |

**Coverage target:** Domain Layer ≥ 90%.

---

## Cross-cutting concerns

### Coroutines & Flow

- Use cases expose `Flow<Result<T>>` or suspend functions
- ViewModels collect flows with `stateIn` / `collectAsStateWithLifecycle`
- Import pipeline runs on `Dispatchers.IO`
- Single-threaded DB writes during batch import

### Error model

Structured errors in Application layer — never raw exceptions in UI:

```kotlin
sealed class AppError {
    data object SyncNetworkError : AppError()
    data object SyncParseError : AppError()
    data object SearchNoResults : AppError()
    // maps to i18n keys in :app
}
```

### Logging

- `timber` in `:data` and `:app` only (not in `:domain`)
- No PII in logs (per agent core principles)
- Sensitive fields (CNPJ) logged only at debug, truncated

### i18n

- All user strings in `app/src/main/res/values/strings.xml` (English)
- Brazilian Portuguese in `values-pt-rBR/strings.xml`
- ANP Portuguese labels normalized to English `FuelProduct` enum at import boundary

---

## What is explicitly excluded

| Technology | Reason |
|------------|--------|
| Backend / API server | 100% on-device (product requirement) |
| Firebase Analytics, Crashlytics or other Firebase products | No PII collection; only Cloud Messaging is admitted (ADR-029) |
| Retrofit | No REST API — OkHttp sufficient for file download + HTML |
| KMP / Flutter | Android-only v1 (ADR-001) |
| Apache POI in production | Memory footprint on Android |
| RxJava | Coroutines + Flow are standard |
| Dagger (without Hilt) | Hilt reduces boilerplate for Android |

---

## Related documents

- [architecture.md](android.md) — layers, packages, data flow
- [adr/001-kotlin-compose-stack.md](../decisions/001-kotlin-compose-stack.md) — decision record
- [user-business-logic.md](../product/official-prices.md) — product contract
- [data-sources.md](data-sources.md) — ANP file formats
